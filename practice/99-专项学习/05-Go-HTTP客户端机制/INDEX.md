---
type: doc-index
tags: [专项学习, Go, http.Client, 超时, 连接池, TCP]
summary: http.Client 超时机制、连接池、goroutine 生命周期、TCP 握手/RST 的完整辨析，以日志上报代码为研究样本。
---

# 05-Go-HTTP客户端机制

> 研究样本：日志上报代码（http.Client + sync.Pool）。围绕该代码展开 HTTP 客户端超时、连接池、goroutine 生命周期与 TCP 层原理的完整辨析。

| 文档 | 核心内容 | 关键 Tags |
|------|----------|-----------|
| [01-http-client机制.md](01-http-client机制.md) | 故障场景行为、Timeout 工作机制、DialContext 辨析、goroutine 生命周期、KeepAlive 三概念、代码隐患 | Go, http.Client, Timeout, DialContext, 连接池, RST, KeepAlive |
