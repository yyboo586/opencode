---
name: memory
description: 记忆协同机制与文档写入规则：分层路由、tracking/memory 状态机、frontmatter/模板、TOPICS/MEMORY 索引、写入授权与归档。触发：写/改/归档记忆 / 新建或更新 MEMORY、TOPICS、tracking、memory / 记录结论 / 归档任务 / 主题提升 / 记忆机制。
---

# memory — 记忆协同机制

> 本 skill 是记忆机制的唯一真相源，面向大模型，只写可执行规则；写 / 改 / 归档 / 移动记忆前加载；只读检索按索引直接读，不强制加载。
> 2026-10-24 重构（终态物理移出、status 词表化）；2026-11-03 改为写入授权制（§3）；2026-11-04 引入“任务 / 主题笔记”孵化模型与 `TOPICS.md` 主题索引；2026-11-04 由 `memory-mechanism.md` 转为 skill。
> 给人看的背景、示例与 FAQ 见 `~/.config/opencode/docs/document-collaboration.md`；目录结构与 Git 透明等事实见 `~/.config/opencode/README.md`。

## 0. 使用方式

- 写 / 改 / 归档 / 移动任何记忆根（`MEMORY.md` / `TOPICS.md` / `memory/` / `tracking/` / `archive/`）前先加载本 skill；只读检索按 `MEMORY.md` / `TOPICS.md` 直接读，不强制加载。
- 默认不写；没有用户要求，不新建、不修改任何记忆文档（§3）。
- 写入前按 §3 自检；写完后同步索引并跑 `memory-lint`（§4）。
- 会话提取/分析用 `session-distill` skill；本 skill 只提供规则，不负责提取。

## 1. 分层与路由

判定一句话：**这条知识换一个仓库还成立吗？成立 → 工作区 memory，不成立 → 项目 memory。任务不分单仓/跨仓，一律进工作区。**

| 层 | 位置 | 放什么 | 生命周期 |
|---|---|---|---|
| 索引 | `<repo>/.opencode/MEMORY.md` + `<workspace>/.opencode/MEMORY.md` | `MEMORY.md` 按位置列文档；`TOPICS.md` 按主题列 canonical | 项目 `MEMORY.md` 可由 `--write-index` 重建；工作区索引手工维护分组，不要直接 `--write-index`；`TOPICS.md` 人工 / skill 维护 |
| 孵化（任务） | `<workspace>/.opencode/tracking/` | `type: task`：有交付物、会结束的工作项；文件平铺，仓库归属看 `repo` | 有生命周期 |
| 孵化（主题） | `<workspace>/.opencode/tracking/` | `type: note`：随笔、初步分析、想法/决策候选，尚未形成稳定方向 | 有生命周期：提升或放弃 |
| 成熟主题（单仓） | `<repo>/.opencode/memory/` | `type: knowledge / howto`：对该仓库成立、方向明确的事实 / 机制 / 手册 | 只过时，不闭环 |
| 成熟主题（跨仓） | `<workspace>/.opencode/memory/` | 换仓仍成立的事实；以及 `memory/<repo>/` 下的跨仓参考 | 只过时，不闭环 |
| 归档 | `<workspace>/.opencode/archive/tracking/<repo>/` | 终态任务 / 终态主题笔记本体；索引在 `archive/MEMORY-ARCHIVE.md` | 只追加，不删除 |

- 两个记忆根：项目 `<repo>/.opencode/` 与工作区 `<workspace>/.opencode/`。**已迁仓的项目层记忆只保留 `MEMORY.md`、`TOPICS.md` + `memory/`（`memory-lint-baseline.json` 为工具文件例外），不得再建 `tracking/`、`archive/`。**
- 已迁仓（2026-11-03）：`rblogserver` / `rbEdgeServer` / `rbiotserver` / `rbIotDataserver` / `rbruleserver` / `rbstorage` / `rb-mqtt-server-page` / `log`；`Deployment`（2026-11-04）。未迁仓（`Practice`）迁移前仍按项目级运行；新仓默认按已迁形态。
- **归属按主题属于谁判断，不按会话所在仓库判断**：部署相关 → `Deployment/.opencode/`；rblogserver 代码 → `rblogserver/.opencode/`；跨仓主题 → 工作区 `memory/`。判断不了先问用户。

### 仓库记忆入口（工作区入口）

工作区 `MEMORY.md` 的 `## 仓库记忆入口` 列出所有项目记忆根。写 / 改前先按任务解析目标仓库；只读检索先读入口，再按需展开：

- cwd 是工作区根：读工作区 `MEMORY.md`（含入口）→ 目标仓 `MEMORY.md` + `TOPICS.md`；跨仓任务读全部相关仓。
- cwd 是仓库：先读本仓 `MEMORY.md` + `TOPICS.md`，再读工作区 `MEMORY.md`（tracking / 跨仓事实）。
- 目标仓库判断不了：先问用户，不猜。

入口只列项目 `MEMORY.md` 链接与范围；项目 `MEMORY.md` 顶部链接本仓 `TOPICS.md`，不要求工作区索引复制项目条目。

`TOPICS.md` 也分根：单仓主题写本仓 `TOPICS.md`；跨仓主题写工作区 `TOPICS.md`，仓库索引只放链接，不复制条目。

- 检索顺序：先读入口（本仓 / 工作区 `MEMORY.md`）→ 按任务加载目标仓 `MEMORY.md` + `TOPICS.md` → 跨仓再读工作区 `TOPICS.md`。
- 任务的「上提/下沉」取消：所有任务一律在工作区；事实仍按判定句分流。
- `tracking/` 的语义是“正在孵化”：任务和探索中的主题笔记都平铺在这里；终态文档**物理移出**到 `archive/tracking/<repo>/`，不是只改字段。
- `memory/` 只放“已经有眉目、有确定方向/知识领域”的主题；不要把草稿、过程记录、临时想法灌进长期记忆。

## 2. 文档规范

### 状态与位置

| type | 允许 status | 物理位置 |
|---|---|---|
| `task` | 未开始 / 进行中 / 受阻 | `<workspace>/.opencode/tracking/` |
| `task` | 已完成 / 已放弃 / 已被取代 | `<workspace>/.opencode/archive/tracking/<repo>/` |
| `note` | 探索中 | `<workspace>/.opencode/tracking/` |
| `note` | 已放弃 / 已被取代 | `<workspace>/.opencode/archive/tracking/<repo>/`，或纯 scratch 移 `/tmp` |
| `knowledge` / `howto` | 现行 / 已过时 / 已被取代 | `<repo>/.opencode/memory/`（单仓）或 `<workspace>/.opencode/memory/`（跨仓 / 迁出参考） |

- 终态只能从活跃态进入：`task` 从 未开始/进行中/受阻 进入终态；`note` 从 探索中 进入终态。
- `已完成` 需验收通过（实现完没验证只能记「受阻 + blocker」）；`已放弃` 需用户拍板；`已被取代` 必须写 `superseded_by`。
- 「待决策 / 待实测 / 待板测 / 等现场」不是状态，是受阻原因，写进 `blocker`；`note` 的待验证内容写进正文 `## 待验证`。
- 进终态在同一次操作内完成（授权见 §3）：改 status → `mv` 到 `<workspace>/.opencode/archive/tracking/<repo>/` → 索引条目移入 `archive/MEMORY-ARCHIVE.md`。
- 终态文档不压缩过程记录，归档就是冷存储；只有新闭环的文档按「决策 + 现状」写。
- 归档不删除。删除唯一场景：内容 100% 被另一篇覆盖且无引用 → 用户确认后 `mv` 到 `/tmp`（禁止 `rm`）。
- `note` 提升为成熟主题时：按 `topic-v1` 重写 → 改 `type` 为 `knowledge`/`howto`、`status` 为 `现行` → 移到对应 `memory/` → 更新 `TOPICS.md` / `MEMORY.md`。旧 note 归档或在索引里留一行指针。
- `note` 只用于“还没有结论”的探索。一旦有明确决定就必须离开 note：决定做 → 转 `task`；决定不做 / 暂不做 → 转 `knowledge`（写 `现状` + `决策台账` + 触发条件）；放弃 / 被取代 → 归档。`已决策暂不实施` 是 `knowledge` 的现行事实，不能继续挂 `探索中`。
- 迁移过渡期：2026-11-03 首轮按“原样搬”保留了部分终态文档在 `tracking/`，由 baseline 记录；清账阶段再移入 `archive/tracking/<repo>/`，此后严格执行本条。

### frontmatter

```yaml
---
title: 四仓 DDL 声明风格统一
type: task
topic: ddl-schema
status: 进行中
date: 2026-10-10
updated: 2026-10-24
repo: rbiotserver
related_repos: [rblogserver, rbIotDataserver]    # 可选：只读/依赖/涉及仓库
summary: 三仓 DDL 写法统一，openGauss 走转换层   # ≤40 字
template: task-v2
tags: [feature]                                   # 可选
blocker: 待用户拍板方案 A/B                      # 仅 受阻
superseded_by: tracking/xxx.md                  # 仅 已被取代
---
```

```yaml
---
title: Nacos 配置中心（草稿）
type: note
topic: nacos-config
status: 探索中
date: 2026-11-04
updated: 2026-11-04
repo: Deployment
summary: 配置分发、鉴权、启动流程的初步梳理
template: topic-note-v1
---
```

- 必填：`title / type / topic / status / date / updated / repo / summary`；`template` 在 2026-10-25 及以后创建的文档必填。
- `repo`：写**主题归属仓库**，不写会话所在仓库；跨仓归属写 `workspace`（多主责才写数组）。`related_repos` 可选，写只读/依赖/涉及的其它仓库（内联数组）；`tags` 可选，不参与状态机。
- `topic` 允许中文，小写 ASCII，禁空格 / 斜杠 / 下划线。
- 丢弃旧字段：`name / description / metadata / node_type`。
- 文件名不带类型前缀（`design- / analysis- / debug- / review- / qa- / ops- / runbook- / knowledge- / session- / fix- / note- / topic-`）；`deploy- / test- / ddl- / trace- / cache- / log- / upsert-` 视为主题词，保留。
- 文件名要能看出内容：不用 `deploy-prep` / `run-local` / `notes` / `misc` / `tmp` / `todo` / `draft` 等泛词；`tracking/` 内 basename 必须唯一，冲突时加 `<repo>-` 前缀。`memory-lint` 检查 `duplicate_filename` / `vague_filename` / `filename_too_short` / `filename_mismatch`。
- frontmatter v2 判定：含 `topic` 或 `template`，或 `date >= 2026-10-25`；未判定的存量继续走旧规则。

### 模板

位置：`~/.config/opencode/templates/memory/`。

| 模板 | 必备章节 |
|---|---|
| `task-v2` | 目标 / 验收标准 / 决策台账 / 排查路径 / 结果 / 遗留·下一步 / 来源 |
| `task-v1` | 目标 / 决策台账 / 排查路径 / 结果 / 遗留·下一步（存量） |
| `topic-note-v1` | 当前理解 / 想法与线索 / 决策候选 / 证据·代码位置 / 待验证 / 来源 |
| `topic-v1` | 现状 / 关键事实 / 决策台账 / 边界与坑 / 未决问题 / 验证与来源 |
| `qa-v1` | 索引 / Q 章节（月度 Q&A 合集） |
| `knowledge-v1` | 结论 / 机制与边界 / 验证方式 / 已排除的说法 / 时间与来源（存量） |
| `knowledge-v2` | 结论 / 关键事实 / 边界与坑 / 验证与来源（存量/参考型） |
| `howto-v1` | 适用场景 / 前置条件 / 步骤 / 验证 / 失败处理 |

- 新文档从模板生成并声明 `template:`，lint 按声明版本校验章节。
- 新任务用 `task-v2`；新主题笔记用 `topic-note-v1`；新成熟主题默认 `topic-v1`，纯操作型用 `howto-v1`，月度 Q&A 合集用 `qa-v1`。`task-v1` / `knowledge-v1` / `knowledge-v2` 保留给存量文档。
- 2026-11-04 起（`date >= 2026-11-04`）新建任务必须 `task-v2`、新建主题笔记必须 `topic-note-v1`；更早的存量保留 `task-v1` / 旧模板。lint 对“新文档声明旧模板”报 `template_version_mismatch`。
- 改模板升版本，只对新文档生效，存量不追溯。

### 索引

`MEMORY.md` 继续做**位置索引**：项目索引只列本仓 `memory/` 条目；工作区索引列跨仓事实、平铺的 `tracking/` 与 `memory/<repo>/` 条目。

```markdown
## Memory — 成熟主题
- [标题](memory/xxx.md) — 现行
- [标题](memory/<repo>/xxx.md) — 现行        # 工作区迁出参考

## Tracking — 孵化区

### 任务
- [标题](tracking/xxx.md) — 进行中（2026-11-04）

### 主题笔记
- [标题](tracking/yyy.md) — 探索中（2026-11-04）

> 归档 13 篇：rblogserver 5 · rbEdgeServer 4 · rbstorage 4（检索：memory-lint --search <关键词>）
```

- 条目一行 ≤160 字符，只允许「标题 + 路径 + 状态词」，禁止摘要；状态词取 §2 词表，v1 自由文本按语义映射（已修复/已闭环/已跑通 → 已完成，待决策/待实测 → 受阻）。
- Tracking 节只放未开始/进行中/受阻任务和探索中笔记；终态进 `archive/MEMORY-ARCHIVE.md`。
- 索引按 `### <repo>` 分组；`###` 不会被 lint 当作 section 边界。`--write-index` 会压平分组，迁移后不要直接用它重建工作区索引。
- 工作区 `MEMORY.md` 的「仓库记忆入口」只列项目记忆根链接与范围，不复制项目 `memory/` 条目；项目条目由各仓 `MEMORY.md` / `TOPICS.md` 维护。
- `TOPICS.md` 做**主题索引**：每个记忆根一份，按 topic 列 canonical；支持整篇文档和文档内章节。

```markdown
# TOPICS.md — 主题索引

> 一个 topic 一个 canonical；可以指向整篇文档，也可以指向文档内某个标题。
> 探索中的 canonical 在 tracking，成熟的在 memory。

| topic | 聚合层级 | canonical | 归属 | 阶段 | 更新时间 |
|---|---|---|---|---|---|
| `nacos-config` | 文档 | `tracking/nacos-config-note.md` | Deployment | 探索中 | 2026-11-04 |
| `nacos-auth` | 章节 | `memory/nacos.md#鉴权` | Deployment | 现行 | 2026-10-28 |
```

- `TOPICS.md` 是索引不是记忆文档；`canonical` 用相对路径（工作区索引相对工作区 `.opencode/`，仓索引相对本仓 `.opencode/`），支持 `path` 或 `path#heading`。
- 章节锚点用 **GitHub slug**：小写、空格转 `-`、去掉标点（如 `# 缓存/Redis` → `#缓存redis`，`# Go 基础` → `#go-基础`）。`memory-lint` 会把锚点和标题都规范化后匹配，所以写 slug 或标题原文都能命中；但 canonical 统一写 slug。
- `memory-lint` 会校验 TOPICS：canonical 文件存在、锚点存在、同根 topic 唯一、每篇 `memory/` 文档都已登记；坏条目按 error 处理。
- 一个 topic 只能有一个 canonical；同一主题出现多篇时，先出合并计划，用户确认后才动；合并只搬差异，旧文档留指针或归档。
- 章节级主题不强行塞进 frontmatter：frontmatter 的 `topic` 记主主题，章节级主题登记在 `TOPICS.md`。
- 章节长大后可拆成独立文档；`TOPICS.md` 条目改为新路径，旧条目留指针。
- 跨仓主题：工作区 `TOPICS.md` 持有 canonical，仓库索引只放链接。

### topic

- 同一记忆根内，同一 topic 同时只能有 **1 篇 未开始 / 进行中 / 受阻 的 task**、**1 篇 探索中的 note**（lint error）；task + note 可以同 topic 共存（一个是工作项，一个是知识孵化）。
- 新建前先 `memory-lint --search <topic>` 并读 `TOPICS.md` 查重；命中就追加 `## 阶段 YYYY-MM` 或更新既有 note，不新建文件。
- 同一 topic 的成熟主题只能有一篇 canonical；出现多篇时按 §2 `TOPICS.md` 合并规则处理。
- 旧篇进终态后，新篇用 `superseded_by` 单向指向旧篇。

## 3. 写入时机（用户授权制）

**默认不写。** 没有用户要求，不新建、不修改任何记忆文档（`MEMORY.md` / `TOPICS.md` / `memory/` / `tracking/` / `archive/`）。

允许写入只有两种情形：

| 情形 | 动作 |
|---|---|
| 用户明确要求（「记一下」「写进 tracking」「更新记忆」） | 按 §2 模板写入，同步索引 |
| AI 判断值得留存 | **先问一句**（写什么 / 放哪 / 为什么），用户同意后才写 |

- 内容重要（方案拍板 / 根因确认 / 验证结果 / 会话末）**不构成写入理由**，只影响「值不值得问」。
- 代码审核、方案裁决、逐条 finding、命令输出默认只回话；有未闭环整改项时同样先问。
- compaction 前不自动落检查点，只提示「有未落盘结论」并询问是否记录。
- 维护类改动（改 status / 移 `archive/tracking/` / 提升 note / 同步索引）同样受此门控：属于用户已批准的写入，或单独询问。
- **移动 / 删除 / 批量改记忆文档**：必须在一次操作内同时更新源 / 目标 `MEMORY.md` 与 `TOPICS.md`，并对两个记忆根跑 `memory-lint`；禁止裸 `mv` / `rm` 后分步修索引。`memory-guard` 只回滚 `MEMORY.md` / `TOPICS.md` 和直接写入目标，不撤销 shell 的 `mv` / `rm`。
- **主题提升**：`note` → `knowledge/howto` 必须用户确认；满足“方向明确 + 现状可写 + 证据齐全”时由 AI 提议，不自动提升。
- **任务收尾**：`task` 完成后的 archive / `/tmp` 处置、以及“长期结论抽到 note/topic”必须用户确认。
- 不写：读了文件、跑了命令、中间失败但未排除假设、重复验证、命令输出原文。

### 写入前自检

- **授权**：用户明确要求，或已同意 AI 的提议？
- **归属**：按主题归属仓库判断，不按会话所在仓库？
- **目标仓索引**：已读目标仓 `MEMORY.md` + `TOPICS.md`，不是只看工作区索引？
- **查重**：读过 `TOPICS.md`，并跑过 `memory-lint --search <topic>`？
- **类型/位置**：`task` / `note` 在 tracking，`knowledge` / `howto` 在 memory？
- **模板**：`task-v2` / `topic-note-v1` / `topic-v1` / `howto-v1` 是否匹配？
- **文件名**：能看出内容，且 `tracking/` 内 basename 不重复？
- **索引**：`MEMORY.md` 与 `TOPICS.md` 是否同步？
- **校验**：`memory-lint` 是否通过，且没有新增 error？

## 4. 工具与检索

- 单一实现：`Practice/workbench/cmd/memory-lint` → 安装到 `~/.config/opencode/bin/memory-lint`。
- L1 校验按记忆根跑：`memory-lint --repo <workspace>` 查全部 tracking/archive + 跨仓 memory；`memory-lint --repo <repo>` 查本仓 memory。默认 baseline 模式（历史欠账不拦，新增错误拦），`--strict` 忽略 baseline；规则见 §2 与 `internal/memory`。
- L2 写入门 `plugins/memory-guard.ts`：比对写入前后 hash，新增 error 回滚并返回违规列表；覆盖项目根与工作区根，并保护 `MEMORY.md` / `TOPICS.md`。
- 子命令：`--search` 检索、`--stats` 统计、`--write-index` 重建 `MEMORY.md` / 归档索引、`--write-baseline` 收缩基线（先开再清理：欠账写对应根的 `.opencode/memory-lint-baseline.json`）。
- 检索：会话开始读项目 `MEMORY.md`，再读工作区 `MEMORY.md`；查主题先读 `TOPICS.md`，再用 `--search` 匹配 topic / 标题 / 文件名 / 正文，active 优先。归档文档照样过 lint。工作区 `--search` 覆盖全部已迁仓 tracking/archive，项目 `--search` 只覆盖本仓 memory。
- `--stats` 的类型 / 状态分布用于每 20 篇或每月 review 一次，决定「改模板 / 合并文档 / 清账」；`note` 的 `探索中` 计入 active。
- `TOPICS.md` 由人工或 `session-distill` skill 更新；索引条目的 canonical 与文档路径/标题必须同步。`--write-index` 只重建 `MEMORY.md` 与归档索引，不重建 `TOPICS.md`。

## 5. 边界

- 排查 / 根因 / 决策（无代码改动或未定案）→ 工作区 `tracking/` 的 task 或 note，且须经 §3 授权。
- **审核不自动落盘**：代码审核 / 方案裁决的结论默认只在会话里回答；有代码改动的部分归 openspec change，未闭环整改项按 §3 先问后写。审核本身不构成建 tracking 文档的理由。
- 完成后 `status` 引用 openspec archive 作证据；openspec 记「改了什么」，tracking 记「为什么」。
- **openspec 零引用**：openspec 文档禁止引用 `.opencode/` 任何路径；tasks 禁止包含记忆维护动作。
- 引用方向单向：tracking 可引用 openspec，反向禁止。
- README 只放静态事实，禁止引用 `.opencode/` 任何路径；运行时机制只放 `memory/`。
- 存量 `design / analysis / debug / reference` 文档不自动迁移；按“一篇一篇处理”的流程，用户确认后再动。
