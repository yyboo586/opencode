---
name: subagent-orchestration
description: 主 Agent 在 Antigravity CLI (agy) 中启动、选模型、复用、轮换、监控子 Agent 的机制唯一源：模型选择弹框、conversationId 复用/轮换、300K/400K/500K 上下文预算、任务状态文件、超时/不可用兜底、并发与校验时机；含 review / doc-write / explore 三个 profile。触发：派发子 agent / 管理子 agent / 双审 / 文档写入派发 / 只读检索派发 / 上下文切换 / 子 agent 轮换。
---

# subagent-orchestration — 子 Agent 启动与管理（`agy` 适配版）

> 本 skill 是 `agy` 端「主 Agent 如何启动/管理子 Agent」的唯一机制源；业务规则在各调用方：`code-review`（双审）、`site-records` 等。

## 1. Profile（映射到 `agy` 工具与代理）

| profile | `TypeName` | 默认模型建议 | 并发 | 复用方式 | 业务规则来源 |
|---|---|---|---|---|---|
| `review` | `reviewer-a` / `reviewer-b` | 弹框选两个**不同**模型（如 `Gemini Neon (High)` 与 `Gemini Carbon (High)`） | 2 并行（盲审） | 同侧 `send_message` 续传；超限轮换新 `invoke_subagent` | `code-review` |
| `doc-write` | `self` | 弹框选一个（默认 `inherit` 或 `Gemini Carbon (Medium)`） | 最多 1 个写者（共享台账单写者） | 同 `conversationId` 用 `send_message` 复用 | 调用方 |
| `explore` | `research`（内置只读沙箱） | 弹框选一个（默认 `flash` 或 `Gemini Hydrogen (Medium)`） | 只读可并行 | 可用 `send_message` 复用 | 本 skill + 调用方 |

> `Workspace` 参数：只读任务（`review` / `explore`）默认 `inherit`；如需隔离写入可用 `share` 或 `branch`（结束前必须先合并改动再 `manage_subagents(Action="kill")`）。

## 2. 模型选择（必须弹框）

1. **可用模型**：使用 `invoke_subagent` 的 `Model` 枚举（`inherit` / `flash_lite` / `flash` / `pro` / `Gemini Neon (High|XHigh|Medium|Low)` / `Gemini Carbon (High|Medium|Low)` / `Gemini Hydrogen (High|Medium|Low)` / `Orchestrator (Neon|Carbon)`），需要核对可用性时运行 `agy models`。
2. **弹框（`ask_question`）**：
   - `review`：**必须一次两问**——「Reviewer A 模型」「Reviewer B 模型」，A/B 必须不同模型/家族；用户触发时已显式指定才跳过。
   - `doc-write` / `explore`：一问选模型；用户已指定则跳过。
3. **落盘**：选定模型记入 `/tmp/opencode/subagent-<task-id>.json`（`explore` 轻量任务可不落盘）；同一任务的 follow-up / 轮换沿用，不重复弹框。

## 3. 启动、复用与并发

- **首次派发**：`invoke_subagent(TypeName=..., Role=..., Model=..., Prompt=..., Workspace="inherit")`，记录返回的 `conversationId`。
- **续传（follow-up）**：用 `send_message(Recipient=<conversationId>, Message=...)` 复用已有子 Agent，不重新 `invoke_subagent`。
- **并发约束**：`review` 两路独立盲审并行（禁止把 A 结论放进 B 的 prompt）；`doc-write` 最多 1 个写者，共享台账/索引永远单写者。
- **直写例外（`doc-write`）**：仅 1 个文件且 ≤3 处编辑且本轮无后续现场命令时可由主 Agent 直接写。

## 4. 任务状态文件与上下文预算

- 状态文件路径：`/tmp/opencode/subagent-<task-id>.json`（结构与 OpenCode 版一致：`task` / `profile` / `ctx_soft: 300000` / `ctx_hard: 400000` / `ctx_emergency: 500000` / `slots`）。
- 查询子 Agent 上下文与进度：
  ```bash
  python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py summary <conversationId>
  ```
- **预算阈值**：300K 软（停止开新文件、准备 handoff）/ 400K 硬（完成当前原子操作后交接）/ 500K 紧急（立即停止只返 handoff）。主 Agent 达到 500K 时收口当前段并给接手提示词。
- **handoff 合同**：交接单落盘 `/tmp/opencode/subagent-<task-id>-<slot>-handoff-<n>.md`，只写结构化状态与文件/行号/证据指针，不压缩原文、不写凭据。轮换时新 `invoke_subagent` 沿用同侧模型 + handoff 路径 + 剩余范围。

## 5. 监控与兜底

- **响应式唤醒**：`invoke_subagent` 在后台运行，完成或阻塞时自动发消息唤醒主 Agent；**禁止 sleep / 轮询**，等待期间主 Agent 处理非重叠工作（范围、画像、P0/P1 复现）。
- 查看活跃子 Agent：`manage_subagents(Action="list")`；确认异常卡死时先跑一次 `agy_session.py summary <cid>` 取证，必要时 `manage_subagents(Action="kill", ConversationIds=[...])` 后按 handoff 重起。
- 模型不可用/失败：同 slot 换备选模型重派（`review` 保持 A/B 不同）；若自定义 `reviewer-a/b` 不可用，可退回 `research`（纯静态审阅，注意无网络）并在报告注明。

## 6. 报告格式

主 Agent 在最终报告附「子 Agent 运行」表：

| slot | model | conversationId | ctx_end | rotations | status |
|---|---|---|---|---|---|
