# 本地启动服务（rbIotDataserver）

> 项目事实：本地把服务跑起来需要什么、配置链怎么走、哪里会炸。
> 播种与环境部署由 run-local skill 负责（nacos-seed.sh / nacos.sh / mongo.sh / db.sh），本文不重复其内容。

## 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| Nacos | 8848 | Nacos 模式下的配置来源 | GetConfig 静默零值，下游 panic |
| openGauss | 5432 | forever/forward repo + log t_log（test_user/test_db_pg） | NewSqlExecutor fail-fast panic |
| Mongo | 27017 | 计费面（forever_data/aggregate_*，admin/Test%4012345678） | NewDB Ping panic |
| EMQX | — | 仅 mqtt_forward sites 启用时需要 | 最小配置下不需要 |

（logUser 用户 8bd799c 后不再需要：log hook 已改写 openGauss t_log，不连 Mongo。）

## 配置链（configserver.yml → Nacos / configs/*.yml → 各模块）

入口：`configs/configserver.yml`（ip/port 非空 → 走 Nacos，group 均为 `iot_data_server`；**任一为空 → 走本地模式**，读同目录 5 个 yml）。

**双模式说明**（本地文件只在 ip/port 为空时生效，非 Nacos 故障时的 fallback）：

- **Nacos 模式**（默认，configserver.yml 已提交 ip: localhost/port: 8848）：5 个 dataId 从 Nacos 读，播种由 nacos-seed.sh 负责
- **本地模式**（configserver.yml ip/port 置空）：按模块读 `configs/` 下本地文件——`database.yml` / `forward.yml` / **`mqttforward.yml`**（非 mqtt_forward.yml）/ `powermeter.yml`；`platform-base.yaml` 只用于 Nacos 模式播种
- 仓内已补 `configs/platform-base.yaml` 与 `configs/database.yml` 模板；`forward.yml` 等其余本地文件仍按需手工补齐
- 切换方式：临时清空 configserver.yml 的 ip/port 即走本地模式（已实测过 localConfigDb 分支，见 openspec 2026-08-31-replace-wrapop tasks.md 登记）

**字段真相源约定**：字段词表以 struct 定义为真相源（下表"真相源"列）；播种内容以 nacos-seed.sh 为准（改播种改那里再 --force）；configs/*.yml 为本地模式模板。三处键名需保持一致。

### dataId=mongo（pkg.NewDB → DbConfig）

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| host | string | 是 | Mongo 地址 | database.go:22 |
| port | int | 是 | 端口 | database.go:23 |
| user | string | 是 | 认证用户 | database.go:24 |
| password | string | 是 | 密码，含 `@` 须写 `%40`（裸拼 URI，database.go:77） | database.go:25 |
| databasename | string | 是 | 业务库（forever/forward/aggregate_* 集合所在） | database.go:26 |
| ~~maxPoolSize~~ | int | 否 | 死字段：无消费方，且 yaml.v2 默认键 = 字段名小写（maxpoolsize），camelCase 键不匹配 | database.go:27 |
| ~~maxWaitTime~~ | int | 否 | 死字段（同上，且无消费点） | database.go:28 |
| ~~writeConcern~~ | string | 否 | 死字段：struct 未导出，yaml 无法写入 | database.go:29 |
| ~~logusername/loguserpwd~~ | string | 否 | 已废弃（8bd799c 删 DbConfig 字段，log 改写 t_log）；播种内容残留，yaml 非严格模式静默忽略未知键 | database.go:21（已删） |

缺失后果：GetConfig 404 静默（err=nil、content=""）→ 零值 → Connect panic `invalid host ":0"`（database.go:78）。

### dataId=database（pkg.NewSqlExecutor → SqlConfig）

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| driver | string | **是** | SQL 方言：pgx（openGauss/PG 系）/ mysql（MySQL 系）；缺/非法 fail-fast panic | sql_database.go:30 |
| host / port / user / password / dbname | string / int / string / string / string | **host、dbname 是** | 结构化连接字段；平台共享配置覆盖。DSN 由 rbstorage.Open 拼装（方言默认参数/userinfo 转义在库内） | sql_database.go:31-35 |
| maxopenconns | int | 否 | 连接池上限 | sql_database.go:36 |
| maxidleconns | int | 否 | 空闲连接数 | sql_database.go:37 |
| connmaxlife | int | 否 | 秒；0 走 executor 默认 | sql_database.go:38 |

（2026-11-02 起结构化连接：dsn 字段退役，host/port/user/password/dbname 由平台共享配置 cipher-aes-platform-base.yaml 覆盖，DSN 由 rbstorage.Open 拼装；Nacos dataId=database 只留池参数。旧 dsn 版内容不再生效 → `nacos-seed.sh --force` 覆盖。）

启动链额外约束：`t_log` / `t_forever_data` 的日分区由 rbiotserver 日维护负责；dataserver 启动时只读检查当天分区，缺失直接 panic。测试/本地跑 dataserver 前先启动 rbiotserver，或手工补当天分区。

### dataId=forward（NewDataServerUsecase → ForwardConfig）

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| forwardurl | string | 否 | 转发路径；postUrl = forwardhttp + forwardhost + forwardurl（forward_data.go:156） | usecase.go:22 |
| forwardhost | string | 否 | 转发主机；**空 → 转发跳过**（forward_data.go:122 guard），零值装载不 panic | usecase.go:23 |
| forwardhttp | string | 否 | 协议前缀 `"http://"` | usecase.go:24 |

### dataId=mqtt_forward（mqttforward.Start → MqttForwardConfigData）

**顶层字段**：

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| cron | string | **是** | 缺失/非法 → cron.AddFunc 报错 → **panic（启动必炸点）**（server.go:33-48） | cfg.go:94 |
| corpid | string | 否 | 模板 `{{corpId}}` 替换（server.go:273） | cfg.go:93 |
| lastdata | string | 否 | lastdata 服务 URL，HTTP POST 取设备最新数据（server.go:179） | cfg.go:95 |
| pubtimeout | int | 否 | MQTT 写超时秒（mqttclient.go:75） | cfg.go:96 |
| contimeout | int | 否 | MQTT 连接超时秒（mqttclient.go:76） | cfg.go:97 |
| ~~protocolNo~~ | string | 否 | 死字段：顶层无消费方，转发模板用的是 site.protocolno（server.go:276） | cfg.go:98 |
| sites | []Site | 否 | 站点列表；空 → 空跑无副作用（本地最小配置） | cfg.go:99 |

**sites 常用字段**（连接 + 转发主路径）：

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| sitenumber | string | **是** | 连接参数校验五要素之一（server.go:52）；模板 `{{creorg}}`（server.go:279）、topic `{{sitenumber}}`（server.go:284） | cfg.go:86 |
| clientid | string | **是** | 五要素；mqttClients map key；模板 `{{clientId}}`（server.go:277） | cfg.go:77 |
| emqusername | string | **是** | 五要素 | cfg.go:75 |
| emqpassword | string | **是** | 五要素 | cfg.go:76 |
| emqserver | string | **是** | 五要素；EMQX 地址 | cfg.go:73 |
| emqport | int | 否 | EMQX 端口 | cfg.go:74 |
| enable | bool | 否 | false → 跳过连接与转发（server.go:60,81） | cfg.go:87 |
| protocol | string | 否 | MQTT 协议（mqtt/mqtts），emqclient.Connect 入参 | cfg.go:70 |
| protocolver | string | 否 | 协议版本 | cfg.go:71 |
| cert | string | 否 | TLS 证书（mqtts 用） | cfg.go:72 |
| topic | string | 否 | 发布 topic | cfg.go:79 |
| qos | int | 否 | MQTT QoS | cfg.go:80 |
| area | []SiteArea | 否 | 区域列表；**空 → 跳过转发**（server.go:81） | cfg.go:81 |

**sites 不常用字段**（模板/映射）：

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| template | string | 否 | 转发模板 JSON；`[[[...]]]` 提取 varData 项占位（server.go:253-272） | cfg.go:88 |
| kmap | []string | 否 | 字段映射 `"模板字段,物模型字段"`（server.go:227） | cfg.go:82 |
| adjust | []string | 否 | 修正值 `"模板字段,修正值"`（server.go:236） | cfg.go:83 |
| protocolno | string | 否 | 模板 `{{protocolNo}}` 替换（server.go:276） | cfg.go:84 |
| typecode | string | 否 | 模板 `{{typeCode}}` 替换（server.go:283） | cfg.go:85 |
| ~~name~~ | string | 否 | 死字段：无消费点 | cfg.go:78 |
| ~~sitenumber 之外的校验项~~ | | | 五要素：sitenumber/clientid/emqusername/emqpassword/emqserver（server.go:52） | |

**area（SiteArea）子字段**（cfg.go:61）：

| 字段 | 类型 | 必填 | 语义 | 真相源 |
|---|---|---|---|---|
| devices | []string | 是 | 设备列表，POST lastdata 查询（server.go:135） | cfg.go:62 |
| name | string | 否 | 模板 `{{area}}` 替换（server.go:281） | cfg.go:63 |
| forwarddevice | string | 否 | 模板 `{{strTesn}}`/`{{devCode}}` 替换（server.go:274,280） | cfg.go:64 |
| ~~enable~~ | bool | 否 | 死字段：无消费点（校验的是 site.enable） | cfg.go:65 |

### dataId=aggregate（已删除 2026-09-08：聚合 cron 服务下线，代码不再订阅）

详见 tracking/remove-aggregate-cron.md。

### 通用注意

- **`default:` 标签是装饰性的**：go.mod 无 defaults 库，yaml.Unmarshal 不会应用标签默认值——缺字段 = 零值，不是标签值
- **yaml.v2 非严格模式静默忽略未知键**：播种内容多写字段不报错也不生效（DbConfig 的 camelCase 死字段即此原理）

## 启动步骤

1. **起环境 + 播种**（run-local skill）：`nacos.sh`（先 opengauss 后 nacos）+ `mongo.sh` + `nacos-seed.sh`（幂等；播种 mongo/forward/database/mqtt_forward 四个 dataId）
	- **本地模式替代**：不想起 Nacos 时，清空 configserver.yml 的 ip/port，至少补齐 configs/database.yml（仓内模板）+ forward.yml 等模块文件，直接跳过播种
2. **表就位**：test_db_pg 的 t_forever/t_forward/t_device 由契约测试 ensureSchema 自举（跑过 `go test ./internal/dataserver/data/` 即满足）
3. **启动（Docker，推荐）**：仓库根 `bash scripts/run-local.sh`
	- host 交叉编译 → `docker build` → 容器 `rbiotdataserver-local`（`--network host`、`--user`、`--rm`）
	- `configs/` 整目录只读挂载到 `/usr/local/rbiotdataserver/configs`；镜像 WORKDIR 固定，配置链不再依赖宿主 cwd
	- 状态外置：默认 `$HOME/local/rbIotDataserver`（`RBDATA_STATE_DIR` 覆盖），`logs/` 与 `nacos/` 落该目录，仓库根不留 logs/
	- 启动前播种 platform-base + powermeter（run-local 的 `nacos-seed.sh` 未覆盖 powermeter），预检 9090/6061；同名容器残留按提示 `docker stop rbiotdataserver-local`
	- `SKIP_BUILD=1 bash scripts/run-local.sh` 复用已有 `rbiotdataserver:local` 镜像
	- 手工裸跑（仅排查）：`go build -o rbIotDataserver . && ./rbIotDataserver`，仍须从仓根启动
4. **成功判据**（容器 stdout 与 `$RBDATA_STATE_DIR/logs/app.log`）：
	- `Connected to MongoDB!`
	- `Start DataServer <Version> 9090 port......`（当前 1.5.6）

## 已知坑

- **`powermeter` dataId 缺失即启动 panic**：`InitPowerMeterConfig` 的 Nacos 分支对空内容 fail-fast（`nacos: get config empty (dataId=powermeter, group=iot_data_server)`）；run-local 的 `nacos-seed.sh` 只播 mongo/forward/database/mqtt_forward，run-local 已补播 `configs/powermeter.yml`
- **Nacos 404 静默**：GetConfig 未命中时 err=nil、content=""（config.go 不查 err）→ 零值配置静默传播，panic 发生在下游使用处而非 Nacos 处——排查时先核 dataId 是否播种（`powermeter` 例外：ReadNacosConfig 对空内容直接 panic）
- **本地模式按模块读取**：configserver.yml ip/port 置空走本地分支时，被模块引用的 yml（database/forward/mqttforward/powermeter）缺失 → ReadFile panic；仓内只保证 platform-base/database 模板，其余按需自建
- **Mongo 密码 %40**：database.go:79 裸拼 URI，密码含 `@` 须写 `%40`（driver 解码后命中）；SQL 链已由 rbstorage.BuildDSN 做 userinfo 转义（2026-11-02 起），配置写原始密码即可
- **SqlConfig 必填要素**（driver/host/dbname）缺失即 panic，错误信息指明配置来源；旧 dsn 版内容在新镜像下因 host/dbname 为空 panic，需 `nacos-seed.sh --force` 覆盖