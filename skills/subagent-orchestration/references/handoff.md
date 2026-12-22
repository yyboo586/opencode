# handoff 合同、轮换与新 Agent 启动

> 主 Agent 到达 300K/400K/500K 或轮换/接手前必读；本文件是 handoff 合同、轮换、不压缩与新 Agent 启动协议的唯一真相源。状态文件字段见 `references/state-file.md`；监控/兜底见 `references/fallback.md`。
> 平台字段对应：OpenCode 用 `sessionID` 与 `session.py`；`agy` 用 `conversationId` 与 `agy_session.py`（命令见 agy 适配版 SKILL）。旧会话定点查询：OpenCode `session.py turn <old_session> <轮次>` / `step <old_session> <消息序号>`；`agy` 对应 `agy_session.py turn <conversationId> <轮次>` / `raw <conversationId> <step_index>`（或 `context`）。

## 1. 上下文预算与轮换细则

- **300K 软（收口）**：停止开新文件/新范围；收尾当前文件/批次；开始写 handoff。handoff 是结构化交接单，不是压缩摘要：任务范围、已完成文件 + 路径、待改文件、关键决定、验证状态、未决问题、源文件/日志指针、`ctx`；由主 Agent 落盘 `/tmp/opencode/subagent-<task-id>-<slot>-handoff-<n>.md`。
- **400K 硬（强制交接）**：只完成当前原子编辑/校验，不再读新文件；返回 handoff；状态记 `context-checkpoint`。主 Agent 起新 session（同模型 + handoff + 剩余范围）继续；**任务不失败、不标 abandoned**。
- **500K 紧急**：立即停止，只返回 handoff；不再调工具；留给 provider 截断的余量已经很小。
- **hard_override（例外）**：单个原子步骤确需 >400K 时，主 Agent 在状态文件记 `hard_override`（上限 700K）和理由；仍要在 600K 前写 handoff。不得把 override 当常态。
- **不压缩**：handoff 只写结构化状态和源文件/日志指针；下一 session 重新读需要的文件。不要用摘要替代源文件。
- 主 Agent 轮换：起**新 session**（不带旧 sessionID），沿用同一 slot 已选模型 + handoff 路径 + 剩余范围；A 的 handoff 只给 A2，B 的只给 B2；doc-write 的 handoff 只给同一写者新会话。更新状态文件 `rotations` 和 `handoff`。
- 主 Agent 可随时用 `session.py summary <子 sessionID>` 查子 Agent 的模型/ctx（只读）；`agy` 用 `agy_session.py summary <conversationId>`。

## 2. handoff 合同（§5.1）

- handoff 是**交接单，不是摘要**；必须含：
  - `old_session` + `key_turns`：旧 session ID，以及关键决定对应的 `turn` / `step` 编号，供新 session 定点查询；
  - 任务范围、当前批次、已完成文件（路径 + 行数 + 哈希/状态）、待改文件、下一批；
  - 关键决定 + 证据指针（文件 / `reports/*.log` / 命令输出）、验证状态（命令 + 结果）、未决问题；
  - 工作区状态（staged/unstaged、禁止 `git add/commit`、不要 revert）、不可动文件/受保护节；
  - `ctx` 与预算档位（300K 软 / 400K 硬 / 500K 紧急）。
- handoff 不写密码/token/私钥/DSN 口令；不复制大段原文，只写指针。
- 主 Agent 派发前先核对 handoff 列出的文件/行数/指针是否存在；不一致先修 handoff，不把错误交给新 Agent。

## 3. 新 Agent 启动协议（§5.2）

- 先读 handoff + 主 Agent 提示词，再读模板/规则；**提示词只做派单**，细节以 handoff 和源文件为准。
- 改任何文件前先 **reconcile**：
  - `git status --porcelain`、`git diff --stat`；
  - handoff 列出的文件行数/哈希/章节；
  - `reports/*` 指针 `test -f`；
  - 受保护节与 HEAD 逐字比对。
- 不一致/缺证据 → 停止报告；不猜、不继续写。
- 旧会话只做**定点查询**：`session.py turn <old_session> <轮次>` / `step <old_session> <消息序号>`；不读 `raw --full`，不把旧会话全文灌入上下文。
- 查询结论写回 handoff/状态文件，再继续。
- 主 Agent 的提示词只写：本批范围、禁止项、handoff/模板/skill 路径、先 reconcile；不要重复全部状态。
