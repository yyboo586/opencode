---
name: code-review
description: 代码审核流程与清单：自动识别变更类型（E 等价重构 / I 有意改进 / B 缺陷修复 / T 测试治理 / F 需求实现），多标签取规则并集；范围界定、双审模式、reviewer-a/b 启动、差异裁决、证据分级、报告格式、修复交接。触发：代码审核 / 审核暂存区 / 审查 diff / 双审 / review / 看看这次改动。
---

# code-review — 双审流程

> 工程实践原则见 `engineering-practices` skill；本 skill（含 `references/`）是流程、模板、清单、审核不变量与变更类型规则的唯一真相源。
> 子 Agent 的模型池/选择弹框/上下文预算/会话复用/监控在 `subagent-orchestration` skill；审核者人设与权限在 `~/.config/opencode/agents/reviewer-a.md` / `reviewer-b.md`（模型由 `subagent-orchestration` 传入）；本 skill 负责双审业务规则。

## 触发

- 用户说：审核代码 / 审核暂存区 / 审查 diff / 双审 / review / 看看这次改动
- 提交前、发版前、跨仓变更
- 只是问“这段代码什么意思”不走本 skill；本 skill 用于找问题、定级、裁决。

## 0. 前置

- 工程实践原则：先加载 `engineering-practices` skill；测试相关再加载 `tdd`。
- 派发审核者前加载 `subagent-orchestration` skill（模型池、选择弹框、ctx 预算、监控/轮换）。

1. **定范围**：单仓还是跨仓；审 `staged`、某个 commit、working tree，还是包含未跟踪文件。
2. **列清单**：`git status --porcelain`、`git diff --cached --stat`、`git diff --stat`；记录文件数和增删行。把 `git status --porcelain` 原文存到 `/tmp/opencode/review-<id>.status.before`，审核后对比。
3. **存 diff**：全量 diff 存 `/tmp/opencode/review-<id>.diff`，reviewer prompt 只给路径 + 文件清单，不贴全量 diff。
4. **读依据**：项目 `AGENTS.md` / `CLAUDE.md`、项目宪法（按仓实际：内联在 `AGENTS.md`「核心原则」、`.specify/constitution.md`、或 `specs/constitution.md`）、`openspec/specs`、`CHANGELOG`、相关 tracking；不存在的跳过。
5. **范围不清**：优先当前暂存区；无暂存看 working tree；仍不清则问用户，不猜。

### 0.1 变更画像（自动分类）

**先分类，再选规则。** 对每个 file/hunk 判断类型，允许一个 hunk 多标签：

| 标签 | 类型 | 识别信号 | 审核核心 |
|---|---|---|---|
| E | 等价重构 | 移动/重命名/提取/内联；死代码；nil/len/import/注释；等价控制流 | 逐 hunk 证明可观察行为不变 |
| I | 有意改进 | 性能、连接复用、并发/时序、错误处理、鲁棒性、算法 | 旧行为→新行为、动机、风险、证据 |
| B | 缺陷修复 | 失败用例/issue、根因、回归 | 复现 + 根因 + 最小修复 + 回归测试 |
| T | 测试治理 | skip/tag/注释、fixture、配置注入、flake、测试基建 | 覆盖损失、确定性、不掩盖失败 |
| F | 需求实现 | 新 API/字段/行为、spec/验收标准 | 契约、验收、兼容、TDD、文档 |

> 本表只作分类索引；判定证据、置信度、多标签冲突和每类审核规则以 `references/change-types.md` 为准。

- 分类依据：diff + 调用方 + 测试 + spec；commit message 只作线索。
- 每条标签写：置信度（高/中/低）+ 依据。低置信度按最保守的并集规则审，影响结论时问用户。
- 配置/部署/迁移归 **I**，命中 §1 高风险定义时再加高风险标记；文档/格式归 **E**（契约变化再加 I/F）。
- 多标签取规则并集；同一 hunk 不能“既完全等价又改了同一可观察行为”，冲突时要求拆分或写清“不变量 + 有意 delta”。
- 类型细则见 `references/change-types.md`（唯一真相源）。

## 1. 选模式

| 场景 | 模式 | 说明 |
|---|---|---|
| 单仓 / 单主题 | **同范围全量双审** | reviewer-a 与 reviewer-b 各自独立审同一范围，交叉验证 |
| 跨仓 / 大范围 | **按仓拆分** | A/B 各 1–2 仓；主 Agent 出覆盖矩阵；高风险仓追加同范围双审 |
| 发版前 / 高风险 | **关键仓同范围双审** | 不管范围大小，关键仓必须两人同范围 |

- 单次范围控制在 **1 个仓 / 1 个变更主题**；同一 commit 多类型时按画像并集审，不拆成多次派单；跨仓拆成多个审核任务。
- 高风险定义：DDL / 数据迁移 / 权限 / 凭据 / 发版 / 回滚 / 生产配置。
- 变更画像决定审核重点：E 重等价证明，I 重行为差异与证据，B 重根因/回归，T 重覆盖损失，F 重契约/验收。
- 多标签不拆范围：同一 diff 按画像取规则并集，报告必须出规则覆盖矩阵；仅高风险域（DDL/迁移/权限/凭据/生产配置）拆独立审核任务。

## 2. 启动审核者

- 先按 `subagent-orchestration` skill：
  1. OpenCode：`opencode models` 预检，`question` 弹框选 A/B 两个**不同**模型（默认池见 `skills/subagent-orchestration/references/models.md`）；建任务状态文件；
     `agy`：`agy models` 预检，`ask_question` 一次两问选 `invoke_subagent` 的 `Model` 枚举（默认与规则见 `agy` 适配版 `subagent-orchestration`）；建任务状态文件；
  2. OpenCode：并行调用 `reviewer-a` / `reviewer-b`，显式传 `model`；记录 sessionID；
     `agy`：并行调用 `invoke_subagent(TypeName="reviewer-a"|"reviewer-b", Model=...)`，记 `conversationId`，续传用 `send_message`；
  3. 上下文预算 300K 软 / 400K 硬 / 500K 紧急；同侧轮换、模型兜底、超时检查按该 skill。
- 两者的 prompt 必须包含：范围、主题、变更画像、分类复核、重点、只读、独立性、输出格式、上下文预算/状态回报（见下）。
- 禁止把 A 的结论写进 B 的 prompt，也不要把 A 的报告转给 B。
- 每个 reviewer prompt 控制在 ~10KB 以内；不贴全量 diff。

### 模型选择（必须弹框）

- OpenCode：预检 `opencode models`，用 `question` **一次两问**：Reviewer A 模型、Reviewer B 模型；默认对来自 `skills/subagent-orchestration/references/models.md`（review 默认 `#max`），置顶；
- `agy`：预检 `agy models`，用 `ask_question` **一次两问**选 `invoke_subagent` 的 `Model` 枚举（默认与规则见 `agy` 适配版 `subagent-orchestration`）；
- 允许只改一侧、换档或自由输入池外模型；A/B 必须不同；
- 用户触发时已给 `A=... B=...` 才跳过；**不得用默认值静默开始**；
- 选择结果写入任务状态文件，follow-up / 轮换沿用，不重复弹框。

### reviewer prompt 模板

```text
审核范围：<repo / commit / staged / working tree；文件清单；diff 路径>
变更主题：<3–5 条>
变更画像：<file/hunk | E/I/B/T/F | 置信度 | 依据 | 应用规则>
审核重点：<从审核清单选 3–5 项，并覆盖画像中的每个类型>
工程实践：先加载 engineering-practices skill，按其中原则判断。
只读：禁止改文件、git 写、DDL/DML；只允许 SELECT 元数据。
独立性：不要读取任何其他审核者的报告。
分类复核：独立复核每个 hunk 的标签；不同意时单列“分类分歧”，并说明按哪套规则审。
上下文预算：开始、每批文件后、最终报告前读最后一行 ctx：
             - OpenCode：`python3 ~/.config/opencode/skills/session/scripts/session.py summary "$OPENCODE_SESSION_ID" | grep -E '^\| [0-9]+ ' | tail -1`
             - `agy`：`python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py summary <conversationId>`（`conversationId` 由主 Agent/环境提供，或由主 Agent 在外侧按 `subagent-orchestration` 监测）
             ≥300K 停止开新文件并输出 handoff；≥400K 只完成当前原子编辑/校验后返回 handoff；≥500K 立即停止，只返回 handoff。
             handoff 合同按 `subagent-orchestration`（OpenCode §5.1 / `agy` §4）：old_session/key_turns、已审/未审文件、发现+证据、未决、工作区状态、ctx；只写指针，不贴原文、不压缩。
状态回报：每批文件后一行 `ctx=...；已审=...；剩余=...`；最终报告含 model / ctx_start / ctx_end / 状态 / 已审 / 未审。
输出：P0–P3，每条 file:line、问题、证据（命令/输出/代码引用）、影响、已证实/推测、来源规则（E/I/B/T/F 或 工程约束）；
      逐 hunk 标注 E/I/B/T/F；先给总体结论（可提交 / 需修复 / 阻断），只指位置和方向，不贴完整补丁。
```

### 不可用兜底

- 模型不可用 / 子 Agent 立即失败：按 `subagent-orchestration` 同 slot 备用模型重派；A/B 仍保持不同；两路都拿不到不同模型才停下问用户。
- `reviewer-a` / `reviewer-b` 本身不可用：OpenCode 用 `general` + 同 profile 模型，`agy` 退回 `research`（纯静态只读沙箱，注意无网络）；均在报告注明“未使用专用 reviewer”（OpenCode 只读约束靠 prompt）。

## 3. 主 Agent 复核

主 Agent 不重复两位审核者的全量工作，只做八件事：

1. **范围界定**：文件清单、diff stat、变更主题。
2. **变更画像**：按 `references/change-types.md` 出初版分类；低置信度标记证据缺口。
3. **P0/P1 亲自复现**：命令、代码、元数据至少一种直接证据。
4. **证据定性**：把“已证实”与“推测/需现场验证”分开。
5. **差异裁决**：一致、A 独有、B 独有、冲突。
6. **分类复核**：对照 A/B 的画像，裁决分类分歧；多标签不得只审一种。
7. **工作区洁净检查**：审核后重跑 `git status --porcelain`，与 `status.before` 对比；有变化说明 reviewer 写入了工作区，按 P0 处理——先恢复/报告，不继续裁决、不 commit。
8. **子 Agent 状态**：按 `subagent-orchestration` 看运行表（模型/session 或 conversationId/ctx/状态）；上下文切换就同侧接力；模型不可用就换备用；不 sleep/轮询，超时只查一次（OpenCode：`session.py summary <sid>`；`agy`：`agy_session.py summary <conversationId>`）。

- 报告必须输出规则覆盖矩阵；每条 finding 标来源规则（E/I/B/T/F）。
- P2/P3 可采信，但必须标来源（A / B / 一致）。
- 争议项一律实测（容器 / 真库 / 命令），不靠“语义基本一致”。
- 如果主 Agent 派发前已经做过一轮全量审核，明确说明，避免三份重复。

## 4. 差异裁决

| 列 | 内容 |
|---|---|
| 结论 | 一句话 |
| A | A 的发现 / 无 |
| B | B 的发现 / 无 |
| 主 Agent 裁决 | 采纳 / 驳回 / 待用户拍板 |
| 证据 | file:line + 命令/输出 |

- 不要只写“主结论一致”；一致项也要列出。
- 冲突项必须给证据裁决；裁决不了就抛给用户，不擅自二选一。
- 附两个 subagent session ID / conversationId，方便用户下钻。

## 5. 报告格式

```text
## 结论
可提交 / 需修复 / 阻断（一句话）

## 范围与变更
- 仓库 / 提交 / 暂存区
- 文件数、+/- 行
- 变更主题（3–5 条）

## 审核运行
| slot | model | session / conversationId | ctx_start | ctx_end | rotations | status |
|---|---|---|---|---|---|---|

## 变更画像
| 范围 | 类型 | 置信度 | 依据 | 应用规则 |
|---|---|---|---|---|

## 规则覆盖矩阵
| 类型 | 规则 | 发现数 | 结论 |
|---|---|---|---|

## 双审差异
| 结论 | A | B | 主 Agent 裁决 | 证据 |
|---|---|---|---|---|

## 问题清单
### P0（阻断）
- file:line — 问题 — 证据 — 影响 — 来源（A/B/一致）— 规则（E/I/B/T/F 或 工程约束）
### P1 / P2 / P3

## 工作区变化
- 无 / 有（列出文件 + 处理结果）

## 需要用户拍板
- D1…：选项 + 建议

## 验证记录
- 命令 + 关键输出 + 时间/环境
```

- 结论先行；表格优先；不贴大段 diff。
- 每条 finding 必须带 `file:line` 和证据；没有证据的“感觉”不写进问题清单。
- 审核运行表按 `subagent-orchestration` skill：模型、session / conversationId、ctx、轮换/兜底记录。

## 6. 修复交接

- 修复动作等用户拍板（P0/P1 是否修、怎么修）。
- 代修后的改动保持**未暂存**，逐条列改动清单（文件 + 行 + 目的）。
- 不得自动 `git add` / `git commit`；用户明确要求提交时走 `git-commit` skill。
- 修复后补验证：重跑受影响测试/构建，把命令和输出写进报告。
- 修复引入新问题时，至少主 Agent 复核 + 一个 reviewer 复检。

## 7. 审核清单

> 原则定义见 `engineering-practices` skill；本表只列审核检查点。

| 类别 | 检查点 |
|---|---|
| 正确性与边界 | nil/空值、越界、并发、资源泄漏、错误分支、幂等 |
| 注释与契约 | 注释/示例与代码一致；公开 API/spec/协议兑现；no-op/哨兵/错误语义；不把 bug 写成契约 |
| 错误处理 | err 是否返回/包装；是否吞错；是否用日志代替返回；哨兵用 `errors.Is` |
| 测试有效性 | 防恒真断言/假测试/只测子路径；是否覆盖生产参数形态；KnownBug 是否有 tracking |
| 配置/部署/迁移 | 单源、版本/镜像 tag、账号/owner、回滚路径、干净机器安装 |
| 安全 | 凭据不进日志/错误/镜像；权限最小化；破坏性操作审批 |
| 简单性 | 不必要封装、重复默认值、死分支、过度设计 |
| 变更类型规则 | 见 `references/change-types.md`：E=等价证明，I=行为差异/证据，B=根因/回归，T=覆盖/确定性，F=契约/验收；多标签取并集 |
| 工程约束 | 依赖注入/无全局状态、错误不吞、单源/fail-fast、标准库优先（跨类型检查，不是变更类型） |

- 测试相关加载 `tdd` skill；提交信息走 `git-commit` skill。

## 8. 反例

- 主 Agent 先全量审一遍，再派两个 reviewer → 三份工作，成本翻倍。
- reviewer prompt 30KB，覆盖 4 仓 + 3 个用户问题 → 步数和 token 失控。
- 最终只说“主结论一致”，不列差异 → 用户看不到分歧。
- reviewer 读彼此报告 → 独立性打折。
- 无证据的“语义基本一致” → 误判。
- 审完自动 `git add` → 用户无法复核。
- 把 P2/P3 当 P0 → 噪音淹没阻断项。
- 只审代码，不审部署包/未跟踪文件 → 漏 P0。
- 把混合 commit 当单一类型审 → 只跑了 E 规则，漏掉 I/T/F。
- 用“看起来等价 / 语义基本一致”代替逐 hunk 等价证明。
- 把注释掉/静默 skip 的测试当测试治理通过，不检查覆盖损失。
- 多标签只审一种规则，报告不出覆盖矩阵。
- 两个 reviewer 用同一模型 / 同家族（盲区相关）。
- 子 Agent 超过 400K 还在开新文件 / 超过 500K 还在跑；主 Agent 不看 ctx 直接采信。
- 主 Agent sleep/轮询或傻等；子 Agent 返回上下文切换却不起新 session。
- 省略 `model` 参数，reviewer 继承主 Agent 模型。

## 9. 与其他文档的关系

| 文档 | 职责 |
|---|---|
| `engineering-practices` skill | 工程实践原则（错误不吞 / 依赖注入 / 标准库优先 / 封装 / 契约） |
| `AGENTS.md` §3 | 触发加载 `engineering-practices` / `tdd` / 本 skill |
| `subagent-orchestration` skill | 子 Agent 模型池/弹框/复用/轮换/ctx/监控/兜底 |
| `reviewer-a.md` / `reviewer-b.md` | 审核者人设 + 权限（模型由 subagent-orchestration 选择） |
| 本 skill | 流程、模式、prompt、清单、报告格式、审核不变量 |
| `references/change-types.md` | EIBTF 类型细则、置信度、多标签并集规则 |
| `tdd` skill | 测试有效性判定 |
| `git-commit` skill | 提交信息与版本 |

## 速查

```text
定范围 → 变更画像 → 选模式 → 派双审 → 主 Agent 复核/裁决 → 报告 → 修复交接
```

五张表不能省：**变更画像**（EIBTF）、**规则覆盖矩阵**、**模式表**（选谁审）、**差异表**（A/B 分歧）、**问题清单**（P0–P3）。
