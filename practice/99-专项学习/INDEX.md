---
title: 专项学习索引
type: doc-index
tags: [专项学习, 索引, Linux, fd, VFS, page cache, Go, io]
summary: 按专题组织的学习内容索引，每个专题为独立子目录。
---

# 专项学习索引

| 专题目录 | 核心内容 | 关键 Tags |
|----------|----------|-----------|
| [01-Go-IO 学习](01-Go-IO/01-IO学习.md) | io 接口族、核心 API、os 联动、练手任务 | Go, io, os, 标准库, 接口 |
| [02-Docker持久化 学习](02-Docker持久化/01-学习指南.md) | mount 基础、数据卷三大类型、Redis/openGauss 持久化实战、VOLUME 底层语义 | Docker, 数据卷, 持久化, mount, VOLUME |
| [03-时区 学习](03-时区/03-核心概念.md) | 时区核心概念、Go time.Time 构造、Parse 陷阱、MySQL 端到端、全景状态转换 | 时区, UTC, time.Time, MySQL, DSN |
| [04-Go接口底层结构 学习](04-Go接口底层结构/04-接口底层结构.md) | eface / iface / itab 内存布局、nil 接口陷阱、装箱开销、方法集规则 | Go, interface, iface, eface, itab, 底层结构 |
| [05-Go-HTTP客户端机制 学习](05-Go-HTTP客户端机制/01-http-client机制.md) | http.Client 故障行为、Timeout 机制、DialContext 辨析、goroutine 生命周期、KeepAlive 三概念、代码隐患 | Go, http.Client, Timeout, DialContext, 连接池, RST, KeepAlive |
| [06-gRPC流式断开感知 学习](06-gRPC流式断开感知/README.md) | stream.Context().Done() 何时触发、TCP 断开检测延迟、connectCount 缺陷复现与修复验证（bufconn 实验） | Go, gRPC, stream, context, 断开感知, bufconn, connectCount |
| [07-堆heap 学习](07-堆heap/README.md) | 堆性质与五类应用、数组存储两套下标公式、上浮/下沉对偶、Top-K 小顶堆反直觉、logrus Entry 池锚点（进行中：建堆/container-heap 未学） | Go, heap, 优先队列, Top-K, 完全二叉树, sift-up, sift-down |
| [08-唯一ID 学习](08-唯一ID/README.md) | 唯一性的六项真实约束、十种发号方案位宽/排序性/协调成本对比表、中心自增器三条代价→号段推导（跳号 vs 重复、Redis/MySQL 丢号实证）、号段=预分配摊薄（TLAB/extent/连接池同族）、严格递增与唯一的对偶、雪花位分配与时钟回拨四策略、rblogclient 简化雪花 + UUIDv7 traceId 对照（进行中：InnoDB 页分裂/Leaf 双号段/step 定量/monotonic clock 未学） | unique-id, 雪花, Snowflake, UUIDv7, ULID, 号段, 预分配, 摊薄, TLAB, 时钟回拨, workerId, 聚簇索引, CAP |
