# opencode 全局配置目录

> **文档分工**：本文件存放**全局配置事实**（全局配置目录、工作区根探测、全局资源布局）；`AGENTS.md` 只存放 **AI 行为约束**。约束归 AGENTS.md，事实归 README.md。
> 修改全局配置目录结构后，先同步本文件；工作区目录/记忆层事实以工作区文档 `workspaces/README.md` 为准。

## 目录职责

| 条目 | 职责 | 版本管理 |
|------|------|---------|
| `AGENTS.md` | AI 行为约束（跨项目通用规则，所有项目生效） | git |
| `skills/memory/` | 记忆协同机制 skill（不再常驻注入；AGENTS.md §1 触发，读写记忆前加载；具体事实见工作区文档 README） | git |
| `README.md` | 全局配置事实说明（本文件，目录结构唯一真相源） | git |
| `workspaces/` | 工作区文档（当前工作区：`README.md` 事实 + `AGENTS.md` 规则 + `.opencode/` 记忆根；由工作区根 relay 注入；多工作区再加子目录） | git |
| `agents/` | 子代理定义（`reviewer-a` / `reviewer-b`：只读审核者；默认模型与权限；实际模型由 `subagent-orchestration` 选择） | git |
| `bin/` | 本地可执行工具（`memory-lint`、`opencode-db`） | 本地（构建产物，`.gitignore` 排除） |
| `docs/` | 机制/设计文档（`document-collaboration.md`；历史文档在 `docs/archive/`） | git |
| `lib/` | 共享 Python 库（`opencode_db.py`） | git |
| `skills/` | 用户级技能（实体目录，所有项目共享；**openspec 系列除外**，见下） | git |
| `plugins/` | 本地插件（`memory-guard`：记忆写入校验 / 回滚） | git |
| `templates/memory/` | 记忆文档模板（`task-v2` / `topic-note-v1` / `topic-v1` / `qa-v1` / `howto-v1`；存量 `task-v1` / `knowledge-v2`），只作骨架参考；`memory-lint` 不校验模板，`--stats` 仅统计缺章节 | git |
| `tsconfig.json` | 编辑器类型检查（插件 .ts 用；依赖 devDependencies 的 `@types/node`、`@types/bun`，`npm i` 维护） | git |
| `opencode.jsonc` / `node_modules/` | opencode 运行时配置与依赖 | 本地 |

> 2026-08-05 起 skills 为实体目录（由原软链接改为实体），所有项目共用一份；项目级副本/例外见各工作区文档。
> 2026-11-26 全局 `commands/` 已移除；需要 slash 命令时在项目 `.opencode/command/` 或按 skill 执行。
>
> 2026-08-14 起 **openspec 系列除外**：openspec skills 不入全局；openspec 命令由各项目按需自装（`openspec update` 生成到项目 `.opencode/skills/` + `.opencode/command/opsx-*.md`，随 Git 归档）。
> 2026-11-26 移除 `memory-sync` / `system-prompt-logger` / `tool-stats`；插件归档到 `/tmp/opencode/plugins-20261126/`，日志/统计数据归档到 `/tmp/opencode/archive/`；`memory-guard` 保留。

## 工作区结构

### 工作区根（代码与资产）

工作区根按以下顺序探测，取首个存在的：

1. 环境变量 `OPENCODE_WORKSPACE`（若设置且目录存在）
2. 当前目录若不是 git 仓且包含 `.opencode/opencode.json`（relay），用当前目录
3. Linux 原生：`~/platform/`
4. WSL：`/mnt/d/platform/`

其它机器的路径不同时，设置 `OPENCODE_WORKSPACE` 指向工作区根，不改本文件。

### 工作区文档（git）

工作区文档与代码目录分离，放在本仓 `workspaces/`：

| 文件 | 内容 |
|------|------|
| `workspaces/README.md` | 目录职责、`.opencode` 记忆层、例外仓库、工具位置（事实唯一真相源） |
| `workspaces/AGENTS.md` | 工作区行为规则（本机根、目录边界、搜索排除、本地运行、工程约束） |
| `workspaces/.opencode/` | 工作区记忆根（`MEMORY.md` / `TOPICS.md` / `memory/` / `tracking/` / `archive/` / `assets/`；随本仓 Git） |

注入方式：工作区根的 relay `<工作区根>/.opencode/opencode.json` 用 `instructions` 指向工作区文档 `AGENTS.md`。relay 是机器本地的 bootstrap，不入库：

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "instructions": ["~/.config/opencode/workspaces/AGENTS.md"]
}
```

- 新机器：clone 本仓后在工作区根 `.opencode/` 放上述 relay，再起会话验证（`opencode debug config` 能看到 relay 与 `instructions`）。
- relay 丢失 / 路径写错时 opencode 会静默跳过，工作区规则不生效；未见工作区规则即按此自查。
- 记忆层在本仓 `workspaces/.opencode/`（随本仓 Git）；工作区根 `.opencode/` 只保留 relay、`commands/` 与依赖。

## 工作区事实

工作区目录、`.opencode` 记忆层、迁移状态、例外仓库、Git 透明规则与记忆工具位置见工作区文档 `workspaces/README.md` 的「记忆层」；行为规则见 `workspaces/AGENTS.md`。本文件只维护全局配置目录、工作区根探测与工作区文档位置。
