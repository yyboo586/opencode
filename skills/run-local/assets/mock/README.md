# 本地 Mock 服务（run-local 资源）

> 2026-09-22 从 `platform/local/mock/` 迁入。旧 `local` 快照已归档到 `z_archive/envs/local/`（历史快照，脚本未修复），其全量 compose 仍构建同名容器（构建路径见其 `build.sh`）。
> 用途：替代服务本地联调时缺失的真实依赖，由 `scripts/mock.sh` 部署为固定名容器（host 网络）。

| 目录 | 端口 | 替代的真实服务 | 行为 |
|------|------|----------------|------|
| `endpoint/` | 9096 gRPC | rbendpoint（无源码，镜像非最新） | 实现 `rb.rbIotEndPoint.endPointProto.EndPointProvider/RbIotMessage`，返回 `{code:200}`，打印 `type/topic/payload_bytes` |
| `http/` | 9999 HTTP | rbDockerUpgrade（DU）+ 远端 IoT | `/device/serial`、`/server/ready`、`/api/device/license`、`/api/device/alert`、`/api/query/visualdevice`、`/ping` |
| `device-sim/` | — | 设备（DEV） | 按间隔上报 `v1/gateway/{device}/data` 并订阅 `attributes`+`rpc` 打印指令；`-device`/`-devices`/`-mode`/`-interval`/`-count`/`-broker` 可配 |
| `gateway-sim/` | admin 19090 | 网关 + 子设备（ACK 回执） | 一个 MQTT 连接（clientId=网关名）代表网关并模拟子设备，收到控制报文后按策略回 `attributes/response`；支持 `normal`/`drop`/`error`/`late`/`late-then-drop`/`single-pending`（网关单 pending 覆盖） |

## 部署

```bash
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up            # endpoint(9096) + http(9999)
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up device-sim # 设备模拟器（连 EMQX，需先起 emqx.sh）
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up gateway-sim -- -gateway GW-SIM-01 -devices DEV-SIM-01,DEV-SIM-02,DEV-SIM-03
bash ~/.config/opencode/skills/run-local/scripts/mock.sh up --force    # 源码改动后重建容器
bash ~/.config/opencode/skills/run-local/scripts/mock.sh status / down
```

`mock.sh up gateway-sim -- <参数>` 透传以下参数：

| 参数 | 说明 | 默认 |
|---|---|---|
| `-broker` | MQTT broker 地址 | `127.0.0.1:1883` |
| `-gateway` | 网关设备名（同时是 MQTT clientId） | `GW-SIM-01` |
| `-devices` | 网关下子设备列表（逗号分隔） | `DEV-SIM-01,DEV-SIM-02,DEV-SIM-03` |
| `-direct` | 直连设备列表（每个设备独立 MQTT 连接） | 空 |
| `-ack-mode` | 默认回执策略 | `normal` |
| `-ack-delay` | normal 回执延迟 | `30ms` |
| `-ack-async` | 并发处理回执（每条消息独立 goroutine） | `false` |
| `-late-delay` | `late` / `late-then-drop` 延迟 | `7s` |
| `-heartbeat` | 网关/直连设备 event 心跳间隔 | `20s` |
| `-report-interval` | 周期上报 data（0=不发） | `0` |
| `-admin` | HTTP 控制面地址 | `127.0.0.1:19090` |

回执策略（`/behavior` 的 `mode`，`delay_ms` 可配延迟；可选 `ack_count` / `ack_gap_ms` 控制重复回执，`script` 按命令到达顺序消费步骤）：

| 模式 | 行为 |
|---|---|
| `normal` | 延迟后回 `status=0` |
| `drop` | 收到不回执 |
| `error` | 回 `status=1` + `simulated gateway error` |
| `late` | 每次延迟 `-late-delay`（或 `delay_ms`）后回执 |
| `late-then-drop` | 首次延迟回执；同 requestId 再次到达直接丢弃 |
| `single-pending` | 网关单 pending 覆盖：同设备新命令顶掉当前 pending requestId，延迟到期按当前槽位回执（同设备不重叠发送时仍正确回执；覆盖时 A 的响应贴 B，复现 A 无回执/B 双回执） |

脚本化回执（确定性异常注入）：

- `ack_count`：每次回执重复发送次数（默认 1）；`ack_gap_ms`：重复间隔（默认 50ms）。
- `script`：按该设备收到命令的顺序逐个消费步骤；步骤中未设置的 `mode`/`delay_ms`/`ack_count`/`ack_gap_ms` 继承设备基础行为；脚本耗尽后回落基础行为；再次 `POST /behavior` 会重置游标。

```bash
# 第 1 条 drop（模拟 A 丢回执），第 2 条延迟 230ms 回 2 次（模拟 B 重复回执），之后回落 normal
curl -s -X POST http://127.0.0.1:19090/behavior -H 'Content-Type: application/json' \
  -d '{"device":"DEV-SIM-01","mode":"normal","script":[{"mode":"drop"},{"delay_ms":230,"ack_count":2,"ack_gap_ms":80}]}'
```

控制面：

```bash
curl -s http://127.0.0.1:19090/stats
curl -s -X POST http://127.0.0.1:19090/behavior -H 'Content-Type: application/json' \
  -d '{"device":"DEV-SIM-02","mode":"single-pending","delay_ms":383}'
curl -s -X POST http://127.0.0.1:19090/online
curl -s -X POST http://127.0.0.1:19090/report
```

`/stats` 返回 `received` / `acked` / `dropped` / `overwritten`（single-pending 覆盖次数） / `last`（每设备最近一条命令 payload）。

宿主需要 Go 工具链（在 `assets/mock/bin/` 静态编译，容器只挂二进制，无需 Dockerfile）。与旧 `local` 快照（`z_archive/envs/local/`）compose 的 `local-mock-*` 容器端口互斥，勿同时运行。`mock-device-sim` 与 `mock-gateway-sim` 不要使用同一 clientId（会互相踢下线）。

## 维护

- `endpoint/pb/` 两个文件拷自 `rbEdgeServer/endPointClient/`（proto 生成物，勿手改；proto 变更时重新拷贝）。
- 单测：各目录下 `go test ./...`。
