---
name: mqtt-hook处理链路
description: EMQX hook 接收 mqtt 消息后的完整处理链路（19 hook → OnMessagePublish 8 路分流 → 拦截器 12 步）+ 本地 bypass 测试数据实测统计。
metadata:
  type: reference
  scope: exhook / Intercept / worker 消息处理管线
  created: 2026-08-15
---

# MQTT 消息 hook 处理链路分析

> 来源：2026-08-15 会话分析（代码锚点 + 本地 t_mqtt_message 26 万条 bypass 测试数据实测统计）。
> 用途：接口差分验证（Phase 2）的判定基准；mqtt 页数据完整性排查。

## 一、入口：EMQX 19 个 hook，只有 6 个有实际逻辑（exhook/exhook_gao.go:80 OnProviderLoaded）

| hook | 处理函数 | 实际动作 |
|------|---------|---------|
| client.authenticate | OnClientAuthenticate | 查 t_mqtt_user 校验 md5(salt+password)，失败放行默认流程 |
| client.connected | OnClientConnected | 落库 type=5 + 设备在线 job + bypass 转发 |
| client.disconnected | OnClientDisconnected | 落库 type=7 + 设备离线 job + bypass 转发 |
| client.subscribe | OnClientSubscribe | 落库 type=2 |
| client.unsubscribe | OnClientUnsubscribe | 构造消息但**不落库**（疑似死代码） |
| message.publish | OnMessagePublish | 核心链路（见下） |
| 其余 13 个 | — | 空实现，仅计数 |

## 二、OnMessagePublish 按主题 8 路分流（exhook_gao.go:295-594）

```
v1/rb/forget                 → 丢弃
v1/rbruleserver/data         → RuleGoDataJob
mqtt/message/return/rb*      → 拦截器回发消息替换回发
mqtt/message/return/bypass/* → pass 重回，goto ForBypass 重入管线
mqtt/edgeserver/forwordmessage          → 按 MessageType 分派 5 种（发布/连接/断开/订阅/退订）
mqtt/edgeserver/forwordmessage/compress → 同上（zstd 解压）
RepublishFlag 前缀           → 去前缀回发
其余（普通设备消息，实测 99.4%）→ processInterceptorMessage → 投 5 个 job：
    intercept.InterceptorServer（拦截器主链路）
    EdgeForwardMessageJob（edge 设备转发）
    BypassDataJob（bypass 客户端在线才投）
    StreamsJob（流式计算，排除 v1/iot/streams）
    RuleGoJob（规则引擎）
```

## 三、拦截器主链路 12 步（Intercept/server.go:75-292，唯一的落库点）

1. 系统用户（`system_user` 前缀）→ 直接回发，**不落库**
2. 系统应用主题（systemTopic 配置）→ 同上
3. **落库** → t_mqtt_message（type=1）
4. DeviceOnline（设备在线状态刷新）
5. **license 未授权 → 拦截 return**（实测 0.6% 消息死在这）
6. 心跳检查 DeviceHeart → 心跳 return
7. PowerMeterJob（电量计量转发）
8. FindByDeviceName 查产品（缓存 miss 才查库）
9. DeviceOnlineTest（在线调试数据）
10. 非 attributes 主题 → ForwardDataJob 转发数据服务（attributes 是控制消息不转）
11. attributes 主题 → 写"控制消息"日志
12. 执行产品 Lua 脚本 → 结果 sendmqtt 回发 EMQX

## 四、实测数据统计（2026-08-15 本地 bypass 测试数据，26 万条）

**消息类型**（t_mqtt_message.type）：

| type | 含义 | 数量 | 占比 |
|------|------|------|------|
| 1 | 发布 | 259440 | 99.5% |
| 4 | 连接 | 918 | 0.35% |
| 5 | 已连接 | 222 | 0.09% |
| 2 | 订阅 | 175 | 0.07% |
| 7 | 离线 | 29 | 0.01% |

**type=1 的主题分布**（2 万条采样）：

| 主题 | 占比 | 处理路径 |
|------|------|---------|
| v1/gateway/{gw}/data | 69.8% | 设备数据 → 拦截器全链路 |
| v1/gateway/{gw}/event | 27.1% | 事件/心跳 ping |
| v1/gateway/{gw}/attributes | 2.5% | 控制消息（不转 dataserver，写"控制消息"日志） |
| heartbeat | 0.55% | 本地模拟客户端 `iot_mqtt_local_iot_general3_*`，DeviceName 为空 |
| v1/device/{id}/data | 0.02% | 直连设备 |

**处理分支执行频率**（t_log 分布，各分支证据）：

| 日志 | 数量 | 对应分支 |
|------|------|---------|
| 发送电量计量数据失败 | 251855 | PowerMeterJob——本地 powermeter grpc 不可用，97% type1 消息走到这步失败 |
| 转发 DataServer 消息出错 | 186217 | ForwardDataJob——本地 dataserver grpc 不可用 |
| 发送 rulego 数据失败 | 65731 | RuleGoJob |
| 设备下线(子设备) / 上线(子设备) | 3786 / 917 | 设备状态 job |
| 控制消息 | 2526 | attributes 主题 |
| 设备未授权 | 1568 | license 拦截（0.6%） |
| exhook解码设备数据失败 | 1406 | payload 解析失败 |
| 设备报警，devicename为空 | 1406 | 报警路径 |

## 五、关键观察（验证判定基准）

1. **消息落库点只有一个**：拦截器第 3 步（系统用户/系统主题消息不落库）——验证 mqtt 页数据时只需对比拦截器过后的消息。
2. **heartbeat 主题（0.55%）DeviceName 为空**：来自本地模拟客户端而非生产设备，统计 device_name 覆盖率需排除此类。
3. **本地环境失败日志大头**（powermeter/dataserver/rulego 三个 grpc 不可用）是环境差异，不是迁移问题——失败消息**已落库**（落库在 grpc 转发之前），mqtt 页数据完整性不受影响。
4. **pass 重回消息走 ForBypass 重入**：不产生 type 分支差异，与原消息同 id 同 timestamp（date 0ms 差的来源）。

## 六、消息类型 vs topic 区分（2026-08-17 补充）

**落库的 `type` 是分类标签，不是分流依据；运行时分流靠 topic 匹配。**

| 落库 type | 含义 | 来源 hook | 主题形态 |
|-----------|------|-----------|---------|
| 1 发布 | 设备业务消息 | message.publish → 拦截器 | v1/gateway/{gw}/data、/event、/attributes |
| 2 订阅 | 设备订阅 | client.subscribe | — |
| 4 连接 | 网关连接事件 | client.connected | v1/gateway/{gw}/connect |
| 5 已连接 | 直连设备连接 | client.connected（直连） | mqtt/message/return/bypass/connect |
| 7 离线 | 设备断开 | client.disconnected | v1/gateway/{gw}/disconnect |

**topic → 处理分支（device_online_job.go:36-66 normalMessage）**：

| topic | 分支 | 落库 |
|-------|------|------|
| v1/gateway/{cid}/connect | onlineMessage（设备上线） | 直接 UPDATE t_device |
| v1/gateway/{cid}/disconnect | offMessage（设备离线 + 连带子设备） | 直接 UPDATE t_device |
| v1/gateway/{cid}/data（高频） | UpdateVisualDeviceData（只更新内存） | 60s 回写 |
| v1/gateway/{cid}/event、/attributes/response | 同 data | 60s 回写 |
| v1/device/{cid}/*（直连） | 同对应网关 topic | 同 |

**高频/低频的区分点就在 topic**：data 主题是设备上报数据（每秒级），connect/disconnect 是状态事件（低频但重要）——前者只更新内存防写库压力，后者直接落库保证状态及时（双轨机制详见 `存储机制与collection业务.md`）。

