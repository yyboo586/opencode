---
title: openGauss 列存指南
type: doc
domain: openGauss
tags: [openGauss, 列存, 列存引擎, 适用场景, 最佳实践, 分区, 类型限制, psort, cbtree]
summary: openGauss 列存引擎核心原理、适用场景、限制汇总（类型/分区/索引）、性能对比、UPDATE 并发行为、最佳实践。封存文档，后续按需整理。
---

# openGauss 列存指南

> 列存引擎的核心原理、适用场景与最佳实践。

---

## 一、列存概述

### 行存 vs 列存

| 存储方式 | 数据组织 | 适用场景 |
|----------|----------|----------|
| **行存** | 每行数据连续存储 | OLTP（点查、单行写入） |
| **列存** | 每列数据连续存储 | OLAP（聚合分析、批量导入） |

**核心差异**：列存"只读需要的列"，聚合查询时跳过无关列，减少 I/O。

### 物理布局示例

以表 `user(id, name, age, phone)` 三行数据为例：

```
行存（一个文件）：
[1,张三,25,138xxxx] [2,李四,30,139xxxx] [3,王五,35,137xxxx]

列存（四个文件）：  ← 每列各自独立文件
id列文件：    [1, 2, 3]
name列文件：  [张三, 李四, 王五]
age列文件：   [25, 30, 35]
phone列文件： [138xxxx, 139xxxx, 137xxxx]
```

### tid（行号）——列存的核心定位机制

同一条记录的所有字段，在多个列文件中的**相对位置完全一致**。读同一条记录的多个字段 = 从每个列文件的同一个偏移位置取值。

### CU（Compressed Unit）——物理存储单元

openGauss 列存将同列数据每 **6 万行**打包成一个 CU，包含：
- 实际数据（压缩后的列值）
- MIN/MAX 值（用于查询时快速跳过不相关块）
- NULL 位图

**写入流程**：先写 Delta 表（临时行存缓冲区）→ 后台自动合并 → 打包成 CU。

---

## 二、如何启用列存

### 建表语法

```sql
-- 行存（默认）
CREATE TABLE t1 (id INT, name TEXT) WITH (ORIENTATION = ROW);

-- 列存
CREATE TABLE t2 (id INT, name TEXT) WITH (ORIENTATION = COLUMN);
```

> ⚠️ **主键/唯一约束限制**：列存默认索引 psort 不支持唯一。要建主键或唯一约束，必须用 `ALTER TABLE ADD PRIMARY KEY/UNIQUE`（内部走 cbtree），**不能**用 `CREATE UNIQUE INDEX`。详见 §四「索引差异：psort vs cbtree」。

---

## 三、性能对比

### 聚合查询 → 列存优势明显

| 场景 | 行存耗时 | 列存耗时 | 列存优势 |
|------|----------|----------|----------|
| 单列 AVG | 255ms | 19.7ms | **快 13x** |
| 多列 SUM+AVG | 548ms | 37.6ms | **快 15x** |

**原因**：聚合只需读取 1-3 列，列存跳过其余列，I/O 大幅减少。

### PK 点查 → 行存更快

| 场景 | 行存 | 列存 | 差距 |
|------|------|------|------|
| PK 点查 | 231 μs | 1009 μs | **慢 4x** |

**原因**：列存需从多个列段重组整行，无法像行存一次 I/O 完成。

### 单行写入 → 列存慢 1.5x-3x

| 场景 | 行存 | 列存 | 差距 |
|------|------|------|------|
| 单行 INSERT | 2.29 μs | 3.49 μs | 慢 1.5x |
| 并发吞吐 | 7856 ops/s | 2263 ops/s | 慢 3x |

**原因**：列存写入 1 行 → 每列独立写入各自的存储段，N 次分散 I/O。

### 批量写入 → 可反超行存

| 写入模式 | 行存耗时 | 列存耗时 | 说明 |
|----------|----------|----------|------|
| 单行 INSERT | 2.29 μs/行 | 3.49 μs/行 | 列存慢 1.5x |
| batch-1000 | 49.2 μs/行 | **32.7 μs/行** | 列存反超 ✅ |

**原因**：列存编码/压缩开销是每行固定的，batch-1000 可分摊到多行。

---

## 四、列存限制

| 限制 | 说明 |
|------|------|
| **不支持 PRIMARY KEY** | 需用普通索引代替 |
| **UNIQUE INDEX 需含分布键** | 索引列必须包含分布列，否则报错 |
| **点查慢** | 行存+索引直接定位，列存需扫描数据块 |
| **单行写入慢** | 每列一次分散写入，窄表不明显，宽表差距大 |
| **SELECT \* 慢** | 需读取所有列文件拼装 |
| **DDL 限制** | 某些 ALTER 操作不支持 |
| **索引类型限制** | 默认 psort 不支持唯一约束，需用 cbtree（见下方 §索引差异） |

### 不支持的类型三大类

| 类别 | 不支持的类型 | 核心原因 |
|------|-------------|---------|
| 无符号整数 | `UNSIGNED` 全系列（uint1/uint2/uint4/uint8） | 列存引擎不支持 uint 类型 |
| 二进制类型 | `BINARY`、`VARBINARY`、`BLOB` | 列存不支持二进制存储格式 |
| 特殊类型 | `YEAR`、`ENUM`、`SET` | 列存不支持这些复合/特殊类型 |

> 📚 **实证**：列存引擎独立维护类型白名单（与 DBCOMPATIBILITY 无关），详见 [调查-兼容模式行为 §四](investigation/调查-兼容模式行为.md)。numrange 同样被列存排除。

### 替代方案

**无符号整型**：去掉 UNSIGNED，应用层保证非负

```sql
-- ❌ 列存不支持
CREATE TABLE t_bad (id INT UNSIGNED) WITH (orientation = column);
-- ERROR: type "uint4" is not supported in column store

-- ✅ 改为普通 INT，应用层校验非负
CREATE TABLE t_good (id INT) WITH (orientation = column);
```

**二进制类型**：用 BYTEA 替代

```sql
-- ❌ 列存不支持
CREATE TABLE t_bad (data BLOB) WITH (orientation = column);

-- ✅ 用 BYTEA 替代（openGauss 6.0.0 列存已验证兼容）
CREATE TABLE t_good (data BYTEA) WITH (orientation = column);
INSERT INTO t_good VALUES ('hello'::bytea);
SELECT encode(data, 'hex') FROM t_good;  -- 68656c6c6f
```

### 分区限制

| 分区类型 | 列存支持 | 说明 |
|---------|:--:|------|
| RANGE | ✅ | 列存唯一支持的分区类型 |
| LIST | ❌ | `cstore/timeseries don't support LIST/HASH partition type` |
| HASH | ❌ | 同上 |
| INTERVAL | ❌ | lite 版本不支持 |

### 主键/唯一约束限制

列存分区表使用**局部索引（LOCAL）**，每个分区维护独立的索引：

| 约束 | 列存行为 | 原因 |
|------|---------|------|
| PK/UNIQUE 包含分区键 | ✅ 成功 | LOCAL cbtree |
| PK/UNIQUE 不含分区键 | ❌ | LOCAL 无法跨分区保证唯一性 |
| `CREATE UNIQUE INDEX` | ❌ | `Global partition index does not support column store` |

> 行存分区表使用全局索引（GLOBAL），无此限制。详见 [og-通用-分区.md §5](./og-通用-分区.md)。

### 索引差异：psort vs cbtree

列存表默认使用 **psort** 索引，与行存的 **btree** 有显著差异：

| 对比项 | btree（行存） | psort（列存默认） | cbtree（列存 ALTER） |
|--------|-------------|-----------------|-------------------|
| 支持唯一约束 | ✅ | ❌ | ✅ |
| 排序返回（索引有序遍历） | ✅ | ❌ | ❌ |
| 反向扫描 | ✅ | ❌ | ❌ |
| 点查询性能 | 优 | 中（依赖 min/max 块过滤） | 优 |
| 批量导入 | 慢 | 快（列存追加写入） | 慢（B 树维护开销） |
| 存储空间 | 大 | 小（列存压缩） | 较大 |

> **排序返回 / 反向扫描 ≠ 不支持 ORDER BY。** 只是索引本身无序，数据库需要额外做一次排序操作——SQL 语法和结果完全一致，只是性能差异。

#### 列存表建唯一约束的正确方式

列存表**可以**建唯一约束和主键，但语法有限制：

| 操作 | 结果 | 原因 |
|------|------|------|
| `CREATE UNIQUE INDEX` | ❌ 报错 | 默认用 psort，psort 不支持唯一 |
| `ALTER TABLE ... ADD PRIMARY KEY` | ✅ 成功 | 内部用 cbtree |
| `ALTER TABLE ... ADD UNIQUE` | ✅ 成功 | 内部用 cbtree |

```sql
-- 正确方式
ALTER TABLE t ADD CONSTRAINT uk_val UNIQUE (val);  -- cbtree
ALTER TABLE t ADD PRIMARY KEY (id);                -- cbtree

-- 错误方式
CREATE UNIQUE INDEX idx_u ON t(id);
-- ERROR: access method "psort" does not support unique indexes
```

#### 索引对聚合查询的影响

列存聚合优势来自**存储层本身**（列裁剪 + 向量化执行），与索引类型几乎无关：

| 聚合场景 | 性能来源 | 索引作用 |
|---------|---------|---------|
| `SELECT AVG(amount)` | 列裁剪 + 向量化 | **无** — 全列扫描 |
| `SELECT AVG(amount) WHERE status = 1` | 列裁剪 + CU min/max 过滤 | **次要** — 帮助定位 |
| `SELECT * WHERE id = 100` | — | **主要** — 点查依赖索引 |

> **决策记录**（2026-06-12）：原内容位于 `06-数据库/docs/数据库行为差异.md`，用户精简该文档时要求将索引章节迁移至此。原因：索引差异（psort/cbtree）是列存选型核心限制，应放在列存指南中统一查阅。

---

## 五、适用场景判断

### 判断速查表

| 条件 | 倾向 | 原因 |
|------|------|------|
| 表 ≥ 20 列，查 ≤ 5 列，非点查 | **列存** | 相对行存全表扫描省 I/O 约 75%（20 列读 5 列）；列数越多省得越多 |
| 表 ≥ 20 列，查 ≤ 5 列，点查 | 待测 | 行存+索引可能更快 |
| 表 ≥ 20 列，查 10+ 列 | 待测 | 列存节省有限 |
| 表 ≤ 5 列 | **行存** | 列存没有优势 |
| 结果集 10%+（范围扫描），查少数列 | **列存** | 压缩 + 列裁剪省 I/O（未实测，推断） |
| 结果集 10%+（范围扫描），`SELECT *` | **行存** | 无列裁剪可省，白付 CU 解压开销（未实测，推断） |
| 结果集 0.01%（点查） | **行存+索引** | 直接定位 |
| 表很小（< 1 万行） | **行存** | 都在内存 |

> **范围扫描的 I/O 优势来自"读的字节数少"（压缩 + 列裁剪），不是"顺序读"**——行存范围扫描同样顺序读数据页且无需解压。`SELECT *` 时列裁剪优势归零，只剩解压开销，列存反而更慢。列存范围扫描无 benchmark 实测（仓库范围扫描测试均为行存），上表两行标注"未实测"。

### 索引覆盖 vs 列存

| 维度 | 索引覆盖 | 列存 |
|------|---------|------|
| 适用范围 | 只对索引中的列有效 | 对任意单列都有效 |
| 索引维护成本 | 索引越多，写入越慢 | 无需额外索引 |
| 写入性能 | 索引越多，写入越慢 | 列存写入本身较慢 |

> **索引覆盖是"预付费"方案**：提前建好索引，查询时免费
> **列存是"即付即用"方案**：无需预建索引，查询时直接高效

---

## 六、最佳实践

| 场景 | 推荐存储 | 原因 |
|------|----------|------|
| OLTP（点查、单行写入） | **行存** | 点查快、写入快 |
| OLAP（聚合分析） | **列存** | 只读需要的列，聚合快 10x+ |
| ETL / 批量导入 | **列存 + batch-1000** | 批量写入可反超行存 |
| 宽表预置 | **列存 + batch-1000** | 37x 加速 |

**一句话总结**：

> **列存不是"快"，而是"省 I/O"。** 只有在 I/O 是瓶颈、且查询确实能省下大量 I/O 时，才会转化为"快"。

---

## 七、生产路径

列存数据来自批量导入而非逐行 INSERT：

```
应用写入 → 行存 / Kafka → ETL / 攒批 → 列存 → 分析查询
```

典型的日志架构：
```
应用打日志 → Kafka → 实时写行存（检索最新日志）
                  ↘ 攒批写列存（历史分析）
```

---

## 八、列存 UPDATE 机制与并发行为

> 验证环境：openGauss 7.0.0-RC1，B 兼容模式
> 验证日期：2026-05-29

### 结论

| 维度 | 行存 | 列存 |
|------|------|------|
| **UPDATE 实现** | MVCC：原 page 上创建新 tuple 版本，旧 tuple 标记过期 | DELETE + INSERT：旧行标记删除 → delta 表追加新行 |
| **DELETE 语义** | 逻辑标记（MVCC 多版本，旧版本仍可被快照读取） | 物理标记（CUDESC delete bitmap），直接标记行"已删除" |
| **MVCC 多版本** | ✅ 行级 MVCC（每个 tuple 带 xmin/xmax） | ⚠️ CU 级 MVCC（通过 CUDESC 表事务字段 + delete bitmap 间接实现） |
| **锁粒度** | 行级锁 | **CU 级锁**（无行级锁） |
| **串行 UPDATE 同一行** | ✅ 每次在新版本上 UPDATE | ✅ 每次在 delta 表最新行上 UPDATE |
| **并发 UPDATE 同一行** | ✅ MVCC 串行化：后续事务等待 → 在新版本上继续 | ❌ **抛 SQLSTATE 21000**（首个 UPDATE 将该行标记 deleted，并发 UPDATE 无法定位） |
| **并发 UPDATE 不同行** | ✅ | ✅ |

### 根因分析

**列存 UPDATE = 标记删除 + 追加新行**（DELETE + INSERT），这是由列存物理结构决定的：

1. 数据按列压缩成 CU（Compression Unit，每 6 万行一个单元）
2. 修改单个值需要"解压整个 CU → 改一个值 → 重新压缩"，代价极高
3. 因此引擎选择：**不原地修改 CU，而是标记删除旧行 + 向 delta 表追加新行**

并发冲突链路：
```
goroutine A: UPDATE ... WHERE span_id = 'span-01'
  → 定位到该行 → CUDESC 更新 delete bitmap → delta 表 INSERT

goroutine B（并发）: UPDATE ... WHERE span_id = 'span-01'  
  → 定位该行 → 引擎发现 delete bitmap 已标记为 deleted
  → 无法定位可 UPDATE 的目标行
  → 抛出 SQLSTATE 21000: "These rows have been deleted or updated"
```

### 验证测试

> 本结论已通过 5 goroutine 并发 UPDATE 同一行的实证测试验证（barrier 模式 + pgxpool 独立连接，最大化并发冲突），原测试代码已归档删除。

测试覆盖三个场景：

| 场景 | 做法 | 行存预期 | 列存预期 |
|------|------|:--:|:--:|
| **串行更新同一行** | 同一连接串行 5 次 `UPDATE ... WHERE id=1` | 全部成功 | 全部成功（delta 表已提交可见） |
| **并发更新同一行** | 5 goroutine 通过 barrier 同时 `UPDATE ... WHERE id=1` | 全部成功（MVCC 串行化） | **至少 1 个失败**（SQLSTATE 21000） |
| **并发更新不同行** | 5 goroutine 各更新不同 id | 全部成功 | 全部成功 |

### 工程实践

**避免列存并发 UPDATE 同一行的策略：**

1. **业务层保证唯一 ID**：如 Benchmark 中将 `atomic.Int64` 计数器放在 `RunParallel` 外部，每个 goroutine 拿到唯一 idx → 更新不同 spanID
2. **应用层串行化**：对同一记录的并发 UPDATE 在应用层排队（如 channel、mutex）
3. **换用行存**：如果业务强依赖同一行的高频并发 UPDATE，该表不适合列存

### 参考文档

- [openGauss 磁盘引擎之 CStore - 墨天轮](https://www.modb.pro/db/334587) — UPDATE 流程：CUDESC 更新 delete bitmap → 插入新数据
- [openGauss 存储引擎源码解析（28）CStore DELETE/UPDATE - 知乎](https://zhuanlan.zhihu.com/p/688263689) — 源码层面解析：DELETE = 更新 CUDESC delete bitmap，UPDATE = DELETE + INSERT
- [openGauss 存储引擎源码解析（27）CStore 多版本机制 - 知乎](https://zhuanlan.zhihu.com/p/687991509) — CU 间可见性通过 CUDESC 的 xmin/xmax 判断
- [openGauss 数据库列存储引擎 - 云和恩墨](https://www.eygle.com/archives/2021/11/opengauss_5.html) — CU 级锁："两个事务并发去更新一个 CU，会因为在 CUDesc 上的锁产生冲突"
- [MogDB 错误码 GAUSS-03778](https://docs.mogdb.io/zh/mogdb/v5.0/GAUSS-03701-GAUSS-03800/) — SQLSTATE 21000 错误定义："These rows have been deleted or updated"
- [openGauss UPDATE 官方文档](https://docs.opengauss.org/zh/docs/latest-lite/sql_reference/UPDATE.html) — "试图对列存表用多行数据更新一行时会报错"

---

## 九、列存 DELETE LIMIT 支持性（2026-08-05 实证）

> 验证环境：openGauss（测试库 test_db_pg），t_log 列存表
> 验证日期：2026-08-05

### 结论

| 项目 | 结果 |
|------|------|
| `DELETE FROM t WHERE ... LIMIT n` 语法 | ✅ 支持（PG 标准无 LIMIT，openGauss 扩展语法，列存引擎同样接受） |
| RowsAffected 精度 | ✅ 精确：1200 行连续 3 次 `LIMIT 500` → 500/500/200，终态 0 残留 |
| 单批耗时 | 500 行/批 ≈ 11ms；对比单批 5000 行 ≈ 72ms |

### 用途

TTL 分批删除（rbiotserver t_log / t_mqtt_message / t_forever_data 的
`DeleteByCreatedAtLte`）：每批 `DELETE ... LIMIT 500` 循环，缩短单条语句的
CU 级锁持有时长（列存 DELETE = delete bitmap 物理标记），防长事务。
条件 `created_at <= cutoff` 幂等，中断后重试天然续删。
---

## 十、列存 + RANGE 分区实证（2026-08-05）

> 验证环境：openGauss（测试库 test_db_pg），t_log / t_mqtt_message 列存表
> 验证日期：2026-08-05（rbiotserver 按月分区改造）

### 结论

| 项目 | 结果 |
|------|------|
| 列存 + RANGE 分区建表（`WITH (ORIENTATION=COLUMN) PARTITION BY RANGE (col)`） | ✅ 支持 |
| `ALTER TABLE ... ADD PARTITION ... VALUES LESS THAN (ms)`（列存分区表） | ✅ 支持 |
| 插入未预建分区范围 | ❌ 报 `P0002 inserted partition key does not map to any table partition` → **必须预建未来分区** |
| **非唯一索引** | ❌ **必须 LOCAL**：`CREATE INDEX` 默认 GLOBAL 报 `SQLSTATE 0A000 Global partition index does not support column store`；`CREATE INDEX ... LOCAL` 成功 |
| 分区裁剪 | ✅ `EXPLAIN` 显示 `Selected Partitions: 1`（WHERE 带分区键范围时只扫命中分区）；跨分区 ORDER BY 走 `Vector Partition Iterator` |
| 分区列表 | `pg_partition WHERE parentid=... AND parttype='p'`（过滤父表行） |

### 工程要点

1. **INTERVAL 自动分区 lite 版不支持** → 业务层手动预建：启动立即 + 每 24h，`ListPartitions → 缺失月(当前月~+2) → CreatePartition`（rbiotserver `database/partition.go`，对齐 rblogserver `ensure_partitions`）
2. **月边界用 UTC**：分区名 `<table>_p_YYYYMM`，`VALUES LESS THAN (下月1日0点UTC毫秒)`
3. **分区 ≠ 删除优化**：TTL 删除仍走分批 DELETE（月分区边界与 TTL cutoff 时刻不对齐，无法整分区 DROP；rbiotserver 31 天窗口实测）
4. **主键必须含分区键**：列存分区表 PK 走 LOCAL cbtree，不含分区键报错（沿用 §四）
