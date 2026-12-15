---
type: reference
repo: rbruleserver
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
- 关键项：
  - `server = :9393`（HTTP + WebSocket + MCP 同端口）
  - `[device_data_server] grpc_server = :9527`（edge 上报设备数据的 gRPC 入口）
  - `[emq_server] emq_server = 127.0.0.1:1883` + 加密凭据（**空值会 DES 解码 panic，勿清空**）
  - `[users] admin = Password,1234,<apiKey>`（`require_auth=false` 时默认 admin）
  - `data_dir = ./data`、`log_file = ./log/rulego.log`（均 CWD 相对）
- 生产部署用的是 `Deployment/1.7.1/config/rule/config/config.conf`（`emq_server=172.172.0.12:1883`）；仓库内这份本就是本机地址版
- 生效方式：改文件重启进程；无热更、无播种

## 启动步骤

1. 起环境（run-local）：`emqx.sh`
2. 构建（仓根）：`mkdir -p bin && go build -o bin/rbruleserver .`
   - go.mod 要求 go 1.24.7；本机 Go 1.22.12 由 `GOTOOLCHAIN=auto` 自动下载工具链（需网络，首次较慢）
3. 启动（**仓根**）：`./bin/rbruleserver -c ./config/config.conf`
   - `data/`、`log/` 启动自建；端口需空闲：9393 / 9527
4. 可选 Web 编辑器：把 `Deployment/1.7.1/config/rule/editor/` 拷到仓根 `editor/`（HTTP UI 静态资源；纯 API/数据链路不需要）

## 成功判据

- `log/rulego.log`（权威日志，stdout 信息不全）：
  - `RuleGo-Server now running at http://127.0.0.1:9393`、`started rest server on :9393`
  - `DeviceData gRPC server listening on :9527`
  - `连接 remote emqx 成功, clientId: rbruleserver_01`
- HTTP 探活：`curl -s http://127.0.0.1:9393/api/v1/rules` 返回 JSON（根路径 302 属预期）
- 联调（edge 场景）：edge 启动后自动连入，stdout 出现 `server: 127.0.0.1:9527, RuleServer - 重连成功`，rulego.log 出现 `HealthCheck 请求来自客户端`

## 已知坑

- **traceclient -via-edge 全链前置与固定测试设备基线（2026-09-24 改造+全家桶实测 5 用例全通过）**：
  traceclient 已删 gRPC 直连模式，via-edge 为唯一路径（用户拍板：edge 是追踪起点）；README 见 cmd/traceclient/README.md（用例矩阵/预期/排障）。三设备基线（均实测验证）：
  1. **DEMO001 = happy path**：license + vd + 链注册三件套齐；**trace_demo sensor JS 已改外壳读法 `msg.attributes.temperature > 25`**；实测指令回传 + 10 span + 2 条 INFO logevent + exit 0
  2. **NOAUTH001 = 无授权**：无 license，死在 edge exhook 闸门；实测发布成功但无指令、回查空（孤 exhook span 被过滤）、edge 节流 Warn、exit 1
  3. **NOREG001 = 未注册**：license + vd 齐（gen_lic + copy DEMO001），链故意不配；实测有 edge 侧多 span trace（含同名 gRPC **client** span，parent=rulego.send、resource_id 空）但零 rule 侧 span（SERVER span 被静默导出层过滤）——与用例 2 的区分点、exit 1
  其余前置：`-device` 与 `-gateway` 同名（From==topic）；vd 的 **GatewayDevicename 必须等于订阅网关名**（vd/DEMO001 曾留 gw001 → 指令发去 v1/gateway/gw001/attributes 收不到，2026-09-24 已修）；vd/license 改后须重启 edge（均启动时灌内存）；exhook 注册在 edge/EMQX 重启后失效须重跑；license 远程刷新（mock 恒 []）不冲手工文件
- **rblogserver 契约两坑（2026-09-24 traceclient 实测撞上，已修）**：
  1. **POST /save/log/trace 的 body 是 Trace 本体**——v1.2.3（e863e5d，9-23 16:31）后 kratos 生成 `ctx.Bind(&in.Trace)`：请求体直接是 Trace JSON，**包 `{"trace":{...}}` 会被 DiscardUnknown 全丢 → status=0 → 400 TRACE_INVALID_STATUS**（demo-status 自 9-22 后没重跑才漏到今天）；"body:\"trace\"" 是绑定目标不是包裹要求
  2. **查询响应 status 是 protojson 枚举名字符串**（"COMPLETED"/"FAILED"/"TIMEOUT"）：encoding/json 解到 int32 失败恒 0（老缺陷，STATUS 列全空无人察觉）；traceclient queryTrace.Status 已改 string
- ~~**edge 前台跑时 9020/9092/6264 与 compose 的 local-edge-1 互斥**~~：**2026-09-24 起作废**——local-* 容器已移除，全家桶（edge/rule/rblogserver）全裸跑

- **edge 先起 / rule 后起**：edge 按指数退避重连（上限 30s），rule 起来后自动恢复；此前 edge 的"健康检查失败/执行重连失败"是预期噪音，不用处理
- **SendDeviceData 无日志**：rule 侧接收成功不打日志（handler 只回调 rule 链，0 条链时无声）；判连接看 HealthCheck 日志，判失败看 edge 侧有无 `发送数据失败`
- **无 Nacos**：与 rbiotserver/rblogserver 不同，本服务没有 Nacos 消费路径；本地配置只能走文件（如需 Nacos 属产品改动）
- **CWD 敏感**：`data_dir`/`log_file`/`editor` 全是相对路径，必须仓根启动；换目录会在别处生成文件
- **editor/ 缺省不存在**：HTTP UI 资源 404，API 与数据链路不受影响
- **9393/9527 被占**：启动报错（rest server / gRPC listen fail），先 `ss -ltnp` 排查；**注意 fatal 只落 rulego.log 不上终端**（logrus 输出已重定向到文件），终端静默退出≠无错误
- ~~**Docker 容器占端口**~~：**2026-09-24 起作废**——local-rule-1 容器已移除（其 runtime/rule/data 只注册 dev001 的双实例混淆随之消失，设备注册表统一为仓库 `data/workflows/admin/rules/`）
- ~~**容器跑的是另一份 data**~~：同上作废；历史场景（local-rule-1 挂 runtime/rule/data 只注册 dev001，DEMO001 静默丢弃）不再存在
- **勿把兄弟仓日志当本仓**：`logs/app.log`、`cache/config/run.yaml@@log_server@@public` 是 rblogserver 的产物（其 Nacos 缓存/日志相对 CWD 落盘）；若在本仓出现，说明 rblogserver 曾在仓根被启动过。2026-09-20 已移除并把 rblogserver 改为绝对路径/固定 CacheDir
