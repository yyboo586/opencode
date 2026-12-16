---
name: rules-audit
description: 阶段化规则与 skill 审计：一次触发默认跑完规则/文档静态体检（死链、错误事实、去重、单源、常驻 token、规则归属、记忆库体检）、skill 体检（触发/流程/边界/脚本引用/项目副本）、会话证据与效率审计（skill 使用机械全量扫描 + 低量全读/异常深读、长轮/摩擦/工具错误）并迭代 skill；每阶段写报告并停下确认。仅用户明确要求规则/skill 审计或会话复盘时启动；单次 skill 编辑（如改 code-review 提示词）不触发 rules-audit 流程。触发：规则审计 / 整理 AGENTS / 清理规则 / 规则体检 / 修死链 / 去重 / 单源 / 规则归属 / 双源 / 降常驻 / AGENTS 瘦身 / skill 审核 / 记忆体检 / 记忆文档过时 / 会话复盘 / 会话效率审计 / 长轮分析 / 效率分析 / 体验优化。
---

# rules-audit — 阶段化规则与 skill 体检

> 手动触发。仅用户明确要求规则/skill 审计或会话复盘时启动；单次 skill 编辑（如改 code-review 提示词）不触发 rules-audit 流程。一次触发默认跑完整阶段 0–4；阶段 1–3 每阶段审核完必须停下汇报，用户确认/修改/验证并说「下一阶段」后再继续。
> 原则：先取证、再提案、用户确认后改；不 commit、不 rm。
> 报告与基线：`references/audit/README.md`；索引：`references/audit/CHANGELOG.md`；skill 体检清单：`references/skill-audit.md`。

## 阶段与闸门

| 阶段 | 审核对象 | 核心产出 | 停点 |
|---|---|---|---|
| 0 准备与基线 | 上一份报告、CHANGELOG、相关仓 git 状态、近期变更 | 窗口/范围/元数据、基线遗留项、新建报告 | 不停 |
| 1 规则/文档静态体检 | 全局/工作区/项目 AGENTS、README、docs、记忆索引与记忆库 | 问题索引 + 改法 | 停下 |
| 2 Skill 体检 | 未排除的 `skills/*`（SKILL/references/scripts）与项目副本 | 按 skill 的问题索引 + 迭代改法 | 停下 |
| 3 会话证据与效率审计 | 窗口内所有会话（机械全量）+ 需深读会话 | skill 使用台账、效率指标、迭代候选 | 停下 |
| 4 复验与收口 | 本轮全部改动与遗留项 | 冻结报告、CHANGELOG、下一轮基线 | 收口 |

- 每阶段完成：先把该阶段写进报告，再给索引（编号 / 一句话 / 严重度 / 位置）；确认后再改；改后验证完再等「下一阶段」。
- 报告文件：每轮新建 `references/audit/YYYY-MM-DD-<type>.md`（默认 `full`，类型与写法见 `references/audit/README.md`），旧报告不改。
- 阶段 0 必读上一份报告与 `CHANGELOG.md`：逐条标注遗留/待验证项的 已解决 / 复发 / 新增，并沿用同口径效率基线。
- 阶段 1–3 默认都跑；用户可点名跳过某阶段，其余照常。

## 阶段 0 准备与基线

- **窗口**：默认从上一份报告截止日 + 1 到当天；无历史报告或用户指定时按用户窗口（默认近 14 天）。排除当前审计会话（`$OPENCODE_SESSION_ID` 或显式 id）。
- **基线**：读上一份报告 + `CHANGELOG.md`，整理遗留项、需下轮验证项、效率指标基线（口径必须相同）。
- **当前文件为准**：`HEAD`、暂存区、工作区可能三份不同；先 `git status` + `git diff`（全局仓 + 相关仓）。
- **近期变更残留扫描**：按同一时间窗跑 `git log --since=<YYYY-MM-DD> --diff-filter=DR --name-status`（全局仓 + 相关仓），并从会话结论提取被删除/改名/迁移的文件、目录、skill 名；对现行 AGENTS / skills / README grep 旧 basename、旧目录、旧 skill 名，命中即列为候选死链/过期事实。
- **新建报告**：写元数据（触发时间、窗口、范围、排除会话、git 状态、基线摘要），按阶段节占位；随后直接进入阶段 1。

## 阶段 1 规则/文档静态体检

### 1.1 清点与计量

范围（只扫这些路径，不在 9p 工作区根全树 find）：

- 全局：`~/.config/opencode/AGENTS.md` + `README.md` + `skills/*/SKILL.md` + `docs/*.md`（人读说明，只做规则归属对照，不计常驻）
- 工作区：`~/.config/opencode/workspaces/AGENTS.md` + `README.md`（事实源；工作区根 `.opencode/opencode.json` 是 relay）
- 项目：各仓 `AGENTS.md` / `CLAUDE.md`（含 `z_rb/*`）+ 仓内 `<repo>/.opencode/skills/`
- 记忆库（按 1.7 体检，不计入常驻规则 token）：工作区记忆根 `MEMORY.md` + 活跃 `tracking/`；例外根另含本仓 `memory/`
- 相邻说明（附带扫路径/旧名引用，不等同规则）：`z_archive/README.md`、记忆根 `assets/*/README.md`、`.opencode/.gitignore` 注释、仓根说明 README
- 排除：`docs/archive/`、记忆根 `archive/`、`z_archive/` 历史内容只作背景，不报“现行死链”；记忆库 `archive/` 正文不审，只核索引/链接

规则文档每个文件记：行数、字符数、估算 token。口径：

- CJK 1 token/字 + 非 CJK 3.5 字符/token；前后必须同口径。
- 必载：全局 + 工作区；进仓：仓 AGENTS；按需：skills（索引约 60 token/个）。

### 1.2 死链

- 提取反引号内路径（`.opencode/`、`z_刷机/`、`*.md`、脚本）和 markdown 链接目标，逐个 `test -e`。
- 解析基准按顺序尝试：文件所在目录 → skill 目录（skill 内相对引用）→ 所属仓根 → 全局 `skills/` / `workspaces/` → 工作区根 `/mnt/d/platform` → 工作区各仓根（含 `z_rb/*`）→ 记忆根 `~/.config/opencode/workspaces/.opencode` → 全局仓 `~/.config/opencode`；任一基址命中即视为存在。
- 跳过：fenced code block；含 `< > * { } $`、空格、`=`、逗号的模板或命令片段、URL、版本号、类型/API 名（如 `net/http`、`title/type/date/repo`）；无路径分隔符的裸文件名先按上下文人工判断。
- 归 ambiguous（不算 dead）：单段通用目录（`commands/`、`src/`、`images/`）、`.opencode/` 项目相对路径、`repo_root/` 占位、分支名（`hotfix/...`）、绝对容器/路由路径；仓库 `AGENTS.md`/`CLAUDE.md` 中按包相对目录书写、无法按基准解析的路径（reason `repo_relative_context`）。
- 历史或否定说明里的旧路径不算现行死链：历史归档（`docs/archive/`、记忆根 `archive/`、`z_archive/`）、“已移走 / 已移除 / 已迁 / 现已不存在 / 归档到 / 不依赖 / 不得 / 禁止 / 不存在的跳过”等行。
- 修法：指向新位置；无替代则删行；不留“已移走”的历史表项。
- 死链扫描用本 skill 的 `scripts/link_scan.py`（默认按阶段 1.1 范围扫描，跳过生成的 `openspec-*` 项目 skill；可传文件/目录，`--json` 输出，发现 dead 退出码 1）；需要扩展解析/过滤规则时直接迭代该脚本，不在对话里反复现写临时脚本。

### 1.3 错误事实

- 版本号、命令、端口、路径：与 `package.json` / `go.mod` / 脚本 / README 交叉核对。
- 不能确认的标“未验证”，不猜。

### 1.4 重复 / 双源

- 跨文件同段：仓级保留，上层删重复；但仓必须自包含。
- 同文件重复：删后出现的那段。
- AGENTS 与 README/代码同事实：AGENTS 只留指针。
- 会持续变长的案例库/台账：迁 memory（事实）或按需 skill，不留在常驻规则。
- **机制型 skill vs 教程 / 地址本 / 仓规则**：机制 skill（如 `memory`）是规则源；`docs` 只放背景/示例/FAQ，`README` 只放事实/参数，仓 `AGENTS.md` 只放仓级差异。同一规则在两层都以命令式写出 → 双源；先定源，另一层改指针。
- README / 教程等事实/说明层出现命令式规则（“禁止…”“必须…”）→ 归 AGENTS 或 skill，该层只留事实/示例/指针。
- 删除 / 改名 / 移动文档或 skill 时，同一次改动里全仓 grep 旧名（路径 + skill 名 + 文件名）并清掉引用，不留悬空指针。
- 检查方法：按「状态 / 位置 / 模板 / 授权 / 索引 / 工具」六类，逐类问“这条规则在别处是否也以命令式写出？”标题/触发词相同只是入口重叠，语义重复才是双源。

### 1.5 常驻膨胀

- 只在一类任务用的流程 → skill；跨任务 / 安全 / 违反即事故 → 留常驻。
- 频率判据：每周都用留；每月一次可迁 skill；一次性历史删或 memory。
- 迁 skill 时 AGENTS 必须留 2–4 条不可协商项，防 skill 未加载。
- 新 skill 索引成本约 60 token/个，计入账。

### 1.6 决策矩阵

| 判定 | 条件 | 动作 |
|---|---|---|
| KEEP | 项目特有、跨任务、违反即事故 | 留，压缩措辞 |
| MOVE | 任务型、低频、细节多 | 迁 skill；AGENTS 留触发 + 硬规则 |
| CUT | 重复、过时、可从代码/README 取得 | 删；先确认独有内容已覆盖 |

- 仓级规则不迁工作区/全局：仓随 Git 走，工作区/全局是本机。
- 高频规则不迁 skill：加载成本 > 常驻成本。
- 删除用 `mv` 到 `/tmp/opencode/`，禁止 `rm`；`mv` 前按全局操作红线查 `/tmp` 余量。

### 1.7 记忆库体检

范围：按工作区文档 README「记忆层」列出的每个记忆根，检查活跃 `MEMORY.md`、`tracking/`（例外根另含本仓 `memory/`）；`archive/` 只核索引/链接，不审正文。先跑 `memory-lint`（结构校验），再跑本 skill 的确定性体检脚本（只读、不自动改文件）：

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/memory_scan.py \
  --root <记忆根> [--root <另一记忆根>] [--stale-days 60] [--json]
```

- 默认 `--root` 为工作区记忆根 `~/.config/opencode/workspaces/.opencode`；例外根逐个传入。文本输出默认只列 high/medium，low 级候选加 `--show-low` 查看；发现 high/medium 退出码 1。
- 脚本确定性检查：`MEMORY.md` 链接缺失/孤儿/重复、索引日期与 frontmatter `updated`/`date`、索引状态与 frontmatter `status`、frontmatter 必填字段/`updated`/`template` 缺失、活跃文档超过 `--stale-days` 未更新、反引号文件路径锚点缺失（low 候选，人工复核）。
- 输出问题索引（编号 / 严重度 / 位置 / 证据）写入报告阶段 1；高/中问题按 1.8 闸门停下确认，不自动改文档。
- 内容深读（版本/接口/schema/语义过时）只做定向核对：脚本 high/medium 命中项，以及 `deploy-prep`、`run-local`、API/schema/版本类文档与对应仓库代码/版本交叉核对；**不是每轮全量逐篇重审**。全量人工审计成本高（约 43 轮 / 280 次工具 / 45 分钟），仅在命中或用户点名时展开。
- 归属与去重：部署清单归 Deployment 仓；各服务 `run-local` runbook 归 `run-local` skill `references/`；工作区参考/分析/决策备查统一为 `tracking/` note，不再设工作区 `memory/`；Deployment 长期事实/参考用 `tracking/` 的 `fact-todo-v1`；仅仍保留 memory 的例外根按工作区文档/`memory` skill 核对 `memory/`。
- 改前取证：读原文 + 仓库代码/版本；改后跑 `memory-lint --repo <记忆根的父目录>`（0 新增 error）并重跑 `memory_scan.py`；文档改动遵守 `memory` skill 授权/索引同步，不自动 commit。

### 1.8 阶段 1 输出、闸门与验证

- 输出：问题索引（编号 / 一句话 / 严重度 / 位置），写入报告阶段 1；确认后再展开证据与方案。
- 一次只改一项或一组同源项；规则内容类改动（压缩 / 迁移 / 删除）才给 KEEP/MOVE/CUT 表和前后 token；死链、过期事实等修复直接列改法。
- 改前取证：读原文 + `git diff`/`git show`；备份到仓外或依赖 git（`/tmp` 会被清）；`mv` 到 `/tmp` 前先查余量。
- 改后验证：`link_scan.py`、`memory_scan.py`（若动记忆库）、token 重算、标题结构、skill 是否被 harness 识别；验证结果写入报告。
- 严重度口径：高 = 规则冲突 / 会误导行为；中 = 死链 / 过期事实 / 双源；低 = 措辞 / 重复 / 噪音 / 锚点候选。

## 阶段 2 Skill 体检

按 `references/skill-audit.md` 执行静态检查；本阶段不读会话。

- 范围：全局 `skills/*/SKILL.md` + references + scripts，以及仓内 `<repo>/.opencode/skills/*`（含 `z_rb/*`）；排除名单见 `references/skill-audit.md`（当前：`archify`、`grill-me`、`web-tools-guide`，非用户自写/非用户维护，不审；项目副本同名跳过）。
- 每个 skill 检查：触发词/description 与内容匹配、流程与闸门可执行、单源与引用/脚本一致、跨 skill 边界与重叠、体积与常驻成本、项目副本漂移、规则归属（规则源在 skill；docs/README/AGENTS 只留事实/差异/示例）。
- 项目副本判断：`<repo>/.opencode/skills/<skill>/SKILL.md` 与全局 `diff --strip-trailing-cr` 后按 SAME / DIFF（漂移 or 本仓特化）/ 无全局源分类；无全局源的跨项目副本（如 `anti-fake-test`）考虑提升或说明原因；生成类（`openspec-*`）不提升，只登记来源。
- 重叠判断必须读规则段落，不只看标题/触发词；同一规则换一种说法也算重叠。
- 输出：按 skill 分组的问题索引 + 迭代改法 + 验收判据，写入报告阶段 2；停下确认后修改，改后校验引用、脚本与相关测试；然后进入阶段 3。

## 阶段 3 会话证据与效率审计

> 工具：`scripts/skill_scan.py`（机械全量）、`scripts/session_audit.py`（效率指标）；会话原始读取仍用 `session` skill 的 `list/summary/turn/step/context/raw`，本 skill 不重复实现。
> 口径与深读规则：`references/skill-audit.md`、`references/audit/README.md`；报告索引：`references/audit/CHANGELOG.md`。

### 3.1 机械全量扫描（必须，覆盖窗口内全部会话）

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/skill_scan.py \
  --since YYYY-MM-DD --until YYYY-MM-DD --exclude "$OPENCODE_SESSION_ID" --json
```

- 从 `skill` 工具调用建立 skill→会话索引；输出加载会话数、主/子分布、体量档位与需深读清单；信号含高摩擦轮、疑似用户纠正、工具错误 ≥2、shell heredoc、skill 调用失败；必深读异常为高摩擦轮、疑似用户纠正、skill 调用失败（`field-ops` 另含 heredoc），其余信号记录供人工追加（见 `references/skill-audit.md`）。
- 确定性信号 100% 覆盖；排除名单中的 skill 不审。索引只覆盖显式 `skill` 工具加载；直接 Read 或提示词注入不在内，“该加载没加载”作为未覆盖风险单独标注。
- 机械结果不等于语义结论，不得写成“已全量深读”。

### 3.2 语义深读与派发

- 低频（加载 ≤10 场）：**全部深读**，不抽查（如 `rules-audit`、`run-local`）。
- 中频（11–30）/ 高频（>30）：机械全量 + **所有必深读异常会话全读**；高频正常会话不逐场深读，报告显式写未深读数；必要时可追加正常样本并标明抽样。
- 0 样本 skill：只记 `0 样本`，会话侧不审（阶段 2 静态照常）。
- 子 Agent 默认按**会话切片**派发（每片 10–20 场），一个子 Agent 覆盖该片涉及的多个 skill，不按 skill 重复扫同一批会话；低频 skill 可合并给一个子 Agent 全量深读。派发遵守 `subagent-orchestration`（模型选择、上下文预算、状态回报）。
- 深读输出：skill / `session_id + turn` / 证据 / 问题 / 严重度；报告写覆盖台账：`skill | 加载场次 | 机械覆盖 | 需深读 | 已深读 | 未深读及原因 | 发现`。

### 3.3 会话效率审计（基线 / 复测）

> **步数只是筛查信号，不是效率判定**：输出含分层汇总（主会话 / 子 Agent（doc-write）/ 子 Agent（其他）/ 全量）、步数筛查、摩擦信号、任务类型、短轮高摩擦与高摩擦候选；结论不得只凭步数写“达标/未达标”，需结合结果/返工与 3.4 下钻定性。趋势对比只用同口径（主会话对主会话，或全量对全量），不要拿主会话基线和全量复测直接对比。

- 运行：
  ```bash
  python3 ~/.config/opencode/skills/rules-audit/scripts/session_audit.py \
    --since YYYY-MM-DD --until YYYY-MM-DD --top 12 --json
  ```
- 方法/指标口径/命令/参考线见 `references/audit/README.md`；报告须标注入群口径（主会话 / 全量）并做分层汇总；不在规则文本里复制具体数字。
- 阶段报告写入：指标表、同口径对比、异常候选；旧报告不改。只有根因落到规则/skill 时才进入 3.4 迭代；工具/环境/任务性质问题另处理。

### 3.4 会话驱动的 skill 迭代（基于会话历史）

> 适用：用户反馈 skill / 提示词「不好用、费交互、总漏触发」，自查 / `session_audit.py` 发现异常长轮或工具错误，或要求基于最近 N 天会话复盘迭代。

1. **取信号（AI 自主扫描）**：默认流程用户只需给时间窗 / 主题（如「复盘最近 10 天」），AI 自行用 `session` skill 枚举会话，并用 `session_audit.py` / `skill_scan.py` 取候选；再对候选读 `summary` → `turn` / `step` / `raw`，看用户原话、失败命令、工具错误与调用分布，自主筛出异常会话并给候选清单（编号 / 会话 / 证据）；**不需要用户先手工列出异常会话**。用户点名某会话 / 某主题时，直接从该会话 `summary` → `turn` / `step` / `raw` 入手，再视需要拉时间窗扫描同类问题。
2. **找候选三类**：高摩擦轮（同轮重复编辑/重复读取/重复命令/工具错误/疑似纠正 ≥2 项）或短轮异常（<20 步但高摩擦）、长轮且伴随返工/错误；用户抱怨/追问（「为什么没触发」「效率太低」「阶段太多」）；重复工具错误、绕过或手工补步骤。**长轮本身不等于低效，短轮也不等于健康**：步数只用于排序候选，必须结合摩擦信号与任务结果判断。
3. **立证据 + 定根因**：每条候选落到 `session_id + turn + 用户原话或量化数字`（步数 / 工具数 / 错误信息 / 摩擦信号），先分清根因属于哪类：**规则冲突 / 表述过宽、工具实现或依赖失效（脚本 / 接口 / 数据源不可用）、缺命令 / 缺示例、任务本身复杂**；再定位到具体规则源（全局 `AGENTS.md` / `README.md`、工作区 `AGENTS.md` / `README.md`、仓 `AGENTS.md`、skill、脚本）行。证据不足不立项，不用规则补丁掩盖工具 bug；复杂任务长轮健康的不进入规则改动候选。
4. **定最小改法与判据**：每个发现先定最小改法，明确唯一规则源落点候选：全局 `AGENTS.md`、全局 `README.md`、工作区 `AGENTS.md` / `README.md`、仓 `AGENTS.md`、skill（SKILL.md / references）、脚本；**只改一处规则源**（其余层改指针或留事实），写可验证判据/成功标准（如「execute 前 6 轮→1 轮」「峰值 ctx 降 50%」「28/36 步→个位数」或具体场景复测）；多个发现可同批，但逐项列证据 / 落点 / 改法 / 判据并确认，不顺手扩无关范围。
5. **改后验证**：工具/脚本改动在代表性会话上复跑核对输出与统计；规则/提示词改动按同一指标对比改动生效后的新会话 before/after，达标才收口，不达标继续改或回退；报告写验证会话 id 与数字。
6. **输出**：问题索引（编号 / 严重度 / 证据 / 位置）→ 逐项改法 → 改动文件 / commit（提交后记 hash）→ 改后验证表；不 commit。

### 3.5 阶段 3 输出与闸门

- 输出：机械扫描台账 + 深读覆盖台账 + 效率指标 + 问题/迭代候选索引，写入报告阶段 3；停下确认后修改并验证；然后进入阶段 4。

## 阶段 4 复验与收口

1. 汇总各阶段改动与改后验证：`link_scan.py`、token 重算、`memory-lint` 与 `memory_scan.py`（若改记忆规则/索引/文档）、脚本编译/测试、`skill_scan.py` / `session_audit.py` 复跑（如涉及）。
2. 报告补齐：实际改动文件（与 `git diff` 一致）、未做项、风险、需下轮验证项、下一轮基线摘要。
3. 追加 `references/audit/CHANGELOG.md` 一行（阶段化评审表；含效率指标时同时更新效率表）；冻结本轮报告，旧报告不改。
4. 不 commit；向用户报告实际改动文件 + 未做项 + 风险 + 下轮基线。

## 反例

- 把仓级宪法迁到工作区（别人 clone 后规则缺失）。
- 把每周都用的命令格式迁 skill（每次多一轮加载）。
- 删例子但留下无法执行的抽象规则。
- 先改后问；一次改十几个文件不报清单。
- 用 `/tmp` 当唯一备份。
- 相信旧会话总结，不核对当前文件。
- 只读会话不扫旧名，迁移/改名后的旧引用漏检。
- 只比对 skill 标题/触发词，不读规则段落，漏掉“同一规则换一种说法”。
- 把教程/README 里的规则表当事实保留，导致 skill 和教程各改各的。
- 用抽检代替机械全量；一个子 Agent 一个 skill 重复读同一批会话；未深读会话不写进覆盖台账。
- 阶段之间未经确认自动继续；未写阶段报告就进入下一阶段。

## 验证清单

- [ ] 阶段 0 基线已读（遗留/待验证项标注 已解决/复发/新增）
- [ ] 近期变更残留扫描已跑（git log + 会话窗口旧名 grep，历史归档除外）
- [ ] 所有 `.opencode/` / 绝对路径引用存在（`link_scan.py`）
- [ ] 版本号与 package.json/go.mod 一致
- [ ] 无跨文件重复段（grep 关键句）
- [ ] 每个未排除 skill 的触发词与内容匹配、项目副本 SAME/DIFF/无全局源已列（排除 CRLF 噪音）
- [ ] 机制型 skill 与 docs/README/AGENTS 无规范性重复（规则只在 skill，其他层只放事实/差异/示例）
- [ ] 记忆库体检已跑（`memory-lint` + `memory_scan.py`）；high/medium 已列索引并复核，深读范围已写明
- [ ] 排除名单（`archify` / `grill-me` / `web-tools-guide`）未被审核（阶段 2/3 均排除）
- [ ] 阶段 3 机械扫描覆盖窗口全部会话；低频 skill 全读；中高频必深读异常会话全读；覆盖台账写明未深读
- [ ] 会话驱动迭代：根因分类 + before/after 证据（`session_id`、turn、原话或数字）已记录
- [ ] 前后 token 同口径
- [ ] 阶段化报告已按阶段写入并冻结；`CHANGELOG.md` 已追加
- [ ] 改动文件清单与实际 diff 一致
