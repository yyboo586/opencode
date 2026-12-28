---
title: rbEdgeServer 控制调度工作模型设计诊断
type: note
topic: edge-ack-overwrite
date: 2026-12-28
updated: 2026-12-28
repo: rbEdgeServer
summary: 分析暂存区 commandScheduler 工作模型别扭的 6 处结构病根、ses_d44289f58ffeVOvJncZcLs8MqH 复盘与 4 刀收敛方向
template: note-v1
tags: [ack, scheduler, design-review]
---

# rbEdgeServer 控制调度工作模型设计诊断

> 关联需求文档：[rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖](rbEdgeServer_边缘控制回执异常_同设备%20ACK%20覆盖.md)
> 关联复核文档：[rbEdgeServer ACK 单飞：方案差异与网关重发复核](rbEdgeServer_ACK单飞方案差异与网关重发复核.md)
> 关联会话：OpenCode `ses_d44289f58ffeVOvJncZcLs8MqH`（2026-12-28 16:49 → 17:54，13 轮 / 93 步）、本诊断会话（2026-12-28）
> 取证基准：`rbEdgeServer` 当前暂存区（`HEAD=e2b4afa`，`origin/yyb_chore=dfaced2`），31 个文件 `+7022 / -1130`；仅做只读诊断，不代表已拍板改造。

## 核心结论

- **一句话判断**：需求本身只有 5 条简单规则，当前模型之所以别扭，核心原因是**三代历史模型叠床架屋 + 边界切歪 + 手搓锁内外状态搬运**。
- `ses_d44289f58ffeVOvJncZcLs8MqH` 里几次局部修补（收拢 `completeExpired`、补回 `commandPhase` 防发布中被 ACK 超时误杀、把 4 个碎片文件并回 `scheduler.go`、补齐直接单测）修对了症状和局部 bug，但**双通道准入、两张 map 割裂、两段锁登记、散落锁外通知**这四根结构刺一直没拔掉。

## 诊断记录

### 2026-12-28

#### 1. 业务规则 vs 暂存区体量

真实业务规则只有 5 句话：

1. **同网关**：每 250ms 最多发布 1 条命令（物理总线串行）。
2. **同设备**：同时最多 1 条在飞（ACK / 5s 超时 / 发布失败才释放）；多余 async 进 FIFO（上限 8，TTL 30s），sync 立即返 `40902`。
3. **网关总排队上限**：256。
4. **发布重试**：本地发布失败最多试 3 次；如果重试期间 ACK 已到，立即停重试按成功收口。
5. **HTTP 口径**：`sync` 等发布+ACK；`async` 只要没被立即拒绝就返回 `accepted`。

当前暂存区核心生产代码分布（不含测试）：

| 文件 | 行数 | 当前职责 |
|---|---|---|
| `rbEdgeServer/visualdevice/scheduler.go` | 786 | 单锁调度核心 + 4 个状态结构体 + `commandPhase` + 延迟清理 |
| `rbEdgeServer/visualdevice/command_trace.go` | 304 | 调度/发布/ACK span 与 logevent 观测 |
| `rbEdgeServer/visualdevice/device_response.go` | 150 | 包级全局 `commandWaiters` 与 sync ACK span |
| `rbEdgeServer/visualdevice/dispatcher.go` | 97 | 对外门面与 `Submit` 校验/结果分流 |
| `rbEdgeServer/visualdevice/publisher.go` | 76 | `publishWithRetry`（直接接收 `*inFlightCommand`） |
| `rbEdgeServer/visualdevice/ring_queue.go` | 69 | 泛型 FIFO 环形队列 |
| `rbEdgeServer/visualdevice/errors.go` | 24 | 调度预定义错误 |

#### 2. 耦合现状图

```mermaid
flowchart LR
    API["api/command.go"] -->|"1. 先写全局 map"| W["commandWaiters (全局 sync.Map)"]
    API -->|"2. Submit 返 (done, err)<br/>两条错误通道"| D["CommandDispatcher"]
    D --> S["commandScheduler (单锁 mu)"]
    S -->|"先占槽 (第1段锁)"| DI["deviceState.inFlight"]
    S -->|"startPublishTrace (锁外)"| T["command_trace.go"]
    S -->|"再登记 (第2段锁)"| BYID["inFlightByID"]
    S -->|"漏内部结构体 inf"| P["commandPublisher.publishWithRetry"]
    MQ["MQTT 回执"] --> VD["visualdevice.go"]
    VD -->|"3. 查 W 猜 isSync"| W
    VD -->|"4. 分别调两次收尾"| S
```

#### 3. 六个结构病根

1. **三代历史模型叠加，保留上一代“疤痕接口”**
   - `HEAD`（`e2b4afa`）：旧 `command_ack_tracker.go`（`pending/published/timeout/retrying` 全局表 + ACK 超时重试）；
   - `origin/yyb_chore`（`dfaced2`）：`gateway_worker.go` + `device_lane.go`（per-gateway 锁 + `flightPhase` + `workerLifecycle`）；
   - 当前暂存区：删掉旧模型与 `worker` 生命周期，改成单锁 `commandScheduler` + `inFlightByID`。
   - 每次重构都保留了上一代的接口形状和防御痕迹，导致局部改完仍要迁就旧契约。

2. **准入错误走两条通道，API 被迫“假异步偷看”**
   - `rbEdgeServer/visualdevice/dispatcher.go:60-83` 与 `rbEdgeServer/visualdevice/scheduler.go:275-280` 把拒绝拆成两路：
     - `ErrQueueFull` / `ErrDispatcherClosed` / 缺参 → `Submit` 直接返回 `err`（`submitErr`）；
     - `ErrDeviceBusy` / `ErrDeviceQueueFull` → 塞进 `cmd.done` 后 `Submit` 返回 `(cmd.done, nil)`（`doneErr`）。
   - `rbEdgeServer/api/command.go:287-300` 的 async 分支因此被迫写非阻塞 `select { case rejectErr := <-done: ... default: }`，靠注释“拒绝会在 Submit 返回前写入 done”维持约定。

3. **同一条 `sync` 命令被拆在两张互不知情的表里**
   - 下行：`rbEdgeServer/api/command.go:308-309` 在 `Submit` 之前先把 waiter 写进包级全局 `commandWaiters`（`rbEdgeServer/visualdevice/device_response.go:48`），`commandScheduler` 对它无感。
   - 上行：`rbEdgeServer/visualdevice/visualdevice.go:286-288` 自己查 `_, isSync := commandWaiters.Load(httpReply.RequestId)` 决定 `emitSpan=!isSync`，再先后调 `dispatcher.resolveCommandAck` 和 `resolveCommandWaiter`。
   - 派生问题：
     - `command.ack` / `command.ack.failed` span 生成逻辑在 `rbEdgeServer/visualdevice/command_trace.go:211-241` 和 `rbEdgeServer/visualdevice/device_response.go:118-140` 双写；
     - `sync` 的 HTTP 等待超时（默认 3s < 5s ACK 超时）触发 `defer waiter.Close()` 先删 `commandWaiters`，1s 后 ACK 再到达时 `isSync` 变成 `false`，调度器会误走 async 分支再发一条 `command.ack` span。

4. **命令身份劈成两半，`done` 与 `phase` 生命周期错位**
   - `commandEntry`（`rbEdgeServer/visualdevice/scheduler.go:70-84`）存 `phase`（`commandPending` / `commandPublishing` / `commandAwaitingACK`）和 `done`；
   - `inFlightCommand`（`rbEdgeServer/visualdevice/scheduler.go:113-125`）又包一层 `*commandEntry`，带反向指针 `*gatewayState` / `*deviceState` 及 `publishStartTime`/`publishTime`/`ackTimer`/`ctx`/`cancel`；
   - `done` 只表达发布结果（`rbEdgeServer/visualdevice/scheduler.go:102`），但 `commandEntry.phase` 继续活到 `commandAwaitingACK`，同一个对象带有两个终点；
   - `commandPublisher`（`rbEdgeServer/visualdevice/publisher.go:18-26`）注释称“不持有调度器状态，不参与加锁”，但参数直接收受锁保护的内部结构体 `*inFlightCommand`（读 `inf.cmd.message` 与 `inf.ctx`），未真正解耦。

5. **两段锁登记人为制造了“在飞但 ACK 找不到”的窗口**
   - `publishNextReady`（`rbEdgeServer/visualdevice/scheduler.go:610-626`）在第 1 段锁里占了 `state.inFlight`，解锁后立刻发 `admitOK`（`"proceed"`）的 `command.scheduling` span；
   - `publishCommand`（`rbEdgeServer/visualdevice/scheduler.go:632-638`）先 `startPublishTrace`，再进 `registerInFlight`（`rbEdgeServer/visualdevice/scheduler.go:661-689`）拿第 2 段锁才写 `s.inFlightByID`。
   - 代价：存在 ACK 无法匹配的过渡窗口（`rbEdgeServer/visualdevice/scheduler.go:205-208` 注释已明示），逼出 `resolveCommandAck`（L436-441）等多处防御校验；若 `registerInFlight` 发现重复在飞 `requestID`，前面已发出一条 `"proceed"` 的 `command.scheduling` span 和一条开始后又 `abort` 的 `mqtt.publish return` span。

6. **手搓“单锁 + 锁外副作用”，样板与传递清单爆炸**
   - `rbEdgeServer/visualdevice/scheduler.go` 共有 **9 处 `s.mu.Lock()`、25 处 `Unlock`（23 处手工 + 2 处 `defer`）**；
   - `completeExpired(expired)` 散落在 **7 个调用点**（`scheduler.go:296, 310, 451, 622, 681, 744, 766`）；
   - `completeDone` 散落在 **6 个调用点**（`dispatcher.go:81`、`scheduler.go:271, 414, 636, 651, 655`）；
   - `close()`（`scheduler.go:362, 381-383`）已调用 `s.cancel(ErrDispatcherClosed)` 取消父 ctx，后面仍逐个调用 `state.inFlight.cancel(nil)`；
   - `cleanupTimer` + `cleanupIdleGateway`（`scheduler.go:499-542`）主要为了保留 `lastPublishEnd` 来算间隔与 `command.interval_wait_ms`，观测诉求反向推高了状态机复杂度。

#### 4. `ses_d44289f58ffeVOvJncZcLs8MqH` 关键轮次复盘

该会话开始时暂存区为 35 个文件 `+6009 / -1152`，经合并 4 个碎片文件与补测后变为当前 31 个文件 `+7022 / -1130`：

| 轮次 | 用户追问 | 背后的结构病根 | 实际处理 |
|---|---|---|---|
| Turn 0 | `completeExpired` 为何不封装进 `scheduler`？ | 锁外副作用往门面漏 | 只把调用从 `dispatcher.go` 挪回 `scheduler.enqueue`（仍留 7 处） |
| Turn 2 | `commandEntry` 生命周期由谁管？ | `done` 与 `phase`、`commandEntry` 与 `inFlightCommand` 双重生命周期 | 口头解释归 `scheduler`，未收敛模型 |
| Turn 3 | “一直在调整，为什么一直不通顺？”（并选“我被困住了”） | ① 无唯一终结入口；② 锁内外两段式 + 多对锁；③ 双份记账 | 给出 `finishCommand` 止血建议，但**后续未落地** |
| Turn 5–7 | `phasePublishing` 等状态是不是丢了？ | 重构把显式阶段降级成隐式字段，兜不住“重试中收到 ACK” | 补回 `commandPending`/`commandPublishing`/`commandAwaitingACK`（修了发布中被 ACK 超时误杀的 bug） |
| Turn 8 | `device_state.go` 只有 1 个结构体也拆文件？ | 按“名词”拆文件而非按“所有权”拆 | 把 4 个碎片文件并回 `scheduler.go`，内部复杂度仍在 |
| Turn 9–11 | 补 `publisher_test.go` / 查 `device_response_test.go` | “一源一测”将内部 helper 也单拎出来 | 补建 `publisher_test.go` 与 `device_response_test.go` |

#### 5. 后续可选收敛方向（4 刀最小切法，未授权不实施）

保持对外 API 与 R1–R8 语义不变的前提下，按收益排序：

1. **统一 `Submit` 错误语义**：准入拒绝（含 `ErrDeviceBusy` / `ErrDeviceQueueFull`）一律由 `Submit` 直接 `return nil, err`，`done` 只表达已入队命令的发布结果，删掉 `api/command.go:287-300` 的非阻塞偷看。
2. **收拢 `sync` 等待者到调度器内部**：把 `commandWaiters`（或其 `replyCh` + `isSync`）收进命令对象，由 `resolveCommandAck` 一次性完成“摘在飞 + 唤醒 sync + 决定发哪条 `command.ack` span”，消除全局 `sync.Map`、span 双写，以及 sync HTTP 超时后晚到 ACK 错走 async 分支的问题。
3. **消除两段锁登记与 `inFlight` 过渡窗**：在出队同一把锁内写入 `inFlightByID` 并检测重复 `requestID`（把 `command.scheduling` span 移到确认真正发射之后），去掉 `registerInFlight` 二次加锁及过渡窗防御；同时把 `publisher` 参数收敛为 `(message, cancelCtx)`，不再暴露 `*inFlightCommand`。
4. **给锁内状态迁移一个单一收口**：要么引入简单的 `pendingEffects` 队列由统一函数 `flush()` 消费锁外动作（删掉 7 处 `completeExpired` / 6 处 `completeDone` 传参），要么按网关起一个轻量 actor loop + `select` 管单网关串行与定时器，砍掉 `running bool`、`cleanupTimer` 和手工锁切分。

> 决策待定：后续是「直接按现有暂存区收口发版」还是「先做第 1–3 刀最小收敛」（或启用 `design-coach` 退一步对齐整体思路），另行拍板。
