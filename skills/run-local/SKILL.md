---
name: run-local
description: 本地环境与本地服务运行入口：部署/启动/停止/查看 MySQL、openGauss、TXSQL、TiDB、Mongo、Redis、Nacos、EMQX、Jaeger 依赖环境，以及本地 mock（endpoint/http/device-sim）；并指向各服务 run-local.md。资源全部在 assets/，目录自包含。触发：本地运行 / 启动服务 / 起服务 / 本地联调 / 跑起来 / run-local / run-local.sh / 启动 rbEdgeServer / 启动 rbiotserver / 启动 rblogserver / 启动 rbruleserver / 启动 rbIotDataserver / 启动 edge / 启动 rule / 启动 log / 启动 iot / 启动 dataserver / 起环境 / 部署测试环境 / 启动 mysql / 启动 opengauss / 启动 txsql / 启动 tidb / 启动 mongo / 启动 redis / 启动 nacos / 启动 emqx / 启动 jaeger / 链路追踪环境 / 启动 mock / 起 endpoint mock / 起 http mock / device-sim / 设备模拟器 / 环境状态 / 停环境 / test-env
---

# run-local

> 原 `test-env` skill 更名；职责 = 本地依赖环境（容器/mock）+ 本地服务运行入口。
>
> 目录自包含：Compose、SQL、配置、JAR、安装脚本全部位于本目录的 `assets/`。脚本调用一律走 `SCRIPT_DIR/../assets/...`，**不依赖业务仓根目录中的环境资源**。
>
> **部署规则**：每个组件只部署一个容器，容器名固定（`mysql` / `opengauss` / `tidb` / `mongo` / `redis` / `nacos` / `emqx`），端口用默认值。同名容器已运行 → 跳过；已停止 → `docker start` 复用；不存在 → 新建。配置/初始化脚本通过主机目录挂载注入。
>
> **宿主目录约定**：容器需要持久化时，宿主目录一律放 `~/local/<组件>/`（`LOCAL_ROOT` 可覆盖），不得散落在 `~/nacos-logs`、`/tmp/logs` 等位置；`~/local` 总占用上限 **2G**，部署脚本启动前检查，超限拒绝启动并提示清理（`ALLOW_OVER_QUOTA=1` 仅供排障）。当前默认**无宿主持久化**：Nacos/Redis 日志均留在容器内。

## 服务本地运行入口

> 用户要本地启动/联调某个服务时：先按本表读对应服务的 `run-local.md`（依赖、配置链、启动步骤、成功判据、已知坑以它为准），再用本 skill 起停依赖容器。runbook 在全局配置仓记忆根，本 skill 只维护入口指针，不复制内容。
>
> 各服务本地启动脚本见各服务 runbook（本 skill 只负责依赖容器起停）。

| 服务 | 本地运行 runbook | 必需依赖 |
|---|---|---|
| rbEdgeServer | `~/.config/opencode/workspaces/.opencode/memory/rbEdgeServer/run-local.md` | openGauss 5432、Nacos 8848、EMQX 1883、endpoint mock 9096、http mock 9999 |
| rbiotserver | `~/.config/opencode/workspaces/.opencode/memory/rbiotserver/run-local.md` | openGauss 5432、Nacos 8848、EMQX 1883、cert/；可选 rbIotDataserver 9090、rulego 9527、powermeter 9528 |
| rblogserver | `~/.config/opencode/workspaces/.opencode/memory/rblogserver/run-local.md` | openGauss 5432（`rb_log`）、Nacos 8848、Redis 6379 |
| rbruleserver | `~/.config/opencode/workspaces/.opencode/memory/rbruleserver/run-local.md` | EMQX 1883（无 DB / Redis / Nacos） |
| rbIotDataserver | `~/.config/opencode/workspaces/.opencode/memory/rbIotDataserver/run-local.md` | openGauss 5432、Nacos 8848、Mongo 27017；EMQX 按 mqtt_forward 配置可选 |

> 依赖容器起停脚本见下方 Step 2；具体端口/账号/DSN 见 `references/connection-info.md`。
>
> **本地模拟运行形态**：本地模拟/联调业务服务按生产部署形态运行——已 Docker 化的仓优先走各仓本地启动脚本 / 部署包容器形态（容器内路径 `/usr/local/<service>`）；需要自建模拟环境或裸跑时，二进制与运行目录对齐生产 `/usr/local/<service>`，不放在 `/tmp/...` 临时目录。

## 触发方式

用户表达"需要测试环境"或"本地运行/启动/联调服务"意图时由 LLM 隐式加载。典型场景：

| 用户意图 | 动作 |
|----------|------|
| "启动 mysql" / "起个 mysql" | 检测 → 启动 MySQL → 输出连接信息 |
| "启动 nacos" / "部署 nacos" | 先确认 openGauss 已运行 → 启动 Nacos |
| "启动 redis" | 检测 → 启动 Redis（已运行则跳过） |
| "启动 mongo" / "起个 mongo" | 检测 → 启动 Mongo（认证模式，已运行则跳过） |
| "启动 txsql" / "部署 tdsql" / "tdsql 测试环境" | 检测 → 启动 TXSQL（MySQL 协议 TDSQL 内核替身，已运行则跳过） |
| "启动 emqx" / "部署 emqx" | 检测 → 启动 EMQX（已运行则跳过） |
| "启动 jaeger" / "部署 jaeger" / "链路追踪环境" | 检测 → 启动 Jaeger（已运行则跳过） |
| "启动 mock" / "起 endpoint mock" / "起 http mock" | 检测 → 启动 endpoint(9096) + http(9999) mock（已运行则跳过） |
| "起设备模拟器" / "device-sim" | 检测 EMQX → 启动 device-sim（可带 `-- -device dev001 -interval 5s` 参数） |
| "环境状态" / "看看环境" | 运行 `scripts/status.sh` 查看所有组件 |
| "停环境" / "关环境" | 确认后运行 `scripts/down.sh`（只停本脚本部署的实例，不碰用户已有容器） |
| "起环境" / 未指定组件 | 启动全部组件（数据库 + Redis + Nacos + EMQX + Jaeger） |
| "本地运行 / 启动 / 联调 <服务>" | 按上方服务入口指针表读对应 `run-local.md`，用本 skill 起依赖后按 runbook 启动 |

> **组件详情**（端口、用户名、密码、DSN、输出模板）见 `references/connection-info.md`，仅在需要输出连接信息时才加载。

## 核心流程

```
用户请求
  │
  ▼
Step 1: 环境检测 — 检查目标容器是否存在/运行（scripts/status.sh 或直接 docker ps）
  │
  ├── 已运行 → Step 4（直接输出连接信息）
  └── 未运行 → Step 2
  │
  ▼
Step 2: 启动服务 — 调用对应部署脚本
  │
  ▼
Step 3: 健康确认 — 各脚本已内置超时等待，返回成功即就绪
  │
  ▼
Step 4: 输出连接信息 — 按 `references/connection-info.md` 中的模板输出
```

## Step 1: 环境检测

按目标组件选择检测方式。需要全部组件状态时直接运行 `scripts/status.sh`，单组件时用 `docker ps` 过滤。

## Step 2: 启动服务

### 数据库

```
bash ~/.config/opencode/skills/run-local/scripts/db.sh up opengauss
bash ~/.config/opencode/skills/run-local/scripts/db.sh up mysql
bash ~/.config/opencode/skills/run-local/scripts/db.sh up tidb
bash ~/.config/opencode/skills/run-local/scripts/db.sh up mongo
bash ~/.config/opencode/skills/run-local/scripts/db.sh up          # 全部
```

`db.sh` 已封装：docker compose up -d + 健康检查轮询（MySQL/TiDB/Mongo 60-90s，openGauss 180s）+ 初始化。AI 不重复实现健康检查。

> openGauss 初始化同时创建 RB 业务库 `rb_edge` / `rb_log` / `rb_iot`（owner `rb_app` / `Test@1234`）；`test_user` 只用于 `test_db_*` 测试库。业务服务 DSN 必须带 `search_path=<私有 schema>`，不要给 `rb_app` 设 role 级 `search_path`，也不要授予 public CREATE。

### TXSQL（TDSQL 内核替身）

```
bash ~/.config/opencode/skills/run-local/scripts/txsql.sh
```

脚本内置：镜像缺省使用本机 `txsql-mysql:8.0.30`；本机无镜像时用 `TXSQL_IMG` 指定 `docker save` 产物路径（工作区不再保留固定 img）。已运行则跳过；已停止则复用；不存在则创建（固定容器名 txsql、端口 3307）。90s 内轮询 mysqladmin ping。root=Test@1234，首次启动自动兜底建 test_db（utf8mb4）。

用途：TDSQL 主备形态的 MySQL 协议替身（TXSQL = TencentDB for MySQL / TDSQL 的开源内核，100% 兼容原生 MySQL 8.0）。executor 包 MySQL 分支对 TDSQL 的兼容性验证以此为基准。

> ⚠️ **容器内交互客户端必崩（2026-10-09 实证）**：`docker exec -it txsql mysql` 打印 banner 后 SIGSEGV——镜像客户端内嵌 libedit 调 `tgetstr` 指针被 32 位截断，仅交互路径触发，任何 TERM 均复现。连接此库请用宿主机客户端 `mysql -h127.0.0.1 -P3307 -uroot -p'Test@1234'`；容器内临时用 `mysql -e "SQL"` 或 `docker exec -e TERM=emacs -it ...` 绕过（详见全局 skill `tdsql-ops`）。

### 本地 Mock 服务（endpoint / http / device-sim）

### Redis

```
bash ~/.config/opencode/skills/run-local/scripts/redis.sh
```

脚本内置：已运行则跳过；已停止则 `docker start` 复用；不存在则按默认端口创建。密码 `Test@1234`（挂载 `assets/redis/redis.conf`），并校验无密码访问被拒（复用旧容器时同样生效）。

### Nacos

```
bash ~/.config/opencode/skills/run-local/scripts/nacos.sh
```

脚本内置：已运行则跳过；已停止则 `docker start` 复用；不存在则创建。启动后 90s 内轮询 `/nacos/v1/console/health/readiness` → 验证 server/state 端点。

日志留在容器内（`/home/nacos/logs`），不做宿主日志挂载；Redis 同理。

**前置检查**：调用 Nacos 安装脚本前，先运行 `bash ~/.config/opencode/skills/run-local/scripts/precheck-nacos.sh` 确认：
1. openGauss 容器已运行
2. Nacos 方言插件存在（`assets/nacos/plugins/*.jar`）
3. `assets/nacos/custom-application.properties` 存在

任一失败则终止，不执行 Nacos 安装。

### Mongo

```
bash ~/.config/opencode/skills/run-local/scripts/mongo.sh
# 或走 db.sh：bash ~/.config/opencode/skills/run-local/scripts/db.sh up mongo
```

脚本内置：已运行则跳过；已停止则 `docker start` 复用；不存在则创建（固定容器名 mongo、端口 27017）。init-mongo.js 挂载到 `/docker-entrypoint-initdb.d/`（仅首次初始化执行）。root=admin/Test@12345678，业务=test_user/Test@12345678（rbiot 库）。

### EMQX

```
bash ~/.config/opencode/skills/run-local/scripts/emqx.sh
```

脚本内置：已运行则跳过；已停止则 `docker start` 复用；不存在则创建（bridge 网络，端口 1883/8883/8083/8084/18083）。启动后 90s 内轮询 `/api/v5/status`（EMQX 5.x 默认凭据 `admin/public`）。

无前置依赖，与其他组件互不耦合。Docker 镜像为 `emqx/emqx:5.2.0`，端口与网络以本 skill 的 `scripts/emqx.sh` 为准（bridge 网络 + `localhost` 直连，适配 run-local 跨组件场景）。

### Jaeger

```
bash ~/.config/opencode/skills/run-local/scripts/jaeger.sh
```

脚本内置：已运行则跳过；已停止则 `docker start` 复用；不存在则创建（固定容器名 jaeger，OTLP gRPC 4317 / OTLP HTTP 4318 / UI 16686）。启动后 60s 内轮询 `/api/services`。

无前置依赖，与其他组件互不耦合。Docker 镜像为 `jaegertracing/all-in-one:1.62.0`，内存存储（无持久化卷，重启数据清零）。业务服务把 OTLP/HTTP 上报地址配成 `http://localhost:4318/v1/traces` 即可入库。

### 本地 Mock 服务（endpoint / http / device-sim）

```
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up                        # endpoint :9096 + http :9999（默认）
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up device-sim             # 设备模拟器（连 EMQX，需 emqx.sh 已起）
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up device-sim -- -interval 1s -devices 10
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up --force                # 源码改动后重建容器
bash ~/.config/opencode/skills/run-local/scripts/mock.sh down / status
```

- 源码在 `assets/mock/`（说明见其 `README.md`）：endpoint 替代 rbendpoint、http 替代 DU + 远端 IoT、device-sim 模拟设备上报/收指令。
- 部署形态：宿主 Go 静态编译到 `assets/mock/bin/` → alpine 容器（固定名 `mock-endpoint` / `mock-http` / `mock-device-sim`，host 网络），脚本内置端口就绪轮询。
- 与旧 `local` 快照的 compose `local-mock-*` 容器端口互斥（9096/9999），勿同时运行；endpoint mock 的 `pb/` 需与调用方 proto 保持一致。

## Step 3: 健康确认

所有部署脚本已内置超时等待 + 健康检查轮询。脚本返回成功即组件就绪，AI 不重复检查。

## Step 4: 输出连接信息

组件就绪后加载 `references/connection-info.md`，按其中的模板和表格输出连接信息（含端口、用户、密码、DSN、连接命令）。

> 连接信息是部署流程的**必需产出**，调用方（人或其它 AI）凭此连接组件。

## 状态与停止

### 测试收尾（默认，每次测试完执行）

业务服务测试/联调结束后，**清理本次启动的业务服务实例，保留基础依赖容器继续运行**：

- 业务容器：`docker stop <service>-local`（`scripts/run-local.sh` 以 `--rm` 前台启动，stop 后容器自动删除；含 `rbedgeserver-local` / `rbiotserver-local` / `rblogserver-local` / `rbiotdataserver-local`）
- 业务进程：rbruleserver 等裸跑进程按 PID 停止，并确认业务端口已释放（`ss -ltn`）
- 保留基础容器：`mysql` / `opengauss` / `tidb` / `mongo` / `txsql` / `redis` / `nacos` / `emqx` / `jaeger` / `mock-endpoint` / `mock-http`；测试用 `mock-device-sim` 可一并停止
- 只有用户明确要求「停环境」时才执行下方 `down.sh` 清理基础容器与数据卷

### 查看状态

运行 `bash ~/.config/opencode/skills/run-local/scripts/status.sh`，输出表格：组件 | 容器 | 状态 | 端口（含 Mock 容器）。

### 停止环境

仅在用户明确要求「停环境」时执行。执行前向用户确认：「将停止所有测试环境容器并清理数据卷。确认？(y/n)」

确认后运行 `bash ~/.config/opencode/skills/run-local/scripts/down.sh`。

> 本 skill 默认无宿主持久化：数据库数据在容器层，删除容器即清空；Redis/Nacos 日志留在容器内。`~/local` 仅用于显式持久化（当前无），见「宿主目录与容量约定」。

## 部署后访问（docker exec）

部署完成后按组件选对应的进入方式。**MySQL / Redis / Nacos / EMQX 都是普通 CLI**，直接 `docker exec -it` 即可；**TiDB 容器无 mysql 客户端**，用宿主机 `mysql` 连 4000 端口；**openGauss 是特例**：`gsql` 不在 PATH，必须带 `LD_LIBRARY_PATH`。给用户生产/目标机命令前先核对环境（如部署机 uname -m、busybox 无 pidof -f、容器名 docker ps 实测），不套本地经验（教训：busybox 无 pidof -f 按本地习惯给命令）。

### 直连类（一行命令即可）

| 组件 | 命令 | 说明 |
|------|------|------|
| MySQL | `docker exec -it mysql mysql -u test_user -p'Test@1234' test_db` | mysql CLI 在容器内 PATH 中 |
| TiDB | `mysql -h 127.0.0.1 -P 4000 -u test_user -p'Test@1234' test_db` | 宿主机 mysql 客户端（`pingcap/tidb:v8.5.0` 容器内无 CLI，实测） |
| Mongo | `docker exec -it mongo mongo -u test_user -p 'Test@12345678' --authenticationDatabase rbiot rbiot` | 认证模式；root 管理操作加 `-u admin -p ... --authenticationDatabase admin` |
| Redis | `docker exec -it redis redis-cli -a Test@1234` | entrypoint 启的就是 redis-server，CLI 同容器可用 |
| Nacos | `curl http://localhost:8848/nacos/actuator/health` | 控制台浏览器访问；容器内无 curl 探活需求 |
| EMQX | 浏览器 `http://localhost:18083`（admin / public） | Dashboard HTTP，无 CLI |

### openGauss 特例（`gsql` 不在 PATH）

镜像 `opengauss:7.0.0`（LTS）启动时未把 `/usr/local/opengauss/bin` 加到 `PATH`，`gsql` 必须用**绝对路径** + 显式 `LD_LIBRARY_PATH`，否则会报 `command not found` 或 `libpq.so.*: cannot open`。

```bash
# ❌ 失败：找不到命令
docker exec -it opengauss gsql -U test_user -d test_db_oracle -W 'Test@1234' -c 'SELECT 1;'

# ❌ 失败：找不到动态库
docker exec -it opengauss /usr/local/opengauss/bin/gsql -U test_user -d test_db_oracle -W 'Test@1234' -c 'SELECT 1;'

# ✅ 正确：绝对路径 + LD_LIBRARY_PATH
docker exec -it opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_oracle -W 'Test@1234' -c 'SELECT 1;'"
```

> 切换 3 种兼容模式 = 换库名；3 个库由 `assets/database/init.opengauss.sql` 按 `DBCOMPATIBILITY` 创建，映射如下（**确切值以 init SQL 为准**）：
>
> | 库名 | `DBCOMPATIBILITY` | 典型场景 |
> |------|------------------|----------|
> | `test_db_oracle` | `'A'` (Oracle) | PL/SQL、序列、`DUAL`、`NVL` |
> | `test_db_mysql` | `'B'` (MySQL) + dolphin 插件 | `AUTO_INCREMENT`、`SHOW`、反引号 |
> | `test_db_pg` | `'PG'` (PostgreSQL) | `SERIAL` / `BIGSERIAL`、`jsonb`、原生 `LIMIT/OFFSET` |
>
> 用户/密码/端口不变，只换 DSN 或 `gsql -d` 中的库名即可在 3 种兼容层之间切换。
>
> ⚠️ openGauss `CREATE DATABASE` 不显式指定 `DBCOMPATIBILITY` 时，**默认 `'A'` (Oracle 兼容)**（见 init SQL L20 注释）。显式建库建议始终写明 `DBCOMPATIBILITY`，避免被默认 Oracle 行为影响。

如需反复执行，可定义 shell 函数（贴到 `~/.bashrc`）：

```bash
# run-local: openGauss 容器内 gsql
ogsql() {
    local db="${1:-test_db_oracle}"
    local sql="${2:-SELECT 1;}"
    docker exec -it opengauss bash -c \
        "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d '$db' -W 'Test@1234' -c \"$sql\""
}
# 用法: ogsql test_db_pg "SELECT current_database();"
```

> 业务库 `rb_log` / `rb_edge` / `rb_iot` 使用 `rb_app` / `Test@1234`；上面的 `ogsql` 默认 `test_user`，连业务库时需显式改 `-U rb_app`（或另写一个 helper）。

> 容器内已配 `opengauss` 镜像的 `omm` 超级用户；如果用 `docker exec -u omm ...` 切到 `omm`，命令相同，仅权限更宽（建库/改配置）。

## 宿主目录与容量约定

- **持久化根**：容器需要持久化时，宿主目录一律映射到 `$LOCAL_ROOT/<组件>/`，默认 `~/local`；禁止在 `~/`、`/tmp` 等其他位置新建映射目录。
- **上限 2G**：`~/local` 总占用不得超过 2G。所有部署脚本（db / mongo / txsql / redis / nacos / emqx / jaeger / mock）在启动容器前调用 `local_guard`；`status.sh` 会显示当前占用。
- **超限行为**：打印占用 Top 5 并**拒绝启动**，提示先清理；仅排障可用 `ALLOW_OVER_QUOTA=1 bash <脚本>` 临时绕过。
- **清理**：

  ```bash
  du -h --max-depth=1 ~/local | sort -rh | head
  ```

  删除不再需要的子目录后重试。
- **现状**：当前无宿主持久化；Nacos/Redis 日志都在容器内，数据库数据在容器层。

## 与外部命令的边界

- 只读查询由 agent 按本 skill 的 `references/connection-info.md` 执行；不复制启动、初始化、健康检查逻辑。
- 构建 / 测试需要 DB 时，按本 skill 的容器状态检查；未就绪时停止并提示回到本 skill，不自行 `compose up`。
- `poll-until` 脚本只做通用重复执行 / 超时 / 输出收敛，不启动或停止任何组件。
- 环境生命周期仍由本 skill 负责；外部工具不得另写一套容器名、端口、密码或健康检查。

## 敏感信息规则

连接信息（含密码）仅在当前 run-local 输出中使用，不写入调查报告、Q-A 文件或其他持久化文档。查询输出中的密码统一显示为 `***`。
