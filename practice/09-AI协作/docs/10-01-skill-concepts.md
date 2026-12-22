
# Skill 核心概念

---

## 一、定义

Skill 是由**指令（Instructions）、可执行代码（Code）和资源（Resources）**打包而成的 AI 协作程序包/指令集，用于指导 LLM 处理特定任务或工作流。

> 来源：Anthropic 在 2025 年 10 月推出 Skills 概念，后续各大 CLI 工具和平台均已跟进支持。[参考文章](https://mp.weixin.qq.com/s/DQKPywuHiOZN0TWzdUN95g)

| 组成部分 | 是否必填 | 说明 |
|----------|----------|------|
| SKILL.md | 必填 | Markdown 指令文件，含 YAML 前置元数据 + 正文内容 |
| scripts/ | 可选 | 可执行代码（Python、Bash 等） |
| references/ | 可选 | 按需加载的参考文档 |
| assets/ | 可选 | 模板、图标、字体等输出资源 |

直接驱动 AI 在特定场景下，按预设流程执行一系列动作，而不是每次重新摸索。

---

## 二、核心特点

| 特点 | 说明 |
|------|------|
| 模块化 | Skill 是独立的、可复用的功能单元 |
| 可组合 | 多个 Skill 可在同一会话协同工作，组装为完整工作流 |
| 自动加载 | 平台启动时自动从 skills 目录发现并加载元数据 |
| **渐进式披露** | 三层按需加载模型（见第四节），节省 tokens，避免上下文膨胀 |
| 标准化 | 统一目录结构和 SKILL.md 格式，跨平台/工具兼容 |

### 核心特点详解：渐进式披露

渐进式披露是 Skill 最重要的设计思想——不把全部内容一次性塞给 LLM，而是按需逐步加载：

| 层级 | 内容 | 加载时机 | 典型大小 |
|------|------|----------|----------|
| 第一层 | 元数据（name + description） | 平台启动时预加载 | name ≤ 64 字符, description ≤ 1024 字符 |
| 第二层 | SKILL.md 正文指令 | 匹配到相关任务时加载 | < 5000 tokens |
| 第三层 | 关联文件（references、scripts） | 正文中引用且需要时才加载 | 不限 |

这样 LLM 启动时只看到所有 Skill 的名称和描述（第一层），根据任务需要才读取完整指令（第二层），遇到复杂引用时才读取关联文件（第三层）。避免了一次性将所有 Skill 内容塞入上下文的 token 浪费。

---

## 三、主要类型

按功能用途划分（基于实际常见 skill 形态）：

| 类型 | 说明 | 典型示例 |
|------|------|---------|
| **工作流类** | 多步骤流程的执行手册，红绿重构、commit、q-a 整理 | `git-commit`、`go-tdd-workflow`、`q-a` |
| **安全约束类** | 限制 AI 行为边界，防止误操作 | `safe-sql-analyzer`（只读） |
| **分析诊断类** | 根因排查、问题定位的结构化方法 | `investigate` |
| **环境管理类** | 测试环境部署、容器编排等基础设施操作 | `run-local` |

---

## 四、工作原理

基于渐进式披露的三层加载模型：

```
平台启动
   │
   ├── 第一层：预加载所有 Skill 的元数据 (name + description)
   │     作用：告知 LLM "有哪些 Skill、何时应该调用"
   │
   └── 会话运行中
          │
          ├── 用户输入 → LLM 匹配第一层元数据
          │     判断：当前任务需不需要某个 Skill？
          │
          ├── 匹配成功 → 第二层：加载 SKILL.md 正文
          │     LLM 按正文中的指令和规则执行
          │
          └── 需要深入 → 第三层：加载关联文件
                LLM 按需阅读 references/、执行 scripts/
```

关键步骤：
1. Agent 启动时看到所有可用 Skill 的名称和描述
2. 根据当前上下文（用户输入、任务类型）决定是否触发某个 Skill
3. 触发后加载完整指令，按步骤执行
4. 必要时继续加载关联文件

> 实现层面（如何写 SKILL.md、文件放哪里等）见 [20-02-ai-development-workflow.md](20-02-ai-development-workflow.md) 第 1.4 节。

---

## 五、基本结构

### 5.1 目录结构

```
your-skill-name/
├── SKILL.md            # 必填 — 核心指令文件
├── scripts/            # 可选 — 可执行代码
├── references/         # 可选 — 参考文档
└── assets/             # 可选 — 模板、图标等静态资源
```

#### scripts/ 的定位

`scripts/` 与 `references/` 的本质区别：

| 目录 | 用途 | LLM 行为 |
|------|------|----------|
| references/ | 供 LLM **阅读**的文档 | 加载到上下文，AI 理解后按文档执行 |
| scripts/ | 供 LLM **调用/执行**的代码 | AI 通过终端工具运行脚本，读取输出结果 |

典型场景：
- **数据验证**：检查输入格式、校验配置是否正确
- **环境准备**：初始化目录、安装依赖、生成模板文件
- **结果后处理**：格式化输出、生成报告
- **确定性操作**：任何需要精确执行而非"AI 理解后模拟"的逻辑

> scripts/ 适合放**确定性、可重复执行**的逻辑，避免 AI 靠自然语言理解时产生偏差。

### 5.2 SKILL.md 格式

```markdown
---
name: your-skill-name
description: 该 Skill 能做什么、何时应该被触发
---

# Skill 正文

触发后 LLM 会读取的完整指令内容。
描述 LLM 应该如何做、遵守什么规则、按什么流程执行。

复杂内容可以引用 references/ 中的文件按需加载。
```

由两部分组成：

| 部分 | 说明 |
|------|------|
| YAML 前置元数据 | `---` 之间的 frontmatter，第一层预加载内容 |
| 正文 | Markdown 格式的指令，LLM 匹配任务后读取（第二层），可引用第三层文件 |

frontmatter 字段（来源：[OpenCode 官方文档](https://opencode.ai/docs/skills/#write-frontmatter)）：

| 字段 | 必填 | 说明 |
|------|------|------|
| `name` | 是 | 同目录名，匹配正则 `^[a-z0-9]+(-[a-z0-9]+)*$` |
| `description` | 是 | 1-1024 字符，决定 LLM 是否触发 |
| `license` | 否 | 开源协议，如 MIT |
| `compatibility` | 否 | 兼容性要求，如 `Requires openspec CLI` |
| `metadata` | 否 | 自定义 string-to-string 映射 |

完整示例：

```yaml
---
name: git-release
description: Create consistent releases and changelogs
license: MIT
compatibility: opencode
metadata:
  audience: maintainers
  workflow: github
---
```

### 5.3 Skill 发现路径

OpenCode 按以下顺序搜索 skill（来源：[官方文档](https://opencode.ai/docs/skills/#place-files)）：

| 层级 | 路径 | 说明 |
|------|------|------|
| 项目配置 | `.opencode/skills/<name>/SKILL.md` | 优先 |
| 全局配置 | `~/.config/opencode/skills/<name>/SKILL.md` | 本机所有项目生效 |
| Claude 兼容（项目） | `.claude/skills/<name>/SKILL.md` | 跨工具兼容 |
| Claude 兼容（全局） | `~/.claude/skills/<name>/SKILL.md` | |
| Agent 兼容 | `.agents/skills/<name>/SKILL.md`、`~/.agents/skills/<name>/SKILL.md` | |

**项目级发现机制**：从当前工作目录（CWD）向上走，直到 git worktree root，遍历所有匹配的 `skills/*/SKILL.md`。

**命名唯一性**：所有来源的 skill name 必须全局唯一。同名 skill 出现在多处时，加载结果不确定。name 格式约束为 `^[a-z0-9]+(-[a-z0-9]+)*$`——只允许小写字母、数字、单连字符分隔，不可以 `-` 开头结尾，不可连续 `--`。

### 5.4 description 编写原则

description 是 LLM 匹配 skill 的**唯一依据**（第一层元数据），质量直接影响隐式触发的准确性：

| 原则 | 反例 | 正例 |
|------|------|------|
| 包含触发关键词 | `"会话整理"` | `"提取会话中的问答/设计/需求分析/排障记录...触发：/q-a / 会话整理 / 整理会话"` |
| 说清触发场景 | `"Git 提交"` | `"仅根据 git diff --cached 生成中文 Conventional Commits 格式提交信息。触发：提交代码 / commit"` |
| 写明必须调用 | — | `"MANDATORY before calling web_search, web_fetch, browser。Trigger on: 搜索/上网/查资料"` |

**核心原则**：不是写「这个 skill 做什么」，而是写「用户说什么时 LLM 应该加载这个 skill」。

### 5.5 高质量 Skill 写作范式

> 提炼自 Google 官方 skills 仓库（[99-02-google-skills-高质量Skill写作范式.md](99-02-google-skills-高质量Skill写作范式.md)）的大规模多维护者 skill 工程实践。**示例以本仓库实际 skill 为主**，Google 原例仅作来源引用。

#### 范式① frontmatter 是"触发开关"，写清 Use when / Don't use when

description 明确"何时该加载"，更进一步可写"何时**不该**加载"，主动排除误触发场景。

本地示例（`opengauss-ops`，显式 + 被动双触发）：

```yaml
description: openGauss 日常操作知识（建库/授权/gsql/元数据查询/排障/踩坑/兼容模式）。触发：openGauss 建库 / 授权 / gsql / 查元数据 / 排障 / 踩坑 / 兼容模式
```

```markdown
## 触发方式

**显式触发**（用户直接表达 openGauss 意图）：
- "openGauss 建库 / 授权 / gsql / 查元数据 / 排障 / 踩坑 / 兼容模式"

**被动触发**（任务上下文出现 openGauss 特征，AI 主动加载）：
- DSN 为 `postgres://...:5432` 且目标库是 test_db_pg / test_db_mysql / test_db_oracle
- 出现 openGauss 专属词：gsql / pgx / DBCOMPATIBILITY / dolphin / datcompatibility
- 用户排查"SQL 慢 / 不走索引 / 连不上 / 时区不对"，上下文涉及 openGauss
```

> Google 原例：gcloud skill 的 description 补充 "Don't use when writing Google Cloud client library code or raw REST/gRPC API requests"——主动排除误触发场景。

#### 范式② 把幻觉高发点写成强制规则（CAUTION 块）

识别 Agent 最容易犯错的点，用 `> [!CAUTION]` 立下**不可协商的铁律**，而不是泛泛的"注意安全"。

本地示例（`opengauss-ops`，gsql 执行是幻觉重灾区）：

```markdown
> ⚠️ 不显式指定 `DBCOMPATIBILITY` 时**默认 A 模式**（Oracle 兼容）——A 模式 `''` 被当 NULL，`NOT NULL DEFAULT ''` 建表失败。**始终显式写明**。
```

```markdown
> ⚠️ 容器内 gsql 调用约定：`opengauss:7.0.0-RC3` 镜像的 `gsql` 不在 PATH，且依赖 `LD_LIBRARY_PATH=/usr/local/opengauss/lib`。必须用绝对路径并带 `LD_LIBRARY_PATH`。
```

本地示例（`safe-sql-analyzer`，只读约束类）：

```markdown
> 只读数据库查询工具。通过 MCP 服务器执行 SELECT 语句，自动拒绝所有写操作。
```

> Google 原例：gcloud skill 开头用 `> [!CAUTION]` 立铁律——执行任何 gcloud 命令前**必须**先 `gcloud help <leaf_command>` 验证语法（不认父命令组）、禁止 web 搜索查语法、禁止命令链/`$()`/管道/重定向、所有命令带 `--quiet`、显式 `--project=`、危险操作（delete/IAM/billing）进 denylist 禁止自主执行。

#### 范式③ 知识分层：SKILL.md 放决策骨架，细节进 references/

SKILL.md 保持精简：概览 + 关键操作 + 失败排查，末尾用 "Reference Directory" 列出 references 文件及一句话说明。深度内容按主题拆文件，按需加载，避免污染上下文。

本地示例（`run-local`，SKILL.md + references/ 分层）：

```markdown
> **组件详情**（端口、用户名、密码、DSN、输出模板）见 `references/connection-info.md`，仅在需要输出连接信息时才加载。
```

```
run-local/
├── SKILL.md                    # 部署流程 + 触发方式 + 组件命令
├── references/
│   └── connection-info.md      # 连接信息（端口/用户/密码/DSN/输出模板）
├── scripts/                    # db.sh / redis.sh / nacos.sh / status.sh ...
└── assets/                     # docker-compose.yml / init.sql / 配置
```

> Google 原例：cloud-run-basics 的 SKILL.md 末尾 "Reference Directory" 列出 7 个 references 文件（core-concepts / cli-usage / client-library-usage / mcp-usage / iac-usage / iam-security / networking），每个一句话说明。

#### 范式④ 显式占位符命令模板 + 预答式说明

命令模板用占位符，下面跟 "Replace the following:" 直接回答 Agent 可能追问的问题（长度限制、省略会怎样、默认值多少）——把疑问预先消灭在文档里，减少 Agent 的探索性调用。

本地示例（`opengauss-ops`，建库模板 + 预答）：

```sql
CREATE DATABASE test_db_pg OWNER test_user DBCOMPATIBILITY = 'PG';  -- PG 兼容（仓库统一）
```

> ⚠️ 不显式指定 `DBCOMPATIBILITY` 时**默认 A 模式**（Oracle 兼容）——A 模式 `''` 被当 NULL，`NOT NULL DEFAULT ''` 建表失败。**始终显式写明**。

本地示例（`run-local`，连接命令模板）：

```bash
docker exec -it opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234'"
```

> 参数说明：`-h localhost` 强制走 TCP，避免 socket 认证问题；`-U <user>` 用户名；`-d <db>` 库名；`-W '<password>'` 密码。

> Google 原例：`gcloud run deploy SERVICE_NAME --image IMAGE_URL --region us-central1 --quiet` 下跟 "Replace the following:"——SERVICE_NAME 长度限制 49 字符、省略会怎样、IMAGE_URL 格式、不传 `--image` 会怎样。

#### 范式⑤ 附带失败排查清单

结尾 "What to do if X fails"：错误类型 → 明确的下一步路径（读哪个 reference / 拉什么日志 / 换什么方案），而不是让 Agent 重新盲目试错。

本地示例（`opengauss-ops`，场景速查——每个场景独立成节，只放"场景 → 可执行命令"，机制解释留在 Practice 仓库）：

```markdown
## 场景速查

### 写 TIMESTAMP 列

显式 `TIMESTAMP WITHOUT TIME ZONE`（PG 模式默认）；需时区语义才用 `WITH TIME ZONE`。

### 建 LIKE 前缀索引

`CREATE INDEX idx_<t>_<c>_ops ON <t> (col varchar_pattern_ops);`

### 连接 openGauss（Go）

executor 封装 `NewFromDriver("pgx", dsn, ...)`，不直接用 pgx 原生驱动；占位符 `$1`。
```

> 设计要点：skill 不存"坑"的机制解释（那是知识，属 Practice 仓库），只存"场景 → 可执行命令"——每个场景独立成节，出错回查路径由 skill 末尾的「来源标注」表逐节承载（每节内容 → 事实源文档），错误发生时引导 Agent 回查原文，而不是在 skill 里堆知识。

> Google 原例：cloud-run-basics 结尾 "What to do if a deployment fails"——IAM/Permission Error → 读 references/iam-security.md；Crash on Boot → 立即用 `gcloud logging read` 拉日志；Native Dependency Error → 切 `--source .`（Buildpacks）方案。

#### 一句话核心

**高质量 Skill = 精确的触发语义 + 把幻觉高发点写成强制规则 + 决策骨架与深度知识分层。**

---

## 六、局限性与边界

Skill 解决的是"如何正确做事"的问题，但它有明确的边界：

| 不能做的事 | 说明 |
|------------|------|
| 控制工具可见性 | Skill 只管指令，不管工具权限。工具可见性由 MCP/权限配置独立控制 |
| 动态修改自身 | SKILL.md 是静态文件，LLM 无法在运行时修改 Skill 内容。如需调整行为，需手动编辑文件。 |
| 扩展 AI 基础能力 | Skill 只注入指令和提供脚本，不改变模型本身的推理能力、知识范围或工具调用上限。 |
| 替代通用约定 | Skill 是场景化触发，不适合放置全局生效的规则（后者应放 AGENTS.md）。 |

---

## 七、何时创建 Skill

### 适合写成 Skill 的场景

| 场景 | 判断标准 | 示例 |
|------|----------|------|
| 需要约束 AI 行为 | 必须遵守特定规则（哪怕一年只用一次） | 数据库只读查询、禁止非 SELECT 语句 |
| 复杂多步骤流程 | 步骤 ≥3 且顺序重要 | 根因排查（假设→实验→排除循环） |
| 多文件/多工具协作 | 需协调多个工具或引用多个文档 | 测试环境管理（容器 + 健康检查 + 连接信息） |
| 复用工作流 | 同一流程需多次执行 | TDD 红-绿-重构循环、commit 消息生成 |

### 不适合写成 Skill 的场景

| 场景 | 应如何处理 |
|------|------------|
| 一次性任务 | 直接在对话中描述需求 |
| 全局生效的规则 | 放入 AGENTS.md（alwaysApply），而非 Skill |
| 通用知识问答 | LLM 自身知识已足够，无需额外指令 |
| 纯配置文件 | 放对应工具的配置目录，非 Skill 目录 |

### 决策流程

```
是否需要约束 AI 行为或有可复用的多步骤流程？
├─ NO  → 临时对话解决 / 写为 Command，不创建 Skill
└─ YES → 创建 Skill
```

---

## 八、调用方式

**OpenCode 中**，LLM 通过内置的 `skill()` 工具加载 skill：

| 方式 | 触发机制 | OpenCode 内部动作 |
|------|----------|------------------|
| **隐式调用** | LLM 自动判别任务需要某个 skill | 调 `skill({ name: "x" })` 加载 SKILL.md 正文到上下文 |
| **显式调用** | 用户在指令中点名 skill（"用 q-a 整理"） | LLM 同样调 `skill({ name: "q-a" })` |

**与 `/command` 的区别**：`/command` 是另一套机制——用户在 TUI 输入 `/opsx:explore`，OpenCode 直接找到 `commands/opsx/explore.md` 加载执行，**不经过 LLM 匹配**。skill 注入的是「AI 如何做」，command 注入的是「执行什么命令」。

启动时，所有 skill 的 `name + description` 都会被列在 `<available_skills>` 块注入系统提示词，LLM 据此判断何时调用。

---

## 九、集中管理模式

当多个仓库需要共享同一组 skill 时，采用「全局实体目录 + 项目按需例外」模式（2026-08-05 起全局 skills 由软链接改为实体目录）：

```
~/.config/opencode/
├── skills/         ← 用户级 skill 的唯一存放处（实体目录，所有项目共享）
├── agents/         ← 子代理定义
├── plugins/        ← 本地插件
└── templates/      ← 记忆/跟踪文档模板
```

**优势**：
- **去重**：同一 skill 只维护一份，不再在各仓库各自维护拷贝
- **版本控制**：全局 skill 变更随全局配置仓 git 追溯
- **一致性**：所有项目直接加载同一份 `~/.config/opencode/skills/`，无需软链接同步

**例外与边界**：
- `openspec-*` skill 不入全局，由各项目 `openspec update` 生成到项目 `.opencode/skills/` + `.opencode/command/opsx-*.md`，随项目 Git 归档
- 全局 `commands/` 已于 2026-11-26 移除；需要斜杠命令时放在项目 `.opencode/command/` 或按 skill 执行
- **不适合集中的**：`tracking/`（任务状态与项目事实，例外根含 `memory/`）与具体仓库代码强耦合，遵循「文档跟代码走」原则，留在各仓库的 `.opencode/`（或迁入全局工作区记忆根，按工作区文档 README 记忆层为准）

---

## 十、参考文档

- [OpenCode Agent Skills](https://opencode.ai/docs/skills/) — 官方文档：文件放置、发现机制、frontmatter 规范、命名规则、权限配置、加载排障
- [Anthropic Skills 概念](https://mp.weixin.qq.com/s/DQKPywuHiOZN0TWzdUN95g) — 2025 年 10 月推出，奠定 Skill 的「指令 + 代码 + 资源」包模型
