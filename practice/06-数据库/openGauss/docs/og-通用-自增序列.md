---
title: openGauss 自增序列（SERIAL / SEQUENCE）
type: doc
domain: openGauss
tags: [openGauss, 自增序列, SERIAL, BIGSERIAL, SEQUENCE, nextval, currval, TRUNCATE, GAP]
summary: openGauss 自增序列机制：SERIAL/BIGSERIAL 语法糖、三种实现方式、核心行为（TRUNCATE 不重置、手动插值不推进）、序列共享、GAP 坑点。
---

# openGauss 自增序列（SERIAL / SEQUENCE）

> openGauss（继承 PostgreSQL）的自增机制基于 **sequence（序列）**——独立于表的数据库对象。与 MySQL 的表级计数器 `AUTO_INCREMENT` 本质不同。
>
> MySQL AUTO_INCREMENT 对照见 [MySQL自增列.md](../../MySQL/docs/MySQL自增列.md)。

---

## 一、SERIAL / BIGSERIAL 是什么

`BIGSERIAL` 和 `SERIAL` 是语法糖，自动创建 sequence 并绑定默认值。

```sql
-- 写这一行：
id BIGSERIAL

-- 等效于：
id BIGINT NOT NULL DEFAULT nextval('表名_id_seq'::regclass)
```

- 自动创建一个名为 `表名_id_seq` 的 sequence
- 列类型设为 `BIGINT`（`SERIAL` 则为 `INTEGER`）
- 默认值绑定 `nextval(...)`，每次插入从 sequence 取下一个值

sequence 是**数据库对象**（独立于表存在），可以多个表共享，也支持 `currval` / `lastval` 等函数查询当前值。

---

## 二、三种实现方式

| 方式 | 说明 |
|------|------|
| `AUTO_INCREMENT`（B 兼容模式） | 最接近 MySQL，仅行存可用 |
| `SERIAL` / `BIGSERIAL` | 语法糖，自动建独立 sequence |
| `CREATE SEQUENCE + DEFAULT nextval(...)` | 手动控制，sequence 可复用、可共享 |

### 建表示例

```sql
-- ① AUTO_INCREMENT（B 兼容模式，仅行存）
CREATE TABLE t1 (id INT AUTO_INCREMENT PRIMARY KEY, val VARCHAR(50));

-- ② SERIAL（自动建 sequence）
CREATE TABLE t2 (id SERIAL, val VARCHAR(50));

-- ③ 手动 SEQUENCE（控制力最强）
CREATE SEQUENCE seq_t3_id;
CREATE TABLE t3 (id INT DEFAULT nextval('seq_t3_id'), val VARCHAR(50));
```

---

## 三、核心行为

| 行为 | `SERIAL` | `CREATE SEQUENCE` |
|------|----------|-------------------|
| 手动插大值后，下一个自动值 | 从 sequence 当前值继续（不调整） | 从 sequence 当前值继续（不调整） |
| `TRUNCATE` 后 | **不重置** | **不重置** |
| 获取最后插入的 ID | `lastval()` | `lastval()` / `CURRVAL('seq_name')` |
| 多个表共享同一个序列 | ❌ 每个 SERIAL 独立创建 | ✅ 可指定同一 sequence |
| 并发安全性 | 事务安全 | 事务安全 |

### TRUNCATE 不重置

```sql
CREATE TABLE t_demo (id SERIAL, val VARCHAR(50));
INSERT INTO t_demo (val) VALUES ('a');
TRUNCATE t_demo;
INSERT INTO t_demo (val) VALUES ('after_trunc');
SELECT * FROM t_demo;  -- id 不重置，从上次序列值继续 ⚠️
```

---

## 四、序列共享

`SERIAL` / `BIGSERIAL` 每用一次，openGauss 自动创建一个独立的 sequence。只有 `CREATE SEQUENCE + DEFAULT nextval()` 可以让多个表指向同一个 sequence。

```sql
CREATE SEQUENCE global_order_id_seq;

CREATE TABLE orders_202601 (
    id INT DEFAULT nextval('global_order_id_seq'), ...
);

CREATE TABLE orders_202602 (
    id INT DEFAULT nextval('global_order_id_seq'), ...
);

-- orders_202601 插 3 条：id = 1, 2, 3
-- orders_202602 插 2 条：id = 4, 5
-- 两个表合起来看，ID 全局唯一 ✅
```

---

## 五、GAP 行为（核心坑点）

所有基于 sequence 的自增（包括 SERIAL 和手动 CREATE SEQUENCE），都有一个共同坑点：**手动插入不会推进序列**。

```sql
CREATE TABLE t_demo (id SERIAL, val VARCHAR(50));
INSERT INTO t_demo (val) VALUES ('a'), ('b');          -- id: 1, 2
INSERT INTO t_demo (id, val) VALUES (100, 'manual');   -- 手动插 100
INSERT INTO t_demo (val) VALUES ('next');
SELECT * FROM t_demo;  -- id: 1, 2, 100, 3 ⚠️（序列不推进，后续值可能冲突）
```

> 这与 MySQL `AUTO_INCREMENT` 完全不同——MySQL 手动插 100 后下一条自动从 101 开始。

---

## 六、与 MySQL AUTO_INCREMENT 对照

| 行为 | MySQL AUTO_INCREMENT | openGauss SERIAL |
|------|---------------------|------------------|
| 底层机制 | 表级计数器 | 独立数据库对象（sequence） |
| 手动插大值后 | max(id)+1 | 序列不推进 |
| TRUNCATE | 重置为 1 | 不重置 |
| 多表共享计数器 | ❌ | ✅（CREATE SEQUENCE） |
| 获取最后插入的 ID | `LAST_INSERT_ID()` | `lastval()` / `currval('seq_name')` |
