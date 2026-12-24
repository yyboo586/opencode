---
name: run-local
description: 本地依赖与 mock 环境起停入口（MySQL/TDSQL/openGauss/TXSQL/TiDB/Mongo/Redis/Nacos/EMQX/Jaeger/device-sim/gateway-sim），按 runbook 启动。触发：起环境/本地运行/启动服务/联调/停环境。
---

# run-local

> 原 `test-env` skill 更名；职责 = 本地依赖环境（容器/mock）+ 本地服务运行入口。
> 目录自包含：Compose/SQL/配置/JAR/安装脚本在 `assets/`，脚本走 `SCRIPT_DIR/../assets/...`，不依赖业务仓环境资源。
> 部署规则：每组件单容器固定名/默认端口；已运行跳过、已停止 `docker start` 复用、不存在新建；配置/初始化通过挂载注入。
> 宿主目录：持久化只用 `~/local/<组件>/`（`LOCAL_ROOT` 可覆盖），总占用上限 **2G**，超限拒绝启动（`ALLOW_OVER_QUOTA=1` 仅排障）；默认无宿主持久化。

## 服务本地运行入口

> 用户要本地启动/联调某服务：先按本表读对应 runbook（依赖/配置链/步骤/成功判据/已知坑以它为准），再用本 skill 起停依赖容器。runbook 在 `references/` 下随 skill 自包含，不依赖记忆根；各服务启动脚本见各 runbook。

| 服务 | 本地运行 runbook | 必需依赖 |
|---|---|---|
| rbEdgeServer | `references/run-local-rbEdgeServer.md` | openGauss 5432、Nacos 8848、EMQX 1883、endpoint mock 9096、http mock 9999 |
| rbiotserver | `references/run-local-rbiotserver.md` | openGauss 5432、Nacos 8848、EMQX 1883、cert/；可选 rbIotDataserver 9090、rulego 9527、powermeter 9528 |
| rblogserver | `references/run-local-rblogserver.md` | openGauss 5432（`rb_log`）、Nacos 8848、Redis 6379 |
| rbruleserver | `references/run-local-rbruleserver.md` | EMQX 1883（无 DB/Redis/Nacos） |
| rbIotDataserver | `references/run-local-rbIotDataserver.md` | openGauss 5432、Nacos 8848、Mongo 27017；EMQX 按 mqtt_forward 配置可选 |

> 端口/账号/DSN 见 `references/connection-info.md`；组件启动细节、触发意图表、docker exec/gsql、宿主容量与外部边界见 `references/service-details.md`。
> **本地模拟形态**：已 Docker 化仓优先走仓内本地启动脚本/部署包容器形态（容器内 `/usr/local/<service>`）；自建/裸跑时二进制与目录对齐生产 `/usr/local/<service>`，不放 `/tmp/...`。

## 核心流程

```
用户请求 → Step 1 环境检测（容器存在/运行；全量 scripts/status.sh，单组件 docker ps）
  ├─ 已运行 → Step 4 输出连接信息
  └─ 未运行 → Step 2 启动（对应部署脚本，内置超时健康检查轮询）
               → Step 3 健康确认（脚本成功即就绪，不重复检查）
               → Step 4 输出连接信息（按 references/connection-info.md 模板）
```

## Step 1: 环境检测

全量状态运行 `bash ~/.config/opencode/skills/run-local/scripts/status.sh`；单组件用 `docker ps` 过滤。

## Step 2: 启动服务

脚本目录 `~/.config/opencode/skills/run-local/scripts/`（固定容器名 `mysql`/`opengauss`/`tidb`/`mongo`/`txsql`/`redis`/`nacos`/`emqx`/`jaeger`/`mock-*`）：
- 数据库：`db.sh up opengauss|mysql|tidb|mongo`（无参数 = 全部 DB）；`txsql.sh`（TDSQL 替身）。
- 其余：`redis.sh`、`nacos.sh`（先跑 `precheck-nacos.sh`）、`mongo.sh`、`emqx.sh`、`jaeger.sh`、`mock.sh up`（可 `device-sim`/`gateway-sim` 参数）。
- **“起全部环境”**含全部基础依赖（DB + Redis + Nacos + EMQX + Jaeger，不只是 `db.sh`）。
- 各脚本内置：已运行跳过、已停止 `docker start` 复用、不存在新建并健康检查轮询（AI 不重复实现健康检查）；端口/凭据/账号/DSN 见 `references/connection-info.md`。
- **必读触发**：涉及 openGauss 业务库约束（`rb_app`/`search_path`）、TXSQL 替身与客户端 SIGSEGV、Nacos 前置检查、mock/device-sim/gateway-sim 互斥与 `--force`、`docker exec`/`gsql` 或宿主 2G 容量排障时，**先读 `references/service-details.md` 对应节**。

## Step 3: 健康确认

所有部署脚本已内置超时等待+健康检查轮询；脚本返回成功即组件就绪。

## Step 4: 输出连接信息

组件就绪后加载 `references/connection-info.md` 按模板输出连接信息（端口/用户/密码/DSN/连接命令）。

> 连接信息是部署流程的**必需产出**，调用方凭此连接组件。

## 状态与停止

- **测试收尾（默认，每次测试完执行）**：清理本次启动的业务服务实例（`docker stop <service>-local`、裸跑进程按 PID 停并确认端口释放），保留基础依赖容器继续运行；完整名单见 `references/service-details.md`「测试收尾与停止环境」。
- **查看状态**：`bash ~/.config/opencode/skills/run-local/scripts/status.sh`。
- **停止环境**：仅在用户明确要求「停环境」时，先确认「将停止所有测试环境容器并清理数据卷。确认？(y/n)」，再运行 `bash ~/.config/opencode/skills/run-local/scripts/down.sh`；默认无宿主持久化，删除容器即清空。

## 细节参考与敏感信息

- `docker exec` 直连、openGauss `gsql` 绝对路径+`LD_LIBRARY_PATH`、3 种兼容模式库名、`ogsql` helper、`omm`、宿主目录 2G 约定、外部命令边界：见 `references/service-details.md`。
- **敏感信息规则**：连接信息（含密码）仅在当前 run-local 输出使用，不写入调查报告/Q-A/持久化文档；查询输出中的密码统一显示为 `***`。
