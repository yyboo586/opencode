# opencode 全局配置目录

> **文档分工**：本文件存放**全局配置事实**（全局配置目录、工作区根探测、全局资源布局）；`AGENTS.md` 只存放 **AI 行为约束**。约束归 AGENTS.md，事实归 README.md。
> 修改全局配置目录结构后，先同步本文件；工作区目录/记忆层事实以工作区文档 `workspaces/README.md` 为准。

## 目录职责

| 条目 | 职责 | 版本管理 |
|------|------|---------|
| `AGENTS.md` | AI 行为约束（跨项目通用规则，所有项目生效） | git |
| `skills/tracking-memory/` | 记忆协同机制 skill（原 `memory`，2026-12-19 改名避开 `agy` 内置 `/memory`；AGENTS.md §1 触发，读写记忆前加载；具体事实见工作区文档 README） | git |
| `README.md` | 全局配置事实说明（本文件，目录结构唯一真相源） | git |
| `workspaces/` | 工作区文档（当前工作区：`README.md` 事实 + `AGENTS.md` 规则 + `.opencode/` 记忆根；由各端全局配置注入；多工作区再加子目录） | git |
| `practice/` | 个人知识库（Go / 数据库 / Redis / Docker / 系统设计 / AI 协作 / wiki）与 `workbench` 工具；`practice/.opencode/` 为规则仓（全局配置仓）改动记忆根（2026-12-24 起，原 `docs/` 内容迁入） | git |
| `adapters/agy/` | Antigravity CLI（`agy`）薄适配层（`skills.json`、本地插件 `plugin/`、`install.sh`；软链映射到 `~/.gemini/config/`） | git |
| `agents/` | 子代理定义（`reviewer-a` / `reviewer-b`：只读审核者；权限；模型由 `subagent-orchestration` 选择） | git |
| `bin/` | 本地可执行工具（`memory-lint`、`opencode-db`） | 本地（构建产物，`.gitignore` 排除） |
| `lib/` | 共享 Python 库（`opencode_db.py`） | git |
| `skills/` | 用户级技能（实体目录，所有项目共享；共享 skills 唯一源在工作区 `z_rb/AI-SPEC/skills/`，见下；`tdd-workflow` 等全局 skill 仍在本目录） | git |
| `plugins/` | 本地插件（`memory-guard`：记忆写入校验；`output-budget`：工具输出裁剪与大 Markdown 目录化） | git |
| `templates/tracking/` | 跟踪/记忆文档模板（`note-v1` / `feature-v1` / `fact-todo-v1`），只作骨架参考；旧模板已归档、不再推荐；`memory-lint` 不校验模板，`--stats` 仅统计缺章节 | git |
| `tsconfig.json` | 编辑器类型检查（插件 .ts 用；依赖 devDependencies 的 `@types/node`、`@types/bun`，`npm i` 维护） | git |
| `opencode.jsonc` / `node_modules/` | opencode 运行时配置与依赖 | 本地 |

> 2026-08-05 起 skills 为实体目录（由原软链接改为实体），所有项目共用一份；项目级副本/例外见各工作区文档。
> 2026-11-26 全局 `commands/` 已移除；需要 slash 命令时在项目 `.opencode/command/` 或按 skill 执行。
>
> 2026-12-28 起 **共享 skill 唯一源在 AI-SPEC**：`openspec` / `openspec-*`（OpenSpec 2.4.2，13 个）、`git-commit`、`git-hotfix`、`git-release`、`anti-fake-test`、`rust`（tdt）、`disk-usage`、`grill-me` 存于工作区 `z_rb/AI-SPEC/skills/`，由全局 `opencode.jsonc` 的 `skills` 数组按本机绝对路径发现；全局 `tdd` 改名 `tdd-workflow` 保留在 `skills/tdd-workflow/`；各业务仓不保留 `.opencode/skills/` 副本与 `opsx-*` 命令，禁止 `openspec update` / 非 `--tools none` 的 `openspec init`（会重新生成 `~/.agents/skills/` 或项目副本）。接入与升级见 `z_rb/AI-SPEC/README.md`。
> 2026-11-26 移除 `memory-sync` / `system-prompt-logger` / `tool-stats`；插件归档到 `/tmp/opencode/plugins-20261126/`，日志/统计数据归档到 `/tmp/opencode/archive/`；`memory-guard` 保留。
> 2026-12-23 起原工作区独立仓 `Practice/` 的整体内容迁入本仓 `practice/`（只保留这一份；工作区根不再有 `Practice/`），根目录 `README.md` / `AGENTS.md` 等补入 `practice/` 并在其内部维护。
> 2026-12-24 起原 `docs/` 内容迁入 `practice/.opencode/`（规则仓记忆根），不再单独保留 `docs/`。

## 工作区结构

### 工作区根（代码与资产）

工作区根按以下顺序探测，取首个存在的：

1. 环境变量 `OPENCODE_WORKSPACE`（若设置且目录存在）
2. Linux 原生：`~/platform/`
3. WSL：`/mnt/d/platform/`

> 2026-12-19 起工作区根 `.opencode/` 已移除（原 relay `opencode.json`、`commands/`、依赖归档到 `/tmp/opencode/`），不再按 `.opencode/opencode.json` 探测工作区根。

其它机器的路径不同时，设置 `OPENCODE_WORKSPACE` 指向工作区根，不改本文件。

### 工作区文档（git）

工作区文档与代码目录分离，放在本仓 `workspaces/`：

| 文件 | 内容 |
|------|------|
| `workspaces/README.md` | 目录职责、`.opencode` 记忆层、例外仓库、工具位置（事实唯一真相源） |
| `workspaces/AGENTS.md` | 工作区行为规则（本机根、目录边界、搜索排除、本地运行、工程约束） |
| `workspaces/.opencode/` | 工作区记忆根（`MEMORY.md` / `tracking/` / `archive/` / `assets/`；2026-12-16 起无 `memory/`；随本仓 Git） |

注入方式（2026-12-19 起）：全局配置 `~/.config/opencode/opencode.jsonc` 的 `instructions` 指向工作区文档 `AGENTS.md`（`~/` 从 home 解析；`instructions` 与自动加载的全局 `AGENTS.md` 合并生效）：

```jsonc
"instructions": ["~/.config/opencode/workspaces/AGENTS.md"]
```

- 原工作区根 relay `<工作区根>/.opencode/opencode.json` 已移除；全局 `instructions` 对所有项目生效（不只工作区），单机单工作区可接受，多工作区时再拆分。
- 新机器：clone 本仓即可（`opencode.jsonc` 不随本仓 Git，需按本文件补 `instructions` 字段，或从本机复制）；`opencode debug config` 能看到 `instructions`。
- 路径写错时 opencode 会静默跳过，工作区规则不生效；未见工作区规则即按此自查。改 `opencode.jsonc` 后热重载生效。
- **Antigravity CLI（`agy`）**：运行 `bash ~/.config/opencode/adapters/agy/install.sh` 建立 `~/.gemini/config/` 软链，由本地插件 `opencode-compat` 的 `rules/` 分别常驻注入全局 `AGENTS.md` 与工作区 `workspaces/AGENTS.md`。
- 记忆层在本仓 `workspaces/.opencode/`（随本仓 Git）；工作区根已无 `.opencode/`（2026-12-19 移除，opsx 命令已下沉到各仓库）。

## 工作区事实

工作区目录、`.opencode` 记忆层、迁移状态、例外仓库、Git 透明规则与记忆工具位置见工作区文档 `workspaces/README.md` 的「记忆层」；行为规则见 `workspaces/AGENTS.md`。本文件只维护全局配置目录、工作区根探测与工作区文档位置。
