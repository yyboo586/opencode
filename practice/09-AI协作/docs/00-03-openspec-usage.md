
# OpenSpec 使用手册（CLI 安装 / 工作流 / artifact 写作 / config 编写）

> OpenSpec 是 spec-driven 协作工具。本文件为唯一真相源，聚合了原分散的 5 份文档：
> CLI 安装与工作流（原 00-03）、artifact 写作规范与 CLI 注入机制（原 `.opencode/memory/openspec.md`）、config.yaml 编写指南（原 `config-authoring-guide.md`）、开发工作流定位（原 `20-02-ai-development-workflow.md` §4-6）。
>
> 2026-08-14 同步至 `@fission-ai/openspec@1.9.0`。主要变化：命令路径 `.opencode/command/opsx/` → `.opencode/commands/opsx-*.md`（连字符文件）、新增 update workflow、core profile 含 6 workflows、新增 store 机制。

---

## 一、安装与初始化

### 前置要求

- Node.js >= 20.19.0
- npm（随 Node.js 安装）
- opencode CLI（推荐）

```bash
node --version
npm --version
```

### 安装

```bash
npm install -g @fission-ai/openspec@latest
```

### 验证安装

```bash
openspec --version
openspec --help
```

### 初始化项目

```bash
cd your-project
openspec init --tools opencode     # 非交互式：只装 opencode 工具
# 或交互式：openspec init（选择工具列表）
```

`--tools` 可选值：`all` / `none` / 逗号分隔的工具名（`opencode`、`claude`、`codex`、`cursor` 等 30+ 种，`openspec init --help` 查看完整列表）。

生成的标准目录结构：

```
openspec/
├── config.yaml                      ← 项目配置
├── specs/                           ← 主规范（项目级稳定规范）
│   └── <capability>/
│       └── spec.md                  ← 每个能力领域的规范
│
└── changes/                         ← 变更
    ├── archive/                     ← 已归档变更（YYYY-MM-DD-<name>/）
    │   └── <archived-change>/
    │       ├── proposal.md
    │       ├── design.md
    │       ├── tasks.md
    │       └── specs/
    │           └── <capability>/spec.md
    │
    └── <active-change>/             ← 当前活跃变更
        ├── .openspec.yaml
        ├── proposal.md
        ├── design.md
        ├── tasks.md
        └── specs/                   ← delta specs（变更级增量规范）
            └── <capability>/spec.md
```

同时生成 skills 到 `.opencode/skills/openspec-*/SKILL.md`、斜杠命令到 `.opencode/commands/opsx-*.md`（opencode 工具的官方安装路径，随 Git 归档；不入全局 `~/.config/opencode/`）。

**两个 specs/ 目录的区别**：

| 位置 | 意图 | 生命周期 |
|------|------|---------|
| `openspec/specs/` | 主规范——项目整体的稳定规范 | 长期存在，跨变更 |
| `openspec/changes/<name>/specs/` | 增量规范（delta specs）——当前变更对主规范的修改 | 变更归档时通过 sync 合并到主规范 |

**主规范 vs 传统架构文档**：

| 维度 | 架构文档 | 主规范 |
|------|---------|--------|
| 描述性 | ✅ 描述系统设计 | ✅ 也有 |
| 约束性 | ❌ 容易过时，没人遵守 | ✅ SHALL 格式写验收条件，实现是否完整可通过 spec 验证 |
| 演进方式 | 手动更新，易脱节 | ✅ 变更驱动：delta specs → sync → 主规范始终反映项目最新状态 |

---

## 二、配置工作流

### 交互式配置（推荐）

```bash
openspec config profile
```

操作步骤：
1. 选择 **"Delivery and workflows"**
2. Delivery 模式选择 **"Both (skills + commands)"**
3. 全选所有 workflow
4. 确认应用到项目

也可以直接命令行指定 preset：

```bash
openspec config profile core     # core preset（6 workflows：propose/explore/apply/update/sync/archive）
openspec config profile custom   # 回到自定义列表
```

profile 存在全局配置（openspec 自己的全局 config），**控制"装哪些 workflow"**；delivery 控制"装成 skills 还是 commands 还是两者"。

> **custom profile 的 workflows 列表是显式声明的**——`openspec update` 对新增 workflow（如 1.9.0 的 update）只提示不自动补装，需 `openspec config profile` 手动加入。

### Workflow 命令详解

#### 变更创建类

| 命令 | 何时使用 | 与其他命令的区别 |
|------|---------|-----------------|
| **propose** | 已清楚要做什么，想一步生成所有 artifacts | 一次性生成设计文档 + specs + 任务清单，适合需求明确的场景 |
| **new** | 刚开始，需要边想边写 | 逐步创建 artifacts，每步可停下来思考，适合探索式开发 |
| **ff** | 已有设计，想快速推进到实现阶段 | 跳过中间 artifacts，直接生成实现所需的文档，适合赶进度 |

**三者对比**：
```
propose: 需求 → [设计 + specs + 任务] → 完成（一步到位）
new:     需求 → 分析 → 设计 → specs → 任务 → ...（逐步）
ff:      需求 → [最小必要文档] → 直接实现（快进）
```

#### 变更推进类

| 命令 | 何时使用 | 与其他命令的区别 |
|------|---------|-----------------|
| **continue** | 中途退出后恢复工作 | 读取上次进度，创建下一个 artifact，不从头开始 |
| **apply** | artifacts 完成，开始写代码 | 执行 tasks 清单，按步骤实现功能 |
| **update** | 修改已有 change 的规划制品 | 修订 proposal/specs/design/tasks 并保持相互一致（coherence review），**绝不改代码**；与 continue 的区别是 continue 按顺序创建下一个缺失 artifact，update 是对已存在的制品做修订 |

#### 探索与验证类

| 命令 | 何时使用 | 说明 |
|------|---------|------|
| **explore** | 还没想清楚要做什么 | 进入思考模式，边聊边理清需求，不创建变更 |
| **verify** | 实现完成，确认是否正确 | 对照 artifacts 检查实现，发现问题再修 |
| **onboard** | 第一次用 OpenSpec | 引导式教程，边做边学 |

#### 归档类

| 命令 | 何时使用 | 区别 |
|------|---------|------|
| **archive** | 单个变更完成，归档 | 合入主 specs，清理变更目录 |
| **bulk-archive** | 多个变更同时完成 | 一次性归档多个变更，适合并行开发场景 |

#### 同步类

| 命令 | 何时使用 | 说明 |
|------|---------|------|
| **sync** | delta specs 写好了，但不想归档 | 把 delta specs 内容合并到 main specs，变更继续保留 |

### 应用配置

```bash
openspec update
```

根据全局 profile/delivery 配置，把选中的 workflows 生成到项目 `.opencode/skills/` + `.opencode/commands/opsx-*.md`。会智能检测：版本过期 / profile 变更 / 缺 workflow 时提示并按需安装，全部最新时输出 "up to date"。`--force` 强制全量刷新。

### 验证

```bash
ls .opencode/skills/            # openspec-*/SKILL.md
ls .opencode/commands/opsx-*.md # 斜杠命令
openspec list
openspec config list
```

---

## 三、核心命令行为对比

### openspec-new-change

```
作用：创建变更目录，显示状态，获取第一个 artifact 模板
行为：停止等待用户，不创建任何 artifact 文件

流程：
1. 创建 openspec/changes/<name>/ 目录
2. 显示 artifact 状态
3. 显示第一个 artifact 的 instructions
4. STOP - 等待用户描述需求

适用场景：用户想一步步手动控制 artifact 创建过程
```

### openspec-propose

```
作用：一次性创建所有 artifacts（proposal + specs + design + tasks，spec-driven schema 下 4 类）
行为：自动完成所有 artifact 创建，直到 apply-ready

流程：
1. 创建 openspec/changes/<name>/ 目录
2. 按依赖顺序创建所有 artifact 文件
3. 显示最终状态
4. 提示用户显式启动 apply workflow（1.9.0 起不再同一响应内自动实施）

适用场景：用户描述需求后，一键生成所有设计文档
```

---

## 四、四个 artifact 写作规范

来源：`@fission-ai/openspec` 包 `schemas/spec-driven/schema.yaml` + `templates/*.md`（本机路径 `~/.nvm/.../lib/node_modules/@fission-ai/openspec/schemas/spec-driven/`）。

### 依赖关系

```
proposal ──► specs ──┐
       └──► design ──┴──► tasks ──► apply
```

- proposal: 基础, 无依赖
- specs / design: 都只依赖 proposal (并行, design 不依赖 specs)
- tasks: 依赖 specs + design
- apply: 依赖 tasks

### 一句话定位

| artifact | 回答 | 定位 |
|---|---|---|
| proposal | WHY | 为什么做 + 范围 |
| specs | WHAT | 可测的行为契约 (每个 scenario = 一个潜在测试用例) |
| design | HOW | 架构决策的 why (不是 line-by-line 实现) |
| tasks | STEPS | 可解析的 checkbox 实施步骤 |

### rules 归属判断法则（specs vs design vs AGENTS.md）

同一条规则放哪个 artifact 的 rules 段，用三问判断：

```
Q1: 这条规则有"备选方案"需要权衡吗？（为什么选 X 而不选 Y）
    ├─ 有 → 架构决策 → rules.design（design.md 应讨论选型理由）
    └─ 无 → Q2

Q2: 它是"被测行为"吗？（能用 WHEN/THEN Scenario 描述）
    ├─ 是 → 行为契约 → rules.specs（spec.md 的 Scenario）
    └─ 否 → Q3

Q3: 它是"编码风格/硬性规定"吗？（无法用 Scenario 描述，就是必须这么写）
    └─ 是 → 编码规范 → AGENTS.md（不放 config.yaml）
```

**三类本质差异**：
- **架构决策**（design）— 有取舍，需说 why：如"排序防注入选白名单 map 而非参数化占位符，因 ORDER BY 后接列名不能用 `?`"
- **行为契约**（specs）— 能写 WHEN/THEN，可测：如 `WHEN sort.Field="evil; DROP TABLE" THEN ORDER BY 子句为 created_at DESC`
- **编码规范**（AGENTS.md）— 没得选，硬约束：如"多个 repo 操作不复用同一 context"

**测试用例规定的归属**：
- "测什么行为/覆盖什么场景"（happy + error + 边界三类 Scenario）→ `rules.specs`（场景覆盖完备性，属行为契约）
- "怎么测/用什么工具/单元还是集成"（表驱动 + 真实 DB 不用 mock + 连接失败报错退出）→ `rules.design`（实施决策，属架构）

### proposal.md

**章节** (template):
- `## Why` — 1-2 句, 解决什么问题, 为什么现在
- `## What Changes` — 列表, 具体新增/修改/移除, 破坏性用 **BREAKING**
- `## Capabilities` — 关键契约
  - `### New Capabilities` — 每项 → 生成一个 `specs/<name>/spec.md` (kebab-case)
  - `### Modified Capabilities` — 引用 `openspec/specs/` 现有名 (仅 spec 级行为变化才列)
- `## Impact` — 影响的代码/API/依赖/系统

**要点**: 1-2 页, 只讲 why 不讲 how. Capabilities 是 proposal↔specs 的契约, 必须先查 `openspec/specs/` 现有 spec.

### specs/*.md

**章节** (template, delta 操作用 `##` 标题):
- `## ADDED Requirements` — 新能力
- `## MODIFIED Requirements` — 改行为, **必须复制整个 requirement 块再改** (否则归档丢细节)
- `## REMOVED Requirements` — 含 `**Reason**` + `**Migration**`
- `## RENAMED Requirements` — 用 FROM:/TO: 格式

**格式强约束** (validator 强制校验, 违反会**静默失败**):
- requirement: `### Requirement: <name>` + 描述, 用 **SHALL/MUST** (避免 should/may)
- scenario: **必须恰好 4 个 `#`** (`#### Scenario: <name>`), 用 3 个或 bullet 不算 scenario
- 每个 requirement 至少 1 个 scenario, 用 `**WHEN**` / `**THEN**` 格式

**要点**: spec 是唯一有结构强制校验的 artifact. "Specs should be testable - each scenario is a potential test case."

### design.md

**何时写** (满足任一才写, 否则可省):
- 跨模块/新架构模式
- 新外部依赖或数据模型大改
- 安全/性能/迁移复杂度
- 需要先做技术决策的歧义

**章节** (template 4 节, instruction 列 6 节):
- `## Context` — 背景, 当前状态, 约束
- `## Goals / Non-Goals` — 本设计达成什么 + 显式排除什么
- `## Decisions` — 关键技术选择 + 理由 (why X over Y, 含备选方案)
- `## Risks / Trade-offs` — [Risk] → Mitigation 格式
- `## Migration Plan` — 如适用 (部署/回滚)
- `## Open Questions` — 待决项

**要点**: "Focus on architecture and approach, **not line-by-line implementation**." 引用 proposal (动机) + specs (需求). design 是**自由文档**, validator 不校验内容结构.

### tasks.md

**格式强约束** (apply 阶段用正则解析 `- [ ]` 跟踪进度):
- 任务用 `## N.` 分组
- 每项 `- [ ] N.M 描述` (不用 checkbox 不会被跟踪)
- 粒度: 一次会话能完成
- 按依赖排序
- "Each task should be verifiable - you know when it's done"

---

## 五、CLI 给 AI 的指令结构与 config.yaml schema

### CLI 指令结构

跑 `openspec instructions <artifact-id> --change "<name>"` 时, CLI 输出 XML 块顺序:

```
<artifact id change schema>
  <project_context>  ← 来自 config.yaml context (约束, 不写入输出)
  <rules>            ← 来自 config.yaml rules[artifactId] (约束, 不写入输出)
  <dependencies>     ← 依赖文件路径, 要求先读
  <output>           ← 写入路径
  <instruction>      ← schema.yaml 的 instruction 字段 (官方原文)
  <template>         ← templates/*.md (官方骨架)
  <unlocks>          ← 完成后解锁哪些 artifact
</artifact>
```

`<instruction>` 和 `<template>` 是官方原文; `<project_context>` 和 `<rules>` 是项目 config.yaml 注入. **context 和 rules 是给 AI 的约束, 不能复制到 artifact 文件** (openspec-propose skill 明确禁止).

### config.yaml Schema 边界

来源: `dist/core/project-config.js` (Zod schema)

```typescript
ProjectConfigSchema = z.object({
    schema:  z.string().min(1),                       // 必填, workflow schema 名
    context: z.string().max(50KB).optional(),         // 可选, 注入所有 artifact 的项目背景
    rules:   z.record(z.string(), z.array(z.string()))  // 可选, key = artifact ID, value = 规则数组
})
```

### context vs rules 注入机制（使用视角）

跑 `openspec instructions <artifact-id> --change "<name>"` 时，CLI 把 config.yaml 内容注入到 XML 块。两个字段注入范围不同：

| 字段 | 注入范围 | 时机 |
|------|---------|------|
| `context` | **所有** artifact 生成请求 | 每次都注入（全局背景） |
| `rules.proposal` | **仅** proposal 生成 | 跑 `openspec instructions proposal` 时 |
| `rules.specs` | **仅** specs 生成 | 跑 `openspec instructions specs` 时 |
| `rules.design` | **仅** design 生成 | 跑 `openspec instructions design` 时 |
| `rules.tasks` | **仅** tasks 生成 | 跑 `openspec instructions tasks` 时 |

**一句话**：context 是全局背景，rules 是分 artifact 的写作约束。

**使用含义**：rules 的 key 必须对准 artifact。想让 design.md 讨论什么，就放 `rules.design`；想让 spec.md 规定什么行为，就放 `rules.specs`。放错位置 AI 看不到——如"排序白名单 map 防注入"是 design 决策（说 why 选 map 方案），放 `rules.specs` 会让生成 design.md 时看不到，导致 design.md 不讨论这个架构选型。

**与 AGENTS.md 的关系**：context 是 AGENTS.md 的"openspec 专用蒸馏版"——把 AGENTS.md 里影响 artifact 生成的事实摘出来注入。若只在 opencode 内跑 openspec 且信任 AGENTS.md 会被完整读取，context 可只保留 AGENTS.md 没有的内容（如 Tech stack 细节、Migration Tranche 顺序、openspec 专属约束）。

### 关键约束

`rules` 的 key **必须是当前 schema 已知的 artifact ID** (例如 `spec-driven` schema 下):
- `rules.tasks` / `rules.specs` / `rules.design` — 合法
- `rules.workflow` — 触发 `Unknown artifact ID` warning
- 任意自定义 key — warning

**config.yaml 只管 "每个 artifact 怎么写", 不管 "跨阶段流程"**. 流程规则 (先 propose 再 apply, 禁止 code-first, 验证用新会话) 不能放这里, 只能在 AGENTS.md.

---

## 六、config.yaml 编写指南

> 机制（schema/CLI 注入/artifact 格式）见上文。本节只讲**怎么写好**。

### 6.1 为什么 config 决定 AI 产出质量

#### 根因链

```
config.yaml 弱（context 空泛 / rules 缺失）
    ↓
AI 跑 `openspec instructions` 时拿到的 <project_context> 和 <rules> 是空的
    ↓
AI 只能靠通用模板填充 artifact → 产出空泛（缺边界场景、缺具体值、缺 Priority）
    ↓
你靠 review 硬撑质量 → 效率低 + 工具疲劳
```

#### 证据：三仓库 config 梯度 vs artifact 质量

| 仓库 | config 完整度 | rules 覆盖 | archived artifact 质量 |
|------|-------------|-----------|----------------------|
| rblogserver | 完整 | tasks/specs/design 三类 | 好（Proposal 有 Deliverables 表，Spec 有 happy+error Scenario） |
| rbiotserver | 半套 | **空** | 好（但靠人工 review 兜底，Dialect spec 连"字面量内 `?` 不转换"都覆盖了——这是你审出来的，不是 AI 自发写的） |
| rbEdgeServer | 默认注释模板 | **空** | 好（同上，人工兜底） |

**结论**：三仓库 archived artifact 质量都高，但**质量来自你的人工 review，不是 config 驱动**。目标：把你的质量标准编码进 config，让 AI 第一次就产出到位。

### 6.2 统一 rules 模板（三仓库通用基线）

> 以下规则合并自：教学仓库（OpenSpec-practise）4 类 rules 分类 + rblogserver 已验证的 Go 规则 + rbiotserver archived 最佳实践体现的质量标准。来源标注在每条规则后。

```yaml
rules:
  proposal:
    # 必需章节（validator 强制检查 ## Why 和 ## What Changes，但 Capabilities 是 AI 生成 specs 的关键输入）
    - 必须包含 ## Why（Background/Problem/Alternatives）和 ## What Changes
    - 必须列出 ## Capabilities（New/Modified），kebab-case 名称对应 specs/ 目录
    - 必须声明 ## Impact（代码/依赖/构建/后续依赖/不在本 change 的内容）
    # 反空泛（来源：教学仓库 §8.1.2 + rbiotserver B9 review 实践）
    - 禁止模糊描述："优化性能""改进体验"必须替换为具体指标或行为变化

  specs:
    # 结构强制（来源：教学仓库 §5.3 + rblogserver 已有规则）
    - 每个 Requirement 必须含 Priority (P0/P1/P2) 和 Rationale
    - 每个 Requirement 至少一个 happy-path Scenario + 一个 error/边界 Scenario
    # 反空泛（来源：rbiotserver Dialect spec 最佳实践——边界值如"字面量内 ? 不转换"）
    - Scenario 用 **WHEN**/**THEN** 格式，必须含具体输入值和预期返回（如占位符 $N、错误码 23505），禁止"When 调用 Then 成功"式空泛
    - 规范性语言用 SHALL/MUST/MUST NOT

  design:
    # Go 工程决策（来源：rblogserver 已有规则，已验证有效）
    - 必须含文件组织决策（新类型放哪个文件、新包建哪个目录）
    - 必须含测试策略决策（单元 vs 集成边界、mock 策略）
    # 跨方言（来源：rbiotserver/rbEdgeServer 共有的 Dialect 抽象层实践）
    - 涉及存储时必须声明跨方言影响（MySQL/openGauss 差异点：占位符/引号/分页/错误码/时间格式/RETURNING/LIKE/分区）
    # 架构决策（来源：教学仓库 §5.4 design 建议）
    - 关键决策必须有备选方案对比（why X over Y）

  tasks:
    # Go 工程粒度（来源：rblogserver 已有规则，已验证有效）
    - 每项任务必须注明涉及的文件路径和测试文件路径
    - 任务粒度不超过 2 小时工作量
    - 含验收标准（go build + go test 通过、新导出函数有测试覆盖）
    # 格式（来源：教学仓库 §5.5 + tasks 解析机制）
    - 按依赖顺序排列，用 - [ ] 复选框格式（apply 阶段正则解析）
```

**模板与"什么时候加规则"的关系**：本模板是**已验证的基线**（不是预防性设计）——rblogserver 的 rules 已在生产用了 2 个月（B2-B9），产出稳定；教学仓库的 rules 是官方推荐的最低标准；rbiotserver archived 的高质量 artifact 证明这些规则**即使没写进 config，你也在 review 中手工执行了**。把它们写进 config = 把你已在做的 review 工作前置到 AI 生成阶段。

### 6.3 context 编写指南

#### 什么是好的 context

context 是注入 AI 每次规划请求的项目背景。好的 context 让 AI 知道：
1. **技术栈** — 用什么框架/库（影响代码风格建议）
2. **架构** — 怎么分层（影响文件组织决策）
3. **领域** — 做什么业务（影响需求理解）
4. **存储** — 用什么 DB + 特殊约定（影响 design 的方言声明）
5. **编码约定** — 项目硬约束（影响代码生成质量）

#### context 模板（6-8 行，每行一个维度）

```
Tech stack: <Go 版本>, <Web 框架>, <DB 驱动>, <中间件>, <DI 工具>
Architecture: <分层模式 + 关键抽象层>
Domain: <服务做什么>
Storage: <DB + 表设计约定 + 迁移背景>
Conventions: <编码/测试/注释约定>
Build: <构建/部署约束（如有特殊）>
```

#### context 编写红线

- ❌ 不写形容词（"优秀的""强大的"）
- ❌ 不写业务逻辑细节（那是 specs 的职责）
- ❌ 不写流程规则（"先 propose 再 apply"——那是 AGENTS.md 的职责）
- ✅ 只写事实：用了什么、怎么分层、什么约定
- ✅ 每行一个维度，`Key: value` 格式
- ✅ 控制在 8 行以内（超了说明你在写文档不是写 context）

### 6.4 弱 config vs 强 config 的 artifact 质量对比

弱 config（无 rules）下，AI 生成的 Scenario 往往长这样：

```markdown
#### Scenario: 占位符转换
- **WHEN** 调用 ConvertQuery
- **THEN** 系统 SHALL 转换占位符
```

问题：无具体输入、无预期输出、无法映射测试用例、无边界。

强 config（即使 rules 当时是空的，但你 review 后要求）下，Scenario 是这样：

```markdown
#### Scenario: 字符串字面量内的占位符不转换
- **WHEN** 调用 `OpenGaussDialect.ConvertQuery("SELECT '?' FROM t_user WHERE id = ?")`
- **THEN** 返回 `"SELECT '?' FROM t_user WHERE id = $1"`，字面量内的 `?` 保持不变，仅 WHERE 子句的 `?` 转为 `$1`
```

差距：具体输入值、具体预期返回、边界场景、可直接映射为测试用例。

**把后者这种质量标准编码进 rules.specs 的"必须含具体输入值和预期返回"条目，AI 第一次就会往这个方向生成。**

### 6.5 维护纪律

#### 什么时候加 rule

| 场景 | 动作 |
|------|------|
| review 时反复纠正同一个问题 ≥2 次 | 加一条 rule 到对应 artifact 分类 |
| AI 生成的 artifact 缺少某类信息 | 加一条 rule 要求包含该信息 |
| 项目新增技术约束（如换 DB、引入新框架） | 更新 context，不加 rule |
| 一次性问题 | 不加 rule（用 review 解决） |

#### 什么时候改 context

| 场景 | 动作 |
|------|------|
| 技术栈变化（如 Kratos → gin） | 改 context |
| 新增重大架构抽象（如引入 Dialect 层） | 改 context |
| 发现 AI 反复误解项目背景 | 改 context 补充澄清 |
| 临时性约束（如迁移期的 Tranche 顺序） | 改 context（迁移完成后删除） |

#### 什么时候不动 config

- 单个 artifact 质量问题 → review 时直接改 artifact
- 流程问题（如"忘了 validate"）→ 写进 AGENTS.md，不写进 config
- 个人偏好（如"喜欢表格"）→ 写进 AGENTS.md，不写进 config

**反复遇到同一个错时才加规则**。规则是 "血的教训", 不是预防针. 等下次 openspec 实际跑起来验证后再加, 不预设计.

---

## 七、与 AGENTS.md / SDD / TDD 的定位关系

### 7.1 定位类比

| 概念 | 定位 | 类比 |
|------|------|------|
| **AGENTS.md** | 长期约定，每次对话自动生效 | 宪法 |
| **OpenSpec (SDD 的一种实现)** | 按需触发的工作流，适合复杂任务 | 立法流程 |
| **SDD（规范驱动开发）** | 广义方法论，"先写规范再写代码" | 法治思想 |
| **TDD（测试驱动开发)** | 具体实践，"先写测试再写实现" | 质检流程 |

### 7.2 关系图

```
         AGENTS.md（宪法 — 每次对话自动生效）
              │
     ┌────────┴────────┐
     │                  │
  大事走 OpenSpec    小事直接干
     │
  ┌──┴──┐
  │     │
 SDD  TDD
(写规范) (写测试)
```

### 7.3 使用场景推荐

| 任务复杂度 | 推荐流程 |
|-----------|---------|
| 改变量名、修 typo | 直接说 |
| 写一个独立函数/方法 | "用 TDD，先写测试" |
| 新功能模块、涉及多文件 | "走 OpenSpec" |
| 设计 gRPC/HTTP 接口 | "OpenSpec + Protobuf/OpenAPI first" |

### 7.4 五层规范体系

OpenSpec 定义 **WHAT**（做什么），AGENTS.md 定义 **HOW**（怎么组织代码）。两者各自不可替代：

| 场景 | 只有 OpenSpec，没有 AGENTS.md | 两者都有 |
|------|------------------------------|---------|
| 新增一个 service struct | AI 可能追加到已有文件末尾，或随意新建文件 | AGENTS.md 规定：导出类型必须建新文件 → AI 创建 `trace_svc.go` |
| 写测试 | AI 可能把单元测试和集成测试混在一个文件 | AGENTS.md 规定：单元测放同目录 `*_test.go`，集成测放 `cmd/` → AI 分层清晰 |
| 新增一个包 | AI 可能为一个函数建新包 | AGENTS.md 规定：满足 2/3 条件才能建包 → AI 追加到已有包 |

**核心教训**：OpenSpec 的行为契约（WHEN/THEN Scenario）无法回答"struct 放哪个文件"这类实现组织问题。这些必须由 AGENTS.md 定义，且是项目级全局规则——不能在每个 design.md 里重复声明。

从不可变的宪法到单次变更的任务，规范分五层：

```
L0: AGENTS.md 最高原则     — 简洁、TDD、明确性，不可协商
        ↓ 约束
L1: AGENTS.md 实现约定     — 文件组织、测试层级、命名规范、覆盖率
        ↓ 约束
L2: openspec/config.yaml   — 工作流规则（design 必须包含什么、tasks 必须注明什么）
        ↓ 约束
L3: openspec/specs/        — 行为契约（每个组件的 Requirement + Scenario）
        ↓ 驱动
L4: design.md + tasks.md   — 本次变更的设计决策 + 任务拆解
```

**各层职责边界**：

| 层 | 管什么 | 不管什么 | 变更频率 |
|----|--------|---------|---------|
| L0 最高原则 | 简洁性、TDD、错误处理 | 文件放哪、测试怎么命名 | 几乎不变 |
| L1 实现约定 | 文件组织、测试层级、覆盖率、新包条件 | 具体业务行为 | 项目结构稳定后偶有调整 |
| L2 config.yaml | design.md 必须写出文件路径、tasks 必须含验收标准 | 具体决策内容 | 流程成熟后很少变 |
| L3 specs/ | 这个组件会收到什么输入、产生什么输出、处理什么错误 | 实现代码怎么组织 | 每次功能变更 |
| L4 design + tasks | 本次用几个新文件、测试写在哪一层、mock 哪些依赖 | 通用规范（已由 L0/L1 覆盖） | 每次变更 |

**典型反模式**：

| 反模式 | 问题 | 正确做法 |
|--------|------|---------|
| **先写代码再补 spec** | spec 变成事后文档，失去设计驱动作用 | `/opsx-propose` 必须最先执行 |
| **design.md 不写文件路径** | AI 在 apply 阶段随意决定 struct 放哪 | L2 config.yaml 强制 design.md 包含文件组织决策 |
| **AGENTS.md 只写技术栈，不写实现约定** | AI 做代码组织决策时没有依据 | L1 必须包含文件组织、测试层级规则 |
| **每个 design.md 重复声明通用约定** | 文档膨胀，维护成本高 | 通用约定上提到 L1，design.md 只写本次变更相关的决策 |
| **实施过程中发现 spec 遗漏，AI 自行发挥** | 产出偏离设计，验证阶段才发现不对 | 退回设计阶段补 spec，不在实施阶段自行决策 |

---

## 八、平台工作流

```
用户提问
   ↓
平台组装消息（系统提示 + 工具列表 + 对话历史 + 当前文件上下文）
   ↓
大模型分析 → 决定：
   ├─ 直接回答（无需工具） → 输出自然语言 → 结束
   └─ 需要工具 → 生成工具调用指令（JSON）
          ↓
      平台检查权限（allow/ask/deny/auto分类器）
          ├─ deny → 返回"操作被拒绝"给模型 → 模型解释给用户
          ├─ ask → 弹出确认框 → 用户批准/拒绝
          └─ allow → 直接执行
                ↓
            执行工具（本地/远程） → 获取结果
                ↓
            将结果包装为 tool_result 消息，送回大模型
                ↓
            模型继续分析：
                ├─ 若任务未完成 → 重复"决定工具"步骤（循环）
                └─ 若任务完成 → 生成最终自然语言回复
```

---

## 九、命令速查

```bash
# 安装 / 升级
npm install -g @fission-ai/openspec@latest

# 项目初始化
openspec init --tools opencode  # 非交互式（交互式直接 openspec init）

# 配置
openspec config profile              # 交互式
openspec config profile core         # core preset（6 workflows）
openspec config list                 # 查看配置
openspec config path                 # 配置文件位置
openspec config set <key> <value>    # 直接设置（如 profile/delivery/workflows）

# 应用配置
openspec update          # 按 profile 同步 skills+commands 到项目 .opencode/
openspec update --force  # 强制全量刷新

# 变更管理
openspec list
openspec status --change <name>
openspec validate <change-name>
openspec show <change-name>

# store（独立 OpenSpec 仓库注册）
openspec store list
openspec store create <name> <path>

# CLI 信息
openspec --version
openspec --help
```

---

## 十、卸载与 FAQ

### 卸载

```bash
npm uninstall -g @fission-ai/openspec
```

清理项目文件：

```bash
rm -rf openspec/
rm -rf .opencode/skills/openspec-*   # skill 目录（openspec-update-change 等 11-12 个）
rm -rf .opencode/commands/opsx-*.md  # 斜杠命令
```

### FAQ

**Q: 只有 6 个命令？**

core profile 只启用 6 个核心 workflow（propose/explore/apply/update/sync/archive）。用 `openspec config profile` 选择完整 workflow 列表，再运行 `openspec update`。

**Q: 升级后需要重新 update？**

```bash
npm install -g @fission-ai/openspec@latest
openspec update
```

1.9.0 会检测已安装的 skill/command 版本（`generatedBy`），旧版本自动刷新；custom profile 缺新 workflow 时只提示不自动装。

**Q: 多项目如何同步配置？**

全局配置设置一次，每个项目单独运行 `openspec init --tools opencode` 或 `openspec update`。openspec 的 skills/commands 只装到项目 `.opencode/`，不入全局 `~/.config/opencode/`。

---

## 参考链接

- GitHub: https://github.com/Fission-AI/OpenSpec
- npm: https://www.npmjs.com/package/@fission-ai/openspec
