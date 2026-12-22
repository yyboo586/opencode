package main

const (
	apiURL   = "https://api.minimax.cn/v1/chat/completions"
	model    = "MiniMax-M3.1-Flash"
	maxSteps = 5
)

// Message 是对话时间线上的一条记录。
// role 决定这条记录的含义，合法取值：system / user / assistant / tool。
// - system:
//   - 调用方写给模型的一段前置设定: 身份、规则、输出格式、边界
//
// - user:
//   - 用户输入
//
// - assistant:
//   - 模型发言的标签，表示这是模型说的话。
//   - 模型是推理时执行的函数，没有持久化身份。
//
// - tool:
//   - 调用方
//   - 工具执行结果，用 tool_call_id 配对。
//
// role描述 谁在说话，不描述 谁更可信。任何角色都可以被伪造，模型只按上下文继续生成。
type Message struct {
	Role string `json:"role"`
	// Content 用指针是为了区分三种状态：
	//   nil  → 序列化为 null（assistant 只请求工具、没有正文时）
	//   &""  → 空字符串（有正文但内容为空）
	//   其它 → 正常文本
	Content *string `json:"content"`
	// ToolCalls 只有 assistant 消息会带：模型请求调用的工具列表。
	// 回传时必须原样带上，否则下一轮的 tool 结果找不到配对（400）。
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolCallID 只有 role=tool 的消息会带：说明这条结果对应哪一次调用，
	// 相当于外键，必须与 assistant.tool_calls[].id 完全一致。
	ToolCallID string `json:"tool_call_id,omitempty"`
}

// ToolCall 是模型发起的一次工具调用请求，不是执行结果。
type ToolCall struct {
	ID       string   `json:"id"`   // 调用唯一标识；一次调用一个 id，tool 消息靠它配对
	Type     string   `json:"type"` // 目前固定为 "function"
	Function FuncCall `json:"function"`
}

// FuncCall 描述“调哪个函数、传什么参数”。
type FuncCall struct {
	Name string `json:"name"` // 函数名，必须与请求里 tools 声明的 name 一致
	// Arguments 是 JSON 编码后的字符串，不是 JSON 对象。
	// 例："{\"city\":\"北京\"}"，使用前必须 json.Unmarshal，且不可信任。
	Arguments string `json:"arguments"`
}

// Tool 是请求侧的工具声明（相当于服务注册），不是一次调用。
type Tool struct {
	Type     string   `json:"type"` // 固定为 "function"
	Function FuncSpec `json:"function"`
}

// FuncSpec 是工具的函数签名与说明，模型据此决定是否调用、怎么填参数。
type FuncSpec struct {
	Name        string `json:"name"`        // 函数名，tool_calls 里回传的就是它
	Description string `json:"description"` // 自然语言说明；模型选工具主要看这段
	// Parameters 是 JSON Schema：参数类型、描述、必填项。
	Parameters map[string]any `json:"parameters"`
}

// ChatRequest 是一次 chat/completions 请求体。
type ChatRequest struct {
	Model string `json:"model"`
	// Messages 是完整时间线（含历史），不是“本轮新增的那句话”。
	Messages []Message `json:"messages"`
	// Tools 可选；带上之后模型才可能返回 tool_calls。
	Tools []Tool `json:"tools,omitempty"`
	// MaxCompletionTokens 是生成总量上限（推理 + 正文），不是正文字数上限。
	MaxCompletionTokens int     `json:"max_completion_tokens"`
	Temperature         float64 `json:"temperature"` // 0 趋近贪心，但工程上不保证可复现
}

// ChatResponse 是服务端返回体；出错时 Error 非空且 Choices 为空。
type ChatResponse struct {
	Choices []Choice  `json:"choices"` // 通常长度为 1
	Usage   Usage     `json:"usage"`   // token 账本
	Error   *APIError `json:"error,omitempty"`
}

// Choice 是一次候选输出。
type Choice struct {
	// FinishReason 说明为什么停：stop / length / tool_calls / content_filter。
	FinishReason string  `json:"finish_reason"`
	Message      Message `json:"message"` // 模型这条回复；请求工具时带 tool_calls
}

// Usage 是服务端的 token 计数，不等于字符数。
type Usage struct {
	// PromptTokens 是序列化后的整段输入：服务商模板 + role 标记 + 全部 messages。
	PromptTokens int `json:"prompt_tokens"`
	// CompletionTokens 是实际生成量，含 reasoning_content 的思考 token。
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"` // = prompt + completion
}

// APIError 是服务端返回的业务错误，可能出现在 HTTP 400，也可能伴随 200。
type APIError struct {
	Type    string `json:"type"`    // 错误类别，如 bad_request_error
	Message string `json:"message"` // 具体原因，排查时优先看它
}
