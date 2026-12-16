---
name: subagent-orchestration
description: 主 Agent 启动、选模型、复用、轮换、监控子 Agent 的机制唯一源：模型池选择弹框、会话复用/轮换、300K/400K/500K 上下文预算（全局 1000K 窗口）、任务状态文件、超时/模型不可用兜底、并发与校验时机；含 review / doc-write / explore 三个 profile。触发：派发子 agent / 管理子 agent / 双审 / 文档写入派发 / 只读检索派发 / 上下文切换 / 子 agent 轮换。
---

# subagent-orchestration — 子 Agent 启动与管理

> 本 skill 是「主 Agent 如何启动/管理子 Agent」的唯一机制源；业务规则在各调用方：`code-review`（双审）、`site-records`（网点记录）等。
> 模型池唯一真相源：`references/models.md`。派发前先读模型池；本 skill 与调用方冲突时，机制以本 skill 为准，业务规则以调用方为准。

## 0. 触发与调用方

- `code-review`：`review` profile，启动 `reviewer-a` / `reviewer-b`（两个不同模型、盲审）。
- `site-records` / 其他多份文档写入：`doc-write` profile，启动 `general` 写文档。
- 只读检索：`explore` profile，启动内置 `explore`；**同样按 §2 弹窗选模型并显式传 `model`**，不建任务状态文件（轻量只读任务）。
- 派发前加载本 skill；调用方 skill 只写业务规则，不重复模型池/ctx/监控细节。

## 1. Profile

| profile | 子 Agent | 模型选择 | 推理 | 并发 | 上下文 | 复用 | 业务规则来源 |
|---|---|---|---|---|---|---|---|
| `review` | `reviewer-a` / `reviewer-b` | 弹框选两个，必须不同 | `#max` | 2 并行 | 300K / 400K / 500K | 同侧轮换（A→A2） | `code-review` |
| `doc-write` | `general` | 弹框选一个，每任务一次 | `#high` | 1 个写者（共享台账单写者） | 300K / 400K / 500K | 同 `sessionID` 复用；超限轮换沿用同模型 | 调用方（如 `site-records`） |
| `explore` | `explore`（内置只读） | 弹框选一个，每任务一次 | `#high` | 只读任务可并行 | 只读轻量任务不强制 handoff | 可按需复用 `sessionID` | 本 skill + 调用方任务 prompt |

> 子 Agent 上下文预算按 1000K 窗口固定：**300K 软 / 400K 硬 / 500K 紧急**；主 Agent 的收口提示线见 §5。doc-write / explore 模型预检窗口 ≥1000K。
> 推理强度：review 默认 `#max`；doc-write / explore 默认 `#high`；主 Agent 默认 `#max`，由会话 `/models` 选择（本 skill 不改主 Agent 模型）。variant 必须在模型的 variants 列表（池模型均支持 low/high/max），未知 variant 报错。

## 2. 模型选择（弹框）

1. **预检**：`opencode models`（timeout 30s），按 `references/models.md` 过滤出可用模型；缺的按同 profile 备用顺序补位。doc-write / explore 模型窗口必须 ≥1000K（全局阈值按 1000K 计算）；不满足不派单，或由主 Agent 显式降级并记录。
2. **弹框**（`question` 工具）：
   - `review`：**必须弹框**；一次两问——「Reviewer A 模型」「Reviewer B 模型」；选项放该 profile 的可用模型（默认 A/B 带 `#max` 排最前并标建议），允许只改一侧、换档或自由输入；用户触发时已给 `A=... B=...` 才跳过。
   - `doc-write`：一问——「文档写入模型」；默认按 `references/models.md` 的 doc-write 默认（`#high`）排最前；用户已指定则跳过。
   - `explore`：一问——「Explore 模型」；默认按 `references/models.md` 的 explore 默认（`#high`）排最前，允许换档或自由输入；用户已指定则跳过。
3. **校验**：review 的 A/B 必须不同 model id；相同或不可用 → 重问。variant 必须在模型的 variants 列表（当前池均支持 low/high/max）；review `#max` 不可用回 `#high`，doc / explore `#high` 不可用回 `#low`，并告知。
4. **落盘**：选中的模型写入任务状态文件（§4）；explore 只读轻量任务不建状态文件，但记录 `sessionID`/model；同一任务的 follow-up、轮换不再弹框。
5. **必须显式传 `model`（含 variant）**：`subagent` 省略 `model` 会继承主 Agent 模型；`reviewer-a/b` agent 不设默认模型，reviewer 必须经本 skill 弹框选择并传 `model`（review 含 `#max`，doc / explore 含 `#high`）；`subagent(agent=..., model=...)` 覆盖 agent frontmatter 已实测。

## 3. 启动与复用

- 首次派发：`subagent(agent=..., model=<选中的 model>, prompt=...)`；记录返回的 `sessionID`。
- follow-up：`subagent(agent=..., description=..., sessionID=<同一 sessionID>, prompt=...)`；不传 `model`，不再弹框。
- 并发：review 两路并行；doc-write 同时最多 1 个写者（第二个任务排队或合并），共享台账/索引永远单写者。
- 派发粒度：一次把当前要写的全部文件/当前审阅范围交给同一任务，不按 gate 拆成多次。
- 不派发例外（doc-write）：仅 1 个文件且 ≤3 处 edit、且本轮没有下一段命令要给时，主 Agent 直接写；多文件 / 批量文档即使本轮无后续命令也走 doc-write 子 Agent（按 §5 收口/新会话）；主 Agent 直写文档前记 ctx，接近 300K 即停止转交。
- 业务 prompt 模板在调用方 skill；本 skill 只负责模型/会话/状态层。

## 4. 任务状态文件

路径：`/tmp/opencode/subagent-<task-id>.json`（主 Agent 维护；不写仓库/记忆）。

```json
{
  "task": "review-20261215-code-review-skill",
  "profile": "review",
  "ctx_model": 1000000,
  "ctx_soft": 300000,
  "ctx_hard": 400000,
  "ctx_emergency": 500000,
  "hard_override": null,
  "slots": {
    "A": {"model": "<review-default-A>", "session": "ses_...", "ctx": 12000, "status": "running", "rotations": 0, "handoff": null},
    "B": {"model": "<review-default-B>", "session": "ses_...", "ctx": 8000, "status": "running", "rotations": 0, "handoff": null}
  }
}
```

- `status`: `running` / `done` / `context-checkpoint` / `model-unavailable` / `abandoned` / `blocked`。
- `ctx_model` 全局按 1000K；`ctx_soft` / `ctx_hard` / `ctx_emergency` 固定 300K / 400K / 500K。
- `hard_override`：默认 `null`；单个原子步骤确需 >400K 时由主 Agent 记录上限 700000 和理由，仍须在 600K 前 handoff。
- `handoff`：最近一次 handoff 文件路径；`context-checkpoint` 不是失败，任务由新 session 继续。
- 每次收到子 Agent 结果或轮换/兜底后更新；主 Agent 在报告里引用它。
- `doc-write` 只有一个 slot（`W`）；模型选择记在 `model`，session 复用记在 `session`。

## 5. 上下文预算与轮换

- **适用对象**：300K / 400K / 500K 阈值与轮换流程约束子 Agent；主 Agent 以 **500K 为收口提示线**——达到后收口当前段，给用户接手提示词（目标、已完成、未决、证据/文件指针、相关 skill 路径）并建议新开会话，不在原会话继续硬扛。
- 子 Agent 开始、每批文件后、最终报告前运行：

```bash
python3 ~/.config/opencode/skills/session/scripts/session.py summary "$OPENCODE_SESSION_ID" | grep -E '^\| [0-9]+ ' | tail -1
```

  读最后一行 `ctx` 列（如 `53.7k`），在状态行报 `ctx / 已审 / 剩余`。
- **全局固定（1000K 窗口）**：300K 软 / 400K 硬 / 500K 紧急。doc-write / explore 模型预检窗口 ≥1000K；不满足不派单或显式降级并记录。
- **300K 软（收口）**：停止开新文件/新范围；收尾当前文件/批次；开始写 handoff。handoff 是结构化交接单，不是压缩摘要：任务范围、已完成文件 + 路径、待改文件、关键决定、验证状态、未决问题、源文件/日志指针、`ctx`；由主 Agent 落盘 `/tmp/opencode/subagent-<task-id>-<slot>-handoff-<n>.md`。
- **400K 硬（强制交接）**：只完成当前原子编辑/校验，不再读新文件；返回 handoff；状态记 `context-checkpoint`。主 Agent 起新 session（同模型 + handoff + 剩余范围）继续；**任务不失败、不标 abandoned**。
- **500K 紧急**：立即停止，只返回 handoff；不再调工具；留给 provider 截断的余量已经很小。
- **hard_override（例外）**：单个原子步骤确需 >400K 时，主 Agent 在状态文件记 `hard_override`（上限 700K）和理由；仍要在 600K 前写 handoff。不得把 override 当常态。
- **不压缩**：handoff 只写结构化状态和源文件/日志指针；下一 session 重新读需要的文件。不要用摘要替代源文件。
- 主 Agent 轮换：起**新 session**（不带旧 sessionID），沿用同一 slot 已选模型 + handoff 路径 + 剩余范围；A 的 handoff 只给 A2，B 的只给 B2；doc-write 的 handoff 只给同一写者新会话。更新状态文件 `rotations` 和 `handoff`。
- 主 Agent 可随时用 `session.py summary <子 sessionID>` 查子 Agent 的模型/ctx（只读）。

### 5.1 handoff 合同

- handoff 是**交接单，不是摘要**；必须含：
  - `old_session` + `key_turns`：旧 session ID，以及关键决定对应的 `turn` / `step` 编号，供新 session 定点查询；
  - 任务范围、当前批次、已完成文件（路径 + 行数 + 哈希/状态）、待改文件、下一批；
  - 关键决定 + 证据指针（文件 / `reports/*.log` / 命令输出）、验证状态（命令 + 结果）、未决问题；
  - 工作区状态（staged/unstaged、禁止 `git add/commit`、不要 revert）、不可动文件/受保护节；
  - `ctx` 与预算档位（300K 软 / 400K 硬 / 500K 紧急）。
- handoff 不写密码/token/私钥/DSN 口令；不复制大段原文，只写指针。
- 主 Agent 派发前先核对 handoff 列出的文件/行数/指针是否存在；不一致先修 handoff，不把错误交给新 Agent。

### 5.2 新 Agent 启动协议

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

## 6. 监控与兜底

- 启动前预检模型；启动后记录 sessionID。
- 后台结果为主：主 Agent 在等待期间继续自己的非重叠工作（范围界定、画像、P0/P1 复现、现场判断、下一段命令）；**不 sleep、不轮询**。
- 收到结果：
  - `done` → 交调用方业务裁决/校验；
  - `context-checkpoint` → 按 §5 起新 session 接续；任务继续，不标 abandoned；
  - `model-unavailable` / 子 Agent 立即失败 → 同 slot 换 `references/models.md` 的备用模型重派；review 两路都拿不到不同模型 → 用任意两个不同可用模型；都不可用 → 停止并问用户；
  - `blocked` → 按子 Agent 报告的缺证据/矛盾处理，不自行猜。
- 超时（约 10 分钟无结果）：只查一次 `session.py summary <sessionID>` 看最后一步/ctx；卡住 → 标 `abandoned`，起新 session（同模型 + handoff）继续；不循环等待。
- review 双审长跑等待期：≥10 分钟主动查一次 `session.py summary <sid>`；ctx 接近/超过 300K 软线即要求收口/handoff，不等用户提醒。
- 校验时机：主 Agent 只在子 Agent 返回后做 diff/一致性校验，不在写的过程中校验。

## 7. Profile 业务约束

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
- 直写例外按 §3（仅 1 个文件且 ≤3 处 edit、且本轮没有下一段命令要给）；多文件 / 批量文档即使本轮无后续命令也派 doc-write 子 Agent。
- 审核后的多文件修正一律写修复清单回原 `sessionID` follow-up；自检：本轮 edit 文件 >1 → 改派子 Agent。
- 上下文预算/轮换按 §5；handoff 按 §5.1，轮换后新 session 先按 §5.2 reconcile；提示词只做派单，细节以 handoff 和源文件为准。

### `explore`

- 只读检索/审核辅助：不写文件、不 commit/push；prompt 只给检索范围、证据要求、输出格式。
- 每次新派发（不含同一 sessionID 的 follow-up）先按 §2 弹窗选模型，并显式传 `model`；不建任务状态文件，最终报告记录 `sessionID`/model。
- 上下文预算按 §5 阈值；只读轻量任务不强制 handoff/轮换。

## 8. 报告

- 主 Agent 在最终报告附「子 Agent 运行」表（或调用方的运行表）：

| slot | model | session | ctx_start | ctx_end | rotations | status |
|---|---|---|---|---|---|---|

- 轮换/兜底记录：原因 + 接替 session。`code-review` 的「审核运行」表按此格式。

## 9. 反例

- 两个 reviewer 用同一模型 / 同一 provider 同家族（盲区相关）。
- 弹框只问一次却在每次 follow-up 重问；或换模型时不告知。
- 子 Agent 到 300K 还开新文件、到 400K 不交接；或超过 500K 还在跑。
- 把 `context-checkpoint` 当任务失败；或拿摘要代替源文件指针；或一个 session 硬扛 600K。
- doc-write / explore 模型窗口 <1000K 仍按 1000K 阈值派单。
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
