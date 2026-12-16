---
name: memory
description: 记忆协同机制与文档写入规则：tracking 状态流转与三模板（feature-v1 / note-v1 / fact-todo-v1）、frontmatter、MEMORY 索引、关联资产、写入授权与归档。所有 tracking 新建/更新统一走回溯组装（默认当天会话，可指定最近 N 天或具体会话），细则见 references/tracking-retro.md。触发：写/改/归档记忆 / 新建或更新 MEMORY、tracking / 关联资产 / 记录tracking文档 / 整理tracking / 回溯记录 / 记录结论 / 归档任务 / 索引同步 / 记忆机制。
---

# memory — 记忆协同机制

> 本 skill 是记忆机制的唯一真相源，面向大模型，只写可执行规则；写 / 改 / 归档 / 移动记忆前加载；只读检索按索引直接读，不强制加载。
> 2026-10-24 重构（终态物理移出、status 词表化）；2026-11-03 改为写入授权制（§3）；2026-11-04 引入“任务 / 主题笔记”模型并由 `memory-mechanism.md` 转为 skill。
> 2026-11-23 双域 tracking：部署域 + 工作区代码/跨仓域；工作区 `MEMORY.md` 汇总工作区/服务仓活跃条目（例外根入口见 `## 仓库记忆入口`）。
> 2026-12-16 例外根（以工作区文档 README「记忆层」为准）活跃条目只在本仓 `MEMORY.md` 维护；工作区 `MEMORY.md` 只在 `## 仓库记忆入口` 放链接，不复制详情。
> 2026-11-24 新增关联资产层（工作区/跨仓在记忆根 `assets/`，单仓在 `<repo>/.opencode/assets/`；lint 不扫描；归档文档的截图也在此，链接用 `../../assets/`）。
> 2026-11-24 简化字段规则：必填仅 `title/type/date/repo`；不再校验 summary 长度、topic 格式、模板章节/版本、task 冻结、blocker/superseded_by；位置/索引/时间线仍强制。
> 2026-12-16 退役 `TOPICS.md` 主题索引（工作区 / 例外根移除，`memory-lint` 不再校验）；主题检索走 `MEMORY.md` + `memory-lint --search`，别名可写进 frontmatter `topic`/`tags` 或正文。
> 2026-12-16 记忆层收敛：工作区 / Deployment / Practice 均无 `memory/` 层；活跃文档统一在各自记忆根 `tracking/`，仅三种模板：`feature-v1`（task）、`note-v1`（note 时间线）、`fact-todo-v1`（note 事实+待办；仓库主文档与长期参考）；`run-local` 手册归 `run-local` skill references。
> 2026-12-16 §2 为「状态机与状态流转」：status+物理位置+索引三者一致，含独立需求文档与主台账联动清理。
> 目录结构与 Git 透明等事实见工作区文档 `README.md` 的「记忆层」（`~/.config/opencode/workspaces/`）；行为约束见工作区文档 `AGENTS.md`。

## 0. 使用方式

- **参数源**：本 skill 只定义通用机制；具体记忆根、例外仓库、索引位置、工具路径由工作区文档 README 的「记忆层」提供。开始任何记忆操作前先读该段；缺段先问，不猜。文中 `<memory-root>` / `<deployment-root>` / `<exception-root>` 由该段解析；`<memory-root>` 是工作区记忆根（当前 `~/.config/opencode/workspaces/.opencode`），文中“工作区 `MEMORY.md`”等逻辑名均指该根下的文件。
- 写 / 改 / 归档 / 移动任何记忆根（`MEMORY.md` / `tracking/` / `archive/`）前必须先加载本 skill（含更新已有 tracking 台账的状态/待办）；用户仅授权执行任务不等于授权写记忆，需用户明确要求或先问（§3）；只读检索按 `MEMORY.md` 直接读，不强制加载。
- 默认不写；没有用户要求，不新建、不修改任何记忆文档（§3）。
- 写入前按 §3 自检；写完后同步索引并跑 `memory-lint`（§4）。
- **Tracking 写入**：所有 tracking 新建/更新统一走 `references/tracking-retro.md`（回溯组装）；默认只看当天相关会话，用户可指定最近 N 天或具体 session id。不要再“直接套模板写当前结论”。
- 会话提取/分析用 `session` skill 的 distill 模式；本 skill 只提供规则，不负责提取。
- **索引同步**：新增 / 移动 / 归档 / 删除 / 合并记忆文档时，按 `references/index-sync.md` 执行；本文件只留原则。

### 0.1 规则地图（谁负责什么）

| 文件 | 角色 | 只放 | 不放 |
|---|---|---|---|
| 本 skill | 机制唯一源 | 状态机、三模板、索引、授权、同步流程 | 具体记忆根、仓级文档格式 |
| 工作区 `README.md`「记忆层」 | 参数事实源 | 记忆根、例外仓库、Git 透明、工具路径 | 行为规则（指向本 skill） |
| 仓 `AGENTS.md` | 仓级差异 | 本仓文档格式、判定矩阵、案例 | 通用机制（指向本 skill） |
| `memory-lint` / `memory-guard` | 执行层 | 校验规则、基线、违规提示 | 规则解释（注释引用本 skill） |

## 1. 分层与路由

判定一句话：**工作区、Deployment、Practice 均无 `memory/` 层；活跃文档统一进对应记忆根的 `tracking/`，任务 / 主题笔记 / 参考分析 / 决策备查用三模板：`feature-v1`（task）、`note-v1` / `fact-todo-v1`（note）；操作手册类归对应 skill references；终态物理移入所在根 `archive/tracking/<repo>/`。任务跟主题域走：部署域 → 部署根，其余 → 工作区；各根 `MEMORY.md` 只维护本根/本仓条目，工作区不复制例外根详情。**

| 层 | 位置 | 放什么 | 生命周期 |
|---|---|---|---|
| 索引 | 记忆根 `MEMORY.md`（工作区唯一入口）+ 工作区文档 README 列出的例外根 `MEMORY.md` | `MEMORY.md` 按位置列本根/本仓文档；工作区只列 `tracking/` 条目；工作区只放例外根入口链接，不复制条目 | 人工维护分组 |
| 任务 | `<memory-root>/tracking/`（代码/跨仓域）或 `<deployment-root>/.opencode/tracking/`（部署域）或 `Practice/.opencode/tracking/`（未迁仓例外） | `type: task` + `template: feature-v1`：有交付物、会结束的工作项；单仓 task 默认按仓库聚合到一篇主台账（待办为 `###` 子章节）；跨仓待办可单独立文，或用户明确指定独立主题 | 有生命周期（见 §2） |
| 主题/参考笔记 | 同上 | `type: note` + `template: note-v1`（时间线：主题笔记/分析/探索/决策备查）或 `fact-todo-v1`（`## 事实` + `## 待办`：长期事实/参考/仓库主文档）；无 `status` | 持续更新或归档 |
| 关联资产 | 工作区/跨仓：`<memory-root>/assets/<资产名>/`；单仓：`<repo>/.opencode/assets/<资产名>/` | 测试工具、操作脚本、任务证据截图（含归档文档的截图）；每目录一份 `README.md` | 只过时，不闭环 |
| 归档 | `<memory-root>/archive/tracking/<repo>/`（代码/跨仓域）、`<deployment-root>/.opencode/archive/tracking/`（部署域）、`Practice/.opencode/archive/` | 终态任务/终态主题笔记本体；索引在各根 `archive/MEMORY-ARCHIVE.md` | 只追加，不删除 |

- 工作区文档 README 的「记忆层」定义所有记忆根与例外仓库；本 skill 不硬编码仓库清单。服务仓 `.opencode/` 只保留 `skills/`、`commands/`、`memory-lint-baseline.json`、`.gitignore`、可选的 `opencode.json`、`assets/` 和运行时产物；记忆文件（`MEMORY.md` / `tracking/` / `archive/` / `memory/`）只存在于记忆根，禁止出现在服务仓 `.opencode/`。
- **归属按主题属于谁判断，不按会话所在仓库判断**：部署相关 → 工作区文档 README 指定的部署根 `tracking/`；某仓代码 / 跨仓主题 / 参考 / 决策备查 → 工作区 `tracking/`；操作手册（如各服务 run-local）→ 对应 skill 的 `references/`。判断不了先问用户。
- `tracking/` 是活跃文档唯一位置：任务与 note 都平铺在这里，不设 `memory/` 分层；终态文档物理移出到 `archive/tracking/<repo>/`，不是只改字段。

### 仓库记忆入口（工作区入口）

索引分组 / 入口标题由工作区文档 README 的「记忆层」指定；服务仓不再有项目记忆索引，工作区索引按仓库分组列出 `tracking/` 文档（无 `memory/<repo>/` 分组）。

- cwd 是工作区根：读工作区 `MEMORY.md`；例外根任务再读本仓 `MEMORY.md`。
- cwd 是服务仓：直接读工作区 `MEMORY.md`（服务仓无本仓索引）。
- cwd 是例外根：先读本仓 `MEMORY.md`，再读工作区 `MEMORY.md`（tracking / 跨仓事实）。
- 目标仓库判断不了：先问用户，不猜。

**例外根（以工作区文档 README「记忆层」为准）**：活跃条目由各自本仓 `MEMORY.md` 维护；工作区 `MEMORY.md` 只在 `## 仓库记忆入口` 放指向其 `MEMORY.md` 的绝对链接（受 `.opencode/external-roots.json` 白名单约束），不复制条目详情。

- 检索顺序：先读入口（本仓 / 工作区 `MEMORY.md`）→ 按任务加载目标仓索引 → 跨仓再读工作区 `MEMORY.md`；查主题用 `memory-lint --search <关键词>`。
- **活跃 task 聚合**：同一仓库的待办默认只有一篇活跃 tracking 主文档（如 `rbEdgeServer.md` / `rbiotserver.md`；无则新建 `<repo>.md`），新增/更新待办写成 `###` 子章节，不再按 topic 平行新建同仓文档；仅涉及多个仓库的待办可单独新建文档（frontmatter `repo: workspace`，`related_repos` 列涉及仓库），或用户明确指定独立主题需求文档（如 `feature-v1`）。
- **仓库主文档结构**：每个代码仓库一个 `<repo>.md`，固定分 `## 事实`（现行事实/机制/参考/决策记录）与 `## 待办`（需求/讨论/待办/未决）两节；长证据时间线、长方案、长 Q&A、跨仓专题等保留独立 `tracking/<topic>.md` note，主文档只放摘要与链接（不重复展开）。`note-v1` 专题笔记仍按主题维护（同题优先追加）；长期事实/参考/决策备查用 `fact-todo-v1`。
- **task 台账内容边界**：只保留目标/现状、未解决待办、关键决策与验证证据；不写部署进度、命令流水、已解决旧问题清单；已解决事项按授权移出/归档或删章节（维护类写入受 §3 授权约束）。
- `fact-todo-v1` 的长期事实/参考放 `## 事实`，需求/讨论/待办/未决放 `## 待办`；不要把草稿、过程记录、临时想法灌进长期记忆。

## 2. 文档规范

### 状态机与状态流转

> 状态由 frontmatter `status`（仅 task 有）、物理位置、索引位置三者共同表达，三者必须一致。

| type / template | 活跃态（`tracking/`） | 终态（归档态） |
|---|---|---|
| `task` / `feature-v1` | 未开始 / 进行中 / 受阻；位置：所属记忆根 `tracking/` | 已完成 / 已放弃 / 已被取代；位置：所在根 `archive/tracking/<repo>/` |
| `note` / `note-v1` | 无 `status`；时间线（`### YYYY-MM-DD` 条目）；位置：所属记忆根 `tracking/` | 无 `status`；物理移入所在根 `archive/tracking/<repo>/` 即进入终态 |
| `note` / `fact-todo-v1` | 无 `status`；`## 事实` + `## 待办`；位置：所属记忆根 `tracking/` | 无 `status`；物理移入所在根 `archive/tracking/<repo>/` 即进入终态 |

**流转规则**

1. **活跃 → 终态**：改 frontmatter `status`（仅 task；note 无 status）→ `mv` 到所在根 `archive/tracking/<repo>/`（部署域为 `<deployment-root>/.opencode/archive/tracking/`；Practice 为 `Practice/.opencode/archive/`）→ 活跃索引移除条目、归档索引追加条目（例外根只改本仓 `MEMORY.md` / 归档索引，工作区只保留入口链接）→ 清理/改写其它活跃文档中的指针 → 跑 `memory-lint`。文件动作与索引改动必须在同一次操作内完成（授权见 §3），不自动 commit；完整顺序见 `references/index-sync.md`。
2. **终态准入**：终态只能从活跃态进入。`已完成` 必须验收通过（实现完未验证只能保持活跃态，必要时在 `blocker` 写受阻原因）；`已放弃` 需用户拍板；`已被取代` 必须写 `superseded_by`。
3. **独立需求/专题文档与主台账联动**：用户指定独立主题的 `task` 文档（如 `feature-v1` 需求文档）活跃期由主台账 `<repo>.md` 保留简要摘要/待办行/指针；需求文档的「实施现状」章节活跃期留空，不填进度或实现流水；完成归档时该章节补一句话并关联 Git commit hash，同时同一次操作删除主台账对应待办行、摘要章节与活跃指针，不把已完成项留在活跃台账或活跃索引中。
4. **位置/状态不变量**：活跃 `tracking/` 不得出现终态 status；`note-v1` / `fact-todo-v1` 不得带 `status`；终态文档不得留在 `tracking/` 或活跃 `MEMORY.md` Tracking；`archive/MEMORY-ARCHIVE.md` 只收终态文档。
5. **状态词与阻塞**：「待决策 / 待实测 / 待板测 / 等现场 / 未部署」不是状态，是受阻原因，写进 `blocker`（或作为待验证内容写进 `note-v1` 时间线/正文），不要造新 status。
6. **归档不删除**：终态文档不压缩过程记录，归档即冷存储；只有新闭环的文档按「决策 + 现状」写。删除唯一场景：内容 100% 被另一篇覆盖且无引用、经用户确认后 `mv` 到 `/tmp`（禁止 `rm`）。
7. **模板唯一**：当前新文档仅允许 `feature-v1`（task）、`note-v1`（note 时间线）、`fact-todo-v1`（note 事实+待办）；存量旧模板（`task-v2` / `task-v1` / `topic-note-v1` / `topic-v1` / `qa-v1` / `knowledge-v2` / `howto-v1`）只作历史归档兼容，不再用于新文档，既有归档不改写。

### frontmatter

```yaml
---
title: 四仓 DDL 声明风格统一
type: task
topic: ddl-schema
status: 进行中
date: 2026-10-10
updated: 2026-10-24
repo: <repo>
related_repos: [<repo-a>, <repo-b>]    # 可选：只读/依赖/涉及仓库
summary: 三仓 DDL 写法统一，openGauss 走转换层   # 可选，一句话
template: feature-v1
tags: [feature]                                   # 可选
blocker: 待用户拍板方案 A/B                      # 可选：受阻原因
superseded_by: tracking/xxx.md                  # 仅 已被取代
---
```

```yaml
---
title: Nacos 配置中心（草稿）
type: note
topic: nacos-config
date: 2026-11-04
updated: 2026-11-04
repo: <deployment-repo>
summary: 配置分发、鉴权、启动流程的初步梳理
template: note-v1
---
```

- 必填：`title / type / date / repo`。其余字段可选：`topic / status / updated / summary / template / related_repos / tags / blocker / superseded_by`。`status` 只用于 `feature-v1` task（`未开始/进行中/受阻/已完成/已放弃/已被取代`）；`note-v1` / `fact-todo-v1` 不得带 `status`。字段值不再校验长度、格式或先后顺序。
- `template` 仅取 `feature-v1` / `note-v1` / `fact-todo-v1`。
- `repo`：写**主题归属仓库**，不写会话所在仓库；跨仓归属写 `workspace`（多主责才写数组）。`related_repos` 可选，写只读/依赖/涉及的其它仓库（内联数组）；`tags` 可选，不参与状态机。
- `topic` 可选，建议小写、无空格（lint 不再校验格式）。
- 丢弃旧字段：`name / description / metadata / node_type`。
- 文件名不再校验类型前缀；文件名要能看出内容：不用 `deploy-prep` / `run-local` / `notes` / `misc` / `tmp` / `todo` / `draft` 等泛词；`tracking/` 内 basename 必须唯一，冲突时加 `<repo>-` 前缀。`memory-lint` 检查 `duplicate_filename` / `vague_filename` / `filename_too_short` / `filename_mismatch`。
- frontmatter v2 判定：含 `topic` 或 `template`，或 `date >= 2026-10-25`；未判定的存量继续走旧规则。

### 模板

位置：`~/.config/opencode/templates/tracking/`，当前仅有三种：

| 模板 | 适用 | 建议章节（骨架参考） |
|---|---|---|
| `feature-v1` | `type: task` 需求/实施任务 | 需求 / 方案 / 最终采用 / 排查·实施记录 / 结果 / 遗留·下一步 / 来源 |
| `note-v1` | `type: note` 时间线笔记 | `### YYYY-MM-DD` 条目（按日期升序，无 status） |
| `fact-todo-v1` | `type: note` 长期事实/参考/仓库主文档 | `## 事实` + `## 待办`（无 status、无时间线） |

- 新文档从对应模板生成并声明 `template:`；**lint 不再校验模板文件是否存在或章节是否齐全**，模板只作骨架参考。选择：任务用 `feature-v1`；带时间线的主题/分析/探索用 `note-v1`；仓库主文档、长期事实/参考/决策备查用 `fact-todo-v1`。
- `feature-v1` 需求文档模板是骨架参考、**不是固定章节**，可按实际内容删减合并；组织原则是层级扁平、单主线清晰（常见骨架：`需求分析`（现象描述 / 根因分析 / 核心问题讨论 / 需求目标）、`方案与实施`（最终采用 / 方案与决策台账）、`结果与边界`（实施现状 / 边界与遗留）、`相关资产`（相关文档 / 相关会话 / 相关证据））；同一层内子块用加粗标签而非继续加标题，避免多层标题、重复事实与分散注意力；`实施现状` 活跃期留空，关闭归档时补一句话并关联 Git commit hash。
- 存量旧模板（`task-v2` / `task-v1` / `topic-note-v1` / `topic-v1` / `qa-v1` / `knowledge-v2` / `howto-v1`）已归档，仅存量兼容、不再作为新文档模板；既有归档不改模板名。
- `template: note-v1` 的时间线仍强制：至少一条 `### YYYY-MM-DD`，按日期升序；`template: fact-todo-v1` 用 `## 事实` + `## 待办`（无时间线、无 status）。
- 改模板升版本，只对新文档生效，存量不追溯。

### 索引

`MEMORY.md` 继续做**位置索引**：服务仓不维护项目索引；工作区索引只列本根 `tracking/` 条目；例外根（Deployment / Practice）索引在本仓 `MEMORY.md` 列本仓 `tracking/` 条目；工作区只保留入口链接，不复制例外根活跃条目。

> 新增 / 移动 / 归档 / 删除 / 合并时改哪些索引、按什么顺序，见 `references/index-sync.md`。

```markdown
## Tracking — 正在追踪

### rbEdgeServer
- [任务标题](tracking/repo-task.md) — 进行中（2026-12-16）
- [时间线笔记标题](tracking/repo-note.md) — 2026-12-16
- [仓库事实与待办](tracking/repo.md) — 现行（2026-12-16）

> 归档文档索引见 `archive/MEMORY-ARCHIVE.md`。
```

- 条目一行建议 ≤100 字符（>100 warning `entry_long`），硬上限 160 字符（>160 error `entry_too_long`）；新条目追加到所属分组条目末尾。只允许「标题 + 路径 + 状态词」，禁止摘要；状态词取 §2 词表，v1 自由文本按语义映射（已修复/已闭环/已跑通 → 已完成，待决策/待实测 → 受阻）；`note-v1` 条目写日期，不写状态词；`fact-todo-v1` 条目写 `现行（YYYY-MM-DD）`。
- 条目日期统一写文档 frontmatter `updated`（旧文档无 `updated` 用 `date`），新增/修改文档时与索引同批对齐；`task` 索引词用 未开始 / 进行中 / 受阻。
- Tracking 节只放活跃文档；终态进各根 `archive/MEMORY-ARCHIVE.md`。
- 索引按 `### <repo>` 分组；`###` 不会被 lint 当作 section 边界；索引人工维护，不提供自动重建命令。
- 工作区 `MEMORY.md` 的 `## 仓库记忆入口` 用绝对路径链接例外根本仓 `MEMORY.md`（受 `.opencode/external-roots.json` 白名单约束）；例外根活跃条目只在其本仓 `MEMORY.md` 维护，工作区不复制详情。
- 主题定位不再维护独立索引：查主题用 `memory-lint --search <关键词>`（匹配 frontmatter `topic`、标题、文件名、正文，active 优先）；一个 topic 只保留一篇 canonical，多篇时先出合并计划，用户确认后才动。
- 章节级主题或别名可写进 frontmatter `topic` / `tags` 或正文，供 `--search` 命中；章节长大后拆成独立文档时同步 `MEMORY.md` 链接。
- 跨仓主题：canonical 在工作区 `tracking/` 文档；例外根仓库索引只放链接。

### 关联资产

- 位置：工作区/跨仓资产在 `<memory-root>/assets/<资产名>/`；服务仓单仓资产在 `<repo>/.opencode/assets/<资产名>/`；**不放** `tracking/` 内——那里的 `.md` 会被 lint 当记忆文档（缺 frontmatter、未登记 MEMORY）。
- 命名：用工具名或主题词（`dnsserver`、`2026-11-16-preprod-deploy`），不用泛词；同名冲突加前缀。
- 每个资产目录一份 `README.md`：用途 / 文件清单 / 关联文档 / 安装与启动 / 限制。资产 README **不是记忆文档**：不写 frontmatter、不进 `memory-lint` 扫描。
- 关联：文档正文用相对路径链接资产 README（`tracking/` 下写 `../assets/<资产名>/README.md`）；`MEMORY.md` 的 `## Assets` 只列资产 README，不列单个文件。
- 证据优先：有现场/运行态结论的文档，应先把截图、命令输出、哈希或日志片段作为证据；图片复制到资产目录并在正文嵌入，临时路径/外链只作来源，不作唯一证据。
- 生命周期：资产不随文档归档而移动；文档进 `archive/tracking/` 时资产留在 `.opencode/assets/`，文档内链接改为 `../../assets/<资产名>/`。资产废弃由用户确认后 `mv` 到 `/tmp`（禁止 `rm`）。
- Git：按项目 Git 规则追踪；二进制入库需用户拍板。

### topic

- 同一记忆根内，同一 topic 同时只能有 **1 篇未开始/进行中/受阻的 task**（lint error：`topic_duplicate_active`）；note 可多篇共用同一 topic（不做 lint 重复限制），靠 `--search` 查重与人工合并 canonical；task + note 可以同 topic 共存。
- 新建前先 `memory-lint --search <topic>` 查重；命中就追加 `## 阶段 YYYY-MM` 或更新既有 note，不新建文件。
- 同一 topic 的 canonical 只能有一篇；出现多篇时先出合并计划，用户确认后才动。

## 3. 写入时机（用户授权制）

**默认不写。** 没有用户要求，不新建、不修改任何记忆文档（`MEMORY.md` / `tracking/` / `archive/`），包括更新已有 tracking 台账的状态/待办进展。用户仅授权执行任务不等于授权写记忆，需用户明确要求或先问一句。

允许写入只有两种情形：

| 情形 | 动作 |
|---|---|
| 用户明确要求（「记一下」「写进 tracking」「更新记忆」） | 按 §2 模板写入，同步索引 |
| AI 判断值得留存 | **先问一句**（写什么 / 放哪 / 为什么），用户同意后才写 |

- 内容重要（方案拍板 / 根因确认 / 验证结果 / 会话末）**不构成写入理由**，只影响「值不值得问」。
- 代码审核、方案裁决、逐条 finding、命令输出默认只回话；有未闭环整改项时同样先问。
- compaction 前不自动落 checkpoint，只提示「有未落盘结论」并询问是否记录。
- 维护类改动（改 status / 移 `archive/tracking/` / 同步索引）同样受此门控：属于用户已批准的写入，或单独询问。
- **移动 / 删除 / 批量改记忆文档**：文件动作与索引更新必须同一次完成；按 `references/index-sync.md` 同步所在根索引（例外根只改本仓 `MEMORY.md`，工作区不复制条目），并对受影响记忆根跑 `memory-lint`；禁止裸 `mv` / `rm` 后分步修索引。`memory-guard` 只校验并返回违规列表，不自动回滚文件，也不撤销 shell 的 `mv` / `rm`；违规需按提示手动修正。
- **任务收尾**：`task` 完成后的 archive / `/tmp` 处置，以及把稳定结论抽成 note 必须用户确认。
- 不写：读了文件、跑了命令、中间失败但未排除假设、重复验证、命令输出原文。

### 写入前自检

- **授权**：用户明确要求，或已同意 AI 的提议？
- **归属**：按主题归属仓库判断，不按会话所在仓库？
- **目标仓索引**：已读目标仓 `MEMORY.md`，不是只看工作区索引？
- **查重**：跑过 `memory-lint --search <topic>`？
- **类型/位置**：`task` / `note` 在 `tracking/`；无 `memory/` 分层？
- **模板**：是否匹配 `feature-v1` / `note-v1` / `fact-todo-v1` 三模板之一？
- **文件名**：能看出内容，且 `tracking/` 内 basename 不重复？
- **索引**：`MEMORY.md` 是否同步？
- **跨根入口**：例外根条目只改本仓 `MEMORY.md`；工作区 `MEMORY.md` 只保留/校对 `## 仓库记忆入口` 链接，不复制详情？
- **校验**：`memory-lint` 是否通过，且没有新增 error？

## 4. 工具与检索

- 单一实现：`memory-lint` 安装到 `~/.config/opencode/bin/memory-lint`；源码 / 维护位置见工作区文档 README 的「记忆层」→「工具与例外」。
- L1 校验按记忆根跑：对工作区文档 README 列出的每个记忆根执行 `memory-lint --repo <root>`；工作区记忆根用 `--repo ~/.config/opencode/workspaces`（含 `.opencode` 的父目录）；例外根分别按本仓跑一次；校验范围是各自 `tracking/` / `archive/`（`assets/` 不在扫描范围）。服务仓 `--repo <repo>` 返回 `found:false`，不再使用。默认 baseline 模式（历史欠账不拦，新增错误拦），`--strict` 忽略 baseline；规则见 §2（工具入口与源码位置见工作区文档 README「记忆层」→「工具与例外」）。工作区不镜像例外根条目；跨根入口链接由工作区 lint 校验（external-roots），例外根条目由各根 lint/自检维护。
- L2 写入门 `plugins/memory-guard.ts`：按已知记忆根集合（默认与工作区 README「记忆根」一致，`MEMORY_GUARD_ROOTS` 可覆盖）+ 目标路径定位根，在一次调用内多根分别比对前后 hash/文件变化并跑 `memory-lint`，新增 error 汇总返回违规列表（不自动回滚文件）；覆盖工作区文档 README 列出的每个记忆根，并检查 `MEMORY.md`。
- 子命令：`--search` 检索、`--stats` 统计、`--write-baseline` 收缩基线（先开再清理：欠账写对应根的 `.opencode/memory-lint-baseline.json`）。
- 检索：会话开始读工作区 `MEMORY.md`（服务仓唯一入口）；例外根先读本仓 `MEMORY.md`。查主题用 `--search` 匹配 frontmatter `topic` / 标题 / 文件名 / 正文，active 优先。归档文档照样过 lint。
- `--stats` 的类型 / 状态分布用于每 20 篇或每月 review 一次，决定「改模板 / 合并文档 / 清账」；活跃 note（tracking 位置）计入 active，存量旧模板文档按既有语义计入。输出里的 `template section hints (advisory, not lint)` 只是按模板骨架做的参考统计，不影响 lint 通过。
- `MEMORY.md` 与归档索引人工维护，`memory-lint` 不提供自动重建命令；同步步骤见 `references/index-sync.md`。

## 5. 边界

- **项目记忆隔离**：服务仓项目记忆不进入全局配置仓库；工作区记忆根例外（2026-12-15 起在 `workspaces/.opencode/`，随全局仓 Git）。全局 skill / docs 不引用具体业务仓库路径。
- **tracking 写入**：所有新建/更新走 `references/tracking-retro.md`，默认当天会话，可指定最近 N 天或具体 session id；不存在“直接写当前结论”的旁路。
- 排查 / 根因 / 决策（无代码改动或未定案）：部署域 → 工作区文档 README 指定的部署根 `tracking/`，其余 → 工作区 `tracking/` 的 task 或 note，且须经 §3 授权。
- **审核不自动落盘**：代码审核 / 方案裁决的结论默认只在会话里回答；有代码改动的部分归 openspec change，未闭环整改项按 §3 先问后写。审核本身不构成建 tracking 文档的理由。
- 完成后 `status` 引用 openspec archive 作证据；openspec 记「改了什么」，tracking 记「为什么」。
- **openspec 零引用**：openspec 文档禁止引用 `.opencode/` 任何路径；tasks 禁止包含记忆维护动作。
- 引用方向单向：tracking 可引用 openspec，反向禁止。
- 仓库 README/INDEX 只放静态事实，禁止引用 `.opencode/` 任何路径；工作区文档 README 例外，它是工作区目录与记忆层事实的唯一真相源；运行时机制只放记忆文档（`tracking/`）。
- 存量 `design / analysis / debug / reference` 文档不自动迁移；按“一篇一篇处理”的流程，用户确认后再动。
- 资产不是记忆文档：`.opencode/assets/` 不进 `memory-lint` 扫描、不登记 `MEMORY.md` 的文档索引，只在 `MEMORY.md` 的 `## Assets` 列 README 链接；`tracking/` 内不放资产目录。
