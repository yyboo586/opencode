---
name: rules-audit
description: 规则/skill 体检与会话复盘：死链/去重/单源/效率审计，分阶段停下确认。仅明确要求审计/复盘时启动，单次改 skill 不触发。触发：规则审计、AGENTS 瘦身、skill 审核。
---

# rules-audit — 阶段化规则与 skill 体检

> 手动触发。仅用户明确要求规则/skill 审计或会话复盘时启动；单次 skill 编辑不触发。默认跑阶段 0–4；阶段 1–3 每阶段审核完必须停下汇报，用户确认/修改/验证并说「下一阶段」后再继续。
> 原则：先取证、再提案、确认后改；不 commit、不 rm。
> 细则与基线（进入对应阶段前必读）：
> - 阶段 0/4、报告/基线/效率口径：[references/audit/README.md](references/audit/README.md)
> - 阶段 1：[references/static-audit.md](references/static-audit.md)
> - 阶段 2/3：[references/skill-audit.md](references/skill-audit.md)
> - 报告索引：[references/audit/CHANGELOG.md](references/audit/CHANGELOG.md)

## 顶层原则与准入流（P1–P5）

| 原则 | 定义 |
|---|---|
| P1 真实有效 | 规则/事实/链接/命令必须与现行代码与环境一致；工具 Bug 先修工具，不用规则补丁掩盖。 |
| P2 单一真相源 | 每条规范只有一个权威落点；其余层只留事实、仓级差异、示例或指针，禁双源命令式重复。 |
| P3 分层按需加载 | 按 L1 常驻 → L2 `SKILL.md` → L3 `references/` → L4 切片按需读取；**Token 下降是其自然结果，不是为压短而压短**。 |
| P4 语义保真 | 瘦身/迁移不得丢失阈值、路径、命令、状态码、例外与禁止红线；优先物理拆分下沉与去重去水，禁语义抽象吞约束。 |
| P5 实证闭环 | 新规则与改动必须有会话/工具证据、落点与验收判据，并在改后复跑验证。 |

- **冲突仲裁顺序**：`P1 > 一切`；`P4 > P3 极限压短`；`P2 > 局部阅读便利`；`P3 分层准入约束 P5 新问题`。
- **新规则准入顺序**：① 修工具/脚本 Bug → ② 改原唯一源 → ③ 跨任务违反即事故才进 **L1 常驻** → ④ 任务必看门禁进 **L2 `SKILL.md`** → ⑤ 细则/长表/示例下沉 **L3 `references/`** 或 **L4 切片查**（L4 边界：同会话未改不整读，外部改动后必须先 diff 或按行段重读）。
- **P4 分级防失真护栏**：L1 常驻规则与生产运维类 Skill 瘦身必做「实体/红线自动差集核对（数值阈值 / 路径 / 命令 / 状态码 / 例外 / 禁止项）+ 逐条复核」；普通文档做常规复核。

## 阶段与闸门

| 阶段 | 审核对象 | 核心产出 | 停点 |
|---|---|---|---|
| 0 准备与基线 | 上一份报告、CHANGELOG、相关仓 git 状态、近期变更 | 窗口/范围/元数据、基线遗留项、新建报告 | 不停 |
| 1 规则/文档静态体检 | 全局/工作区/项目 AGENTS、`adapters/agy/plugin/`、`~/.agents/skills/`、README、docs、记忆库 | 问题索引 + 改法 | 停下 |
| 2 Skill 体检 | 未排除的 `skills/*`（含 `adapters/agy/plugin/` 与项目副本） | 按 skill 的问题索引 + 迭代改法 | 停下 |
| 3 会话证据与效率审计 | 双源窗口内全部会话（机械全量）+ 需深读会话 + ctx 水位 | skill 台账、效率/ctx 指标、迭代候选 | 停下 |
| 4 复验与收口 | 本轮全部改动与遗留项 | 冻结报告、CHANGELOG、下一轮基线 | 收口 |

- 每阶段完成：先写进报告 `references/audit/YYYY-MM-DD-<type>.md`（默认 `full`，旧报告不改），再给索引（编号 / 一句话 / 严重度 / 位置）；确认后再改，改后验证完再等「下一阶段」。
- 阶段 1–3 默认都跑；用户可点名跳过某阶段，其余照常。

## 阶段 0 准备与基线

**进入阶段 0 前必读 `references/audit/README.md`。**

- 窗口：默认上一份报告截止日 + 1 至当天（无历史报告默认近 14 天）。`--exclude` 兼容 OpenCode `ses_...` 与 `agy` 会话 UUID，排除当前审计会话。
- 基线：必读上一份报告 + `CHANGELOG.md`，逐条标注遗留/待验证项的 已解决 / 复发 / 新增，并沿用同口径效率与 ctx 基线。
- 当前文件为准：先跑 `git status` + `git diff`（全局仓 + 相关仓），不信旧会话总结。
- 近期变更残留扫描：同时间窗跑 `git log --since=<YYYY-MM-DD> --diff-filter=DR --name-status`，并从会话提取被删/改名/迁移的旧名，在现行 AGENTS / skills / README 中 grep 命中列候选。
- 新建报告：写元数据（触发时间、窗口、范围、排除会话、git 状态、基线摘要）与阶段占位，直接进入阶段 1。

## 阶段 1 规则/文档静态体检

**进入阶段 1 前必读 `references/static-audit.md`（范围、死链/预算红线、事实核对与双源决策、记忆库体检、输出与闸门）。**

- 按该文件跑 `link_scan.py --budget` 与 `memory-lint` / `tracking-memory/scripts/doc_gov.py check`，按范围/排除清单取证。
- 产出问题索引（编号 / 一句话 / 严重度 / 位置）；规则内容类改动给出 KEEP/MOVE/CUT 表、前后 token 及 P4 核对结论。
- 写入报告阶段 1，停下确认后再改；改后验证完等「下一阶段」。

## 阶段 2 Skill 体检

**进入阶段 2 前必读 `references/skill-audit.md`（类型/排除名单、静态清单、项目副本、输出判据）。**

- 按该文件执行静态检查（本阶段不读会话）：触发与内容匹配、流程与闸门可执行、单源与引用/脚本一致、不引外部仓库、边界与重叠、体积预算、项目副本分类。
- 产出按 skill 分组的问题索引 + 迭代改法 + 验收判据；写入报告阶段 2，停下确认后改并校验。

## 阶段 3 会话证据与效率审计

**进入阶段 3 前必读 `references/skill-audit.md`（阶段 3）与 `references/audit/README.md`（效率口径）。** 会话原始读取用 `session` skill。

### 3.1 机械全量与 ctx/效率审计

- 按上述两文件跑 `skill_scan.py` 与 `session_audit.py`（双源只读：`opencode.db` + `agy` `transcript.jsonl`；`--exclude` 排除当前会话）；确定性信号 100% 覆盖，排除名单中的 skill 不审。
- 机械结果不等于语义结论，不得写成「已全量深读」；步数仅筛查信号，趋势只用同口径（`source × main/all`）；输出 `ctx`/`Δctx`/7 桶归因/compact 次数/重复读占比。

### 3.2 语义深读与派发

- 按 `references/skill-audit.md` 的体量分档与深读规则执行（低频全读、中高频机械全量 + 必深读异常全读，报告显式写未深读数）；子 Agent 按会话切片派发并遵守 `subagent-orchestration`。
- 覆盖台账与报告必填字段按 `references/skill-audit.md` 执行。

### 3.3 会话驱动迭代与停点

- 按 `references/skill-audit.md`「会话驱动迭代与停点」：取信号 → 根因（`session_id + turn`）→ 最小改法与验收判据；写入阶段 3 报告（机械台账 + 覆盖台账 + 效率与 ctx 指标 + 候选索引）后停下确认，再进入阶段 4。

## 阶段 4 复验与收口

**进入阶段 4 前必读 `references/audit/README.md`。**

1. 复跑校验：`link_scan.py --budget`、`memory-lint` + `doc_gov.py check`（若动记忆）、脚本语法/实测、`skill_scan.py` / `session_audit.py`（如涉及）。
2. 补齐报告：实际改动文件（对齐 `git diff`）、未做项、风险、需下轮验证项、下轮基线摘要。
3. 追加 `references/audit/CHANGELOG.md` 一行；冻结报告（旧报告不改）。
4. 不 commit；汇报改动文件 + 未做项 + 风险 + 下轮基线。
