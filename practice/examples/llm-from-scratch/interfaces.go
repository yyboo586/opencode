package main

type LLMRequest struct {
	Model               string    `json:"model"`
	Messages            []Message `json:"messages"`
	MaxCompletionTokens int       `json:"max_completion_tokens"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type LLMResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			// Content 用 *string 的原因：模型只请求工具时它是 null，用 string 会静默变成 ""，分不清“空回答”和“没有回答”
			Content *string `json:"content"`
			Role    string  `json:"role"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}
