# platform 工作区

> 本文件是工作区目录职责的**唯一真相源**（2026-11-24 建立）。
> 行为规则（新内容往哪写）见同目录 `AGENTS.md`；全局 `~/.config/opencode/README.md` 关于工作区只保留工作区根探测与指向本文件的指针（全局配置目录事实仍在该文件）。
> 位置：本文件与 `AGENTS.md` 在全局配置仓 `~/.config/opencode/workspaces/`（2026-12-14 从工作区根迁入），随全局仓 Git 同步；记忆层在同目录 `.opencode/`（2026-12-15 迁入），工作区根只保留代码与非代码资产（2026-12-19 起 `.opencode/` 已移除，规则改由全局 `opencode.jsonc` 的 `instructions` 注入）。

## 工作区根

- WSL：`/mnt/d/platform`
- Linux 原生：`~/platform`
- 工作区文档（本文件 + `AGENTS.md`）：`~/.config/opencode/workspaces/`（全局仓）

## 代码仓库

| 目录 | 职责 | 备注 |
|------|------|------|
| `Deployment/` | 部署包与现场交付（物联网服务器 / 边缘服务器安装包、配置、脚本、现场记录）及 Nacos 升级验证工程（`Nacos/`） | 固件制作 / 刷机工具已移到 `z_刷机/` |
| `rbEdgeServer/` | 边缘网关 Go 服务 | |
| `rbiotserver/` | IoT Go 服务 | |
| `rblogserver/` | 日志 / 链路 Go 服务 | |
| `rbruleserver/` | 规则引擎 Go 服务 | |
| `rbIotDataserver/` | IoT 数据服务（gRPC、openGauss） | |
| `ruibo_bank/` | 银行侧 PHP 应用 | |
| `z_rb/` | 共享库 / 辅助仓分组（`z_` 前缀使非主仓排序靠后） | 见下表 |

> 2026-12-23 起知识库 `Practice` 迁入全局配置仓 `~/.config/opencode/practice/`（只保留这一份），工作区根不再有 `Practice/`；人类导航见 `practice/README.md`，AI 规则见 `practice/AGENTS.md`，记忆层见下方「记忆层」。

### z_rb/ 下的仓库

| 目录 | 职责 |
|------|------|
| `z_rb/rb_log_go/` | 日志上报 / 落盘共享包 |
| `z_rb/rbstorage/` | 数据库访问模块（openGauss / MySQL 双方言） |
| `z_rb/tsl/` | TSL 物模型共享包 |
| `z_rb/visualdevice/` | 可视化设备模型共享包 |
| `z_rb/rbBypassDataClient/` | 旁路数据客户端 |
| `z_rb/rbDockerUpgrade/` | Docker 升级服务（DU） |
| `z_rb/rb-mqtt-server-page/` | MQTT 前端页面 |
| `z_rb/AI-SPEC/` | 共享 AI 规范与 skill 唯一源（`skills/` 下含 openspec / git-* / anti-fake-test / rust / disk-usage / grill-me，接入见其 `README.md`） |

## 非代码目录

| 目录 | 职责 | 写入边界 |
|------|------|----------|
| `z_archive/` | 工作区唯一的非代码资产库：历史包、产物证据、备份、测试数据、环境快照、归档源码 | 长期保留的非代码资产放这里；结构见下 |
| `z_刷机/` | 刷机 / 固件制作：ISO、rootfs、firmware、工具、操作手册 | 固件与刷机工具只放这里 |
| `.playwright-mcp/` | Playwright MCP 运行时日志 | 临时产物，不属于交付物 |

> 2026-12-19 起工作区根 `.opencode/`（原 relay、`commands/`、依赖）已移除，工作区规则改由全局 `~/.config/opencode/opencode.jsonc` 的 `instructions` 注入；记忆层仍在全局仓 `workspaces/.opencode/`，索引见下方「记忆层」。

## z_archive/ 结构

| 子目录 | 放什么 | 典型内容 |
|--------|--------|----------|
| `z_archive/packages/` | 历史发布包、镜像、厂商交付物 | 成都银行 1.7.1 tar、center/rbiot img、infopublic、rb-common |
| `z_archive/artifacts/` | 图表产物 + 现场证据（按服务/主题） | archify HTML、diag/field 证据 |
| `z_archive/backups/` | 数据库 / 应用备份 | workbench-daily PG dump |
| `z_archive/test-data/` | 测试数据集 | bypass-record、mongo-data |
| `z_archive/envs/` | 历史环境快照 | `local/`（已失效）、`phpstudy_pro/` |

- `z_archive/` 与记忆根 `archive/` 不同：前者放二进制 / 大文件资产，后者只放记忆文档归档。
- `z_archive/artifacts/<服务>/<主题>/` 每个主题保留一份 README（来源、SHA、再生成命令）。

## 记忆层（全局仓 `workspaces/.opencode/`）

> 本段只写事实；行为规则与同步流程见 `tracking-memory` skill（§1–§6）。目录事实供 `tracking-memory` / `session` skill 使用。
> 2026-12-15 起工作区记忆根从 `/mnt/d/platform/.opencode/` 迁入全局仓 `~/.config/opencode/workspaces/.opencode/`，随全局仓 Git；本节路径除特别说明外都相对该记忆根。
> 2026-12-16 起工作区移除 `memory/` 层：活跃文档统一为 `tracking/`（task + note 时间线，参考/分析/决策备查也用 note）与 `assets/`；各服务 `run-local` runbook 迁入全局 `run-local` skill 的 `references/`；跨仓复用的现场硬件画像（网关设备 CE18ADB08289）归工作区 `tracking/`，随全局仓 Git 跨主机携带。
> 2026-12-16 起 Deployment 与 Practice 也移除 `memory/` 层：长期事实/参考改用 `tracking/` 下 `type: note` + `template: fact-todo-v1`（`## 事实` + `## 待办`，无 status/时间线）。

### 记忆根

| 根 | 位置 | 索引 | 说明 |
|----|------|------|------|
| 工作区 | `~/.config/opencode/workspaces/.opencode/` | `MEMORY.md` | 只有 `tracking/` + `archive/` + `assets/`（无 `memory/`）；随全局仓 Git |
| 部署域例外 | `Deployment/.opencode/` | `MEMORY.md` | 保留 `tracking/`（含 `fact-todo-v1` 事实+待办专题）、`archive/`、`assets/`；2026-12-16 起无 `memory/`，随 Git 追踪 |
| 规则仓（全局配置仓） | `~/.config/opencode/practice/.opencode/` | `MEMORY.md` | 记录全局规则/skill/模板/工具/适配器改动（2026-12-24 起，原 `docs/` 迁入）；由 `memory-lint --repo ~/.config/opencode/practice` 与 `doc_gov.py` 管理 |

> 2026-12-16 起 `TOPICS.md` 主题索引退役：工作区 / Deployment / Practice 均已移除，`memory-lint` 不再校验。

### 工作区记忆根

| 条目 | 内容 |
|------|------|
| `MEMORY.md` | 统一索引（Tracking 列工作区/服务仓活跃条目；无 Memory 分组；例外根只放入口链接） |
| `tracking/` | 代码仓与跨仓域的任务 / 主题/参考/决策备查文档（平铺；仓库归属看 frontmatter `repo`）；各仓主文档 `<repo>.md` 分 `## 事实` / `## 待办` 两节，大专题保留独立 note 并由主文档链接；部署域在 `Deployment/.opencode/tracking/`（含 `fact-todo-v1` 事实+待办专题） |
| `archive/tracking/<repo>/` | 上述笔记的终态本体；索引在 `archive/MEMORY-ARCHIVE.md`；部署域归档在 Deployment 仓 |
| `assets/` | 跨仓资产（可选）；单仓资产放各仓 `.opencode/assets/`；结构同项目根 |
| `memory-lint-baseline.json` | 工作区记忆根的历史欠账基线 |
| `external-roots.json` | 跨根链接白名单（`/mnt/d/platform`、`/home/yyboo/.config/opencode/practice`），供 `memory-lint` 校验外链 |

> 2026-12-16 工作区 `memory/` 退役明细：5 篇 `run-local.md` 迁 `skills/run-local/references/run-local-<repo>.md`；参考/分析/决策备查 5 篇转 `tracking/` note；网关设备画像迁 `Deployment/.opencode/tracking/`（2026-12-17 改归工作区 `tracking/`，供 rbEdge 分析与无 Deployment 主机复用）。Practice 5 篇 `memory/`（WSL 运维 2 + Q-A 3）转 `tracking/` `fact-todo-v1`。`memory-lint --repo ~/.config/opencode/workspaces` 继续校验 `tracking/`/`archive/` 与外链。

### 工作区 `.opencode/`（非记忆）

- 2026-12-19 起工作区根 `.opencode/` 已移除（原 relay、opsx 命令、`package*.json` 与 `node_modules/` 归档到 `/tmp/opencode/`）；工作区规则改由全局 `opencode.jsonc` 的 `instructions` 注入。2026-12-28 起各业务仓的 `openspec-*` skills、`opsx-*` 命令及其他共享 skill 副本已清理，唯一源在 `z_rb/AI-SPEC/skills/`（接入见该仓 `README.md`）。
- 服务仓 `.opencode/` 只保留 `memory-lint-baseline.json`、`.gitignore`、可选 `opencode.json` 和运行时产物；`assets/` 可选（共享 skills 统一在 AI-SPEC）。记忆目录的位置与例外根见上表，规则见 `tracking-memory` skill §3。
- 已迁仓（2026-11-03；2026-11-24 项目索引与 memory 迁工作区）：`rblogserver` / `rbEdgeServer` / `rbiotserver` / `rbIotDataserver` / `rbruleserver` / `rbstorage` / `rb-mqtt-server-page` / `rb_log_go`。`rbstorage` / `rb_log_go` 在 `z_rb/` 下，`log` 为 `rb_log_go` 的旧名。
- `Deployment`（2026-11-04；2026-12-16 起 `memory/` 退役，长期事实/参考改用 `tracking/` 的 `fact-todo-v1` 事实+待办专题）与 `Practice`（知识库，位于 `~/.config/opencode/practice/`；2026-12-16 起 `memory/` 退役，长期事实/参考改用 `tracking/` 的 `fact-todo-v1`）按上表维护；服务仓、工作区、Deployment、Practice 均无 `memory/` 层。

### 记忆协同机制（事实）

> 行为约束见 `~/.config/opencode/skills/tracking-memory/SKILL.md`；此处仅记录归属与 Git 事实。

| 层 | 位置 | 归属 |
|----|------|------|
| 索引 `MEMORY.md` | 记忆根 `~/.config/opencode/workspaces/.opencode/`（服务仓唯一入口）+ `Deployment/.opencode/` + 规则仓 `practice/.opencode/` | 工作区 / 部署域 / 规则仓 |
| 记忆 `memory/` | 2026-12-16 起工作区 / Deployment / Practice 均已退役（当前无活跃 memory 根） | 机制保留给未来例外根 |
| 关联资产 `assets/` | 工作区/跨仓：记忆根 `assets/<资产名>/`；单仓：`<repo>/.opencode/assets/<资产名>/`（唯一资产根，含归档文档的截图） | 项目 |
| 任务 / 主题笔记 `tracking/` | 记忆根 `tracking/`（平铺，代码/跨仓域）+ `Deployment/.opencode/tracking/`（部署域）+ `practice/.opencode/tracking/`（规则仓） | 工作区 / Deployment / 规则仓 |
| 归档 `archive/` | 记忆根 `archive/tracking/<repo>/` + `Deployment/.opencode/archive/tracking/` + `practice/.opencode/archive/tracking/` | 工作区 / Deployment / 规则仓（终态条目 + 文档本体） |

- 工作区 `MEMORY.md` 的 `## Tracking` 只列工作区/服务仓条目，无 `## Memory` 分组；`Deployment` 与规则仓按 `## 仓库记忆入口` 列各自 `MEMORY.md` 链接（`Deployment/.opencode/MEMORY.md`、`~/.config/opencode/practice/.opencode/MEMORY.md`）。例外根活跃条目只在各自 `MEMORY.md` 维护，工作区不复制详情。
- **Git（2026-12-15 起）**：工作区记忆根随全局仓 `~/.config/opencode` Git 追踪；工作区根已无 `.opencode/`（2026-12-19 移除）。服务仓项目层、工作区、Deployment、Practice 均无记忆 `memory/` 层（2026-12-16 全部退役）。Deployment 的 `tracking/` / `archive/` / `assets/` 随 Deployment 仓追踪；Practice 知识库原暂存区已于 2026-12-25 清理归位（不设独立记忆根）。
- **Practice 是存储策略不是例外**：`storage=git`，知识库位于全局仓 `~/.config/opencode/practice/`，不再设独立记忆根（原暂存区已于 2026-12-25 清理归位）；`practice/.opencode/` 仅承载全局配置仓改动记忆；其余仓库维持透明（工作区记忆根例外，见上条）。

### 工具与例外

- `memory-lint` 单一实现：`~/.config/opencode/practice/workbench/cmd/memory-lint` → 安装到 `~/.config/opencode/bin/memory-lint`；写入门：`~/.config/opencode/plugins/memory-guard.ts`。
- 校验按记忆根跑：工作区记忆根执行 `memory-lint --repo ~/.config/opencode/workspaces`（目录包含 `.opencode`）；Deployment（`--repo /mnt/d/platform/Deployment`）跑一次；规则仓根 `practice/.opencode/` 用 `--repo ~/.config/opencode/practice` 跑一次；服务仓不单独跑。
- 治理脚本：`~/.config/opencode/skills/tracking-memory/scripts/doc_gov.py`（`check` / `archive` / `mv` / `diff-entities`；覆盖工作区、Deployment、`practice/.opencode/` 规则仓根）；可选配置 `<记忆根>/doc-gov.json`。
- 跨根链接：记忆根 `.opencode/external-roots.json` 列出允许的出仓根（当前 `/mnt/d/platform`、`/home/yyboo/.config/opencode/practice`），`memory-lint` 只放行白名单内的绝对/逃逸链接，其余仍报 `absolute_link` / `link_escape`。
- 全局 `skills/` 是实体目录、所有项目共用；共享 skills（openspec / git-commit / git-hotfix / git-release / anti-fake-test / rust / disk-usage / grill-me）唯一源在工作区 `z_rb/AI-SPEC/skills/`，由全局 `opencode.jsonc` 的 `skills` 数组引入；各业务仓不保留 `.opencode/skills/` 副本（2026-12-28 统一）；全局 `tdd` 已改名 `tdd-workflow` 保留在全局。

## 2026-11-24 调整

- `artifacts/`、`backup/` 并入 `z_archive/`：`z_archive/artifacts/`、`z_archive/backups/`。
- `z_archive/` 顶层发布包移入 `z_archive/packages/`；`local/`、`phpstudy_pro/` 移入 `z_archive/envs/`；`rbstorage/` 原归档于 `z_archive/source/`（该目录现已不存在）。
- `z_rb/` 收纳共享库与辅助仓：`rb_log_go`、`rbstorage`、`tsl`、`visualdevice`、`rbBypassDataClient`、`rbDockerUpgrade`、`rb-mqtt-server-page`。
- `刷机/`、`pytest/` 分别更名为 `z_刷机/`、`z_pytest/`（`z_pytest/` 已于 2026-12-23 归档移除）；非主仓统一 `z_` 前缀排序靠后。
- 服务仓（rbEdgeServer / rbiotserver / rblogserver / rbruleserver / rbIotDataserver）的 `memory/` 文档迁入工作区 `.opencode/memory/<repo>/`，项目 `MEMORY.md` / `memory/` 删除；Deployment / Practice 例外保留本仓记忆层。（2026-12-16 工作区、Deployment、Practice 的 `memory/` 均已退役，见上方「记忆层」。）

> 目录职责变更时，先改本文件，再改 `AGENTS.md` 里的行为规则。
