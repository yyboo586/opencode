---
name: 存储机制与collection业务
description: 14 collection 的写入路径/触发点/落库方式 + 双轨落库机制（高频消息只改内存+60s回写 / 低频事件直接落库）。回答"数据写到哪里、为什么这么写"。
type: reference
---

# 存储机制与 collection 业务

> 2026-08-17 会话从源码实读梳理。与 `架构与消息流.md`（拓扑）、`mqtt-hook处理链路.md`（入口分流）互补。

## 一、双轨落库机制（核心）

不是"只缓存不落库"，是**双轨**：

| 消息类别 | topic | 落库方式 | 代码位置 |
|---------|-------|---------|---------|
| **高频 data 消息**（设备上报，占 71%） | `v1/gateway/{cid}/data` | **只更新内存**（visualDeviceCacheMap），60s 回写 t_device 兜底 | updatedata.go:53 设 Status/内存；visualdevice.go:138 writeLastDataToDb 60s 回写 |
| **低频 connect/disconnect** | `v1/gateway/{cid}/connect`、`/disconnect` | **直接落库** + 内存更新 | device_online_job.go:70/168、device_disconnect_job.go:83/95、device_connected_job.go:94 |
| **低频 event/response** | `v1/gateway/{cid}/event`、`/attributes/response` | 只更新内存（同 data） | normalMessage（device_online_job.go:222） |

### 设计意图（为什么双轨）

- data 消息最高频（每台几秒一条）→ 每条直接 UPDATE 数据库压力大 → 只改内存（接口实时读内存保证查询快），60s 回写保证最终一致
- connect/disconnect 低频但状态重要 → 直接落库保证状态及时
- 丢失窗口：进程崩溃时内存里最后 <60s 的 data 更新未回写（丢失的是"值"不是"记录"，设备续报很快追回）
- **这是原设计（Mongo 版 86fbc68 同样机制），迁移未改变行为**——verify 对照组两版差异模式一致即证据

## 二、各 collection 写入路径（静态字段全部直接落库，无缓存延迟）

| collection | 业务逻辑 | 写触发点 | 落库方式 |
|-----------|---------|---------|---------|
| **t_device** | 设备 CRUD + 在线状态 + 警报 + 版本 | 设备消息（connect/disconnect/data）+ API（新建/修改/删除/警报，devices/0*.go） | 状态字段双轨；Alert/version/CRUD 直接落库 |
| **t_tsl** | 物模型（属性/事件/服务） | API 保存/删除（tsl/handler.go:31-101） | 直接落库 |
| **t_product** | 产品管理 | API CRUD（prd/0new.go:88、0modify.go:63、0del.go:52） | 直接落库 |
| **t_mqtt_message** | 设备消息历史 | 每条 MQTT 消息经拦截器落库（worker/job/0save_db_job.go:96） | 直接落库 |
| **t_log** | 系统日志 | logrus hook 直接写（services/services.go:175 SetStorageHook） | 直接落库 |
| **t_fireware** | 固件管理 | API CRUD | 直接落库 |
| **t_forward** | 转发规则 | API CRUD | 直接落库 |
| **t_license** | 设备授权 | 导入 API（license/import_license.go:154/171） | 直接落库 |
| **t_mqtt_user/t_mqtt_acl** | MQTT 认证/ACL | 设备新建/删除同步（devices/0new.go:196+、0delete.go:81/95） | 直接落库 |
| **t_forever/t_forever_data** | 永久数据 | forever_save API（devices/0forever_save.go:78/88） | 直接落库 |

## 三、写路径关键细节

- **消息落库唯一入口**：拦截器第 3 步（Intercept/server.go，先落库再转发——grpc 转发失败不影响落库）
- **设备状态双写**：事件触发直接 UPDATE t_device + 60s 回写兜底
- **last_data 落库来源**：内存 LastDataMap 的 60s 序列化快照（writeLastDataToDb 回写），非实时全量；LastDataMap 本身不落库、启动不还原（dump 全量只回填 last_data 字符串）
- **Alert 落库**：devices/0alert.go:147/203/558 UpdateAlertByID（直接写 t_device.json_data.alert）
- **version 落库**：消息含 version 时直接 UPDATE（0save_db_job.go:79）
- **直连设备**：`v1/device/{cid}/data` 等 topic，同 data 消息只更新内存
