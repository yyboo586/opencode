# opencode 全局配置目录

> **文档分工**：本文件存放**事实**（目录职责、工作区结构、资源布局）；`AGENTS.md` 只存放 **AI 行为约束**。约束归 AGENTS.md，事实归 README.md。
> 修改目录结构后，先同步本文件。

## 目录职责

| 条目 | 职责 | 版本管理 |
|------|------|---------|
| `AGENTS.md` | AI 行为约束（跨项目通用规则，所有项目生效） | git |
| `skills/memory/` | 记忆协同机制 skill（不再常驻注入；AGENTS.md §1 触发，读写记忆前加载） | git |
| `README.md` | 事实说明（本文件，目录结构唯一真相源） | git |
| `agents/` | 子代理定义（`reviewer-a` / `reviewer-b`：只读审核者，固定模型与权限） | git |
| `bin/` | 本地可执行工具（`memory-lint`、`opencode-db`） | 本地（构建产物，`.gitignore` 排除） |
| `docs/` | 机制/设计文档（`tool-audit.md`、`document-collaboration.md`、`coding-values.md`；历史文档在 `docs/archive/`） | git |
| `lib/` | 共享 Python 库（`opencode_db.py`） | git |
| `skills/` | 用户级技能（实体目录，所有项目共享；**openspec 系列除外**，见下） | git |
| `commands/` | 用户级命令（实体目录，所有项目共享；**openspec 系列除外**，见下） | git |
| `plugins/` | 本地插件（memory-sync / memory-guard / system-prompt-logger / tool-stats，单文件双兼容 v1/v2；支撑目录：`tool-stats/`（报表 + 文档 + 历史脚本）） | git |
| `templates/memory/` | 记忆文档模板（`task-v2` / `topic-note-v1` / `topic-v1` / `qa-v1` / `howto-v1`；存量 `task-v1` / `knowledge-v1` / `knowledge-v2`），lint 按文档声明的版本校验必备章节 | git |
| `tsconfig.json` | 编辑器类型检查（插件 .ts 用；依赖 devDependencies 的 `@types/node`、`@types/bun`，`npm i` 维护） | git |
| `opencode.jsonc` / `node_modules/` | opencode 运行时配置与依赖（原 plugins 数组项已本地化为 `plugins/system-prompt-logger.ts`） | 本地 |

> 2026-08-05 起 skills/commands 为实体目录（由原软链接改为实体），所有项目共用一份；**例外**：`git-commit` 在 6 个存量仓仍保留项目级副本（`log` / `visualdevice` / `rbEdgeServer` / `rbiotserver` / `tsl` / `rb-mqtt-server-page`），改动全局后须同步这 6 份，避免规则漂移。
>
> 2026-08-14 起 **openspec 系列除外**：openspec skills/commands 不入全局，由各项目按需自装（`openspec update` 生成到项目 `.opencode/skills/` + `.opencode/command/opsx-*.md`，随 Git 归档）。

## 工作区结构

工作区根按环境自动适配，AI 启动时按以下顺序 `ls` 探测，取首个存在的：

- Linux 原生：`~/platform/`
- WSL：`/mnt/d/platform/`

| 仓库 | 作用 |
|------|------|
| Practice | 知识库（Go / 网络 / 数据库 / 中间件 / Docker / Nacos） |
| rbEdgeServer | 边缘网关 Go 服务 |
| rbiotserver | IoT Go 服务 |
| rblogserver | 日志 Go 服务 |
| Deployment | 固件打包工具（2026-10-24 由 Deployment + Deployment2 合并，沿用 Deployment 名称） |
| rbBypassDataClient | 旁路数据客户端 |
| ruibo_bank | 银行侧 PHP 应用 |
| tsl / visualdevice / log | 辅助项目 / 工具 |
| archive/ | 归档区（历史包 / 测试数据 / 构建产物） |

> 2026-10-24 工作区整理：`Deployment2`、`nps` 已移出工作区；历史包与测试数据集中到 `archive/`。

## 子项目 `.opencode` 目录约定

2026-11-03 起，已迁仓（`rblogserver` / `rbEdgeServer` / `rbiotserver` / `rbIotDataserver` / `rbruleserver` / `rbstorage` / `rb-mqtt-server-page` / `log`；`Deployment` 2026-11-04）的 `.opencode/` **只保存**：

| 条目 | 内容 |
|------|------|
| `MEMORY.md` | 本仓记忆索引（只列 `memory/` 条目 + 工作区 tracking 指针） |
| `TOPICS.md` | 本仓主题索引（topic → canonical 文档 / 章节） |
| `memory/` | 单仓知识 + 深度文档（knowledge / howto） |
| `memory-lint-baseline.json` | 历史欠账基线（lint 默认只拦新增错误） |

未迁仓（`Practice`）暂维持原结构（含 `tracking/`、`archive/`）。

排除项：

- `node_modules/` + `package.json` 为 opencode 运行时产物（`@opencode-ai/plugin`），保留
- `commands/` / `skills/` / `opencode.json` 为项目级 opencode 配置，不属于记忆层

## 工作区 `.opencode` 目录约定

| 条目 | 内容 |
|------|------|
| `MEMORY.md` | 统一索引（Memory + Tracking 按仓分组） |
| `TOPICS.md` | 跨仓主题索引（topic → canonical 文档 / 章节，工作区优先） |
| `tracking/` | 已迁仓的任务与探索中主题笔记（平铺；仓库归属看 frontmatter `repo`） |
| `archive/tracking/<repo>/` | 已迁仓的终态任务 / 终态笔记本体；索引在 `archive/MEMORY-ARCHIVE.md` |
| `memory/` | 跨仓事实；`memory/<repo>/` 放从 tracking 迁出的参考类文档 |
| `memory-lint-baseline.json` | 工作区根的历史欠账基线 |

### 记忆协同机制（事实）

> 行为约束见 `skills/memory/SKILL.md`；此处仅记录归属与 Git 透明事实。

| 层 | 位置 | 归属 |
|----|------|------|
| 索引 `MEMORY.md` | 项目 `.opencode/` + 工作区 `.opencode/` | 项目 / 工作区 |
| 主题索引 `TOPICS.md` | 项目 `.opencode/` + 工作区 `.opencode/` | 项目 / 工作区 |
| 记忆 `memory/` | 项目 `.opencode/`（单仓）+ 工作区 `.opencode/`（跨仓 / 迁出参考） | 项目 / 工作区 |
| 任务 / 主题笔记 `tracking/` | 工作区 `.opencode/tracking/`（平铺） | 工作区（任务 + 探索中笔记） |
| 归档 `archive/` | 工作区 `.opencode/archive/tracking/<repo>/` | 工作区（终态条目 + 文档本体） |

- 工作区 `MEMORY.md` 的 `## 仓库记忆入口` 是项目记忆发现层：只列各仓 `MEMORY.md` 链接与范围；cwd 在工作区根且任务涉及仓库时，按入口加载目标仓 `MEMORY.md` + `TOPICS.md`。
- 项目记忆**永不进入全局仓库**

- **Git 透明（默认）**：记忆文件/目录一律由 `.opencode/.gitignore` 排除，不入 git。已迁仓忽略：`MEMORY.md`、`TOPICS.md`、`memory/`、`memory-lint-baseline.json`；工作区忽略：`MEMORY.md`、`TOPICS.md`、`tracking/`、`archive/`、`memory/`、`memory-lint-baseline.json`
- **Practice 是存储策略不是例外**：`storage=git`，记忆层随 Git 归档（2026-08-18 起）；其余仓库维持透明
