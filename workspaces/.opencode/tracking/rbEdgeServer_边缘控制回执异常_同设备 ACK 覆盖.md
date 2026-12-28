---
title: rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖
type: task
topic: edge-ack-overwrite
status: 进行中
date: 2026-12-07
updated: 2026-12-28
repo: rbEdgeServer
related_repos: [Deployment]
summary: 网关同设备单 pending 覆盖（回执按最近收包打标签）导致 A 无回执/B 双回执；网关自身重发另致重复回执/重复执行；边缘同设备单飞规避方案的需求、证据与实施现状
template: feature-v1
tags: [ack, gateway, single-flight]
---

# rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖

> 需求文档：记录同设备 ACK 覆盖问题的需求、目标/验收、方案决策、证据链、实施现状与边界。
> 主台账摘要与指针见 [rbEdgeServer 事实与待办](rbEdgeServer.md) T3。
> 本文不记录 MQTT/云平台凭据、密码或密钥。

## 需求分析

> 2026-12-22 重写：只写问题、证据、约束、需求与验收；方案/实现细节（单飞、状态机、D1、D3–D11 等）见下文「方案与实施」。
> 标记：`[事实]` 有日志/实测证据；`[推论]` 由事实推出；`[已定]` 已讨论拍板；`[待定]` 尚未决策。
> 当前生产证据主要来自网关 `CE18ADB08289` 与设备 `C14482010373`；其它型号/设备的覆盖范围待确认。

### 0. 一页摘要

- **问题（不含方案词）**：同一设备连续下发控制命令时，网关同一子设备只有一个 pending 槽且按最近收包打回执标签，导致前一条无回执超时、后一条收到两次回执（甚至错内容回执）。
- **核心约束**：网关固件不修改、不按 requestId 去重；不同设备可并发排队但物理通道串行；网关回执存在长尾；网关自身另存在约 10% 的 `re set coil` 重发（边缘无法消除）。
- **核心语义口径**：
  - **在飞（未终态）**：命令已下发且未收到匹配回执、未到回执超时、未发布失败；调用方 HTTP 等待超时不算命令终态。
  - **ACK `status=0`**：仅表示网关收到/处理，不保证设备物理执行成功。
  - **ACK 超时**：结果未知（可能已执行但回执丢失/迟到），不是“未执行/失败”；不自动重发。
  - **重复回执两分法**：**覆盖型**（A 超时伴随 B 双回执，本次须消除）vs **基线型**（网关自身重发与外溢型，属网关侧已接受边界，单独计量）。
  - **async `accepted`**：仅表示边缘已受理入队，不承诺最终执行成功（最终结果仅走日志/trace/指标/设备状态上报）。
- **目标**：控制 API 下行路径保证同设备单未终态（R1）与回执归属正确（R2），落定阶段一连发/重试/释放口径（R3–R6），且不阻塞同网关跨设备逻辑并发（R7–R8）。
- **本次必做与停手线（阻断项，做到即收口）**：R1/R2 消除覆盖型错配且重复/迟到回执不破状态；R3 阶段一 async FIFO 排队 + sync 忙拒绝；R4 移除 ACK 超时重试（保留本地发布失败重试并明确边界）；R5 超时即释放不加 cooldown；R7 跨设备逻辑并发；与领导 v0.3 差异同步确认 + 测试环境观察达标后即收口。
- **明确不做**：改网关固件；覆盖 rule_job/其它服务/直连 MQTT 旁路及设备运行中换网关；阶段二策略（属性 latest-wins / 同语义 async join / 非幂等服务忙拒）；cooldown；kill switch；改 async API 契约；消除网关自身重发与外溢型；publisher 三态改造；既有关联缺陷 F1（rblogserver HTTP 方法/状态码映射）。
- **可做可不做（默认只登记停放区，不拦收口）**：F6 懒清理改定时器、未匹配 ACK 增强可观测性（已收口仅 WARN）、API 幂等表命中日志、12-23 本地试跑遗留 68 条 POST-only `accepted` trace 成因排查。
- **验收指标**：覆盖型与错内容回执清零；基线型重复回执单独计量；测试环境观察期 `command.ack.failed`（`ack_timeout`）、延迟 p95/p99、排队拒绝率、`status=2` 无异常退化（具体观察期与量化阈值待与业务确认）。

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

- 网关对同一子设备只有一个 pending 回执关联槽；回执 requestId 按「处理回帧时该设备最近收到的命令」打标签。同设备重叠时，第一条的回帧若晚于第二条收包才被处理，就贴到第二条（2026-12-23 网关日志复核 20/20；若先处理完第一条回帧再处理第二条收包则仍标回第一条，属处理顺序竞态，上午 3 组「不一致」样本即此）。
- 不同设备按响应帧中的设备地址路由正常（12/07 五台设备各一次回执均正确）。
- 网关不按 requestId 去重：12/16 实测顺序重发和 150ms 重叠重发均返回两次 `status=0` 回执；2026-12-23 网关日志复核确认每次重发帧都被设备执行并回帧（48/48 重发帧有回帧）。
- 网关自身重发：设备已回帧、第一条回执已发出后 1–13ms，网关仍可能判定 `set coil not return, re set coil` 并重发同一帧（2026-12-23 网关日志复核 42/430 写线圈命令=9.8%，最多连锁 3 次；与慢响应、成对下发无关）；每次重发 = 设备再执行一次 + 网关再发一条回执（同 id 或贴给下一条，见「复核补充」）。
- 复现窗口：文档模拟取 300ms 间隔 + 网关响应 320–383ms 时复现“A 无回执/重试、B 双回执”；500/1000ms 间隔下模拟未复现。该模拟只说明固定延迟小于间隔时不会重叠，不代表真实回执存在 500ms 上限。
- 实际回执耗时存在长尾：
  - 生产正常回执 p50 188ms、p95 285ms、最大 714ms；
  - 12-09 走 edge API 单设备 5 条：230/272/191/384/275ms（平均约 270ms）；
  - 12-09 直连网关测试：卫生间设备 346/422/270/246ms（平均约 321ms），另一台色温灯 601/1861/707/458ms（中位约 654ms，存在 1.861s 长尾）。
- 网关可并发接收不同设备命令并排队，但物理侧为单 UART + 单 Mesh 信道串行，物理帧约 125ms/帧；历史峰值约 6.8 条/s 打满 256 队列。
- 12/07 网关日志显示物理帧间隔约 125ms；12/09 跨设备两条命令总墙钟约 748–770ms，均 completed。
- 12-23 网关日志复核（`C14482010373`，430 条写线圈命令）：发帧→回帧 p50 187 / p90 236 / p99 338 / max 427ms；收包→发帧（UART 排队）p50 1 / p90 89 / max 162ms；收包→回执发布 p50 201 / p90 297 / max 539ms；网关按 `qos=0` 收命令。

#### 2.2 证据缺口

`[待定]`

- 现网证据主要来自 `CE18ADB08289` 和 `C14482010373`；其它网关型号/固件/设备是否存在同样行为尚未普查。
- 除控制 API 外的下行入口（rule_job、其它服务、直接 MQTT 发布）尚未盘点，是否也受同设备覆盖影响未知。
- 网关在设备离线、丢弃命令或响应超过 5s 时，pending 槽和迟到响应的行为未实测（12-23 窗口内 478/478 写线圈帧均有回帧，无丢响应样本）。
- 网关对同设备多条命令不等待前一条回帧就发下一条帧（12-23 日志：重叠时 B 帧在 A 回帧到达前 3–205ms 已发出）；设备离线、丢响应等其它情形仍未确认。
- 发布间隔 250/300ms 的容量与长尾影响未在本地压测；本地设备数量不足，改为测试环境部署后观察日志/指标。

### 3. 机制与约束

`[事实]`

- 网关回执帧包含设备地址和结果，没有命令 id；回执中的 requestId 由网关按当前 pending 关系附加。
- 网关同一子设备只有一个 pending；不同设备可并发接收/排队，物理通道串行；固件不会修复。
- 边缘发布间隔只控制发送节奏，不等于等待回执；网关回执耗时存在长尾。
- ACK `status=0` 只表示网关收到/处理，不保证设备物理执行成功；真实状态取决于设备侧后续行为，属性上报可能是周期、变化/事件触发或只写不报，与 ACK 不是一一对应关系（`LastDataMap` 是服务端可见状态）。

`[推论]`

在固件不变的前提下，只要同一物理设备同时存在两条“已下发且结果未明确”的命令，其响应窗口就可能重叠，边缘无法可靠区分哪条响应属于哪条请求。要消除回执错配，所有下发入口都必须保证：**同一设备任意两条命令的网关回执窗口不重叠**（或对网关严格顺序/超时行为有可靠保证并据此建立可证明的关联规则）。

上述约束只决定“不能同时有两条未终态命令”，不决定后续命令如何处理。额外命令是排队、合并、拒绝还是等待，属于业务策略需求，需单独定义。

另：网关固件自身会在回帧后重发（约 10%），单飞不消除该重复执行/重复回执；其重发帧的回帧若落进下一条命令的窗口会被贴给下一条（外溢型）。属网关侧已接受边界（见 R2、复核补充）。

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
  - 覆盖范围：仅 `CommandDispatcher` 控制 API 路径（`POST /api/command/service|property` → `Submit` → `commandScheduler`）；rule_job 旁路、其它服务直连、直接 MQTT 发布不纳入阶段一范围，作为已知边界记录。
  - 同一网关下同一设备，任意时刻最多一条命令处于“已下发且结果未明确”状态；覆盖范围内所有下发入口均遵守，不得再出现同设备命令回执窗口重叠导致的错配。
  - “在飞”从命令成功下发持续到明确终态；调用方 HTTP 等待超时不算命令终态。
  - 跨网关/设备运行中换网关不纳入阶段一覆盖范围（阶段一仅验证同网关同设备；当前调度核心为单 `commandScheduler` 单锁统一管理所有网关），作为边界记录；其它网关型号/设备只要走 dispatcher 路径逻辑上适用，但已验证样本仅 `CE18ADB08289`/`C14482010373`，测试环境继续观察。

- **R2 回执归属正确** `[已定]`
  - 每条命令的结果只能归属于其原 requestId 和原命令内容；不得把 A 的结果记到 B；
  - 重复、迟到、无法匹配的回执不得改变其它命令状态或二次收尾。
  - 边界（2026-12-23 网关日志复核）：网关自身重发帧或迟到回帧若在下一条命令收包后被处理，会贴到下一条 requestId（外溢型）；边缘按 id 匹配无法识别，属网关侧已接受边界/观察项，不在 R2 可保证范围内。

- **R3 同设备连发语义** `[已定，阶段一]`
  - 阶段一：同一设备已有未终态命令时，async 命令全部按 FIFO 排队（单设备上限 8、TTL 30s）；sync 命令立即拒绝 `ErrDeviceBusy`（40902），不排队。
  - 属性最新值覆盖（latest-wins）、相同语义命令合并（join）、非幂等服务的忙时拒绝策略均放**阶段二**，阶段一不实施。
  - 阶段二兼容性：当前同设备单飞、`deviceState` 队列和准入逻辑可增量扩展；阶段二需调整 `CommandMeta`、队列变更/TTL 清理、join 结果语义、可观测性和策略测试，不需推翻单飞核心。

- **R4 重试与幂等边界** `[已定]`
  - ACK 超时后不自动重试（不恢复同 requestId 的 ACK 超时重试）。
  - 保留 `publishWithRetry`：本地 MQTT 发布失败最多 3 次（退避 100/300ms，单次 PUBACK 等待 500ms，最坏约 1.9s）。
  - 明确边界：`PublicReturnMsgLocal` 返回 false 包含两类：
    1. 确定未发送（nil 消息、JSON 序列化失败等），重试安全；
    2. 结果未知（`WaitTimeout(500ms)` 超时或发送后 `token.Error()!=nil`）：PUBLISH 已发出，broker 可能已接收并经 exhook 改写主题转发，网关/设备可能已执行；publisher 超时只是本地等待超时，不会撤回已发出的消息。
  - 依据为 MQTT QoS1 语义 + 本仓代码链路判断；本地已有实测（EX-02 pause 3 次、EX-01 stop 恢复后补发 sync×2/async 各×3），尚无现场样本。
  - 接受结果未知时重发可能重复投递/执行的风险（网关不按 requestId 去重）；MQTT QoS1 协议层重传/重连也可能重复；边缘不保证物理只执行一次，不承诺端到端 exactly-once。
  - 未来如需消除该风险，需将 publisher 返回值细化为“确定未发送/已发送未确认/成功”三态，仅对确定未发送重试。
  - API 幂等表继续按 requestId 在 10min 内等待/回放外部重复请求，不进入 dispatcher。

- **R5 ACK 超时后的设备释放/冷却** `[已定，阶段一不引入 cooldown]`
  - ACK 超时意味着结果未知（可能未到网关、已执行但 ACK 丢失/迟到、网关/设备失败或仍在处理），不能当“未执行/失败”。
  - 决策：5s ACK 超时即终态，立即释放设备槽位并提升下一条同设备命令；阶段一不引入 cooldown/隔离状态。
  - 原因：1）5s 已远大于正常回执耗时（p95 285ms、最大 714ms、直连实测最长 1.861s），超时本身已是低频异常；2）1s cooldown 只覆盖 5~6s 迟到响应的子集，超过 6s 或设备离线长期残留仍防不住，不能根治；3）cooldown 会给设备状态机增加“冷却中/截止时间”状态，并带来冷却期新命令策略、定时器/网关状态清理/Close、测试与可观测性等复杂度，收益与复杂度不匹配；4）超时后同 id 重试已由 R4 否决。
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

`[待定，生产观察期、灰度范围、回滚条件与量化阈值需与业务确认]`

| 需求 | 级别（阻断/非阻断） | 指标 / 现象 | 验证方式 |
|---|---|---|---|
| R1 | 阻断 | 仅控制 API 路径、同网关同设备任意时刻最多 1 条未终态命令；调用方 HTTP 超时不释放设备槽位；旁路入口与运行中换网关作为明确边界说明 | 单测 / 本地 Mock（RT-01~05、EX-08）+ 测试环境日志/trace 观察 |
| R2 | 阻断 | 覆盖型（A 超时伴随的 B 双回执）与错内容回执清零；重复/迟到/未匹配回执不破坏状态或二次收尾；网关重发型重复回执（约 10%）与外溢型用「未匹配到网关控制回执」WARN 单独计量，不作为修复失败 | 单测 / 本地 Mock（RT-06、EX-05~07）+ 测试环境观察 |
| R3 | 阻断 | 同设备已有未终态命令时，async 按 FIFO 排队、sync 立即忙拒绝（40902）；阶段一不做 join/latest-wins | 单测 / 本地 Mock（RT-04~05、EX-09） |
| R4 | 阻断 | ACK 超时不自动重发；保留本地 MQTT 发布失败重试并明确结果未知重复边界；重试期间收到匹配 ACK 即中止重试并按成功收口；ACK 收尾后不得再次发布同一命令（I9） | 单测 / 本地 Mock（RT-07、EX-01~03、`TestGatewaySchedulerPublish_StopsRetryWhenAckResolved`）+ MBT ★ 回归用例 |
| R5 | 阻断 | 5s ACK 超时即终态并立即释放设备槽位、提升下一条；阶段一不加 cooldown | 单测 / 本地 Mock（EX-03~04、EX-08） |
| R6 | 非阻断（保持现状） | async 入队成功返回 `accepted`，不改 API 契约；最终结果可经日志/trace/指标与设备状态上报观测 | E2E Trace（26/26）+ 单测 |
| R7 | 阻断 | 设备 A 在飞等 ACK 时不阻塞同网关设备 B 参与发布（逻辑并发、物理串行） | 单测 + 测试环境观察 |
| R8 | 非阻断（观察调参） | 保持统一网关级发布间隔与容量；测试环境观察期内 `command.ack.failed`（`command.error_reason=ack_timeout`，原 `command.ack.timeout`，基线：15 天 470 次、其中单设备 355 次）、覆盖型/基线型重复回执、排队拒绝率、命令延迟 p95/p99、`status=2` 达到目标后再评估是否调参 | 本地设备不足，通过测试环境部署后观察日志/指标完成 |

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
2. 测试环境观察方案：观察指标、观察期、灰度范围、回滚条件与验收量化目标（`command.ack.failed`/`ack_timeout` 基线 470 次/15 天、双回执/错内容回执、延迟 p95/p99、`status=2`）。
3. 其它网关型号/设备是否存在同类行为（已验证样本仅 `CE18ADB08289`/`C14482010373`），是否需纳入观察普查。
4. 验收指标拆分口径（覆盖型 vs 基线型重复回执）与基线型计量方式（未匹配 WARN 计数）。
5. 网关重发型重复执行/重复回执与外溢型归属是否接受为边界（网关固件不修）。
6. 幂等表是否需要观测（命中路径无日志）；本地复核未完成项：trace 轮 11:21 试跑留下的 68 条 POST-only accepted trace 成因未查（分析中止）。

## 方案与实施

### 最终采用

- 阶段一口径（2026-12-22）：R1/R2 同设备单飞 + 回执归属；覆盖仅 `CommandDispatcher` 控制 API 路径、同网关同设备；R3 阶段一 async FIFO（单设备 8/TTL 30s）、sync 忙拒绝 40902；R4 ACK 超时不重试、保留 publishWithRetry（风险见 D9）；R5 阶段一不加 cooldown；R6 async 只返回 accepted 保持现状；R7 逻辑并发/物理串行不设量化指标；R8 保持网关级 250ms + 测试环境观察。
- 阶段二待评估：属性 latest-wins、同语义 async join、非幂等服务的忙时拒绝；领导需求草案 v0.3（评审中，见相关文档）只是讨论基线，不等于最终定稿，差异见需求分析第 7 节与 D3/D4/D11。
- 现有 D1、D3–D11 是阶段性讨论/实施记录，不代表最终方案已冻结；后续以最新决策为准；阶段一不做项见「阶段二/暂缓事项」。

### 方案与决策台账

#### D1 2026-12-07：先修网关还是先改边缘

- 采用：边缘同设备单飞（等 ACK/终态再发下一条）规避；网关固件修（同设备串行化、按 requestId 关联）厂商不会做，不作为待落地项。不采用：加大间隔（影响吞吐且抖动仍覆盖）、同 payload 去重（无法区分重复且可能错内容）、只调大 5s（A 回执永远不会按 A 的 id 返回）。

#### D3 2026-12-17：阶段一连发策略与网关级发布间隔

- 阶段一连发：同设备单飞；async 统一 FIFO（单设备上限 8、TTL 30s），sync 忙拒绝 `ErrDeviceBusy`（40902）；不实施 join/latest-wins（移至阶段二/暂缓事项）。阶段一已移除 `MergePolicy`、`admitJoined`、`admitResult.displaced/joinedWith`、`ErrCommandSuperseded`、API `mergePolicy` 解析与 `MergeKey/SemanticKey` 传递；旧请求带 `mergePolicy` 按 JSON 未知字段忽略，等同不合并。
- 网关级发布间隔：统一为同一网关内所有设备共用 250ms（撤回同设备 interval / 跨设备 turnaround 拆分，删除 `command-gateway-turnaround-ms` 与 `SetTurnaround`）。2026-12-22 R8 确认：保持统一 250ms + 单设备排队 8/TTL 30s；本地无设备做 20–30 条压测，改为部署测试环境观察日志/指标（ACK p50/p95/p99/max、timeout、重复/未匹配 ACK、排队等待/拒绝、`status=2`、网关 `uart_send_data` 间隔等）后再决定是否调整默认值；R7 阶段一逻辑并发/物理串行、不设量化指标。
- 瞬态失败不缓存（2026-12-23 更正，原→现）：阶段一曾移除 API 瞬态优化（设备忙/队列满按普通结果缓存 10 分钟，同 requestId 重试回放失败）；当前代码已恢复为瞬态不缓存（`isTransientCommandResult`：40902/42900 不缓存、同 id 重试可重新执行，回归用例 `TestCommandTransientRejectionNotCached`，E2E EX-09 已验证；至迟 2026-12-22 单飞提交 `dfaced2` 已存在）。

#### D4 2026-12-17：移除 ACK 超时重试等待机制（保留 publishWithRetry）

- 决策与历史：移除发布成功后“等 5s ACK → retrying → 1s/3s 退避 → `retryCommandAck` 再次发布”的 ACK 超时重试等待机制；首次发布后只保留一次 5s ACK 等待窗口，超时直接 `finalFailed`（释放槽位并立即提升下一条；原 cooldown 1s 已移除）。保留 `publishWithRetry`（本地 MQTT 发布失败最多 3 次，退避 100/300ms；常量表 900ms 当前不可达）。sync/async 均不再因 ACK 超时自动重发。历史上该重试用于兜底“发布成功但回执丢失/网关无响应”；12/05–12/09 生产排查发现超时根因其实是同设备 ACK 覆盖：A 的回执被贴到 B 上，A 永远等不到，+6s 重发在 B 结束后才拿到正确回执，单飞才是修复。移除原因：1）单飞已覆盖 dispatcher 路径根因——同设备上一条未到终态前不发布下一条（`TestSingleFlightSameDeviceNoGatewayOverlap` 等覆盖）；2）重试有重复执行风险——12/16 实测网关不按 requestId 去重（顺序/150ms 重叠重发都再次处理并回 `status=0` ACK），重试发生在首次发布成功之后，对 toggle、相对控制、service 动作可能重复执行；3）代价大收益低——重试把同设备槽位占用拉到约 19s（5+1+5+3+5），pending TTL 30s 容易被拖过期，正常回执 p95 285ms、最大 714ms，5s 已宽松。保留与边界：本地发布失败仍由 `publishWithRetry` 重发；5s 内迟到 ACK 仍可正常收尾；5s 超时后 `finalFailed`，释放槽位并立即提升下一条，ACK 超时在飞索引立即摘除，迟到 ACK 只记日志（含 requestId），不记 Trace；真丢回执不再自动恢复（async 只落日志）。2026-12-22 R4/R5 确认：维持 ACK 超时不重试；阶段一不引入 cooldown（5s 超时立即释放，理由见需求分析 R5）；publishWithRetry 风险边界见 D9。实施状态：已实施（工作区未提交）。

#### D5 2026-12-17：requestId 幂等收敛到 API，dispatcher 移除 tombstone 与同 id 复用

- 决策、依据与边界：requestId 幂等只保留在 API `idempotencyStore`（10min 内存，payload hash、进行中合并等待、完成结果回放）；dispatcher 只按设备单飞，移除 `tombstones`/`admitDrop`/`tombstoneTTL` 及 `admitLocked` 同 requestId 在飞复用分支；`ErrCommandExpired` 保留给 pending TTL 与 ready 项槽位失效。D4 移除 ACK 重试后，dispatcher 的 requestId 分支主要是旧“ACK 重试走 Submit”遗留；API 表已覆盖进行中/完成后 10min 重复请求，dispatcher 10s tombstone 在 API 路径到不了且同 id 复用分支会把重复 Submit 再次入 ready；收敛后分层清晰：API 管 requestId 幂等，dispatcher 管设备单飞与发布调度。边界：API 幂等表是内存 10min、重启丢失；过期或绕过 API 直接 `Submit` 同 requestId 不再被 dispatcher 拦截，会被当作新命令执行；网关仍不按 requestId 去重；rule_job 旁路不变；直接调用 dispatcher 的调用方需自行保证 requestId 语义（非空 requestId 由 D6 在 Submit 校验）。2026-12-22 校正（2026-12-28 术语同步）：当前 `registerInFlight` 登记 `inFlightByID` 时仍以 `ErrRequestIDInFlight` 防止同一 requestId 在飞时覆盖在飞索引；“绕过 API 当作新命令执行”仅指在飞索引已摘除/过期后，不再保留 tombstone/同 id 复用。2026-12-23 复核：API 幂等命中路径无日志（`api/command.go` 无 rblog/logevent 调用），生产无证据表明合并/回放/冲突分支触发过（唯一生产调用方规则链每次新 requestId；同 id 重复均为边缘 ACK 超时重试，不经 API）；timeout 结果也缓存 10 分钟（同 id 重试回放 timeout，须换新 id 重新执行）；行为仅本地用例验证（EX-10、TR-06、`TestCommandIdempotency`）。状态：已实施（工作区未提交）。

#### D6 2026-12-19：requestId 非空校验下沉 Submit，下游移除空 id 分支

- 决策：API 保留 `requestId` 非空校验（400）；`Submit` 解析 payload `id` 为空时返回 `ErrMissingRequestID`（不建命令/设备状态/在飞索引）；`registerInFlight`/`onPublishResult` 移除空 id 特殊分支，发布前统一登记 `inFlightByID`、发布成功后等 5s ACK。依据：API 是当前唯一生产 `Submit` 调用方，但 `Submit` 是导出契约（测试/未来内部调用可绕 API），空 id 会落入无法匹配 ACK 的 5s 超时，故边界 fail-fast。边界：非空重复 id 仍不在 dispatcher 拦截（D5）；保留 `UpdateVisualDeviceResponse` 等 MQTT 入站解析防御；绕过 dispatcher 的直发/rulego 旁路不变。状态：已实施（工作区未提交）。

#### D7 2026-12-19：ACK 终态即摘在飞索引，重复/迟到 ACK 仅记 rblog 日志

- 决策：正常 ACK 与 ACK 超时收尾后 `inFlightByID` 均立即摘除（不保留 30s 观测、不引入短 TTL `requestId→SpanContext` 映射）；重复/迟到/未匹配 ACK 只记 rblog 日志（含 requestId、device），不二次收尾、不改槽位状态、不生成 Trace。依据：正常 ACK 后原命令已释放 `ackSpanCtx`，迟到 MQTT 回执无 traceparent，要挂原 trace 需额外短期状态；按简单性优先只保留日志。2026-12-23 复核：未匹配 ACK 每次打印一条 WARN（含 device/requestId/status/msg/reason/raw），无 span、无 logevent、不改状态；rblogserver 的 `rb_trace` 无 requestId 列（导出器仅映射 `device.id`/`http.request.method`/`http.route`/`http.response.status_code` 四个属性键），`c_log` 无 trace_id 列且 `/query/log` 不能按 message 检索——从 requestId 反查 trace 目前做不到。2026-12-23 收口：未匹配 ACK 可观测性保持现状（仅 WARN 日志；不选 A `rb_trace` 加 request_id 列 + 根 span、B 短 TTL 映射挂回原 trace、C 改 logevent）。状态：已实施（工作区未提交）。

#### D8 2026-12-19：移除 reinject，Submit 时准入、pending 留设备槽位（2026-12-22 名称校正）

- 决策（2026-12-28 术语同步）：移除方案 A 的 `dispatcher.reinject`；`Submit` 时按设备准入：命令追加到设备 `deviceState.queue`（FIFO），空闲设备由 `scheduleDeviceLocked` 进入网关 `ready` 队列一次；设备忙的 async 命令进入同一 `queue`（单设备上限 8/TTL 30s），sync 拒绝 `ErrDeviceBusy`；命令终结时 `finishFlightLocked` 清 `inFlight`、清理过期并调度该设备重新入 ready（队首即下一条）。原 `deviceSlot`/`slot.current`/`deviceSlot.pending`/`finishCommandLocked`/`promoteSlotLocked` 命名随 2026-12-21 lane 重构失效；准入前置、pending 留设备、无 reinject/无重投循环的语义不变。依据：旧方案 A 在 `gatewayWorker` 取出命令后才做 admission，parked 命令已离开网关队列，且 release 由 tracker/定时器回调触发、worker 可能已被回收，所以必须通过 `reinject` 重新入队/重建 worker；当前实现准入前置到 `Submit`，pending 留在设备队列、提升时只入 ready 一次，`commandScheduler` 的 `runGateway` 只消费 ready，因此不需要 reinject。状态：已实施（工作区未提交）。

#### D9 2026-12-22：保留 publishWithRetry，明确结果未知重复边界

- 决策：维持 D4：ACK 超时不重试；保留 `publishWithRetry`（本地 MQTT 发布失败最多 3 次，退避 100/300ms，单次 PUBACK 等待 500ms，最坏约 1.9s）；不做 publisher 三态改造，接受“结果未知时重发可能重复”的边界，不承诺端到端 exactly-once。
- false 语义与证据：`PublicReturnMsgLocal` 返回 false 覆盖两类：1）确定未发送（消息为 nil、JSON 序列化失败等），重试安全；2）结果未知（`token.WaitTimeout(500ms)` 超时或发送后 `token.Error()!=nil`）：PUBLISH 已发出，broker 可能已接收并进入 exhook 主题改写（`exhook.OnMessagePublish` 对 `mqtt/message/return/rb` 前缀改写为网关主题并 CONTINUE），网关/设备可能已执行；publisher 超时只是本地等待超时，不会撤回已发出的消息。依据为 MQTT QoS1 语义 + 本仓代码链路（`localEmqxClient/localClient.go`、`exhook/exhook.go`）；2026-12-23 本地 Mock 测试 EX-02 实测（EMQX pause 模拟 PUBACK 超时后 unpause）：3 次发布尝试失败，解除后 gateway-sim 实收同一 requestId 3 次；另 EX-01（EMQX stop 后重启）实测：API 返回 500 failed 的 sync 命令与两条 async 命令在恢复后被补发到网关（sync×2、async-a×3、async-b×3，两轮一致；返回 failed 不等于未送达）。（本地模拟环境实测；尚无现场/真实 broker 样本。）
- 边界：若结果未知分支实际已被 broker 接收并转发，重发可能重复投递/执行（网关不按 requestId 去重，12/16 实测）；MQTT QoS1 协议层重传/重连也可能重复；边缘不保证物理只执行一次。若未来需消除该风险，需将 publisher 返回值细化为“确定未发送/已发送未确认/成功”三态，仅对确定未发送重试。
- 2026-12-23 补充（发布重试与 ACK 竞态）：`publishWithRetry` 重试/退避期间若网关回执已匹配收尾（`finishFlightLocked` 调用 `inf.cancel(errAckReceived)`；重试循环每轮检查 `context.Cause(inf.ctx)`，退避等待同时监听 `inf.ctx.Done()`），立即中止后续重试并按成功收口——`publishCommand` 完成 `done(nil)`，sync 返回 `200 completed`、async 保持 `accepted`；顶层 `mqtt.publish return` span 不标错、不上报发布失败 logevent。MBT ★ 场景（ACK 收尾后继续重试）即违反本补充，当前实现已阻断；无 ACK 时仍维持最多 3 次重试，EX-02 边界不变。状态：已实施（工作区未提交）。

#### D10 2026-12-22：R6 async 最终结果保持现状

- 决策：HTTP async 调用方（`mode=async` 或 auto 解析为 async）入队成功只返回 `accepted`；后续成功/失败/超时/过期不通过 API 回调或查询接口返回，仅通过边缘日志、trace、指标及设备状态上报观测；本次不改变 async API 契约。依据：与领导 v0.3 的“async 入队即受理、日志/指标/traceId 兜底”一致；改可见性属于外部 API 契约变更，另行评估。状态：已定。

#### D11 2026-12-22：R1 覆盖范围限定 CommandDispatcher 控制 API 路径

- 决策：R1 同设备单未终态仅覆盖 `CommandDispatcher` 控制 API 路径（`POST /api/command/service|property` → `Submit` → `commandScheduler`）和同一网关下同一设备；rule_job 旁路、其它服务直连、直接 MQTT 发布不纳入阶段一；跨网关/运行中换网关不纳入阶段一，作为边界记录。依据：阶段一验证范围限同网关同设备/仅 dispatcher 控制 API（当前调度核心为单 `commandScheduler` 单锁，不再按 `gatewayWorker` 分片）；该设备 `from_rulego=0`；其它入口/网关型号/设备待盘点与测试环境观察，边界显式记录避免“代码完成=问题解决”。状态：已定。

#### D12 2026-12-28：旧命令回执状态机状态收敛（published/retrying 移除）与活跃阶段恢复

- 现状（2026-12-28 架构重构后校正，含同日活跃阶段恢复）：`command_ack_tracker.go` 与 `commandAckState`（pending/published/timeout/retrying）已删除；命令活跃状态收敛为每设备 `deviceState.queue`（待发布 FIFO）或 `deviceState.inFlight`（唯一在飞命令）之一；`commandEntry.phase` 使用 `commandPhase` 三活跃阶段：`commandPending`（入队排队）、`commandPublishing`（已出队发布含重试）、`commandAwaitingACK`（发布成功等待 ACK/回执超时）；`inFlightCommand` 自身无 `phase` 字段，发布重试与等 ACK 继续由 `ctx/cancel`、`ackTimer` 表达。ACK 在在飞期间（含发布重试/退避中）到达即走 `finishFlightLocked` 收尾并取消 `ctx`，ACK 超时直接 `finishFlightLocked` 终结且不重试（承 D4）。`published/retrying/timeout` 以及 `publishFailed`/`ackTimeout` 均不作为 phase 或持久状态；终态原因仍由 error 与观测结果表达，`publishWithRetry` 为 `commandPublisher` 同步循环内的行为，`timeout` 是定时器事件；`registerInFlight`/`resolveCommandAck`/`expireCommandAck`/`onPublishResult` 按阶段校验，未匹配 ACK 日志带 phase。原→现：重构中曾移除全部 phase；因生命周期归属不清、且测试暴露发布阶段被 ACK 超时处理错误终结的风险，恢复三个活跃阶段，不恢复终态 phase。
- 设计判断：采用（单网关内存调度场景；2026-12-28 从每网关 `gatewayWorker` 自治多锁收敛为 `CommandDispatcher` 门面 + `commandScheduler` 单锁核心，`ackRoutes sync.Map` 收敛为 `inFlightByID` 在飞索引）。重试留在同一调度流程与同一 `deviceState.inFlight`，去掉全局命令表/timer 回调/重新入队/worker 生命周期状态；FIFO/单飞/同 requestId 防覆盖更易保证，符合简单性优先。代价：退避期间阻塞同网关其他设备发布（网关内队头阻塞，当前控制命令频率可接受）；retrying/timeout 无持久状态可查，只靠日志/span 观测；ACK 在 publishing 期间到达须靠 `inFlightCommand.ctx` 取消（`errAckReceived`）中止重试（承 D9 2026-12-23 补充，旧 `commandEntry.ackDone` 已移除）。
- 在飞口径与模型（2026-12-28 同步）：同一设备最多一条在飞；同一网关可多条在飞——不同设备各一条，已发布成功等待 ACK 的设备互不等待，但同一时刻只有一个 `runGateway` 发布循环处于发布/重试（单 goroutine 串行发布含重试退避 + 网关级 250ms 间隔）。模型应对齐 `scheduler.go` 内合并后的 `commandEntry.phase`（`commandPending`/`commandPublishing`/`commandAwaitingACK`）、`deviceState.queue/inFlight`、`inFlightByID`、`gatewayState.devices/ready/running` 与 `commandScheduler.mu` 单锁；ACK 可在发布/重试阶段到达并取消重试；不再有旧 `flightPhase` 两态、`gatewayWorker.lanes`、`ackRoutes`、`workerLifecycle`、`tryRetire`。模型尚未纳入多网关并发/网关状态延迟清理/关闭后重建等边界，扩模型时再补。

#### D13 2026-12-28：调度器单锁收敛与 ACK 后重试中止

- 现状：`CommandDispatcher` 收敛为对外门面（`Submit` 校验/结果映射/`Close`/interval/ACK 委托），内部核心为 `commandScheduler`（唯一 `mu` 保护 `gateways`、`inFlightByID`、`closed`、`config`、`ctx/cancel`）；`gatewayState`/`deviceState` 为无锁子状态；`commandPublisher` 封装发布重试；`runGateway` 按需启动、ready 空即退出，网关 idle 用 `cleanupTimer` 延迟删状态并保留 `lastPublishEnd`。2026-12-28 后续结构收敛：`commandEntry`/`inFlightCommand`/`deviceState`/`gatewayState` 与 `commandPhase` 均并入 `scheduler.go`，原 `command_entry.go`/`in_flight_command.go`/`device_state.go`/`gateway_state.go` 已移除；`device_state_test.go` 并入 `scheduler_test.go`；新增 `publisher_test.go` 与 `device_response_test.go` 直接单测。
- 缺陷修复（MBT ★）：旧 `dfaced2` 的 `publishWithRetry` 在 ACK 于发布/退避期间收尾后仍继续重试（违反 I9「ACK 后不得再发布」）；当前 `finishFlightLocked` 取消 `inFlightCommand.ctx`（`errAckReceived`），`publishWithRetry` 每轮检查 `context.Cause` 且退避等待监听 `ctx.Done()`，收到 ACK 后中止重试并按成功收口；对应 `TestGatewaySchedulerPublish_StopsRetryWhenAckResolved` 及 MBT 6 条 `STAR_PUBLISH_AFTER_ACK` 回归（MBT 模型/adapter 需按新架构更新后接入）。
- 边界：单 `commandScheduler.mu` 串行化所有网关准入/在飞/ACK 操作，临界区仅内存状态（网络发布/退避/观测在锁外）；当前边缘负载下接受，若未来多网关高并发争锁再评估分片锁。状态：已实施（工作区未提交）。

### 阶段二/暂缓事项（阶段一不做）

- **P1 合并与连发策略（阶段二）**：属性 latest-wins、同语义 async join、非幂等服务的忙时拒绝；需确认属性绝对值语义、属性/服务混合队列策略、done 终态语义与可观测性。阶段一已移除 `MergePolicy`/`admitJoined`/`ErrCommandSuperseded`/API `mergePolicy`/`MergeKey`/`SemanticKey` 及相关分支；旧 `mergePolicy` 应用场景不存在，阶段二按 R3 重新评估，不沿用原设计。
- **P2 kill switch**：领导 v0.3 的 `command-single-flight-enabled` 未实施；阶段一不做，回滚依赖二进制回退。
- **P3 Redis/设备数据剥离**：Plan B 不做，属后续演进。

## 结果与边界

### 实施现状

**当前状态机与调度器（2026-12-28 架构重构后校正；当前工作区尚未提交，`yyb_chore` 分支；旧单飞部署 v1.11.4 的观察见 [rbEdgeServer.md](rbEdgeServer.md) T7）**

- 测试对象与版本标识：2026-12-23 两轮测试所用二进制为旧单飞实现（`dfaced2`，`gatewayWorker` 架构），`Version` 串仍为 1.11.3；当前工作区已进一步重构为 `CommandDispatcher` 门面 + `commandScheduler` 核心且未发布，识别测试对象不能用版本号。
- 调度核心与状态（2026-12-28 文件收敛）：`CommandDispatcher` 门面（`dispatcher.go`）只做 `Submit` 入参校验、`commandEntry` 创建、结果通道/错误/观测映射，以及 `Close`/`SetInterval`/`GetInterval`/`resolveCommandAck` 委托；`commandScheduler`（`scheduler.go`）用唯一一把 `mu` 保护 `gateways map[string]*gatewayState`、`inFlightByID map[string]*inFlightCommand`、`closed`、`ctx/cancel`、`schedulerConfig`、`intervalMs`。
- 设备/网关状态（2026-12-28 文件收敛）：`commandEntry`/`inFlightCommand`/`deviceState`/`gatewayState` 与 `commandPhase` 均定义在 `scheduler.go`（原 `command_entry.go`/`in_flight_command.go`/`device_state.go`/`gateway_state.go` 已删除）；`gatewayState` 持有 `devices map[string]*deviceState`、`ready ringQueue[*deviceState]`、`totalQueued`、`running`、`lastPublishEnd`、`cleanupTimer`，无 `gatewayWorker`/`lifecycle`/`tryRetire`/10min 空闲回收；`deviceState` 持有 `queue ringQueue[*commandEntry]`、`inFlight *inFlightCommand`、`queued`；`inFlightCommand` 自身无 `phase` 字段，通过 `ctx/cancel`、`ackTimer` 表达发布/等待 ACK；`commandEntry.phase` 三活跃阶段（构造 `commandPending`、出队入 inFlight 置 `commandPublishing`、发布成功置 `commandAwaitingACK`）；命令只存在于 `deviceState.queue` 或 `deviceState.inFlight` 之一，同一设备同时最多一条在飞。
- 准入与连发（R3 阶段一）：`Submit` 进入 `commandScheduler.enqueue/admitLocked/reclaimBeforeSubmitLocked` 同锁完成关闭检查、过期回收、网关总容量（256）、设备忙/单设备容量（8/TTL 30s）判断；设备忙时 async 追加到同一 `deviceState.queue`，sync 立即拒绝 `ErrDeviceBusy`（40902），单设备队列满返回 `ErrDeviceQueueFull`（42900，网关总队列满才为 `ErrQueueFull`）；空闲设备由 `scheduleDeviceLocked` 进入网关 `ready` 队尾；`submitErr`（关闭/网关队满/缺参）由 `Submit` 直接返回，`doneErr`（设备忙/单设备队满）经 `done` 通道返回。阶段一不 join/latest-wins/不合并。
- 发布与终态（R4/R5）：`runGateway` 按 ready FIFO + 网关级 250ms 间隔取命令（`publishNextReady` 出队置 `commandPublishing` → `publishCommand`）；`publishWithRetry`（`publisher.go`）最多 3 次（退避 100/300ms，仅本地发布失败），每次尝试前检查 `context.Cause(inf.ctx)` 并在退避中监听 `ctx.Done()`，ACK 收尾触发 `errAckReceived` 取消后立即中止重试；发布成功在 `onPublishResult` 置 `commandAwaitingACK` 并设 `ackTimer` 等 5s ACK；匹配 ACK / ACK 超时 / 发布失败均走 `finishFlightLocked` 清 `inFlight`、摘 `inFlightByID`、取消 `ctx`、清理过期并 `scheduleDeviceLocked` 让设备重新进 ready 队尾；`registerInFlight` 要求 `commandPublishing`，`resolveCommandAck` 仅接受 `commandPublishing`/`commandAwaitingACK`，`expireCommandAck` 仅处理 `commandAwaitingACK`，未匹配 ACK 日志带 phase；无 ACK 重试、无 cooldown；`runGateway` 在 ready 为空时立即退出，网关状态由 `cleanupTimer` 在距上次发布满 interval 后删除，期间新命令复用并保留 `lastPublishEnd`。
- **控制链路共享同一个 dispatcher 实例**：下行 `startWebServer(commandDispatcher)` → `api.NewCommandHandler`，上行 `exhook.StartExhookServer(commandDispatcher)` → `worker.UpdateVisualDevice.Dispatcher` → `UpdateVisualDeviceResponse` → `dispatcher.resolveCommandAck`，构造参数共享同一实例。`inFlightByID` 挂在 `commandScheduler` 上（不是包级全局表），在 `registerInFlight` 登记（`ErrRequestIDInFlight` 防同 requestId 在飞覆盖），在 `finishFlightLocked`/`close` 摘除；不是命令在飞状态权威来源（权威状态在 `deviceState.inFlight`）。
- 口径备注：当前 `devices` 挂在 `gatewayState` 内按网关分片、调度核心为单 `commandScheduler` 单锁（不再按 `gatewayWorker` 分片）；R1 范围仍限定同网关同设备/仅 dispatcher 控制 API，跨网关不纳入阶段一验证。以代码为准。
- 2026-12-28 本地验证：visualdevice 新增 phase 迁移/守卫测试与 `publisher_test.go`/`device_response_test.go` 直接单测；`go test ./visualdevice/... -count=1` 通过（当前工作区未提交）。

### 边界与遗留

| 边界 | 状态 | 说明 |
|---|---|---|
| 同设备并发（原始不同 request 覆盖） | ✅ 代码/测试层面已处理 | dispatcher 路径同设备单飞（A 终态前不发 B），4 个流程测试覆盖；0.77 v1.11.4 观察 16h13m 快照无 ACK 超时（长期观察与全量对比待续）；旁路/超时残留见下行；2026-12-23 网关日志复核：164 个相邻对中 20 对回帧被贴给后一条（20/20） |
| 跨设备并发 | ✅ 已覆盖（逻辑并发） | 不同设备不互等 ACK，按网关 ready 顺序参与发布；物理总线仍串行；R7 阶段一不设量化指标，测试环境观察 |
| 0ms 合帧 | ✅ 已覆盖 | 单飞消除并发窗口；A 帧不会再被 B 顶掉 |
| 设备运行中换网关 | 🟡 不纳入阶段一覆盖 | R1 范围限定同网关同设备（仅 dispatcher 控制 API）；跨网关/运行中换网关作为边界记录，当前调度核心为单 commandScheduler 单锁统一管理各网关；阶段一验证范围仍限同网关同设备 |
| rule_job/其它服务/直连 MQTT 旁路 | ❌ 不纳入阶段一覆盖 | R1/D11：阶段一仅覆盖 `CommandDispatcher` 控制 API 路径；直接 `PublicReturnMsgLocal` 不经过单飞，仍可能顶 pending。该设备 `from_rulego=0`，其它入口/设备待盘点确认 |
| 非幂等重试 | 🟡 部分 | D4 已移除 ACK 超时重试；网关仍不按 requestId 去重，API 同 requestId 10min 回放不重新下发；换新 requestId 重试非幂等命令仍有风险 |
| publishWithRetry 结果未知重发 | 🟡 已接受边界（本地实测） | D9：false 含 PUBACK 500ms 超时/发送后出错等结果未知，broker 可能已接收并经 exhook 转发，重发可能重复投递/执行；2026-12-23 本地 Mock 测试 EX-02（EMQX pause 后 unpause）实测同一 requestId 被模拟器收到 3 次；EX-01（EMQX stop）实测恢复后补发 sync×2/async 各×3，返回 failed 不等于未送达（本地模拟实测，现场未验证）；保留最多 3 次重试 |
| 网关自身重发（re set coil） | 🟡 已接受边界（网关固件不修） | 2026-12-23 网关日志复核：42/430 写线圈命令（9.8%）在设备已回帧后 1–13ms 仍重发，设备再执行一次并多发一条回执；单飞不消除；重复执行对绝对值属性幂等，对 toggle/服务动作有风险 |
| 外溢型归属错误 | 🟡 已接受边界/观察项 | 网关自身重发的回帧若在下一条命令收包后被处理，会贴给下一条（网关日志复核 14/164 相邻对）；边缘按 id 匹配无法识别；status=0 时结果内容无差别 |
| 未解释的 9–14ms 重复回执 | 🟡 已接受边界观察项（暂定网关侧，未证实） | 上午 3 组 9–14ms 间隔重复回执暂定归因网关侧（疑似网关缺陷，未证实；缺 01:18–01:25 UTC 网关日志/EMQX trace）；同批复核日志未见该形态，不排除 MQTT 重复投递或边缘重复记录；不计入阶段一修复失败，复现时抓网关日志 + EMQX trace，若网关每帧仅一条回执则改判非网关 |
| async 最终失败 | 🟡 已定边界（保持现状） | R6/D10：调用方只拿到 accepted；最终失败仅日志/trace/指标/设备状态上报观测，不改 API 契约 |
| async 幂等缓存 | 🟡 已定边界 | 同 requestId 的 async 重试回放 accepted，不重新下发（API 10min 内存幂等，D5）；命中路径无日志，生产未见触发证据（2026-12-23 复核） |
| 最终失败后的迟到 ACK | 🟡 已接受边界/观察项 | D5 后 dispatcher 不再保留 tombstone/同 id 复用，仅保留在飞索引冲突保护 `ErrRequestIDInFlight`；正常 ACK / ACK 超时收尾后 `inFlightByID` 均立即摘除；重复/迟到/未匹配回执只记 rblog 日志（含 requestId）、不二次收尾/不改状态/不记 Trace：超时终态已摘 `inFlightByID`/释放 ackSpanCtx，MQTT 回执无 traceparent，要挂原 trace 需短 TTL `requestId→SpanContext` 映射；网关若把迟到响应贴到新 requestId，边缘无法区分。R5 已定阶段一不加 cooldown，该风险作为已接受边界/观察项；EX-06 仅覆盖带原 id 的未匹配回执，未模拟贴到新 id |
| sync API 等待超时 | ✅ 已定语义 | `timeoutMs` 默认 3s/最大 10s，可能早于 5s ACK 超时；API timeout 不代表命令终态、不能据此释放设备（R1/R5） |
| kill switch | ❌ 阶段一不做（P2） | 领导 v0.3 有 `command-single-flight-enabled`；当前未实施，回滚依赖二进制回退 |
| mergePolicy / 合并优化 | ⏸ 阶段二/暂缓（P1） | 阶段一已移除 join/latest-wins、API `mergePolicy` 解析、`MergeKey/SemanticKey`；阶段二按 R3 重新评估，需确认属性绝对值语义等 |
| 多网关/重启 | 🟡 跨网关不纳入/重启未验证 | 跨网关不纳入阶段一覆盖；`gatewayState` 按网关隔离、调度核心单锁；设备状态/`inFlightByID` 均为内存状态，边缘重启会丢内存状态 |
| 生产验证 | 🟡 初步观察（待长期验证） | 2026-12-23 在 0.77 部署 v1.11.4；2026-12-24 快照（2026-12-23 17:16–2026-12-24 09:30，16h13m，404 唯一 requestId）：无 ACK 超时/失败、无拒单/队满/TTL 过期/调度关闭、无 `status!=0` ACK、无重启；59 条自然未匹配回执（57 唯一，全部为已完成回写的多余 ACK）、重复回写 38/401（9.5%）、3 例回写竞态（0.74%，首轮 71min 2 例 + 扩窗新增 18:49 1 例，见 [rbEdgeServer.md](rbEdgeServer.md) T7）、1 次 remote EMQX 瞬时重连（04:01:15，同秒恢复）；pending 时长（高峰 283 条 dispatcher 命令）：总 pending P50 292.5 / P95 575.2 / max 785.4ms、无 >1s；旧版 12-23 08–09 的 3/64 次 5s 超时重试属程序侧 ACK 覆盖误判（非真实执行超时，总 pending ~6.2–6.3s，仅移除重试不消除覆盖）；详见 [rbEdgeServer 0.77 观察与 pending 分析](../archive/tracking/rbEdgeServer/rbEdgeServer_0.77观察与pending分析.md)；全量灰度、修复前后完整指标对比及 R8 调参评估待长期观察后决定 |

**半路发现·本次不修（停放区）**（实施/测试/复核中冒出的既有问题或非阻断细节，1 行登记，不拦阶段一收口）

- `[非阻断]` F1：rblogserver HTTP 方法空、状态码 0（API 写 `http.method`/`http.status_code`，导出器读 `http.request.method`/`http.response.status_code`，既有缺陷，2026-12-23 已定不做处理）
- `[非阻断]` F6：Pending TTL 30s 懒清理导致过期 span 实测约 34.9s（2026-12-23 已定保持现状，不加定时器）
- `[非阻断]` 未匹配 ACK 可观测性：仅记 WARN 日志，无 span/logevent、rblog `rb_trace` 无 `requestId` 列（2026-12-23 已收口保持现状，不选 A/B/C）
- `[非阻断]` API 幂等表命中路径无日志（生产唯一调用方每次新 UUID，未见触发证据，暂不补）
- `[非阻断]` 12-23 本地 trace 轮 11:21 试跑遗留 68 条 POST-only `accepted` trace 成因未查（不拦阶段一收口）

### 本地验证摘要（2026-12-23）

- 本地 Mock 回放与故障注入 **18/18 PASS**、Trace E2E 断言 **26/26 PASS**（原 18 例回归 18/18 PASS，共校验 107 条 trace、18 条错误 logevent），含 0.77（1.11.2）对比、补充修复（发布重试中 ACK 到达即中止 / F2 / F3 / F5 / F7）与 Go 单测补齐；完整实录与脚本路径见 [rbEdgeServer ACK 改造：Mock 与 E2E 测试实录](rbEdgeServer_ACK改造_Mock与E2E测试.md)。

## 复核补充（2026-12-23）

### 网关日志复核

> 来源：0.77 用户导出网关日志 `log2 (1).txt`/`log1 (1).txt`/`log0 (5).txt`，覆盖 `02:30:16–06:05:49`（UTC = 本地 10:30–14:05；用「03:56 前无回执命令 14 个 + 上午 S1/S3 5 个 = 边缘 19 次超时」校验为 UTC）。上午 S1–S3 样本（00:25–01:45 UTC）已轮转，不在本批内。脚本 `/tmp/opencode/gwlog/parse_cmds2.py`、结果 `/tmp/opencode/gwlog/cmds2.json`（临时目录）。

- 规模：443 条命令（430 写线圈 + 13 其它），478 写线圈发帧（430 首发 + 48 重发），478 回帧（每帧都有回帧），491 条回执发布 = 443 + 48；`status` 全 0、`msg` 全空。
- 覆盖型：164 个 <1s 相邻对中 144 正常、20 对 B 收包后 A 回帧才到（+5…+206ms），20/20 贴给 B → A 无回执超时（1.11.2 在 5995–6007ms 后同 id 重试，20/20 恢复）。A 回帧晚的原因：设备响应长尾（p99 338ms）+ UART 排队（p90 89ms）。
- 网关自身重发：`set coil not return, re set coil` 42/430 命令（9.8%）、48 帧（37×1、4×2、1×3）；重发在回帧已处理后 1–13ms 发出（p50 3ms）；触发命令首回帧更短（max 274ms，未触发可达 513ms，≥280ms 的 13 条未触发）；孤立 10.6% vs 对内第二条 8.5%。不是 MQTT 重复投递（每个 id 只收到一次；20 个同 id 重复全是边缘 6s 重试；网关按 `qos=0` 收命令）。固件内部原因未知（无源码）。
- 逐命令分类（430 写线圈）：正常 1 回执 348（80.9%）、自身重发多回执 27（6.3%）、覆盖型多回执 20（4.7%）、超时（回帧被贴走）20（4.7%）、外溢型多回执 14（3.3%）、其它 1；多回执合计 14.2%（12 天生产 13.6%）。外溢型：上一条重发帧的回帧贴给下一条，下一条自己的回帧晚 49–271ms（p50 127ms）。
- 含义：单飞消除覆盖型；自身重发与（同设备连发时的）外溢型仍在，属网关侧已接受边界，验收指标需拆分（见第 6 节）；窗口内无「真丢回执」（478/478 回帧、491/491 回执），20 个超时全为覆盖型，为 D4 不重试提供旁证。
- 暂定归因（2026-12-23）：上午 3 组 9–14ms 间隔重复回执暂定归因网关侧（疑似网关缺陷，未证实；缺 01:18–01:25 UTC 网关日志/EMQX trace）。本批复核日志未见此形态（每帧恰一条回执），不排除 MQTT 重复投递或边缘重复记录。作为网关侧已接受边界观察项，不计入阶段一修复失败；后续复现时优先抓网关日志 + EMQX trace，若网关每帧仅一条回执则改判非网关。网关 NTP 持续失败（`hal_ntp` 约每 25s 一次），时钟自由运行。

### 幂等表与未匹配 ACK 可观测性

- `idempotencyStore` 仅在「同一 requestId 10 分钟内再次到达 HTTP API」时生效（同哈希进行中合并/完成回放；不同哈希 40901；瞬态 40902/42900 不缓存，见 D3 更正）。命中路径无日志（`api/command.go` 无 rblog/logevent 调用）；唯一生产调用方每次新 UUID；生产统计里的同 id 重复均为边缘 ACK 超时重试（不经 API）。生产无证据表明其触发过，行为仅本地用例验证（EX-10、TR-06、`TestCommandIdempotency`）；timeout 结果也缓存 10 分钟（同 id 重试回放 timeout，须换新 id 重新执行）。
- 未匹配 ACK：每次一条 WARN（含 device/requestId/status/msg/reason/raw），不改状态、无 span、无 logevent、无去重限流；一条重复 ACK 实际落 4 行日志（入站、echo、respChan、WARN）。rblogserver `rb_trace` 无 requestId 列（导出器只映射 4 个属性键，`command.request_id` 在 Jaeger 有、rblogserver 无）；`c_log` 无 trace_id 列且 `/query/log` 不能按 message 检索。可观测性方案（A `rb_trace` 加 request_id 列 + 未匹配 ACK 根 span；B 短 TTL `requestId→SpanContext` 挂回原 trace；C 改 logevent）2026-12-23 收口：保持现状仅 WARN 日志，不选 A/B/C（见 D7）。
- 未完成：本地 `rb_log` 复核时发现 trace 轮 11:21 试跑留下 68 条 POST-only `accepted` trace（Jaeger 侧也只有 1 个 span，非导出丢数据），成因未查（分析中止）。

## 相关资产

### 相关文档

- 0.77 观察与 pending 分析：[rbEdgeServer 0.77 观察与 pending 分析](../archive/tracking/rbEdgeServer/rbEdgeServer_0.77观察与pending分析.md)；Mock 与 E2E 测试实录：[rbEdgeServer ACK 改造：Mock 与 E2E 测试实录](rbEdgeServer_ACK改造_Mock与E2E测试.md)；网关能力与实测记录：[网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](网关设备-CE18ADB08289.md)；方案 A/B 对比：[command-dispatch-scheme-compare](/mnt/d/platform/z_archive/artifacts/rbEdgeServer/command-dispatch-scheme-compare/README.md)；领导需求草案：[command-single-flight-改造方案.md](</mnt/d/duan工作/xwechat_files/wxid_t9fjrebjsdkq22_bd8c/msg/file/2026-12/command-single-flight-改造方案.md>)（v0.3 评审中，2026-12-08；原路径 `D:\duan工作\xwechat_files\wxid_t9fjrebjsdkq22_bd8c\msg\file\2026-12\command-single-flight-改造方案.md`）；测试工具：[gw-mqtt-test](../assets/gw-mqtt-test/README.md)、[gw-ack-race](../assets/gw-ack-race/README.md)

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
- 12-23：`ses_d5f83f154ffemZRP1fKBywgdII`（0.77 真实流量采集 S1/S2/S3、gateway-sim 脚本化回执增强、RT+EX 18 条 E2E 全部通过）；`ses_d5f2881aaffeQYxXU6QVtzGQA3`（Trace Span 正确性分析、0.77 trace 对比、trace 断言 E2E、0.77 12-12 起日志统计）；`ses_d5e91a1a2ffevqJHgNWj2SYBlT`（台账复核：Mock/E2E 结论核对、网关日志复核、幂等表与 rblog 可观测性现状）
- 12-24：`ses_d5a5675b7fferm6YVJtm6g4qa4`（0.77 v1.11.4 16h13m 只读快照、pending 时长分析（高峰 283 条）与旧版 12-23 08–09 对比：无 ACK 超时/拒单，3 例回写竞态，1 次 remote EMQX 瞬时重连）
- 12-28：`ses_d44289f58ffeVOvJncZcLs8MqH`（活跃阶段恢复 commandPending/Publishing/AwaitingACK 与守卫、状态结构/测试文件合并入 scheduler、publisher/device_response 直接单测补齐）

### 相关证据

- 代码：`dev` `63de643`（单飞实现）、`ae5ec53`（注释无法执行的测试）；网关日志：`log0.txt`、`log1.txt`、`log2.txt`、`log0 (1).txt`；EMQX trace：`gw_ce18.trace`、`ack_ce18.trace`；网关设备能力与测试：`网关设备-CE18ADB08289.md`；QoS 关联：本文 T4。
- 2026-12-23 本地 Mock 与 E2E 测试：完整用例、0.77 对比与临时脚本/证据路径见 [rbEdgeServer ACK 改造：Mock 与 E2E 测试实录](rbEdgeServer_ACK改造_Mock与E2E测试.md)。
- 2026-12-23 网关日志复核：脚本 `/tmp/opencode/gwlog/parse_cmds2.py`、结果 `/tmp/opencode/gwlog/cmds2.json`（临时目录）；原始网关日志 `log2 (1).txt`/`log1 (1).txt`/`log0 (5).txt`（用户导出，未入库）；rblogserver 表结构/导出器事实见 `rbEdgeServer/tracing/logserver_exporter.go:123-135`、`rblogserver/initdb/openGauss/init.sql`。
- 2026-12-24 0.77 快照与 pending 分析：脚本 `/tmp/opencode/077-snapshot-20261224/snapshot_l34.py`、`snapshot_echo.py`、`analyze_pending.py`、`analyze_pending_old.py`，原始结果 `l34.json`、`echo.json`、`pending_peak.json`、`pending_old_0800.json` 等（临时目录），详见 [rbEdgeServer 0.77 观察与 pending 分析](../archive/tracking/rbEdgeServer/rbEdgeServer_0.77观察与pending分析.md)。
