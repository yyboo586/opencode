---
type: analysis
date: 2026-09-23
status: 待部署（v1.5.3 已提交 `3be72cb`，全部代码入库，未推送；Deployment 包未集成）
repo: rbEdgeServer
tags: [部署, 生产, openGauss, 分区, Nacos, EMQX, 链路追踪, 热更新, 信创]
---

# 生产部署准备清单（c138257 起，1.4.5 → 1.5.3）

> 对齐 `memory/rblogserver/deploy-prep.md` 与 `memory/rbruleserver/deploy-prep.md` 格式。范围 = `c138257`（origin/dev，1.4.5）之后的全部提交（23 commits，227 文件 +23249/-1452）。面向全新环境部署与旧环境升级。
> **现状（2026-09-24）**：代码 HEAD `3be72cb`（分支 test1，已推 origin/feature-opengauss-migrate），`data/version.go` = **1.5.3**。生产 Deployment 包最新为 `边缘服务器/1.7.1`，其 CHANGELOG 明示 edge 镜像 = **v1.4.7-arm64**；Deployment 包集成（替换镜像 + `install_edge.sh` 版本号 + 可选新增 tracing 配置）属 Deployment 仓工作，本仓库只负责 service 侧代码与镜像产物。
> **回滚策略**：唯一不可开关的行为变化是 **DB 落点**——1.4.8 起表落 `edge` schema（1.5.2 起 `iot_message` 按天分区），二进制回退 1.4.7 后会重新使用旧 `public.iot_message`。**回滚前需评估两表数据分裂**（详见第 4 节）。tracing 可开关：配置缺 `tracing` 节或 `enable=false` 时全 no-op，回滚该点只需改配置。
> **logevent + 失败 span 标错（2026-09-24 已随 `3be72cb` 入库，原 add-logevent-reporting）**：业务事件上报（logevent → rblogserver `/save/log/v2` → rb_log_event）+ 失败路径 span 标 Error（消除假 COMPLETED）+ exporter `error_code` 落库。**部署面新增对 rblogserver `/save/log/v2` 与 `rb_trace.error_code` 列的依赖**，tracing 节新增 `log-event-min-level`/`log-event-queue-size` 两键；回滚用 `log-event-min-level=off` 或 `enable=false`。

## 背景

自 `c138257`（1.4.5）起，edge 从"InfluxDB 时序存储 + 单表直写"演进为 **openGauss 行存 + 按天分区 + 自动建库建 schema**，并接入 OpenTelemetry 链路追踪；同一批次还包含 visualdevice/TSL 同步链路合并、endPointClient 错误上报补齐、forward 复位机制改造。核心版本演进：1.4.5 → 1.4.6（移除 InfluxDB，迁 openGauss）→ 1.4.7 → 1.4.8（TSL 远程同步 API）→ 1.4.9（自动建库 + edge schema）→ 1.4.10 → 1.5.0（VD/TSL 同步链路合并）→ 1.5.1/1.5.2（错误上报补齐、`iot_message` 日分区）→ 1.5.3（tracing）。

## 改动概览（c138257..3be72cb，按工作流分组）

| 工作流 | commits | 部署面影响 |
|--------|---------|-----------|
| 存储迁移 InfluxDB → openGauss | `46e626e`、`7be5f0a` | **BREAKING**：配置 `influx-url/influx-username/influx-password` 删除，改 `database:` 节（pgx DSN）；新增 `server:` 节（`data-retention-days` / `data-cleanup-hours`）；worker 写入改 SQL 行存 |
| storage 工程化 | `5e74375`、`de778c2`、`bdddd32`、`68addef`、`c3ed60a` | DDL 5s 超时兜底（不留永久阻塞）；执行器/方言层（openGauss + MySQL）；错误信息带完整 SQL |
| 自动建库 + edge schema | `397f3b8` | pgx 下启动自动 `CREATE DATABASE`（需 CREATEDB 权限）+ `CREATE SCHEMA IF NOT EXISTS edge` + `search_path=edge,public`；表由 `public` → `edge` |
| iot_message 日分区（1.5.2） | `2ab502e` | `iot_message` 改 openGauss 按天 RANGE 分区（UTC），启动链同步预建当天+6 天分区（fail-fast）+ 日维护 DROP PARTITION；**旧非分区表需处置**（第 4 节） |
| 链路追踪（1.5.3） | `961a4f2` | 新增可选 `tracing:` 节（OTLP→Jaeger + logserver→rb_trace）；`enable=false`/缺节时全 no-op |
| 业务事件上报 + 失败 span 标错 | `3be72cb`（原 add-logevent-reporting，已入库） | 新增顶层 `logevent/` 包（异步上报 rblogserver `/save/log/v2` → `rb_log_event`）；`tracing.SpanError` 统一标错（失败 job 的 rb_trace 由假 COMPLETED 转 FAILED+`error_code`）；6 锚点接入；`tracing` 节新增 `log-event-min-level`/`log-event-queue-size`；下行 `Do()` 接入 ctx 追踪 + 多设备批次 INFO 事件；mqtt 订阅函数去序号命名 + `emqxclient` 包更名 `remoteEmqxClient` |
| TSL / visualdevice | `4457e59`、`4fc85a2`、`fc637e3`、`85890cd`、`38459f2`、`1dc66e4`、`b32b629`、`32fbbda` | TSL 远程同步 API + 统一写入入口；VD/TSL 同步链路合并（移除独立 TSL 远程同步）；锁/句柄闭包 defer 修复；物模型校验/告警 |
| forward / endPoint | `b7522c3`、`7644a78` | `ResetFrwTime` 复位从直接写文件改标志位；gRPC 转发链路补齐错误上报（消除静默失败） |
| 构建部署链 | `fe7d19c`、`de778c2` | `scripts/build.sh`（lint + test 质量门 → `CGO_ENABLED=0` 双架构交叉编译 → 逐架构镜像 → `docker save`）+ `Dockerfile`（anolisos 纯打包）+ `scripts/start.sh`（监护循环） |

依赖变化：`go 1.22 → 1.25.0`；新增 `jackc/pgx/v5 v5.5.5`、`go-sql-driver/mysql v1.5.0`、`go.opentelemetry.io/otel* v1.35.0`、`otelgrpc v0.60.0`；**删除** `influxdata/influxdb1-client`。`replace` 由 Windows 绝对路径改为 `../tsl` / `../visualdevice` / `../log`（构建机必须齐备三兄弟仓储）。`CGO_ENABLED=0` 静态二进制，部署机零新系统依赖。

> 更新（2026-10-12）：tsl/visualdevice 依赖远端化（对齐 rbiotserver `faa8785`，pin codeup 伪版本，go.sum 有远端 hash），构建机仅须齐备 `../log`（rblog），首次构建需 codeup 网络可达。

## 部署准备清单

### 1. 配置链（两级，Nacos 硬依赖）

**第 1 级：镜像内 `configs/config.yml`**（bootstrap，只含 Nacos 连接，`config/config.go:29` 按 `os.Getwd()+"/configs/config.yml"` 读取）：

```yaml
ip: "172.172.0.9"            # Nacos 地址（读不到/解析失败 → panic）
port: 8848
nacosClientLogAge: 3
nacosClientLogLevel: "warn"
```

**第 2 级：Nacos `run.yaml`**（group=`rbEdgeServer`, dataId=`run.yaml`；拉取失败 → panic，无本地 fallback）。字段语义见 `data/config.go`。生产模板**以 Deployment 仓为准**（勿在本仓另立副本）：

- `Deployment/边缘服务器/1.7.1/config/nacos/rbEdgeServer/run.yaml`（生产值参考）
- 本仓 `configs/run.yaml`（本机化值 + 逐字段注释，仅本地开发用）

**第 2.5 级：Nacos 平台共享连接配置**（group=`DEFAULT_GROUP`, dataId=`cipher-aes-platform-base.yaml`；2026-11-02 起对齐 rblogserver）。DB 连接参数（driver/host/port/user/password/池）唯一来源；库名固定 `rb_edge`、schema 固定 `edge`（`data/service_identity.go`）。本地模板 `configs/platform-base.yaml`；生产模板以 Deployment 为准。**与 rblogserver 共用同一 dataId 时须确认两边取到同一组 DB 账号，或由部署侧拆分/统一账号**。

必填/关键节（缺失后果据源码）：

| 节 | 字段 | 语义 / 缺失后果 |
|----|------|----------------|
| `server`（必填） | `data-retention-days` / `data-cleanup-hours` | 数据保留天数与日维护周期。缺省零值 → ticker 周期 0 会 panic/异常，必须显式给 |
| `server`（必填） | `data-retention-days` / `data-cleanup-hours` | 数据保留天数与日维护周期。缺省零值 → ticker 周期 0 会 panic/异常，必须显式给 |
| `tracing`（可选） | `enable` / `otlp-endpoint` / `service-name` / `sample-ratio` / `log-server-url` / `log-event-min-level` / `log-event-queue-size` | `enable=false` 或缺节 = 全 no-op；`enable=true` 时 `log-server-url` 必填（rblogserver 裸基地址，不带 `/save/log`），否则 `InitTracer` 失败 → 启动 panic。`log-event-min-level`（trace/debug/info/warn/error/off）：空=info、非法回退 info 告警、`off`=不上报；`log-event-queue-size` ≤0 回退 1024。**1.7.1 生产种子无此节 = 默认关闭；开 enable 且不配 min-level 时默认按 info 上报业务事件（新增 `/save/log/v2` 出口）** |
| 其余 | emqx/exhook/endpoint/topic/forward-* 等 | 与 1.4.x 一致，键名小写不变 |

- **BREAKING**：1.4.5 的 `influx-url` / `influx-username` / `influx-password` 已删除（yaml.v2 非严格模式静默忽略残留键，但**不会生效**）；升级必须按模板补 `server:`
- **BREAKING（2026-11-02）**：`run.yaml` 的 `database:` 节不再读取（残留键静默忽略），DB 连接参数改由 `DEFAULT_GROUP/cipher-aes-platform-base.yaml` 提供；未发布该配置 → 启动 panic

### 2. 依赖服务

| 依赖 | 端口 | 用途 / 缺失后果 |
|------|------|----------------|
| Nacos | 8848 | 业务配置 `run.yaml` + 平台共享连接 `cipher-aes-platform-base.yaml`；任一拉不到 → panic |
| openGauss | 5432 | 行存主库（`rb_edge` / 统一账号 `rb_app`）。**pgx 下启动会尝试自动建库 + 建 `edge` schema**；连接用户需 CREATEDB 权限才能建库，否则需预建 `rb_edge`（1.7.x 的 `sh/init_db.sh` 已建并授权 `rb_app`） |
| 本地 EMQX | 1883 | 设备接入 broker；exhook gRPC 回调指向本机 `exhook-server` |
| 远端 EMQX | 1883 | 转发目标 broker（生产为独立 broker）；压缩后 Publish 到 `emqx-forward-topic-compress` |
| endpoint（rbendpoint gRPC） | 9096 | `endpoint-ip`/`endpoint-port` 指向；port 空/"0" → 启动 panic |
| DU / 远端 IoT（HTTP） | — | `device-serial-url`（启动时取设备 ID，**请求失败 → panic**）、`serverready-url`、`iot-server` |
| rblogserver | 18008 | 日志上报 `/save/log`；tracing 时 span→`/save/log/trace`（rb_trace）、业务事件→`/save/log/v2`（rb_log_event），enable=true 时必需。**需 rblogserver 支持 `/save/log/v2` 契约与 `rb_trace.error_code` 列**（测试环境已就绪，rbruleserver 生产已验证）；不可达时上报按丢弃语义、不影响业务 |
| rbruleserver | 9527 gRPC | 规则引擎；`rulegoservers[].name="none"` 可跳过 |
| Jaeger（可选） | 4318 | OTLP/HTTP 后端，仅排障用；`otlp-endpoint` 留空则不挂该通道 |

### 3. 端口面

| 端口 | 用途 | 说明 |
|------|------|------|
| 9092 | HTTP API + SSE | `rbEdgeServer.go` 固定 `r.Run(":9092")`；`/version` 供 HEALTHCHECK |
| `exhook-server`（生产种子 = `:9020`） | exhook gRPC server | 监听地址由配置决定，**非固定值**；EMQX 侧注册到 edge 容器 IP:该端口（rbnetwork 内） |
| 6264 | pprof | `rbEdgeServer.go` 固定 |
| 6069 | ping/pong | `pong.Start()` 固定 |

> `Dockerfile` 的 `EXPOSE 9092 9500 6264` 中 9500 为历史遗留（集成测试曾用 0.0.0.0:9500），**以配置 `exhook-server` 实际值为准**；容器用 host/bridge 端口映射时别只信 EXPOSE 列表。

### 4. ⚠️ DB 升级风险专节（部署阻塞点）

`iot_message` 的 schema 与分区形态在本范围内经历了两次变化，**升级来源不同处置不同**：

1. **来源 = 1.4.7（生产 Deployment 1.7.1 现行版本）**
   - 1.4.7 的表在默认 schema（`public`）、**非分区**、无 `search_path`。
   - 1.5.3 启动时新建 `edge.iot_message`（分区表，当天分区内联）+ `search_path=edge,public` → `iot_message` 解析到 `edge` 表，**启动不报错**；但 `public.iot_message` 旧数据被遮蔽（不再读写）。
   - 处置：如需保留历史数据 → `INSERT INTO edge.iot_message SELECT ... FROM public.iot_message`（迁移后 `public` 旧表可 DROP）；不需要则忽略（旧表留在 public）。**注意 `last-read-position.txt` 会保留旧位点**，forward 从旧位点继续读新表，空读不影响正确性。
2. **来源 ∈ {1.4.8 ~ 1.5.2}（edge schema 已建、但 `iot_message` 非分区）**
   - `CREATE TABLE IF NOT EXISTS edge.iot_message` 对已存在表整条跳过 → 启动链 `ensureIotPartitions` 对该**非分区表**执行 `ADD PARTITION` → **硬错 → 启动 panic**（`storage/maintenance.go` 已明示）。
   - 处置：升级前 `DROP TABLE edge.iot_message`（放弃历史数据）或手工改造成分区表（新表 + INSERT SELECT + 改名）。
3. **MySQL 驱动**：建表未分区化（分区键须主键子集，ERROR 1503），而预建分区无条件执行 → **MySQL 部署启动即 panic**。**结论：仅支持 openGauss（pgx）**。
4. `edge` schema 自动创建依赖连接用户权限；生产由 `sh/init_db.sh` 预建库/用户更稳妥，自动建库只是兜底。
5. **search_path 收紧为单 schema（2026-11-02 起）**：DSN 由 `edge,public` 改为仅 `edge`（rbstorage.Open 结构化建连，`data/service_identity.go`）。对 public 残留旧表的环境，缺表时从"静默读写 public 旧表"（2026-10-24 事故形态）变为**直接报错 fail-fast**；1.4.7 → 新版升级路径本身不变（`edge.iot_message` 建表优先，public 旧表本就被遮蔽）。`initdb/openGauss/init.sql` 已同步收紧。
6. **sslmode 漂移**：旧 run.yaml DSN 显式 `sslmode=disable`；现 DSN 由 rbstorage 拼装，未显式传 sslmode → pgx 默认 `prefer`（先 TLS 失败回落明文）。明文 openGauss 能连；若生产网络对 TLS 握手 RST，需在共享连接配置或 rbstorage 层显式锁定。

### 5. 构建与部署链

| 环节 | 要点 |
|------|------|
| 构建 | `./scripts/build.sh`：版本号从 `rbEdgeServer.go` 的 `var Version` 提取（单一事实源，提取失败即失败）→ lint + `make test` → `CGO_ENABLED=0` 交叉编译 `ARCHS=(amd64 arm64)`（可环境变量覆盖并校验取值）→ 逐架构镜像（`DOCKER_BUILDKIT=1`，构建后校验产物架构）→ `bin/rbedgeserver_v<ver>_<arch>.tar`；Dockerfile 无 RUN 层，跨架构构建**不注册** QEMU binfmt（仅 Dockerfile 出现 RUN 层时按需注册）。**当前 v1.5.3** |
| 镜像 | `registry.openanolis.cn/openanolis/anolisos:8.8` 纯打包；COPY 二进制 + `scripts/start.sh`；`configs/config.yml` 由部署侧目录挂载（不入镜像）；WORKDIR `/usr/local/edgeserver`（与旧 1.2.24 一致，运维脚本无需改） |
| 运行 | `scripts/start.sh`：`ulimit -c unlimited` + `GOTRACEBACK=crash` + 10s 监护循环（**勿改**）；部署需挂 core dump 目录。**stdout/stderr 不再丢弃（2026-11-02 起）**：崩溃栈进 docker logs；启动期配置缺失时 10s 重拉循环会持续写全量栈，**容器需配日志旋转**（`--log-opt max-size/max-file` 或部署侧等价） |
| 热更新 | ① `docker exec edge pkill rbEdgeServer` ② `docker cp bin/rbEdgeServer_<arch> edge:/usr/local/edgeserver/rbEdgeServer`；容器不重启、不丢运行时状态、不触发 EMQX/Nacos 重连抖动 |
| cwd 约束 | `configs/config.yml` 按 `os.Getwd()` 读取 + position 文件用相对路径，**必须从 WORKDIR（`/usr/local/edgeserver`）启动**，否则 panic/位点错乱 |
| 生产挂载（1.7.x） | 仅挂 `last-read-position.txt`（单文件，需先 `touch`）+ `logs/`；**不挂**整个 WORKDIR（否则遮蔽镜像内二进制） |

### 6. 上下游契约

- **rblogserver `/save/log`**：日志上报（`log-server` 配置）。非必需，缺失仅失败重试日志噪音。
- **rblogserver `/save/log/trace`**：tracing 启用时 span 落 `rb_trace` 表，`log-server-url` 为**裸基地址**（不带路径）；需 rblogserver 侧支持 trace 校验（v1.2.x）。失败 span（SpanError 标 Error）落 `status=2(FAILED)` 且 `error_code`=状态描述（按字符截断 64）。
- **rblogserver `/save/log/v2`**：业务事件上报（tracing 启用且级别达标时），落 `rb_log_event` 表；`content.error` 为 `{message,stack}` 嵌套对象（服务端硬校验，字符串形态被 400 拒绝）。需 rblogserver 支持 v2 契约。
- **EMQX exhook**：edge 起 `exhook-server` gRPC；EMQX 侧注册 URL 指向 edge 容器 IP:端口（生产由 Deployment 脚本写 EMQX 配置；本地由 `scripts/run-local.sh exhook` 处理）。
- **endpoint gRPC（rbendpoint）**：转发链路，错误上报为本批次补齐项。
- **规则引擎**：`rulegoservers` gRPC，名称 `none` 跳过。

## 部署顺序（全新环境）

1. 备 openGauss（`rb_edge` 库 + 统一账号 `rb_app`，或确保该用户有 CREATEDB 权限）与 EMQX
2. Nacos 播种：`configs/config.yml` 指向生产 Nacos；发布 `run.yaml`（group=`rbEdgeServer`，按第 1 节补齐 `server`，可选 `tracing`）与 `cipher-aes-platform-base.yaml`（group=`DEFAULT_GROUP`，DB 连接参数）
3. 构建机 `./scripts/build.sh` → 双架构二进制 + 镜像 + `.tar`（核对 `rbEdgeServer.go` 的 `var Version`）
4. 部署机 `docker load` + `docker run`（挂载 `last-read-position.txt` + `logs/`；端口按第 3 节）
5. 验证（见下）

## 部署顺序（存量升级，生产现行 1.4.7）

1. **确认来源版本**：`docker exec edge /usr/local/edgeserver/rbEdgeServer` 无 `--version`，看 `/version` API 或镜像 tag；决定第 4 节走哪条路径（1.4.7 → 一般无阻塞；1.4.8~1.5.2 → 必须处置非分区表）
2. Nacos **重播种**：`cipher-aes-platform-base.yaml`（DB 连接参数）+ `run.yaml`（补 `server:`，删旧 `database:` / `influx-*` 键）
3. 换镜像或热更新二进制（WORKDIR/进程名不变，热更新路径唯一）
4. 观察启动日志：`RbEdgeServer WebServer started in 9092`、`连接 local emqx 成功` / `连接 remote emqx 成功`、`Started gRPC server on :<port>`；无 panic
5. 观察日维护：`created partition iot_message_p_<YYYYMMDD>`（启动链预建 7 个）
6. 验证（见下）

## 验证清单

- 探活：`curl http://<host>:9092/version` 返回 `1.5.3`
- 消息链路：设备上报 `v1/gateway/<dev>/data` → `edge.iot_message` 行数 +1（schema `edge`，注意 `\dt` 默认 search_path 看不到）
- 分区：`iot_message` 为 RANGE 分区表，存在当天分区 `iot_message_p_YYYYMMDD`（连库后 `SELECT ... FROM pg_partitions` 或 `\d+ edge.iot_message`）
- 转发：endpoint mock/真实 rbendpoint 收到 `type=FORWARD_DATA`；远端 EMQX 收到压缩主题消息
- tracing（若启用）：启动日志 `tracing enabled, service: ..., otlp: ..., logserver: ...`；触发设备数据后 Jaeger 与 rb_trace 表出现同 trace_id 链路；未启用则无该日志、无新 span
- 日志事件（tracing 启用且级别达标）：启动日志 `log event reporting enabled, min-level=..., queue-size=...`（`off` 时为 `log event reporting disabled`）；触发失败路径后 `rb_trace` 出现 `status=2(FAILED)` 且 `error_code` 非空，`rb_log_event` 同 trace_id/span_id 出现 `level=3` 行（`content.error` 嵌套非空、`resource_id`=设备名）
- 保留清理：日维护日志出现 DROP 过期分区（retention 天前的 `iot_message_p_*`）

## 遗留待办

- ~~**add-logevent-reporting 未提交/未 archive**~~（2026-09-24 已随 `3be72cb` 入库，代码+单测+E2E 全绿，openspec 三 change 已 archive）；Deployment 集成需连带核对 rblogserver 支持 `/save/log/v2` + `rb_trace.error_code`
- **本仓 `configs/run.yaml`（本地种子）已加 `tracing` 节**（enable=true / min-level=info，E2E 后保留）；生产种子是否启用 tracing 由 Deployment 决定（可选）
- **Deployment 包未集成 v1.5.3**：`边缘服务器/1.7.1` 仍为 `rbedgeserver:v1.4.7-arm64`；需替换镜像 tar + `sh/install_edge.sh` 版本号（并可选在生产种子补 `tracing` 节）。1.7.0 images 目录出现 `rbedgeserver_v1.5.2_arm64.tar`（疑似为下一版铺路），集成时以实际产物为准。
- **1.7.0 包内 edge 镜像必须同步升级**（2026-11-02）：`rbEdgeServer/run.yaml` 已删除 `database` 节，DB 连接参数改由 `DEFAULT_GROUP/cipher-aes-platform-base.yaml` 提供（统一账号 `rb_app`）；包内现为 `rbedgeserver_v1.5.2_arm64.tar`（旧代码仍读 run.yaml database），必须替换为含 platform connector 的新镜像后再启用该 run.yaml，否则 storage 拿到零值配置启动失败
- **本仓 CHANGELOG 停在 1.4.5**（2026-05-12），1.4.6~1.5.3 的部署面变化均未补记
- **`configs/run.yaml`（本地种子）与 `scripts/run-local.sh` 已入库**（2026-09-23 随 tracing commit `961a4f2` amend 合入）；run-local `nacos-seed.sh` 组 4 同时移除，本地播种改由 `scripts/run-local.sh` 启动前覆盖发布
- **rbstorage 锁伪版本**（2026-11-02）：`v0.1.0` tag 无 `Open(Config)/ConnConfig` API，暂锁 `20261102062651` 伪版本；上游打 tag 后应尽快对齐（伪版本可读性差，上游一 tag 即漂移）
- **MySQL 方言分区路径不可用**（第 4 节第 3 点，已知缺陷，未计划修复）
- `Dockerfile` EXPOSE 9500 与生产 `exhook-server=:9020` 不一致（历史遗留，建议对齐）
- tracing 采样率非热项，调整需重启；大流量先下调 `sample-ratio`
