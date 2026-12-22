---
title: rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖
type: task
topic: edge-ack-overwrite
status: 进行中
date: 2026-12-07
updated: 2026-12-22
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

> 2026-12-22 重写：只写问题、证据、约束、需求与验收；方案/实现细节（单飞、状态机、D1–D11 等）见下文「方案与实施」。
> 标记：`[事实]` 有日志/实测证据；`[推论]` 由事实推出；`[已定]` 已讨论拍板；`[待定]` 尚未决策。
> 当前生产证据主要来自网关 `CE18ADB08289` 与设备 `C14482010373`；其它型号/设备的覆盖范围待确认。

### 1. 现象与影响

#### 1.1 现象

`[事实]`

- 同一设备连续下发控制命令时：第一条命令约 5s 报 `command.ack.timeout`，第二条命令收到两次回执；约 6s 后重试第一条可恢复。
- 12/05：19 条 trace 超时全部集中在 `C14482010373/卫生间开关`；19/19 在超时后 +6.00s 找到重试回执。同期正常回执 606 条，p50 188ms、p95 285ms、最大 714ms；`command.scheduling status=2` 为 0。
- 12/07：全天 12 条 `command.ack.timeout`，全部同一设备；4 组 requestId 与网关日志对齐：第一条到网关、发帧后无自己的回执；第二条收到两次回执；6s 重试恢复。EMQX trace 显示两条 `PUBLISH(Q1)` 和 PUBACK，MQTT 层无丢包。
- 12/09 生产：11-24～12-09 共 470 次 ACK 超时，其中 `C14482010373` 355 次（75.5%）；publish 失败、网关控制响应错误、panic 均为 0；5 个超时 requestId 全部 publish=2，重试后成功。该设备 `from_rulego=0`，下行全部经控制 API/dispatcher 路径。

#### 1.2 业务影响

`[推论]`

- 调用方把实际可能已执行的命令当作超时失败；
- 6s 重试是绕过问题的临时手段，对 toggle、相对控制、service 动作等非幂等命令存在重复执行风险；
- 第二条命令收到两次回执，可能把第一条的执行结果误认为第二条的结果；
- async 调用方只拿到 `accepted`，最终失败只能靠日志/trace/设备状态上报发现。

### 2. 证据与范围

#### 2.1 已有证据

`[事实]`

- 网关对同一子设备只有一个 pending 回执关联槽；同设备并发时会把第一条响应贴到第二条 requestId 上。
- 不同设备按响应帧中的设备地址路由正常（12/07 五台设备各一次回执均正确）。
- 网关不按 requestId 去重：12/16 实测顺序重发和 150ms 重叠重发均返回两次 `status=0` 回执；物理执行次数尚未用网关 `uart_send_data` 日志确认。
- 复现窗口：文档模拟取 300ms 间隔 + 网关响应 320–383ms 时复现“A 无回执/重试、B 双回执”；500/1000ms 间隔下模拟未复现。该模拟只说明固定延迟小于间隔时不会重叠，不代表真实回执存在 500ms 上限。
- 实际回执耗时存在长尾：
  - 生产正常回执 p50 188ms、p95 285ms、最大 714ms；
  - 12-09 走 edge API 单设备 5 条：230/272/191/384/275ms（平均约 270ms）；
  - 12-09 直连网关测试：卫生间设备 346/422/270/246ms（平均约 321ms），另一台色温灯 601/1861/707/458ms（中位约 654ms，存在 1.861s 长尾）。
- 网关可并发接收不同设备命令并排队，但物理侧为单 UART + 单 Mesh 信道串行，物理帧约 125ms/帧；历史峰值约 6.8 条/s 打满 256 队列。
- 12/07 网关日志显示物理帧间隔约 125ms；12/09 跨设备两条命令总墙钟约 748–770ms，均 completed。

#### 2.2 证据缺口

`[待定]`

- 现网证据主要来自 `CE18ADB08289` 和 `C14482010373`；其它网关型号/固件/设备是否存在同样行为尚未普查。
- 除控制 API 外的下行入口（rule_job、其它服务、直接 MQTT 发布）尚未盘点，是否也受同设备覆盖影响未知。
- 网关在设备离线、慢响应、丢弃命令或响应超过 5s 时，pending 槽和迟到响应的行为未实测。
- 网关对同设备多条命令是否严格按接收顺序执行/回执、是否会丢响应，现有材料不足以确认。
- 发布间隔 250/300ms 的容量与长尾影响未在本地压测；本地设备数量不足，改为测试环境部署后观察日志/指标。

### 3. 机制与约束

`[事实]`

- 网关回执帧包含设备地址和结果，没有命令 id；回执中的 requestId 由网关按当前 pending 关系附加。
- 网关同一子设备只有一个 pending；不同设备可并发接收/排队，物理通道串行；固件不会修复。
- 边缘发布间隔只控制发送节奏，不等于等待回执；网关回执耗时存在长尾。
- ACK `status=0` 只表示网关收到/处理，不保证设备物理执行成功；最终状态看后续属性上报（`LastDataMap`）。

`[推论]`

在固件不变的前提下，只要同一物理设备同时存在两条“已下发且结果未明确”的命令，其响应窗口就可能重叠，边缘无法可靠区分哪条响应属于哪条请求。要消除回执错配，所有下发入口都必须保证：**同一设备任意两条命令的网关回执窗口不重叠**（或对网关严格顺序/超时行为有可靠保证并据此建立可证明的关联规则）。

上述约束只决定“不能同时有两条未终态命令”，不决定后续命令如何处理。额外命令是排队、合并、拒绝还是等待，属于业务策略需求，需单独定义。

### 4. 协议与报文示例

#### 4.1 下发指令（rbEdge → 网关）

Topic：

```text
v1/gateway/CE18ADB08289/attributes
```

Payload（属性控制示例）：

```json
{
  "device": "C14482010373",
  "id": "req-20261222-0001",
  "data": {
    "powerstate_3": 0
  }
}
```

字段：

| 字段 | 含义 |
|---|---|
| `device` | 目标子设备名（平台设备名） |
| `id` | 调用方/边缘生成的 requestId，用于回执关联和幂等 |
| `data` | TSL 属性键值；支持一条报文携带多个属性，值按 TSL dataType 编组（bool/enum 转 0/1 等） |

service 控制外层结构相同，`data` 为 service 输入参数键值；当前构造报文不额外携带 service 名称字段。

#### 4.2 网关回执（网关 → rbEdge）

Topic：

```text
v1/gateway/CE18ADB08289/attributes/response
```

Payload：

```json
{
  "device": "C14482010373",
  "id": "req-20261222-0001",
  "data": {
    "status": 0,
    "msg": ""
  }
}
```

字段：

| 字段 | 含义 |
|---|---|
| `device` | 响应所属子设备 |
| `id` | 网关按当前 pending 附加的 requestId；同设备并发时可能被贴成后一条的 id |
| `data.status` | 0 表示网关已接收/处理，不代表设备物理执行成功 |
| `data.msg` | 结果或错误描述，正常常为空串 |

#### 4.3 覆盖时的表现

```text
下发 A：{"device":"C14482010373","id":"A","data":{"powerstate_3":1}}
下发 B：{"device":"C14482010373","id":"B","data":{"powerstate_3":0}}

回执 1：{"device":"C14482010373","id":"B","data":{"status":0,"msg":""}}  ← A 的响应被贴成 B
回执 2：{"device":"C14482010373","id":"B","data":{"status":0,"msg":""}}  ← B 自己的响应
```

两条 ACK 的结构可能完全相同（都成功时 `status=0`、`msg=""`），关键问题是 **id 归属错误**；若 A/B 的结果不同，后一条命令可能收到错误的结果内容。

### 5. 需求目标

#### 5.1 正确性

- **R1 同设备单未终态** `[已定]`
  - 覆盖范围：仅 `CommandDispatcher` 控制 API 路径（`POST /api/command/service|property` → `Submit` → `gatewayWorker`）；rule_job 旁路、其它服务直连、直接 MQTT 发布不纳入阶段一范围，作为已知边界记录。
  - 同一网关下同一设备，任意时刻最多一条命令处于“已下发且结果未明确”状态；覆盖范围内所有下发入口均遵守，不得再出现同设备命令回执窗口重叠导致的错配。
  - “在飞”从命令成功下发持续到明确终态；调用方 HTTP 等待超时不算命令终态。
  - 跨网关/设备运行中换网关不纳入阶段一覆盖范围（当前代码按 gatewayWorker 分片），作为边界记录；其它网关型号/设备只要走 dispatcher 路径逻辑上适用，但已验证样本仅 `CE18ADB08289`/`C14482010373`，测试环境继续观察。

- **R2 回执归属正确** `[已定]`
  - 每条命令的结果只能归属于其原 requestId 和原命令内容；不得把 A 的结果记到 B；
  - 重复、迟到、无法匹配的回执不得改变其它命令状态或二次收尾。

- **R3 同设备连发语义** `[已定，阶段一]`
  - 阶段一：同一设备已有未终态命令时，async 命令全部按 FIFO 排队（单设备上限 8、TTL 30s）；sync 命令立即拒绝 `ErrDeviceBusy`（40902），不排队。
  - 属性最新值覆盖（latest-wins）、相同语义命令合并（join）、非幂等服务的忙时拒绝策略均放**阶段二**，阶段一不实施。
  - 阶段二兼容性：当前同设备单飞、`deviceLane` 队列和准入逻辑可增量扩展；阶段二需调整 `CommandMeta`、队列变更/TTL 清理、join 结果语义、可观测性和策略测试，不需推翻单飞核心。

- **R4 重试与幂等边界** `[已定]`
  - ACK 超时后不自动重试（不恢复同 requestId 的 ACK 超时重试）。
  - 保留 `publishWithRetry`：本地 MQTT 发布失败最多 3 次（退避 100/300ms，单次 PUBACK 等待 500ms，最坏约 1.9s）。
  - 明确边界：`PublicReturnMsgLocal` 返回 false 包含两类：
    1. 确定未发送（nil 消息、JSON 序列化失败等），重试安全；
    2. 结果未知（`WaitTimeout(500ms)` 超时或发送后 `token.Error()!=nil`）：PUBLISH 已发出，broker 可能已接收并经 exhook 改写主题转发，网关/设备可能已执行；publisher 超时只是本地等待超时，不会撤回已发出的消息。
  - 依据为 MQTT QoS1 语义 + 本仓代码链路判断，尚无现场/实测的“PUBACK 超时后重复执行”样本。
  - 接受结果未知时重发可能重复投递/执行的风险（网关不按 requestId 去重）；MQTT QoS1 协议层重传/重连也可能重复；边缘不保证物理只执行一次，不承诺端到端 exactly-once。
  - 未来如需消除该风险，需将 publisher 返回值细化为“确定未发送/已发送未确认/成功”三态，仅对确定未发送重试。
  - API 幂等表继续按 requestId 在 10min 内等待/回放外部重复请求，不进入 dispatcher。

- **R5 ACK 超时后的设备释放/冷却** `[已定，阶段一不引入 cooldown]`
  - ACK 超时意味着结果未知（可能未到网关、已执行但 ACK 丢失/迟到、网关/设备失败或仍在处理），不能当“未执行/失败”。
  - 决策：5s ACK 超时即终态，立即释放设备槽位并提升下一条同设备命令；阶段一不引入 cooldown/隔离状态。
  - 原因：1）5s 已远大于正常回执耗时（p95 285ms、最大 714ms、直连实测最长 1.861s），超时本身已是低频异常；2）1s cooldown 只覆盖 5~6s 迟到响应的子集，超过 6s 或设备离线长期残留仍防不住，不能根治；3）cooldown 会给设备状态机增加“冷却中/截止时间”状态，并带来冷却期新命令策略、定时器/worker 回收/Close、测试与可观测性等复杂度，收益与复杂度不匹配；4）超时后同 id 重试已由 R4 否决。
  - 接受边界与观察：超时后旧请求的迟到响应仍可能被网关贴到新 requestId（无法完全排除），作为已接受边界记录；单飞上线后在测试环境观察 ACK 超时/迟到回执，若出现实际贴错再评估 cooldown 或更强隔离方案。
  - 领导 v0.3 差异：v0.3 的 `finalFailed` 后 cooldown 1s 不再采用，需同步确认。

- **R6 async 调用方最终结果可见性** `[已定，保持现状]`
  - HTTP async 调用方（`mode=async` 或 auto 解析为 async）入队成功只返回 `accepted`；
  - 后续成功/失败/超时/过期不通过 API 回调或查询接口返回，只通过边缘日志、trace、指标及设备状态上报观测；
  - 本次不改变 async API 契约，不新增回调/查询接口。

#### 5.2 并发、容量与性能

- **R7 跨设备并发** `[已定]`
  - 口径：逻辑并发、物理串行；设备 A 在飞等 ACK 时不阻塞设备 B 的排队命令按网关 ready 顺序参与发布（仍受网关发布间隔约束）。
  - 阶段一不设延迟/吞吐硬性量化指标，测试环境观察后再评估。

- **R8 网关发布节流与容量** `[已定]`
  - 保持网关级统一 250ms 间隔、单设备排队上限 8、TTL 30s（不采用领导 v0.3 的同设备 interval / 跨设备 turnaround 拆分）。
  - 本地无足够设备做 20–30 条小步压测，改为部署测试环境后观察日志/指标（ACK p50/p95/p99/max、timeout、重复/未匹配 ACK、排队等待/拒绝、`status=2`、网关 `uart_send_data` 间隔等）后再决定是否调整默认值。

#### 5.3 范围与约束

- 入口范围 `[已定]`：仅 `CommandDispatcher` 控制 API 路径；rule_job、其它服务、直连 MQTT 等不覆盖，作为已知边界记录。
- 设备/网关范围 `[已定/观察]`：逻辑上所有经 dispatcher 的网关/设备适用；已验证样本仅 `CE18ADB08289`/`C14482010373`，其它网关型号/设备在测试环境观察；跨网关/运行中换网关不在阶段一覆盖范围。
- 明确不做：修改网关固件（厂商不会修）；依赖网关按 requestId 去重。

### 6. 验收标准

`[待定，需与业务确认量化值]`

- **功能验收**：
  - 同设备连续/并发下发不再出现 A 超时、B 双回执、错内容回执；
  - 重复/迟到/未匹配回执不破坏状态；
  - 同设备连发按 R3 阶段一语义处理；跨设备并发不被同设备等待阻塞；
  - 边界场景（ACK 超时后下一条、发布失败/结果未知、设备换网关、旁路入口）有对应测试或明确范围说明。
- **生产验收**：
  - 观察期内 `command.ack.timeout` 次数/比例（基线：15 天 470 次，其中单设备 355 次）、双回执/错内容回执、排队拒绝率、命令延迟 p95/p99、`status=2` 等指标达到目标；
  - 观察期、灰度范围和回滚条件待定。
- **验证方式**：本地设备不足，容量与长尾验证通过测试环境部署后观察日志/指标完成。

### 7. 与领导方案 v0.3 的差异/待确认

| 主题 | 领导 v0.3 | 当前决定 | 处理 |
|---|---|---|---|
| 核心单飞约束 | 同设备单飞 | 一致（R1/R2） | 已对齐 |
| ACK 超时重试 | 保留同 id 超时重试（1s/3s 退避） | R4 不重试 | 与 v0.3 冲突，需同步确认 |
| 超时后冷却 | `finalFailed` 后 cooldown 1s 或同 id 重试 | R5 已定：不加 cooldown，5s 超时后立即释放 | 与 v0.3 cooldown 1s 冲突，需同步确认 |
| join/latest-wins | 方案内完整策略矩阵 | R3 阶段一 FIFO；阶段二再做 | 与 D3 一致，需确认阶段二归属 |
| 发布间隔 | 同设备 interval + 跨设备 turnaround 拆分 | R8 已定：保持统一网关级 250ms + 测试环境观察 | 与 v0.3 拆分冲突，需同步确认 |
| async 最终结果 | async accepted 固有语义 + 日志/trace 兜底 | R6 保持现状 | 已对齐 |
| kill switch | 配置开关可关闭单飞 | 当前未实施 | 差异待确认 |
| rule_job 旁路 | 本方案 out of scope，提示若确认需收敛 | R1 已定：阶段一不纳入（仅 dispatcher 控制 API） | 与 v0.3 out of scope 一致，边界记录 |

### 8. 待确认问题

1. 与领导 v0.3 的差异项（ACK 重试移除、cooldown、join/latest-wins 阶段二、interval/turnaround vs 统一 250ms、kill switch）需要哪些确认和留痕？
2. 测试环境观察方案：观察指标、观察期、灰度范围、回滚条件与验收量化目标（`command.ack.timeout` 基线 470 次/15 天、双回执/错内容回执、延迟 p95/p99、`status=2`）。
3. 其它网关型号/设备是否存在同类行为（已验证样本仅 `CE18ADB08289`/`C14482010373`），是否需纳入观察普查。

## 方案与实施

### 最终采用

- 阶段一口径（2026-12-22）：R1/R2 同设备单飞 + 回执归属；覆盖仅 `CommandDispatcher` 控制 API 路径、同网关同设备；R3 阶段一 async FIFO（单设备 8/TTL 30s）、sync 忙拒绝 40902；R4 ACK 超时不重试、保留 publishWithRetry（风险见 D9）；R5 阶段一不加 cooldown；R6 async 只返回 accepted 保持现状；R7 逻辑并发/物理串行不设量化指标；R8 保持网关级 250ms + 测试环境观察。
- 阶段二待评估：属性 latest-wins、同语义 async join、非幂等服务的忙时拒绝；领导需求草案 v0.3（评审中，见相关文档）只是讨论基线，不等于最终定稿，差异见需求分析第 7 节与 D3/D4/D11。
- 现有 D1–D11 是阶段性讨论/实施记录，不代表最终方案已冻结；后续以最新决策为准；阶段一不做项见「阶段二/暂缓事项」。

### 方案与决策台账

#### D1 2026-12-07：先修网关还是先改边缘

- 采用：边缘同设备单飞（等 ACK/终态再发下一条）规避；网关固件修（同设备串行化、按 requestId 关联）厂商不会做，不作为待落地项。不采用：加大间隔（影响吞吐且抖动仍覆盖）、同 payload 去重（无法区分重复且可能错内容）、只调大 5s（A 回执永远不会按 A 的 id 返回）。

#### D2 2026-12-08：方案选型 A / B / 池

- 采用方案 A（边缘同设备单飞；领导 v0.3 仅为讨论基线，未采纳项见阶段二/暂缓事项）。否决 B（每网关设备状态表 + ready + 发布池 ≤8 + 令牌桶、async FIFO）：池不解决“等 ACK”，物理总线串行无吞吐收益，令牌桶还可能压回吞吐。对比见 [command-dispatch-scheme-compare](/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md)。

#### D3 2026-12-17：阶段一连发策略与网关级发布间隔

- 阶段一连发：同设备单飞；async 统一 FIFO（单设备上限 8、TTL 30s），sync 忙拒绝 `ErrDeviceBusy`（40902）；不实施 join/latest-wins（移至阶段二/暂缓事项）。阶段一已移除 `MergePolicy`、`admitJoined`、`admitResult.displaced/joinedWith`、`ErrCommandSuperseded`、API `mergePolicy` 解析与 `MergeKey/SemanticKey` 传递；旧请求带 `mergePolicy` 按 JSON 未知字段忽略，等同不合并。
- 网关级发布间隔：统一为同一网关内所有设备共用 250ms（撤回同设备 interval / 跨设备 turnaround 拆分，删除 `command-gateway-turnaround-ms` 与 `SetTurnaround`）。2026-12-22 R8 确认：保持统一 250ms + 单设备排队 8/TTL 30s；本地无设备做 20–30 条压测，改为部署测试环境观察日志/指标（ACK p50/p95/p99/max、timeout、重复/未匹配 ACK、排队等待/拒绝、`status=2`、网关 `uart_send_data` 间隔等）后再决定是否调整默认值；R7 阶段一逻辑并发/物理串行、不设量化指标。
- 阶段一同步移除 API `finishTransient` 瞬态失败优化：设备忙/队列满按普通结果缓存 10 分钟，同 requestId 重试会回放失败；恢复方案登记在 [rbEdgeServer 事实与待办](rbEdgeServer.md) T6。

#### D4 2026-12-17：移除 ACK 超时重试等待机制（保留 publishWithRetry）

- 决策与历史：移除发布成功后“等 5s ACK → retrying → 1s/3s 退避 → `retryCommandAck` 再次发布”的 ACK 超时重试等待机制；首次发布后只保留一次 5s ACK 等待窗口，超时直接 `finalFailed`（释放槽位并立即提升下一条；原 cooldown 1s 已移除）。保留 `publishWithRetry`（本地 MQTT 发布失败最多 3 次，退避 100/300ms；常量表 900ms 当前不可达）。sync/async 均不再因 ACK 超时自动重发。历史上该重试用于兜底“发布成功但回执丢失/网关无响应”；12/05–12/09 生产排查发现超时根因其实是同设备 ACK 覆盖：A 的回执被贴到 B 上，A 永远等不到，+6s 重发在 B 结束后才拿到正确回执，单飞才是修复。移除原因：1）单飞已覆盖 dispatcher 路径根因——同设备上一条未到终态前不发布下一条（`TestSingleFlightSameDeviceNoGatewayOverlap` 等覆盖）；2）重试有重复执行风险——12/16 实测网关不按 requestId 去重（顺序/150ms 重叠重发都再次处理并回 `status=0` ACK），重试发生在首次发布成功之后，对 toggle、相对控制、service 动作可能重复执行；3）代价大收益低——重试把同设备槽位占用拉到约 19s（5+1+5+3+5），pending TTL 30s 容易被拖过期，正常回执 p95 285ms、最大 714ms，5s 已宽松。保留与边界：本地发布失败仍由 `publishWithRetry` 重发；5s 内迟到 ACK 仍可正常收尾；5s 超时后 `finalFailed`，释放槽位并立即提升下一条，ACK 超时 route 立即摘除，迟到 ACK 只记日志（含 requestId），不记 Trace；真丢回执不再自动恢复（async 只落日志）。2026-12-22 R4/R5 确认：维持 ACK 超时不重试；阶段一不引入 cooldown（5s 超时立即释放，理由见需求分析 R5）；publishWithRetry 风险边界见 D9。实施状态：已实施（工作区未提交）。

#### D5 2026-12-17：requestId 幂等收敛到 API，dispatcher 移除 tombstone 与同 id 复用

- 决策、依据与边界：requestId 幂等只保留在 API `idempotencyStore`（10min 内存，payload hash、进行中合并等待、完成结果回放）；dispatcher 只按设备单飞，移除 `tombstones`/`admitDrop`/`tombstoneTTL` 及 `admitLocked` 同 requestId 在飞复用分支；`ErrCommandExpired` 保留给 pending TTL 与 ready 项槽位失效。D4 移除 ACK 重试后，dispatcher 的 requestId 分支主要是旧“ACK 重试走 Submit”遗留；API 表已覆盖进行中/完成后 10min 重复请求，dispatcher 10s tombstone 在 API 路径到不了且同 id 复用分支会把重复 Submit 再次入 ready；收敛后分层清晰：API 管 requestId 幂等，dispatcher 管设备单飞与发布调度。边界：API 幂等表是内存 10min、重启丢失；过期或绕过 API 直接 `Submit` 同 requestId 不再被 dispatcher 拦截，会被当作新命令执行；网关仍不按 requestId 去重；rule_job 旁路不变；直接调用 dispatcher 的调用方需自行保证 requestId 语义（非空 requestId 由 D6 在 Submit 校验）。2026-12-22 校正：当前 `onPublishStart` 仍以 `ErrRequestIDInFlight` 防止同一 requestId 在飞时覆盖 ACK 路由（`dispatcher.storeCommandAckRoute`）；“绕过 API 当作新命令执行”仅指路由已摘除/过期后，不再保留 tombstone/同 id 复用。状态：已实施（工作区未提交）。

#### D6 2026-12-19：requestId 非空校验下沉 Submit，下游移除空 id 分支

- 决策：API 保留 `requestId` 非空校验（400）；`Submit` 解析 payload `id` 为空时返回 `ErrMissingRequestID`（不建命令/槽位/route）；`onPublishStart`/`onPublishResult` 移除空 id 特殊分支，发布成功后统一登记 route、等 5s ACK。依据：API 是当前唯一生产 `Submit` 调用方，但 `Submit` 是导出契约（测试/未来内部调用可绕 API），空 id 会落入无法匹配 ACK 的 5s 超时，故边界 fail-fast。边界：非空重复 id 仍不在 dispatcher 拦截（D5）；保留 `UpdateVisualDeviceResponse` 等 MQTT 入站解析防御；绕过 dispatcher 的直发/rulego 旁路不变。状态：已实施（工作区未提交）。

#### D7 2026-12-19：ACK 终态即摘 route，重复/迟到 ACK 仅记 rblog 日志

- 决策：正常 ACK 与 ACK 超时收尾后 route 均立即摘除（不保留 30s 观测、不引入短 TTL `requestId→SpanContext` 映射）；重复/迟到/未匹配 ACK 只记 rblog 日志（含 requestId、device），不二次收尾、不改槽位状态、不生成 Trace。依据：正常 ACK 后原命令已释放 `ackSpanCtx`，迟到 MQTT 回执无 traceparent，要挂原 trace 需额外短期状态；按简单性优先只保留日志。状态：已实施（工作区未提交）。

#### D8 2026-12-19：移除 reinject，Submit 时准入、pending 留设备槽位（2026-12-22 名称校正）

- 决策（2026-12-22 按当前 lane 实现校正名称）：移除方案 A 的 `dispatcher.reinject`；`Submit` 时按设备准入：命令追加到设备 `deviceLane.queue`（FIFO），空闲设备由 `scheduleLaneLocked` 进入网关 `ready` 队列一次；设备忙的 async 命令进入同一 `queue`（单设备上限 8/TTL 30s），sync 拒绝 `ErrDeviceBusy`；命令终结时 `finishFlightLocked` 清 `inFlight`、清理过期并调度该设备重新入 ready（队首即下一条）。原 `deviceSlot`/`slot.current`/`deviceSlot.pending`/`finishCommandLocked`/`promoteSlotLocked` 命名随 2026-12-21 lane 重构失效；准入前置、pending 留设备、无 reinject/无重投循环的语义不变。依据：方案 A 在 `gatewayWorker` 取出命令后才做 admission，parked 命令已离开网关队列，且 release 由 tracker/定时器回调触发、worker 可能已被回收，所以必须通过 `reinject` 重新入队/重建 worker；当前实现准入前置到 `Submit`，pending 留在设备队列、提升时只入 ready 一次，`gatewayWorker` 只消费 ready，因此不需要 reinject。状态：已实施（工作区未提交）。

#### D9 2026-12-22：保留 publishWithRetry，明确结果未知重复边界

- 决策：维持 D4：ACK 超时不重试；保留 `publishWithRetry`（本地 MQTT 发布失败最多 3 次，退避 100/300ms，单次 PUBACK 等待 500ms，最坏约 1.9s）；不做 publisher 三态改造，接受“结果未知时重发可能重复”的边界，不承诺端到端 exactly-once。
- false 语义与证据：`PublicReturnMsgLocal` 返回 false 覆盖两类：1）确定未发送（消息为 nil、JSON 序列化失败等），重试安全；2）结果未知（`token.WaitTimeout(500ms)` 超时或发送后 `token.Error()!=nil`）：PUBLISH 已发出，broker 可能已接收并进入 exhook 主题改写（`exhook.OnMessagePublish` 对 `mqtt/message/return/rb` 前缀改写为网关主题并 CONTINUE），网关/设备可能已执行；publisher 超时只是本地等待超时，不会撤回已发出的消息。依据为 MQTT QoS1 语义 + 本仓代码链路（`localEmqxClient/localClient.go`、`exhook/exhook.go`），尚无现场/实测的“PUBACK 超时后重复执行”样本（证据等级：协议/代码推断，未实测）。
- 边界：若结果未知分支实际已被 broker 接收并转发，重发可能重复投递/执行（网关不按 requestId 去重，12/16 实测）；MQTT QoS1 协议层重传/重连也可能重复；边缘不保证物理只执行一次。若未来需消除该风险，需将 publisher 返回值细化为“确定未发送/已发送未确认/成功”三态，仅对确定未发送重试。状态：决策已定（实现不变，文档记录）。

#### D10 2026-12-22：R6 async 最终结果保持现状

- 决策：HTTP async 调用方（`mode=async` 或 auto 解析为 async）入队成功只返回 `accepted`；后续成功/失败/超时/过期不通过 API 回调或查询接口返回，仅通过边缘日志、trace、指标及设备状态上报观测；本次不改变 async API 契约。依据：与领导 v0.3 的“async 入队即受理、日志/指标/traceId 兜底”一致；改可见性属于外部 API 契约变更，另行评估。状态：已定。

#### D11 2026-12-22：R1 覆盖范围限定 CommandDispatcher 控制 API 路径

- 决策：R1 同设备单未终态仅覆盖 `CommandDispatcher` 控制 API 路径（`POST /api/command/service|property` → `Submit` → `gatewayWorker`）和同一网关下同一设备；rule_job 旁路、其它服务直连、直接 MQTT 发布不纳入阶段一；跨网关/运行中换网关不纳入阶段一，作为边界记录。依据：当前实现按 `gatewayWorker` 分片；该设备 `from_rulego=0`；其它入口/网关型号/设备待盘点与测试环境观察，边界显式记录避免“代码完成=问题解决”。状态：已定。

### 阶段二/暂缓事项（阶段一不做）

- **P1 合并与连发策略（阶段二）**：属性 latest-wins、同语义 async join、非幂等服务的忙时拒绝；需确认属性绝对值语义、属性/服务混合队列策略、done 终态语义与可观测性。阶段一已移除 `MergePolicy`/`admitJoined`/`ErrCommandSuperseded`/API `mergePolicy`/`MergeKey`/`SemanticKey` 及相关分支；旧 `mergePolicy` 应用场景不存在，阶段二按 R3 重新评估，不沿用原设计。
- **P2 kill switch**：领导 v0.3 的 `command-single-flight-enabled` 未实施；阶段一不做，回滚依赖二进制回退。
- **P3 Redis/设备数据剥离**：Plan B 不做，属后续演进。

## 结果与边界

### 实施现状

**当前状态机与调度器（2026-12-22，按工作区代码；未提交、未部署；代码 `visualdevice/device_lane.go` + `gateway_worker.go` + `ring_queue.go` + `dispatcher.go`）**

- 设备 lane 模型：每网关一个 `gatewayWorker`，持有 `lanes map[string]*deviceLane`、设备级 `ready ringQueue[*deviceLane]`、`totalQueued`、`lifecycle`；每个 `deviceLane` 含 `queue ringQueue[*commandEntry]`（FIFO 待发布）、`inFlight *inFlightCommand`（`phasePublishing → phaseAwaitingAck`）和 `queued`（是否已挂 ready）；命令只存在于 queue 或 inFlight 之一，同一设备同时最多一条在飞。
- 准入与连发（R3 阶段一）：`Submit` 时检查生命周期/网关总容量（256）/设备忙；设备忙时 async 追加到同一 lane FIFO（单设备上限 8、TTL 30s，超限 `ErrQueueFull` 429），sync 立即拒绝 `ErrDeviceBusy`（40902）；空闲设备入 lane 并 `scheduleLaneLocked` 进入 ready 队尾。阶段一不 join/latest-wins/不合并。
- 发布与终态（R4/R5）：worker 按 ready FIFO + 网关级 250ms 发布间隔取命令；`publishWithRetry` 最多 3 次（退避 100/300ms，仅本地发布失败）；发布成功转 `phaseAwaitingAck` 并起 5s ACK 定时器；匹配 ACK / ACK 超时 / 发布失败均走 `finishFlightLocked` 清 `inFlight`、摘 route、清理过期并 `scheduleLaneLocked` 让该设备重新进 ready 队尾；无 ACK 重试、无 cooldown；worker 空闲 10min 回收（`tryRetire` 清空 lane/ready）。
- **控制链路共享同一个 dispatcher 实例（2026-12-21）**：同一条控制命令的下行链路与上行 ACK 链路，通过构造参数共享同一个 `CommandDispatcher` 实例；回执路由表挂在这个实例上（`dispatcher.ackRoutes`），不是包里只有一份全局表。进程启动时只创建一个 dispatcher：
  - 下行控制侧：`startWebServer(commandDispatcher)` → `api.NewCommandHandler(commandDispatcher)`（`Service`/`Property` 同属一个 handler，共用该 dispatcher）；`gatewayWorker` 通过 `w.dispatcher` 登记/摘除路由。
  - 上行回执侧：`exhook.StartExhookServer(commandDispatcher)` → `ExhookServer.commandDispatcher` → `worker.UpdateVisualDevice.Dispatcher` → `visualdevice.UpdateVisualDeviceResponse(dispatcher, ...)` → `dispatcher.resolveCommandAck(...)`。
  - 多个 `CommandDispatcher` 实例（如测试）路由表互相隔离；响应主题缺少 dispatcher 时 `UpdateVisualDevice` 返回明确错误。
- 口径备注：当前 `lanes` 挂在 `gatewayWorker` 内按网关分片（旧 D5 的全局 map 方案已废弃/移出台账）；R1 范围限定同网关同设备/仅 dispatcher 控制 API，跨网关不纳入阶段一。以代码为准。

### 边界与遗留

| 边界 | 状态 | 说明 |
|---|---|---|
| 同设备并发（原始不同 request 覆盖） | ✅ 代码/测试层面已处理 | dispatcher 路径同设备单飞（A 终态前不发 B），4 个流程测试覆盖；生产未验证；旁路/超时残留见下行 |
| 跨设备并发 | ✅ 已覆盖（逻辑并发） | 不同设备不互等 ACK，按网关 ready 顺序参与发布；物理总线仍串行；R7 阶段一不设量化指标，测试环境观察 |
| 0ms 合帧 | ✅ 已覆盖 | 单飞消除并发窗口；A 帧不会再被 B 顶掉 |
| 设备运行中换网关 | 🟡 不纳入阶段一覆盖 | R1 范围限定同网关同设备（仅 dispatcher 控制 API）；跨网关/运行中换网关作为边界记录，当前代码按 gatewayWorker 分片 |
| rule_job/其它服务/直连 MQTT 旁路 | ❌ 不纳入阶段一覆盖 | R1/D11：阶段一仅覆盖 `CommandDispatcher` 控制 API 路径；直接 `PublicReturnMsgLocal` 不经过单飞，仍可能顶 pending。该设备 `from_rulego=0`，其它入口/设备待盘点确认 |
| 非幂等重试 | 🟡 部分 | D4 已移除 ACK 超时重试；网关仍不按 requestId 去重，API 同 requestId 10min 回放不重新下发；换新 requestId 重试非幂等命令仍有风险 |
| publishWithRetry 结果未知重发 | 🟡 已接受边界 | D9：false 含 PUBACK 500ms 超时/发送后出错等结果未知，broker 可能已接收并经 exhook 转发，重发可能重复投递/执行（协议/代码推断，未实测）；保留最多 3 次重试 |
| async 最终失败 | 🟡 已定边界（保持现状） | R6/D10：调用方只拿到 accepted；最终失败仅日志/trace/指标/设备状态上报观测，不改 API 契约 |
| async 幂等缓存 | 🟡 已定边界 | 同 requestId 的 async 重试回放 accepted，不重新下发（API 10min 内存幂等，D5） |
| 最终失败后的迟到 ACK | 🟡 已接受边界/观察项 | D5 后 dispatcher 不再保留 tombstone/同 id 复用，仅保留在飞 route 冲突保护 `ErrRequestIDInFlight`；正常 ACK / ACK 超时收尾后 route 均立即摘除；重复/迟到/未匹配回执只记 rblog 日志（含 requestId）、不二次收尾/不改状态/不记 Trace：超时终态已摘 route/释放 ackSpanCtx，MQTT 回执无 traceparent，要挂原 trace 需短 TTL `requestId→SpanContext` 映射；网关若把迟到响应贴到新 requestId，边缘无法区分。R5 已定阶段一不加 cooldown，该风险作为已接受边界/观察项 |
| sync API 等待超时 | ✅ 已定语义 | `timeoutMs` 默认 3s/最大 10s，可能早于 5s ACK 超时；API timeout 不代表命令终态、不能据此释放设备（R1/R5） |
| kill switch | ❌ 阶段一不做（P2） | 领导 v0.3 有 `command-single-flight-enabled`；当前未实施，回滚依赖二进制回退 |
| mergePolicy / 合并优化 | ⏸ 阶段二/暂缓（P1） | 阶段一已移除 join/latest-wins、API `mergePolicy` 解析、`MergeKey/SemanticKey`；阶段二按 R3 重新评估，需确认属性绝对值语义等 |
| 多网关/重启 | 🟡 跨网关不纳入/重启未验证 | 跨网关不纳入阶段一覆盖；worker 按网关隔离；设备 lane/回执路由表均为内存状态，边缘重启会丢内存状态 |
| 生产验证 | ❌ 未做 | 未部署、无灰度、无修复后对比；R8 改为测试环境部署观察（ACK 耗时、timeout、重复/未匹配 ACK、排队拒绝、`status=2`）后再定是否调整 250ms/容量 |

## 相关资产

### 相关文档

- 网关能力与实测记录：[网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](网关设备-CE18ADB08289.md)；方案 A/B 对比：[command-dispatch-scheme-compare](/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md)；领导需求草案：[command-single-flight-改造方案.md](</mnt/d/duan工作/xwechat_files/wxid_t9fjrebjsdkq22_bd8c/msg/file/2026-12/command-single-flight-改造方案.md>)（v0.3 评审中，2026-12-08；原路径 `D:\duan工作\xwechat_files\wxid_t9fjrebjsdkq22_bd8c\msg\file\2026-12\command-single-flight-改造方案.md`）；测试工具：[gw-mqtt-test](../assets/gw-mqtt-test/README.md)、[gw-ack-race](../assets/gw-ack-race/README.md)

### 相关会话

- 12-07：上午 `ses_db1f7489affer5zCKM2PKmISlU`（rulego 慢链路分析）；下午 `ses_db0c6cbb1ffeVDNVG6jv7ta56Z`（网关日志定案 ACK 覆盖、gw-ack-race）；S0 `ses_db05afeecffeqqtXqqSrr9l6PC`（根因/复现）
- 12-08~10：S1 `ses_dacdb203bffeVEhLvg6n4atpK3`（v1/v2 单飞实现）、S2 `ses_dac45e112fferRzahA0R9d9Zyv`（代码审核、A/B 对比）、S3 `ses_da73aa969ffeC0FECHdVrMsCaP`（A 定稿/第一步）、S4 `ses_da6a224fdffeB2lxkqkD900Iwq`（模拟/真实网关性能）、S5 `ses_da659384fffeJ71E10MLjqkdxq`（生产日志/R1–R4）、12-10 `ses_da261235bffe7DhjlIiVULFWcX`（重写需求文档）
- 12-15：`ses_d86c0b7a5ffeDOerNgupfFeEIk`（本地模拟测试；ACK traceId 记录与文档合并）
- 12-16：S6 `ses_d836b2104ffe3U5bmYaNt6UHNC`（同 requestId 重复实测、状态机重构）；`ses_d82991ec0ffeMsUHrdizkM0Ja3`（暂存区关系）；`ses_d81de6017ffeg7NO7Fs2rKCWcK`（实测入证据链、设备状态归属讨论（旧 D5 已移除））
- 12-17：上午 `ses_d7e7d6659ffeahtYtnPSIFzVW3`（阶段一收口）；下午 `ses_d7d55fd9bffe232bH1CLIW24MZ`（reinject 简化、pending 归 dispatcher）；`ses_d7cf7c61affeJ5fI74vTMmkN5S`（重命名、tombstone/幂等/重试讨论、ACK 重试移除/幂等收敛决策（现 D4/D5）、发布失败重试评估）
- 12-18：`ses_d78b69f4dffeMCkk94c7tFLpFn`（gatewayWorker ready 队列、结构重构）；`ses_d777e3d65ffe7pmvR12kJ2tIoQ`（边缘 ACK 覆盖与代码结构梳理）；`ses_d77a8f59affe1IG8mB5jTfEHeQ`（Refactoring pain points analysis，无回复）；`ses_d775e935dffejPR3XOSzw6L2JR`（进度与结构复盘）
- 12-19：`ses_d73d24d40ffeKna43SEPjEkPjG`（四角色链路/request route 文档化、cooldown 讨论与移除、重复 ACK 仅记 rblog 日志口径、requestId 非空校验（现 D6）、ACK 终态即摘 route（现 D7）、移除 reinject（现 D8））；`ses_d72f874beffeumPu4ejW1Tgal5`（ACK 覆盖拆分方案）；`ses_d72cf874affe5oxm8KB2g6Ow6S`（审核 visualdevice 调度器重构 B）；`ses_d72cf874dffeVEn01lz8Uc1q4e`（审核 visualdevice 调度器重构 A）；`ses_d72d12da4ffeEzP4tk00EgmCRA`（gatewayWorker 独立锁重构审核）；`ses_d7281a7ccffeV5R5lmMC0FPcMG`（rbEdge Git 未暂存修改审查）；`ses_d72305fcdffel5a2t2rcO7QQfb`（Review rbEdgeServer staged diff）；`ses_d72305fc9ffeK7i4ZiqwD307p0`（Review rbEdgeServer staged diff）；`ses_d725227d9ffejTnXZbtcEjxt5V`（enqueuedAt 与 pendingAt 赋值逻辑）
- 12-21：`ses_d697dd07fffeVk84ntjBIxR1jx`（ACK 超时状态机；单一状态机调整）
- 12-22：`ses_d649ebacfffeVPJUJ6h7p704AC`（回归需求重新分析：重写「需求分析」并落盘 R1/R2、R3 阶段一 FIFO、R4 ACK 超时不重试/保留 publishWithRetry 风险边界 D9、R5 阶段一不加 cooldown、R6 保持现状 D10、R7 逻辑并发不设量化指标、R8 保持统一 250ms + 测试环境观察；R1 覆盖范围限定 CommandDispatcher 控制 API 路径 D11；方案台账移除废弃项、阶段二/暂缓事项后移并重编号为 D1–D11，实施现状按 deviceLane/ringQueue 校正）；`ses_d64cdf9f3ffeFJ4tU87dlSXXat`（ACK 覆盖提交合理性分析与改进思路）；`ses_d64b9d7d0ffeMmk9o6eKNf7hxv`（z_rb/visualdevice 修改、v1.1.2 发版）；`ses_d64b8f9c6ffe30Hl0B07duetf8`（审核 visualdevice 暂存区 A）；`ses_d64b8f9c0ffe8YYd0VHc8mjWZr`（审核 visualdevice 暂存区 B）；`ses_d64b7826affeDYXmiCeWEPeXhm`（4/s 网关承载测试，暂不实测）；`ses_d63b00a50ffeI3WReF1PvH1WB4`（同设备 ACK 覆盖分析、调度器细节）

### 相关证据

- 代码：`dev` `63de643`（单飞实现）、`ae5ec53`（注释无法执行的测试）；网关日志：`log0.txt`、`log1.txt`、`log2.txt`、`log0 (1).txt`；EMQX trace：`gw_ce18.trace`、`ack_ce18.trace`；网关设备能力与测试：`网关设备-CE18ADB08289.md`；QoS 关联：本文 T4。
