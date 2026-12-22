# 启动复用、Profile 业务约束与报告

> 主 Agent 派发/复用子 Agent、处理各 profile 业务约束与写报告前必读；本文件是这些规则的唯一真相源。模型选择见 `SKILL.md` §2，模型池见 `references/models.md`，状态文件见 `references/state-file.md`，handoff 见 `references/handoff.md`，兜底见 `references/fallback.md`。
> 平台对应：OpenCode 用 `subagent(...)` / `sessionID`；`agy` 对应 `invoke_subagent(...)` / `send_message(...)` / `conversationId`（平台命令见 agy 适配版 SKILL）。

## 1. 启动与复用

- 首次派发：`subagent(agent=..., model=<选中的 model>, prompt=...)`；记录返回的 `sessionID`。
- follow-up：`subagent(agent=..., description=..., sessionID=<同一 sessionID>, prompt=...)`；不传 `model`，不再弹框。
- 并发：review 两路并行；doc-write 同时最多 1 个写者（第二个任务排队或合并），共享台账/索引永远单写者。
- 派发粒度：一次把当前要写的全部文件/当前审阅范围交给同一任务，不按 gate 拆成多次。
- 不派发例外（doc-write）：仅 1 个文件且 ≤3 处 edit、且本轮没有下一段命令要给时，主 Agent 直接写；多文件 / 批量文档即使本轮无后续命令也走 doc-write 子 Agent（按 `references/handoff.md` 收口/新会话）；主 Agent 直写文档前记 ctx，接近 300K 即停止转交。
- 业务 prompt 模板在调用方 skill；本 skill 只负责模型/会话/状态层。

## 2. Profile 业务约束

### `review`

- 两路独立盲审：不把 A 的结论写进 B 的 prompt，A/B 不读彼此报告；差异裁决由主 Agent 做。
- 推理默认 `#max`；换模型保持 `#max`；模型不支持 max 时回 `#high` 并在报告注明。
- 每次审核的模型弹框、ctx/轮换、监控按本 skill；盲审/范围/画像/报告格式按 `code-review` skill。
- 子 Agent 只读；不得写文件（reviewer 权限已 deny）。

### `doc-write`

- 推理默认 `#high`；不做 `#max`（写作按主 Agent 定稿落字，max 只会增加成本/过度改写）。
- 只写文档：子 Agent 不执行现场命令、不改脚本/配置/kit、不 commit/push、不写密码/token/DSN 口令；不删除，改动用 edit 追加/替换。
- 任务说明必须给全：站点/阶段/时间、事实/证据、目标文件、模板/先例、完成判据；结论/异常定性由主 Agent 先定，子 Agent 只落字；缺证据/矛盾就停，不自行推断。
- 派单约束冲突 / 优先级不明时必须停下上报，不自行取舍。
- 任务说明必须写明先加载调用方 skill 名（如 `site-records`）；doc-write 子 Agent 首步加载调用方 skill。
- 并发上限 1；共享台账/索引单写者；优先复用同一 sessionID；返回后主 Agent 做 diff/一致性校验。
- 直写例外按本文件 §1（仅 1 个文件且 ≤3 处 edit、且本轮没有下一段命令要给）；多文件 / 批量文档即使本轮无后续命令也派 doc-write 子 Agent。
- 审核后的多文件修正一律写修复清单回原 `sessionID` follow-up；自检：本轮 edit 文件 >1 → 改派子 Agent。
- 上下文预算/轮换按 `references/handoff.md`；handoff 按该文件 §2，轮换后新 session 先按该文件 §3 reconcile；提示词只做派单，细节以 handoff 和源文件为准。

### `explore`

- 只读检索/审核辅助：不写文件、不 commit/push；prompt 只给检索范围、证据要求、输出格式。
- 每次新派发（不含同一 sessionID 的 follow-up）先按 `SKILL.md` §2 弹窗选模型，并显式传 `model`；不建任务状态文件，最终报告记录 `sessionID`/model。
- 上下文预算按 `SKILL.md` §5 阈值；只读轻量任务不强制 handoff/轮换。

## 3. 报告

- 主 Agent 在最终报告附「子 Agent 运行」表（或调用方的运行表）：

| slot | model | session | ctx_start | ctx_end | rotations | status |
|---|---|---|---|---|---|---|

- 轮换/兜底记录：原因 + 接替 session。`code-review` 的「审核运行」表按此格式；`agy` 平台可把 `session` 列写为 `conversationId`。

## 4. 与其他文档的关系

| 文档 | 职责 |
|---|---|
| 本 skill | 模型池/弹框/会话/ctx/监控/兜底/并发机制 |
| `references/models.md` | 模型池唯一真相源 |
| `code-review` skill | 双审业务规则（范围/画像/盲审/裁决/报告） |
| `site-records` skill | 网点记录业务规则；多份记录派发按本 skill `doc-write` |
| `AGENTS.md` §4 | 触发 + 指针 |
| `session` skill | `summary`/`step` 的 `ctx` 读取口径 |
