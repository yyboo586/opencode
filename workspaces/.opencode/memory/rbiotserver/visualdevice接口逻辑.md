---
title: visualdevice 接口逻辑
type: knowledge
topic: rbiotserver-visualdevice-interface
status: 现行
date: 2026-08-28
updated: 2026-11-04
repo: rbiotserver
summary: 内存缓存、TSL 加载与 last_data 回写链路
---

# visualdevice 接口逻辑

> 2026-11-24 随本仓 memory/ 迁回工作区 `memory/rbiotserver/`。

## 一、接口与数据源

`/api/query/visualdevice` 返回的是 **内存缓存** `visualDeviceCacheMap`（sync.Map，visual/visualdevice.go:54），**不直读数据库**。

- 该接口承载两类校验工具：`keys-compare`（LastDataMap key 集合 + value）、`fields-compare`（白名单静态字段归一化）
- DB 侧事实由 `verify-device` 直查 `t_device` 独立覆盖——**接口线（内存）与 DB 线（落库）是两条独立事实线，互不可替代**：
  - 内存=逐消息实时演进；DB=周期采样快照（见 §五），两者**可以不一致**（P7 类差异即此）

## 二、缓存生命周期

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

## 三、TSL 加载链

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

## 四、SetLastData 属性转换

入口 `visualdevice/data/setLastData.go` `SetLastData`：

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

## 五、DB 回写（t_device.last_data）

唯一写点：`writeLastDataToDb`（visual/visualdevice.go:138），60s ticker 遍历缓存回写 status/last_online_time/last_data，两道门槛：

```
门槛①：Status == DeviceOffline → 跳过（设备离线后永久不再写 → DB 值冻结）
门槛②：距 LastOnlineTime 超过 120s → 跳过（"两分钟无新数据不再写库"）
```

- DB 值 = **最后一次通过两道门槛的 tick 采样到的缓存瞬时快照**
- 语义差异：内存是逐消息实时（直播），DB 是周期采样 + 离线冻结——两侧实例 ticker 相位独立，可能采到不同间隙，故**内存一致 ≠ DB 一致**（`device.diff` 的活性差异即此机制，非迁移缺陷）

## 六、校验工具分工

| 工具 | 数据源 | 验证维度 |
|------|--------|---------|
| keys-compare | `/api/query/visualdevice`（内存线） | LastDataMap key 集合双向 setdiff（P1 强断言）+ value（P2） |
| fields-compare | 同上 | 白名单静态字段归一化 |
| verify-device | t_device / device collection（DB 线） | status/version/last_data 终态 |
| consume-order | 录制文件 + run.log visual-cache 序列 | 到达序 vs 双侧消费序 |

## 文档索引

- 校验原则 P1-P9：`cmd/replay-verify/README.md`
- 回环链路（return/rb）：`MQTT消息处理逻辑.md`