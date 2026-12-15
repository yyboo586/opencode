# 子 Agent 模型池

> 本文件是模型池的唯一真相源。启动前用 `opencode models` 预检；只列实际可用的模型。
> `subagent-orchestration` 的 profile 默认/备用顺序按本表。`reviewer-a` / `reviewer-b` agent 定义里的 `model` 只是兜底默认，值与 review 默认对保持一致；实际模型由弹框结果传入。

## 可选模型（按 provider）

| provider | model | 说明 |
|---|---|---|
| Ollama | `ollama-cloud/deepseek-v4.1-flash:1017` | DeepSeek V4.1 Flash |
| Ollama | `ollama-cloud/glm-5.3-flash` | GLM 5.3 Flash |
| opencode-go | `opencode-go/deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1214 |
| opencode-go | `opencode-go/glm-5.3-flash` | GLM 5.3 Flash |
| zhipuai-coding-plan | `zhipuai-coding-plan/glm-5.3-flash` | GLM 5.3 Flash |

## review（双审）

| 池位 | model | 说明 |
|---|---|---|
| 默认 A | `ollama-cloud/deepseek-v4.1-flash:1017` | DeepSeek V4.1 Flash |
| 默认 B | `ollama-cloud/glm-5.3-flash` | GLM 5.3 Flash；与 A 不同家族 |
| 备用 A | `opencode-go/deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1214 |
| 备用 B | `opencode-go/glm-5.3-flash` | GLM 5.3 Flash |
| 备用 B2 | `zhipuai-coding-plan/glm-5.3-flash` | GLM 5.3 Flash |

## doc-write（文档写入）

| 池位 | model | 说明 |
|---|---|---|
| 默认 | `opencode-go/glm-5.3-flash` | 默认写作模型 |
| 备用 1 | `ollama-cloud/glm-5.3-flash` | GLM 5.3 Flash（Ollama） |
| 备用 2 | `opencode-go/deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1214 |
| 备用 3 | `ollama-cloud/deepseek-v4.1-flash:1017` | DeepSeek V4.1 Flash（Ollama） |
| 备用 4 | `zhipuai-coding-plan/glm-5.3-flash` | GLM 5.3 Flash（zhipuai） |

## 规则

1. review 的 A/B 必须不同 model id，优先不同 provider/家族；选同个就重问。
2. 启动前预检：`opencode models | grep -Fx '<provider/model>'`；不可用按同 profile 备用顺序替换并告知。
3. 用户可在弹框输入池外模型；先预检，不可用就请用户重选。
4. 选过的模型记入任务状态；后续 follow-up / 轮换沿用，不重复弹框。
5. 别名：DeepSeek V4.1 Flash → Ollama `ollama-cloud/deepseek-v4.1-flash:1017` / opencode-go `opencode-go/deepseek-v4.1-flash`（显示名 DeepSeek V4.1 Flash 1214）；GLM 5.3 Flash → 对应 provider 的 `glm-5.3-flash`（review 默认 `ollama-cloud/glm-5.3-flash`，doc 默认 `opencode-go/glm-5.3-flash`）。
