# 子 Agent 模型池

> 本文件是模型池的唯一真相源。启动前用 `opencode models` 预检；只列实际可用的模型。
> `subagent-orchestration` 的 profile 默认/备用顺序按本表。`reviewer-a` / `reviewer-b` agent 不设 `model`；review / doc-write / explore 都必须经本 skill 弹框选择并显式传 `model`，本表是唯一默认来源。

## 可选模型（按 provider）

| provider | model | 说明 |
|---|---|---|
| Ollama | `ollama-cloud/deepseek-v4.1-flash:1214` | DeepSeek V4.1 Flash 1214 |
| Ollama | `ollama-cloud/glm-5.3-flash` | GLM 5.3 Flash |
| opencode-go | `opencode-go/deepseek-v4.1-flash` | DeepSeek V4.1 Flash 1214 |
| opencode-go | `opencode-go/glm-5.3-flash` | GLM 5.3 Flash |
| zhipuai-coding-plan | `zhipuai-coding-plan/glm-5.3-flash` | GLM 5.3 Flash |

> 所有池模型的 variants：`low` / `high` / `max`（以 `models` 工具为准）。review 用 `#max`，doc-write / explore 用 `#high`。

## review（双审）

| 池位 | model | 说明 |
|---|---|---|
| 默认 A | `ollama-cloud/deepseek-v4.1-flash:1214#max` | DeepSeek V4.1 Flash 1214；推理 max |
| 默认 B | `ollama-cloud/glm-5.3-flash#max` | GLM 5.3 Flash；与 A 不同家族；推理 max |
| 备用 A | `opencode-go/deepseek-v4.1-flash#max` | DeepSeek V4.1 Flash 1214；推理 max |
| 备用 B | `opencode-go/glm-5.3-flash#max` | GLM 5.3 Flash；推理 max |
| 备用 B2 | `zhipuai-coding-plan/glm-5.3-flash#max` | GLM 5.3 Flash；推理 max |

## doc-write（文档写入）

| 池位 | model | 说明 |
|---|---|---|
| 默认 | `opencode-go/glm-5.3-flash#high` | 默认写作模型；推理 high |
| 备用 1 | `ollama-cloud/glm-5.3-flash#high` | GLM 5.3 Flash（Ollama）；推理 high |
| 备用 2 | `opencode-go/deepseek-v4.1-flash#high` | DeepSeek V4.1 Flash 1214；推理 high |
| 备用 3 | `ollama-cloud/deepseek-v4.1-flash:1214#high` | DeepSeek V4.1 Flash 1214（Ollama）；推理 high |
| 备用 4 | `zhipuai-coding-plan/glm-5.3-flash#high` | GLM 5.3 Flash（zhipuai）；推理 high |

## explore（只读检索）

| 池位 | model | 说明 |
|---|---|---|
| 默认 | `ollama-cloud/deepseek-v4.1-flash:1214#high` | 默认只读检索模型；推理 high |
| 备用 1 | `opencode-go/deepseek-v4.1-flash#high` | DeepSeek V4.1 Flash 1214；推理 high |
| 备用 2 | `opencode-go/glm-5.3-flash#high` | GLM 5.3 Flash；推理 high |
| 备用 3 | `ollama-cloud/glm-5.3-flash#high` | GLM 5.3 Flash（Ollama）；推理 high |
| 备用 4 | `zhipuai-coding-plan/glm-5.3-flash#high` | GLM 5.3 Flash（zhipuai）；推理 high |

> 预检：explore / doc-write 模型窗口必须 ≥1000K；全局阈值按 1000K 计算（300K 软 / 400K 硬 / 500K 紧急）。窗口不足的模型不派单，或由主 Agent 显式降级并记录。

## 推理强度

- review A/B（含备用）：`#max`。
- `session` 只读读会话子 Agent（免弹框固定默认）：`ollama-cloud/deepseek-v4.1-flash:1214#max`（备用 `opencode-go/deepseek-v4.1-flash#max`；用户显式指定时覆盖）。
- doc-write / 其余 explore（含备用）：`#high`。
- 主 Agent：默认 `#max`，由会话 `/models` 选择；root `model` 不保留 variant，本 skill 不改主 Agent。
- variant 必须在模型的 variants 列表里；当前池模型都支持 `low/high/max`，未知 variant 会报错，不猜。

## 规则

1. review 的 A/B 必须不同 model id，优先不同 provider/家族；选同个就重问。
2. 启动前预检：`opencode models | grep -Fx '<provider/model>'` 检查模型，variant 用 `models` 工具确认；不可用按同 profile 备用顺序替换并告知（review max 不可用回 high，doc / explore high 不可用回 low）。
3. 用户可在弹框输入池外模型；先预检，不可用就请用户重选。
4. 选过的模型记入任务状态（explore 记录 sessionID/model）；后续 follow-up / 轮换沿用，不重复弹框。
5. 别名：DeepSeek V4.1 Flash → Ollama `ollama-cloud/deepseek-v4.1-flash:1214` / opencode-go `opencode-go/deepseek-v4.1-flash`（显示名 DeepSeek V4.1 Flash 1214）；GLM 5.3 Flash → 对应 provider 的 `glm-5.3-flash`（review 默认 `ollama-cloud/glm-5.3-flash`，doc 默认 `opencode-go/glm-5.3-flash`）。
