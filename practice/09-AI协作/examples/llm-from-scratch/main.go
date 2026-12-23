// 从零重写练习。
//
// 规则：不要看 09-AI协作/examples/llm-toolcall，不要复制任何已有代码。
// 写完一关再开下一关；卡住时向 AI 要“提示卡”（字段名/函数签名），不要要实现。
//
// 第 1 关：单轮非流式调用
//   - 发一条 user 消息
//   - 打印 choices[0].message.content
//   - 打印 usage 的 prompt/completion/total
//
// 第 2 关：多轮历史（stdin 循环，msgs 累积）
// 第 3 关：单工具调用（tools → tool_calls → role=tool → 最终回答）
// 第 4 关：错误处理（非 2xx、空 choices、非法 arguments）
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

/*
curl -s https://api.minimax.cn/v1/chat/completions \
-H 'Content-Type: application/json' \
-H "Authorization: Bearer $TOKEN" \
-d '{"model":"MiniMax-M3.1-Flash","messages":[{"role":"user","content":"用一句话解释什么是 token(大模型语境)"}],"max_completion_tokens":200}'

*/

const url = "https://api.minimax.cn/v1/chat/completions"

var (
	httpClient = http.Client{
		Timeout: time.Second * 10,
	}
)

func main() {
	// 从第 1 关开始写。
	TOKEN := os.Getenv("TOKEN")
	if len(TOKEN) <= 0 {
		log.Fatal("NO TOKEN")
	}

	llmReq := LLMRequest{
		Model: "MiniMax-M3.1-Flash",
		Messages: []Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
		MaxCompletionTokens: 300,
	}

	reqBody, err := json.Marshal(llmReq)
	if err != nil {
		log.Fatal(err)
	}
	log.Println(string(reqBody))

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(reqBody))
	if err != nil {
		log.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+TOKEN)
	req.Header.Set("Content-Type", "application/json")

	response, err := httpClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer response.Body.Close()

	respBody, err := io.ReadAll(response.Body)
	if err != nil {
		log.Fatal(err)
	}

	if response.StatusCode != http.StatusOK {
		log.Fatalf("http status code: %d, body: %s\n", response.StatusCode, string(respBody))
	}

	var resp LLMResponse
	err = json.Unmarshal(respBody, &resp)
	if err != nil {
		log.Fatal(err)
	}

	if len(resp.Choices) <= 0 {
		log.Fatal("没有Choices")
	}
	content := ""
	if resp.Choices[0].Message.Content != nil {
		content = *resp.Choices[0].Message.Content
	}
	// log.Println(resp)
	fmt.Printf("助手: %s\n", content)
	fmt.Printf("[tokens] prompt=%d completion=%d total=%d\n", resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.TotalTokens)
}
