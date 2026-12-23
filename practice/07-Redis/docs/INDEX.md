---
title: Redis docs 目录索引
type: doc-index
tags: [索引, Redis, 踩坑记录, 速查, 持久化, 内存淘汰]
summary: Redis 文档目录索引：速查手册、踩坑记录、持久化机制、内存淘汰机制。
---

# Redis docs 目录索引

> Redis 相关学习素材：拷问素材、踩坑记录。

---

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [踩坑记录.md](踩坑记录.md) | pitfall-record | Redis | Stream, go-redis, errors.Is, redis.Nil, XReadGroup, 超时配置 | Redis Stream 实战踩坑：go-redis 错误比较、超时配置、生产环境最佳实践。 |
| [速查手册.md](速查手册.md) | reference | Redis | BigKey, 热Key, LUA, 限流, 排查命令, ziplist, skiplist, 编码转换, 淘汰策略 | Redis 速查：BigKey/热Key 排查命令、LUA 限流脚本 + 核心概念辨析（数据结构编码、RDB/AOF、淘汰策略等）。 |
| [持久化机制.md](持久化机制.md) | doc | Redis | RDB, AOF, AOF重写, appendfsync, Stream, MAXLEN, 消息可靠性 | Redis 持久化全貌：RDB/AOF/混合模式 + AOF 重写 + Stream 持久化特性 + 单节点可靠性边界与生产实践。 |
| [内存淘汰机制.md](内存淘汰机制.md) | doc | Redis | maxmemory, LRU, 淘汰策略, Stream, MAXLEN, 内存管理, allkeys-lru | Redis maxmemory 全局淘汰与 MAXLEN 单键管控的层级关系、LRU 工作原理、Stream 被淘汰风险与防护。 |
| [investigation/调查-Redis持久化断电恢复.md](investigation/调查-Redis持久化断电恢复.md) | investigation | Redis | RDB, AOF, 断电恢复, 断言验证, 6.2.6, 7.4, aof-load-truncated | 8 条 Redis 持久化断言的实证报告（investigate Mode B）：BGSAVE 期间 rename 原子性、RDB/AOF 损坏恢复行为、redis-check-aof --fix 保守截断、RDB+AOF 共存 AOF 优先等。两个版本行为一致。 |
| [../01-Stream/README.md](../01-Stream/README.md) | note | Redis | Stream, XADD, XREADGROUP, 消息队列 | Redis Stream 数据模型与常用命令笔记。 |
| [../持久化/Redis_持久化.md](../持久化/Redis_持久化.md) | investigation | Redis | RDB, AOF, 断电恢复, 6.2.6, 7.4, 实验 | Redis 6.2.6 vs 7.4 RDB/AOF 持久化与断电恢复对比实验（含 `持久化/` 下脚本与 data 目录）。 |

---

## 使用场景

| 场景 | 用什么 |
|------|--------|
| 开发中踩坑，复盘记录 | 踩坑记录 |
| 查排查命令、Lua 脚本 + 核心概念辨析 | 速查手册 |
| 理解持久化机制（AOF/RDB/重写/可靠性） | 持久化机制 |
| 理解内存淘汰/MAXLEN/Stream 防护 | 内存淘汰机制 |
| 验证持久化断言/对比 6.2.6 vs 7.4 实证行为 | investigation/调查-Redis持久化断电恢复 |
| Stream 数据模型与常用命令 | 01-Stream/README |
| 持久化实验（6.2.6 vs 7.4 断电恢复对比） | 持久化/Redis_持久化 |
