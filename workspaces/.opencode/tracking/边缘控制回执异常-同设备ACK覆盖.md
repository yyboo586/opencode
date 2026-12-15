---
title: 边缘控制回执异常：同设备 ACK 覆盖
type: task
topic: edge-command-ack-timeout
status: 进行中
date: 2026-12-07
updated: 2026-12-10
repo: rbEdgeServer
related_repos: [rbruleserver, rblogserver]
summary: 网关同设备 pending 覆盖导致 A 无回执/B 双回执；边缘单飞已实现未部署；12/03 测试触发不纳入
template: task-v2
tags: [debug]
---

# 边缘控制回执异常：同设备 ACK 覆盖

> 范围：只处理边缘控制命令 ACK 异常（同设备 pending 覆盖）。12/03 规则链自触发已确认是测试触发，不纳入本任务；详见文末附录。
> 状态：单飞代码在本地 `dev` 分支 `63de643`（未合并 master、未部署）；当前工作分支 `yyb_chore` 不包含该代码。生产仍是 1.10.0 旧逻辑，本文的 470 次超时是修复前数据。

## 结论摘要

- 根因：网关对同一子设备只保留一个 pending requestId；同设备第二条命令覆盖第一条，响应帧只有设备地址、没有 requestId，网关把 A 的回执贴到 B 的 id 上。表现：A 5s 超时、B 双回执。
- 不是 MQTT 丢包、不是边缘没发、不是设备没执行、不是队列满。
- 修复方向：边缘侧同设备单飞（等 ACK/终态再发下一条），跨设备不互等；网关固件修仍是厂商侧根治。
- 现状：核心正确性已在本地 `dev` `63de643` 实现并测试；未合并 master、未部署；当前工作分支 `yyb_chore` 没有该代码。
- 12/03 是规则链测试触发，不是本问题的根因；只留附录。

## 目标

- 消除同设备 ACK 覆盖导致的误超时、双回执、错内容回执。
- 保持跨设备并发，不被同设备单飞拖住。
- 把已实现/未实现/未验证的边界写清楚，避免“代码完成 = 问题解决”。

## 验收标准

- 同设备上一条命令未到终态（ACK/超时/最终失败）前，下一条不发布到网关。
- A 的 ACK 不会被 parked 的 B 消费；B 不会在 A 之前发布。
- 跨设备不因单飞互等；同一网关其他设备不受影响。
- 4 个流程测试 + `go test -race ./visualdevice ./api` 通过。
- 灰度上线后 `command.ack.timeout` 相对 470 基线下降，且无新增重复执行/错回执。
- 未闭环边界有明确处置或记录。

## 范围与排除

- **12/03 规则链自触发**：按用户确认是规则链测试触发，非生产问题；不纳入。详见 `../archive/tracking/rbEdgeServer/边缘控制规则链测试自触发-12-03.md`。
- **QoS**：网关实际下行是 `PUBLISH(Q1)`，MQTT 层没有丢包/QoS0 降级；单独记录在 `网关下行QoS不一致-2026-12-07.md`。
- **12/05 早期候选 A/B**：已被 12/07 网关日志推翻，本文只保留排除结论。
- **网关固件修**：仍推荐厂商修（同设备命令串行化、响应按 requestId 匹配）；本文只做边缘规避。

## 现象与影响

### 12/05

- `command.ack.timeout`：trace 口径 19 条（日志行口径 31 条），全部 `C14482010373/卫生间开关`。
- 19/19 在超时后 +6.00s 找到重试回执，耗时 183–396ms。
- 正常回执：606 条，p50 188ms、p95 285ms、最大 714ms。
- `command.scheduling` status=2 = 0，没有队列满。
- 典型：首次发布 → 5s 超时 → 1s 后重试 → 重试后 184–396ms 回执，`status=0`。

### 12/07

- 全天 12 条 `command.ack.timeout`，全部同一设备；4 组 requestId 与网关日志对齐。
- 网关时钟比服务器慢约 10m15s，按 requestId 对齐，不能按时间戳。
- 4 组都是：第一条到网关、网关发帧、第一条无自己的回执；第二条收到两次回执；6s 重试恢复。
- 15:20 EMQX trace 看到两条 `PUBLISH(Q1)` 和网关 PUBACK；MQTT 层没有丢包。

### 12/09 生产

- 1.10.0 从 11-24 到 12-09：**470 次 ACK 超时**，其中 `C14482010373` **355 次（75.5%）**。
- `publish 失败 = 0`，`网关控制响应错误 = 0`，`panic = 0`；问题集中在少数设备的 ACK 超时。
- 5 个超时 ID 全部 `publish=2`：首发丢 ACK，+6s 重试成功；设备实际执行成功。
- 同一秒同设备连续下发，间隔远小于网关回执窗口；和 12/07 的机制一致。

### 影响

- 误报超时；6s 重试是 workaround，不是修复。
- 对 `powerstate=1` 这类幂等命令影响小；对 toggle、相对控制、service 动作有重复执行风险。
- async 调用方只拿到 accepted；最终失败只能靠日志/trace 发现。

## 根因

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

### 为什么不是这些

| 候选 | 排除依据 |
|---|---|
| MQTT 丢包/QoS0 | EMQX trace 看到 `PUBLISH(Q1)` 和网关 PUBACK；实际投递 Q1 |
| 边缘没发 | 网关日志看到第一条 `pub` 和 `uart_send_data`；帧已发 |
| 设备没执行 | 重试回执 `status=0`；设备实际状态变化 |
| 队列满 | 12/05 `command.scheduling status=2=0`；12/07 也无队列满 |
| 规则链插队 | 12/09 该设备 `from_rulego=0`，全部走 dispatcher |
| 调大 5s 能修 | 第一条回执永远不会按它的 id 发出，调大只会更晚重试 |

## 证据链

### 12/07 四组 requestId 对齐

| 服务器时间 | 第一条 requestId | 第二条 requestId | 第二条回执 |
|---|---|---|---|
| 11:48:28 | `4ef03d65…` | `0b5148ac…` | 2 次 |
| 11:50:25 | `444aec79…` | `16c00d1d…` | 2 次 |
| 12:22:07 | `773096f1…` | `c0334aef…` | 2 次 |
| 16:03:26 | `89e889c8…` | `a1668c6e…` | 2 次 |

### 11:50 逐帧时间线

```text
03:40:10.393  网关收到第一条 444aec79…，10.497 发 BLE mesh 帧
03:40:10.698  网关收到第二条 16c00d1d…（同设备、同 payload、不同 id）
03:40:10.713  第一帧的回执到了 → 网关记到 16c00d1d 头上
03:40:10.761  网关才发第二条的帧
03:40:11.018  第二帧的回执到了 → 又记到 16c00d1d 头上
```

结果：`444aec79…` 无回执，5s 超时；`16c00d1d…` 两次回执；6s 后重试 `444aec79…`，此时只有一条在飞，回执正常。

### EMQX trace（15:20）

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

### 跨设备对照（12/07 04:19:45）

| 网关时间 | 设备 | 回执 |
|---|---|---|
| 45.030 | C1444202038A | 1 次 |
| 45.340 | A5572800030C | 1 次 |
| 45.643 | C144420203BE | 1 次 |
| 45.948 | A957D40003E2 | 1 次 |
| 46.253 | C144180203AA | 1 次 |

不同设备按响应帧地址路由，各自正确；同设备两条命令帧完全相同，才会覆盖。

### Go 模拟（`../assets/gw-ack-race/README.md`）

| 场景 | A 第一次 ack | A 重试 | B 回执 |
|---|---|---|---|
| 300ms，网关 250ms | 是 | 否 | 1 次 |
| 300ms，网关 320ms | 否 | 是 | 2 次 |
| 300ms，网关 383ms | 否 | 是 | 2 次 |
| 500ms，网关 383ms | 是 | 否 | 1 次 |
| 1000ms，网关 383ms | 是 | 否 | 1 次 |
| 网关按队列匹配，300ms | 是 | 否 | 1 次 |

边界不是精确 300ms，而是 A 的回执到达网关 < B 到达网关。

### 12/09 生产日志

- 470 次超时 / 355 次集中一台；publish 失败 0；36 次重试；5 个超时 ID 全部 publish=2，重试成功。
- 该设备 `from_rulego=0`，下行全部走 dispatcher；排除规则链旁路。
- 结论：5s 超时 + 重试只是兜底；单飞才是修复。

## 方案与决策台账

### D1 2026-12-07：先修网关还是先改边缘

| 方案 | 结论 |
|---|---|
| 网关固件修（同设备串行化、响应按 requestId） | 推荐，厂商侧根治；未落地 |
| 边缘同设备单飞（等 ACK 再发下一条） | 采用，作为边缘规避 |
| 加大间隔 300ms → 500ms/1s | 不采用；影响同网关吞吐，且回执窗口抖动时仍可能覆盖 |
| 同设备同 payload 去重 | 不采用；无法判断两条命令是否真的重复，且不同 payload 会错内容 |
| 只调大 5s | 不采用；第一条回执永远不会按它的 id 发出 |

### D2 2026-12-08：A、B、池

- **A（领导定稿 v0.3）**：dispatcher 全局 `flightRegistry`（按 device）、同设备单飞、pending 8、ACK 5s + 1s/3s、join/latest-wins、同设备 interval / 跨设备 turnaround、kill switch。
- **B（讨论方案）**：每网关设备状态表 + ready + 发布池 ≤8 + 令牌桶；async FIFO，不 join/latest-wins。
- **结论**：采用 A。B 的池不解决“等 ACK”，物理总线串行，池没有吞吐收益；令牌桶还可能把吞吐压回去。
- 详细对比：`/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md`。

### D3 2026-12-09：A 分两步落地

- 第一步：单飞正确性（同设备单飞、pending 8、sync 40902、async 429、ACK 5s + 1s/3s、cooldown 1s、tombstone 10s、release/reinject）。
- 第二步：R1 interval/turnaround、R2 service/property 准入分类、R3 join、R4 latest-wins；R5 kill switch 未实施。
- 参数：每设备 pending 8、TTL 30s、cooldown 1s、tombstone 10s；ACK 5s + 1s/3s（最终失败约 19s）。

### D4 2026-12-09：合并语义

- `mergePolicy` 默认 `none`；join/latest-wins 需要显式策略，默认不生效。
- join 仅限“双方声明 join + 同语义 + async + 在飞”；latest-wins 只替换 pending 同属性名组。
- 这是保守子集，不是 A 文档的完整语义；上游未接 `mergePolicy`，功能 dormant。

### D5 2026-12-09：publish 等待

- `PublicReturnMsgLocal` PUBACK 等待 2s → 500ms；3 次尝试最坏 1.9s，低于 sync API 默认 3s 预算。
- 这是独立改动，不属于 ACK 覆盖修复本身。

### D6 2026-12-10：12/03 排除

- 12/03 为规则链测试触发，非生产问题；不纳入本任务，只留附录/归档。

## 实施现状

### 当前 Git 状态（2026-12-10 核对）

- 单飞代码在本地 `dev` 分支 `63de643`（`ff`），17 个文件、+2231/-118；`dev` 领先 `origin/dev` 2 个提交，未合并 master。
- 当前工作分支 `yyb_chore`（`e55e7a6`）没有 `visualdevice/device_flight.go`、`device_flight_flow_test.go`、`gateway_worker.go`；`git status` 干净。
- 所以“已实现”指 `dev` 分支，不是当前工作区；要用需切分支或合并。

### dev 63de643 包含

- `visualdevice/device_flight.go`：`flightRegistry`，按 device 单飞；pending 8、TTL 30s、cooldown 1s、tombstone 10s；`Close` 唤醒 queued/parked。
- `visualdevice/dispatcher.go`：`CommandMeta`、`Submit(ctx,msg,meta)`、`enqueue/reinject`；parked/rejected 不消耗 300ms。
- `visualdevice/gateway_worker.go`：dispatch 先 admission：proceed / parked / rejected / dropped；span 加 `command.flight.decision`。
- `visualdevice/command_ack_tracker.go`：ack / 发布失败 / 最终失败调用 release；重试超时不 release；迟到/重复/设备不匹配日志。
- `api/command.go`：40902 设备忙（HTTP 409）、42900 队列满（HTTP 429）；sync 快速失败；async 入队失败同步报错；40902/42900 不进幂等缓存。
- `visualdevice/device_flight_flow_test.go`：4 个流程测试（同设备不重叠、parked 交叉 ACK 忽略、迟到 ACK 不结束下一条、重试期间 B 保持 parked）。
- `localEmqxClient/localClient.go`：`PublicReturnMsgLocal` PUBACK 等待 500ms。

### 验证

- 会话中在 `dev` 工作区：`go build ./...` 通过；`go test -race ./visualdevice ./api` 通过；4 个流程测试 + 全包通过（1.9s）。
- 本地模拟：同设备顺序 sync 约 24ms；6 条 sync/3 设备 → 3 completed + 3 个 40902；60 条 async burst → 约 30 条被拒但 HTTP 200。
- 真实网关：单设备 sync 平均 270ms；跨设备 2 条约 750–770ms；直连 MQTT 4ms 间隔各自正确回执。
- 3 个真实服务器测试（`Test_testlock`、`Test_checkDeviceOffline`、`Test_testlock2`）已注释；没有 CI 集成/真实网关回归。
- 当前工作分支 `yyb_chore` 没有这些文件，未复跑。

### 未完成

- `dev` `63de643` 未推送、未合并 master、未部署；当前 `yyb_chore` 无代码；生产仍是 1.10.0 旧逻辑。
- 没有修复后的生产 ACK 超时/重复执行对比。
- 470 次超时是修复前数据，不能当作修复效果。

## 边界与遗留

| 边界 | 状态 | 说明 |
|---|---|---|
| 同设备并发 | ✅ 已覆盖 | 单飞 + 4 个流程测试；生产日志吻合 |
| 跨设备并发 | ✅ 已覆盖 | 实测各自正确回执；物理总线仍串行 |
| 0ms 合帧 | ✅ 已覆盖 | 单飞消除并发窗口；A 帧不会再被 B 顶掉 |
| 设备运行中换网关 | 🟡 设计覆盖 | A 用 dispatcher 全局 map（按 device），单飞层覆盖；无专项测试 |
| rule_job 旁路 | ❌ 未覆盖 | A 只覆盖 dispatcher；直接 `PublicReturnMsgLocal` 不经过 flight，仍可能顶 pending。该设备 `from_rulego=0`，其它设备未确认 |
| 非幂等重试 | ❌ 未覆盖 | ACK 重试可能重复执行；service/toggle/相对控制有风险 |
| async 最终失败 | ❌ 未覆盖 | 调用方只拿到 accepted；最终失败只写日志 |
| async 幂等缓存 | ❌ 未覆盖 | 同 requestId 的 async 重试会被缓存回放成 accepted，不会重新下发 |
| 最终失败后的迟到 ACK | 🟡 部分 | tombstone 10s 挡旧 requestId；如果网关把迟到响应重新贴到新 requestId，边缘无法识别 |
| kill switch | ❌ 未实施 | A 文档有；当前没有；上线后只能回滚二进制 |
| mergePolicy 上游 | ❌ 未接 | 不传 `mergePolicy`，join/latest-wins 永远 dormant |
| 多网关/重启 | ❌ 未验证 | worker 按网关隔离，registry 全局；网关重启/边缘重启会丢内存状态 |
| 生产验证 | ❌ 未做 | 未部署、无灰度、无修复后对比 |
| 12/03 规则链防复发 | 不在本任务 | 测试触发；只停用链路，未做环检测/限流 |

## 附：12/03 规则链测试自触发（不纳入）

- 按用户确认，12/03 是规则链测试触发，不是生产问题。
- `Mf8Agd62WgAp`（午休）自触发闭环：传感器和执行器读写同一个 `C1444202038A.powerstate_1`。
- 峰值约 6.8 条/s > 网关 3.3 条/s，队列 256 满，18,326 个失败 span；链路已 disabled。
- 12/03 的 146 条 ACK 超时是该负载下的下游现象，不是 12/05 的 pending 覆盖根因。
- 详细分析：`../archive/tracking/rbEdgeServer/边缘控制规则链测试自触发-12-03.md`。

## 来源

### 会话

- S0 12-07：`ses_db05afeecffeqqtXqqSrr9l6PC`（根因/复现）
- S1 12-08 上午：`ses_dacdb203bffeVEhLvg6n4atpK3`（v1/v2、单飞实现）
- S2 12-08 晚：`ses_dac45e112fferRzahA0R9d9Zyv`（代码审核、A/B 对比）
- S3 12-09 上午：`ses_da73aa969ffeC0FECHdVrMsCaP`（A 定稿、第一步落地）
- S4 12-09 下午：`ses_da6a224fdffeB2lxkqkD900Iwq`（模拟环境、真实网关性能）
- S5 12-09 傍晚：`ses_da659384fffeJ71E10MLjqkdxq`（生产日志、4 个测试、R1–R4）

### 证据与资产

- 代码：`dev` `63de643`（单飞实现）、`ae5ec53`（注释无法执行的测试）；
- 网关日志：`log0.txt`、`log1.txt`、`log2.txt`、`log0 (1).txt`；
- EMQX trace：`gw_ce18.trace`、`ack_ce18.trace`；
- Go 模拟：`../assets/gw-ack-race/README.md`；
- 网关直连测试：`../assets/gw-mqtt-test/README.md`；
- A/B 对比：`/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md`；
- 网关设备档案：`../memory/网关设备-CE18ADB08289.md`；
- QoS 关联：`网关下行QoS不一致-2026-12-07.md`。

### 关键轮次

- 根因：S0 #0/#29/#31/#35；S5 #6/#9。
- 方案：S3 #6/#11；S5 #21/#24。
- 边界：S5 #9/#24/#25；S4 #12；S3 #30。
