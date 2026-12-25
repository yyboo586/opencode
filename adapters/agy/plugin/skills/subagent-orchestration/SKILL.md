---
name: subagent-orchestration
description: agy 启动和管理子 Agent 通用流程：弹窗选模型、复用对话、ctx 超限交接与超时兜底，用于双审/文档写入/只读检索。触发：派发或管理子 agent、双审、文档写入派发、子 agent 轮换。
---

# subagent-orchestration — 子 Agent 启动与管理（`agy` 适配版）

> 本 skill 是 `agy` 端「主 Agent 如何启动/管理子 Agent」的唯一机制源；概念、合同、预算与兜底口径与全局版一致，唯一定义在全局 references：
> - 状态文件 schema：`~/.config/opencode/skills/subagent-orchestration/references/state-file.md`
> - handoff/轮换/新 Agent：`~/.config/opencode/skills/subagent-orchestration/references/handoff.md`
> - 兜底与反例：`~/.config/opencode/skills/subagent-orchestration/references/fallback.md`
> - 启动复用/Profile 业务约束/报告/文档关系：`~/.config/opencode/skills/subagent-orchestration/references/dispatch-profiles.md`
> - OpenCode 模型池：`~/.config/opencode/skills/subagent-orchestration/references/models.md`（`agy` 用下方 `Model` 枚举）
> 业务规则在各调用方：`code-review`（双审）、`site-records` 等；与调用方冲突时机制以本 skill 为准，业务规则以调用方为准。

## 0. 触发与调用方

- `code-review`：`review` profile，启动 `reviewer-a` / `reviewer-b`（两个不同模型/家族、盲审）。
- `site-records` / 其他多份文档写入（`doc-write` profile）：启动 `self` 写文档；**默认编辑文档不启动，仅在用户显式要求启动子 Agent 时才触发**。
- 只读检索：`explore` profile，启动内置 `research`；同样按 §2 弹窗选模型并显式传 `Model`，不建任务状态文件。
- 派发前加载本 skill；调用方 skill 只写业务规则，不重复模型池/ctx/监控细节。

## 1. Profile（映射到 `agy` 工具与代理）

| profile | `TypeName` | 默认模型建议 | 推理 | 并发 | 上下文 | 复用方式 | 业务规则来源 |
|---|---|---|---|---|---|---|---|
| `review` | `reviewer-a` / `reviewer-b` | 弹框选两个**不同**模型/家族（如 `Gemini Neon (High)` 与 `Gemini Carbon (High)`） | 最高档（如 `XHigh`/`High`） | 2 并行（盲审） | 300K / 400K / 500K | 同侧 `send_message` 续传；超限轮换新 `invoke_subagent` | `code-review` |
| `doc-write` | `self` | 仅用户显式要求才启动；弹框选一个（默认 `inherit` 或 `Gemini Carbon (Medium)`） | `Medium`/`High` | 最多 1 个写者（共享台账单写者） | 300K / 400K / 500K | 同 `conversationId` 用 `send_message` 复用 | 调用方 |
| `explore` | `research`（内置只读沙箱） | 弹框选一个（默认 `flash` 或 `Gemini Hydrogen (Medium)`） | `Medium`/`High` | 只读可并行 | 只读轻量任务不强制 handoff | 可用 `send_message` 复用 | 本 skill + 调用方 |

> `Workspace` 参数：只读任务（`review` / `explore`）默认 `inherit`；如需隔离写入可用 `share` 或 `branch`（结束前必须先合并改动再 `manage_subagents(Action="kill")`）。
> 子 Agent 上下文预算按 1000K 窗口固定：**300K 软 / 400K 硬 / 500K 紧急**；主 Agent 以 **500K 为收口提示线**（见 §5）。doc-write / explore 模型预检窗口 ≥1000K。

## 2. 模型选择（必须弹框）

1. **可用模型**：使用 `invoke_subagent` 工具 schema 的 `Model` 枚举（`inherit` / `flash_lite` / `flash` / `pro` / `Gemini Neon (High|XHigh|Medium|Low)` / `Gemini Carbon (High|Medium|Low)` / `Gemini Helium (High|XHigh|Medium|Low)` / `Gemini Hydrogen (High|XHigh|Medium|Low)` / `Orchestrator (Neon|Carbon)`）。弹框选项须以工具枚举为准，不得直接照搬 `agy models` 输出中的非枚举模型。
2. **弹框（`ask_question`）**：
   - `review`：**必须一次两问**——「Reviewer A 模型」「Reviewer B 模型」，A/B 必须不同模型/家族；用户触发时已显式指定才跳过。
   - `doc-write` / `explore`：一问选模型；用户已指定则跳过。**固定默认例外**：`session` 只读读会话子 Agent 免弹框，固定用 `Gemini Helium (High)`（`TypeName="self"` + 严格只读禁令，用户指定时覆盖）。
3. **校验与落盘**：A/B 相同或不可用 → 重问；review 优先最高推理档、doc-write/explore 用中高档，缺档降一档并告知，未知 `Model` 报错。选定模型记入 `/tmp/opencode/subagent-<task-id>.json`（schema 见 `state-file.md`，`explore` 轻量任务可不落盘但仍记 `conversationId`/model）；同一任务的 follow-up / 轮换沿用，不重复弹框。
4. **必须显式传 `Model`**：不能依赖省略 `Model` 继承默认；`reviewer-a/b` 必须经本 skill 弹框选择并传 `Model`（review 首选最高推理档，doc-write/explore 中高档）。

## 3. 启动与复用

**先读 `~/.config/opencode/skills/subagent-orchestration/references/dispatch-profiles.md` §1**（直写例外、并发、派发粒度与 profile 业务约束）。

- **首次派发**：`invoke_subagent(TypeName=..., Role=..., Model=..., Prompt=..., Workspace="inherit")`，记录返回的 `conversationId`。
- **续传（follow-up）**：用 `send_message(Recipient=<conversationId>, Message=...)` 复用已有子 Agent，不重新 `invoke_subagent`。
- **并发约束**：`review` 两路独立盲审并行（禁止把 A 结论放进 B 的 prompt）；`doc-write` 最多 1 个写者，共享台账/索引永远单写者。
- **触发门禁（`doc-write`）**：默认编辑文档由主 Agent 直接完成，不启动 `doc-write` 子 Agent；仅在用户显式要求启动子 Agent 时才派发，主→子只发短任务单 + 契约 + 已有路径（不手写每步/正文，不把主新生成长文本先写临时文件再传子），仅子→主长产出或 handoff 落盘回传摘要与路径。

## 4. 任务状态文件

**先读 `~/.config/opencode/skills/subagent-orchestration/references/state-file.md`**（JSON schema、status 枚举、`hard_override` 例外、doc-write slot `W`；本平台 `session` 字段填 `conversationId`）。

## 5. 上下文预算与轮换

- **预算阈值**：300K 软（收口写 handoff）/ 400K 硬（完成当前原子操作后交接，状态记 `context-checkpoint`，新 conversation 接续，任务不失败、不标 abandoned）/ 500K 紧急（立即停止只返 handoff）；主 Agent 达到 500K 收口当前段并给接手提示词。
- 查询子 Agent 上下文与进度：

```bash
python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py summary <conversationId>
```

- 轮换/不压缩/handoff 落盘/`hard_override`（>400K 上限 700K、600K 前 handoff）/旧会话定点查询（`agy_session.py turn` / `raw <conversationId> <step_index>`）见 `handoff.md` 与 `state-file.md`。

### 5.1 handoff 合同

**先读 `~/.config/opencode/skills/subagent-orchestration/references/handoff.md`**（合同字段/模板与全局一致；本平台 `conversationId` 对应 sessionID，旧会话定点查询用 `agy_session.py turn` / `raw`）。

## 6. 监控与兜底

- **响应式唤醒**：`invoke_subagent` 在后台运行，完成或阻塞时自动发消息唤醒主 Agent；**禁止 sleep / 轮询**，等待期间主 Agent 处理非重叠工作（范围、画像、P0/P1 复现）。
- **监控与异常**：查看活跃子 Agent 用 `manage_subagents(Action="list")`；异常卡死先跑一次 `agy_session.py summary <cid>` 取证，必要时 `manage_subagents(Action="kill", ConversationIds=[...])` 后按 handoff 重起。
- **兜底细则/反例先读 `~/.config/opencode/skills/subagent-orchestration/references/fallback.md`**：模型不可用/立即失败同 slot 换备选模型重派（review 保持 A/B 不同）；review 两路拿不到不同模型用任意两个不同可用模型，都不行停下问用户；自定义 `reviewer-a/b` 不可用可退回 `research`（纯静态只读沙箱，注意无网络）并在报告注明；超时约 10 分钟只查一次 summary，卡住标 `abandoned` 新 conversation 继续；review 长跑 ≥10 分钟主动查一次 summary/300K 收口；只在子 Agent 返回后做 diff/一致性校验。

## 7. Profile 业务约束与报告

**先读 `~/.config/opencode/skills/subagent-orchestration/references/dispatch-profiles.md`**（Profile 业务约束/报告/文档关系）；本平台报告表：`slot | model | conversationId | ctx_start | ctx_end | rotations | status`，轮换/兜底记录原因 + 接替 conversation。
