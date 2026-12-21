# 工作区行为规则（platform）

> 目录职责见同目录 `README.md`（唯一真相源）；本文件只写行为规则，不重复目录表。
> 全局规则见 `~/.config/opencode/AGENTS.md`；本文件是工作区级规则，仓库级规则见各仓 `AGENTS.md`。
> 位置：本文件与 `README.md` 在全局配置仓 `~/.config/opencode/workspaces/`（2026-12-14 从工作区根迁入）；由各端全局配置注入（OpenCode 经 `~/.config/opencode/opencode.jsonc` 的 `instructions`；`agy` 经 `adapters/agy/` 插件 `rules/`；2026-12-19 起原工作区根 `.opencode/opencode.json` relay 已移除）。

## 规则层级与加载

- 本文件是工作区级规则，适用于工作区内所有仓库；仓库 `AGENTS.md` 更具体，优先于本文件。
- 本文件由各端全局配置自动注入，对任意目录起会话都生效（全局范围，不只工作区）；若未见本文件内容，先核对当前端全局配置，再显式加载本文件。
- 从工作区根启动时，已加载全局 + 本文件；仓库 `AGENTS.md` 按需加载：先核对当前会话已注入规则区（如 `<user_rules>`）是否已自动加载，未加载才进仓前显式读取，已加载不重复读，不靠工具探索触发。
- 仓库 `AGENTS.md` 修改后开新会话，避免旧指令残留。
- **已知 skill 副本例外**：`rbEdgeServer/.opencode/skills/tdd/SKILL.md`、`rbiotserver/.opencode/skills/tdd/SKILL.md` 仍为旧版英文 Go Testing Patterns（暂不修改）；在这两个仓使用 TDD 时以全局 `tdd` skill 为准，仓库 `AGENTS.md` 的「`tdd` skill 第 6 条」引用按全局版理解（2026-12-16 规则体检登记）。
- **已知 skill 副本例外（rbiotserver git-commit）**：`rbiotserver/.opencode/skills/git-commit/SKILL.md` 保留本仓“commit 内自动升版（subject 带 `（v<版本>）`，必要时 patch+1 并改版本文件）”特化（长期策略）；该仓 commit 以本仓副本为准，其它仓以全局 `git-commit` skill 为准（2026-12-16 规则体检登记）。
- **skill 引用边界**：skill（含 references/scripts）不引用外部仓库的文档、脚本、代码；项目 skill 只引用本仓文件；所需事实写入 skill 自身，或指向本仓 `go.mod` / 配置文件约定。具体记忆根、例外根名以工作区 README「记忆层」为准，skill 不硬编码（审计清单见 `~/.config/opencode/skills/rules-audit/references/skill-audit.md`）。

## 记忆入口

- 记忆根、索引、例外仓库的事实见 `README.md`「记忆层」；工作区记忆根 = `~/.config/opencode/workspaces/.opencode/`（2026-12-15 迁入，随全局仓 Git）。本文件只写加载顺序。
- 记忆根 `MEMORY.md` 按需读：跨仓/历史排障、记忆读写或需要活跃索引时先读 `~/.config/opencode/workspaces/.opencode/MEMORY.md`（例外根读本仓索引）；纯概念问答或单点编码可跳过。主题检索用 `memory-lint --search <关键词>`；涉及仓库时按 README 分组，Deployment/Practice 读本仓索引。
- 写 / 改 / 归档 / 移动前加载 `tracking-memory` skill（含更新已有 tracking 台账；仅授权执行任务不等于授权写记忆，需用户明确要求或先问）；分层、路由、模板以该 skill 为准。
- 工作区根无 `.opencode/`（2026-12-19 起 relay / commands / 依赖已移除，规则改由全局 `instructions` 注入）；服务仓 `.opencode/` 只保留 `skills/`、`commands/`、`memory-lint-baseline.json`、`.gitignore`、可选 `opencode.json` 与运行时产物。记忆文件（`tracking/`、`archive/`、`MEMORY.md`；仍保留 memory 的例外根另含 `memory/`）只存在于记忆根，禁止出现在服务仓 `.opencode/`。

## 写入路由

| 内容 | 放哪里 |
|------|--------|
| 代码、配置源文件、可编辑工程 | 对应仓库；不放 `z_archive/` |
| 跨服务黑盒测试 | `z_pytest/<服务>/` |
| 单仓测试 | 对应仓库的测试目录 |
| 记忆（任务 / 主题 / 参考） | 按全局 `tracking-memory` skill：工作区只保留 `tracking/`（task + note 时间线；参考/分析/决策备查也用 note）与 `assets/`，2026-12-16 起无 `memory/` 层；各服务 run-local runbook 在 `run-local` skill `references/`；部署域 `Deployment/.opencode/` 与未迁仓例外 `Practice/.opencode/` 均用 `tracking/` 的 `fact-todo-v1` 事实+待办文档（2026-12-16 起无 `memory/`） |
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
- 根目录不新建 `artifacts/`、`backup/`、`local/`、`output/` 等平行目录；非主仓/资产目录统一 `z_` 前缀（`z_rb/`、`z_archive/`、`z_pytest/`、`z_刷机/`）。

## 代码搜索

> `/mnt/d` 是 9p 机械盘，全树搜索会打满磁盘；本节优先于全局「工具选型」。

- 从工作区根启动时，先按全局「跨仓库引用约定」定位仓库并进入或指定路径；搜索路径只能是具体仓库/子目录，禁止 `.`、工作区根绝对路径、`..`。专用搜索/枚举工具（若有）或 `rg`/`find` 必须显式带路径。
- 仓内优先 `git grep -n '<pattern>'`；非 git 或未跟踪文件用专用搜索工具（带路径）或 `rg`（带路径+排除）；shell `grep -r` 不作为入口。
- 禁止 `rg --hidden`；禁止在工作区根跑 `rg`/`grep -r`/`find`；跨仓搜索先说明范围，无法确定仓库时逐仓 `git grep`。
- `rg`/`grep` 必须排除：`.git`、`node_modules`、`vendor`、`.venv`、`bin`、`dist`、`cache`、`logs`、`z_刷机`、`z_archive`、`local`、`cmd/replay/data`、`*.iso`、`*.img`、`*.tar*`、`*.jsonl`。
- 单次搜索 >60s 无结果先停并缩小范围；单次命令时限不替代全局「工具预算」。

## 本地运行（AI 执行）

- 起服务前先加载 `run-local` skill，按服务入口指针表读 `run-local` skill `references/run-local-<repo>.md`（唯一 runbook：入口/依赖/端口/成功判据/已知坑）；不存在时先问，不裸跑。
- 按 runbook 入口执行；已 Docker 化的仓用 `bash scripts/run-local.sh`，不退回 `go run`/裸二进制常驻。
- 依赖环境用 `run-local` skill 起停，不另写编排。
- 运行产物落 runbook 指定的仓外目录；未写明时先问，不落仓库根。
- 启动后按「成功判据」实测，再回报入口命令与验证结果。
- 每次测试/联调完默认清理业务服务容器与进程，保留基础依赖容器运行；仅用户明确要求「停环境」时才执行 run-local `down.sh`。

## 工程约束

> 工作区级约束；服务仓的启动顺序、DDL、超时细节见各仓 AGENTS 与 runbook，仓库级更具体、优先。

### 配置单源

**定义**：一个值只有一个权威来源；其他位置都是派生或渲染结果，不允许手改。

- 配置项、版本号、超时常量、DDL、字符集/排序规则，各自只能有一个真相源。
- 派生配置由渲染生成，不把生成物再手改。
- 文档写明"唯一真源在哪"；部署包不能藏第二份默认值。
- 环境差异用显式变量或渲染表达，不靠"本地改一份"。
- 改配置走同一入口，改完校验渲染结果。
- 自检：同一个 key 全仓 grep 是否多处定义？改一个值要改几个地方（>1 就是双源）？

### 启动 fail-fast

**定义**：关键依赖缺失、非法、结构不匹配时，启动必须失败；不允许带病运行、静默降级、读缓存兜底。

- 必填配置缺失或非法 → 返回 error，`main` 退出，错误写清缺什么、怎么修。
- 不在启动路径做重活（大表 DDL、全量迁移）；DDL 与启动解耦，单步独立预算。
- 结构不匹配只读预检查 + fail-fast，不自动 ALTER；错误内联可执行的手工 SQL。
- 不允许"Nacos 不可用就读本地 cache/明文配置"的兜底。
- 健康检查要探真实依赖，固定返回 pong 不算。
- 自检：删一个必填配置，服务是否起不来且报错可操作？启动路径有没有全表扫描、建索引、数据迁移？

### 数据库时间约定

- **时间列一律 `BIGINT` epoch ms（UTC 毫秒）**，禁止 `timestamptz` / `timestamp` / `DATETIME` 列。
- **禁止 SQL 侧时间函数**：`now()` / `current_date` / `current_timestamp` / `date_trunc` / `to_timestamp`。时间在应用侧计算后以 int64 入参。
- 例外：一次性迁移脚本读取历史 DATETIME 列时，必须显式锁定会话时区（如 `SET SESSION time_zone='+00:00'`）并在脚本内注明。

## 仓库搬迁 checklist

移动/重命名仓库后，同一次操作内更新：

1. `README.md` 仓库表。
2. 工作区记忆根 `MEMORY.md`（全局仓 `workspaces/.opencode/MEMORY.md`）对应分组（Deployment/Practice 例外读本仓）。
3. 各仓 `go.mod` 的 `replace` 相对路径（含 `rbIotDataserver/cmd/verify` 这类深层子模块）。
4. 启动/构建脚本里的相对路径（`../<repo>`、`/mnt/d/platform/<repo>`）。
5. 跨仓文档里的绝对路径（`Practice/`、`Deployment/.opencode/`）；历史归档不改。

## 验证与归档

- 搬完先 `ls <新路径>`，再跑受影响模块的 `go list`/`go build`；现行文档不应再有旧路径（历史归档除外）。
- 记忆改动后按 `tracking-memory` skill 跑 `memory-lint`（工作区根 + Deployment/Practice 各一次）。
- 根 `z_archive/` 的保留策略以 `README.md` 为准；归档不删除，清理按全局 `AGENTS.md` 操作红线（含 `/tmp` 余量检查）。
