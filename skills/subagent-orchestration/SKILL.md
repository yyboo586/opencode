---
name: subagent-orchestration
description: 主 Agent 启动、选模型、复用、轮换、监控子 Agent 的机制唯一源：模型池选择弹框、会话复用/轮换、40K/50K 上下文预算、任务状态文件、超时/模型不可用兜底、并发与校验时机；含 review 与 doc-write 两个 profile。触发：派发子 agent / 管理子 agent / 双审 / 文档写入派发 / 上下文切换 / 子 agent 轮换。
---

# subagent-orchestration — 子 Agent 启动与管理

> 本 skill 是「主 Agent 如何启动/管理子 Agent」的唯一机制源；业务规则在各调用方：`code-review`（双审）、`site-records`（网点记录）等。
> 模型池唯一真相源：`references/models.md`。派发前先读模型池；本 skill 与调用方冲突时，机制以本 skill 为准，业务规则以调用方为准。

## 0. 触发与调用方

- `code-review`：`review` profile，启动 `reviewer-a` / `reviewer-b`（两个不同模型、盲审）。
- `site-records` / 其他多份文档写入：`doc-write` profile，启动 `general` 写文档。
- 只读检索用内置 `explore`（不走本 skill 的模型选择/状态）。
- 派发前加载本 skill；调用方 skill 只写业务规则，不重复模型池/ctx/监控细节。

## 1. Profile

| profile | 子 Agent | 模型选择 | 并发 | 上下文 | 复用 | 业务规则来源 |
|---|---|---|---|---|---|---|
| `review` | `reviewer-a` / `reviewer-b` | 弹框选两个，必须不同 | 2 并行 | 40K 软 / 50K 硬 | 同侧轮换（A→A2） | `code-review` |
| `doc-write` | `general` | 弹框选一个，每任务一次 | 1 个写者（共享台账单写者） | 40K 软 / 50K 硬 | 同 `sessionID` 复用；超限轮换沿用同模型 | 调用方（如 `site-records`） |

## 2. 模型选择（弹框）

1. **预检**：`opencode models`（timeout 30s），按 `references/models.md` 过滤出可用模型；缺的按同 profile 备用顺序补位。
2. **弹框**（`question` 工具）：
   - `review`：一次两问——「Reviewer A 模型」「Reviewer B 模型」；选项放该 profile 的可用模型（默认 A/B 排最前并标建议），允许自由输入；用户触发时已给 `A=... B=...` 则跳过。
   - `doc-write`：一问——「文档写入模型」；默认按 `references/models.md` 的 doc-write 默认排最前；用户已指定则跳过。
3. **校验**：review 的 A/B 必须不同 model id；相同或不可用 → 重问（或按备用顺序替换并告知）。doc-write 的模型不可用 → 按备用顺序替换并告知。
4. **落盘**：选中的模型写入任务状态文件（§4）；同一任务的 follow-up、轮换不再弹框。
5. **不省略 `model`**：`subagent` 省略 `model` 会继承主 Agent 模型；`reviewer-a/b` 的 agent 默认模型只作兜底，实际以弹框结果为准（`subagent(agent=..., model=...)` 覆盖 agent frontmatter 已实测）。

## 3. 启动与复用

- 首次派发：`subagent(agent=..., model=<选中的 model>, prompt=...)`；记录返回的 `sessionID`。
- follow-up：`subagent(sessionID=<同一 sessionID>, prompt=...)`；不传新 `model`，不再弹框。
- 并发：review 两路并行；doc-write 同时最多 1 个写者（第二个任务排队或合并），共享台账/索引永远单写者。
- 派发粒度：一次把当前要写的全部文件/当前审阅范围交给同一任务，不按 gate 拆成多次。
- 不派发例外（doc-write）：单文件、≤3 处 edit、且本轮没有下一段命令要给时，主 Agent 直接写。
- 业务 prompt 模板在调用方 skill；本 skill 只负责模型/会话/状态层。

## 4. 任务状态文件

路径：`/tmp/opencode/subagent-<task-id>.json`（主 Agent 维护；不写仓库/记忆）。

```json
{
  "task": "review-20261215-code-review-skill",
  "profile": "review",
  "slots": {
    "A": {"model": "ollama-cloud/deepseek-v4.1-flash:1017", "session": "ses_...", "ctx": 12000, "status": "running", "rotations": 0},
    "B": {"model": "ollama-cloud/glm-5.3-flash", "session": "ses_...", "ctx": 8000, "status": "running", "rotations": 0}
  }
}
```

- `status`: `running` / `done` / `context-rotate` / `model-unavailable` / `abandoned` / `blocked`。
- 每次收到子 Agent 结果或轮换/兜底后更新；主 Agent 在报告里引用它。
- `doc-write` 只有一个 slot（`W`）；模型选择记在 `model`，session 复用记在 `session`。

## 5. 上下文预算与轮换

- 子 Agent 开始、每批文件后、最终报告前运行：

```bash
python3 ~/.config/opencode/skills/session/scripts/session.py summary "$OPENCODE_SESSION_ID" | grep -E '^\| [0-9]+ ' | tail -1
```

  读最后一行 `ctx` 列（如 `53.7k`），在状态行报 `ctx / 已审 / 剩余`。
- **40K 软**：停止开新文件/新范围，输出 handoff（≤4KB）：已审文件、P0–P3 发现 + 证据、未审范围、未决问题、`ctx`；由主 Agent 落盘 `/tmp/opencode/subagent-<task-id>-<slot>-handoff-<n>.md`。
- **50K 硬**：立即停止，只返回 handoff，不再审/不再写。
- 主 Agent 轮换：起**新 session**（不带旧 sessionID），沿用同一 slot 已选模型 + handoff 路径 + 剩余范围；A 的 handoff 只给 A2，B 的只给 B2；doc-write 的 handoff 只给同一写者新会话。更新状态文件 `rotations`。
- 主 Agent 可随时用 `session.py summary <子 sessionID>` 查子 Agent 的模型/ctx（只读）。

## 6. 监控与兜底

- 启动前预检模型；启动后记录 sessionID。
- 后台结果为主：主 Agent 在等待期间继续自己的非重叠工作（范围界定、画像、P0/P1 复现、现场判断、下一段命令）；**不 sleep、不轮询**。
- 收到结果：
  - `done` → 交调用方业务裁决/校验；
  - `context-rotate` → 按 §5 起新 session 接续；
  - `model-unavailable` / 子 Agent 立即失败 → 同 slot 换 `references/models.md` 的备用模型重派；review 两路都拿不到不同模型 → 用任意两个不同可用模型；都不可用 → 停止并问用户；
  - `blocked` → 按子 Agent 报告的缺证据/矛盾处理，不自行猜。
- 超时（约 10 分钟无结果）：只查一次 `session.py summary <sessionID>` 看最后一步/ctx；卡住 → 标 `abandoned`，起新 session（同模型 + handoff）继续；不循环等待。
- 校验时机：主 Agent 只在子 Agent 返回后做 diff/一致性校验，不在写的过程中校验。

## 7. Profile 业务约束

### `review`

- 两路独立盲审：不把 A 的结论写进 B 的 prompt，A/B 不读彼此报告；差异裁决由主 Agent 做。
- 每次审核的模型弹框、ctx/轮换、监控按本 skill；盲审/范围/画像/报告格式按 `code-review` skill。
- 子 Agent 只读；不得写文件（reviewer 权限已 deny）。

### `doc-write`

- 只写文档：子 Agent 不执行现场命令、不改脚本/配置/kit、不 commit/push、不写密码/token/DSN 口令；不删除，改动用 edit 追加/替换。
- 任务说明必须给全：站点/阶段/时间、事实/证据、目标文件、模板/先例、完成判据；结论/异常定性由主 Agent 先定，子 Agent 只落字；缺证据/矛盾就停，不自行推断。
- 并发上限 1；共享台账/索引单写者；优先复用同一 sessionID；返回后主 Agent 做 diff/一致性校验。
- 单文件、≤3 处 edit、且本轮没有下一段命令要给时，主 Agent 直接写，不派发。
- 上下文预算/轮换按 §5；轮换时 handoff 必须含已写文件、待写文件、证据状态、未决问题。

## 8. 报告

- 主 Agent 在最终报告附「子 Agent 运行」表（或调用方的运行表）：

| slot | model | session | ctx_start | ctx_end | rotations | status |
|---|---|---|---|---|---|---|

- 轮换/兜底记录：原因 + 接替 session。`code-review` 的「审核运行」表按此格式。

## 9. 反例

- 两个 reviewer 用同一模型 / 同一 provider 同家族（盲区相关）。
- 弹框只问一次却在每次 follow-up 重问；或换模型时不告知。
- 子 Agent 上下文 70K 还在跑；或主 Agent 不查 ctx 直接收报告。
- 主 Agent sleep/轮询；或子 Agent 没返回就一直等，不做自己的复核。
- 写文档子 Agent 超过 1 个并发写共享台账。
- 省略 `model` 继承主 Agent 模型。
- 子 Agent 读另一侧报告，破坏盲审。

## 10. 与其他文档的关系

| 文档 | 职责 |
|---|---|
| 本 skill | 模型池/弹框/会话/ctx/监控/兜底/并发机制 |
| `references/models.md` | 模型池唯一真相源 |
| `code-review` skill | 双审业务规则（范围/画像/盲审/裁决/报告） |
| `site-records` skill | 网点记录业务规则；多份记录派发按本 skill `doc-write` |
| `AGENTS.md` §4 | 触发 + 指针 |
| `session` skill | `summary`/`step` 的 `ctx` 读取口径 |
