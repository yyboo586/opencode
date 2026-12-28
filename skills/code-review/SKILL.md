---
name: code-review
description: 代码双审流程：按改动性质派两名独立审核者交叉查问题，主 Agent 复核并输出带证据报告；不做单纯讲解。触发：代码审核、审核暂存区、看 diff、双审、review。
---

# code-review — 双审流程

> 工程实践原则见 `engineering-practices` skill；`tdd-workflow` 管测试有效性，`git-commit` 管提交信息与版本。
> 本 skill（含 `references/`）是双审流程/模板/清单/不变量与变更类型规则的唯一真相源；子 Agent 机制见 `subagent-orchestration` skill；审核者人设与权限见 `~/.config/opencode/agents/reviewer-a.md` / `reviewer-b.md`。
> 流程：定范围 → 变更画像 → 选模式 → 派双审 → 主 Agent 复核/裁决 → 报告 → 修复交接。

## 触发

- 用户说：审核代码 / 审核暂存区 / 审查 diff / 双审 / review / 看看这次改动
- 提交前、发版前、跨仓变更
- 只是问“这段代码什么意思”不走本 skill；本 skill 用于找问题、定级、裁决。

## 0. 前置

- 工程实践原则：先加载 `engineering-practices` skill；测试相关再加载 `tdd-workflow`。
- 派发审核者前加载 `subagent-orchestration` skill（模型池、选择弹框、ctx 预算、监控/轮换、兜底全按该 skill）。

1. **定范围**：单仓还是跨仓；审 `staged`、某个 commit、working tree，还是包含未跟踪文件。
2. **列清单与存 diff**：运行只读预检 `python3 ~/.config/opencode/skills/code-review/scripts/precheck.py --repo <repo>`（范围统计、未跟踪提示、`go.mod` 本地 `replace`；退出码 0 成功 / 1 路径或 git 错误 / 2 参数错误）。`git status --porcelain` 原文存 `/tmp/opencode/review-<id>.status.before` 供审核后对比；全量 diff 存 `/tmp/opencode/review-<id>.diff`，reviewer prompt 只给路径 + 文件清单，不贴全量 diff。
3. **读依据**：项目 `AGENTS.md` / `CLAUDE.md`、项目宪法（按仓实际：内联在 `AGENTS.md`「核心原则」、`.specify/constitution.md`、或 `specs/constitution.md`）、`openspec/specs`、`CHANGELOG`、相关 tracking；不存在的跳过。
4. **范围不清**：优先当前暂存区；无暂存看 working tree；仍不清则问用户，不猜。

### 0.1 变更画像（自动分类）

**先读 `references/change-types.md`（§0–5、§6 示例）**：E/I/B/T/F 判定依据、置信度、高风险标记、多标签冲突与每类审核规则以该文件为唯一真相源。

- 对每个 file/hunk 判断类型，允许一个 hunk 多标签；每条标签写置信度（高/中/低）+ 依据。
- 低置信度按最保守的并集规则审，影响结论时问用户。
- 多标签取规则并集；同一 hunk 不能“既完全等价又改了同一可观察行为”，冲突时要求拆分或写清“不变量 + 有意 delta”。
- 报告输出用通俗版（不把 E/I/B/T/F 缩写和置信度当主列），格式与定义见 `references/report.md`。

## 1. 选模式

| 场景 | 模式 | 说明 |
|---|---|---|
| 单仓 / 单主题 | **同范围全量双审** | reviewer-a 与 reviewer-b 各自独立审同一范围，交叉验证 |
| 跨仓 / 大范围 | **按仓拆分** | A/B 各 1–2 仓；主 Agent 出检查结论汇总；高风险仓追加同范围双审 |
| 发版前 / 高风险 | **关键仓同范围双审** | 不管范围大小，关键仓必须两人同范围 |

- 单次范围控制在 **1 个仓 / 1 个变更主题**；同一 commit 多类型时按画像并集审，不拆成多次派单；跨仓拆成多个审核任务。
- 高风险定义与完整标记见 `references/change-types.md` §0.3（命中即高风险；报告单独列，不能因归入 E/I 降级）。
- 变更画像决定审核重点：E 重等价证明，I 重行为差异与证据，B 重根因/回归，T 重覆盖损失，F 重契约/验收。
- 多标签不拆范围：同一 diff 按画像取规则并集，报告必须出“检查结论汇总”；仅高风险域拆独立审核任务。

## 2. 启动审核者

- 模型选择/弹框（A/B 必须不同、显式传 `model`）/任务状态文件/会话复用与轮换/ctx/监控兜底全按 `subagent-orchestration` skill（对应平台版；不得用默认值静默开始）。
- **先读 `references/reviewer-prompt.md`**；每个 prompt 必须包含范围、主题、变更画像、分类复核、重点、只读、独立性、输出格式、ctx/状态回报；prompt 控制在 ~10KB 以内，不贴全量 diff。
- 禁止把 A 的结论写进 B 的 prompt，也不要把 A 的报告转给 B。
- `reviewer-a` / `reviewer-b` 本身不可用：OpenCode 用 `general` + 同 profile 模型，`agy` 退回 `research`（纯静态只读沙箱，注意无网络）；均在报告注明“未使用专用 reviewer”（OpenCode 只读约束靠 prompt）。
- **子代理发报告前收口**：子代理输出最终报告前须确认无在途后台命令（避免发报告后因晚返回结果反复更正）。

## 3. 主 Agent 复核

主 Agent 不重复两位审核者的全量工作，只做八件事；工具调用预算：主 Agent ≤20 次 + 2 名 reviewer，到点不是失败，先交阶段结论/未验证点再问用户是否加预算，不继续全量扫：

1. **范围界定**：文件清单、diff stat、变更主题。
2. **变更画像**：按 `references/change-types.md` 出初版分类；低置信度标记证据缺口。
3. **P0/P1 亲自复现**：命令、代码、元数据至少一种直接证据。
4. **证据定性**：把“已证实”与“推测/需现场验证”分开（定义见 `references/report.md`）。
5. **差异裁决**：一致、A 独有、B 独有、冲突。
6. **分类复核**：对照 A/B 的画像，裁决分类分歧；多标签不得只审一种。
7. **工作区洁净检查**：审核后重跑 `git status --porcelain`，与 `status.before` 对比；有变化说明 reviewer 写入了工作区，按 P0 处理——先恢复/报告，不继续裁决、不 commit。
8. **子 Agent 状态**：按 `subagent-orchestration` 看运行表（模型/session 或 conversationId/ctx/状态）；上下文切换就同侧接力；模型不可用就换备用；不 sleep/轮询，超时只查一次（命令与运行表格式见该 skill）。

复核后的差异裁决与证据采纳按 `references/verdict.md`；报告输出按 `references/report.md`。

## 4. 差异裁决

**先读 `references/verdict.md`**（裁决表、一致/冲突规则、证据采纳、P2/P3 来源、争议实测、session 附带要求）。一致项也要列出；冲突项给证据裁决，裁决不了抛给用户，不擅自二选一。

## 5. 报告格式

**先读 `references/report.md`**（完整模板、变更画像/检查结论汇总字段定义、审核运行表与通俗版要求、五张表清单）。结论先行；表格优先；不贴大段 diff；每条 finding 必须带 `file:line` 和证据。

## 6. 修复交接

- 修复动作等用户拍板（P0/P1 是否修、怎么修）。逐项处理审核清单时，每项先呈「问题 / 证据 / 修复方案 / 待确认」，用户回复「下一项」仅代表展示下一项，须显式确认后才改文件。
- 代修后的改动保持**未暂存**，逐条列改动清单（文件 + 行 + 目的）。
- 不得自动 `git add` / `git commit`；用户明确要求提交时走 `git-commit` skill。
- 修复后补验证：重跑受影响测试/构建，把命令和输出写进报告。
- 修复引入新问题时，至少主 Agent 复核 + 一个 reviewer 复检。

## 7. 审核清单

**先读 `references/review-checklist.md`**（审核检查点 + 反例）；测试相关加载 `tdd-workflow` skill；提交信息走 `git-commit` skill。
