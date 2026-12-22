---
title: 本地启动服务（rbIotDataserver）
type: howto
topic: rbIotDataserver-run-local
status: 现行
date: 2026-11-24
updated: 2026-12-16
repo: rbIotDataserver
summary: 本地 Docker 启动、Nacos/本地配置链与已知坑（v1.5.7；Mongo 已退役）
template: howto-v1
---

# 本地启动服务（rbIotDataserver）

> 项目事实：本地把服务跑起来需要什么、配置链怎么走、哪里会炸。
> 环境由 run-local skill 负责（openGauss / Nacos / EMQX）；本地启动统一走仓库 `scripts/run-local.sh`（启动前自动播种 `platform-base` + `powermeter`）。
> 2026-12-16 按 v1.5.7 复核：Mongo 已于 1.5.3/1.5.4 全量退役；DB 连接与池参数由 `DEFAULT_GROUP/cipher-aes-platform-base.yaml` 提供，`iot_data_server/database` dataId 已退役。

## 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| Nacos | 8848 | 配置来源：`iot_data_server` 的 `forward`、`mqtt_forward`、`powermeter`（`app_log` 可选），以及 `DEFAULT_GROUP/cipher-aes-platform-base.yaml` | 读取失败/内容为空即 fail-fast panic |
| openGauss | 5432 | 主库 `rb_iot`（schema `iot`；`t_forever`/`t_forward`/`t_forever_data`/`t_log`） | `NewSqlExecutor` fail-fast panic |
| EMQX | — | 仅 `mqtt_forward` 的 sites 启用时需要 | 最小配置（空 sites）下不需要 |

补充：
- **Mongo 已全量退役**（1.5.3 起 `forever_data`、`t_log` 迁 openGauss，1.5.4 起 `go.mod` 已移除 `mongo-driver`），不再需要 `mongo.sh` 和 27017。
- 服务启动链会幂等执行 `EnsureSchema` 建表；但共享表 `t_log` / `t_forever_data` 的**日分区由 rbiotserver 日维护负责**，dataserver 只读检查当天分区，缺失直接 panic。本地跑 dataserver 前先启动 rbiotserver，或手工补当天分区。

## 配置链（configserver.yml → Nacos / configs/*.yml → 各模块）

入口：`configs/configserver.yml`（`ip`/`port` 非空 → 走 Nacos；任一为空 → 走本地模式，读同目录文件）。`nacosNamespace` 是命名空间 ID（public 留空 `""`，不是显示名）。

**双模式说明**（本地文件只在 ip/port 为空时生效，非 Nacos 故障时的 fallback）：

- **Nacos 模式**（默认，`configs/configserver.yml` 已提交 `ip: localhost` / `port: 8848`）：
  - `DEFAULT_GROUP/cipher-aes-platform-base.yaml`：DB 连接与池参数唯一来源（`scripts/run-local.sh` 启动前播种 `configs/platform-base.yaml`）；服务内固定库名 `rb_iot`、pgx schema `iot`。
  - `iot_data_server/forward`：转发配置（本地回退 `forward.yml`）。
  - `iot_data_server/mqtt_forward`：MQTT 转发配置（本地回退 `mqttforward.yml`，注意文件名无下划线）。
  - `iot_data_server/powermeter`：电量计量转发端点（本地回退 `powermeter.yml`；`scripts/run-local.sh` 启动前播种 `configs/powermeter.yml`）。
  - `iot_data_server/app_log`：可选，缺失或不可用时回落代码默认值。
  - `iot_data_server/database` 已退役，服务不再读取；`mongo` 已退役。run-local 的 `nacos-seed.sh` 仍保留历史 `mongo`/`database` 播种条目，服务不读取，新增配置不要依赖它们。
- **本地模式**（`configserver.yml` 的 `ip`/`port` 置空）：按模块读 `configs/` 下 `database.yml` / `forward.yml` / `mqttforward.yml` / `powermeter.yml`；仓内已有 `database.yml`、`mqttforward.yml`、`powermeter.yml` 模板，`forward.yml` 按需自建；`platform-base.yaml` 只用于 Nacos 模式播种。
- 切换方式：临时清空 `configserver.yml` 的 `ip`/`port` 即走本地模式；自定义 namespace 时 `scripts/run-local.sh` 与 `nacos-seed.sh` 必须使用同一 namespace。

**字段真相源约定**：configs/*.yml 为本地模式模板；远程播种内容以 `nacos-seed.sh` / `scripts/run-local.sh` 为准；三处键名保持一致。

### DB 连接（platform-base / database.yml → SqlConfig）

远程模式读 `cipher-aes-platform-base.yaml` 的 `db` 节：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `db.driver` | string | **是** | `pgx`（openGauss/PG 系）或 `mysql`；非法值由 `rbstorage.Open` fail-fast 拒绝 |
| `db.host` / `db.port` / `db.user` | string / int / string | **是** | 空/非法即 panic（`parsePlatformConn`） |
| `db.password` | string | 否 | 允许为空（MySQL 合法形态） |
| `db.max_open_conns` / `db.max_idle_conns` | int | 否 | ≤0 走 rbstorage 默认 50 / 10 |
| `db.conn_max_life_minutes` | int | 否 | 单位分钟，转秒；≤0 走默认 30m |

本地模式 `database.yml`（`SqlConfig` 平铺字段）：`driver` / `host` / `port` / `user` / `password` / `dbname` / `maxopenconns` / `maxidleconns` / `connmaxlife`（秒）；`host` 或 `dbname` 为空直接 panic。DSN 拼装、userinfo 转义、方言默认参数由 `rbstorage.Open` 负责；pgx 下 `search_path=iot`。

### dataId=powermeter（InitPowerMeterConfig → powerMeterConfig）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `url` | string | **是** | 电量计量 API 完整端点（如 `https://.../power-meter/query/aggregate/noaudit/result`）；为空启动 panic `powermeter forward url is empty!` |

本地回退 `configs/powermeter.yml`；Nacos 分支缺失/空内容 fail-fast panic。

### dataId=forward（NewDataServerUsecase → ForwardConfig）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `forwardurl` | string | 否 | 转发路径；`postUrl = forwardhttp + forwardhost + forwardurl` |
| `forwardhost` | string | 否 | 转发主机；**空 → 转发跳过**，零值装载不 panic |
| `forwardhttp` | string | 否 | 协议前缀 `"http://"` |

本地回退 `configs/forward.yml`（按需自建，仓内无模板）；Nacos 分支缺失/空内容 fail-fast panic。

### dataId=mqtt_forward（mqttforward.Start → MqttForwardConfigData）

**顶层字段**：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `cron` | string | **是** | 缺失/非法 → `cron.AddFunc` 报错 → **panic（启动必炸点）** |
| `corpid` | string | 否 | 模板 `{{corpId}}` 替换 |
| `lastdata` | string | 否 | lastdata 服务 URL，HTTP POST 取设备最新数据 |
| `pubtimeout` | int | 否 | MQTT 写超时秒 |
| `contimeout` | int | 否 | MQTT 连接超时秒 |
| ~~`protocolNo`~~ | string | 否 | 死字段：顶层无消费方，转发模板用 `site.protocolno` |
| `sites` | []Site | 否 | 站点列表；空 → 空跑无副作用（本地最小配置） |

**sites 常用字段**（连接 + 转发主路径）：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `sitenumber` | string | **是** | 连接参数校验五要素之一；模板 `{{creorg}}`、topic `{{sitenumber}}` |
| `clientid` | string | **是** | 五要素；mqttClients map key；模板 `{{clientId}}` |
| `emqusername` | string | **是** | 五要素 |
| `emqpassword` | string | **是** | 五要素 |
| `emqserver` | string | **是** | 五要素；EMQX 地址 |
| `emqport` | int | 否 | EMQX 端口 |
| `enable` | bool | 否 | false → 跳过连接与转发 |
| `protocol` | string | 否 | MQTT 协议（mqtt/mqtts） |
| `protocolver` | string | 否 | 协议版本 |
| `cert` | string | 否 | TLS 证书（mqtts 用） |
| `topic` | string | 否 | 发布 topic |
| `qos` | int | 否 | MQTT QoS |
| `area` | []SiteArea | 否 | 区域列表；**空 → 跳过转发** |

**sites 不常用字段**（模板/映射）：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `template` | string | 否 | 转发模板 JSON；`[[[...]]]` 提取 varData 项占位 |
| `kmap` | []string | 否 | 字段映射 `"模板字段,物模型字段"` |
| `adjust` | []string | 否 | 修正值 `"模板字段,修正值"` |
| `protocolno` | string | 否 | 模板 `{{protocolNo}}` 替换 |
| `typecode` | string | 否 | 模板 `{{typeCode}}` 替换 |
| ~~`name`~~ | string | 否 | 死字段：无消费点 |

**area（SiteArea）子字段**：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `devices` | []string | 是 | 设备列表，POST lastdata 查询 |
| `name` | string | 否 | 模板 `{{area}}` 替换 |
| `forwarddevice` | string | 否 | 模板 `{{strTesn}}`/`{{devCode}}` 替换 |
| ~~`enable`~~ | bool | 否 | 死字段：无消费点（校验的是 `site.enable`） |

本地回退 `configs/mqttforward.yml`；Nacos 分支缺失/空内容 fail-fast panic。

### 通用注意

- **`default:` 标签是装饰性的**：go.mod 无 defaults 库，yaml.Unmarshal 不会应用标签默认值——缺字段 = 零值，不是标签值。
- **yaml.v2 非严格模式静默忽略未知键**：播种内容多写字段不报错也不生效。

## 启动步骤

1. **起环境 + 播种**（run-local skill）：`db.sh up opengauss` + `nacos.sh`；再跑 `nacos-seed.sh`（播种 `iot_data_server` 的 `forward`/`mqtt_forward`；脚本内的 `mongo`/`database` 历史条目服务不读取）。
   - **本地模式替代**：不想起 Nacos 时，清空 `configserver.yml` 的 `ip`/`port`，补齐 `configs/database.yml`（仓内模板）+ `forward.yml`（按需自建）等模块文件，直接跳过播种。
2. **表就位**：服务启动链 `EnsureSchema` 幂等建 `t_forever`/`t_forward`/`t_log`/`t_forever_data`；`t_log`/`t_forever_data` 当天日分区需 rbiotserver 日维护先建好（或手工补），否则启动 panic。契约测试用 `test_db_pg` 时由测试 ensureSchema 自举。
3. **启动（Docker，推荐）**：仓库根 `bash scripts/run-local.sh`
   - host 编译 → `docker build` → 容器 `rbiotdataserver-local`（`--network host`、`--user`、`--rm`）
   - `configs/` 整目录只读挂载到 `/usr/local/rbiotdataserver/configs`；镜像 WORKDIR 固定，配置链不再依赖宿主 cwd
   - 状态外置：默认 `$HOME/local/rbIotDataserver`（`RBDATA_STATE_DIR` 覆盖），`logs/` 与 `nacos/` 落该目录，仓库根不留 logs/
   - 启动前自播种 `configs/platform-base.yaml` 与 `configs/powermeter.yml`（`nacos-seed.sh` 未覆盖 powermeter），预检 9090/6061 与 `forward`/`mqtt_forward` dataId；同名容器残留按提示 `docker rm -f rbiotdataserver-local`（脚本不自动删除）
   - `SKIP_BUILD=1 bash scripts/run-local.sh` 复用已有 `rbiotdataserver:local` 镜像
   - 手工裸跑（仅排查）：`go build -o rbIotDataserver . && ./rbIotDataserver`，仍须从仓根启动；裸跑前需保证 Nacos 各 dataId 已播种
4. **成功判据**（容器 stdout 与 `$RBDATA_STATE_DIR/logs/app.log`）：
   - `Start DataServer <Version> 9090 port......`（当前 1.5.7；版本号单一事实源 `rbIotDataserver.go` 的 `var Version`）
   - 9090 gRPC、6061 pprof 端口监听正常；无 panic

## 已知坑

- **`platform-base` 缺失/空/非法即启动 panic**：`DEFAULT_GROUP/cipher-aes-platform-base.yaml` 是 DB 连接与池参数唯一来源；`run-local.sh` 已启动前播种 `configs/platform-base.yaml`，自定义 namespace 时 `nacosNamespace` 与播种/读取需一致。
- **`powermeter` dataId 缺失/空即启动 panic**：`InitPowerMeterConfig` 的 Nacos 分支对空内容 fail-fast（`powermeter forward url is empty!` / `nacos: get config ...`）；run-local 的 `nacos-seed.sh` 不播 powermeter，`scripts/run-local.sh` 已补播 `configs/powermeter.yml`。
- **远程模式 dataId 缺失/空不再静默**：`forward` / `mqtt_forward` / `powermeter` 走 `ReadNacosConfig`，读取失败或内容为空直接 panic（`nacos: get config failed/empty (dataId=..., group=..., namespace=...)`）；排查先核 dataId 是否播种。`app_log` 例外：缺失回落到代码默认值。
- **本地模式按模块读取**：`configserver.yml` 的 `ip`/`port` 置空走本地分支时，被模块引用的 yml（database/forward/mqttforward/powermeter）缺失 → `ReadFile` panic；仓内已有 database/mqttforward/powermeter 模板，`forward.yml` 按需自建。
- **共享表日分区依赖 rbiotserver**：`t_log` / `t_forever_data` 当天分区缺失启动直接 panic；先启动 rbiotserver（日维护建分区）或手工补当天分区。
- **SqlConfig 必填要素**：远程 `platform-base` 的 `driver/host/port/user` 缺失或非法、本地 `database.yml` 的 `host/dbname` 为空均 panic，错误信息会指明配置来源；`driver` 非法值由 `rbstorage.Open` 拒绝（`unknown driver`）。
- **Mongo 已退役**：无需再起 `mongo.sh`，旧文档/旧脚本中的 `mongo` / `database` dataId 与服务无关；`database` 仅保留本地模式 `configs/database.yml` 模板。
