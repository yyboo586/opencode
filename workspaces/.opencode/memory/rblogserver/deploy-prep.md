---
title: 生产部署准备清单（1.0.10 → v1.2.2）
type: howto
topic: rblogserver-deploy-prep
status: 现行
date: 2026-09-21
updated: 2026-11-25
repo: rblogserver
summary: 全新环境部署与旧环境升级的准备清单
template: howto-v1
---

# 生产部署准备清单（51d0116 起，1.0.10 → v1.2.2）

> **版本基线**：正文操作细节以 v1.2.2 为基线；v1.2.6 起写入路径切 `/api/v1/rb-log-server/{spans,log-events}`，v1.2.7 起查询路径切 `/api/v1/rb-log-server/{traces,log-events,traces/slowest}`（`/save/log/trace`、`/save/log/v2`、`/query/log/trace|v2|slowest` 不再注册），完整差异见根目录 `CHANGELOG`。
> 对齐工作区 `memory/rbruleserver/deploy-prep.md` 格式。面向全新环境部署与旧环境（1.0.10 及以前）升级。
> **现状（2026-09-23 v1.2.3 提交后更新）**：自 `51d0116`（1.0.10，origin/master）后 16 个 commit 已推 `origin/dev-openGauss-openSpec`（origin HEAD `e943cec`）；本地 tmp 另有 2 个未推 commit：`5ca3daf`（v1.2.2，慢链 Top-N）+ `326eb29`（**v1.2.3**，三表日分区统一 + 消费延迟观测 + 慢链契约收敛 + 显式装配重构 + openspec 5 change，100 文件 +5115/-3783——2026-09-22~23 工作区改动已全部入库，工作区干净）。版本号单一事实源 `cmd/rblogserver/main.go` 已随 commit 升 **v1.2.3**，双架构 tar 仍为 2026-09-21 16:40 产物（v1.2.2，不含本次）；生产 172.172.0.23 已上 v1.2.1，v1.2.2/1.2.3 均待热更新；CHANGELOG 最后条目仍停在 1.0.10，v1.2.0/1/2/3 均未补记。
> **回滚策略**：镜像回退 1.0.10 即回滚进程行为（老接口 /save/log、/query/log、/ping 全保留）；**唯一不可开关的行为变化是 DB 层**——c_log.date 列 DATETIME→BIGINT 毫秒与三张表新 DDL，升级前必须做 DB 快照，该点回退 = 恢复快照（见第 4 节）。v1.2.2 回滚只需回退二进制：其 schema 变化仅为幂等 `DROP INDEX idx_parent_time`（索引不重建无行为影响，仅少一个死索引的写开销）。

## 背景

自 `51d0116`（1.0.10）起的工作区改动构成 v1.2.0/v1.2.1/v1.2.2：服务从"Kratos 骨架 + 单表 c_log 日志"升级为**分布式日志追踪服务**——新增 Trace（rb_trace，span 一次上报）与 LogEvent（rb_log_event）两条写入链路，写入路径经 Redis Stream 异步缓冲批量落库，DB 支持 openGauss/MySQL/TiDB 多方言（Dialect 适配器层），c_log 按天分区 + 日维护任务，消费引擎整合为双 Goroutine 最终形态（PEL 认领/毒消息终结/NOGROUP 自愈），构建链切双架构（amd64+arm64）；v1.2.2 再补慢链 Top-N 查询接口（/query/log/trace/slowest），并删除 rb_trace 死索引 idx_parent_time。

## 改动概览（51d0116..5ca3daf，17 commits / 173 文件 +29840 -1719，按工作流分组）

| 工作流 | commits | 部署面影响 |
|--------|---------|-----------|
| 可观测性 API | 9201696（阶段一）、411dbd5（对齐客户端 API）、4ecba2d（完整 span 单次上报） | 4 个新 HTTP 端点（/save/log/trace、/save/log/v2、/query/log/trace、/query/log/v2）；**BREAKING** Trace 上报协议（status=0 拒绝 400、timeout_ms 删除、status 合法域收紧 [1,3]、LogEvent content string→Struct）；rb_trace / rb_log_event 两张新表（EnsureSchema 幂等自建） |
| 多方言 + 分区 | 0930a20、e9d7d62、fded9f3（openSpec Dialect 适配）、90d327d（c_log 日分区） | 驱动从 mysql 单一 → pgx（openGauss/TiDB）/ mysql 双驱动；c_log 按天 RANGE 分区 + 预建 + 过期清理（openGauss UPDATE GLOBAL INDEX）；**c_log.date DATETIME→BIGINT UTC 毫秒（BREAKING）**；repo 层统一 5s 超时 |
| 消费引擎 | 4ecba2d、e943cec | 写入从同步 SQL 改 Redis Stream 异步（rb:trace:stream / rb:logevent:stream，消费者组 rb-log-server）；批量消费（LogEvent ~370/s→~1700/s）；双 Goroutine（G1 读新 / G2 认领 PEL）；max_delivery_count 毒消息终结；NOGROUP 运行期自愈；STREAM_FULL 背压（POST 返 503） |
| 慢链查询 (v1.2.2) | 5ca3daf | 新 HTTP 端点 GET /query/log/trace/slowest（无配置面变化）；rb_trace 死索引 idx_parent_time 首次启动幂等 DROP（线上 5→4 索引，无数据变更）；nacos 客户端改用 LogDir（SDK v1.1.2 忽略 Filename，日志实写 `./logs/nacos-sdk.log`；`CacheDir: ./cache/nacos` 不变） |
| 构建部署链 | 35f2ca0（静态检查+DDL 自动初始化）、0c70780（build.sh）、90d327d（双架构） | build.sh 一次产出 amd64+arm64 二进制+镜像+.tar（版本号 main.go 提取，不注入 ldflags）；Dockerfile 从 golang:1.16 多阶段编译改为 anolisos:8.8 纯打包；start.sh 重写（core dump + 监护循环）；启动链 Nacos 必填段校验 |
| 其它 | 6681bfe、491c2a3、7f7b30e、151ff11、3a73d2f、565edb8 | 日志优化、maxlife 分批删除、openSpec/opsx 装配（部署面零影响） |

依赖变化：go.mod 新增 pgx v5.7.4、go-redis v9.18.0、lumberjack、go.uber.org/mock；CGO_ENABLED=0 静态二进制，**部署机零新系统依赖**（镜像仅 yum 装 ca-certificates + tzdata）。

## 部署准备清单

### 1. 配置链（三级，Nacos 硬依赖）

> YAML 字段与 conf.proto 一一对应；默认值核实自代码（logger.go initAppLogger / app.go buildApp 兜底 / consumer.go def*）。

**第 1 级：工作目录下 `configs/config.yaml`**（bootstrap，只含 Nacos 连接；v1.2.5 起启动命令无参数，部署侧挂载到 `WORKDIR/configs`）：

```yaml
ip: "172.172.0.9"            # Nacos 地址（空/非法 → panic "nacos config is error"）
port: 8848                   # Nacos 端口
nacosNamespace: ""           # 默认 public 的 namespace ID 是空串；nacos-sdk-go v1.1.2
                             # 在空值时不会发送 tenant 参数，直接读默认 public。
                             # 只有自建 namespace 才填其 ID（不是控制台显示名）。
                             # 现场核对: curl ".../cs/configs?dataId=run.yaml&group=log_server&tenant="
nacosClientLogAge: 3         # SDK 日志轮转天数（有默认值）
nacosClientLogLevel: "warn"  # SDK 日志级别（有默认值）
endpoint1: "http://<host>:18008"  # 注册到 Nacos 的实例端点（服务发现用），不填则不暴露端点
endpoint2: "grpc://<host>:19009"
```

**第 2 级：Nacos `run.yaml`**（group=log_server, dataID=run.yaml，拉取失败 → panic，**无本地 fallback**）。必填段校验（conf.go）：`server` / `redis` 缺失 → panic `nacos config incomplete: [...]`；`data.maxlife` 由 applyPlatformConn 校验。**本文件只保留非连接参数**——DB 与 Redis 的 host/port/password 由第 3 级平台配置提供。可直接复制的模板：

```yaml
server:                      # 必填段（缺失 → panic）
  http:
    addr: 0.0.0.0:18008
    timeout: 1s
  grpc:
    addr: 0.0.0.0:19009
    timeout: 1s

data:                        # 必填段（data.maxlife 缺 → panic）
  maxlife: 6                 # c_log 保留天数（语义 = 不少于 N 天，实际 N~N+2）
                             # 不再写 database：DSN 由平台配置 + rbstorage.BuildDSN 生成

redis:                       # 必填段（缺失 → panic）
  # addr / password 由平台配置提供
  trace_stream: "rb:trace:stream"
  logevent_stream: "rb:logevent:stream"
  consumer_group: "rb-log-server"
  consumer_name: "consumer-1"
  read_count: 10             # XREAD 单次批量数
  block_ms: 1000             # XREAD 阻塞时长（建议 < read_timeout_ms）
  stream_max_len: 500        # Stream MAXLEN 背压上限（超限 POST 返 503）
  dial_timeout_ms: 1000
  read_timeout_ms: 2000
  write_timeout_ms: 1000
  claim_min_idle_ms: 15000   # G2 认领最小空闲时长；0 → 默认 15000（consumer.go:105）
  max_delivery_count: 5      # 毒消息投递上限，达到 ACK 丢弃；0 → 默认 5
  claim_poll_ms: 3000        # G2 认领轮询间隔；0 → 默认 3000

trace:                       # 非必填；全部 0 值走默认（app.go buildApp 兜底）
  clean_interval: 3600       # 过期清理轮询间隔（秒）；0 → 默认 3600
  retention_ttl: 604800      # Trace 保留周期（秒）；0 → 默认 604800（7 天）
  pre_create_months: 3       # 分区预建月数；0 → 默认 3
  partition_interval: 86400  # 分区检查轮询间隔（秒）；0 → 默认 86400

app_log:                     # 非必填；整段缺省走默认（logger.go:20-30）
  filename: "./logs/app.log" # 默认 ./logs/app.log
  max_size: 100              # 单文件 MB；默认 100
  max_age: 7                 # 保留天数；默认 7
  max_backups: 10            # 保留份数；默认 10
  local_time: true           # 默认 true
  compress: false            # 默认 false
  level: "info"              # debug/info/warn/error；默认 info
```

注意：
- **第 3 级：Nacos `cipher-aes-platform-base.yaml`**（group=DEFAULT_GROUP，服务端加密）——DB `driver/host/port/user/password/池` 与 Redis `host/port/password` 的唯一来源；`driver` 与 rbstorage 驱动名一致（`mysql` / `pgx`），DSN 由 `rbstorage.BuildDSN` 按方言拼装（mysql 单地址 / pgx URL），库名固定 `rb_log`、schema 固定 `log`（`internal/conf/service_identity.go`）。文件缺失 → 启动 panic `platform conn db driver is empty`
- **私有 schema（2026-10-30）**：pgx 部署时 DSN 带 `search_path=log`，`NewData` 内 `CREATE SCHEMA IF NOT EXISTS log`（失败即启动失败）；不做 `current_schema()` 校验——DSN 固定了 search_path，schema 缺失时首条建表 DDL 直接报错。**边缘 `rb_log` 库的 public 旧表因此不再可见**——发新镜像前必须先完成 public→log 迁移（`SET SCHEMA` 不移动子分区，需逐个搬）
- `trace` 段**删了** `scan_interval` / `scan_delay` / `scan_page_size`（4ecba2d，旧 key 被忽略无害，播种时不要再写）
- 老 1.0.10 run.yaml@@log_server@@public（仅 16 行：server/data(mysql DSN 172.172.0.10)/redis(172.172.0.24:6379, read/write_timeout)）**不可直接沿用**——缺 redis Stream 全部参数与 trace 任务段，按上面模板重播种
- 本仓库参考样例：`configs/run.yaml`（已入库模板，字段与生产一致、值为测试环境值；`scripts/run-local.sh` 启动前发布到 Nacos；**不再含 data.database**）
- nacos 客户端日志（v1.2.2）：SDK v1.1.2 忽略 `LogRollingConfig.Filename`，实际按 `LogDir` 写 `./logs/nacos-sdk.log`（容器内 `/usr/local/rblogserver/logs/`；`LogDir` 缺失时 SDK 默认当前目录）——挂只读卷/持久卷时留意日志与缓存（`./cache/nacos`）落盘位置

### 2. 依赖服务

- **Nacos**：配置中心（run.yaml）+ 注册中心（服务注册，endpoint 上报）。启动顺序第 2/4 步，任一失败 fail-fast panic，无重试
- **数据库**：`driver: pgx` → openGauss/TiDB（5432）；`driver: mysql` → MySQL（3306）。启动期 sql.Open+Ping（5s 超时）+ 三表 EnsureSchema + **c_log 日维护首跑（fail-fast，失败 → main panic）**
- **Redis**：Stream 异步落库必经。启动期 XGroupCreateMkStream 建消费者组（fail-fast）；运行期 NOGROUP 自愈（组被删时 EnsureGroup 重建）
- 三张表 DDL 权威在 repo 源码（IF NOT EXISTS 幂等）：c_log（老表新 DDL）/ rb_trace（新）/ rb_log_event（新）

### 3. 端口面

- 监听：18008（HTTP）/ 19009（gRPC），与旧版一致；**EXPOSE 从老镜像的 8000/9000 修正为 18008/19009**
- 出站新增：DB（5432/3306）、Redis（6379/6380）、Nacos 8848（旧版本就有）
- 二进制内 WORKDIR 变化：老镜像 `/usr/local/rblogserver/bin/rblogserver/`（二进制在子目录）→ 新镜像 `/usr/local/rblogserver/`（根目录，运维脚本/docker cp 路径需跟着改）

### 4. ⚠️ 存量 MySQL 升级风险专节（部署阻塞点）

老生产 DB = MySQL 172.172.0.10/rb_log（1.0.10 在用）。两个不可回避的兼容点：

1. **c_log.date 列类型**：新代码按 BIGINT UTC 毫秒读写（INSERT 写 UnixMilli、Query 用 sql.NullInt64 scan）。`CREATE TABLE IF NOT EXISTS` 对已存在的老表（date DATETIME）整条跳过 → 新代码往 DATETIME 列写 BIGINT 会得到错误数据，scan 侧 `NullInt64` 对 DATETIME 直接报错。**必须 DROP TABLE 重建**（clog-day-partition-drop change 已声明"部署路径本就是 DROP TABLE 重建"，老数据放弃）或手工 ALTER+数据迁移
2. **分区与启动 fail-fast**：c_log 日维护**首跑在 buildApp 装配链内，失败 → main panic**。MySQL 建表 DDL **无 PARTITION**（c_log/rb_trace/rb_log_event 三表 mysql 分支均无分区），而日维护固定跑 `ListPartitions → ADD PARTITION`——非分区表上 ADD PARTITION 报错 → **MySQL 驱动下启动即 panic**。集成测试对 MySQL 已 skip 分区路径（greeter_test.go:688 "MySQL schema 未实现分区管理"），该路径从未实测。**结论：升级环境建议切 openGauss（pgx）驱动**；若必须 MySQL，需先解决此矛盾（改造代码或手工预建分区表）
3. rb_trace/rb_log_event 为全新表，无存量迁移问题；MySQL 下它们无分区，过期清理走 CleanExpired 行级 DELETE（openGauss 走分区 DROP），语义均可达

### 5. 构建与部署链

| 环节 | 要点 |
|------|------|
| 构建 | `./scripts/build.sh`：mock 生成（`go generate ./...`，幂等）→ lint → `make test`（biz/service/data 全量，需 openGauss+txsql+Redis）→ 双架构交叉编译（自动注册 QEMU binfmt）→ 逐架构镜像 → `bin/rblogserver_v<ver>_<arch>.tar`（2026-10-30 起构建链不含 e2e；黑盒验收外置到 `z_pytest/rblogserver/`）。版本单一事实源 main.go `var Version` |
| 镜像 | anolisos:8.8 信创底座，纯打包不编译；WORKDIR `/usr/local/rblogserver`（老 1.0.10 生产 WORKDIR 相同但二进制在子目录）；CMD `./start.sh` |
| 运行 | start.sh：`ulimit -c unlimited` + `GOTRACEBACK=crash`（core dump 事故复盘）+ 10s 监护循环（勿改 exec）；部署容器需 `--ulimit core=-1`，core 落 `/usr/local/rblogserver/core` |
| 热更新 | ① `docker exec <c> pkill rblogserver` ② `docker cp bin/rblogserver_<arch> <c>:/usr/local/rblogserver/rblogserver`（**注意与老版路径不同**：老版在 `/usr/local/rblogserver/bin/rblogserver/rblogserver`）；容器不重启、不丢状态、不触发 Nacos/DB/Redis 重连抖动 |
| 启动 | 无启动参数（v1.2.5 起）：进程读工作目录下 `configs/config.yaml`；容器内 `start.sh` 先 `cd /usr/local/rblogserver` 再裸跑二进制，裸机在仓根跑 `./bin/rblogserver`。部署侧挂载点 `WORKDIR/configs`，`/configs` 仅过渡期兼容 ≤1.2.4 二进制/镜像 |

### 6. 上游客户端契约（18008 调用方盘点，2026-09-20 核实）

| 调用方 | 接口 | 状态 |
|--------|------|------|
| rbEdgeServer（rblog 库直发） | POST `/save/log`（老 Greeter 接口，c_log） | **保持不动**，新版本仍注册；config `log-server: http://...:18008/save/log` |
| rbruleserver（v1.1.0 LogServerSpanExporter） | POST `/save/log/trace`（span 一次上报，body 为 Trace 字段展开非嵌套） | 已对齐：id>0、status∈[1,3]、start/end/cost_ns 必填；`resource_id` 携带 device.id；OTel Unset/Ok→1、Error→2 |
| rblogclient（独立库 + bench） | POST `/save/log/v2`（LogEvent，camelCase JSON） | **尚无生产集成**（rbIotDataCenter/rbiotserver 均未引入），为未来客户端准备 |
| rbiotserver / rbIotDataserver | 无直连 | 经 MQTT/内部链路，不调 18008 |
| 运维/前端 | GET `/query/log`（老 Greeter）、GET `/api/v1/rb-log-server/traces`、GET `/api/v1/rb-log-server/log-events`、GET `/api/v1/rb-log-server/traces/slowest`、GET `/ping` | 查询参数 camelCase（traceId/startTime/pageSize/windowDays/limit）；旧 `/query/log/trace|v2|slowest` 自 v1.2.7 起硬切 404；status 过滤合法域 [1,3]，传 "0" 返 400 FILTER_INVALID；slowest 越界（windowDays>30 或 limit>10）返 400 FILTER_INVALID |

**BREAKING 协议变更（4ecba2d）**：Trace 从"两次上报（status=0 start + status=1/2 end）"改为"完整 span 一次上报"；旧协议 status=0 报文返 HTTP 400；`timeout_ms` 字段删除（DDL 列保留 DEFAULT 0 不再写）。升级瞬间 Stream 中残留旧格式消息被新校验拒绝后 ACK 跳过，无兼容代码。

**v1.2.2 新增慢链接口（5ca3daf；2026-09-23 契约调整）**：`GET /query/log/trace/slowest?windowDays=&limit=` —— 缺省 1 天（now−24h）/ 3 条，上限 30 天 / 10 条，越界 400 FILTER_INVALID（**BREAKING**：旧 windowMinutes 参数与 10min 缺省已废除）；按「根 span 落窗」选链，返回完整链 span 时序（响应含 total_cost/start_time_ms/end_time_ms 与回显窗口；span_count/error_span_count 字段已废除；Trace.status 输出枚举值名字符串 COMPLETED/FAILED/TIMEOUT），纯查询无写入协议影响。

## 部署顺序（全新环境）

1. 备好 DB（建议 openGauss，建库 rb_log + 用户；MySQL 路径见第 4 节风险）与 Redis（Stream 由启动链自建）
2. 准备 Nacos：`configs/config.yaml` 指向生产 Nacos（namespace 按 Nacos 后端类型定）；在 Nacos 播种 `run.yaml`（group=log_server），复制第 1 节可直接复制的模板填写
3. 构建机 `./scripts/build.sh`（先核对 main.go 版本号与 CHANGELOG）→ 产物 .tar + 双架构二进制
4. 部署机 `docker load` + `docker run`（`--ulimit core=-1`；端口 18008/19009；配置目录挂到 `/usr/local/rblogserver/configs`，启动命令无参数）
5. 验证（见下）

## 部署顺序（存量 1.0.10 升级）

1. **DB 快照**（唯一不可开关变化点）
2. 处理 c_log 存量：DROP 重建（丢旧日志）或 ALTER+迁移（date→BIGINT 毫秒）；**若留 MySQL 驱动，先解决分区首跑矛盾（第 4 节），否则切 openGauss**
3. Nacos run.yaml 重播种（复制第 1 节模板；旧 16 行模板缺 redis Stream/trace/app_log 参数；scan_* 键删除）
4. 换镜像或热更新二进制（注意二进制路径从子目录变根目录，docker cp 目标路径要改；v1.2.1→v1.2.2 直接热替换二进制即可，首次启动 EnsureSchema 自动删死索引 idx_parent_time）
5. 灰度观察消费引擎日志（双 G 启动、PEL、毒消息计数）与日维护任务日志
6. 验证

## 验证清单

- 探活：`curl http://<host>:18008/ping`（老接口，验证 Greeter 链路完好）
- span 写入链路：POST `/save/log/trace`（完整 span JSON，status=1/2/3，id/timestamp/trace_id/span_id/start/end/cost_ns 必填）→ 200；再 `curl "http://<host>:18008/api/v1/rb-log-server/traces?traceId=<id>"` 回查命中；status=0 → 400
- 慢链接口（v1.2.2）：`curl "http://<host>:18008/api/v1/rb-log-server/traces/slowest?windowDays=1&limit=3"` → 200，traces[] 按 totalCost 降序、链内 spans 按开始时间升序、spans[].status 为 "COMPLETED" 等值名字符串；windowDays=31 或 limit=11 → 400 FILTER_INVALID
- 上游真实链路：rbruleserver `[tracing] log_server_url` 指向本服务后触发设备数据 → rb_trace 表出现 SERVER→链→节点→mqtt.publish 序列（同 trace_id）
- 消费引擎：启动日志出现 `task clog_daily_maintenance started` / `clean_expired` / `ensure_partitions` 三任务 + gRPC/HTTP listening；Redis 侧消费者组 rb-log-server 存在
- 日志：`logs/app.log`（app_log 段；level 由配置控制）
- 回滚面：镜像回退 1.0.10 后 /save/log、/query/log、/ping 正常（前提：第 2 步若 DROP 重建过 c_log，需恢复快照）

## 遗留待办

- **v1.2.5 镜像未打**（2026-10-30 版本定案 1.2.6 → 1.2.5：两批改动并一个提交、一条 CHANGELOG）：源码版本号 1.2.5（启动命令去 `-conf`，改按工作目录读 `configs/config.yaml`）。部署侧两个包已同步改引用：`物联网服务器/1.7.1-ChengDu-Bank`（`IMAGE=rblogserver:1.2.5`，双挂载 `WORKDIR/configs` + 过渡 `/configs`）、`边缘服务器/1.7.0`（`RBLOG_VERSION=v1.2.5`，脚本/clean.sh/README/CHANGELOG 同步，`images/` 里仍是旧的 `rblogserver_v1.2.0_arm64.tar` 待替换）；pytest 栈（z_pytest/rblogserver）seed 超时值与默认镜像 tag 已按 1.2.5 修复（batch 1s + claim 3s 保秒级恢复用例）。需 `./scripts/build.sh` 产出镜像/tar 后部署包才能装；确认线上不再运行 ≤1.2.4 二进制后可删 `/configs` 挂载
- **CHANGELOG 无 v1.2.0 / v1.2.1 / v1.2.2 条目**（最后停在 1.0.10，需补记五个工作流的部署面变化）
- **v1.2.2 未推远端且生产未热更新**：本地 tmp 领先 `origin/dev-openGauss-openSpec` 1 个 commit（`5ca3daf`）；172.172.0.23 生产机仍为 v1.2.1（慢链接口不可用、死索引未删）
- **MySQL 方言分区路径未实测**：集成测试 skip（greeter_test.go:688），启动期日维护 fail-fast 风险悬置（第 4 节）
- rbiotserver / rbIotDataserver 未接 rblogclient（/save/log/v2 LogEvent 暂无生产调用方）；老镜像 start.sh 的 pgrep 检查对象写的是 `rbiotserver`（复制粘贴 bug，监护循环形同虚设——随老镜像淘汰，不修）
- 本地演示环境（local/docker-compose logserver 容器）走 alpine + 工作区 go build，非 `scripts/build.sh` 产物链，与生产链路不同源，勿以它验证生产部署

## 线上 DDL 核对结论（2026-09-20，gsql \d+ 实测 rb_log 库）

- **c_log / rb_log_event ✅ 一致**（date=bigint + RANGE(date) 日分区 14 个；PK(id,timestamp) LOCAL + jsonb），无需操作
- **rb_trace ⚠️ 旧 dev 版形态 → ✅ 已处置**（2026-09-20 热更新前）：cost_ms→cost_ns + 3 个 HTTP 列已就位（v1.2.1 写入链路实测通过），线上表与源码 DDL 一致
- **v1.2.2 待部署（2026-09-21，产物已打）**：首次启动 EnsureSchema 执行 `DROP INDEX IF EXISTS idx_parent_time`（幂等，无需手工 DDL；该索引为死索引，EXPLAIN 实测永不命中）——线上 rb_trace 索引由 5 个变 4 个（PK(id,timestamp) / idx_span_id 唯一 / idx_trace_id / idx_status_time），其余表 DDL 无变化；部署窗口等待热更新后补记实测
- **已拍板：表名不改 t_ 前缀**（用户提过对齐 rbiotserver，实测工作区无统一约定：rbiotserver 全 t_ / rbEdgeServer iot_message 无前缀 / rblogserver c_+rb_；改名无收益且破坏回滚兼容——1.0.10 老代码只认 rb_trace）
- **v1.2.1 热更新完成（2026-09-20，172.172.0.23 生产机）**：span 验证全链通过——POST /save/log/trace 200 → 3s 内消费落库 → /query/log/trace 回查字段逐项一致 → SQL 复核 count=1 / max(cost_ns)=1500000000；验证报文模板见会话记录（validateTrace 必填 id/timestamp/trace_id/span_id/start/end/cost_ns + status∈[1,3]）
- **上线后数据分析首查（2026-09-20 15:03）**：2397 span / 703 链路，root=traces（703=703，链路完整）；全部 status=1 零失败；真实流量 = rbruleserver rulechain 链路（SendDeviceData 601 / node_* / mqtt.publish），性能画像 avg 0.3~3.3ms、P95 ≤11.7ms、max 20ms（除验证报文 1500ms）；慢调用集中在 rulechain.execute s8wdG1N3YBD7（P95 11.7ms）与 mqtt.publish；分区落区正常（全部 rb_trace_p_202609）。数据增长 ~1200 span/h，与 rbruleserver 上报节奏相符
- v1.2.1 / v1.2.2 产物已重打（2026-09-20 / 2026-09-21 16:40 build.sh 全链通过：mock 生成→lint 0 issues→单测+集成测试 openGauss-row 全 ok→双架构镜像+tar）；bin/ 下 v1.2.0/v1.2.1 tar 为旧产物未清理
- `scripts/build.sh` 第 0/5 步 `go generate ./...` 幂等重建同包 mock（`mock_*_test.go` 被 .gitignore 排除，fresh clone 缺失曾致 lint typecheck 失败；wire 已移除，cmd/ 无生成物）
- 配置模板统一为 `configs/run.yaml`（入库；字段与生产一致、值为测试环境值；`scripts/run-local.sh` 启动前发布到 Nacos；测试契约 clean_interval 15 / retention_ttl 1）
