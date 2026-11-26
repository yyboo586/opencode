# opencode 全局配置目录

> **文档分工**：本文件存放**全局配置事实**（全局配置目录、工作区根探测、全局资源布局）；`AGENTS.md` 只存放 **AI 行为约束**。约束归 AGENTS.md，事实归 README.md。
> 修改全局配置目录结构后，先同步本文件；工作区目录/记忆层事实以 `<工作区根>/README.md` 为准。

## 目录职责

| 条目 | 职责 | 版本管理 |
|------|------|---------|
| `AGENTS.md` | AI 行为约束（跨项目通用规则，所有项目生效） | git |
| `skills/memory/` | 记忆协同机制 skill（不再常驻注入；AGENTS.md §1 触发，读写记忆前加载；具体事实见工作区 README） | git |
| `README.md` | 全局配置事实说明（本文件，目录结构唯一真相源） | git |
| `agents/` | 子代理定义（`reviewer-a` / `reviewer-b`：只读审核者，固定模型与权限） | git |
| `bin/` | 本地可执行工具（`memory-lint`、`opencode-db`） | 本地（构建产物，`.gitignore` 排除） |
| `docs/` | 机制/设计文档（`document-collaboration.md`；历史文档在 `docs/archive/`） | git |
| `lib/` | 共享 Python 库（`opencode_db.py`） | git |
| `skills/` | 用户级技能（实体目录，所有项目共享；**openspec 系列除外**，见下） | git |
| `plugins/` | 本地插件（`memory-guard`：记忆写入校验 / 回滚） | git |
| `templates/memory/` | 记忆文档模板（`task-v2` / `topic-note-v1` / `topic-v1` / `qa-v1` / `howto-v1`；存量 `task-v1` / `knowledge-v2`），只作骨架参考；`memory-lint` 不校验模板，`--stats` 仅统计缺章节 | git |
| `tsconfig.json` | 编辑器类型检查（插件 .ts 用；依赖 devDependencies 的 `@types/node`、`@types/bun`，`npm i` 维护） | git |
| `opencode.jsonc` / `node_modules/` | opencode 运行时配置与依赖 | 本地 |

> 2026-08-05 起 skills 为实体目录（由原软链接改为实体），所有项目共用一份；项目级副本/例外见各工作区 README。
> 2026-11-26 全局 `commands/` 已移除；需要 slash 命令时在项目 `.opencode/command/` 或按 skill 执行。
>
> 2026-08-14 起 **openspec 系列除外**：openspec skills 不入全局；openspec 命令由各项目按需自装（`openspec update` 生成到项目 `.opencode/skills/` + `.opencode/command/opsx-*.md`，随 Git 归档）。
> 2026-11-26 移除 `memory-sync` / `system-prompt-logger` / `tool-stats`；插件归档到 `/tmp/opencode/plugins-20261126/`，日志/统计数据归档到 `/tmp/opencode/archive/`；`memory-guard` 保留。

## 工作区结构

工作区根按以下顺序探测，取首个存在的：

1. 环境变量 `OPENCODE_WORKSPACE`（若设置且目录存在）
2. 当前目录若不是 git 仓且包含 `.opencode/MEMORY.md`，用当前目录
3. Linux 原生：`~/platform/`
4. WSL：`/mnt/d/platform/`

其它机器的路径不同时，设置 `OPENCODE_WORKSPACE` 指向工作区根，不改本文件。

工作区目录职责的唯一真相源：`<工作区根>/README.md`。AI 进入工作区后先读该文件；本文件不再维护逐目录表，避免双源。工作区行为规则见 `<工作区根>/AGENTS.md`。

## 工作区事实

工作区目录、`.opencode` 记忆层、迁移状态、例外仓库、Git 透明规则与记忆工具位置见 `<工作区根>/README.md` 的「记忆层」；行为规则见 `<工作区根>/AGENTS.md`。本文件只维护全局配置目录与工作区根探测。
