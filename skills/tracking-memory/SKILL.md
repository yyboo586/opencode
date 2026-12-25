---
name: tracking-memory
description: 文档记录、同步、会话沉淀、延迟防失真体检与半自动归档唯一入口。管理 tracking 文档与 MEMORY 索引，需确认后写入。触发：写/改/归档/移动/体检 tracking 或记忆、会话沉淀、回溯整理。
---

# tracking-memory — 统一文档记录与治理入口

> 本 skill 是记忆与文档治理机制的唯一真相源。展开细则按需读：规范 [references/doc-spec.md](references/doc-spec.md)、沉淀与回溯 [references/sync-and-distill.md](references/sync-and-distill.md)、治理工具与归档 [references/governance.md](references/governance.md)、索引同步 [references/index-sync.md](references/index-sync.md)。
> 2026-12-16 起工作区/Deployment/Practice 均无 `memory/` 层；活跃文档统一在各自记忆根 `tracking/`，仅三模板：`feature-v1`（task）、`note-v1`（时间线/双形态）、`fact-todo-v1`（`## 事实`+`## 待办`）。

## 1. 4 条顶层原则

1. **真相源唯一**：一份事实只写一处，其余处放摘要 + 指针；禁把易变版本号/明细双写进长期台账。
2. **先核验再写入**：改/写/归档前先读目标 `MEMORY.md` 与 `memory-lint --search`；未确认不静默落盘。
3. **语义保真优先**：防膨胀线（350 行）是防流水提醒线，不是硬截断线；大改写前留副本并跑 `doc_gov.py diff-entities`。
4. **原子收口不删档**：归档/改名优先用 `doc_gov.py archive / mv`（默认 `--dry-run`，确认后 `--apply`）；已建文档不删档（简单 TODO 完成行清理除外）；禁 `rm`、禁自动 commit/push。

## 2. 真相源归属表（6 行）

| 事实类型 | 唯一真相源 | 其余文档只放 |
|---|---|---|
| 代码实现 / 配置键 / API / DDL | 各服务仓源码与配置 | 现行结论、坑与路径指针 |
| 部署包结构 / 版本差异 / 运维 SOP | 包内 `README` / `docs` / `CHANGELOG` | 1–3 行摘要 + 指针 |
| 现场台账 / 机器资产 / 检查手册 | `Deployment/SITE_RECORDS/`（由 `site-records` 管） | 主题引用指针 |
| 本地依赖与服务起停 | `run-local` skill `references/` | 入口指针 |
| 活跃任务 / 决策 / 长期坑 / 过程复盘 | 所属记忆根 `tracking/`（三模板） | `MEMORY.md` 1 行位置索引 |
| 规则与工具机制 | 全局/工作区/仓 `AGENTS.md` + 对应 skill | 交叉引用指针 |

## 3. 4 模式路由表

| 用户意图 | 模式 | 执行入口 |
|---|---|---|
| 正在推进的活跃文档同步 | 实时增量同步 | §4 算法 1–3（直接按 `template` 路由） |
| 跨天/跨会话复盘或单次会话沉淀 | 沉淀与回溯 | [references/sync-and-distill.md](references/sync-and-distill.md)（只读查会话用 `session`） |
| 记忆库体检 / 断链 / 上游漂移 / 可归档候选 | 延迟体检 | §4 算法 4 + [references/governance.md](references/governance.md) |
| 归档 / 改名 / 跨目录移动 / 改写保真核对 | 原子治理 | `doc_gov.py archive / mv / diff-entities`（默认 `--dry-run`） |

- 参数源：具体记忆根、例外仓、索引位置与工具路径以工作区 `README.md`「记忆层」为准。`<memory-root>` 当前为 `~/.config/opencode/workspaces/.opencode`；规则仓（全局配置仓）改动使用 `~/.config/opencode/practice/.opencode/` 根（校验：`memory-lint --repo ~/.config/opencode/practice` 与 `doc_gov.py check --repo ~/.config/opencode/practice`）。
- 归属按**主题属于谁**（不按会话所在仓）：部署/现场 → 部署根；服务代码/跨仓/参考/决策备查 → 工作区；全局规则/skill/工具改动 → 规则仓根（`practice/.opencode/`）；判断不了先问。

## 4. 4 套算法（按模板与任务自动路由）

> 用户只需回「同步」或开伴随同步，AI 读取目标文档 `template` 自动执行对应算法，并同步 `updated` 与 `MEMORY.md` 日期。

1. **`feature-v1`（算法 1：决策 Topic Upsert + 文内联动校正）**：
   - **写前门禁**：新建 `feature-v1` 或重写 `## 需求分析` 前，先在对话给 1 页「需求澄清单」（问题不含方案词 / 已验证事实 / 硬约束 / 缺口 / 核心语义口径 / 目标 / 范围与停手线（必做阻断项、明确不做、停放区） / 验收口径），确认后再写盘。
   - **需求/方案边界**：`需求分析` 只写 why/what；实现类/结构体/内部锁/调优参数与 `D<n>` 只放「方案与实施」；长报文/日志外置「相关资产」；`R<n>` 与验收表互引。
   - **主台账自动联动**：新建独立 `feature-v1` task 时，自动检查同记忆根 `tracking/` 是否存在归属仓或主责组件对应的 `fact-todo-v1` 主台账（先按 `repo` 匹配 `<repo>.md`；聚合仓如 `Deployment`/`workspace` 按 `related_repos` 首位主责组件匹配 `<组件>.md`），命中即**同批**在其 `## 待办` 追加 1 行指针（替换“暂无”并同步该主台账 `updated` 与 `MEMORY.md` 日期），不再单独反问确认；归档时同批移除该指针。
   - 决策台账按 Topic 匹配：新 Topic 追加 `D<n> YYYY-MM-DD：<主题>`；同 Topic 原地更新（关键反转留 1 句“原→现+原因”）。改后联动校对全文其余章节并补记「相关会话」；阻断项全通过后提示归档（先 `doc_gov.py archive` dry-run，用户确认后 `--apply`）收口。
2. **`fact-todo-v1`（算法 2：事实覆写 + 待办 `T<n>` 同步）**：`## 事实` 按加粗标签就地覆写最新现行结论（失效即删改，长专题留 1–3 行摘要+指针，不抄易变版本号）；`## 待办` 维护汇总表与 `### T<n>`：**简单 TODO 完成直接从主台账删除（不归档）；复杂 TODO 独立建 `feature-v1`，完成后归档并移除主台账对应行/指针（只留 1 行指针，不抄 `D1..Dn`）**。
3. **`note-v1`（算法 3：时间线追加 + 资产自动收拢）**：支持「纯时间线」（仅 `### YYYY-MM-DD` 升序追加）与「双形态」（首屏 `## 现行事实` 覆写 + `## 待办` + 底部 `## 历史记录` `### YYYY-MM-DD` 升序追加）；前序步骤不覆盖/抹平，改口在新日期补记；截图自动复制至 `<memory-root>/assets/<主题>/` 并相对路径 `../assets/<主题>/...` 嵌入。
4. **治理闭环（算法 4：延迟体检 → 勾选 → 原子收口）**：
   - 运行 `python3 ~/.config/opencode/skills/tracking-memory/scripts/doc_gov.py check --repo <root>`（继承 `memory_scan` + 全量断链/已归档旧包引用/上游 Git 漂移/半更新与可归档候选）；
   - 以索引表汇报 `high / medium / info`，请用户勾选，不擅自批量改盘；
   - 归档/迁改先跑 `doc_gov.py archive / mv`（dry-run 展示正文链接改动与全量反链），用户确认后加 `--apply` 原子执行并跑 `memory-lint` 校验（规则仓根 `practice/.opencode/` 同样由 `memory-lint --repo ~/.config/opencode/practice` 校验）。

## 5. 文档规范与防膨胀要点

- **必填 frontmatter**：`title / type / date / repo`（可选 `topic / status / updated / summary / template / related_repos / tags / blocker / superseded_by / sources`）；`status` 仅 `feature-v1` task（`未开始/进行中/受阻` 活跃，`已完成/已放弃/已被取代` 终态）；`note-v1`/`fact-todo-v1` 禁带 `status`。
- **状态机不变量**：活跃 `tracking/` 无终态 status；终态仅 `已完成/已放弃/已被取代` 且只能从活跃进入（`已完成` 须验收、`已放弃` 须用户拍板、`已被取代` 须 `superseded_by`）；`note-v1`/`fact-todo-v1` 禁带 status；终态物理移入所在根 `archive/tracking/`。
- **单源防膨胀**：活跃 `feature-v1` / `fact-todo-v1` 软提醒上限 **≤ 350 行**（禁为凑行强删活跃决策或图）；`note-v1` 不套 350 行限制。禁贴整屏原始日志、命令流水与明文凭据。
- **分层、topic 与关联资产**：5 层文档分级（L0～L4）、索引行长（≤100 建议 / 160 硬上限）、`assets/` 约定与 `topic` 唯一性见 [references/doc-spec.md](references/doc-spec.md)。

## 6. 写入与归档授权

**默认不静默乱写。** 未获授权不新建/修改/归档任何记忆文档；授权执行任务≠授权写记忆。

- **事件触发 1 行轻提醒（默认）**：回复末尾附 1 行轻提议（目标文档 + 1 句要点，用户回「同步」再落盘）：
  ① 拍板新决策或推翻旧决策；
  ② 代码改动改变了既有 tracking 文档的需求边界或现状；
  ③ 会话收口或高水位准备切窗时存在未落盘决策/实录；
  ④ **发版或目录大迁改收口时**，附 1 行 `doc_gov.py check` 体检轻提醒。
- **会话级伴随同步授权**：用户说一次「本会话同步更新 `<文档>`」后，本会话内按该文档 `template` 自动同步并跑 `memory-lint`，回复末尾 1 行汇报改动；随时可喊停，跨会话不继承。
- **不构成静默写入理由**：审核/裁决/finding/命令输出默认只回话；归档/改名/`/tmp` 处置与抽 note 均须用户确认。
- **执行层工具**：`~/.config/opencode/bin/memory-lint --repo <root>`（校验/基线/`--search`/`--stats`）、`memory-guard`（写入门提示，不自动回滚）、`scripts/doc_gov.py`（治理 4 子命令；规则仓根 `practice/.opencode/` 同样由 `memory-lint` 与 `doc_gov.py` 校验）。同一文档 >3 处改动合并一次落盘，避免 1 步 1 小 edit。
- **边界**：服务仓记忆不进全局仓（`workspaces/.opencode/` 例外）；openspec/仓 README 禁引 `.opencode/`（工作区 README 例外），引用单向 `tracking → openspec`。
