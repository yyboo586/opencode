# LLM 工具调用练习（骨架）

用手写客户端替代 jq 拼装，把工具调用的完整链路跑一遍。

## 运行

```bash
cd /mnt/d/platform/Practice
export TOKEN='你的 key'

# 交互模式（默认）：可多轮对话，支持工具调用
go run ./examples/llm-toolcall

# 单次固定演示
go run ./examples/llm-toolcall -once
```

交互命令：

| 命令 | 作用 |
|---|---|
| `/help` | 查看命令 |
| `/clear` | 清空历史（保留 system 设定） |
| `/exit` / `/quit` / Ctrl+D | 退出 |

管道也能跑（提示符会自动隐藏）：

```bash
printf '北京天气怎么样\n那上海呢\n/exit\n' | go run ./examples/llm-toolcall
```

每轮结束会在 stderr 打印 `[tokens: prompt=.. completion=.. total=..]`；`prompt` 随轮数增长，是历史累积的直接证据。

## 你要补的两处

| 位置 | 内容 | 对应不变量 |
|---|---|---|
| `main.go` TODO(1) | 把本轮 assistant 消息追加进 `msgs` | 配对：不回传 `tool_calls`，下一轮 400 |
| `main.go` TODO(2) | `executeTool`：解析 `arguments` 字符串、校验、执行、返回文本 | 参数是字符串，且不可信 |

`executeTool` 的三个必测分支：

1. 正常：`{"city":"北京"}` → 返回一句天气
2. 参数非法：`{"city":}` 或 `{}` → 返回错误文本，不 panic
3. 未知工具名 → 返回错误文本

## 验收标准

- [ ] 第一轮打印 `finish=tool_calls`，能看到 2 个 `call`（北京、上海）
- [ ] 第二轮打印 `finish=stop`，最终回答里两个城市对应正确、没有串
- [ ] 故意注释掉 TODO(1) 的那行，能复现 400 `tool result's tool id(...) not found`，并能解释原因

三条都过，L3 才算掌握验证通过。

## 扩展题（做完基础题再碰）

1. 加第二个工具 `send_sms`，让模型先查天气、再“发短信”——需要两轮工具循环。
2. 把 `executeTool` 改成返回 `(string, error)`，错误在调用处统一转成文本。
3. 给循环加一个“同一工具连续调用 N 次就中止”的保护。

## 提示

- `arguments` 是 `string`，要 `json.Unmarshal([]byte(call.Function.Arguments), &v)`。
- 工具执行失败也必须回一条 `role:"tool"` 消息，内容写错误描述；跳过会导致整轮 400。
- 不要复制 tracking 笔记里的消息序列，先自己写，写错再看。

## 日志

两种模式，都写 stderr。

**默认：单行 JSON**，适合 `jq` 过滤：

```bash
go run . 2>/tmp/llm.log
jq -c 'select(.event=="llm.response") | {step, finish_reason, prompt_tokens}' /tmp/llm.log
```

**`LLM_DEBUG=1`：人读格式**，body 原样多行输出（不再转义成 `\n`）：

```
[11:21:02.521] INFO  llm.request step=1 model=MiniMax-M3.1-Flash messages=1 tools=1
{
  "model": "MiniMax-M3.1-Flash",
  ...
}
[11:21:04.305] INFO  llm.response step=1 status=200 duration_ms=1782 finish_reason=tool_calls
{
  ...
}
```

事件：`startup` / `llm.request` / `llm.response` / `llm.error` / `tool.call` / `tool.result` / `fatal`。

脱敏：`Authorization` header 不写日志；所有字符串字段里的 token 会被替换成 `***`。验证：

```bash
grep -Fc "$TOKEN" /tmp/llm.log   # 必须是 0
```
