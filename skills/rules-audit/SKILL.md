---
name: rules-audit
description: 规则/skill 体检与会话复盘：死链/去重/单源/效率审计，分阶段停下确认。仅明确要求审计/复盘时启动，单次改 skill 不触发。触发：规则审计、AGENTS 瘦身、skill 审核。
---

# rules-audit — 阶段化规则与 skill 体检

> 手动触发。仅用户明确要求规则/skill 审计或会话复盘时启动；单次 skill 编辑不触发。默认跑阶段 0–4；阶段 1–3 每阶段审核完必须停下汇报，用户确认/修改/验证并说「下一阶段」后再继续。
> 原则：先取证、再提案、确认后改；不 commit、不 rm。
> 细则与基线：[references/audit/README.md](references/audit/README.md)、[references/audit/CHANGELOG.md](references/audit/CHANGELOG.md)、[references/skill-audit.md](references/skill-audit.md)。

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

- **窗口**：默认上一份报告截止日 + 1 至当天（无历史报告默认近 14 天）。`--exclude` 兼容 OpenCode `ses_...` 与 `agy` 会话 UUID，排除当前审计会话。
- **基线**：必读上一份报告 + `CHANGELOG.md`，逐条标注遗留/待验证项的 已解决 / 复发 / 新增，并沿用同口径效率与 ctx 基线。
- **当前文件为准**：先跑 `git status` + `git diff`（全局仓 + 相关仓），不信旧会话总结。
- **近期变更残留扫描**：同时间窗跑 `git log --since=<YYYY-MM-DD> --diff-filter=DR --name-status`，并从会话提取被删/改名/迁移的旧名，在现行 AGENTS / skills / README 中 grep 命中列候选。
- **新建报告**：写元数据（触发时间、窗口、范围、排除会话、git 状态、基线摘要）与阶段占位，直接进入阶段 1。

## 阶段 1 规则/文档静态体检

### 1.1 范围、死链与预算红线

只扫以下路径（不在 9p 工作区根全树 find）：

- 全局：`~/.config/opencode/AGENTS.md`、`README.md`、`skills/*/SKILL.md`、`skills/*/references/**/*.md`、`docs/*.md`、`adapters/agy/plugin/`（`skills/*/SKILL.md`、`skills/*/references/**/*.md`、`agents/*.md`）
- 外部托管外 skill：`~/.agents/skills/`（存在时扫描并告警）
- 工作区与项目：`~/.config/opencode/workspaces/{AGENTS,README}.md`、各仓 `AGENTS.md`/`CLAUDE.md`（含 `z_rb/*`）、仓内 `<repo>/.opencode/skills/*`（跳过生成类 `openspec-*`）
- 记忆库（不计入常驻规则 token，按 1.3 体检）：工作区记忆根 `MEMORY.md` + 活跃 `tracking/`（例外根另含本仓 `memory/`）；相邻说明 `z_archive/README.md`、记忆根 `assets/*/README.md`
- 排除：`docs/archive/`、记忆根 `archive/`、`z_archive/` 历史内容不报现行死链；记忆库 `archive/` 正文不审，只核索引/链接。

统一执行脚本完成死链 + 阶段 1/2 静态预算体检（替代手工估值）：

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/link_scan.py --budget [--json]
```

- 硬红线（发现即退出码 1）：死链、单规则文件 `>= 24,000B`、非排除 skill `description > 80 tok`。
- 软告警（退出码 0）：每仓三层叠加（全局+工作区+仓）相对 `20,000 tok` 预算（`>= 15k` WARN / `>= 18k` HIGH）、单篇 `SKILL.md > 4,000 tok`、复合技能链 `> 8,000 tok`、`~/.agents/skills/` 托管外 skill。
- 死链解析基准、ambiguous 过滤与历史否定行跳过规则由 `scripts/link_scan.py` 维护；扩展规则时直接改脚本，不现写临时脚本。

### 1.2 事实核对、双源与常驻决策

- **错误事实**：版本号、命令、端口、路径与 `package.json`/`go.mod`/脚本/README 交叉核对；不能确认标「未验证」。
- **重复/双源**：按「状态 / 位置 / 模板 / 授权 / 索引 / 工具」六类检查是否跨层以命令式重复写出；机制规则留 skill，`docs/`/README 只留事实/示例/指针，仓 `AGENTS.md` 只留仓级差异。
- **决策矩阵**：`KEEP`（项目特有、跨任务、违反即事故，压缩措辞）/ `MOVE`（任务型、低频、细节多，迁 skill 并留 2–4 条不可协商硬规则）/ `CUT`（重复、过时、可从代码/README 取得；用 `mv` 至 `/tmp/opencode/` 前查余量，禁 `rm`）。仓级规则不迁工作区/全局；高频规则不迁 skill。

### 1.3 记忆库体检

按工作区文档 README「记忆层」列出的每个记忆根，先跑 `memory-lint`，再跑：

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/memory_scan.py \
  --root <记忆根> [--root <另一记忆根>] [--stale-days 60] [--json]
```

- 仅对脚本 high/medium 命中项与 `deploy-prep`/`run-local`/API/schema/版本类文档做定向深读核对，不每轮全量逐篇重审。
- 改后跑 `memory-lint --repo <记忆根父目录>` 与 `memory_scan.py`，遵守 `tracking-memory` 授权/索引同步。

### 1.4 阶段 1 输出、闸门与验证

- 输出：问题索引（编号 / 一句话 / 严重度 / 位置）→ 确认后再展开证据与方案；规则内容类改动给出 KEEP/MOVE/CUT 表、前后 token 及 P4 核对结论。
- 严重度：高 = 规则冲突/会误导行为；中 = 死链/过期事实/双源；低 = 措辞/重复/噪音/锚点候选。

## 阶段 2 Skill 体检

按 [references/skill-audit.md](references/skill-audit.md) 执行静态检查（本阶段不读会话）：

- 范围：全局 `skills/*`、`adapters/agy/plugin/skills/*`、`~/.agents/skills/*` 与仓内 `<repo>/.opencode/skills/*`（含 `z_rb/*`）；排除名单见 `references/skill-audit.md`（当前 `archify`、`grill-me`、`web-tools-guide`）。
- 重点：触发与内容匹配、流程与闸门可执行、单源与引用/脚本一致、不引外部仓库、边界与重叠（读规则段落）、体积预算（`link_scan.py --budget`）、项目副本分类（`SAME` / `DIFF` / 无全局源；跳过 `openspec-*`）。
- L1 与生产运维类 Skill 瘦身必做 P4 实体/红线差集核对。
- 输出：按 skill 分组的问题索引 + 迭代改法 + 验收判据，写入报告阶段 2；停下确认后改并校验。

## 阶段 3 会话证据与效率审计

> 工具：`scripts/skill_scan.py`、`scripts/session_audit.py`（均为双源只读：`opencode.db` + `agy` `transcript.jsonl`）；参数、阈值、分档与 `ctx`/`Δctx`/7 桶口径唯一真相源见 [references/skill-audit.md](references/skill-audit.md) 与 [references/audit/README.md](references/audit/README.md)。会话原始读取仍用 `session` skill。

### 3.1 机械全量与 ctx/效率审计

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/skill_scan.py \
  --source both --since YYYY-MM-DD --until YYYY-MM-DD --exclude <SESSION_OR_UUID> --json
python3 ~/.config/opencode/skills/rules-audit/scripts/session_audit.py \
  --source both --mode full --since YYYY-MM-DD --until YYYY-MM-DD --exclude <SESSION_OR_UUID> --top 12 --json
```

- 确定性信号 100% 覆盖；排除名单中的 skill 不审；机械结果不等于语义结论，不得写成“已全量深读”。
- 步数只是筛查信号，趋势对比只用同口径（`source` × `main`/`all`）；同时输出 `ctx`/`Δctx`/7 桶归因/compact 次数/重复读占比。

### 3.2 语义深读与派发

- 低频（≤10 场）：**全部深读**，不抽查；中/高频：机械全量 + **必深读异常会话全读**（高摩擦轮、疑似纠正、skill 调用失败，`field-ops` 另含 heredoc），报告显式写未深读数；0 样本只记 `0 样本`。
- 子 Agent 按**会话切片**派发（每片 10–20 场），避免按 skill 重复读同一批会话；派发遵守 `subagent-orchestration`。
- 覆盖台账格式：`skill | 加载场次 | 机械覆盖 | 需深读 | 已深读 | 未深读及原因 | 发现`。

### 3.3 会话驱动迭代与停点

1. **取信号**：AI 自主扫描时间窗（不要求用户手列异常会话），对候选读 `summary` → `turn`/`step`/`raw`。
2. **定根因**：每条候选落到 `session_id + turn + 原话/数字`，区分 **规则冲突/表述过宽、工具/依赖失效、缺命令/示例、任务本身复杂**；不用规则补丁掩盖工具 Bug。
3. **最小改法与验证**：只改一处唯一源并写可验证判据；改后复跑工具或在新会话做 before/after 对比，达标才收口。
4. **停点**：写入阶段 3 报告（机械台账 + 覆盖台账 + 效率与 ctx 指标 + 候选索引），停下确认后再进入阶段 4。

## 阶段 4 复验与收口

1. 复跑校验：`link_scan.py --budget`、`memory-lint` + `memory_scan.py`（若动记忆）、脚本语法/实测、`skill_scan.py` / `session_audit.py`（如涉及）。
2. 补齐报告：实际改动文件（对齐 `git diff`）、未做项、风险、需下轮验证项、下轮基线摘要。
3. 追加 `references/audit/CHANGELOG.md` 一行；冻结报告（旧报告不改）。
4. 不 commit；汇报改动文件 + 未做项 + 风险 + 下轮基线。

## 验证清单

- [ ] 阶段 0 基线已读，遗留/待验证项已标状态；近期变更残留旧名已扫
- [ ] `link_scan.py --budget` 已跑：0 死链、0 硬违规（单规则 `<24,000B`、非排除 skill `description ≤80t`）
- [ ] 范围覆盖 `adapters/agy/plugin/` 与 `~/.agents/skills/`；无跨文件命令式双源
- [ ] L1/生产运维类 Skill 瘦身已完成 P4 实体/红线差集核对
- [ ] 记忆库体检已跑（`memory-lint` + `memory_scan.py`）
- [ ] 排除名单（`archify` / `grill-me` / `web-tools-guide`）未被审核
- [ ] 阶段 3 双源机械全量 + ctx/Δctx/7 桶已跑；低频全读、异常全读，覆盖台账完整
- [ ] 会话驱动迭代含根因分类与 before/after 证据；报告已冻结并追加 `CHANGELOG.md`
- [ ] 改动清单与实际 `git diff` 一致
