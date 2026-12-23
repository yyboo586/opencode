---
title: 11-Go 目录索引
type: doc-index
tags: [索引, Go, io, interface, http.Client, gRPC, 标准库]
summary: Go 语言与标准库专题索引：Go IO、接口底层结构、http.Client 机制、gRPC 流式断开感知与 lab。
---

# 11-Go 目录索引

> Go 语言与标准库专题（原 `99-专项学习` 中的 Go 类专题按领域归并于此）。

| 专题目录 | 核心内容 | 关键 Tags |
|----------|----------|-----------|
| [01-Go-IO](01-Go-IO/01-IO学习.md) | io 接口族、核心 API、os 联动、bufio/io.Copy 包装器、练手任务 | Go, io, os, 标准库, 接口, bufio, 零拷贝 |
| [02-Go接口底层结构](02-Go接口底层结构/04-接口底层结构.md) | eface / iface / itab 内存布局、nil 接口陷阱、装箱开销、方法集规则 | Go, interface, iface, eface, itab, 底层结构 |
| [03-Go-HTTP客户端机制](03-Go-HTTP客户端机制/INDEX.md) | http.Client 故障行为、Timeout 机制、DialContext 辨析、goroutine 生命周期、KeepAlive 三概念、代码隐患 | Go, http.Client, Timeout, DialContext, 连接池, RST, KeepAlive |
| [04-gRPC流式断开感知](04-gRPC流式断开感知/README.md) | stream.Context().Done() 何时触发、TCP 断开检测延迟、connectCount 缺陷复现与修复验证（bufconn 实验） | Go, gRPC, stream, context, 断开感知, bufconn, connectCount |

## lab

| 目录 | 内容 |
|------|------|
| [lab/demo01](lab/demo01/) | Go 树节点练习（`Root` / `GetChildren` / `SetParent` 防环与重挂），`go test ./...` 运行 |
