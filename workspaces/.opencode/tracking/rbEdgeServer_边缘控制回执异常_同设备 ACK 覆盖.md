---
title: rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖
type: task
topic: edge-ack-overwrite
status: 进行中
date: 2026-12-07
updated: 2026-12-16
repo: rbEdgeServer
related_repos: [Deployment]
summary: 网关同设备单 pending 覆盖导致 A 无回执/B 双回执；边缘同设备单飞规避方案的需求、证据与实施现状
template: feature-v1
tags: [ack, gateway, single-flight]
---

# rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖

> 需求文档：记录同设备 ACK 覆盖问题的需求、目标/验收、方案决策、证据链、实施现状与边界。
> 主台账摘要与指针见 [rbEdgeServer 事实与待办](rbEdgeServer.md) T3。
> 本文不记录 MQTT/云平台凭据、密码或密钥。

## 需求分析

### 现象描述

- 同设备连续下发控制命令时：`command.ack.timeout` 5s 超时、B 收到两次回执；A 约 6s 后重试恢复。

**12/05**

- `command.ack.timeout`：trace 口径 19 条（日志行口径 31 条），全部 `C14482010373/卫生间开关`。
- 19/19 在超时后 +6.00s 找到重试回执，耗时 183–396ms。
- 正常回执：606 条，p50 188ms、p95 285ms、最大 714ms。
- `command.scheduling` status=2 = 0，没有队列满。
- 典型：首次发布 → 5s 超时 → 1s 后重试 → 重试后 184–396ms 回执，`status=0`。

**12/07**

- 全天 12 条 `command.ack.timeout`，全部同一设备；4 组 requestId 与网关日志对齐。
- 网关时钟比服务器慢约 10m15s，按 requestId 对齐，不能按时间戳。
- 4 组都是：第一条到网关、网关发帧、第一条无自己的回执；第二条收到两次回执；6s 重试恢复。
- 15:20 EMQX trace 看到两条 `PUBLISH(Q1)` 和网关 PUBACK；MQTT 层没有丢包。

**12/09 生产**

- 1.10.0 从 11-24 到 12-09：**470 次 ACK 超时**，其中 `C14482010373` **355 次（75.5%）**。
- `publish 失败 = 0`，`网关控制响应错误 = 0`，`panic = 0`；问题集中在少数设备的 ACK 超时。
- 5 个超时 ID 全部 `publish=2`：首发丢 ACK，+6s 重试成功；设备实际执行成功。
- 同一秒同设备连续下发，间隔远小于网关回执窗口；和 12/07 的机制一致。

**影响**

- 误报超时；6s 重试是 workaround，不是修复。
- 对 `powerstate=1` 这类幂等命令影响小；对 toggle、相对控制、service 动作有重复执行风险。
- async 调用方只拿到 accepted；最终失败只能靠日志/trace 发现。

### 根因分析

**根因与机制**

```mermaid
sequenceDiagram
  participant E as 边缘 rbEdgeServer
  participant G as 网关（每设备一个 pending）
  participant D as 设备
  E->>G: 命令 A（id=A）
  G->>D: BLE 帧 A
  E->>G: 命令 B（id=B，约 300ms 后）
  Note over G: pending A → B
  D-->>G: 响应 A（帧里只有设备地址）
  G-->>E: ack id=B（A 的响应贴给 B）
  D-->>G: 响应 B
  G-->>E: ack id=B（第二次）
  Note over E: A 5s 无回执 → 超时；B 收到两次
  E->>G: A 重试（约 6s）
  G-->>E: ack id=A
```

关键事实：

- 网关响应帧只有设备地址和结果，没有 MQTT requestId；同设备只能按“最新 pending”贴回执。
- 边缘 `command-gateway-interval-ms=300ms` 只保证发布间隔，不等回执；网关回执窗口实测 306–383ms，B 常在 A 回执前 12–83ms 到达。
- 触发边界不是精确 300ms，而是 **A 的回执到达网关 < B 到达网关**。
- 0ms 间隔还有另一种形态：B 在 A 的 BLE 帧发出前到达，A 的帧根本不发（合帧），不是回执丢。
- 跨设备不是问题：不同设备按响应帧地址路由；5 台设备间隔 300ms，各自 1 次正确回执。
- 已排除：MQTT 丢包、边缘未发送、设备未执行、队列满。

**证据链**

**12/07 四组 requestId 对齐**

| 服务器时间 | 第一条 requestId | 第二条 requestId | 第二条回执 |
|---|---|---|---|
| 11:48:28 | `4ef03d65…` | `0b5148ac…` | 2 次 |
| 11:50:25 | `444aec79…` | `16c00d1d…` | 2 次 |
| 12:22:07 | `773096f1…` | `c0334aef…` | 2 次 |
| 16:03:26 | `89e889c8…` | `a1668c6e…` | 2 次 |

**11:50 逐帧时间线**

```text
03:40:10.393  网关收到第一条 444aec79…，10.497 发 BLE mesh 帧
03:40:10.698  网关收到第二条 16c00d1d…（同设备、同 payload、不同 id）
03:40:10.713  第一帧的回执到了 → 网关记到 16c00d1d 头上
03:40:10.761  网关才发第二条的帧
03:40:11.018  第二帧的回执到了 → 又记到 16c00d1d 头上
```

结果：`444aec79…` 无回执，5s 超时；`16c00d1d…` 两次回执；6s 后重试 `444aec79…`，此时只有一条在飞，回执正常。

**EMQX trace（15:20）**

```text
15:20:00.532  EMQX → 网关  PUBLISH(Q1, PacketId=941, id=c4792ded…)
15:20:00.534  网关 → EMQX  PUBACK(PacketId=941)
15:20:00.831  EMQX → 网关  PUBLISH(Q1, PacketId=942, id=0438d742…)
15:20:00.832  网关 → EMQX  PUBACK(PacketId=942)
15:20:00.952  网关 → EMQX  attributes/response, id=0438d742…
15:20:01.040  网关 → EMQX  attributes/response, id=0438d742…（第二次）
15:20:06.537  EMQX → 网关  PUBLISH(Q1, PacketId=943, id=c4792ded…，重试)
15:20:06.702  网关 → EMQX  attributes/response, id=c4792ded…
```

MQTT 层没有丢包，也没有 QoS0 降级；网关对两条命令都 PUBACK，但业务回执只贴第二条的 id。

**跨设备对照（12/07 04:19:45）**

| 网关时间 | 设备 | 回执 |
|---|---|---|
| 45.030 | C1444202038A | 1 次 |
| 45.340 | A5572800030C | 1 次 |
| 45.643 | C144420203BE | 1 次 |
| 45.948 | A957D40003E2 | 1 次 |
| 46.253 | C144180203AA | 1 次 |

不同设备按响应帧地址路由，各自正确；同设备两条命令帧完全相同，才会覆盖。

**Go 模拟（`../assets/gw-ack-race/README.md`）**

| 场景 | A 第一次 ack | A 重试 | B 回执 |
|---|---|---|---|
| 300ms，网关 250ms | 是 | 否 | 1 次 |
| 300ms，网关 320ms | 否 | 是 | 2 次 |
| 300ms，网关 383ms | 否 | 是 | 2 次 |
| 500ms，网关 383ms | 是 | 否 | 1 次 |
| 1000ms，网关 383ms | 是 | 否 | 1 次 |
| 网关按队列匹配，300ms | 是 | 否 | 1 次 |

边界不是精确 300ms，而是 A 的回执到达网关 < B 到达网关。

**12/09 生产日志**

- 470 次超时 / 355 次集中一台；publish 失败 0；36 次重试；5 个超时 ID 全部 publish=2，重试成功。
- 该设备 `from_rulego=0`，下行全部走 dispatcher；排除规则链旁路。
- 结论：5s 超时 + 重试只是兜底；单飞才是修复。

**2026-12-16 补充：requestId 不去重实测**

- 同 `requestId` 顺序重发（首次 ACK 后再次发送相同 payload）：再次返回 `status=0` ACK，共 2 个同 id ACK。
- 同 `requestId` 150ms 重叠重发：收到 2 个同 id ACK（相隔 129ms），均 `status=0`。
- 结论：网关不按 `requestId` 幂等去重；ACK 超时同 id 重试只对幂等命令安全，非幂等命令需关闭自动重试或接收方去重。完整环境、安全边界与异常说明见 [网关设备 CE18ADB08289](/mnt/d/platform/Deployment/.opencode/tracking/网关设备-CE18ADB08289.md)「requestId 重复请求实测（2026-12-16）」。

### 核心问题讨论

> 本需求的核心判定，区分“边缘 ACK 幂等”“接收方执行幂等”“同设备并发覆盖”三个不同层次。

| # | 核心问题 | 结论 | 证据 / 边界 |
|---|---|---|---|
| 1 | 重复发送同一请求，接收方是否只执行一次？ | **不能保证**；网关不按 `requestId` 去重，重复请求会被再次处理并返回 ACK | 2026-12-16 实测：顺序重复同 id 返回 2 个 `status=0` ACK；150ms 重叠重复返回 2 个同 id ACK（间隔 129ms）。回执/处理层已重复；物理执行次数需网关 `uart_send_data` 日志确认。见「2026-12-16 补充：requestId 不去重实测」与网关设备文档 |
| 2 | 重复收到同一 ACK，边缘是否只收尾一次？ | **是，已验证** | `resolveCommandAck` 首次匹配后摘除路由、停止定时器、置 finalized 并释放槽位；后续同 id 查不到路由，仅记日志并返回 false。测试：`TestSingleFlightDuplicateAckIgnored`、`TestSingleFlightLateAckDoesNotResolveNextCommand`。注意 `retrying` 退避期间收到 ACK 是有效迟到收尾，不是重复 ACK |
| 3 | 同一设备不同请求并发时，是否会发生 ACK 覆盖/错配？ | **走 `CommandDispatcher` 不会；绕过 dispatcher 仍可能** | 当前设备级单飞：同设备不同 `requestId` 进入 pending 排队，前一条终态后才发布；测试 `TestSingleFlightSameDeviceNoGatewayOverlap` 等覆盖。网关固件仍是同设备单 pending；直连 MQTT / rulego 旁路不经状态机，仍可能顶掉 pending；现场观测设备 `from_rulego=0`，其它设备未确认 |

**结论的关系**：

- 第 2 点是边缘状态机防御，不能解决第 1、3 点；
- 第 3 点由同设备单飞规避（仅覆盖 dispatcher 路径）；网关按 `requestId` 关联/排队需改固件，厂商不会修，边缘规避为最终方案；
- 第 1 点是重试的执行幂等边界；网关未实现 `requestId` 去重前，非幂等命令应关闭自动重试或由接收方去重。

### 需求目标

- 消除同设备 ACK 覆盖导致的误超时、双回执、错内容回执。
- 保持跨设备并发，不被同设备单飞拖住。
- 把已实现/未实现/未验证的边界写清楚，避免“代码完成 = 问题解决”。

## 方案与实施

### 最终采用

- 采用方案 A（领导定稿 v0.3）：边缘侧同设备单飞 + 设备状态机规避；厂商不会修固件，边缘规避是最终方案。
- 同设备单飞：上一条未到终态（ACK/超时/最终失败）前，下一条不发布；跨设备不互等。

### 方案与决策台账

#### D1 2026-12-07：先修网关还是先改边缘

- 采用：边缘同设备单飞（等 ACK/终态再发下一条）作为规避；网关固件修（同设备串行化、按 requestId 关联）厂商不会做，不作为待落地项。
- 不采用：加大间隔（影响吞吐且抖动仍覆盖）、同 payload 去重（无法区分重复且可能错内容）、只调大 5s（A 回执永远不会按 A 的 id 返回）。

#### D2 2026-12-08：A、B、池

- 采用 A（领导定稿 v0.3）：dispatcher 全局 `flightRegistry`（按 device）同设备单飞、pending 8、ACK 5s + 1s/3s、join/latest-wins、同设备 interval / 跨设备 turnaround、kill switch。
- 否决 B（每网关设备状态表 + ready + 发布池 ≤8 + 令牌桶、async FIFO）：池不解决“等 ACK”，物理总线串行无吞吐收益，令牌桶还可能压回吞吐。对比见 [command-dispatch-scheme-compare](/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md)。

#### D3 2026-12-09：A 分两步落地

- 第一步：单飞正确性（pending 8、sync 40902、async 429、ACK 5s + 1s/3s、cooldown 1s、tombstone 10s、release/reinject）。
- 第二步：R1 interval/turnaround、R2 service/property 准入分类、R3 join、R4 latest-wins、R5 kill switch 未实施；最终失败约 19s。

#### D4 2026-12-09：合并语义

- `mergePolicy` 默认 `none`；join 仅限双方声明 join + 同语义 + async + 在飞；latest-wins 只替换 pending 同属性名组。
- 上游未接 `mergePolicy`，功能 dormant。

#### D5 2026-12-16：deviceState 归属 dispatcher 还是 gatewayWorker

- 决策：保持 `deviceStateRegistry` 归 `CommandDispatcher`（进程级、按 device 全局状态），不放进 `gatewayWorker`；worker 只管网关级串行、间隔等待与发布。
- 备选：gatewayWorker 持有本网关设备状态（按网关分片、局部性更好）。
- 理由（正确性优先）：
  - 同设备单飞是设备维度不变量；代码未强制“设备固定属于一个网关”，归 worker 只在设备不迁移前提下成立。
  - worker 有空闲回收/重建生命周期；在飞状态、重试、tombstone、cooldown、pending TTL 不能随 worker 消失。
  - ACK 按 requestId 全局路由，回执/定时器跨 goroutine 访问仍需锁；worker 归属省不掉全局索引和锁。
  - 职责与测试：registry 管设备状态机与 ACK 生命周期，可脱离 goroutine/队列单测；worker 管网关串行与发布；dispatcher 负责装配。
- 重新评估前提：若强制设备→网关固定绑定，并解决 worker 回收时的状态/定时器交接，可再考虑按网关分片；即便分片也保留独立 registry 类型，不把状态逻辑塞进 worker 循环。

## 结果与边界

### 实施现状

### 边界与遗留

| 边界 | 状态 | 说明 |
|---|---|---|
| 同设备并发 | ✅ 已覆盖 | 单飞 + 4 个流程测试；生产日志吻合 |
| 跨设备并发 | ✅ 已覆盖 | 实测各自正确回执；物理总线仍串行 |
| 0ms 合帧 | ✅ 已覆盖 | 单飞消除并发窗口；A 帧不会再被 B 顶掉 |
| 设备运行中换网关 | 🟡 设计覆盖 | A 用 dispatcher 全局 map（按 device），单飞层覆盖；无专项测试 |
| rule_job 旁路 | ❌ 未覆盖 | A 只覆盖 dispatcher；直接 `PublicReturnMsgLocal` 不经过 flight，仍可能顶 pending。该设备 `from_rulego=0`，其它设备未确认 |
| 非幂等重试 | ❌ 未覆盖 | ACK 重试可能重复执行；service/toggle/相对控制有风险；2026-12-16 实测网关不按 requestId 去重 |
| async 最终失败 | ❌ 未覆盖 | 调用方只拿到 accepted；最终失败只写日志 |
| async 幂等缓存 | ❌ 未覆盖 | 同 requestId 的 async 重试会被缓存回放成 accepted，不会重新下发 |
| 最终失败后的迟到 ACK | 🟡 部分 | tombstone 10s 挡旧 requestId；如果网关把迟到响应重新贴到新 requestId，边缘无法识别 |
| kill switch | ❌ 未实施 | A 文档有；当前没有；上线后只能回滚二进制 |
| mergePolicy 上游 | ❌ 未接 | 不传 `mergePolicy`，join/latest-wins 永远 dormant |
| 多网关/重启 | ❌ 未验证 | worker 按网关隔离，registry 全局；网关重启/边缘重启会丢内存状态 |
| 生产验证 | ❌ 未做 | 未部署、无灰度、无修复后对比 |

## 相关资产

### 相关文档

- 网关能力与实测记录：[网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](/mnt/d/platform/Deployment/.opencode/tracking/网关设备-CE18ADB08289.md)
- 方案 A/B 对比：[command-dispatch-scheme-compare](/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md)
- 网关直连测试工具：[gw-mqtt-test](../assets/gw-mqtt-test/README.md)
- ACK 覆盖离散事件模拟：[gw-ack-race](../assets/gw-ack-race/README.md)

### 相关会话

- S0 12-07：`ses_db05afeecffeqqtXqqSrr9l6PC`（根因/复现）
- S1 12-08 上午：`ses_dacdb203bffeVEhLvg6n4atpK3`（v1/v2、单飞实现）
- S2 12-08 晚：`ses_dac45e112fferRzahA0R9d9Zyv`（代码审核、A/B 对比）
- S3 12-09 上午：`ses_da73aa969ffeC0FECHdVrMsCaP`（A 定稿、第一步落地）
- S4 12-09 下午：`ses_da6a224fdffeB2lxkqkD900Iwq`（模拟环境、真实网关性能）
- S5 12-09 傍晚：`ses_da659384fffeJ71E10MLjqkdxq`（生产日志、4 个测试、R1–R4）
- S6 12-16：`ses_d836b2104ffe3U5bmYaNt6UHNC`（同 requestId 重复实测、网关文档更新、状态机重构）

### 相关证据

- 代码：`dev` `63de643`（单飞实现）、`ae5ec53`（注释无法执行的测试）；
- 网关日志：`log0.txt`、`log1.txt`、`log2.txt`、`log0 (1).txt`；
- EMQX trace：`gw_ce18.trace`、`ack_ce18.trace`；
- 网关设备能力与测试：`/mnt/d/platform/Deployment/.opencode/tracking/网关设备-CE18ADB08289.md`；
- QoS 关联：本文 T4。
