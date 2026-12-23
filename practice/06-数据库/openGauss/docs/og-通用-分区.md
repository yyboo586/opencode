---
title: openGauss 分区表
type: doc
domain: openGauss
tags: [openGauss, 分区表, 范围分区, 列表分区, 哈希分区, 分区键, 分区裁剪]
summary: openGauss 行存分区表：RANGE/LIST/HASH 分区语法、分区键原理、分区边界特性、主键与唯一约束。
---

# openGauss 分区表

> openGauss 行存分区表的创建语法、分区键原理与使用指南。
>
> 列存分区限制（仅支持 RANGE、PK/UNIQUE 必须含分区键等）见 [og-通用-列存指南.md](./og-通用-列存指南.md)。

---

## 1. 支持的分区类型

| 分区类型 | 语法 | 说明 |
|---------|------|------|
| 范围分区 (RANGE) | `PARTITION BY RANGE (col) ...` | 按数值/日期范围划分 |
| 列表分区 (LIST) | `PARTITION BY LIST (col) ...` | 按枚举值划分 |
| Hash 分区 | `PARTITION BY HASH (col) ...` | 按哈希值分散 |
| 间隔分区 (INTERVAL) | — | lite 版本不支持 |
| 子分区 | `PARTITION BY RANGE ... SUBPARTITION BY HASH ...` | 组合分区 |

---

## 2. 创建语法

### 2.1 范围分区

```sql
-- 父表定义
CREATE TABLE logs (
    id BIGSERIAL,
    created_at TIMESTAMP NOT NULL,
    content TEXT
) PARTITION BY RANGE (created_at);

-- 手动创建子分区（按月）
CREATE TABLE logs_2026_01 PARTITION OF logs
    FOR VALUES FROM ('2026-01-01') TO ('2026-02-01');

CREATE TABLE logs_2026_02 PARTITION OF logs
    FOR VALUES FROM ('2026-02-01') TO ('2026-03-01');

-- 添加新分区
ALTER TABLE logs ADD PARTITION logs_2026_03 VALUES LESS THAN ('2026-04-01');
```

### 2.1.1 分区边界特性：没有下界保护

> **重要**：RANGE 分区的每个子分区**只有上界（LESS THAN），没有下界保护**。

```sql
-- 创建只有 4 月的分区
CREATE TABLE logs (
    id INT,
    created_at DATE
) PARTITION BY RANGE (created_at) (
    PARTITION p04 VALUES LESS THAN ('2026-05-01')  -- 接受 < 5月1日
);
```

**实际接受的日期范围**：`(-∞, '2026-05-01')`

| 插入数据 | 结果 | 原因 |
|---------|------|------|
| 3 月数据（`2026-03-15`） | ✅ 成功 | `2026-03-15` < `2026-05-01` |
| 4 月数据（`2026-04-15`） | ✅ 成功 | `2026-04-15` < `2026-05-01` |
| 5 月数据（`2026-05-15`） | ❌ 报错 | `2026-05-15` >= `2026-05-01` |

**结论**：
- **没有下界**：比分区起始日期更早的数据也能插入
- **只有上界**：超过分区上界的数据会报错 `inserted partition key does not map to any table partition`

**正确做法**：
1. 按月分区时，创建所有历史分区 + 预建未来分区
2. 或用 `FOR VALUES FROM ... TO ...` 明确每个分区的起止边界

```sql
-- 明确起止边界，避免误解
CREATE TABLE logs_202604 PARTITION OF logs
    FOR VALUES FROM ('2026-04-01') TO ('2026-05-01');
-- 这样 3 月数据会报错，因为不在 [2026-04-01, 2026-05-01) 范围内
```

### 2.2 列表分区

```sql
CREATE TABLE users (
    id BIGINT,
    region VARCHAR(20)
) PARTITION BY LIST (region) (
    PARTITION p_north VALUES IN ('Beijing', 'Shanghai'),
    PARTITION p_south VALUES IN ('Guangzhou', 'Shenzhen')
);
```

### 2.3 Hash 分区

```sql
CREATE TABLE orders (
    id BIGINT,
    order_no VARCHAR(50)
) PARTITION BY HASH (id) PARTITIONS 4;
```

---

## 3. 分区键原理

### 什么是分区键

分区键是决定"数据去哪个分区"的判断依据。插入数据时，数据库检查分区键列的值，根据值判断属于哪个分区的范围。

### 为什么必须指定

1. **分配依据**：数据库需要知道用什么标准来分配数据
2. **范围判断**：没有列值就无法判断数据属于哪个范围边界
3. **查询优化**：查询时可根据分区键快速定位目标分区（分区裁剪）

### 分区键需要建立索引吗？

| 机制 | 作用 | 是否需要索引 |
|------|------|-------------|
| 分区裁剪 | 查询时跳过无关分区，只扫描目标分区 | 不需要索引 |
| 索引扫描 | 在分区内部快速定位具体行 | 需要索引 |

**场景建议**：
- 大范围查询（查整个分区）：不需要建索引
- 精确或小范围查询（查分区内部分数据）：建索引
- 分区键也是常用过滤条件：建索引

**一句话**：分区裁剪解决"查哪个分区"，索引解决"在分区里查哪些行"。

---

## 4. 测试验证

### 测试环境

```sql
SELECT version();
-- openGauss-lite 7.0.0-RC1

SELECT datname, datcompatibility FROM pg_database;
-- test_db: B (MySQL 兼容)
-- postgres/omm: A (Oracle 兼容)
```

### 分区键支持的数据类型

> 测试环境：openGauss lite 7.0.0-RC1

| 数据类型 | RANGE 分区键 | LIST 分区键 | HASH 分区键 |
|---------|:------------:|:-----------:|:-----------:|
| DATE | ✅ | ❌ | ✅ |
| TIMESTAMP | ✅ | ❌ | 待测 |
| INT / BIGINT | ✅ | ❌ | 待测 |
| VARCHAR | ✅ | ✅ | ✅ |
| NUMERIC | 待测 | ❌ | 待测 |

```sql
-- RANGE + TIMESTAMP
CREATE TABLE t_r_ts (id INT, created_at TIMESTAMP)
PARTITION BY RANGE (created_at) (PARTITION p1 VALUES LESS THAN ('2027-01-01'));
DROP TABLE t_r_ts;

-- RANGE + INT
CREATE TABLE t_r_int (id INT, category INT)
PARTITION BY RANGE (category) (PARTITION p_low VALUES LESS THAN (100));
DROP TABLE t_r_int;

-- HASH + DATE
CREATE TABLE t_h_date (id INT, created_at DATE)
PARTITION BY HASH (created_at) PARTITIONS 4;
DROP TABLE t_h_date;

-- LIST + VARCHAR
CREATE TABLE t_l_vc (id INT, status VARCHAR(20))
PARTITION BY LIST (status) (PARTITION p1 VALUES IN ('a','b'));
DROP TABLE t_l_vc;
```

---

## 5. 分区表主键/唯一约束 — 分区键要求

> **迁移来源**：原内容位于 `06-数据库/docs/数据库行为差异.md` §分区表主键/唯一约束。

### openGauss 行存分区表

openGauss 行存分区表使用**全局索引（GLOBAL）**，**不需要** PK/UNIQUE 包含分区键：

| 约束 | 是否必须包含分区键 | 原因 |
|------|:--:|------|
| `PRIMARY KEY` | ❌ | 全局索引跨分区保证唯一性 |
| `UNIQUE` | ❌ | 同上 |
| `CREATE UNIQUE INDEX` | ❌ | 同上 |

这与 PostgreSQL 不同——PG 的分区表 PK/UNIQUE **必须**包含所有分区键列。

### openGauss 列存分区表（2026-08-05 实证）

openGauss 列存分区表**只支持 LOCAL 索引**（GLOBAL 报 `SQLSTATE 0A000: Global partition index does not support column store`），因此 PK/UNIQUE 的规则与行存不同：

| 约束 | 列存行为 | 原因 |
|------|:--:|------|
| `PRIMARY KEY`（不含分区键） | ❌ `Columns of PRIMARY KEY/UNIQUE constraint Must contain PARTITION KEY` | LOCAL 索引无法跨分区保证唯一 |
| `PRIMARY KEY`（含分区键） | ✅ LOCAL cbtree | 重复行必落同一分区，由该分区唯一索引拦截 |
| `UNIQUE`（不含分区键） | ❌ 同上 | 同上 |
| `UNIQUE`（含分区键） | ✅ | 同上 |
| `CREATE UNIQUE INDEX` | ❌ `access method "psort" does not support unique indexes` | 列存默认 psort 不支持唯一 |
| 非唯一 `CREATE INDEX` | ❌ 默认 GLOBAL 报 0A000；必须显式 `CREATE INDEX ... LOCAL` | 列存分区表只支持 LOCAL |

**实证**（test_db_pg，2026-08-05）：

| 实验 | 配置 | 结果 |
|------|------|------|
| E1 | 行存 + `PRIMARY KEY (id)` 不含分区键 | ✅ 成功（GLOBAL 兜底） |
| E2 | 列存 + `PRIMARY KEY (id)` 不含分区键 | ❌ 报错：Must contain PARTITION KEY |
| E3 | 列存 + `PRIMARY KEY (id, created_at)` 含分区键 | ✅ 成功 |
| E4 | 行存 + `UNIQUE (id)` 不含分区键 | ✅ 成功（GLOBAL 兜底） |

**正确写法**（列存分区表）：

```sql
CREATE TABLE t_mqtt_message (
    id          varchar(64)  NOT NULL,
    created_at  bigint       NOT NULL DEFAULT 0,
    message_data text        NOT NULL DEFAULT '{}',
    PRIMARY KEY (id, created_at)       -- ✅ 含分区键
) WITH (ORIENTATION = COLUMN)
PARTITION BY RANGE (created_at) (...);

CREATE INDEX idx_t_created_at ON t_mqtt_message (created_at) LOCAL;  -- ✅ 显式 LOCAL
```

### 速查矩阵：存储引擎 × 分区（2026-08-05）

**核心心智模型**：约束来自两个独立维度，组合只是叠加——

| | 不分区 | 分区 |
|---|---|---|
| **行存** | 零约束，当作普通 PG 表 | **最自由**：PK/UNIQUE 不必含分区键（GLOBAL 兜底）；LIST/HASH/RANGE 全支持 |
| **列存** | 类型白名单（无 UNSIGNED/BLOB）；PK 必须 `ALTER TABLE ADD`；并发 UPDATE 同行报错 21000 | **最受限**：只支持 RANGE；所有索引必须 LOCAL；**PK 必须含分区键** |

**维度分解**：

| 维度 | 决定的约束 | 关键差异来源 |
|------|-----------|------------|
| 存储引擎（行/列） | 类型支持、索引类型（btree/cbtree/psort）、并发模型（行级锁/CU 级锁）、性能特征 | 列存 = CU 压缩 + 按列存储 → I/O 省但并发限制 |
| 分区（有/无） | 分区类型支持、索引 LOCAL/GLOBAL、PK 是否含分区键 | 列存不支持 GLOBAL → 强制 LOCAL → LOCAL 无法跨分区唯一 → PK 必须含分区键 |

> **一句话记忆**：**行存 = 没脾气**（分区也只加能力）；**列存 = 一票限制**（类型白名单 + cbtree + 并发 UPDATE）；**列存 × 分区 = 限制叠加**（只 RANGE + 只 LOCAL + PK 必须含分区键）。

---

## 6. RANGE 分区运维操作（2026-09-03 实证，7.0.0-RC3 PG 模式）

> 均为最小实验实测（按天 RANGE 分区，TIMESTAMP 键与 BIGINT 毫秒键语义等价）。本节只装结论，实验过程见对应验证档案。

### 6.1 ADD PARTITION 约束

**上界必须严格递增（只能追加）**：新分区上界 MUST 超过最后一个已有分区，否则硬错：

```
ERROR: upper boundary of adding partition MUST overtop last existing partition
```

- 预建/补建逻辑 MUST 按时间升序追加，且**过滤"上界 ≤ 现存最大上界"的候选**（否则存在远期分区时 naive 追加直接报错）
- 过滤产生的中间空缺**无需也无法回补**——RANGE 范围连续，空隙由下一个新分区范围自动覆盖（跳期追加 p_0903 → p_0906 合法，0904~0905 的数据落 p_0906）

**非分区表不能 ADD PARTITION**：

```
ERROR: can not add partition against NON-PARTITIONED table
```

普通表不存在"补分区"捷径，只能 DROP 重建分区表（BIGSERIAL 序列随 DROP TABLE 消失，重建无冲突）。

**分区表至少保留 1 个分区**：

```
ERROR: Cannot drop the only partition of a partitioned table
```

清理逻辑天然安全：只要还有未过期分区，DROP 到最后一个时会被拦截。

### 6.2 DROP PARTITION 三形态

| 形态 | 语法 | 行为 |
|------|------|------|
| 带 UPDATE GLOBAL INDEX（**推荐**） | `ALTER TABLE t DROP PARTITION p UPDATE GLOBAL INDEX` | GLOBAL 索引维持有效（行存分区 PK 为 GLOBAL） |
| 不带 UPDATE GLOBAL INDEX | `ALTER TABLE t DROP PARTITION p` | NOTICE `will disable global index`；实测 7.0.0-RC3 `indisvalid` 仍 =t、新 INSERT 照常走索引——但跨版本行为不确定，不赌 |
| 删唯一分区 | 同上 | 报错 `Cannot drop the only partition`（见 6.1） |

### 6.3 RANGE 三方向数据语义（无下界 + 有上界硬墙）

```
insert date < 最老分区上界   → 落现存最老分区（范围自动向过去扩展），不报错
insert date 在首末分区范围内 → 正常落对应分区（分区裁剪生效）
insert date > 最后分区上界   → P0002 拒写：
  ERROR: inserted partition key does not map to any table partition
```

- 上界 LESS THAN **不含**边界值：`00:00:00` 整点 / 整点毫秒落**次日**分区
- 分区裁剪：`EXPLAIN` 显示 `Selected Partitions: 1`
- 推论：按天分区 + 保留 N 天的表，最老现存分区上界恒 > `now - N天`，清理永不删光分区 → 迟到数据永无 P0002（保留语义变为"随最老现存分区过期"）

### 6.4 元数据查询（pg_partition）

```sql
-- 分区清单（列分区对象）
SELECT relname FROM pg_partition
WHERE parentid = (SELECT oid FROM pg_class WHERE relname = '<table>') AND parttype = 'p';

-- 数据行归属分区（比 tableoid::regclass 可靠：pgx 驱动下 regclass 读出数字 oid）
SELECT pr.relname, c2.*
FROM <table> c2 JOIN pg_partition pr ON pr.oid = c2.tableoid;

-- 分区是否存在
SELECT count(*) FROM pg_partition
WHERE parentid = (SELECT oid FROM pg_class WHERE relname = '<table>')
  AND relname = '<partition_name>' AND parttype = 'p';
```

> 普通 PG 的 `pg_inherits` 查分区法在 openGauss 可用但 `pg_partition` 更直接（含 parttype 过滤）。

### 6.5 排障对照

| 报错 | 原因 | 处置 |
|------|------|------|
| `inserted partition key does not map to any table partition` (P0002) | 数据时间超出最后分区上界（预建窗口没跟上 / 时钟漂移） | 补建分区（升序）；时钟漂移属数据源头问题 |
| `upper boundary of adding partition MUST overtop last existing partition` | 追加的上界 ≤ 现存最大上界（跳期回补 / 远期分区存在） | 过滤低上界候选，空隙由新分区范围自动覆盖 |
| `can not add partition against NON-PARTITIONED table` | 目标表非分区表 | 只能 DROP 重建（无补分区捷径） |
| `Cannot drop the only partition of a partitioned table` | 表仅剩一个分区 | 保留兜底分区或 DROP 整表 |

### 跨数据库对照

| 对比项 | PostgreSQL | openGauss 行存 | openGauss 列存 | TiDB |
|--------|-----------|---------------|---------------|------|
| PK 不含分区键 | ❌ 必须 | ✅ GLOBAL | ❌ 必须（含分区键） | ❌ CLUSTERED / ✅ GLOBAL |
| UNIQUE 不含分区键 | ❌ 必须 | ✅ GLOBAL | ❌ 必须（含分区键） | ❌ LOCAL / ✅ GLOBAL |
| 跨分区唯一（GLOBAL） | ❌ | ✅ | ❌ 不支持 GLOBAL | ✅ |

> **决策记录**（2026-06-12）：原内容位于 `06-数据库/docs/数据库行为差异.md`，用户精简该文档时要求将分区表主键/唯一约束章节迁移至此。
>
> **决策记录**（2026-08-05）：补充列存分区表 PK/UNIQUE 必须包含分区键（E2 实证）+ 2×2 速查矩阵。
>
> **决策记录**（2026-09-03）：新增 §6 RANGE 分区运维实证（ADD 约束 / DROP 三形态 / 三方向数据语义 / pg_partition 查询 / 排障对照），源自按天分区改造的最小实验矩阵（10 项全过）。

- [CREATE TABLE PARTITION（openGauss 3.0.0 官方文档）](https://docs.opengauss.org/en/docs/3.0.0/docs/Developerguide/create-table-partition.html)
