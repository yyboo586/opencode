---
title: rbiotserver 事实与待办
type: note
topic: rbiot-todo
date: 2026-11-05
updated: 2026-12-24
repo: rbiotserver
summary: rbiotserver 事实（visualdevice / 架构与消息处理）与待办台账
template: fact-todo-v1
---


# rbiotserver 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、机制与参考（含 visualdevice 接口逻辑、架构与消息处理概览）；`## 待办` 收敛需求、讨论与待办。


## 事实


### visualdevice 接口逻辑

> 2026-11-24 随本仓 memory/ 迁回工作区；2026-12-16 随工作区 `memory/` 退役转 tracking note。

#### 变更记录
- 2026-08-28：初版：整理 visualdevice 内存缓存、TSL 加载与 last_data 回写链路。
- 2026-11-24：随本仓 memory/ 迁回工作区 `memory/rbiotserver/`。
- 2026-12-16：修正 SetLastData 代码锚点到 `z_rb/visualdevice/data/setLastData.go`；工作区移除 `memory/` 层，转 tracking note。
- 2026-12-24：复核 `z_rb/visualdevice` `d7fde36`（12-22，nil 判断与 DeepCopy 顺序整理，无行为变化）与 `rbEdgeServer` `3ff640d`（12-23 测试重构），修正 copylocks 测试锚点与数量。

#### 一、接口与数据源

`/api/query/visualdevice` 返回的是 **内存缓存** `visualDeviceCacheMap`（sync.Map，visual/visualdevice.go:54），**不直读数据库**。

- 该接口承载两类校验工具：`keys-compare`（LastDataMap key 集合 + value）、`fields-compare`（白名单静态字段归一化）
- DB 侧事实由 `verify-device` 直查 `t_device` 独立覆盖——**接口线（内存）与 DB 线（落库）是两条独立事实线，互不可替代**：
  - 内存=逐消息实时演进；DB=周期采样快照（见 §五），两者**可以不一致**（P7 类差异即此）

#### 二、缓存生命周期

**启动灌入**：`LoadVisualDevice`（visual/visualdevice.go:56）从 t_device 查全部设备建缓存条目：

- `LastDataMap = make(map[string]interface{})`（**空 map 起步**，visualdevice.go:84）
- `Tsl` 按设备 `product_owner` 从 t_tsl 加载（§三）
- `LastData` 取 DB 原值；随后启动 60s 回写循环（§五）

**运行期四条更新路径**（每条都先 `Lock.Lock()` 再锁内操作）：

| 路径 | 入口 | 写什么 | 不写什么 |
|------|------|--------|---------|
| data 消息 | `UpdateVisualDeviceData`（visual/updatedata.go:33） | SetLastData（LastDataMap/LastData）、Status=在线、LastOnlineTime、EdgeServername；锁内打 `visual-cache data` 日志 | — |
| 直连 connect | `OnlineStatus`（visual/onlinestatus.go:19） | Status=在线、LastOnlineTime、EdgeServername | **不碰 LastData/LastDataMap** |
| 离线 | `SetVisualdeviceOffline`（offlinestatus.go） | Status=离线 | 不碰 LastData |
| 缓存未命中 | `NewVisualDevice`（visual/visualdevice.go:272） | 查库建新条目并 SetLastData | — |

`visual-cache` 追踪日志（fmt.Println 直出 stdout → run.log，不走 logrus）：data/connect/connect-direct/offline/offline-sub 五类，锁内打印、日志行序=缓存修改顺序，用作消费顺序归因（P7）。

#### 三、TSL 加载链

```
t_device.product_owner ──→ 产品 id ──→ t_tsl.json_data（properties/events/services，唯一物模型源）
                                         ↓ QueryTslByProductId（tsl/pkg/0query.go:122）
                                        UnCodecDataTypeSQL 规范化（specs 归一，tsl/pkg/normalize_spec_to_bson.go:73）
                                         ↓
                                   visualdevice 缓存 .Tsl
```

- 物模型定义**挂产品维度**（t_tsl.product_id），同产品所有设备共享一份；设备表不存物模型（t_device.json_data 存的是 alert 告警配置 `{"alert":[]}`）
- t_tsl 多版本（is_active 标记激活行），读取按激活优先
- `SetLastData` 用 `Tsl.Properties` 做属性匹配与类型转换，定义与设备实际上报不符即产生转换错误（§四）

#### 四、SetLastData 属性转换

入口 `z_rb/visualdevice/data/setLastData.go` `SetLastData`（rbiotserver 通过 `z_rb/visualdevice` 依赖调用）：

```
1. Tsl.Properties 为空 → 短路（LastData=原文，返回错误）
2. GetLastDataMap(data) → 解析 payload {"device","device_type","attributes"} → attributes map
3. 遍历 attributes 键 × Tsl.Properties 按 identifier 匹配：
   匹配上 → setLasDataMap（按 dataType 分支转换后写 LastDataMap[identifier]）
   转换失败 → 收集错误，继续其余属性（不中断）
4. GetLastDataStr(LastDataMap) → 生成 LastData（gao 格式 {"device","device_type":"","attributes":{...}}）
5. 有收集到错误 → goerrors.Join 聚合返回
```

- **遍历序**：Go map 自然遍历（顺序不定），但失败不中断 + 属性写满，**LastDataMap 终值与遍历序无关**（确定性保持）
- **错误语义**：单属性失败只影响该属性（跳过不写），不影响其余属性写入与 LastData 生成；错误聚合返回（`属性 X 写入失败: <原因>`），日志侧 `err.Error()` 落详情
- **转换分支收值形态**（setLasDataMap 各 case）：int/float/double 收 float64（数值）；bool 收 float64；text/date 收 string（date 还要 `2006-01-02` 格式）；enum 顶层收 float64、struct 内统一转换；struct/array 需 map 或 []interface{} 且 specs 形态须可解析（`getStructSpecs`/`getArrayItemType`）
- **现存错误类别**：转换失败当前仅剩「物模型建模与上报形态不符」一类（典型：t_tsl 把开机时长 `duration` 定义成 date、设备上报数字秒数）——根因在 t_tsl 数据，非代码

#### 五、DB 回写（t_device.last_data）

唯一写点：`writeLastDataToDb`（visual/visualdevice.go:138），60s ticker 遍历缓存回写 status/last_online_time/last_data，两道门槛：

```
门槛①：Status == DeviceOffline → 跳过（设备离线后永久不再写 → DB 值冻结）
门槛②：距 LastOnlineTime 超过 120s → 跳过（"两分钟无新数据不再写库"）
```

- DB 值 = **最后一次通过两道门槛的 tick 采样到的缓存瞬时快照**
- 语义差异：内存是逐消息实时（直播），DB 是周期采样 + 离线冻结——两侧实例 ticker 相位独立，可能采到不同间隙，故**内存一致 ≠ DB 一致**（`device.diff` 的活性差异即此机制，非迁移缺陷）

#### 六、校验工具分工

| 工具 | 数据源 | 验证维度 |
|------|--------|---------|
| keys-compare | `/api/query/visualdevice`（内存线） | LastDataMap key 集合双向 setdiff（P1 强断言）+ value（P2） |
| fields-compare | 同上 | 白名单静态字段归一化 |
| verify-device | t_device / device collection（DB 线） | status/version/last_data 终态 |
| consume-order | 录制文件 + run.log visual-cache 序列 | 到达序 vs 双侧消费序 |

#### 文档索引

- 校验原则 P1-P9：`cmd/replay-verify/README.md`
- 消息处理链路（hook 分流 / return 回环）：`rbiotserver.md`（上文本仓事实）

### rbiotserver 架构与消息处理概览

#### 变更记录
- 2026-12-16：合并 MQTT 消息处理逻辑 / mqtt-hook 处理链路 / 存储机制与 collection 业务，形成架构与消息处理概览；工作区移除 `memory/` 层，转 tracking note。

#### 现状

- rbiotserver 是平台主后端（设备/产品/物模型/许可证/固件/用户权限），同时承担 EMQX exhook 消息接入与联动。
- 当前版本 `2.8.14`；业务主存为共享库 `rb_iot`（openGauss/MySQL，pgx 固定 schema `iot`，14 张表由启动 EnsureSchema 自建）；Mongo 已退役。
- 消息路径：设备 → 边缘/EMQX → exhook `OnMessagePublish` → 拦截器/worker → openGauss + 内存缓存/转发/规则链。细节见上文「visualdevice 接口逻辑」、`run-local` skill 的 `references/run-local-rbiotserver.md`。

#### 关键事实

##### MQTT 消息处理链路

###### 入口与分流

- EMQX 19 个 hook 中 6 个有实际逻辑：`client.authenticate` 查 `t_mqtt_user` 校验 `md5(password+salt)`；`client.connected` / `client.disconnected` 落库 type=5/7、投设备在线/离线 job 并转发 bypass；`client.subscribe` 落库 type=2；`client.unsubscribe` 仅计数（疑似死代码）；`message.publish` 进入 `OnMessagePublish`。
- `OnMessagePublish`（`exhook/exhook_gao.go`）按 topic 分流：
  - `v1/rb/forget` → 丢弃；`v1/rbruleserver/data` → `RuleGoDataJob`；
  - `mqtt/message/return/rb*` → 回环改写；`mqtt/message/return/bypass/*` → pass 重回；
  - `mqtt/edgeserver/forwordmessage` / `.../compress` → edge 转发分派；
  - `RepublishFlag` 前缀 → 去前缀重发；
  - 其余普通设备消息 → 投 `InterceptorServer` + `EdgeForwardMessageJob` + `BypassDataJob` + `RuleGoJob` + `StreamsJob`。
- 拦截器主链路 `Intercept/server.go`：系统用户/系统主题直接放行不落库 → 落库 `t_mqtt_message`（type=1，唯一消息落库点）→ 在线状态 → license 校验 → 心跳 → PowerMeterJob → 产品/TSL 查询 → 在线调试 → ForwardDataJob → attributes 控制消息记录 → Lua 脚本回发。消息先落库再转发，转发失败不影响落库。

###### return/rb 回环（异步结果如何回到 EMQX）

- 存在原因：exhook 是同步 gRPC 回调必须快速返回；拦截器/Lua/落库是重逻辑，只能异步，结果经回环 topic 重新注入 EMQX，避免二次触发 hook。
- 三段式链路：
  1. exhook 同步：设备消息进入 `OnMessagePublish` 兜底 → 推异步队列 → `STOP_AND_RETURN` + nil 阻断原始消息；
  2. 拦截器异步：落库/Lua 改写后经 `mqttclient.Publish` 发到 `mqtt/message/return/rb`；
  3. exhook 再同步：`mqtt/message/return/rb*` 分支解包 `EmqxMessagePO`，改写 Topic/From/Node/Payload/Qos，`STOP_AND_RETURN` + 改写后的消息，EMQX 直接路由给订阅者。
- 防循环：改写后消息直接路由不再触发 `OnMessagePublish`；`system_user` 前缀 From 在拦截器直接放行；事件重发走 `RepublishFlag` 前缀去前缀。回环 topic 与 clientid **硬编码**在 `mqttclient/client.go`（`mqtt/message/return/rb`、`mqtt_message_return`），不在 Nacos `emqx` dataId 配置。
- STOP/CONTINUE 判读：订阅者能否收到取决于返回的 `Message` 是否为空，不是 STOP/CONTINUE 字面：兜底阻断返回 `STOP_AND_RETURN` + nil 收不到；回环改写返回 `STOP_AND_RETURN` + 改写消息可收到；edge 分支 `CONTINUE` 可收到。
- 关键代码锚点（符号为准）：`exhook/exhook_gao.go`（`OnMessagePublish`）、`mqttclient/client.go`（`Publish`）、`Intercept/server.go`（系统用户放行 / 落库）。

###### 消息类型与 topic

- 落库 `t_mqtt_message.type`：1 发布、2 订阅、4 连接、5 已连接、7 离线；`type` 是分类标签，运行时分流按 topic。
- 高频/低频：`v1/gateway/{cid}/data`（及 `v1/device/{cid}/data`）高频，只更新内存；connect/disconnect 直接更新 `t_device`；event/attributes/response 同 data 只更新内存，60s 回写（见下节双轨）。
- 历史实测基线（2026-08-15 本地 bypass 26 万条，仅作历史参考）：type=1 占 99.5%；topic 采样中 `v1/gateway/{gw}/data` 69.8%、event 27.1%、attributes 2.5%、heartbeat 0.55%、直连 data 0.02%；本地失败日志主要来自未起 powermeter/dataserver/rulego 的 gRPC 调用，失败消息仍已落库。

##### 双轨落库机制

- **高频 data 消息**（`v1/gateway/{cid}/data`、`v1/device/{cid}/data`）：只更新内存 `visualDeviceCacheMap`（`visual.UpdateVisualDeviceData`，`visual/updatedata.go`）；`writeLastDataToDb`（`visual/visualdevice.go`）每 60s 把 `status/last_online_time/last_data` 回写 `t_device`。离线设备跳过回写；超过 120s 无新数据也跳过本次回写（48h 兜底离线）。
- **低频 connect/disconnect**：设备在线/离线 job 直接更新 `t_device` 并同步内存状态。
- **低频 event/response**：与 data 一样只更新内存，等待 60s 回写或后续 data 续报。
- **消息历史与静态数据**：每条 MQTT 消息在拦截器落库步骤（`Intercept/server.go` 第 3 步）直接写 `t_mqtt_message`；`t_log` 经 logrus storage hook 直接写；设备/产品/TSL/许可证/固件等 CRUD 直接写对应表，不走缓存。
- **丢失窗口/设计意图**：进程崩溃最多丢最后 <60s 的 data 更新（丢“值”不丢历史消息，设备续报可追回），以换取高频消息不逐条 UPDATE 的写放大下降。该行为自 Mongo 时代沿用，迁移 openGauss 后未改变。

##### 存储表

- 14 张表：`t_device`、`t_device_tree_node`、`t_fireware`、`t_forever`、`t_forever_data`、`t_license`、`t_log`、`t_mqtt_acl`、`t_mqtt_message`、`t_mqtt_user`、`t_product`、`t_streams_url`、`t_tsl`、`t_user`（以 `storage/` 各 repo DDL 为准）。
- `t_log` / `t_mqtt_message` / `t_forever_data` 为日分区表，由启动链/日维护管理。

#### 验证与来源

- 2026-12-16 按 v2.8.14 复核；消息链路源码：`exhook/exhook_gao.go`、`mqttclient/client.go`、`Intercept/server.go`；双轨机制源码：`visual/updatedata.go`、`visual/visualdevice.go`（`writeLastDataToDb`）、`storage/*.go`。
- 历史分析来源：2026-08-15/17/26 会话梳理（原「存储机制与 collection 业务」「MQTT 消息处理逻辑分析」「MQTT 消息 hook 处理链路分析」）；Mongo 时代描述已删除。

## 待办


| 编号 | 事项 | 状态 | 记录日期 | 说明 |
|---|---|---|---|---|
| T1 | Visualdevice 锁对象复制缺陷 | 已登记（暂不修复） | 2026-11-05 | 1 处活锁复制，4 处零值锁复制；只登记不修复，触发条件出现时复查 |
| T2 | TXSQL 字符序冲突：4 对大小写设备名撞 uk_t_device_name | 受阻 | 2026-11-04 | TXSQL ci 撞唯一键：4 对设备、3 行 license；待拍板 D2：改 utf8mb4_bin / 注销 4 个闲置身份 / 接受差异 |


### T1 Visualdevice 锁对象复制缺陷

> 2026-11-05 登记。用户要求只记缺陷，不修复；本文保留证据与危害说明，供后续触发时复用。
> 2026-11-05 转为时间线笔记（note-v1），未完成，保留在 tracking。

#### 时间线

##### 2026-11-05 10:38 — 背景、go vet 证据与风险分级

**目标**

记录 `visualdevice/data.Visualdevice` 内嵌 `sync.RWMutex` 被值复制的问题：

- 哪些位置复制了锁；
- 哪些是“活锁复制”（真正违反 Go 约定）；
- 哪些只是零值锁复制（`go vet` 报警但当前运行风险低）；
- 与 `rulego.send ruleserver` 慢链的关系（结论：独立问题，不是 edge 慢链根因）。

**排查路径**

**1. `go vet` 证据**

```bash
cd /mnt/d/platform/rbiotserver
go vet ./... 2>&1 | grep 'copies lock'
```

```text
api/device/device_tsl.go:94:9: range var vsItem copies lock: ...Visualdevice contains sync.RWMutex
api/device/device_tsl.go:251:27: call of append copies lock value: ...Visualdevice contains sync.RWMutex
visual/onlinestatus.go:63:24: call of json.Marshal copies lock value: ...Visualdevice contains sync.RWMutex
visual/onlinestatus.go:74:23: call of json.Marshal copies lock value: ...Visualdevice contains sync.RWMutex
visual/query.go:74:28: call of append copies lock value: ...Visualdevice contains sync.RWMutex
```

原 `rbEdgeServer` 测试代码有一条（`visualdevice/visualdevice_test.go:300`），**2026-12-24 复核已随 `rbEdgeServer` 提交 `3ff640d` 测试重构移除**；当前实测仅 rbiotserver 4 处（5 条警告）。

**2. 代码位置与风险分级**

| 位置 | 代码 | 分类 | 说明 |
|---|---|---|---|
| `rbiotserver/visual/query.go:74` | `result = append(result, *visualdevice)`（`RLock` 内） | **活锁复制** | 复制缓存中已使用的 `RWMutex`；返回值随后被 `json.Marshal`；属于真实违规 |
| `rbiotserver/api/device/device_tsl.go:94` | `for _, vsItem := range vsList2`，`vsList2` 是 `[]vData.Visualdevice` | 零值锁复制 | 元素由 `getVisualdeviceFromDb` 新建，锁未使用 |
| `rbiotserver/api/device/device_tsl.go:251` | `result = append(result, tmpVD)` | 零值锁复制 | `tmpVD` 是新建对象，锁未使用 |
| `rbiotserver/visual/onlinestatus.go:63,74` | `json.Marshal(tmpVD)` | 零值锁复制 | 改 `json.Marshal(&tmpVD)` 即可消除；当前无运行危害 |

> 2026-12-24 复核：原 `rbEdgeServer/visualdevice/visualdevice_test.go:300` 测试专用行已随 `3ff640d` 移除。

**3. 类型设计背景**

`visualdevice/data.Visualdevice` 第一个字段是导出的 `Lock sync.RWMutex`：

```go
type Visualdevice struct {
    Lock sync.RWMutex
    // ...
}
```

- `json.Marshal(vDevice)` 会把 `Lock` 序列化成 `"Lock":{}`，现有 `vd/dev001` 文件里可见。
- `DeepCopy()` 刻意不复制 `Lock`，只复制业务字段；这是正确的。
- 但任何 `Visualdevice` 值拷贝都会连带复制锁；当前靠“只在新对象上拷贝”的约定避免事故，属于脆弱设计。

##### 2026-11-05 10:46 — 决策：只登记，不修复

**决策台账**

**D1 只登记缺陷，不修复（2026-11-05，采纳）**

依据：用户明确要求“等级为缺陷就可以，不需要修复”；当前优先处理 edge 慢链取证。
被否：

- 立即改 `QueryVisualdevice` 返回指针/ DTO；
- 立即重构 `Visualdevice` 的 `Lock` 字段。

失效条件（任一出现时复查）：

- `go vet` 进入 CI 门禁并阻断构建；
- 出现 `sync: Unlock of unlocked mutex` / `RWMutex` 相关 panic；
- race detector 命中 `Visualdevice` 锁字段；
- 需要把 `QueryVisualdevice` 的返回值用于加锁或并发写。

**验收标准**

- [x] `go vet` 证据与代码行号记录完整。
- [x] 风险分级明确：活锁复制 vs 零值锁复制。
- [x] 与 edge 慢链的关系写清，避免误归因。
- [x] 用户拍板暂不修复，记录决策与复查触发条件。

##### 2026-11-05 10:49 — 代码逻辑：安全路径与活锁复制

**代码逻辑**

```mermaid
flowchart TD
  subgraph CACHE["缓存层：只存指针"]
    M[("visualDeviceCacheMap<br/>sync.Map")]
    V["*vData.Visualdevice<br/>Lock 已使用"]
    M -->|"Load / Store"| V
  end

  subgraph SAFE["安全读取：只复制业务字段"]
    V -->|"RLock + GetVisualdeviceDto"| DTO["GetVisualDevicesDto<br/>→ []VisualdeviceDto"]
    V -->|"返回指针"| PTR["GetVisualDevices<br/>→ []*Visualdevice"]
    V -->|"显式跳过 Lock"| CP["DeepCopy<br/>→ 新对象（新锁）"]
  end

  subgraph BAD["活锁复制：真实违规"]
    V -->|"RLock"| Q["QueryVisualdevice"]
    Q -->|"append(result, *visualdevice)"| APP["[]Visualdevice<br/>复制已使用 RWMutex"]
    APP -->|"json.Marshal(vd)"| IMPL["QueryVisualdeviceImpl<br/>HTTP 响应含 Lock:{}"]
  end

  subgraph ZERO["零值锁复制：vet 警告，当前低风险"]
    DB["getVisualdeviceFromDb<br/>新建 tmpVD"] -->|"append"| SL["[]Visualdevice<br/>零值锁"]
    SL -->|"range vsList2"| QTSL["queryDeviceTsl<br/>零值锁复制"]
    NEW["NewVisualDevice2<br/>新建 tmpVD"] -->|"json.Marshal(tmpVD)"| JM["零值锁复制"]
  end

  subgraph DISK["JSON 边界"]
    UPD["UpdateVisualDeviceData<br/>Lock → json.Marshal → writeVisualdevice"] -->|"写 vd 文件"| FILE["vd 文件<br/>Lock:{}"]
    FILE -->|"loadVdtoFromFile<br/>Unmarshal 到零值 tmpVD"| M
  end
```

##### 2026-11-05 11:55 — 业务链路时序

**请求链路（时序）**

```mermaid
sequenceDiagram
  autonumber
  participant E as rbEdgeServer<br/>newVisualDevice
  participant R as rbEdgeServer<br/>getRemoteVisualdevice
  participant H as rbiotserver<br/>queryVisualdevice
  participant I as QueryVisualdeviceImpl
  participant Q as visual.QueryVisualdevice
  participant C as visualDeviceCacheMap
  participant V as Visualdevice 对象
  participant J as json.Marshal

  E->>R: 本地 vd 缺失 / 定期刷新
  R->>H: POST /api/query/visualdevice ["dev001"]
  H->>I: 转发
  I->>Q: deviceNames
  Q->>C: Load("dev001")
  C-->>Q: *Visualdevice
  Q->>V: RLock()
  Q->>Q: append(result, *visualdevice)
  Note over Q: 复制整个 Visualdevice，包括已使用的 RWMutex
  Q->>V: RUnlock()
  Q-->>I: []Visualdevice（含 Lock 副本）
  I->>J: json.Marshal(vd)
  J-->>R: JSON（Tsl / LastDataMap / Lock:{}）
  R->>E: Unmarshal 到 []Visualdevice
  E->>E: 写 vd 文件 / 更新本地缓存
```

链路说明：

1. edge 的 `newVisualDevice` 发现本地 `vd` 文件缺失，调用 `getRemoteVisualdevice`。
2. `getRemoteVisualdevice` 向中央 `POST /api/query/visualdevice`，请求体是设备名数组。
3. 中央 `queryVisualdevice` 转发到 `QueryVisualdeviceImpl`。
4. `QueryVisualdeviceImpl` 调 `visual.QueryVisualdevice`。
5. `QueryVisualdevice` 对每个设备 `visualDeviceCacheMap.Load`，然后 `RLock`。
6. `append(result, *visualdevice)` 复制整个 `Visualdevice`，**锁复制就发生在这一步**。
7. `QueryVisualdeviceImpl` 对返回值 `json.Marshal`，响应里包含 `Tsl`、`LastDataMap` 和 `"Lock":{}`。
8. edge 反序列化为 `[]vData.Visualdevice`，再写本地 `vd` 文件/更新本地缓存。

已知其它消费方：`center-server` 每日批量 100 取 `EdgeServername` 和 `LastData.device_type`；`cmd/replay-verify` 对比 `Tsl`/`Alert`/`LastDataMap`，`Lock` 在黑名单中忽略。

读图要点：

- **安全路径**：缓存里存的是 `*vData.Visualdevice`；`GetVisualDevicesDto` 在 `RLock` 内只复制业务字段到 `VisualdeviceDto`，`GetVisualDevices` 直接返回指针，`DeepCopy` 显式不复制 `Lock`。
- **活锁复制**：`QueryVisualdeviceImpl → QueryVisualdevice → visualDeviceCacheMap.Load → RLock → append(result, *visualdevice) → RUnlock`；`append` 把缓存中已使用的 `RWMutex` 一起复制进返回值，随后 `QueryVisualdeviceImpl` 只做 `json.Marshal`。
- **零值锁复制**：`getVisualdeviceFromDb` 新建 `tmpVD` 后 append、`queryDeviceTsl` range `[]Visualdevice`、`NewVisualDevice2` 对 `tmpVD` 做 `json.Marshal`；锁尚未使用，当前运行风险低，但 `go vet` 会报。
- **JSON 边界**：`Visualdevice.Lock` 是导出字段，`UpdateVisualDeviceData` 在锁内 `json.Marshal` 后写 `vd` 文件，文件里会出现 `"Lock":{}`；`loadVdtoFromFile` 目前反序列化到零值 `tmpVD`，所以没有把锁状态写回活对象。

##### 2026-11-05 11:59 — 本地 vd 文件分析

**本地 vd 分析**

`vd` 是 edge 本地的 visualdevice 设备模型缓存目录，不是权威数据源：

- 常量：`rbEdgeServer/data/dir.go` → `VisualdeviceDtoDirName = "vd"`
- 容器路径：`/usr/local/edgeserver/vd/<设备名>`
- 仓库本地路径：`rbEdgeServer/vd/`
- 每设备一个 JSON 文件，内容基本是完整的 `vData.Visualdevice`：`Tsl`、`LastData`、`LastDataMap`、`Alert`、`Status`、`EdgeServername` 等；当前还会带 `"Lock":{}`。

```mermaid
flowchart LR
  C["中央 /api/query/visualdevice"] --> R["getRemoteVisualdevice"]
  R --> N["newVisualDevice"]
  N -->|"首次/缺失时写"| W["writeVisualdevice"]
  U["UpdateVisualDeviceData<br/>持设备锁 + 每条数据"] -->|"json.Marshal 整个对象"| W
  P["updateDevcieVdtoFromRemote<br/>定期刷新"] --> W
  W --> V[("vd 文件<br/>每设备一个")]
  V -->|"启动扫描"| L["loadVdtoFromFile"]
  L -->|"TSL 非空才加载"| M[("visualDeviceCacheMap")]
```

**文件内容与作用**

| 内容 | 作用 | 当前写入频率 |
|---|---|---|
| `Tsl`（物模型） | edge 解析/路由设备消息所需；新设备首次从中央拉取 | 每条数据都随整个对象重写 |
| `ProductOwner` / `GatewayDevicename` / `Type` | 设备归属、网关、类型 | 每条数据都写 |
| `LastData` / `LastDataMap` | 最近一次上报数据；重启后可恢复最近值 | 每条数据都写 |
| `Status` / `LastOnlineTime` | 运行状态；`loadVdtoFromFile` 加载后会强制改成离线 | 每条数据都写 |
| `Alert` / `MoniterProperies` | 告警/监控属性定义 | 每条数据都写 |
| `Lock` | 业务不需要，序列化成 `"Lock":{}` | 每条数据都写 |

**为什么写文件**

1. **重启恢复**：`loadVdtoFromFile` 启动时扫描 `vd/`，把模型加载回 `visualDeviceCacheMap`，避免每台设备都等中央接口。
2. **中央不可用兜底**：`getRemoteVisualdevice` 只有 1.5s 超时；本地有 `vd` 可先解析/路由设备消息。
3. **新设备只远程拉一次**：`newVisualDevice` 先查 `vd/<device>`，没有有效 TSL 才调中央。
4. **最近数据快照**：`LastData` / `LastDataMap` 写回后，重启能恢复最近值。

**为什么每条数据都写**

当前实现是：

```text
UpdateVisualDeviceData
  → 持设备锁
  → SetLastData
  → json.Marshal(vDevice)   // 整个对象，含 Tsl
  → writeVisualdevice       // 覆盖写 vd/<device>
  → 解锁
```

这带来两个问题：

- `Tsl` 基本不变，却每条数据都重写整个文件；
- 文件写在设备锁内，磁盘慢/满时会拉长锁持有时间，进而阻塞 `GetVisualDevicesDto` 的 lookup。这是慢链的候选原因之一。

**它算缓存吗**

算“本地缓存/快照”，但不是普通缓存：

- 没有 TTL、没有淘汰；
- 删除设备时不会主动删 `vd` 文件，可能残留；
- `writeVisualdevice` 是 `O_TRUNC` 后直接写，不是原子替换；崩溃可能留下半截 JSON，启动时该文件会被跳过；
- 当前边缘 1.7.0 的 `install_edge.sh` 只挂载 `configs`、`logs`、`last-read-position.txt`，**没有挂 `vd`**；容器重建后 `vd` 会丢，和 Dockerfile 注释的“应 volume 挂载”不一致。

##### 2026-11-05 14:28 — vd 与锁复制/慢链的关系

**与锁复制/慢链的关系**

- `vd` 文件里的 `"Lock":{}` 是 `Visualdevice.Lock` 导出字段被 JSON 序列化的结果；`loadVdtoFromFile` 目前反序列化到零值 `tmpVD`，所以没有把锁状态写回活对象。
- `UpdateVisualDeviceData` 在设备锁内写 `vd`，是慢链候选 C（文件写/磁盘）的落点。
- 如果要减少锁持有时间，方向不是“删掉 vd”，而是把模型写与最近数据写拆开，并移出设备锁；这需要先确认 `LastData` 是否真的需要重启恢复。

##### 2026-11-05 14:29 — 结果、危害与遗留

**结果**

**已确认**

- 生产代码有 4 处 `go vet` copylocks 代码位置（共 5 条警告），均在 `rbiotserver`；原 `rbEdgeServer` 测试告警已随 `3ff640d` 移除（2026-12-24 `go vet` 实测）。
- 其中唯一“复制已使用锁”的是 `rbiotserver/visual/query.go:74`。
- `rbEdgeServer` 慢链路径（`GetVisualDevicesDto` / `SendDeviceStateChangeSSEEvent` / `VisualdeviceHeart`）全部通过 `*vData.Visualdevice` 指针访问缓存，没有复制活锁。
- `rbiotserver` 是中央服务独立进程，锁复制问题不解释 edge 的 `rulego.send` pre-RPC gap。

**危害说明**

`sync.Mutex` / `sync.RWMutex` 在第一次使用后禁止复制，因为复制会带走内部状态（等待队列、信号量、reader 计数等）：

1. **互斥失效**：原锁和副本各自独立，两个 goroutine 可能同时进入本应互斥的临界区，导致数据竞争或结构损坏。
2. **复制时状态不一致**：在 `RLock` 期间复制，副本可能带着非零 reader 计数；如果之后对副本 `Lock`，可能永久阻塞；对副本 `Unlock` 可能触发 `sync: Unlock of unlocked mutex`。
3. **数据竞争**：复制 `atomic.Int32` 等字段时若其他 goroutine 正在增减 reader 计数，race detector 会报竞争。
4. **死锁/锁泄漏**：副本的等待者与原锁状态脱节，可能出现原锁永不释放或唤醒错误等待者。
5. **序列化污染**：导出的 `Lock` 字段被写进 JSON（`"Lock":{}`）；若反序列化到活对象，会把锁清零，后果与复制相同。
6. **CI 噪声**：`go vet` copylocks 警告；若进入门禁会阻断构建。

具体到 `QueryVisualdevice`：

- 复制发生在 `RLock` 内，副本带着已使用的 `RWMutex` 状态；随后只做 `json.Marshal`，没有对副本加锁，所以**当前直接 panic/死锁概率低**；
- 但复制本身是数据竞争风险（reader 计数可能被其他 goroutine 修改），且返回值一旦被用于加锁就是明确的未定义行为；
- 正确做法是返回 `[]*vData.Visualdevice` 或在锁内构造 DTO；本轮不修。

零值锁复制（`device_tsl` / `onlinestatus`）：

- 复制发生在锁第一次使用之前，按 Go 文档技术上可用；
- 当前主要危害是 `go vet` 噪声与“以后有人拿副本加锁”的潜在风险；
- `json.Marshal(tmpVD)` 改成 `&tmpVD` 可消除警告，但本轮不修。

**遗留 / 下一步**

- 不修复；按 D1 决策保留，未完成，继续跟踪复查触发条件。
- 复查触发条件见 D1 失效条件。
- 若未来要修，优先顺序：
  1. `QueryVisualdevice` 返回指针或 DTO（最小改动，消除唯一活锁复制）。
  2. `Visualdevice.Lock` 加 `json:"-"`，避免锁字段进入 vd 文件。
  3. 评估是否把 `Lock` 改为未导出字段 + 方法封装（影响面大，单独任务）。

**来源**

- `go vet ./...`（2026-11-05，rbiotserver 工作区）
- `rbiotserver/visual/query.go:63-78`
- `rbiotserver/api/device/device_tsl.go:89-98, 237-252`
- `rbiotserver/visual/onlinestatus.go:41-82`
- `rbEdgeServer/visualdevice/visualdevice_test.go:294-300`（原测试告警，已随 `3ff640d` 移除）
- `visualdevice/data/visualdevice.go:10-68`（`Visualdevice` / `DeepCopy`）
- Go `sync` 包文档：Mutex/RWMutex 不得在首次使用后复制
- 关联但独立：`tracking/rulego-send-ruleserver-慢链取证.md`

### T2 TXSQL 字符序冲突：4 对大小写设备名撞 uk_t_device_name

#### 目标

- 记录并收口 TXSQL（MySQL 8.x 同）`utf8mb4_0900_ai_ci` 与 openGauss/PG 大小写敏感不一致导致的唯一键冲突（F1）。

#### 验收标准

- 生产 TXSQL 能完整承接现有设备/license 数据，且唯一键语义明确（与 PG 一致，或有据可查地接受差异）。

#### 决策台账

##### D1 回放阶段跳过闲置身份（2026-10-10，采纳）

- 依据：4 对仅大小写不同的设备名中，每对一个闲置直连身份（空 lastdata、无数据、3/4 无授权）+ 一个活跃网关身份；引用面 t_forever/t_forever_data/tree 为 0。
- 动作：`basecopy -skip` 跳过 4 个闲置身份，其余 4247 行照拷；生产治理与 repo DDL 是否改 `utf8mb4_bin` 另行拍板。
- 被否：照现 DDL 全量拷贝（TXSQL 直接 1062 拒绝 4 对）。
- 失效条件：生产决定注销闲置身份，或 DDL 改为 `utf8mb4_bin`。

##### D2 生产方案（待拍板）

- 方案 A：name-UK 列改 `utf8mb4_bin`，保持 PG 大小写敏感语义；需评估 LIKE/排序/索引影响，同步 `initdb/txsql/init.sql` 与 repo DDL 常量，补 4 对设备可共存的回归。
- 方案 B：注销/合并 4 个闲置身份，并处理 3 行 license；不改 DDL。
- 方案 C：接受差异，仅回放跳过（不推荐：生产仍会 1062）。
- 拍板前不实施。

#### 排查路径

- 现象：TXSQL 建表/回放时 `uk_t_device_name` 报 1062；openGauss 可共存 8 行。
- 机制：`utf8mb4_0900_ai_ci` 的 `ci` = case-insensitive，唯一索引比较时 `1c62f400032f` 与 `1C62F400032F` 视为同一值；openGauss/PG 大小写敏感。
- 数据画像：4 对仅大小写不同的 12 位十六进制 MAC 设备名；每对 = 同一物理设备双注册（memo 相同 / 同产品 / 注册相隔 1 小时）。
- 引用面：`t_forever` / `t_forever_data` / `tree` 引用为 0；license 除 A957 双行外其余 3 对只有活跃形态；lastdata 内部 device=大写。
- 连锁：`t_device -4`（跳过闲置身份）、`t_license -3`（3 个闲置 INSERT 被 ci 拦截；`A957d90003c9` 的 code 被同名变体覆盖）。均为 F1 连锁。
- 证据：txsql 回放验证记录 §F1（原件已清理）；`initdb/txsql/init.sql:25`；`rbstorage/dialect.go:114-122`（LikeClause 只兜底查询，不解决唯一键语义）。

#### 结果

- 回放：4247 行照拷，4 个闲置身份跳过；双端内容级一致（F1 连锁差异已对账）。
- 生产：未治理；照现 DDL 上 TXSQL 仍会拒 4 对设备。
- 当前语义：openGauss 大小写敏感；TXSQL `utf8mb4_0900_ai_ci` 大小写不敏感。
- 未验证：日维护 DROP 侧在 TXSQL 的 24h 周期行为（关联 txsql 回放验证记录，原件已清理）。

#### 遗留 / 下一步

1. 拍板 D2 方案 A/B/C。
2. 若 A：评估 collation 变更对 LIKE/排序/索引的影响；同步 `initdb/txsql/init.sql` 与 repo DDL 常量；补 4 对设备共存 + 查询语义回归。
3. 若 B：注销 4 个闲置身份，处理 A957 双行 / 3 行 license；补迁移脚本与验收 SQL。
4. 若 C：在 README / 部署文档明确“TXSQL 不接受仅大小写不同的设备名”，并保留回放跳过参数。

#### 来源

- 2026-11-04 会话（TXSQL 字符序冲突排查与回放验证）。
- 证据：`initdb/txsql/init.sql:25`；`rbstorage/dialect.go:114-122`；txsql 回放验证记录（原件已清理）。


## 相关 tracking 文档

- [rbEdgeServer 服务待办与问题台账](rbEdgeServer.md)
- [rulego.send ruleserver 慢链取证](rulego-send-ruleserver-慢链取证.md)
- [物联网服务器链路机制（跨仓速查）](物联网服务器-链路机制.md)

## 来源

- 原 `tracking/rbiotserver-visualdevice-lock-copy.md`（2026-11-05，改名为 `tracking/rbiotserver.md` 并作为 T1 待办事项）
- 原 `tracking/txsql字符序冲突.md`（2026-11-04，内容已并入 T2，原文档删除）