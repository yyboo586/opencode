# 测试环境连接信息

## 组件速览

### 数据库

| 数据库 | 端口 | 用户 | 密码 | 默认库 |
|--------|------|------|------|--------|
| mysql | 3306 | test_user | Test@1234 | test_db |
| opengauss（测试库） | 5432 | test_user | Test@1234 | test_db_oracle (Oracle 兼容) |
| opengauss（业务库） | 5432 | rb_app | Test@1234 | rb_log / rb_edge / rb_iot |
| tidb | 4000 | test_user | Test@1234 | test_db |
| mongo | 27017 | test_user（rbiot 库）/ admin（root） | Test@12345678 | rbiot |
| txsql（tdsql 内核替身） | 3307 | root | Test@1234 | test_db（脚本兜底建） |

> 密码源定义在 `assets/database/docker-compose.yml`（本 skill 自包含，唯一凭据源）。
>
> ⚠️ Mongo 密码与其余数据库不同（`Test@12345678`，8 位超长以规避 Mongo 4.4 默认密码策略差异），与各容器凭据的全部差异见各组件表格。

### Mongo 认证模型（两个用户，authSource 不同）

| 用户 | 密码 | authSource | 角色 | 用途 |
|------|------|-----------|------|------|
| test_user | Test@12345678 | `rbiot` | readWrite + dbAdmin @ rbiot | 业务连接（server / ETL / verify 工具） |
| admin | Test@12345678 | `admin` | root | 容器管理（建库/建用户/诊断） |

> 由 `assets/mongo/init-mongo.js`（数据目录为空时首次启动自动执行）+ `MONGO_INITDB_*` 环境变量共同初始化。test_user 建在 rbiot 库，业务连接必须 `authSource=rbiot`。

### openGauss 自动初始化：3 个 test_user 测试库 + 3 个 rb_app 业务库

openGauss 容器一次部署会按 `DBCOMPATIBILITY` 自动创建 3 个同 user 库，各自对应一种兼容模式，切换时**只改库名**：

| 库 | 兼容模式 | `DBCOMPATIBILITY` | 典型用法 |
|---|---|---|---|
| `test_db_oracle` | `A` (Oracle) | `'A'` | PL/SQL、序列、`DUAL`、`NVL` |
| `test_db_mysql` | `B` (MySQL) + dolphin 插件 | `'B'` | `AUTO_INCREMENT`、`SHOW`、反引号 |
| `test_db_pg` | `PG` (PostgreSQL) | `'PG'` | `SERIAL` / `BIGSERIAL`、`jsonb`、原生 `LIMIT/OFFSET` |

> 三种兼容模式均来自 `CREATE DATABASE ... DBCOMPATIBILITY` 参数，详见 `assets/database/init.opengauss.sql`（行 22-24）。
>
> ⚠️ openGauss `CREATE DATABASE` 不显式指定 `DBCOMPATIBILITY` 时，**默认 `'A'` (Oracle 兼容)**（见 init SQL L20 注释）。显式建库建议始终写明 `DBCOMPATIBILITY`。

### RB 业务库（rb_app，私有 schema）

`init.opengauss.sql` 同时创建 3 个业务库，owner 统一为 `rb_app`；`test_user` 只服务 `test_db_*`（四仓 go test / rbstorage gate）：

| 库 | 账号 / 密码 | 私有 schema | 服务 |
|---|---|---|---|
| `rb_log` | `rb_app` / `Test@1234` | `log` | rblogserver |
| `rb_edge` | `rb_app` / `Test@1234` | `edge` | rbEdgeServer |
| `rb_iot` | `rb_app` / `Test@1234` | `iot` | rbiotserver / rbIotDataserver |

> 业务库只建库，schema/表由服务启动自建。服务 DSN 必须显式带 `search_path=<私有 schema>`；**不要**给 `rb_app` 设 role 级 `search_path`，也不要授予 `public` CREATE。存量容器需运维手工执行 `ALTER USER rb_app IDENTIFIED BY 'Test@1234';`（密码对齐）、`ALTER DATABASE ... OWNER TO rb_app` + `REASSIGN OWNED BY <旧账号> TO rb_app`，再用 `current_schema()` / `has_schema_privilege` / `ADD PARTITION` 验证。

> ⚠️ **容器内 gsql 调用约定**：`opengauss:7.0.0`（LTS）镜像的 `gsql` 不在 PATH，且依赖 `LD_LIBRARY_PATH=/usr/local/opengauss/lib`。必须用绝对路径并带 `LD_LIBRARY_PATH`，详见 SKILL.md §部署后访问（docker exec）。

### Redis

| 属性 | 值 |
|------|-----|
| 端口 | 6379 |
| 版本 | 7.4 |
| 密码 | Test@1234 |

### Nacos

| 属性 | 值 |
|------|-----|
| HTTP 端口 | 8848 |
| gRPC 端口 | 9848 |
| 版本 | 2.4.3 |
| 鉴权 | 关闭 |
| 后端存储 | openGauss (`nacos_config` 库) |
| 控制台 | `http://localhost:8848/nacos` |
| 前置条件 | openGauss 容器已运行 + `nacos_config` 库已初始化（12 张表） |

### EMQX

| 属性 | 值 |
|------|-----|
| MQTT 端口 | 1883 |
| MQTT/SSL 端口 | 8883 |
| MQTT/WS 端口 | 8083 |
| MQTT/WSS 端口 | 8084 |
| Dashboard 端口 | 18083 |
| 版本 | 5.2.0 |
| Dashboard 鉴权 | admin / public（EMQX 5.x 默认） |
| MQTT 鉴权 | 匿名可连接（开发模式） |
| 控制台 | `http://localhost:18083` |
| 网络 | bridge，端口直连 `localhost` |

### Jaeger

| 属性 | 值 |
|------|-----|
| OTLP gRPC 端口 | 4317 |
| OTLP HTTP 端口 | 4318 |
| UI 端口 | 16686 |
| 版本 | 1.62.0（all-in-one） |
| 存储 | 内存（无持久化卷，重启数据清零） |
| 控制台 | `http://localhost:16686` |
| 网络 | bridge，端口直连 `localhost` |

### 本地 Mock（endpoint / http / device-sim / gateway-sim）

| 属性 | 值 |
|------|-----|
| endpoint | `:9096`（gRPC，替代 rbendpoint；返回 code=200，打印 type/topic/payload_bytes） |
| http | `:9999`（替代 DU + 远端 IoT；`/device/serial` 返回 device-id，其余返回 `{code:200}` / 空数组） |
| device-sim | 无监听端口；连 `127.0.0.1:1883` 上报 `v1/gateway/{device}/data`（默认 dev001 / 5s / 持续） |
| gateway-sim | admin `:19090`；连 `127.0.0.1:1883` 模拟网关与子设备 ACK 回执（`normal/drop/error/late/late-then-drop/single-pending`） |
| 容器 | `mock-endpoint` / `mock-http` / `mock-device-sim` / `mock-gateway-sim`（host 网络，由 `scripts/mock.sh` 管理） |
| 源码 | `assets/mock/`（宿主 Go 编译，`--force` 重建） |

> endpoint/http 是 rbEdgeServer 本地联调依赖（其启动台账见本 skill `references/run-local-rbEdgeServer.md`）；与旧 `local` 快照 compose 的 `local-mock-*` 端口互斥。

## 数据库连接命令 & Go DSN

| 数据库 | 连接命令（默认连 `test_db` / `test_db_oracle`） | Go DSN（3 openGauss 库全列） |
|--------|--------------|--------|
| mysql | `docker exec -it mysql mysql -u test_user -p'Test@1234' test_db` | `test_user:Test@1234@tcp(localhost:3306)/test_db?charset=utf8mb4&parseTime=True` |
| opengauss (`test_db_oracle`) | `docker exec -it opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_oracle -W 'Test@1234'"` | `postgres://test_user:Test@1234@localhost:5432/test_db_oracle` |
| opengauss (`test_db_mysql`) | 同上，`-d test_db_mysql` | `postgres://test_user:Test@1234@localhost:5432/test_db_mysql` |
| opengauss (`test_db_pg`) | 同上，`-d test_db_pg` | `postgres://test_user:Test@1234@localhost:5432/test_db_pg` |
| opengauss (`rb_log`) | `-U rb_app -d rb_log -W 'Test@1234'` | `postgres://rb_app:Test@1234@localhost:5432/rb_log?search_path=log` |
| opengauss (`rb_edge`) | `-U rb_app -d rb_edge -W 'Test@1234'` | `postgres://rb_app:Test@1234@localhost:5432/rb_edge?search_path=edge` |
| opengauss (`rb_iot`) | `-U rb_app -d rb_iot -W 'Test@1234'` | `postgres://rb_app:Test@1234@localhost:5432/rb_iot?search_path=iot` |
| tidb | `mysql -h 127.0.0.1 -P 4000 -u test_user -p'Test@1234' test_db`（宿主机客户端；TiDB 容器内无 mysql CLI） | `test_user:Test@1234@tcp(localhost:4000)/test_db?charset=utf8mb4&parseTime=True` |
| mongo | `docker exec -it mongo mongo -u test_user -p 'Test@12345678' --authenticationDatabase rbiot rbiot` | `mongodb://test_user:Test@12345678@localhost:27017/rbiot?authSource=rbiot` |
| txsql（tdsql 内核替身） | `docker exec -it txsql mysql -uroot -p'Test@1234' test_db` | `root:Test@1234@tcp(localhost:3307)/test_db?charset=utf8mb4&loc=UTC&parseTime=true` |

> **Mongo URI 无 authSource 的默认行为**：mongo-driver 默认 authSource=URI 中的库名（即 `rbiot`），与 test_user 所在库一致，业务侧可省略 authSource；但显式写上更稳（防库名变更踩坑）。admin/root 管理操作必须 `--authenticationDatabase admin`。

> **切换兼容模式**：openGauss 用户/密码/端口不变，只换 DSN 或 `gsql -d` 中的库名即可在 3 种兼容层之间切换。

## 输出模板

### 数据库

```
数据库 <type> 已就绪（端口 <port>）

连接信息:
  主机: localhost
  端口: <port>
  用户: <user>
  密码: <password>
  库:   <db>

容器内连接:
  <cmd>

Go DSN:
  <dsn>
```

### Redis

```
Redis 7.4 已就绪（端口 6379）

连接信息:
  主机: localhost
  端口: 6379
  密码: Test@1234

连接命令:
  redis-cli -h localhost -p 6379 -a Test@1234

Go SDK:
  使用 go-redis，地址为 "localhost:6379"，密码 Test@1234
```

### Nacos

```
Nacos 2.4.3 已就绪（HTTP 8848 / gRPC 9848）

连接信息:
  控制台:    http://localhost:8848/nacos
  服务发现:  localhost:8848
  gRPC:      localhost:9848
  鉴权:     已关闭（开发模式）

后端 openGauss:
  主机: host.docker.internal:5432
  库:   nacos_config

Go SDK:
  使用 nacos-sdk-go，ServerConfig.IpAddr = "localhost", Port = 8848
```

### Mongo

```
Mongo 4.4 已就绪（端口 27017，认证模式）

连接信息:
  主机: localhost
  端口: 27017
  业务用户: test_user / Test@12345678（authSource=rbiot，读写 rbiot 库）
  root用户: admin / Test@12345678（authSource=admin，管理操作）

容器内连接:
  docker exec -it mongo mongo -u test_user -p 'Test@12345678' --authenticationDatabase rbiot rbiot

Go DSN:
  mongodb://test_user:Test@12345678@localhost:27017/rbiot?authSource=rbiot
```

### EMQX

```
EMQX 5.2.0 已就绪（MQTT 1883 / Dashboard 18083）

连接信息:
  MQTT:       localhost:1883（匿名可连接）
  MQTT/SSL:   localhost:8883
  MQTT/WS:    localhost:8083
  MQTT/WSS:   localhost:8084
  Dashboard:  http://localhost:18083（admin / public）

MQTT 连接命令:
  mosquitto_pub -h localhost -p 1883 -t test/topic -m "hello"
  mosquitto_sub -h localhost -p 1883 -t test/#

Go SDK:
  使用 eclipse/paho，broker = "tcp://localhost:1883"
```

### Jaeger

```
Jaeger 1.62.0 已就绪（OTLP 4317/4318 / UI 16686）

连接信息:
  UI:        http://localhost:16686（按服务名搜索，查看链路瀑布图）
  OTLP/gRPC: localhost:4317
  OTLP/HTTP: localhost:4318（上报路径 /v1/traces）
  存储:      内存（重启清零）

Go SDK:
  使用 go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp，
  endpoint = "http://localhost:4318/v1/traces"
```
