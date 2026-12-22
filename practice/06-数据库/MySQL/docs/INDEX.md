---
title: MySQL docs 目录索引
type: doc-index
tags: [索引, MySQL, 踩坑记录, 速查, 自增列]
summary: MySQL 文档目录索引：速查手册、自增列、踩坑记录。
---

# MySQL docs 目录索引

> MySQL 相关学习素材：拷问素材、踩坑记录。

---

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [速查手册.md](速查手册.md) | doc | MySQL | GROUP BY, ORDER BY, 索引合并, MRR, MVCC, B+树, 锁, ICP, 命令, 配置 | MySQL 速查手册：常用命令、配置、排查 SQL + 核心概念辨析（GROUP BY、MVCC、锁机制等）。 |
| [踩坑记录.md](踩坑记录.md) | pitfall-record | MySQL | OPTIMIZE TABLE, bind-address, 磁盘空间, 连接配置, binlog | MySQL 实战踩坑：OPTIMIZE 磁盘翻倍、bind-address 仅本地、binlog 配置等真实问题。 |
| [时区与时间类型.md](时区与时间类型.md) | doc | MySQL | MySQL, 时区, DSN, loc, DATETIME, TIMESTAMP, 端到端, 跨时区 | MySQL 视角的时区与时间类型：DSN loc 参数详解、DATETIME vs TIMESTAMP 行为差异、loc 掩盖问题的根因、端到端流程图。 |
| [MySQL自增列.md](MySQL自增列.md) | doc | MySQL | MySQL, 自增列, AUTO_INCREMENT, TRUNCATE, LAST_INSERT_ID | MySQL AUTO_INCREMENT 表级计数器机制：核心行为、TRUNCATE 重置、手动插值自动调整、与 openGauss 对比。 |
| [调查-2026-06-12-JSON列空字符串.md](investigation/调查-2026-06-12-JSON列空字符串.md) | investigation-report | MySQL | MySQL, JSON, 空字符串, NULL, 数据类型校验 | MySQL JSON 列拒绝空字符串 ''（非合法 JSON），Go 代码将空字符串转 nil 存 NULL 是正确做法。 |

---

## 使用场景

| 场景 | 用什么 |
|------|--------|
| 查命令/配置/SQL 速查 + 核心概念辨析 | 速查手册 |
| 开发中踩坑，复盘记录 | 踩坑记录 |
| 时区与时间类型（DSN loc/DATETIME/TIMESTAMP） | 时区与时间类型 |
| AUTO_INCREMENT 机制 / 迁移到 openGauss 前对照 | MySQL自增列 |
