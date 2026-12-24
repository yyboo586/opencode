# run-local 服务与运行细节

> 主文件 `../SKILL.md` 保留入口、路由表、部署规则与核心流程；各组件通用「已运行跳过 / 已停止复用 / 不存在新建并健康轮询」见 `../SKILL.md`，端口/凭据/DSN 见 `connection-info.md`。

## 触发意图表

| 用户意图 | 动作 |
|----------|------|
| "启动 mysql" / "起个 mysql" | 检测 → 启动 MySQL → 输出连接信息 |
| "启动 nacos" / "部署 nacos" | 先确认 openGauss 已运行 → 启动 Nacos |
| "启动 redis" / "启动 mongo" | 检测 → 启动 Redis / Mongo（认证模式） |
| "启动 txsql" / "部署 tdsql" | 检测 → 启动 TXSQL（MySQL 协议 TDSQL 内核替身） |
| "启动 emqx" / "启动 jaeger" | 检测 → 启动 EMQX / Jaeger |
| "启动 mock" / "endpoint mock" / "http mock" | 检测 → 启动 endpoint(9096) + http(9999) mock |
| "起设备模拟器" / "device-sim" | 检测 EMQX → 启动 device-sim（可带 `-- -device dev001 -interval 5s`） |
| "起网关模拟器" / "gateway-sim" / "ACK 模拟" | 检测 EMQX → 启动 gateway-sim（admin :19090，可带 `-- -gateway GW-SIM-01 -devices DEV-SIM-01,DEV-SIM-02`） |
| "环境状态" / "看看环境" | 运行 `scripts/status.sh` |
| "停环境" / "关环境" | 确认后运行 `scripts/down.sh`（只停本脚本实例） |
| "起环境" / 未指定组件 | 启动全部基础依赖（DB + Redis + Nacos + EMQX + Jaeger） |
| "本地运行 / 启动 / 联调 <服务>" | 读 `run-local-<repo>.md`，起依赖后按 runbook 启动 |

## 各组件启动细节

脚本根：`~/.config/opencode/skills/run-local/scripts/`（下简写 `<S>`）。

### 数据库

```
bash <S>/db.sh up opengauss|mysql|tidb|mongo   # 无参数 = 全部 DB
```

健康轮询：MySQL/TiDB/Mongo 60–90s，openGauss 180s；含初始化。

> openGauss 初始化同时创建 RB 业务库 `rb_edge`/`rb_log`/`rb_iot`（owner `rb_app`）；`test_user` 仅用于 `test_db_*` 测试库。业务服务 DSN 必须带 `search_path=<私有 schema>`，禁给 `rb_app` 设 role 级 `search_path` 或授 public CREATE。

### TXSQL（TDSQL 内核替身）

```
bash <S>/txsql.sh
```

镜像缺省本机 `txsql-mysql:8.0.30`；无镜像用 `TXSQL_IMG` 指定 `docker save` 产物路径。容器 `txsql`、端口 3307，90s 轮询 `mysqladmin ping`，首次兜底建 `test_db`（utf8mb4）。用途：TDSQL 主备 MySQL 协议替身（100% 兼容原生 MySQL 8.0），executor 包 MySQL 分支兼容性验证基准。

> ⚠️ **容器内交互客户端必崩（2026-10-09 实证）**：`docker exec -it txsql mysql` 打印 banner 后 SIGSEGV（libedit `tgetstr` 指针 32 位截断，任何 TERM 复现）。请用宿主机 `mysql -h127.0.0.1 -P3307 -uroot -p'Test@1234'`；容器内临时用 `mysql -e "SQL"` 或 `docker exec -e TERM=emacs -it ...` 绕过。

### Redis / Nacos / Mongo / EMQX / Jaeger

- **Redis**（`bash <S>/redis.sh`）：挂载 `assets/redis/redis.conf` 设密，校验无密码访问被拒（复用旧容器同样生效）；日志留容器内。
- **Nacos**（`bash <S>/nacos.sh`）：90s 轮询 `/nacos/v1/console/health/readiness` → 验证 server/state；日志留容器内（`/home/nacos/logs`）。**前置检查**：先跑 `bash <S>/precheck-nacos.sh` 确认 ① openGauss 已运行 ② `assets/nacos/plugins/*.jar` 存在 ③ `assets/nacos/custom-application.properties` 存在，任一失败即停。
- **Mongo**（`bash <S>/mongo.sh` 或 `db.sh up mongo`）：容器 `mongo`、端口 27017；`init-mongo.js` 挂载 `/docker-entrypoint-initdb.d/`（仅首次初始化执行），认证账号见 `connection-info.md`（root admin / 业务 `rbiot`）。
- **EMQX**（`bash <S>/emqx.sh`）：镜像 `emqx/emqx:5.2.0`，bridge 网络端口 `1883/8883/8083/8084/18083`，无前置依赖；90s 轮询 `/api/v5/status`（默认凭据 `admin/public`）。
- **Jaeger**（`bash <S>/jaeger.sh`）：镜像 `jaegertracing/all-in-one:1.62.0`，容器 `jaeger`，OTLP gRPC 4317 / HTTP 4318 / UI 16686，内存存储（重启清零），无前置依赖；60s 轮询 `/api/services`。上报地址 `http://localhost:4318/v1/traces`。

### 本地 Mock 服务（endpoint / http / device-sim / gateway-sim）

```
bash <S>/mock.sh up                        # endpoint :9096 + http :9999（默认）
bash <S>/mock.sh up device-sim             # 设备模拟器（需 emqx.sh 已起）
bash <S>/mock.sh up gateway-sim -- -gateway GW-SIM-01 -devices DEV-SIM-01,DEV-SIM-02  # 网关 ACK 模拟（admin :19090，需 emqx.sh 已起）
bash <S>/mock.sh up device-sim -- -interval 1s -devices 10
bash <S>/mock.sh up --force                # 源码改动后重建容器
bash <S>/mock.sh down / status
```

源码在 `assets/mock/`（见 `README.md`）：宿主 Go 静态编译到 `assets/mock/bin/` → alpine 容器（`mock-endpoint`/`mock-http`/`mock-device-sim`/`mock-gateway-sim`，host 网络），内置端口就绪轮询（9096/9999/19090）。与旧 `local` 快照 `local-mock-*` 端口互斥（9096/9999），勿同跑；endpoint mock 的 `pb/` 需与调用方 proto 一致。`gateway-sim` 回执策略与参数见 `assets/mock/README.md`（含 `single-pending` 网关单 pending 覆盖模型）。

## 测试收尾与停止环境

- **业务容器清理**：`rbedgeserver-local` / `rbiotserver-local` / `rblogserver-local` / `rbiotdataserver-local`（`scripts/run-local.sh` `--rm` 启动，stop 即删）。
- **业务进程清理**：`rbruleserver` 等裸跑进程按 PID 停，并用 `ss -ltn` 确认端口释放。
- **保留基础容器**：`mysql` / `opengauss` / `tidb` / `mongo` / `txsql` / `redis` / `nacos` / `emqx` / `jaeger` / `mock-endpoint` / `mock-http`；`mock-device-sim` / `mock-gateway-sim` 可一并停。
- **`status.sh` 输出列**：组件 | 容器 | 状态 | 端口（含 Mock）。

## 部署后访问（docker exec）

给生产/目标机命令前先核对环境（`uname -m`、busybox 无 `pidof -f`、容器名 `docker ps` 实测），不套本地经验。

| 组件 | 命令 | 说明 |
|------|------|------|
| MySQL | `docker exec -it mysql mysql -u test_user -p'Test@1234' test_db` | 容器内有 mysql CLI |
| TiDB | `mysql -h 127.0.0.1 -P 4000 -u test_user -p'Test@1234' test_db` | `pingcap/tidb:v8.5.0` 容器内无 CLI |
| Mongo | `docker exec -it mongo mongo -u test_user -p 'Test@12345678' --authenticationDatabase rbiot rbiot` | root 加 `-u admin --authenticationDatabase admin` |
| Redis | `docker exec -it redis redis-cli -a Test@1234` | CLI 同容器 |
| Nacos | `curl http://localhost:8848/nacos/actuator/health` | 控制台浏览器访问 |
| EMQX | 浏览器 `http://localhost:18083`（admin / public） | Dashboard HTTP |

### openGauss 特例（`gsql` 不在 PATH）

`opengauss:7.0.0`（LTS）未把 `/usr/local/opengauss/bin` 加入 `PATH`，直接 `gsql` 或仅写绝对路径都会失败（`command not found` / `libpq.so.*: cannot open`），必须加 `LD_LIBRARY_PATH`：

```bash
docker exec -it opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_oracle -W 'Test@1234' -c 'SELECT 1;'"
```

切换兼容模式 = 换库名（确切值以 `assets/database/init.opengauss.sql` 为准；**不显式指定 `DBCOMPATIBILITY` 默认 `'A'` Oracle**）：

| 库名 | `DBCOMPATIBILITY` | 典型场景 |
|------|------------------|----------|
| `test_db_oracle` | `'A'` (Oracle) | PL/SQL、序列、`DUAL`、`NVL` |
| `test_db_mysql` | `'B'` (MySQL) + dolphin | `AUTO_INCREMENT`、`SHOW`、反引号 |
| `test_db_pg` | `'PG'` (PostgreSQL) | `SERIAL`/`BIGSERIAL`、`jsonb`、原生 `LIMIT/OFFSET` |

`ogsql` helper（贴 `~/.bashrc`；业务库 `rb_log`/`rb_edge`/`rb_iot` 须改 `-U rb_app`；管理操作加 `docker exec -u omm`）：

```bash
ogsql() {
    local db="${1:-test_db_oracle}"
    local sql="${2:-SELECT 1;}"
    docker exec -it opengauss bash -c \
        "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d '$db' -W 'Test@1234' -c \"$sql\""
}
```

## 宿主目录容量排障

所有部署脚本启动前调 `local_guard` 检查 `$LOCAL_ROOT`（默认 `~/local`，上限 2G，`status.sh` 显示占用）；超限打印 Top 5 并拒启。排查清理：

```bash
du -h --max-depth=1 ~/local | sort -rh | head
```

删除不再需要的子目录后重试（临时绕过仅排障用 `ALLOW_OVER_QUOTA=1 bash <脚本>`）。

## 与外部命令的边界

- 只读查询按 `connection-info.md` 执行，不复制启动/初始化/健康检查逻辑。
- 构建/测试需 DB 时仅检查容器状态；未就绪停下提示回本 skill，不自行 `compose up`。
- `poll-until` 只做通用重试/超时/输出收敛；外部工具不得另写容器名、端口、密码或健康检查。
