# tracking-memory 详细规范

> 主文件 `../SKILL.md` 保留门控、核心不变量、防膨胀规则（单源）与写入授权制（单源）；本文件只存展开细则、完整表格、示例、自检清单与工具参数。

## 历史变更与目录事实

> 2026-10-24 终态物理移出、status 词表化；2026-11-03 改为写入授权制（现见 `../SKILL.md §6`）；2026-11-04 引入“任务/主题笔记”模型并转为 skill；2026-11-23 双域 tracking；2026-11-24 新增关联资产层并简化必填字段为 `title/type/date/repo`（不再校验 summary 长度/topic 格式/模板章节/task 冻结/blocker/superseded_by；位置/索引/时间线仍强制）。
> 2026-12-16：退役 `TOPICS.md`（主题检索走 `MEMORY.md` + `memory-lint --search`）；例外根活跃条目仅在本仓 `MEMORY.md` 维护；工作区/Deployment/Practice 均无 `memory/` 层，活跃文档统一 `tracking/` 三模板；`run-local` 手册归 `run-local` skill `references/`；状态机核心不变量见 `../SKILL.md §5`，完整流转见本文「状态机与状态流转」。
> 目录与 Git 事实见工作区 `README.md`「记忆层」；行为约束见工作区 `AGENTS.md`。

## 分层与路由（完整表）

### 5 层文档分级（L0～L4）

| 层级 | 对象 | 生命周期与规则 |
|---|---|---|
| L0 真相源 | 源码、配置、部署包 `README`/`docs`/`CHANGELOG`、`SITE_RECORDS/` | 权威事实唯一来源，记忆文档只引用不抄录 |
| L1 常驻规则 | 全局/工作区/仓 `AGENTS.md` | 每次会话注入，跨任务硬红线；不放细节台账 |
| L2 索引与主台账 | 记忆根 `MEMORY.md`、`<repo>.md`（`fact-todo-v1`） | 位置索引 + 现行结论/待办指针（不抄易变版本号/细则） |
| L3 活跃专题 | 记忆根 `tracking/*.md`（`feature-v1` / `note-v1`） | 推进中的任务/分析/过程实录；支持可选 `sources:` 跟踪上游漂移 |
| L4 冷归档与资产 | `archive/tracking/`、`archive/MEMORY-ARCHIVE.md`、`assets/` | 终态只追加不删；只查断链不跑上游漂移 |

| 层 | 位置 | 放什么 | 生命周期 |
|---|---|---|---|
| 索引 | 记忆根 `MEMORY.md`（工作区唯一入口）+ 例外根 `MEMORY.md` | 按位置列本根/本仓 `tracking/` 文档；工作区只放例外根入口链接，不复制条目 | 人工维护分组 |
| 任务 | `<memory-root>/tracking/` 或 `<deployment-root>/.opencode/tracking/` | `type: task` + `template: feature-v1`：有交付物、会结束的工作项；单仓 task 默认聚合到一篇主台账（待办为 `###` 子章节）；跨仓或用户指定主题可单独立文 | 有生命周期（见状态机） |
| 主题/参考笔记 | 同上 | `type: note` + `template: note-v1`（时间线）或 `fact-todo-v1`（`## 事实` + `## 待办`：长期事实/参考/仓库主文档）；无 `status` | 持续更新或归档 |
| 关联资产 | 工作区/跨仓：`<memory-root>/assets/<资产名>/`；单仓：`<repo>/.opencode/assets/<资产名>/` | 测试工具、操作脚本、任务证据截图（含归档文档截图）；每目录一份 `README.md` | 只过时，不闭环 |
| 归档 | `<memory-root>/archive/tracking/<repo>/`、`<deployment-root>/.opencode/archive/tracking/` | 终态任务/终态笔记本体；索引在各根 `archive/MEMORY-ARCHIVE.md` | 只追加，不删除 |

- 规则仓（全局配置仓）记忆根：`~/.config/opencode/practice/.opencode/`（`MEMORY.md` + `tracking/` + `archive/` + `assets/`），记录全局规则/skill/工具改动，由 `memory-lint --repo ~/.config/opencode/practice` 与 `doc_gov.py` 管理。
- 服务仓 `.opencode/` 只保留 `skills/`、`commands/`、`memory-lint-baseline.json`、`.gitignore`、可选 `opencode.json`、`assets/` 和运行时产物；记忆文件（`MEMORY.md`/`tracking/`/`archive/`/`memory/`）只在记忆根。本 skill 不硬编码仓库清单。

## 仓库记忆入口与主文档结构

索引分组/入口标题由工作区 `README.md`「记忆层」指定；工作区索引按仓库分组列 `tracking/` 文档（无 `memory/<repo>/` 分组）。

- **cwd 顺序**：工作区根 → 读工作区 `MEMORY.md`（例外根任务再读本仓）；服务仓 → 直接读工作区 `MEMORY.md`；例外根 → 先本仓 `MEMORY.md` 再工作区 `MEMORY.md`；目标仓不明先问。
- **例外根链接**：工作区 `MEMORY.md` 只在 `## 仓库记忆入口` 放指向例外根本仓 `MEMORY.md` 的绝对链接（受 `.opencode/external-roots.json` 白名单约束），不复制条目详情。
- **检索顺序**：先读入口 `MEMORY.md`（按需时机见工作区 `AGENTS.md`「记忆入口」）→ 按任务加载目标仓索引 → 跨仓再读工作区 `MEMORY.md`；查主题用 `memory-lint --search <关键词>`。
- **活跃 task 聚合**：同仓待办默认只有一篇活跃 tracking 主文档（如 `rbEdgeServer.md`/`rbiotserver.md`；无则新建 `<repo>.md`），新增/更新写成 `###` 子章节，不按 topic 平行新建；仅跨仓待办（`repo: workspace`，`related_repos` 列涉及仓）或用户指定独立需求文档可单独立文。
- **仓库主文档结构**：每仓 `<repo>.md` 固定 `## 事实`（现行事实/机制/参考/决策）+ `## 待办`（需求/讨论/待办/未决）；长证据时间线、长方案、长 Q&A、跨仓专题保留独立 `tracking/<topic>.md` note，主文档只放摘要与链接。
- **task 台账内容边界**：只留目标/现状、未解决待办、关键决策与验证证据；不写部署进度、命令流水、已解决旧清单；草稿/过程记录/临时想法不进长期记忆。待办分级收口：**简单 TODO**（单点修复/校验，无独立方案、跨会话或现场追踪）完成并验收后，直接从 `## 待办` 汇总表与 `### T<n>` 小节删除，不建独立文档、不归档、不留记录；**复杂 TODO**（方案决策、跨仓/多阶段、现场验证或长期证据）单独建 tracking 文档追踪，完成验收后归档到 `archive/tracking/<repo>/`，并同批从主台账移除对应行/摘要/指针。

## 状态机与状态流转（完整规则）

| type / template | 活跃态（`tracking/`） | 终态（归档态） |
|---|---|---|
| `task` / `feature-v1` | 未开始 / 进行中 / 受阻；位置：所属记忆根 `tracking/` | 已完成 / 已放弃 / 已被取代；位置：所在根 `archive/tracking/<repo>/` |
| `note` / `note-v1` | 无 `status`；时间线（`### YYYY-MM-DD`）；位置：所属记忆根 `tracking/` | 无 `status`；移入所在根 `archive/tracking/<repo>/` 即终态 |
| `note` / `fact-todo-v1` | 无 `status`；`## 事实` + `## 待办`；位置：所属记忆根 `tracking/` | 无 `status`；移入所在根 `archive/tracking/<repo>/` 即终态 |

**流转细则**（核心不变量与准入原则见 `../SKILL.md §5`）：

1. **活跃 → 终态**：改 `status`（仅 task）→ `mv` 到所在根 `archive/tracking/<repo>/`（部署域 `<deployment-root>/.opencode/archive/tracking/`）→ 活跃索引移出、归档索引追加（例外根只改本仓）→ 清理/改写其它活跃文档指针 → 跑 `memory-lint`。文件动作与索引改动同批完成（授权见 `../SKILL.md §6`），不自动 commit；步骤见 `index-sync.md`。
2. **终态准入补充**：实现完未验收只能保持活跃态，必要时在 `blocker` 写受阻原因；`已放弃` 需用户拍板；`已被取代` 必写 `superseded_by`。
3. **独立需求/专题文档与主台账联动**：独立 `task` 活跃期由主台账 `<repo>.md` 留简要摘要/待办行/指针；需求文档「实施现状」活跃期留空，不填进度或流水；归档时该节补一句话并关联 Git commit hash，同批删主台账对应待办行、摘要章节与活跃指针。
4. **位置/状态不变量**：`archive/MEMORY-ARCHIVE.md` 只收终态文档；活跃 `tracking/` 无终态 status；note 类无 `status`。
5. **状态词与阻塞**：「待决策/待实测/待板测/等现场/未部署」是 `blocker` 受阻原因（或写进 `note-v1` 时间线），不造新 status。
6. **归档不删除（独立追踪文档）**：终态不压缩过程记录，归档即冷存储；仅新闭环文档按「决策+现状」写。已建独立文档删除仅限「100% 被覆盖+无引用+用户确认」后 `mv /tmp`（禁 `rm`）；简单 TODO 完成后直接删除主台账 `## 待办` 行/`### T<n>` 小节，不适用此门禁（见「task 台账内容边界」）。
7. **模板唯一**：存量旧模板（`task-v2`/`task-v1`/`topic-note-v1`/`topic-v1`/`qa-v1`/`knowledge-v2`/`howto-v1`）仅历史归档兼容，既有归档不改写。

## frontmatter 与校验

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

- 可选字段：`topic / status / updated / summary / template / related_repos / tags / blocker / superseded_by / sources`。`status` 仅 `feature-v1` task；`note-v1`/`fact-todo-v1` 禁带 `status`。`sources`（行内 `[a, b]` 或多行 `- a`）声明本篇依赖的上游仓库文件，供 `doc_gov.py check` 做 Git 变更漂移探针。字段值不校验长度、格式或先后顺序。
- `repo` 写主题归属仓（跨仓 `workspace`，多主责才数组）；`related_repos` 内联数组；`tags` 不参与状态机；`topic` 建议小写无空格（lint 不校格式）。
- 文件名不校类型前缀；禁用 `deploy-prep`/`run-local`/`notes`/`misc`/`tmp`/`todo`/`draft` 等泛词；冲突加 `<repo>-` 前缀；lint 检 `duplicate_filename`/`vague_filename`/`filename_too_short`/`filename_mismatch`。
- frontmatter v2 判定：含 `topic` 或 `template`，或 `date >= 2026-10-25`；未判定存量走旧规则。

## 模板

位置：`~/.config/opencode/templates/tracking/`（lint 不校模板文件存在或章节齐全，仅作骨架）：

| 模板 | 适用 | 建议章节（骨架参考） | 更新算法（单源见 `../SKILL.md §4`） |
|---|---|---|---|
| `feature-v1` | `type: task` 需求/实施任务 | 需求分析 / 方案与实施 / 结果与边界 / 相关资产 | 算法 1：决策 Topic Upsert + 文内联动校正 |
| `note-v1` | `type: note` 时间线笔记 | `### YYYY-MM-DD` 条目（强制至少一条、按日期升序、无 status） | 算法 3：时间线追加 + 资产自动收拢 |
| `fact-todo-v1` | `type: note` 长期事实/参考/仓库主文档 | `## 事实` + `## 待办`（无 status、无时间线） | 算法 2：事实覆写 + 待办 `T<n>` 同步 |

- `feature-v1` 常见扁平骨架：`需求分析`（0 一页摘要 / 1 现象与影响 / 2 证据与范围（含必做与停手线/明确不做/可做可不做停放区） / 3 机制与约束 / 4 需求目标 `R<n>` / 5 验收标准（区分阻断项与非阻断项） / 6 待确认问题）、`方案与实施`（最终采用/决策台账）、`结果与边界`（实施现状/边界遗留/半路发现不修项）、`相关资产`（文档/会话/证据）；同层子块用加粗标签不叠标题，需求分析最多 `###`；`实施现状` 活跃期留空，归档补一句话+commit hash。
- `需求分析` 只写 why/what、先定核心语义口径与范围/停手线（必做阻断项/明确不做/可做可不做停放区）、不含具体实现与方案调优参数，报文/长证据外置（唯一规则源见 `../SKILL.md §4` 算法 1）。
- 更新边界：按 `template` 自动路由至 `../SKILL.md §4` 三套算法；`fact-todo-v1` 指向独立 `feature-v1` 时只同步 1 行摘要指针，不抄录 `D1..Dn` 细则；`note-v1` 截图自动收拢至 `../assets/<主题>/` 且不抹平前序步骤。
- 改模板升版本，只对新文档生效，存量不追溯。

## 索引与索引维护

```markdown
## Tracking — 正在追踪

### rbEdgeServer
- [任务标题](tracking/repo-task.md) — 进行中（2026-12-16）
- [时间线笔记标题](tracking/repo-note.md) — 2026-12-16
- [仓库事实与待办](tracking/repo.md) — 现行（2026-12-16）

> 归档文档索引见 `archive/MEMORY-ARCHIVE.md`。
```

- 行长：建议 ≤100 字符（`entry_long` warning），硬上限 160（`entry_too_long` error）；新条目追加到所属分组末尾。只写「标题+路径+状态词」，禁摘要。
- 状态词：`task` 用 `未开始/进行中/受阻`（v1 自由文本映射：已修复/已闭环/已跑通→已完成，待决策/待实测→受阻）；`note-v1` 只写日期不写状态词；`fact-todo-v1` 写 `现行（YYYY-MM-DD）`。日期取 frontmatter `updated`（无则 `date`），与索引同批对齐。
- `### <repo>` 分组不会被 lint 当 section 边界；Tracking 节只放活跃文档；索引人工维护，无自动重建。
- 主题检索用 `memory-lint --search <关键词>`（匹配 `topic`/标题/文件名/正文，active 优先）；别名可写 `topic`/`tags`/正文；章节长大拆分时同步链接。跨仓 canonical 在工作区 `tracking/`，例外根只放链接。

## 关联资产

- 位置：工作区/跨仓 `<memory-root>/assets/<资产名>/`；单仓 `<repo>/.opencode/assets/<资产名>/`；**禁放** `tracking/`（会被 lint 当缺 frontmatter 的记忆文档）。
- 命名用工具名/主题词（`dnsserver`、`2026-11-16-preprod-deploy`），不用泛词；同名冲突加前缀。
- 每目录一份 `README.md`（用途/清单/关联文档/安装启动/限制），**不是记忆文档**（不写 frontmatter、不进 lint）。
- 链接：所有资产必须至少被 1 篇关联文档以相对路径引用（`tracking/` 下 `../assets/<资产名>/README.md`，`archive/` 下 `../../assets/<资产名>/README.md`）；`MEMORY.md` 不设 `## Assets`，不单独索引资产。
- 证据优先：现场/运行态结论先将截图/命令输出/哈希/日志放资产目录并嵌入正文，临时路径/外链仅作来源。
- 生命周期：归档时资产不动，文档内链接改 `../../assets/<资产名>/`；废弃经用户确认后 `mv /tmp`（禁 `rm`）；二进制入库需用户拍板。

## topic

- 同根同 topic 最多 **1 篇未开始/进行中/受阻的 task**（error `topic_duplicate_active`）；note 可共用（无 lint 重复限制），靠 `--search` 查重合并；task+note 可共存。
- 新建前先 `memory-lint --search <topic>` 查重；命中则追加 `## 阶段 YYYY-MM` 或更新既有 note；多篇 canonical 先出合并计划经用户确认后动。

## 写入前自检（完整清单）

- **授权**：用户明确要求，或已同意 AI 提议（`../SKILL.md §6`）？
- **归属**：按主题归属仓，不按会话仓？
- **目标仓索引**：已读目标仓 `MEMORY.md`，不是只看工作区？
- **查重**：跑过 `memory-lint --search <topic>`？
- **类型/位置/模板**：在 `tracking/`、无 `memory/`、三模板之一？
- **防膨胀**：已按 `../SKILL.md §5`「文档规范与防膨胀要点」检查去重/压缩/指针化？活跃 `feature-v1` / `fact-todo-v1` ≤350 行（防冗余提醒线，禁为凑行挤压语义；`note-v1` 不套此限）？
- **需求文档门禁**：新建 `feature-v1` 或重写 `## 需求分析` 前，是否先按 `../SKILL.md §4` 给用户 1 页「需求澄清单」并获确认？
- **需求边界与语义**：`需求分析` 是否只写 why/what（无具体实现与调优参数）？核心语义口径与范围/停手线（必做阻断项/明确不做含旁路与既有问题/可做可不做停放区）是否已收敛？`R<n>` 与验收表是否互引？证据缺口/待确认与基线差异是否显式？
- **文件名**：可读且 `tracking/` 内 basename 唯一？
- **索引/跨根**：`MEMORY.md` 同步？例外根只改本仓、工作区只校对 `## 仓库记忆入口` 不复制详情？新建独立 `feature-v1` 是否已自动在同根主责 `fact-todo-v1` 主台账 `## 待办` 挂 1 行指针并同步其日期？
- **校验**：`memory-lint` 通过且 0 新增 error？

## 工具与检索（完整说明）

- 单一实现：`~/.config/opencode/bin/memory-lint`；源码/维护位置见工作区 `README.md`「记忆层」→「工具与例外」。
- **L1 校验**：对工作区 `README.md` 列出的每个记忆根执行 `memory-lint --repo <root>`（工作区 `--repo ~/.config/opencode/workspaces`；例外根各跑本仓；规则仓根 `--repo ~/.config/opencode/practice` 校验 `.opencode/`）；扫描各自 `tracking/`/`archive/`（`assets/` 不扫）；服务仓 `--repo <repo>` 返回 `found:false` 不再用。默认 baseline（历史欠账不拦），`--strict` 忽略 baseline；规则见 `../SKILL.md §5`。
- **L2 写入门 `plugins/memory-guard.ts`**：按已知记忆根集合（`MEMORY_GUARD_ROOTS` 可覆盖）+ 目标路径定位根，单次调用多根比对 hash/文件变化并跑 `memory-lint`，新增 error 返回违规列表（不自动回滚）；同时检查 `MEMORY.md`。
- **子命令**：`--search`（active 优先，匹配 `topic`/标题/文件名/正文）、`--stats`（类型/状态分布，每 20 篇或每月 review；`template section hints (advisory, not lint)` 仅参考统计）、`--write-baseline`（欠账写入 `.opencode/memory-lint-baseline.json`）。
- **治理脚本 `scripts/doc_gov.py`**：纯 Python 3 标准库，提供 `check`（全量体检+断链+已归档旧包引用+上游 Git 漂移+半更新/可归档候选）、`archive`（半自动原子归档）、`mv`（改名/跨目录移动与全量反链同步）、`diff-entities`（改写前后实体保真核对）；详参见 `governance.md`。
- **检索时机**：`MEMORY.md` 读取时机见工作区 `AGENTS.md`「记忆入口」（按需读，例外根读本仓索引）；归档文档照样过 lint；索引人工维护，同步见 `index-sync.md`。

## 边界（完整规则）

- **项目记忆隔离**：服务仓记忆不进全局仓；工作区记忆根例外（2026-12-15 起在 `workspaces/.opencode/`，随全局仓 Git）；全局 skill/docs 不引具体业务仓路径。
- **tracking 写入**：当前会话正在推进的活跃文档直接按 `../SKILL.md §4` 算法增量同步；跨天/跨会话历史复盘或单次会话沉淀走 `sync-and-distill.md`（默认当天，可指定近 N 天或 session id）。
- **排查/根因/决策**（无代码改动或未定案）：部署域 → 部署根 `tracking/`，其余 → 工作区 `tracking/`，须经 `../SKILL.md §6` 授权。
- **审核不自动落盘**：代码审核/方案裁决默认只回话；有代码改动归 openspec change，未闭环整改按 `../SKILL.md §6` 先问后写。完成后 `status` 引用 openspec archive 作证据（openspec 记「改了什么」，tracking 记「为什么」）。
- **零引用与单向引用**：openspec 文档/tasks 与仓库 README/INDEX 均禁引 `.opencode/`（工作区 `README.md` 例外，为目录/记忆层事实唯一源）；tracking 可引 openspec，反向禁止；运行时机制只放 `tracking/`。
- **存量与资产**：存量 `design/analysis/debug/reference` 不自动迁移，逐篇确认后动；`.opencode/assets/` 不进 lint，不在 `MEMORY.md` 单列索引，须由关联文档引用（无引用的孤儿资产由 `doc_gov.py check` 检出）。
