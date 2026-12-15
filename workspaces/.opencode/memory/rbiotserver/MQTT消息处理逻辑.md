---
name: mqtt message 消息处理逻辑分析
description: exhook 消息回环机制（return/rb 三段式链路、防循环、STOP/CONTINUE 语义）。
metadata:
  type: reference
  scope: exhook / mqttclient / Intercept 回环链路
  created: 2026-08-26
---

# MQTT 消息处理逻辑分析

## exhook 消息回环机制（return/rb）

### 为什么存在

exhook 是 EMQX 的同步 gRPC 钩子，必须快速返回；拦截器（Lua/落库/查询）是重逻辑，只能异步。异步处理结果要重新注入 EMQX，就必须走回环 topic 绕开 hook 二次触发。

### 三段式链路

```
段1 exhook 同步（快）：设备消息 → OnMessagePublish 兜底 → 推异步队列 → STOP_AND_RETURN+nil 阻断原始消息
段2 拦截器异步（慢）：落库/Lua 改写 → sendmqtt.PublishMessage → mqttclient.Publish 到 return/rb
段3 exhook 再同步（快）：return/rb 分支 → 解包 EmqxMessagePO 改写 in.Message（Topic/From/Node/Payload/Qos）
                        → STOP_AND_RETURN+改写后消息 → EMQX 直接路由给订阅者
```

### 防循环

- 改写后消息直接路由，STOP_AND_RETURN 停止 hook 链，不再触发 OnMessagePublish
- 拦截器对 `system_user` 前缀 From 直接放行（Intercept/server.go:98）
- 事件消息走 `RepublishFlag` 前缀去前缀重发（exhook_gao.go:563）

### STOP/CONTINUE 语义（订阅者能否收到）

| 返回 | Message | 订阅者 | 位置 |
|---|---|---|---|
| STOP_AND_RETURN | nil | 收不到 | 兜底 exhook_gao.go:590 |
| STOP_AND_RETURN | 改写后 msg | 收到 | return/rb exhook_gao.go:352 |
| CONTINUE | msg | 收到 | edge 分支 |

关键：**Message 是否 nil 决定收不收得到**，不是 STOP/CONTINUE 本身。

### 关键代码

- 回环发布：`mqttclient/client.go:103`（Publish → ReturnTopic）
- 回环改写：`exhook/exhook_gao.go:331`（return/rb 分支）
- 拦截器放行：`Intercept/server.go:98`
- 兜底阻断：`exhook/exhook_gao.go:590`
