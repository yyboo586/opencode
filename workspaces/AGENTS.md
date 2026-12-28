# 工作区行为规则（platform）

> 目录职责见同目录 `README.md`（唯一真相源）；本文件只写行为规则，不重复目录表。
> 全局规则见 `~/.config/opencode/AGENTS.md`；本文件是工作区级规则，仓库级规则见各仓 `AGENTS.md`。
> 位置：本文件与 `README.md` 在全局配置仓 `~/.config/opencode/workspaces/`（2026-12-14 从工作区根迁入）；由各端全局配置注入（OpenCode 经 `~/.config/opencode/opencode.jsonc` 的 `instructions`；`agy` 经 `adapters/agy/` 插件 `rules/`；2026-12-19 起原工作区根 `.opencode/opencode.json` relay 已移除）。

## 规则层级与加载

- 本文件是工作区级规则，适用于工作区内所有仓库；仓库 `AGENTS.md` 更具体，优先于本文件。
- 本文件由各端全局配置自动注入，对任意目录起会话都生效（全局范围，不只工作区）；若未见本文件内容，先核对当前端全局配置，再显式加载本文件。
- 从工作区根启动时，已加载全局 + 本文件；仓库 `AGENTS.md` 按需加载：先核对当前会话已注入规则区（如 `<user_rules>`）是否已自动加载，未加载才进仓前显式读取，已加载不重复读，不靠工具探索触发。
- 仓库 `AGENTS.md` 修改后开新会话，避免旧指令残留。
- **skill 引用边界**：skill（含 references/scripts）不引用外部仓库的文档、脚本、代码；项目 skill 只引用本仓文件；所需事实写入 skill 自身，或指向本仓 `go.mod` / 配置文件约定。具体记忆根、例外根名以工作区 README「记忆层」为准，skill 不硬编码（审计清单见 `~/.config/opencode/skills/rules-audit/references/skill-audit.md`）。

## 记忆入口

- 记忆根、索引、例外仓库的事实见 `README.md`「记忆层」；工作区记忆根 = `~/.config/opencode/workspaces/.opencode/`（2026-12-15 迁入，随全局仓 Git）。本文件只写加载顺序。
- 记忆根 `MEMORY.md` 按需读：跨仓/历史排障、记忆读写或需要活跃索引时先读 `~/.config/opencode/workspaces/.opencode/MEMORY.md`（例外根读本仓索引）；纯概念问答或单点编码可跳过。主题检索用 `memory-lint --search <关键词>`；涉及仓库时按 README 分组，Deployment 读本仓索引。
- 写 / 改 / 归档 / 移动前加载 `tracking-memory` skill（含更新已有 tracking 台账；仅授权执行任务不等于授权写记忆，需用户明确要求或先问）；分层、路由、模板以该 skill 为准。
- 工作区根无 `.opencode/`（2026-12-19 起 relay / commands / 依赖已移除，规则改由全局 `instructions` 注入）；服务仓 `.opencode/` 只保留 `memory-lint-baseline.json`、`.gitignore`、可选 `opencode.json` 与运行时产物（共享 skills 统一在 AI-SPEC，仓内不再保留 `.opencode/skills/` 副本）。记忆文件（`tracking/`、`archive/`、`MEMORY.md`；当前均无活跃 `memory/` 层）只存在于记忆根，禁止出现在服务仓 `.opencode/`。

## 写入路由

| 内容 | 放哪里 |
|------|--------|
| 代码、配置源文件、可编辑工程 | 对应仓库；不放 `z_archive/` |
| 单仓测试 | 对应仓库的测试目录 |
| 记忆（开发相关：代码 / 测试 / 开发排查 / 跨仓主题 / 参考分析决策备查） | 工作区记忆根 `~/.config/opencode/workspaces/.opencode/tracking/`（task + note 时间线；参考/分析/决策备查也用 note）与 `assets/`；按全局 `tracking-memory` skill，2026-12-16 起无 `memory/` 层；各服务 run-local runbook 在 `run-local` skill `references/` |
| 记忆（部署相关：部署包 / 现场机器台账 / 部署升级回滚 / 运行形态） | Deployment：`Deployment/.opencode/tracking/`（`fact-todo-v1` 事实+待办文档；2026-12-16 起无 `memory/`）与 `Deployment/SITE_RECORDS/` 台账；与开发内容分开记录并互链，不混写 |
| 知识库（Practice） | `~/.config/opencode/practice/` 对应领域目录（无独立记忆根；规则仓改动归 `~/.config/opencode/practice/.opencode/`） |
| 非代码长期资产 | `z_archive/` 对应子目录（packages / artifacts / backups / test-data / envs） |
| 图表产物、现场证据（含 archify 产物） | `z_archive/artifacts/<服务>/<主题>/`，每个主题一份 README（清单/SHA/再生成命令）；archify 产物用全局 `archify` skill 生成 |
| 数据库 / 应用备份 | `z_archive/backups/<应用>/`，文件名带日期 |
| 刷机 / 固件 | `z_刷机/`；不放 `Deployment/` 或 `z_archive/packages/` |
| 临时文件、脚本、日志 | `/tmp/opencode/`；不散落在工作区根或仓库根 |

## 目录边界

- `z_archive/` 只放非代码资产；需要继续编辑的工程不要放进去。
- 记忆根 `archive/`（全局仓 `workspaces/.opencode/archive/`）只放记忆文档归档；不要与根 `z_archive/` 混用。
- `z_archive/envs/` 是历史快照，脚本不保证可运行；恢复前先修路径。
- `z_archive/packages/` 只增不改；同一版本不覆盖，新增用日期/后缀区分。
- 根目录不新建 `artifacts/`、`backup/`、`local/`、`output/` 等平行目录；非主仓/资产目录统一 `z_` 前缀（`z_rb/`、`z_archive/`、`z_刷机/`）。

## 代码搜索

> `/mnt/d` 是 9p 机械盘，全树搜索会打满磁盘；本节优先于全局「工具选型」。

- 从工作区根启动时，先按全局「工作区契约」定位仓库并进入或指定路径；搜索路径只能是具体仓库/子目录，禁止 `.`、工作区根绝对路径、`..`。专用搜索/枚举工具（若有）或 `rg`/`find` 必须显式带路径。
- 仓内优先 `git grep -n '<pattern>'`；非 git 或未跟踪文件用专用搜索工具（带路径）或 `rg`（带路径+排除）；shell `grep -r` 不作为入口。
- 禁止 `rg --hidden`；禁止在工作区根跑 `rg`/`grep -r`/`find`；跨仓搜索先说明范围，无法确定仓库时逐仓 `git grep`。
- `rg`/`grep` 必须排除：`.git`、`node_modules`、`vendor`、`.venv`、`bin`、`dist`、`cache`、`logs`、`z_刷机`、`z_archive`、`local`、`cmd/replay/data`、`*.iso`、`*.img`、`*.tar*`、`*.jsonl`。
- 单次搜索 >60s 无结果先停并缩小范围。

## 本地运行（AI 执行）

- 起服务前先加载 `run-local` skill，按服务入口指针表读 `run-local` skill `references/run-local-<repo>.md`（唯一 runbook：入口/依赖/端口/成功判据/已知坑）；不存在时先问，不裸跑。
- 按 runbook 入口执行；已 Docker 化的仓用 `bash scripts/run-local.sh`，不退回 `go run`/裸二进制常驻。
- 依赖环境用 `run-local` skill 起停，不另写编排。
- 运行产物落 runbook 指定的仓外目录；未写明时先问，不落仓库根。
- 启动后按「成功判据」实测，再回报入口命令与验证结果。
- 每次测试/联调完默认清理业务服务容器与进程，保留基础依赖容器运行；仅用户明确要求「停环境」时才执行 run-local `down.sh`。

## 工程约束

> 工作区级约束；服务仓的启动顺序、DDL、超时细节见各仓 AGENTS 与 runbook，仓库级更具体、优先。

### 共享 AI skill（AI-SPEC 唯一源）

- 共享 skills 唯一源在 `<工作区根>/z_rb/AI-SPEC/skills/`（openspec / git-commit / git-hotfix / git-release / anti-fake-test / rust / disk-usage / grill-me）；全局 `opencode.jsonc` 的 `skills` 指向该根目录；本机接入、验证与升级步骤见 `z_rb/AI-SPEC/README.md`。
- 业务仓禁止保留 `.opencode/skills/` 副本与 `opsx-*` 命令；禁止运行 `openspec update` 及不带 `--tools none` 的 `openspec init`（OpenSpec 2.x 会重新生成全局 `~/.agents/skills/` 副本）；新仓只需 `openspec init --tools none`。
- 全局 `tdd-workflow`（原 `tdd`，含 references）仍由 `~/.config/opencode/skills/tdd-workflow/` 提供，不在 AI-SPEC。
- 本机未接入（全局 `opencode.jsonc` 的 `skills` 缺少 AI-SPEC 路径，或会话 skill 列表无 `openspec`）时，先按 AI-SPEC README 的 WSL 步骤接入。

### 配置单源

**定义**：一个值只有一个权威来源；其他位置都是派生或渲染结果，不允许手改。

- 配置项、版本号、超时常量、DDL、字符集/排序规则，各自只能有一个真相源。
- 派生配置由渲染生成，不把生成物再手改。
- 文档写明"唯一真源在哪"；部署包不能藏第二份默认值。
- 环境差异用显式变量或渲染表达，不靠"本地改一份"。
- 改配置走同一入口，改完校验渲染结果。
- 自检：同一个 key 全仓 grep 是否多处定义？改一个值要改几个地方（>1 就是双源）？
