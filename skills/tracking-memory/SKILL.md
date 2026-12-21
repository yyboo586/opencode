---
name: tracking-memory
description: 记忆协同：tracking 三模板与对应更新算法、主动提醒与会话级同步、MEMORY 索引、关联资产与归档。触发：写/改/归档记忆、新建 tracking/MEMORY、索引同步。
---

# tracking-memory — 记忆协同机制

> 本 skill 是记忆机制唯一真相源。主文件只放门控、核心不变量、更新算法、单源硬规则与路由指针；完整分层表、状态表、YAML/索引示例、细则、自检清单与工具参数见 `references/doc-spec.md`。写/改/归档/移动记忆前加载；只读检索按索引直接读。
> 2026-12-16 起工作区/Deployment/Practice 均无 `memory/` 层；活跃文档统一在各自记忆根 `tracking/`，仅三模板：`feature-v1`（task）、`note-v1`（时间线）、`fact-todo-v1`（`## 事实`+`## 待办`）。回溯写入见 `references/tracking-retro.md`；索引同步见 `references/index-sync.md`。

## 0. 使用方式

- **参数源**：具体记忆根、例外仓库、索引位置、工具路径以工作区 `README.md`「记忆层」为准，开始前先读该段；缺段先问不猜。`<memory-root>` 当前为 `~/.config/opencode/workspaces/.opencode`。
- **加载门控**：写/改/归档/移动记忆根（`MEMORY.md`/`tracking/`/`archive/`）前须先加载本 skill（含更新状态/待办）；授权任务≠授权写记忆（§3）。
- **两类写入入口**：
  - **当前会话实时增量同步**：正在推进的活跃文档直接按 §2「三模板专属更新算法」增量同步，无需重跑 `tracking-retro`。
  - **跨天/跨会话历史回溯组装**：从历史会话复盘或从零整理，走 `references/tracking-retro.md`（默认当天相关会话，可指定近 N 天或 `ses_...`；提取用 `session` skill distill）。
- **索引同步**：增/移/归档/删/合并按 `references/index-sync.md` 同批执行；写前自检（§3），写后跑 `memory-lint`（§4）。

### 0.1 规则地图

| 文件 | 角色 | 只放 | 不放 |
|---|---|---|---|
| 本 skill | 机制唯一源 | 状态机/模板/更新算法/索引/授权/同步 | 具体记忆根、仓级文档格式 |
| 工作区 `README.md`「记忆层」 | 参数事实源 | 记忆根、例外仓、Git、工具路径 | 行为规则（指向本 skill） |
| 仓 `AGENTS.md` | 仓级差异 | 本仓格式、判定矩阵、案例 | 通用机制（指向本 skill） |
| `memory-lint` / `memory-guard` | 执行层 | 校验规则/基线/违规提示 | 规则解释（引用本 skill） |

## 1. 分层与路由

- **核心原则**：无 `memory/` 层；活跃文档统一进各自记忆根 `tracking/`（操作手册归对应 skill `references/`）；终态物理移入所在根 `archive/tracking/<repo>/`。
- **归属按主题属于谁，不按会话所在仓**：部署域→部署根；某仓代码/跨仓主题/参考/决策备查→工作区；判断不了先问。
- **入口**：各根 `MEMORY.md` 只维护本根/本仓条目，工作区不复制例外根详情（读时机见工作区 `AGENTS.md`「记忆入口」）。
- 完整分层表、服务仓 `.opencode/` 允许项、cwd 检索顺序、例外根链接规则、活跃 task 聚合与 `<repo>.md` 主文档结构：见 `references/doc-spec.md`「分层与路由（完整表）」「仓库记忆入口与主文档结构」。

## 2. 文档规范

### 状态机与状态流转

> 状态由 frontmatter `status`（仅 task）、物理位置、索引位置三者共同表达，必须一致。

- **不变量**：活跃 `tracking/` 无终态 status；`note-v1`/`fact-todo-v1` 无 status；终态不留 `tracking/` 或活跃 `MEMORY.md`；状态词仅 `未开始/进行中/受阻/已完成/已放弃/已被取代`（「待决策/待实测」等写 `blocker`，不造新 status）。
- **终态准入**：只能从活跃进入；`已完成` 须验收，`已放弃` 须用户拍板，`已被取代` 须 `superseded_by`。
- **归档不删除**：不压缩过程记录；删除仅「100% 被覆盖+无引用+用户确认」后 `mv /tmp`（禁 `rm`）。
- 完整状态表、流转 7 条细则及独立需求 task 与主台账联动清理：见 `references/doc-spec.md`「状态机与状态流转（完整规则）」与 `references/index-sync.md`。

### frontmatter 与模板

- **必填**：`title/type/date/repo`（`repo` 写主题归属仓，跨仓写 `workspace`）；`template` 仅 `feature-v1` / `note-v1` / `fact-todo-v1`；丢弃旧字段 `name/description/metadata/node_type`；文件名可读且 `tracking/` 内 basename 唯一。
- **模板选择**：任务→`feature-v1`；时间线主题/分析/探索→`note-v1`（强制 `### YYYY-MM-DD` 升序）；仓库主文档/长期事实/参考/决策备查→`fact-todo-v1`（`## 事实`+`## 待办`）；旧模板仅兼容。
- 可选字段、YAML 示例、校验规则与模板骨架：见 `references/doc-spec.md`「frontmatter 与校验」「模板」。

### 三模板专属更新算法（按 `template` 自动路由）

> 用户只需回「同步」或开伴随同步，无需手写操作指令；AI 读取目标文档 frontmatter `template` 后自动执行对应算法，并同步更新 `updated` 与 `MEMORY.md` 日期。

1. **`feature-v1`（算法 1：决策 Topic Upsert + 文内联动校正）**：决策台账按 Topic 匹配——新 Topic 追加 `D<n> YYYY-MM-DD：<主题>`；同 Topic 已存在则原地更新为最新决策（关键反转保留 1 句“原→现+原因”，不并存两套矛盾口径）。强制联动校对本文「最终采用 / 实施现状 / 边界与遗留 / 受影响旧 D」，补记「相关会话」与必要证据。
2. **`fact-todo-v1`（算法 2：事实覆写 + 待办 `T<n>` 同步）**：`## 事实` 按主题块就地覆写最新现行结论（失效即删改，长专题只留 1–3 行摘要+指针）；`## 待办` 同步维护汇总表行与 `### T<n>` 小节（新增/改状态/完成后移除）。指向独立 `feature-v1` 的条目只同步 1 行摘要指针，绝不抄录其 `D1..Dn` 细则。
3. **`note-v1`（算法 3：时间线追加 + 资产自动收拢）**：按 `### YYYY-MM-DD`（可含 `HH:MM`）升序追加操作、改动、现象与结果，**不覆盖/抹平前序步骤**（后续改口/回滚在新时间点如实补记）。用户提供本地/微信截图路径时，自动复制到 `<memory-root>/assets/<主题>/`（编号命名 + 维护目录 `README.md`）并用相对路径 `../assets/<主题>/...` 嵌入，不留临时路径。

### 防膨胀规则

> **强约定（单源）**：`feature-v1` 与 `fact-todo-v1` 只放「现行结论+决策+坑+指针」，不是部署手册；包内 `README`/`docs`/`CHANGELOG`/`skill` 已写清的细节不抄录。`note-v1` 允许如实记录时间线操作步骤、改动与截图。

- `fact-todo-v1` 固定 `## 事实` + `## 待办` 两节，`## 事实` 内用加粗标签分块，不再用 `###`/`####` 多层标题。
- `feature-v1` 只写目标、决策、现状、未决、来源/转折点；命令流水、逐文件 diff、已解决旧清单与整屏原始日志不进正文。
- **软提醒阈值**：活跃 `feature-v1` 与 `fact-todo-v1` 软提醒上限统一为 **≤ 350 行**（替代原 200 / 120 行）。**350 行仅是防冗余/流水膨胀的提醒线，不是硬截断线**：禁止 AI 为凑 350 行而强行挤压合并活跃决策或删图（语义保真优先）；仅当存在重复块、无关流水、已闭环旧项时压缩/拆分/归档，确属正常活跃内容超限时提示用户决定。无新事实的「同步时间」不保留。
- **`note-v1` 不套 350 行强压限制**：允许记录关键操作步骤、改动与嵌入截图（仍过滤整屏无关原始日志与明文凭据）；阶段结束且篇幅很长时仅提示是否归档或按阶段拆篇。
- **写前自检**：是否与包内/本文重复？能否一行摘要+指针？是否混入整屏原始日志或明文凭据？`feature-v1`/`fact-todo-v1` 超 350 行时是否存在可压缩冗余项？

### 索引、关联资产、topic

- **索引**：`MEMORY.md` 位置索引，按 `### <repo>` 分组只放活跃条目（「标题+路径+状态词」，建议≤100/硬上限160 字符）。细则与示例见 `references/doc-spec.md`「索引与索引维护」。
- **关联资产**：`<memory-root>/assets/<名>/`（单仓 `<repo>/.opencode/assets/<名>/`），不放 `tracking/`；每目录一份 `README.md`（非记忆文档，不进 lint）。细则见 `references/doc-spec.md`「关联资产」。
- **topic**：同根同 topic 最多 1 篇未开始/进行中/受阻 task（`topic_duplicate_active`）；note 可共用，新建前 `memory-lint --search <topic>` 查重。细则见 `references/doc-spec.md`「topic」。

## 3. 写入时机（主动轻提醒 + 会话级伴随同步）

**默认不静默乱写（单源）。** 未获授权不新建/修改任何记忆文档（`MEMORY.md`/`tracking/`/`archive/`）；授权执行任务≠授权写记忆。同时消除“不催不提”：

- **事件触发 1 行轻提醒（默认）**：出现以下 3 类事件时，AI **必须在回复末尾附 1 行轻提议**（写明目标文档 + 拟增/改 1 句话要点，不弹窗打断；用户回「同步」即按 §2 对应模板算法落盘，忽略/继续聊则跳过）：
  ① 拍板新决策或推翻旧决策；
  ② 代码改动改变了既有 tracking 文档的需求边界或现状；
  ③ 会话收口或高水位准备切窗时存在未落盘决策/实录。
- **会话级伴随同步授权**：用户说一次「本会话同步更新 `<文档>`」（或在首次同步时确认「本会话后续自动同步」），则本会话内围绕该文档的同类决策拍板、代码边界变动、操作步骤或贴图由 AI **按该文档 `template` 对应算法自动同步并跑 `memory-lint`**，回复末尾 1 行汇报改了哪条与联动处；随时可喊停，跨会话不自动继承。
- **不构成静默写入理由**：审核/裁决/finding/命令输出默认只回话，未闭环整改先提醒；compaction 前不自动落 checkpoint，仅按事件 ③ 提醒未落盘项；维护类改动（改 status/移 archive/同步索引）同样受门控。
- **原子与收尾**：移动/删除/批量改的文件动作与索引同步同批完成（禁裸 `mv`/`rm` 后分步修索引），并跑受影响根 `memory-lint`；`task` 完成后的 archive/`/tmp` 处置与抽 note 须用户确认。不写读文件/跑命令/未排除假设/重复验证/整屏原始输出/明文凭据。
- **写入前自检**：逐项核对见 `references/doc-spec.md`「写入前自检（完整清单）」。

## 4. 工具与检索

- `memory-lint`（`~/.config/opencode/bin/memory-lint`）按各记忆根 `--repo <root>` 校验（支持 `--search`、`--stats`、`--write-baseline`、`--strict`）；`memory-guard` 仅校验返回违规列表（不自动回滚）。
- 完整参数、baseline 与统计说明见 `references/doc-spec.md`「工具与检索（完整说明）」。

## 5. 边界

- 服务仓记忆不进全局仓（工作区记忆根 `workspaces/.opencode/` 例外，随全局仓 Git）；全局 skill/docs 不引具体业务仓路径。
- 当前会话正在推进的活跃文档直接按 §2 三模板算法增量同步；跨天/跨会话历史复盘与从零整理才走 `references/tracking-retro.md`。
- openspec/仓 README 零引用 `.opencode/`（工作区 README 例外），引用单向 tracking→openspec。
- 完整边界（审核不落盘、存量旧文档迁移、资产边界等）见 `references/doc-spec.md`「边界（完整规则）」。
