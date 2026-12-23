// LLM 工具调用练习骨架。
//
// 目标：不抄 jq 命令，自己把“模型请求工具 → 本地执行 → 回填结果 → 再请求”
// 这条链路补完。全程序只依赖标准库。
//
// 运行：
//
//	export TOKEN='你的 key'
//	cd 09-AI协作/examples && go run ./llm-toolcall          # 交互模式（默认）
//	cd 09-AI协作/examples && go run ./llm-toolcall -once    # 单次固定演示
//
// 交互命令：/help、/clear、/exit（Ctrl+D 也可退出）。
//
// 日志：
//
//	默认输出摘要（JSON Lines 到 stderr）；
//	LLM_DEBUG=1 时输出人读格式，附带请求/响应 body。
//	token 永不写日志：header 不记录，body 里出现的 token 会被替换成 ***。
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	once := flag.Bool("once", false, "跑一次固定演示后退出")
	flag.Parse()

	token := os.Getenv("TOKEN")
	lg := newAppLogger(os.Getenv("LLM_DEBUG") == "1", token)

	if token == "" {
		lg.Error("startup", "token", "missing")
		fmt.Fprintln(os.Stderr, "缺少环境变量 TOKEN（用 export TOKEN=... 或 TOKEN=... go run .）")
		os.Exit(1)
	}
	lg.Info("startup", "token", "set", "debug", lg.debug, "model", model, "once", *once)

	tools := []Tool{weatherTool()}

	if *once {
		msgs := []Message{{Role: "user", Content: strPtr("分别查一下北京和上海现在的天气。")}}
		res := runTurn(lg, token, msgs, tools)
		if res.Err != nil {
			lg.Error("fatal", "message", res.Err.Error())
			os.Exit(1)
		}
		fmt.Println("最终回答:", res.Reply)
		return
	}

	runREPL(lg, token, tools)
}

// runREPL 从标准输入逐行读取，维护跨轮次的 msgs。
func runREPL(lg *AppLogger, token string, tools []Tool) {
	msgs := []Message{{
		Role:    "system",
		Content: strPtr("你是天气助手。需要天气信息时调用 get_weather，不要编造。回答使用中文。"),
	}}
	reader := bufio.NewReader(os.Stdin)
	interactive := stdinIsTerminal()

	if interactive {
		fmt.Println("交互模式：输入问题；/help 查看命令；/exit 或 Ctrl+D 退出。")
	}

	for {
		if interactive {
			fmt.Print("你> ")
		}
		line, err := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			if err != nil {
				if interactive {
					fmt.Println()
				}
				return
			}
			continue
		}

		switch line {
		case "/exit", "/quit":
			return
		case "/help":
			fmt.Println("/exit   退出")
			fmt.Println("/clear  清空对话历史（保留 system 设定）")
			continue
		case "/clear":
			msgs = msgs[:1]
			fmt.Fprintln(os.Stderr, "历史已清空")
			continue
		}

		before := msgs
		msgs = append(msgs, Message{Role: "user", Content: strPtr(line)})

		res := runTurn(lg, token, msgs, tools)
		if res.Err != nil {
			msgs = before // 失败的一轮不留进历史，避免污染后续请求
			fmt.Fprintln(os.Stderr, "出错:", res.Err)
			continue
		}
		msgs = res.Msgs
		fmt.Println("助手>", res.Reply)
		fmt.Fprintf(os.Stderr, "[tokens: prompt=%d completion=%d total=%d]\n",
			res.PromptTokens, res.CompletionTokens, res.TotalTokens)
	}
}

type turnResult struct {
	Msgs             []Message
	Reply            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Err              error
}

// runTurn 跑完一轮完整对话：可能包含多次工具调用，直到模型给出最终回答。
// 返回的 Msgs 是追加了本轮所有消息后的时间线。
func runTurn(lg *AppLogger, token string, msgs []Message, tools []Tool) turnResult {
	for step := 1; step <= maxSteps; step++ {
		resp, err := chat(lg, step, token, ChatRequest{
			Model:               model,
			Messages:            msgs,
			Tools:               tools,
			MaxCompletionTokens: 300,
			Temperature:         0,
		})
		if err != nil {
			return turnResult{Msgs: msgs, Err: err}
		}
		if len(resp.Choices) == 0 {
			return turnResult{Msgs: msgs, Err: fmt.Errorf("响应没有 choices")}
		}

		ch := resp.Choices[0]
		// 无论是否请求工具，assistant 这条都要进历史，
		// 下一轮才“记得自己说过什么”。
		msgs = append(msgs, ch.Message)

		if ch.FinishReason != "tool_calls" {
			return turnResult{
				Msgs:             msgs,
				Reply:            deref(ch.Message.Content),
				PromptTokens:     resp.Usage.PromptTokens,
				CompletionTokens: resp.Usage.CompletionTokens,
				TotalTokens:      resp.Usage.TotalTokens,
			}
		}

		for i, call := range ch.Message.ToolCalls {
			lg.Info("tool.call", "step", step, "index", i,
				"name", call.Function.Name, "arguments", call.Function.Arguments)
			result := executeTool(call)
			lg.Info("tool.result", "step", step, "index", i,
				"name", call.Function.Name, "result", result)
			msgs = append(msgs, Message{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    strPtr(result),
			})
		}
	}

	return turnResult{Msgs: msgs, Err: fmt.Errorf("工具循环超过最大步数")}
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// executeTool 负责“解析参数 → 校验 → 执行 → 返回文本结果”。
//
// 现状可用，但校验不完整（未知工具名、缺 city、非字符串参数都还没覆盖）：
//   - call.Function.Arguments 是 JSON 字符串，先反序列化再取值；
//   - city 为空、JSON 非法、工具名不认识，都返回一段错误文本（不要 panic，
//     也不要返回空字符串）；
//   - get_weather 返回一句假数据即可，例如 “北京：晴，26℃”。
func executeTool(call ToolCall) string {
	var args interface{}
	err := json.Unmarshal([]byte(call.Function.Arguments), &args)
	if err != nil {
		return fmt.Sprintf("Unmarshal error: %v", err)
	}
	for _, v := range args.(map[string]interface{}) {
		switch v.(string) {
		case "北京":
			return "北京: 晴，6摄氏度"
		case "上海":
			return "上海: 晴，16摄氏度"
		default:
			return fmt.Sprintf("暂不支持 %s，当前仅支持北京、上海", v)
		}
	}
	return "无法解析城市参数，请在 arguments 里提供 city 字段"
}

func weatherTool() Tool {
	return Tool{
		Type: "function",
		Function: FuncSpec{
			Name:        "get_weather",
			Description: "查询指定城市的当前天气",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"city": map[string]any{"type": "string", "description": "城市名，中文"},
				},
				"required": []string{"city"},
			},
		},
	}
}

func chat(lg *AppLogger, step int, token string, req ChatRequest) (*ChatResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("序列化请求: %w", err)
	}

	reqAttrs := []any{
		"step", step,
		"model", req.Model,
		"messages", len(req.Messages),
		"tools", len(req.Tools),
		"max_completion_tokens", req.MaxCompletionTokens,
		"temperature", req.Temperature,
	}
	if lg.debug {
		reqAttrs = append(reqAttrs, "body", prettyJSON(body))
	}
	lg.Info("llm.request", reqAttrs...)

	httpReq, err := http.NewRequest(http.MethodPost, apiURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造请求: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// Authorization 只放进 header，任何日志都不记录 header。
	httpReq.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 60 * time.Second}
	start := time.Now()
	resp, err := client.Do(httpReq)
	if err != nil {
		lg.Error("llm.error", "step", step, "duration_ms", time.Since(start).Milliseconds(),
			"message", err.Error())
		return nil, fmt.Errorf("发送请求: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		lg.Error("llm.error", "step", step, "status", resp.StatusCode,
			"duration_ms", time.Since(start).Milliseconds(), "message", err.Error())
		return nil, fmt.Errorf("读取响应: %w", err)
	}
	elapsed := time.Since(start).Milliseconds()

	var out ChatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		lg.Error("llm.error", "step", step, "status", resp.StatusCode, "duration_ms", elapsed,
			"message", "解析响应失败: "+err.Error(), "body", prettyJSON(raw))
		return nil, fmt.Errorf("解析响应: %w（原文前 300 字节: %s）", err, truncate(string(raw), 300))
	}
	if out.Error != nil {
		lg.Error("llm.error", "step", step, "status", resp.StatusCode, "duration_ms", elapsed,
			"type", out.Error.Type, "message", out.Error.Message)
		return nil, fmt.Errorf("api error: %s (%s)", out.Error.Message, out.Error.Type)
	}

	respAttrs := []any{
		"step", step,
		"status", resp.StatusCode,
		"duration_ms", elapsed,
		"prompt_tokens", out.Usage.PromptTokens,
		"completion_tokens", out.Usage.CompletionTokens,
		"total_tokens", out.Usage.TotalTokens,
	}
	if len(out.Choices) > 0 {
		respAttrs = append(respAttrs,
			"finish_reason", out.Choices[0].FinishReason,
			"tool_calls", len(out.Choices[0].Message.ToolCalls))
	}
	if lg.debug {
		respAttrs = append(respAttrs, "body", prettyJSON(raw))
	}
	lg.Info("llm.response", respAttrs...)

	return &out, nil
}

func strPtr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// prettyJSON 只用于日志，便于人读；实际发送的仍是紧凑 JSON。
func prettyJSON(b []byte) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, b, "", "  "); err != nil {
		return string(b)
	}
	return buf.String()
}
