---
title: rbEdgeServer ACK 单飞：方案差异与网关重发复核
type: note
topic: edge-ack-overwrite
date: 2026-12-24
updated: 2026-12-24
repo: rbEdgeServer
summary: 网关固件 re set coil 自动重发证据，以及当前单飞实现（阶段一 v1.11.4）与领导方案 v0.3 的差异、演进原因与移除逻辑说明
template: note-v1
tags: [ack, gateway, resend, design-diff]
---

# rbEdgeServer ACK 单飞：方案差异与网关重发复核

> 关联需求文档：[rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md)；关联观察：[rbEdgeServer 0.77 观察与 pending 分析](../archive/tracking/rbEdgeServer/rbEdgeServer_0.77观察与pending分析.md)；对比基线：领导方案 v0.3（`command-single-flight-改造方案.md`，2026-12-08）
> 来源：2026-12-23 网关日志复核（0.77 用户导出网关日志，UTC `02:30:16.371–06:05:49.911`）；原始日志 `/mnt/d/Chrome Downloads/log2 (1).txt`、`log1 (1).txt`、`log0 (5).txt`；分析脚本 `/tmp/opencode/gwlog/parse_cmds2.py`，结果 `/tmp/opencode/gwlog/cmds2.json`（临时目录）。
> 本文不记录 MQTT/云平台凭据、密码或密钥。

## 核心结论与能力边界

**阶段一核心改动**：在控制 API 下行路径实现 **同一网关下同一设备，同一时刻最多一条命令在飞（同设备单飞）**，从根源消除网关单 pending 槽覆盖导致的假超时与错归属回执，并移除旧版 ACK 超时自动重试（0.77 v1.11.4 16h13m 实测 404 条命令：**0 次 ACK 超时**、总 pending 最大 785.4ms）。

**“不重复执行”分 4 层边界看**：

| 目标 | 能否达到 | 说明 |
|---|---|---|
| rbEdge 不主动重复下发 | ✅ 可以达到 | 同设备单飞 + 移除 ACK 超时重试 + API 10min 幂等，避免边缘重试与并发覆盖造成的重复下发 |
| 调用方只收到一次响应 / 命令只收尾一次 | ✅ 可以达到 | 首次 ACK 收尾后立即摘路由，重复同 id ACK 只记 WARN 不二次收尾；sync 等待者按 `LoadAndDelete` 只唤醒一次 |
| MQTT 发布重试不造成重复投递 | ⚠️ 可收窄，当前未完全消除 | `publishWithRetry` 在 PUBACK 超时等“结果未知”时会重发（已补重试中收到 ACK 即中止），D9 已接受该边界；彻底消除需 publisher 三态改造 |
| 设备物理侧对同一条命令绝对只执行一次 | ❌ 网关固件不改、协议无幂等键前提下，rbEdge 单侧做不到 | 网关在设备回帧、ACK 已发出后 1–13ms 仍会 `re set coil` 自重发，48/48 重发帧均有设备回帧，边缘无法在重发前干预（证据见下节） |

## 网关自动重发

### 2026-12-23

#### 问题

- 网关固件在设备已回帧、首条回执已发布后，仍会打印 `smart_scene_switch3_wifimesh.c:1128 device C14482010373 set coil not return, re set coil`，立即重发与首帧字节完全相同的写线圈帧。
- 每次重发帧都会被设备再回帧（48/48），网关随后再发布一条 MQTT `attributes/response`；因此一条命令可能产生 **2～4 条响应**，rbEdge/上游看到多条响应，设备侧重复执行一次。
- 不属于上游重试：48/48 重发帧之前没有新的 `comm_mqtt.c:338/339` 收包；网关 `qos=0` 收命令；同窗口另有 20 组同 id 重复收包，间隔 5995–6007ms，属旧边缘 ACK 超时 6s 重试，与 48 次内部重发分开。

#### 证据

- 规模与总量：
  - MQTT 下发 **443** 条（全部 `qos=0`），其中写线圈命令实例 **430** 条（唯一 `(device,id)` 410 个）、非写线圈 13 条。
  - 写线圈发帧 **478** = 430 首发 + 48 重发；设备回帧 **478/478**；网关发布响应 **491** 条（`status` 全 0、`msg` 全空）= 443 条基线 + 48 条重发额外响应。
- 重发规模：
  - `set coil not return, re set coil` 日志 48 条，全部为 `C14482010373`；涉及 **42/430** 条写线圈命令实例（9.8%；按唯一 id 410 条计 42/410≈10.2%）；37 条×1、4 条×2、1 条×3，最多连续 3 次重发帧。
  - 48/48 紧跟 `uart.c:470 uart_send_data`，帧字节相同；48/48 有后续设备回帧与网关响应；重发发生在设备回帧后 1–13ms、首条 ACK 发布后 1–3ms。
- 多条响应分布（42 条触发重发的命令）：

| 每条命令响应总数 | 命令数 | 说明 |
|---|---:|---|
| 2 条 | 37 | 首帧 1 + 重发 1 |
| 3 条 | 4 | 连续重发 2 次 |
| 4 条 | 1 | `569d99a0` 连续重发 3 次 |

- 42 条命令共 90 条响应 = 42 条首帧响应（带自己 id）+ 48 条重发响应。
- 48 条重发响应中：**34 条带原命令 id**（同 id 重复响应）；**14 条被贴成下一条命令 id**（pending 已覆盖，外溢给下一条）。
- 按命令看：28 条命令的全部响应都带自己 id（23 条 2 次、4 条 3 次、1 条 4 次）；14 条命令为 1 条自己 id + 1 条下一条命令 id。外溢目标下一条命令共收到 2 条带自己 id 的响应。
- 典型样本 `3fca4c06`（单命令、2 条同 id 响应）：

```text
03:34:53.541  [comm_mqtt.c:339] payload ... id=3fca4c06 ... {"powerstate_3":1}
03:34:53.542  [uart.c:470] uart_send_data: d4 eb 05 0f 02 00 00 03 01 06 0f 44
03:34:53.721  [hal_blemesh.c:1204] uart_recv_data: 05 0f 02 00 00 03 15 f6
03:34:53.722  [comm_mqtt.c:1348] ACK id=3fca4c06 status=0
03:34:53.723  [smart_scene_switch3_wifimesh.c:1128] set coil not return, re set coil
03:34:53.724  [uart.c:470] uart_send_data: d4 eb 05 0f 02 00 00 03 01 06 0f 44
03:34:53.965  [hal_blemesh.c:1204] uart_recv_data: 05 0f 02 00 00 03 15 f6
03:34:53.966  [comm_mqtt.c:1348] ACK id=3fca4c06 status=0
```

- 外溢样本：`0ea5ae36` 的两次发帧响应分别为 `0ea5ae36`、`59489b56`；`59489b56` 共收到 2 条带自己 id 的响应（1 条来自上一条重发帧、1 条来自自己）。

#### 对 rbEdge / 调用方的影响

- 网关 → rbEdge MQTT：同 requestId 的重复响应会进入回执入口；14/42 条重发的额外响应会贴成下一条命令 id。
- rbEdge 当前代码（`visualdevice/visualdevice.go` `UpdateVisualDeviceResponse` → `visualdevice/dispatcher.go` `resolveCommandAck`）：首次匹配 ACK 收尾并摘 route；后续同 id ACK 找不到 route，走 `visualdevice/command_trace.go` `logUnmatchedCommandAck` 记 WARN，不二次收尾；`visualdevice/device_response.go` `resolveCommandWaiter` 使用 `LoadAndDelete`，重复同 id 不会再次唤醒 HTTP 等待者。对应测试：`visualdevice/dispatcher_test.go` `DuplicateAckIgnored`、`TestSingleFlightSpilloverAckWithNextRequestIDAccepted`。
- 因此：**sync HTTP 调用方不会收到两个 HTTP 响应**；但网关侧确实发布了多条响应。外溢给下一条命令 id 的响应仍会被边缘按 id 当作下一条命令的 ACK，可能提前收尾（网关侧已接受边界/观察项）。

### 2026-12-24

- 复核确认：网关自动重发每次都会给上游多发布一条 MQTT 响应（48/48 重发帧有设备回帧和响应）；问题不在“是否多响应”，而在响应 id 归属（34 同 id / 14 外溢下一条）。

## 当前方案（阶段一 v1.11.4）vs 领导方案（v0.3）差异与移除逻辑

> 定位：两边**核心目标与约束完全一致**——都在控制 API 路径实现「同一网关下同一设备，同一时刻最多一条命令在飞」，消除网关单 pending 槽覆盖。以下 5 处差异，均源于 12/16–12/23 网关实测推翻了早期假设，以及阶段一按最小复杂度止血的工程收敛。

### 1. 移除 v0.3 的「ACK 超时重试」及连带机制（`tombstones` / 同 id 放行 / `command.ack.timeout`）

**改了什么**
彻底移除发布成功 5s 无回执后的自动重试链（原 `retryCommandAck`、最多 3 次、1s/3s 退避、最长占槽 ~19s），以及为此配套的 10s `tombstones`（墓碑）、同 `requestId` 绕过单飞放行分支和 `command.ack.timeout` / `command.retry` 独立 span。首次发布后只等一次 5s ACK，超时即终态释放并统一记为 `command.ack.failed`（`command.error_reason=ack_timeout`）；仅保留本地 MQTT 发布失败的 `publishWithRetry`（最多 3 次，退避 100/300ms）。

**为什么改**
1. **旧版超时日志本质是同设备覆盖导致的“程序侧误报”，并非真丢回执**：同一设备多条命令在飞时，后发命令 B 会覆盖网关单 pending 槽里的 `requestId`，导致先发命令 A 的设备回帧被网关贴成 B 的 id；A 实际已执行，只是边缘永远等不到 `id=A` 的回执，5s 后误判超时。
   - 12-23 网关日志实测（430 条写线圈）：20 次超时中 **20/20（100%）** 为覆盖型；478 次发帧有 **478/478（100%）** 设备回帧，窗口内 **0 次真丢回执**；
   - 12-05 全天 trace：**19/19（100%）** 超时集中在同设备且均在 +6s 重试恢复；
   - 12-12～12-23 连续 12 天 0.77 日志：384 个唯一超时 `requestId`（388 次事件）中，**383/384（99.7%）** 靠 6s 重试恢复，真最终失败仅 1 例（0.26%，占同期 11,029 条唯一命令的 **0.009%**）；
   - 单飞上线 0.77 v1.11.4 观察 16h13m（404 条命令）：**ACK 超时直接降为 0**，总 pending 最大 785.4ms（消除旧版 ~6.3s 长尾）。
2. **保留超时重试反而引入风险**：12-16 实测网关不按 `requestId` 去重，发布成功后再重试会导致非幂等命令（toggle、相对控制、service 动作）重复执行；且 3 次重试把单命令占槽拉到 ~19s，容易把排队命令拖过 30s TTL。
3. **连带机制失去存在前提**：不再有“超时重试回流 `Submit`”路径后，用来拦截迟到重试的 10s `tombstones` 与同 id 放行分支可直接移除（外部重复请求统一归口 API 10min 幂等表）；也不再需要区分单次 `command.ack.timeout` 与重试耗尽 `command.ack.failed`。

**影响与边界**
遇到极低频的真实丢回执时，边缘不再自动重试恢复（async 仅落日志与 `command.ack.failed` span），以换取零重复执行风险与可预测的 5s 槽位上限。

### 2. 架构收敛：用 `gatewayWorker` 单状态机取代「全局 `flightRegistry` + `command_ack_tracker` + `reinject`」

**改了什么**
整文件移除旧版 `visualdevice/command_ack_tracker.go`（-349 行）与包级全局 `commandAckRecords` / `commandAckMu`；也不按 v0.3 新增全局 `flightRegistry` 和锁外 `dispatcher.reinject`。改为每网关自治的 `gatewayWorker` 独占一把锁 `w.mu`，内部持有各设备 `deviceLane`（`queue` 待发布 + `inFlight` 权威在飞态）和设备级 `ready` FIFO；回执路由索引 `ackRoutes` 挂在 `CommandDispatcher` 实例上，通过构造参数同时注入下行 API 与上行 exhook/worker。

**为什么改**
1. **消除 `reinject` 与三锁协作复杂度**：在 v0.3 中，命令先入网关队列，worker 取出后才做 admission，设备忙就搬进全局 `flightRegistry.pending`，前一条 `release` 时必须锁外调 `reinject` 搬回网关队列（还要处理 `dispatcher.mu` / `registry.mu` / `commandAckMu` 三把锁不嵌套、worker 空闲回收后重建、队列满阻塞等竞态）。当前改为 **`Submit` 时直接按设备进入 `deviceLane.queue`**，命令不搬家；前一条终结时在同锁内清 `inFlight`，若 `lane.queue` 非空直接把该设备重新挂进 `ready` 队尾——`reinject` 自然用不上。
2. **消除全局状态串扰**：原 `commandAckRecords` 为包级全局 map，测试与多调度器实例互相污染；收敛到 `CommandDispatcher` 实例后天然隔离，且 `ackRoutes` 借助 `LoadOrStore` 兼担在飞 `requestId` 唯一占用（防并发覆盖，冲突返 `ErrRequestIDInFlight`），终态按指针 CAS 摘除。

**影响与边界**
状态按 `gatewayWorker` 分片，仅保证**同一网关下同一设备**单飞；设备运行中跨网关切换不在阶段一覆盖范围（已显式记录为 R1 边界）。

### 3. 不引入 1s `cooldown`、不拆跨设备 `turnaround`、不做运行期 `kill switch`

**① 不加 `finalFailed` 后 1s `cooldown`**
- **原因**：0.77 正常回执 p95 ~322ms、max ~508ms（直连最长 1.86s），5s 超时已是极低频异常；1s 冷却只能挡 5–6s 窗口内的迟到回执，挡不住 >6s 或设备离线残留，不能根治，却要给状态机增加冷却态、定时器以及与 worker 回收/Close 的联动复杂度，收益与复杂度不匹配。
- **边界**：5s 超时即终态释放；若现场后续观察到超时后迟到回执贴错下一条，再按实测评估是否补强。

**② 不拆 `command-gateway-turnaround-ms`，保持统一网关级 250ms 间隔**
- **原因**：v0.3 提议拆成同设备 `interval`（支持 0）与跨设备 `turnaround`（默认 0，背靠背发）。但实测网关物理侧是**单 UART + 单 Mesh 信道串行**（物理帧 ~125ms/帧，历史峰值约 6.8/s 打满 256 队列），跨设备 0ms 背靠背有打满网关队列风险。当前撤回 `SetTurnaround`，同时移除 `data.DefaultCommandGatewayIntervalMs`（300ms）双源兜底，改为由 `visualdevice` 单源默认 **250ms**（Nacos 可随时热更新回滚 300ms）。0.77 16h13m 观察总 pending max 785.4ms、0 拒单/0 队满，待长期观察后再定是否调参。

**③ 不做运行期 `kill switch`（`command-single-flight-enabled`）**
- **原因**：旧 `command_ack_tracker` 与新 `deviceLane` 已收口为单一状态机，硬保留一套并行旧调度路径会让分支与测试维护成本翻倍；单飞状态全部在内存、无数据结构迁移，异常回滚直接回退二进制版本最干净。

### 4. 精简回执可观测性：不建 `command.ack.duplicate` Error 根 span 与告警

**改了什么**
沿用原有命令链路 span（`POST → command.build / command.scheduling → mqtt.publish return → attempt → command.ack`），准入拒绝在 `command.scheduling` 标 Error 并补 `logevent`；**不落地** v0.3 的全套 `command.flight.*` span、`command.ack.{duplicate,late,device_mismatch}` 新根 Error span、强制 100% 采样与 `duplicate > 0` 告警；重复/迟到/未匹配 ACK 仅记 rblog WARN 日志（含 device/requestId/status/msg/reason/raw）。

**为什么改**
1. **根本原因：重复/迟到的回执 ACK 本身不带 `TraceID`（`traceparent`），无法与原请求的 Trace 关联**。原命令在正常 ACK 收尾或 5s 超时终态后，已立即摘除 `ackRoutes` 并释放 `ackSpanCtx`；后续再收到重复/迟到回执时，若要强行挂回原 Trace，就必须在内存里额外维护一层短 TTL 的 `requestId → SpanContext` 映射（增加状态与清理复杂度，违背简单性优先）；若按 v0.3 改为新建一条孤立的 `command.ack.duplicate` 根 span，又因 rblog `rb_trace` 表本身没有 `request_id` 列，孤立根 span 既连不上原链路，也无法按 `requestId` 反查，排障价值很低。
2. **叠加现实原因：网关自身约 10% 自动重发会让 Error 根 span 与告警持续误报**。本文上节已证实网关固件存在 ~10% `re set coil` 自动重发（0.77 v1.11.4 16h13m 自然未匹配 ACK 达 59 条，重复回写 9.5%），若每条重复 ACK 都打 Error 根 span 并配 `duplicate > 0` 告警，线上会持续刷屏误报。
3. **其余 `command.flight.*` span**：阶段一不做 join / latest-wins / cooldown，对应 span 自然无须引入。

**影响与边界**
验收与巡检时需把重复回执拆成两类看待：覆盖型（伴随前一条 `ack_timeout`）要求清零；基线型（网关自身重发与外溢）通过未匹配 WARN 单独计量，不计为单飞失败。

### 5. 阶段一简化忙时连发策略：统一 async FIFO + sync 忙拒，暂缓 `join` 与 `latest-wins`（阶段二做）

**改了什么**
阶段一同设备已有未终态命令时，async 命令统一进入该设备有界 FIFO 队列（单设备上限 8、TTL 30s，满则 `42900`），sync 命令立即拒绝 `ErrDeviceBusy`（`40902`）。移除/暂缓 v0.3 的合并与覆盖策略（`MergePolicy`、`SemanticKey` / `MergeKey`、API `mergePolicy` 解析、`admitJoined`、`latest-wins`、`ErrCommandSuperseded`）。

**为什么改**
1. **业务语义尚未拍板，贸然合并/覆盖有丢意图风险**：`latest-wins` 仅对绝对值属性安全，若是相对调节会丢指令；`join` 涉及属性/服务混合队列规则、合并后的结果归属与跨 trace 关联，实现与测试复杂度高。
2. **当前无实际调用场景**：生产不存在 `mergePolicy` 使用方，阶段一先用单飞 + FIFO 把 ACK 覆盖止血，避免范围发散。

**影响与边界**
阶段一过渡期内，同设备短时间连发两条相同语义 async 命令会按顺序各发一次（不再覆盖，但不合并）；`deviceLane` 队列结构已保留扩展点，后续确认业务语义后可在阶段二增量补回（对应需求文档 P1）。
