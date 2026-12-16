# 本地启动服务（rbiotserver）

> 项目事实：本地把 rbiotserver 跑起来需要什么、配置链怎么走、哪里会炸。
> 播种与环境部署由 run-local skill 负责（nacos-seed.sh / nacos.sh / emqx.sh / db.sh），本文不重复其内容。
> 本地推荐 Docker（`bash scripts/run-local.sh`）；手工裸跑仅用于排查。
> 对齐 rbIotDataserver 的 run-local.md（见 `memory/rbIotDataserver/run-local.md`）。

## 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| openGauss | 5432 | 主库（test_user/<run-local 口令>/test_db_pg；14 表 EnsureSchema 启动自建） | MustInitExecutorFromConfig fail-fast panic |
| Nacos | 8848 | Nacos 模式下全部配置来源（group=iot_server，11 dataId） | 404 静默零值 → 下游 panic |
| EMQX | 1883 | MQTT 回环 + exhook 触发源（必起；连接失败无限重试不 panic） | mqttclient 重连日志噪音；设备消息链路不可用 |
| cert/ | — | https/grpc 的 mTLS 证书（镜像内 `/usr/local/rbiotserver/cert`，仓内 cert/ 随镜像 COPY） | PowerMeterApiForwardInit 读证书 panic |
| rbIotDataserver | 9090 | gRPC 数据服务（设备数据落库） | grpc.Dial 惰性重连，服务仍可起 |
| rulego/powermeter | 9527/9528 | 规则引擎/电量计量（外部 gRPC） | 重连日志噪音，不 panic |

> **go run 不可用**：cert 路径按 `os.Executable()` 解析（api/power_meter_forward.go:43、power_meter_server_client.go:192），`go run .` 二进制在 /tmp → 证书读取 panic。Docker 路径已规避（镜像内二进制与 cert/ 同在 `/usr/local/rbiotserver`）；手工裸跑必须 `go build -o rbiotserver .` 后从仓根运行（execDir=仓根 → cert/ 命中；仓根二进制被 .gitignore:279 rbIotServer 忽略）。

## 配置链（configserver.yml → Nacos group=iot_server / configs/*.yml → 各模块）

入口：`configs/configserver.yml`（ip/port 非空 → 走 Nacos，group 均为 `iot_server`；任一为空 → 走本地模式，读同目录 yml）。

**双模式说明**（本地文件只在 ip/port 为空时生效，非 Nacos 故障时的 fallback）：

- **Nacos 模式**（默认，configserver.yml 已提交 ip: 127.0.0.1/port: 8848）：11 个 dataId 从 Nacos 读，播种由 nacos-seed.sh 组 2 负责
- **本地模式**（configserver.yml ip/port 置空）：按模块读取 configs/ 下本地 yml；仓内已补 `platform-base.yaml`（Nacos 播种用）与 `db_config.yml`（本地 SQL 连接），其余模块文件按需自建
- 本地模式**按模块读取**：被模块引用的 yml 缺失 → ReadFile panic
- 切换方式：临时清空 configserver.yml 的 ip/port

**字段真相源约定**：字段词表以 struct 定义为真相源（下表"真相源"列）；播种内容以 nacos-seed.sh 为准；configs/*.yml 为本地模式模板，三处键名一致。

### 总览（main 启动序 rbiotserver.go:45-172）

| dataId | 本地文件 | 消费方 | 缺失后果 |
|---|---|---|---|
| database | db_config.yml | database.NewDb → MustInitExecutorFromConfig + 3 个 TTL 服务 | host/dbname 空 panic；**maxdatalife<=30 panic** |
| device_acl | device_acl.yml | config.ReadDeviceACLConfig | 空列表安全（ACL 放行） |
| （log） | — | log.Init + RegisterStorageHook | hook 未注册时 console 输出，不写 DB |
| device_api | device_api.yml | config.NewDeviceApi | 零值：下行方法名空 |
| session | session_config.yml | services.Init（CookieStore） | secret 空仍可起，会话不安全 |
| worker | worker_config.yml | worker.NewDispatcher | 0 兜底 10000 |
| visual_device | visual_device.yml | visual.StartChceckVisual | interval 0 → 忙循环，勿置 0 |
| grpc | grpc.yml | dataserver.InitGrpcConnect / bypass / rulego / powermeter | dataserver ip 空 → grpc.Dial panic；其余惰性 |
| https | https.yml | PowerMeterApiForwardInit + CenterApiForwardInit | **PowerMeterApi.Servers 空 → panic**；center 空 url → disabled |
| server | server.yml | graceful.Run（HTTP 监听）+ 控制 API JWT | port 空 → 监听失败；**jwt_secret 缺失/空白 → panic**；ntp-port 留空跳过 NTP |
| emqx | emqx_api.yml | mqttclient.Connect | ip/port 空 → 连 ":1883" 失败重试 |
| system_topic | system_topic.yml | exhook 分流 + Intercept 订阅 + NewSystemTopic 正则编译 | 空串正则安全，但设备消息全部不匹配 |

### 字段表

#### database（DbConfig，publicdata/database_data.go:3；yaml.v3 无 tag → 字段名小写）

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| driver | string | **是** | SQL 方言：pgx（openGauss/PG 系）/ mysql（MySQL 系）；缺/非法 panic | database_data.go:6 |
| host / port / user / password / dbname | string / int / string / string / string | **host、dbname 是** | 结构化连接字段（平台共享配置覆盖）；DSN 由 rbstorage.Open 拼装，userinfo 转义在库内 | database_data.go:9-13 |
| maxdatalife | int | **是(>30)** | log/mqtt_msg TTL 天数；≤30 → StartMaxLogLifeServer/StartMaxMqttMsgLifeServer panic（database.go:106/152） | database_data.go:14 |
| maxforeverydatalife | int | 否 | forever_data TTL 天数；≤0 → 该 TTL 静默跳过 | database_data.go:15 |

注意（2026-11-02 起结构化连接）：dsn 字段退役，host/port/user/password/dbname 由平台共享配置 cipher-aes-platform-base.yaml 覆盖，DSN 由 rbstorage.Open 拼装；Nacos dataId=database 只留业务参数。旧 dsn 版内容不再生效 → `nacos-seed.sh --force` 覆盖。与 rbIotDataserver database（SqlConfig，多 maxopenconns 等池键）仍是不同词表，勿混用。

#### device_acl（DeviceACL，config/device_acl_config.go:12）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| publish | []string | 否 | 空安全 |
| subscribe | []string | 否 | 空安全 |
| pubsub | []string | 否 | v1/gateway/{{clientid}} 主题族 ACL（模板 key 用 clientid 占位） |

#### device_api（DeviceApi，config/device_api_config.go:18）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| method.reboot | string | 否 | 设备重启方法名（devices/0device_reboot.go:58） |
| method.uploadlog | string | 否 | 日志上传方法名（worker/job/device_log_upload.go:56） |
| method.deletesubdevice | string | 否 | 删子设备方法名（worker/job/delete_gateway_device_job.go:62） |

#### emqx（EmqxConfig，config/emqx_config.go:10）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| ip | string | 是 | mqttclient 连接地址 |
| port | string/int | 是 | 1883 |
| republishflag | string | 否 | 拦截器回发前缀（exhook_gao.go:562 去前缀防环） |
| maxluapool | int | 否 | Lua 池大小 |
| returntopic | string | 否 | 下行回环 topic，默认 mqtt/message/return/rb；**双实例须不同** |
| clientid | string | 否 | MQTT client ID，默认 mqtt_message_return；**双实例须不同（后连踢前连）** |

#### grpc（GrpcConfig，config/grpc_config.go:9）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| dataserver.ip/port | string | **是** | rbIotDataserver 地址（默认 127.0.0.1:9090）——InitGrpcConnect 空值 grpc.Dial panic |
| bypassserver.appid/appsecret/bypassport | string | 是 | bypass gRPC 监听 :12671 |
| rulegoservers.servers | []{server,name} | 否 | rulego gRPC 列表（默认 127.0.0.1:9527）；空 → 惰性无连接 |
| powermeterservers.cacertfile/certfile/keyfile | string | 否 | **execDir 相对**；服务列表非空时按此加载 mTLS |
| powermeterservers.servers | []{server,name} | 否 | 电量计量 gRPC（默认 127.0.0.1:9528） |

#### https（HttpsConfig，config/https_config.go:8）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| powermeterapi.cacertfile/certfile/keyfile | string | **是** | **execDir 相对**（api/power_meter_forward.go:43 启动即读，缺失 panic） |
| powermeterapi.servers | []{forwardurl,name} | **是** | **空 → PowerMeterApiForwardInit panic**（:30） |
| center-server.url/secret | string | 否 | 空 → center forward disabled（日志行） |

#### server（SinoServer，config/server_config.go:10）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| port | string | **是** | HTTP 监听（本地 8008；graceful.Run(":"+port)） |
| ip | string | 否 | 固件升级下载 URL 用 |
| ntp-port | string | 否 | **留空**跳过 NTP（123 特权端口，非空需 root） |
| jwt_secret | string | **是** | 控制 API（`/api/command/*`）JWT 签名密钥；缺失/空白启动 panic（`server_config.go:45`）；本地值需与 edge 侧 `jwt-secret` 一致（`nacos-seed.sh` 已同步播种） |

#### session（SessionConfig，config/session_config.go:10）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| secret | string | 是 | CookieStore 密钥（services.go:67） |
| path | string | 否 | 默认 / |
| maxage | int | 否 | 604800 |
| httponly | bool | 否 | **写 True**（default 标签装饰性，yaml.v2 解析 "True"→bool） |

#### worker（WorkerConfig，config/worker_config.go:11）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| maxworker | int | 否 | 0 兜底 10000 |
| maxcachequeue | int | 否 | 0 兜底 10000 |

#### visual_device（VisualDeviceConfig，config/visual_device_config.go:10）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| onlinecheckinterval | int | **是(勿 0)** | 在线检查周期秒；0 → 忙循环（checkonline.go:38） |
| retrycount | int | 否 | 在线重试次数 |
| subdevicecheckinterval | int | 否 | 子设备离线识别周期小时 |

#### system_topic（SystemTopicConfig，config/system_topic.go:13）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| topic | []string | 否 | Intercept 订阅主题（server.go:68） |
| offtopic/onlinetopic/eventtopic/rpctopic/datatopic/attributetopic/responsetopic | string | 否 | 网关设备主题族（{{clientid}} 占位） |
| edgeforwardtopic/edgeforwardcompresstopic | string | 否 | edge 转发分流（exhook_gao.go:431/488） |
| edgeattributetopic/edgerpctopic/edgenoticetopic | string | 否 | edge 子设备主题族 |
| attributedirecttopic/eventdirecttopic/datadirecttopic/responsedirecttopic | string | 否 | 直连设备主题族 |

### 通用注意

- **`default:` 标签装饰性**：go.mod 无 defaults 库（仅 jinzhu/configor 用于死代码 web_socket.go），缺字段 = 零值
- **execDir vs wd 双锚点**：configs/*.yml 按 `os.Getwd()`（仓根）；cert 按 `os.Executable()`——两者都满足 = 仓根 build + 仓根运行
- **yaml.v2 非严格模式静默忽略未知键**（多数 config 用 yaml.v2）；database.go 用 yaml.v3（同规则）
- 死代码提示：config/web_socket.go NewWebSocketConfig 无人调用；config/mysql_config.go 注释掉；websocket 30009 无监听

## 启动步骤（Nacos 主线）

1. **起环境**（run-local skill）：`db.sh`（openGauss）+ `nacos.sh` + `emqx.sh` + `mongo.sh`（rbIotDataserver 需要时）
2. **播种**：`nacos-seed.sh`（幂等；组 2 播 11 个 iot_server dataId；曾缺 maxdatalife 的旧 database 记录须 `--force` 一次覆盖）
3. **表就位**：无需手动——services.Init 启动时 14 个 repo EnsureSchema 自建（DDL 内嵌源码，幂等 IF NOT EXISTS，失败 panic）
4. **启动（Docker，推荐）**：仓根 `bash scripts/run-local.sh`
	- host 编译 → `docker build` → 容器 `rbiotserver-local`（`--network host`、`--user`、`--rm`）
	- `configs/` 整目录只读挂到 `/usr/local/rbiotserver/configs`；`cert/`、`public/` 随镜像打入
	- 状态外置：默认 `$HOME/local/rbiotserver`（`RBIOT_STATE_DIR` 覆盖），`logs/` 与 `nacos/` 落该目录，仓库根不留运行目录
	- 构建前检查 `public/index.html`；启动前播种 platform-base、预检 8008/9000/12671/7460；同名容器残留按提示 `docker stop rbiotserver-local`
	- `SKIP_BUILD=1 bash scripts/run-local.sh` 复用已有 `rbiotserver:local` 镜像
	- 手工裸跑（仅排查）：`go build -o rbiotserver . && ./rbiotserver`（仓根 build + 仓根运行）
	- 9090/9527/9528 为目标 gRPC（不存在则重连日志噪音）
5. **成功判据**（容器 stdout 与 `$RBIOT_STATE_DIR/logs/app.log`，顺序对齐 phase3-sql-run/run.log 实测）：
	- `Center server url or secret is empty, center forward disabled`（url 空时预期行）
	- `Started bypass server on ::12671`
	- `Started gRPC server on ::9000`
	- `连接 emqx 成功`
	- `Start Server 2.8.11   8008 port......`（主成功行，版本随 var Version 漂移）
6. **HTTP 自测**：`curl http://127.0.0.1:8008/api/auth/login`（登录接口在 web/routes.go:29，前缀 /api）

## 完整消息链路（可选，跑通设备消息需要）

rbiotserver 的价值在 MQTT 消息处理；服务能起 ≠ 消息链路通。设备消息从 EMQX 经 exhook gRPC 进 rbiotserver（:9000），处理后经 mqttclient 回发 EMQX 回环 topic。

- **EMQX exhook 注册**（一次性，重启 EMQX 丢失需重做；会覆盖 edge 注册，二选一）：
	```bash
	bash scripts/run-local.sh exhook
	docker exec emqx emqx ctl conf show exhook   # 验证 servers
	```
- **t_mqtt_user 数据**：exhook OnClientAuthenticate 校验 `md5(password+salt)`（exhook_gao.go:186）。rbiotserver 自身 mqttclient 硬编码 system_user 口令（见 client.go:83-84）——**test_db_pg 的 t_mqtt_user 为空**，设备接入前需插入：
	```sql
	-- password = md5(明文+salt)；system_user 口令见 client.go:83-84
	INSERT INTO t_mqtt_user (username, password, salt) VALUES
	  ('system_user', 'de967f81a9769c32e36446095d2d5329', 'UZnG8Y2x');
	```
	（rb_iot 库有完整用户数据可参考/拷贝；本地造数也可走 systest）

## 已知坑

- **`go run .` 必炸（手工路径）**：cert 按 os.Executable() 解析 → /tmp/go-build 下无 cert/ → PowerMeterApiForwardInit 读证书 panic。Docker 路径已规避；手工路径一律 build + 仓根运行
- **docker build 缺 `public/index.html` 必失败**：`.dockerignore` allowlist 下报 `failed to compute cache key: "/public": not found`；`scripts/run-local.sh` 在构建前按 `scripts/build.sh` 同一提示退出，先补管理台产物
- **非 root 运行需可写目录外置**：容器 `--user $(id -u):$(id -g)`，`logs/`（应用/Nacos 日志）与 `nacos/cache` 必须挂到可写状态目录；run-local 已挂 `$RBIOT_STATE_DIR/logs` 与 `nacos/`
- **Nacos 404 静默**：GetConfig 未命中时 content=""（nacos.go 不查 err）→ 零值配置传播，panic 在下游（排查先核 dataId 是否播种：`curl "http://127.0.0.1:8848/nacos/v1/cs/configs?dataId=database&group=iot_server"`）
- **database dataId 旧内容与新词表不匹配**（2026-09-03 前=dataserver SqlConfig 词表缺 maxdatalife → TTL panic；2026-11-02 起结构化连接，旧 dsn 版内容 → host/dbname 空 panic）→ `nacos-seed.sh --force` 覆盖
- **https 空 servers panic**：PowerMeterApiForwardInit 空列表即 panic——本地模板已含占位 server，勿删
- **EMQX clientid/returntopic 双实例互踢**：同连一个 EMQX 的两实例 clientid 必须不同（emqx_config.go:20-24 注释）
- **EMQX 重启丢 exhook 配置**：exhook 注册走 conf load 是运行时态，容器重启回到 servers=[]（需重注册或持久化进 emqx.conf）
- **ntp-port 勿填 123**：本地非 root，UDP 监听失败 panic；留空跳过
- **test_db_pg 共享库**：与 rbIotDataserver 共用（t_device/t_forever/t_log 等表两仓都会 EnsureSchema/读写）——两仓同库跑是既定形态，但注意 rbiotserver 的 TTL 会删 t_log/t_mqtt_message 过期行
- **表结构自举**：14 表由启动 EnsureSchema 自建；若表已存在且结构不符（旧版本残留）→ DDL IF NOT EXISTS 不更新，需手工迁移（迁移手册 C25 教训）
