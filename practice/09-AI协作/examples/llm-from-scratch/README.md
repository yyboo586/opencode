# 从零重写：LLM 客户端四关

目标：不看 `09-AI协作/examples/llm-toolcall`，从空白文件写出一个能对话、能调工具的客户端。

## 规则

1. 一次只做一关，通过验收再进下一关。
2. 卡住时向 AI 要**提示卡**（字段名、函数签名、URL），不要要完整代码。
3. 写完后合上代码，口述消息数组的变化过程，说不清就回退重写。

运行：

```bash
cd ~/.config/opencode/practice/09-AI协作/examples
export TOKEN='你的 key'
go run ./llm-from-scratch
```

---

## 第 1 关：单轮非流式

**要求**

- 构造一次 `chat/completions` 请求，只带一条 `user` 消息
- 打印模型回答正文
- 打印 `prompt_tokens` / `completion_tokens` / `total_tokens`

**验收**

```
助手: <模型回答>
[tokens] prompt=.. completion=.. total=..
```

**自检**

- 没有 `choices` 时程序会不会崩？
- `content` 是 `null` 时打印出来是什么？

---

## 第 2 关：多轮历史

**要求**

- 从 stdin 逐行读输入，维护一个只增不减的消息切片
- 每轮把 user 消息和 assistant 回复都追进去
- `/exit` 或 Ctrl+D 退出

**验收**

```
你> 记住，我叫 yyboo
助手> 好的
你> 我叫什么
助手> yyboo
```

并且第二轮的 `prompt_tokens` 明显大于第一轮——这是历史被重发的直接证据。

**自检**

- 不追加 assistant 回复，会怎样？
- 每轮都新建切片，会怎样？

---

## 第 3 关：单工具调用

**要求**

- 声明一个 `get_weather` 工具（JSON Schema，参数 `city`）
- `finish_reason == "tool_calls"` 时：回传 assistant 消息，执行工具，回填 `role: "tool"`，再请求一次
- 直到 `finish_reason != "tool_calls"` 才打印最终回答
- 设置最大循环步数

**验收**

```
你> 北京天气怎么样
助手> 北京：晴，6℃
```

**自检**

- 消息顺序应该是怎样的？少一条会报什么？
- `arguments` 是对象还是字符串？

---

## 第 4 关：错误处理

**要求**

- HTTP 非 2xx：打印状态码和服务端错误信息，不 panic
- `choices` 为空：给出明确提示
- `arguments` 非法 JSON / 不是对象 / 缺 `city`：返回一段可行动的错误文本
- 工具执行失败：也要回一条 `tool` 消息，不能跳过

**验收**

```bash
TOKEN=bad go run ./llm-from-scratch   # 401，报错清晰，退出码非 0
```

构造一个非法参数调用，确认程序不崩、错误能回到模型。

---

## 提示卡（卡住再看）

<details>
<summary>第 1 关</summary>

- URL：`https://api.minimax.cn/v1/chat/completions`
- 方法：POST
- Header：`Content-Type: application/json`、`Authorization: Bearer <TOKEN>`
- 请求字段：`model`、`messages`（数组，元素有 `role` / `content`）、`max_completion_tokens`
- 响应路径：`choices[0].message.content`、`choices[0].finish_reason`、`usage.prompt_tokens`
- 标准库：`net/http`、`encoding/json`、`io`

</details>

<details>
<summary>第 2 关</summary>

- 读输入：`bufio.NewReader(os.Stdin).ReadString('\n')`
- 历史就是一个 `[]Message`，每轮 append
- 注意：assistant 的回复也要 append，否则它不记得自己说过什么

</details>

<details>
<summary>第 3 关</summary>

- 工具声明：`{"type":"function","function":{"name","description","parameters"}}`
- 模型返回：`choices[0].message.tool_calls[]`，每项有 `id` 和 `function.name` / `function.arguments`
- 回填消息：`{"role":"tool","tool_call_id":"<id>","content":"<结果>"}`
- 顺序：user → assistant(tool_calls) → tool → assistant(最终)

</details>

<details>
<summary>第 4 关</summary>

- 先判断 `error` 字段，再看 `choices`
- `arguments` 用 `json.Unmarshal([]byte(s), &v)`，注意目标类型
- 类型断言用 `v, ok := x.(map[string]any)`，不要硬断言

</details>
