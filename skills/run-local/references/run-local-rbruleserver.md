---
title: 本地启动服务（rbruleserver）
type: howto
topic: rbruleserver-run-local
status: 现行
date: 2026-11-24
updated: 2026-12-16
repo: rbruleserver
summary: 本地启动、配置链、traceclient 基线与已知坑（v1.2.0）
template: howto-v1
---

# 本地启动服务（rbruleserver）

> 项目事实：本地把 rbruleserver 跑起来需要什么、配置链怎么走、哪里会炸。
> 环境由 run-local skill 负责（`emqx.sh`）。
> 与姊妹仓的关键差异：本服务**不走 Nacos**（代码里没有 Nacos 客户端），配置为仓库内本地文件。

## 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| EMQX | 1883 | 设备数据/控制消息的 MQTT 通道（`emq_server = 127.0.0.1:1883`） | 启动不阻塞（`client.Connect` 忽略错误并自动重连）；控制类能力不可用 |
| 无 DB / Redis / Nacos | — | 规则、用户、运行日志全部落文件（`./data`、`./log`） | — |

> `[global] sqlDriver/sqlDsn` 只是 RuleGo 节点的占位属性，启动不建 DB 连接（`sql.Open` 全仓无调用）。

## 配置链（`config/config.conf`，纯本地文件）

- 入口 flag：`-c`，默认 `./config/config.conf`（相对 wd）；文件缺失 → `log.Fatal`
- 基础项：
  - `server = :9393`（HTTP + WebSocket + MCP 同端口）
  - `[device_data_server] grpc_server = :9527`（edge 上报设备数据的 gRPC 入口）
  - `[emq_server] emq_server = 127.0.0.1:1883` + 加密凭据（**空值会 DES 解码 panic，勿清空**）
  - `[users] admin = Password,1234,<apiKey>`（`require_auth=false` 时默认 admin）
  - `data_dir = ./data`、`log_file = ./log/rulego.log`（均 CWD 相对）
  - `[pprof] enable=false` / `addr=0.0.0.0:6060`（本地默认关闭；生产边缘包映射 6162，默认关）
- 追踪相关（v1.2.0）：
  - `[tracing] enable` 总开关；`log_server_url` 为 rblogserver 基地址（当前 `http://127.0.0.1:18008`，**裸基地址不带 `/api/v1/...` 路径**）；`service_name` / `sample_ratio` / `otlp_endpoint`。
  - `log_event_min_level`（trace/debug/info/warn/error/off，默认 info）、`log_event_queue_size`（默认 1024）、`node_span`（false 只记录链 span，true 恢复逐节点 span）。
- TSL 平台：`[tsl_platform] enable/base_url/token/tsl_api_path/command_service_path/command_property_path/lastdata_path/page_size/request_timeout_seconds`（当前 base_url `http://192.168.0.218:8008`）。
- 生产配置路径（现行）：
  - 边缘包：`Deployment/边缘服务器/1.7.2b/config/rule/config/config.conf`（`emq_server=172.172.0.12:1883`；镜像 `rbruleserver:1.2.0`），编辑器资源在同目录 `editor/`。
  - 物联网包：`Deployment/物联网服务器/1.7.1-ChengDu-Bank/arm/config/rule/config/config.conf`（`emq_server=172.172.0.12:1883`）；仓库内这份配置本来就是本机地址版。
- 生效方式：改文件后重启进程；没有热更新，也不需要播种配置。

## 启动步骤

1. 起环境（run-local）：`emqx.sh`。
2. 构建（仓根）：`mkdir -p bin && go build -o bin/rbruleserver .`
   - `go.mod` 要求 go 1.24.7；本机 Go 1.22.12 会由 `GOTOOLCHAIN=auto` 自动下载工具链（需网络，首次较慢）。
3. 启动（**仓根**）：`./bin/rbruleserver -c ./config/config.conf`
   - `data/`、`log/` 启动自建；端口需空闲：9393 / 9527。
4. 可选 Web 编辑器：把 `Deployment/边缘服务器/1.7.2b/config/rule/editor/` 拷到仓根 `editor/`（HTTP UI 静态资源；纯 API/数据链路不需要）。

## 成功判据

- `log/rulego.log`（权威日志，stdout 信息不全）：
  - `RuleGo-Server now running at http://127.0.0.1:9393`、`started rest server on :9393`
  - `DeviceData gRPC server listening on :9527`
  - `连接 remote emqx 成功, clientId: rbruleserver_01`
- HTTP 探活：`curl -s http://127.0.0.1:9393/api/v1/rules` 返回 JSON（根路径 302 属预期）
- 联调（edge 场景）：edge 启动后会自动连入；stdout 出现 `server: 127.0.0.1:9527, RuleServer - 重连成功`，rulego.log 出现 `HealthCheck 请求来自客户端`

## 已知坑

- **traceclient -via-edge 全链前置条件与固定测试设备基线（2026-09-24 改造并完成全链路实测，5 个用例全部通过；后续变化见 `cmd/traceclient/README.md`）**：
  `traceclient` 已删除 gRPC 直连模式，via-edge 为唯一路径（edge 是追踪起点）；用例矩阵、预期结果和排障方法见 `cmd/traceclient/README.md`。三设备基线：
  1. **DEMO001 = happy path**：license + vd + 链注册三件套齐全；`trace_demo` 的 sensor JS 已改为读取外壳字段 `msg.attributes.temperature > 25`；实测指令回传 + 10 span + 2 条 INFO logevent + exit 0。
  2. **NOAUTH001 = 无授权**：无 license，停在 edge exhook 的授权检查；实测发布成功但无指令、回查为空（孤立 exhook span 被过滤）、edge 输出节流 Warn、exit 1。
  3. **NOREG001 = 未注册**：license + vd 齐全（`gen_lic` + 拷贝 DEMO001），但故意不配置规则链；实测有 edge 侧多 span trace（含同名 gRPC **client** span，parent=rulego.send、resource_id 为空），但零 rule 侧 span（SERVER span 被静默导出层过滤）——这是与用例 2 的区分点，exit 1。
  其余前置条件：`-device` 与 `-gateway` 需要同名（From==topic）；vd 的 **GatewayDevicename 必须等于订阅网关名**（否则指令发到错误主题收不到）；改 vd/license 后须重启 edge（两者都在启动时灌入内存）；exhook 注册在 edge 或 EMQX 重启后失效，须重跑；license 远程刷新（mock 恒返回 []）不会覆盖手工创建的文件。
- **rblogserver 契约两坑（2026-09-24 由 traceclient 实测发现，已修；按 v1.2.10 更新）**：
  1. **`POST /api/v1/rb-log-server/spans` 的 body 直接是 Trace 本体**（`body: "trace"` 是 proto 绑定目标，不是要求外层再包一层 `trace` 字段；请求体直接传 Trace JSON）。旧 `/save/log/trace` 路由已删除（v1.2.6+）。
  2. **查询响应 status 是 int32 数字**（0=PROCESSING 1=COMPLETED 2=FAILED 3=TIMEOUT；v1.2.10 起，JSON 不接受枚举名字符串）；日志事件走 `POST /api/v1/rb-log-server/log-events`，level 同样是 int32（0–4）。
- **edge 先起 / rule 后起**：edge 按指数退避重连（上限 30s），rule 起来后会自动恢复；此前 edge 的“健康检查失败/执行重连失败”属于预期噪音，不用处理。
- **SendDeviceData 无日志**：rule 侧接收成功不打日志（handler 只回调规则链，0 条链时没有日志）；判断连接是否正常要看 HealthCheck 日志，判断失败要看 edge 侧有没有 `发送数据失败`。
- **无 Nacos**：本服务没有 Nacos 读取路径；本地配置只能走文件（如需 Nacos 属产品改动）。
- **CWD 敏感**：`data_dir`/`log_file`/`editor` 全是相对路径，必须从仓库根目录启动；换目录会在别处生成文件。
- **editor/ 缺省不存在**：HTTP UI 资源 404，API 与数据链路不受影响。
- **9393/9527 被占**：启动报错（rest server / gRPC listen fail），先用 `ss -ltnp` 排查；**注意 fatal 只写入 rulego.log，不上终端**（logrus 输出已重定向到文件），终端静默退出≠没有错误。
- **勿把兄弟仓日志当本仓**：`logs/app.log`、`cache/config/run.yaml@@log_server@@public` 是 rblogserver 的产物；若在本仓出现，说明 rblogserver 曾在仓根启动过。
