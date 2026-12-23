---
title: MySQL 自增列（AUTO_INCREMENT）
type: doc
domain: MySQL
tags: [MySQL, 自增列, AUTO_INCREMENT, TRUNCATE, LAST_INSERT_ID]
summary: MySQL AUTO_INCREMENT 表级计数器机制：核心行为、TRUNCATE 重置、手动插值自动调整、并发安全。
---

# MySQL 自增列（AUTO_INCREMENT）

> AUTO_INCREMENT 是 MySQL 的表级自增机制，本质是**表级计数器**——每张表独立维护，不属于数据库对象。

---

## 核心行为

| 行为 | 表现 |
|------|------|
| 手动插大值后，下一个自动值 | 从 `max(id)+1` 继续 |
| `TRUNCATE` 后 | 重置为 1 |
| 获取最后插入的 ID | `LAST_INSERT_ID()` |
| 多个表共享同一个计数器 | ❌ 每个表独立 |
| 并发安全性 | 会话隔离 |

## 示例

```sql
CREATE TABLE t (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(50));
INSERT INTO t (val) VALUES ('a'), ('b');          -- id: 1, 2
INSERT INTO t (id, val) VALUES (100, 'manual');    -- 手动插 100
INSERT INTO t (val) VALUES ('next');
-- id: 1, 2, 100, 101 ✅（从 max(id)+1 继续）

TRUNCATE t;
INSERT INTO t (val) VALUES ('after_trunc');
-- id = 1 ✅（重置）
```

---

## 与 openGauss 对比

| 行为 | MySQL AUTO_INCREMENT | openGauss SERIAL |
|------|---------------------|------------------|
| 底层机制 | 表级计数器 | 独立数据库对象（sequence） |
| 手动插大值后 | max(id)+1 | 序列不推进 |
| TRUNCATE | 重置为 1 | 不重置 |
| 多表共享 | ❌ | ✅（CREATE SEQUENCE） |

> 迁移到 openGauss 时的核心坑点见 [og-通用-自增序列.md](../../openGauss/docs/og-通用-自增序列.md)。
