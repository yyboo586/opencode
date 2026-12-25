---
name: subagent-orchestration
description: 主 Agent 启动和管理子 Agent 的通用流程：弹窗选模型、复用会话、上下文超限交接、超时与异常兜底，适用于双审、文档写入和只读检索。触发：派发或管理子 agent、双审、文档写入派发、子 agent 轮换。
---

# subagent-orchestration — 子 Agent 启动与管理

> 本 skill 是「主 Agent 如何启动/管理子 Agent」的唯一机制源；业务规则在各调用方：`code-review`（双审）、`site-records`（网点记录）等。
> 模型池唯一真相源：`references/models.md`。派发前先读模型池；本 skill 与调用方冲突时，机制以本 skill 为准，业务规则以调用方为准。
> 细则指针：状态文件 `references/state-file.md`｜handoff/轮换/新 Agent `references/handoff.md`｜兜底与反例 `references/fallback.md`｜启动复用/Profile 业务约束/报告/文档关系 `references/dispatch-profiles.md`。

## 0. 触发与调用方

- `code-review`：`review` profile，启动 `reviewer-a` / `reviewer-b`（两个不同模型、盲审）。
- `site-records` / 其他多份文档写入（`doc-write` profile）：启动 `general` 写文档；**默认编辑文档不启动，仅在用户显式要求启动子 Agent 时才触发**。
- 只读检索：`explore` profile，启动内置 `explore`；**同样按 §2 弹窗选模型并显式传 `model`**，不建任务状态文件（轻量只读任务）。
- 派发前加载本 skill；调用方 skill 只写业务规则，不重复模型池/ctx/监控细节。

## 1. Profile

| profile | 子 Agent | 模型选择 | 推理 | 并发 | 上下文 | 复用 | 业务规则来源 |
|---|---|---|---|---|---|---|---|
| `review` | `reviewer-a` / `reviewer-b` | 弹框选两个，必须不同 | `#max` | 2 并行 | 300K / 400K / 500K | 同侧轮换（A→A2） | `code-review` |
| `doc-write` | `general` | 用户显式要求才启动；弹框选一个（每任务一次） | `#high` | 1 个写者（共享台账单写者） | 300K / 400K / 500K | 同 `sessionID` 复用；超限轮换沿用同模型 | 调用方（如 `site-records`） |
| `explore` | `explore`（内置只读） | 弹框选一个，每任务一次 | `#high` | 只读任务可并行 | 只读轻量任务不强制 handoff | 可按需复用 `sessionID` | 本 skill + 调用方任务 prompt |

> 子 Agent 上下文预算按 1000K 窗口固定：**300K 软 / 400K 硬 / 500K 紧急**；主 Agent 的收口提示线见 §5。doc-write / explore 模型预检窗口 ≥1000K。
> 推理强度：review 默认 `#max`；doc-write / explore 默认 `#high`；主 Agent 默认 `#max`，由会话 `/models` 选择（本 skill 不改主 Agent 模型）。variant 必须在模型的 variants 列表（池模型均支持 low/high/max），未知 variant 报错。

## 2. 模型选择（弹框）

1. **预检**：`opencode models`（timeout 30s），按 `references/models.md` 过滤出可用模型；缺的按同 profile 备用顺序补位。doc-write / explore 模型窗口必须 ≥1000K（全局阈值按 1000K 计算）；不满足不派单，或由主 Agent 显式降级并记录。
2. **弹框**（`question` 工具）：
   - `review`：**必须弹框**；一次两问——「Reviewer A 模型」「Reviewer B 模型」；选项放该 profile 的可用模型（默认 A/B 带 `#max` 排最前并标建议），允许只改一侧、换档或自由输入；用户触发时已给 `A=... B=...` 才跳过。
   - `doc-write`：一问——「文档写入模型」；默认按 `references/models.md` 的 doc-write 默认（`#high`）排最前；用户已指定则跳过。
   - `explore`：一问——「Explore 模型」；默认按 `references/models.md` 的 explore 默认（`#high`）排最前，允许换档或自由输入；用户已指定则跳过。**固定默认例外**：`session` 只读读会话子 Agent 免弹框，固定用 `ollama-cloud/deepseek-v4.1-flash:1214#max`（备用 `opencode-go/deepseek-v4.1-flash#max`，用户指定时覆盖）。
3. **校验**：review 的 A/B 必须不同 model id；相同或不可用 → 重问。variant 必须在模型的 variants 列表（当前池均支持 low/high/max）；review `#max` 不可用回 `#high`，doc / explore `#high` 不可用回 `#low`，并告知。
4. **落盘**：选中的模型写入任务状态文件（§4）；explore 只读轻量任务不建状态文件，但记录 `sessionID`/model；同一任务的 follow-up、轮换不再弹框。
5. **必须显式传 `model`（含 variant）**：`subagent` 省略 `model` 会继承主 Agent 模型；`reviewer-a/b` agent 不设默认模型，reviewer 必须经本 skill 弹框选择并传 `model`（review 含 `#max`，doc / explore 含 `#high`）；`subagent(agent=..., model=...)` 覆盖 agent frontmatter 已实测。

## 3. 启动与复用

**先读 `references/dispatch-profiles.md`**（首次派发/follow-up 调用签名、并发、派发粒度、doc-write 显式触发门禁与短派单约束、Profile 业务约束、报告格式与文档关系）。

## 4. 任务状态文件

**先读 `references/state-file.md`**（JSON schema、status 枚举、字段规则、`hard_override` 例外、doc-write slot `W`）。

## 5. 上下文预算与轮换

- **适用对象**：300K / 400K / 500K 阈值与轮换流程约束子 Agent；主 Agent 以 **500K 为收口提示线**——达到后收口当前段，给用户接手提示词（目标、已完成、未决、证据/文件指针、相关 skill 路径）并建议新开会话，不在原会话继续硬扛。
- 子 Agent 开始、每批文件后、最终报告前运行：

```bash
python3 ~/.config/opencode/skills/session/scripts/session.py summary "$OPENCODE_SESSION_ID" | grep -E '^\| [0-9]+ ' | tail -1
```

  读最后一行 `ctx` 列（如 `53.7k`），在状态行报 `ctx / 已审 / 剩余`（`agy` 对应 `agy_session.py summary <conversationId>`，见 agy 适配版）。
- **全局固定（1000K 窗口）**：300K 软 / 400K 硬 / 500K 紧急。doc-write / explore 模型预检窗口 ≥1000K；不满足不派单或显式降级并记录。
- **300K 软（收口）**：停止开新文件/新范围；收尾当前文件/批次；开始写 handoff。
- **400K 硬（强制交接）**：只完成当前原子编辑/校验，不再读新文件；返回 handoff；状态记 `context-checkpoint`。主 Agent 起新 session（同模型 + handoff + 剩余范围）继续；**任务不失败、不标 abandoned**。
- **500K 紧急**：立即停止，只返回 handoff；不再调工具；留给 provider 截断的余量已经很小。
- 轮换/不压缩/handoff 落盘与 `hard_override` 例外见 `references/handoff.md` / `references/state-file.md`。

### 5.1 handoff 合同

**先读 `references/handoff.md`**（handoff 合同模板与必含字段、轮换、不压缩、新 Agent 启动协议与 reconcile、旧会话定点查询）。

## 6. 监控与纪律

- 启动前预检模型；启动后记录 `sessionID`（agy 记 `conversationId`）。
- 后台结果为主：主 Agent 在等待期间继续自己的非重叠工作（范围界定、画像、P0/P1 复现、现场判断、下一段命令）；**不 sleep、不轮询**。
- 收到结果按状态处理：`done` → 交调用方业务裁决/校验；`context-checkpoint` → 同侧新 session 接续（按 `references/handoff.md`）；`model-unavailable` / 立即失败 / `blocked` → 按 `references/fallback.md` 兜底，不自行猜。
- 超时（约 10 分钟无结果）：只查一次 `session.py summary <sessionID>`（agy 用 `agy_session.py summary <conversationId>`）看最后一步/ctx；卡住处理见 `references/fallback.md`，不循环等待。
- review 双审长跑等待期：≥10 分钟主动查一次 summary；ctx 接近/超过 300K 软线即要求收口/handoff，不等用户提醒。
- 校验时机：主 Agent 只在子 Agent 返回后做 diff/一致性校验，不在写的过程中校验。
