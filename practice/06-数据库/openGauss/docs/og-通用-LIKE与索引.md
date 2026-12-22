---
title: openGauss LIKE/ILIKE 与索引
type: doc
domain: openGauss
tags: [openGauss, PostgreSQL, LIKE, ILIKE, 索引, B-tree, pattern_ops, collation, lc_collate, lc_ctype, server_encoding, varchar_pattern_ops, text_pattern_ops, 折叠, Seq Scan, Bitmap Index Scan, upper, lower, 表达式索引]
summary: openGauss（PG 系）LIKE/ILIKE 索引机制：lc_collate 非 C 时普通 B-tree 不支持 LIKE 前缀（需 varchar_pattern_ops），ILIKE 任何 collation 都不走普通 B-tree；§零 阅读前置用大白话讲清四个基础概念（server_encoding/lc_ctype/lc_collate 三参数分工、折叠、存储原值、Seq/Bitmap 扫描术语）；通用规则「比较时才折叠的查询摸不到普通索引，表达式索引可物化折叠」；三种解法（lower 函数索引 / citext / pg_trgm）、修复方案矩阵、完整复现脚本。
---

# openGauss LIKE/ILIKE 不走索引排查

> 现象：openGauss (PG 兼容模式) 下 `LIKE 'DEV000%'` 与 `ILIKE 'DEV000%'` 均走 `Seq Scan`，不走 `idx_t_log_device_name`；`=` 走 `Bitmap Index Scan`。
> 结论：**标准 PostgreSQL 行为，非 openGauss 特有限制**。根因为 lc_collate 非 C + 未建 pattern_ops 索引；ILIKE 本就不支持普通 B-tree。

---

## §零 阅读前置（先懂这 4 件事再往下读）

> 本文后续反复用到几个概念，先在这里用大白话讲清楚。**已经懂的可以跳过本节约 3 分钟**。

### ① 三个参数各管什么（别再混）

| 参数 | 大白话 | 管什么 | 和大小写的关系 |
|------|--------|--------|---------------|
| `server_encoding` | **字符集**：用什么编码存字节 | 字符在内存/磁盘里占几个字节（UTF8 下中文 3 字节） | **无关**。只是字节和字符的映射表 |
| `lc_ctype` | **字符分类规则**：这个字符算什么 | 判断一个字符是字母/数字/**大写/小写**；`upper()`/`lower()` 靠它转 | 提供"大小写折叠表"（`A` 认成 `a` 的依据） |
| `lc_collate` | **字符排序规则**：谁大谁小 | `ORDER BY` 顺序、**B-tree 索引内部摆放顺序** | 不折叠。只决定"排序"这一件事 |

> ⚠️ 常见误区：**lc_ctype 不是字符集**。字符集是 `server_encoding`；ctype 管"分类"，collate 管"排序"，encoding 管"存储"——三件事互不干扰。
>
> **大小写问题的正确分法**：比较时"区分不区分"由比较语义决定（PG 的 `=`/`LIKE` 默认区分）；"折叠表"（`A`→`a` 怎么对应）由 `lc_ctype` 提供。本文的根因只涉及 `lc_collate` 的排序，与 ctype 无关。

### ② "折叠"是什么（本文最高频的词）

想一下 Excel 排序对话框里的"**排序时忽略大小写**"勾选框：

- **不折叠**：`A` 和 `a` 是两个不同字符。`'Abc' = 'abc'` 是 false（区分大小写）
- **折叠**：比较前把两个串都"捋平"成同一种形态（全大写或全小写）再比，`'ABC'` 和 `'abc'` 就相等了（不区分大小写）

"折叠" = 把大小写差异**临时抹平**的动作。**PG 默认不折叠**（`=`、`LIKE` 区分大小写），只有 `ILIKE`、`upper()`、`lower()` 这类特殊操作才临时折叠。

### ③ PG 存的是原值，不是折叠后的值（重要）

**数据库存储层永远存你 INSERT 进去的原始字节串**，折叠只发生在比较的那一刻，用完即弃：

- `WHERE name ILIKE 'abc%'` → 执行时临时折叠比较，**表里的数据还是原样**（如 `ABC`）
- `WHERE name = 'abc'` → 原值 `ABC` 和 `'abc'` 按字节比，不折叠 → false

推论（理解全文的钥匙）：**索引里也没有折叠副本**。所以凡是"比较时才临时折叠"的查询（`ILIKE`、`upper(col)`）都摸不到普通索引；想要索引，就得**显式把折叠物化**——建表达式索引（`CREATE INDEX ... (lower(col))`），让折叠后的值在索引里占一份空间。一句话：

> **折叠不可见，索引不可达；折叠显式化，索引可达。**

### ④ 执行计划里的两种扫描术语

| 术语 | 大白话 | 代价 |
|------|--------|------|
| **Seq Scan**（顺序扫描/全表扫） | 把整张表的行从头到尾读一遍，逐行过滤 | 与表大小成正比，表越大越贵 |
| **Index Scan**（索引扫描） | 沿 B-tree 按 key 定位，只读命中行 | 命中行少时最划算 |
| **Bitmap Index Scan**（位图索引扫描） | 先扫索引把命中行的位置记成"位图"，再**按物理页顺序**批量读出命中页过滤 | 命中行多时比普通 Index Scan 划算（IO 顺序化，不反复跳页） |

本文实验的路径：无 pattern_ops → `Seq Scan`（无路可走）；建 pattern_ops 后 → `Bitmap Index Scan`（命中 10 万行，优化器选位图方案）。

---

## §一 环境与复现

| 项 | 值 |
|----|-----|
| 数据库 | openGauss (PG 兼容模式, test_db_pg) |
| 表存储 | `orientation=row, compression=no`（行存，已查 reloptions 确认）|
| 表定义 | `t_log(id varchar(64) PK, ..., device_name varchar(128))` |
| 数据量 | 100 万行，`device_name = 'DEV' || lpad((g%10000)::text,6,'0')`，即 1 万种值各 ~100 行 |
| 索引 | `idx_t_log_device_name ON t_log(device_name)` 普通 B-tree |
| collation | `lc_ctype = en_US.utf8`、`server_encoding = UTF8`（非 C） |

复现 SQL（关键 4 条）：

```sql
-- 等值：走索引（对照基准）
EXPLAIN SELECT id FROM t_log WHERE device_name = 'DEV000001';
-- Bitmap Index Scan on idx_t_log_device_name

-- LIKE 前缀：Seq Scan（问题现象）
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000%';
-- Seq Scan, Filter: (device_name ~~ 'DEV000%')

-- ILIKE 前缀：Seq Scan
EXPLAIN SELECT id FROM t_log WHERE device_name ILIKE 'DEV000%';
-- Seq Scan, Filter: (device_name ~~* 'DEV000%')
```

## §二 假设清单（investigate 流程）

| # | 假设 | 判定 |
|---|------|------|
| H1 | 列存引擎不支持 LIKE 索引扫描 | **证伪**：reloptions 确认 `orientation=row` |
| H2 | 统计信息缺失（未 ANALYZE） | 证伪：`= ` 已走索引，统计信息有效 |
| H3 | collation 非 C，普通 B-tree 不支持 LIKE | **坐实** |
| H4 | 优化器成本估算偏保守 | 非独立因，H3 证实时失效 |
| H5 | varchar 比较操作符类缺失 pattern_ops | 与 H3 同因，建专用索引后证实 |

## §三 证伪/证实证据链

### 证据① 行存确认（证伪 H1）

```sql
SELECT relname, reloptions FROM pg_class WHERE relname='t_log';
-- {orientation=row,compression=no}
```

> 用户两次建表，第二次未查 reloptions 即假设行存——实验设计缺陷之一。实测确认行存后，根因仍存在，说明主因是 collation 而非存储引擎。

### 证据② collation 确认（坐实 H3）

```sql
SHOW lc_ctype;        -- en_US.utf8
SHOW server_encoding; -- UTF8
```

非 C collation。标准 PostgreSQL 在非 C collation 下，B-tree 索引按 locale 字典序排序，与 LIKE 的逐字节比较语义不一致，优化器无法把 `'DEV000%'` 转换为索引范围扫描。

### 证据③ pattern_ops 索引验证（H3 + H5 坐实）

```sql
CREATE INDEX idx_t_log_device_name_pat ON t_log (device_name varchar_pattern_ops);
ANALYZE t_log;
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000%';
```

执行计划：

```
Bitmap Heap Scan on t_log  (cost=2725.61..13396.92 rows=100438 width=6)
   Filter: ((device_name)::text ~~ 'DEV000%'::text)
   ->  Bitmap Index Scan on idx_t_log_device_name_pat  (cost=0.00..2700.50 rows=106025 width=0)
         Index Cond: (((device_name)::text ~>=~ 'DEV000'::text) AND ((device_name)::text ~<~ 'DEV001'::text))
```

`varchar_pattern_ops` 显式声明按字节序比较，优化器把 `LIKE 'DEV000%'` 转成 `~>=~ 'DEV000' AND ~<~ 'DEV001'` 的半开区间范围扫描。**前缀匹配走索引坐实**。

### 证据④ 无通配符 LIKE 对照（排除索引损坏）

```sql
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000001';
-- Bitmap Index Scan on idx_t_log_device_name_pat, Index Cond: (device_name = 'DEV000001')
```

无通配符的 LIKE 退化为等值，走 pattern_ops 索引的 `=` 操作符。索引本身健康。

## §四 根因与机制

### 根因

`lc_collate/lc_ctype = en_US.utf8`（非 C）下，普通 B-tree 索引按 locale 字典序排序，与 LIKE 的逐字节比较语义不一致，优化器放弃索引扫描。需建 `varchar_pattern_ops`（或 `text_pattern_ops`）操作符类索引，该 opclass 强制按字节序比较，优化器才能把前缀通配转为 range scan。

### LIKE `'abc%'` 能否匹配 `'abc'`

能。`%` 匹配零个或多个任意字符，零个也算，`'abc' LIKE 'abc%'` 返回 true。索引层面 pattern_ops 把 `LIKE 'abc%'` 转成 `[abc, abd)` 半开区间，`'abc'` 落在区间内，被扫描到后再经 Heap Filter 精确匹配命中。

### 通用行为表（PG 系，含 openGauss）

| 条件 | LIKE 前缀 | ILIKE 前缀 |
|------|----------|------------|
| `lc_collate = C/POSIX` | ✅ 普通 B-tree 可用 | ❌ 仍不可（大小写不敏感比较无对应 opclass）|
| `lc_collate ≠ C`，普通 B-tree | ❌ | ❌ |
| `lc_collate ≠ C`，`varchar_pattern_ops` 索引 | ✅ range scan | ❌ |
| `lower(col) text_pattern_ops` 函数索引 + `WHERE lower(col) LIKE lower('abc%')` | ✅ | ✅（变相 ILIKE）|
| `citext` 类型 | ✅ | ✅ |

> **ILIKE 任何 collation 都不走普通 B-tree**——这是 PG 通用行为，不是 openGauss 限制。ILIKE 的大小写不敏感比较需 `lower()` 函数索引或 `citext` 类型。

### 通用规则：比较时才折叠的查询，为什么摸不到普通索引

> 你记得的 `upper(col)` 不走索引——对，但只说对了一半。完整规则如下（**折叠与索引的核心规律**）：

| 写法 | 能否用 `col` 上的普通索引 | 原因 |
|------|--------------------------|------|
| `WHERE col LIKE 'abc%'` | ✅（有 pattern_ops 时）| 索引存原值，LIKE 前缀按原值区间扫描 |
| `WHERE col = 'abc'` | ✅ | 索引存原值，等值直接定位 |
| `WHERE upper(col) = 'ABC'` | ❌ | 索引里存的是原值 `abc`，`upper(col)` 的结果在索引空间中**不存在** |
| `WHERE col ILIKE 'abc%'` | ❌ | 折叠后的值索引里没有 |

**补充的另外半**：不能走"col 上的普通索引"，但可以建**表达式索引**让折叠结果物理占一份空间：

```sql
CREATE INDEX idx ON t (upper(col));
SELECT * FROM t WHERE upper(col) = 'ABC';  -- 现在能走索引
```

前提：查询里的表达式要和索引定义**逐字一致**（优化器做字面匹配，不聪明）。这正是本表下方 ILIKE 解法之一。

### ILIKE 技术原理（为什么比 LIKE 更彻底地无法走索引）

ILIKE 是 `~~*` 操作符：大小写不敏感的 LIKE。实现上模式字符串和文本都做逐字符大小写折叠后比较（不是先全转小写再 LIKE，而是匹配引擎里逐字符折叠）。

B-tree 索引能支持的模式只有 `<` `<=` `=` `>=` `>` 这些"排序语义可表达"的查询。优化器把 LIKE 转成索引范围走 `indxpath.c` 的 `match_special_index_operator()`——只对**前缀固定**的 pattern 做转换，且要求 opclass 里存在对应操作符：

| 查询 | 转换后的索引条件 | 前提 |
|------|-----------------|------|
| `LIKE 'abc%'` | `>= 'abc' AND < 'abd'` | 字节序/collation 自洽 + opclass 含 `~~` |
| `ILIKE 'Abc%'` | **无法转换** | 见下 |

两个不可逾越的障碍：

1. **语义上不可表达**：`ILIKE 'Abc%'` 要匹配 `abc...`、`ABC...`、`aBc...` 全部大小写变体。这些变体在排序空间里**不连续**——C locale 下 `A`(0x41) 和 `a`(0x61) 中间隔着整个 `B-Z`，`[Abc, Abd)` 区间框不住 `aBC...`。单一半开区间表达不了折叠匹配。

   **"不连续"的排队图解**（B-tree 走索引的本质 = 在排序队伍里切一段连续区间）：

   ```
   排序队伍（按字节序排队）：
     A(65) B(66) ... Z(90)   ← 大写区
     [中间隔着 B-Z 等]
     a(97) b(98) ... z(122)  ← 小写区

   该命中的变体散布在队伍里：
     ...ABC123...   ...aBc123...   ...abc123...   （该命中的，散着）
     ...BAC999...   ...zzz999...                   （不该命中的，夹在中间）
   ```

   `[abc, abd)` 一个区间只框得住 `abc123`，框不住 `ABC123`（在区间左边老远）和 `aBc123`（大写打乱字节序）。想全命中得扫多个不连续区间——和全表扫没区别，B-tree 的"一次范围扫描"机制表达不了"多个散点都要"。

2. **opclass 里没有 `~~*`**：B-tree 的 `text_ops`/`varchar_ops`/`*_pattern_ops` 操作符类都**不含 `~~*` 操作符**。即使 C locale（LIKE 能走），ILIKE 也因"索引策略表里没这操作符"而无法生成索引路径——优化器压根不知道有路可走。

ILIKE 走索引的三种解法：

| 方案 | 写法 | 原理 |
|------|------|------|
| lower() 表达式索引 | `CREATE INDEX ... (lower(col) text_pattern_ops)` + `WHERE lower(col) LIKE lower('abc%')` | 把"折叠"显式化：索引里存的就是折叠后的值，范围转换在折叠空间里成立 |
| citext 类型 | `col citext` + `citext_pattern_ops` 索引，`LIKE 'abc%'` 自动不敏感 | citext 让 LIKE 自身变成折叠比较，语义一致 |
| pg_trgm GIN 索引 | `CREATE INDEX ... USING gin (col gin_trgm_ops)` | 不依赖前缀，任意位置 `%x%` 都能走，代价是索引大 |

**和 MySQL 对照**：MySQL `_ci` 下 LIKE（ILIKE 的等价物）能走索引，因为 MySQL **索引排序本身就是折叠的**——范围区间在折叠空间里天然连续。PG 的 B-tree 不折叠（LIKE 走索引靠字节序补丁，ILIKE 连补丁都没有），所以只能靠"显式折叠"（lower 索引/citext）或换引擎（trigram）。

### 裁判一致性：索引生效的铁律

> 上面三种解法（lower 索引 / citext / pg_trgm）看着各不相干，其实共用同一条铁律。先看类比，再看表。

**裁判类比**：排序规则 = 比大小的"裁判"。索引里的数据排成什么队，由裁判说了算——同一批数据，换裁判，排出的队伍就不同：

- **裁判 A（PG 默认：区分大小写）**：`A`(65) 比 `a`(97) 小，大写全部排在小写前面 → `ABC123` 和 `abc123` 被甩到队伍两头，变体散落
- **裁判 B（折叠裁判，如 MySQL `_ci` / PG citext）**：判大小前先折叠，`ABC123`、`aBc123`、`abc123` 折叠后都是 `abc123`，**判为相等** → B-tree 规则是相等/相邻的值排一起，变体天然挨着

**铁律：索引排队裁判 = 查询比较裁判，索引才生效**。索引能加速，靠的是"索引里的排队顺序"和"查询要的区间"对得上：

| 场景 | 索引排队裁判 | 查询比较裁判 | 一致？ | 结果 |
|------|-------------|-------------|--------|------|
| PG 默认 + LIKE | `lc_collate` 字典序 | LIKE 字节序 | ❌ 不一致 | **索引失效**（本文实验）|
| citext 列 + LIKE | citext 折叠裁判 | citext 折叠裁判 | ✅ 一致 | **索引生效** |
| MySQL `_ci` + LIKE | 折叠裁判 | 折叠裁判 | ✅ 一致 | **索引生效** |

**换裁判的前提：建索引前换好，或换后重建索引**。索引按"建索引那一刻的裁判"排队：

- ✅ 先换裁判（建表时就用 citext / `_ci`），再建索引 → 索引按折叠裁判排队 → 生效
- ❌ 先建普通索引，后换裁判 → 索引还是按旧裁判排的队，查询却用新裁判比 → 语义不一致，**索引失效**

所以 MySQL 改表 collation、PG 把列从 `text` 改成 `citext`，数据库都会**自动重建索引**——裁判换了，旧队作废，必须按新裁判重排。

**两种方案对照**（"把变体存到一起"的两条路径）：

| 方案 | 索引里存什么 | 靠什么让变体挨着 | 代价 |
|------|-------------|-----------------|------|
| 内容方案：`lower(col)` 表达式索引 | 折叠后的值 | 变体折叠后是同一个 key | 索引多存一份折叠副本 |
| 排序规则方案：citext / MySQL `_ci` | **原值** | 折叠裁判判定变体相等 | 无额外存储，但该列比较都变不敏感 |

> 两种方案都不用动表里的数据（原值照存），动的是"索引怎么排、怎么比"。PG 不是不能把变体排一起，而是**默认不替你折叠**——`CREATE INDEX (lower(col))` 或 `citext` 就是你说"我要折叠排序"的手势。

## §五 实验设计问题回顾

| # | 问题 | 影响 |
|---|------|------|
| 1 | 第一次列存表未查 reloptions，误把列存当行存排查 | 浪费一轮假设（H1），但实测证伪后转向 H3 |
| 2 | 两次实验均未查 collation | 未隔离关键变量，错过根因 |
| 3 | 未区分 LIKE vs ILIKE 的索引支持差异 | 误把 ILIKE 不走索引当 bug，实际是符合预期的标准行为 |

## §六 修复方案

| 场景 | 索引写法 | 备注 |
|------|---------|------|
| 仅 LIKE 前缀 | `CREATE INDEX ... (device_name varchar_pattern_ops)` | 本案已验证 |
| `=` + LIKE 都走索引 | 建**两个**索引：普通 + pattern_ops | PG 不会自动复用，须显式建两条 |
| ILIKE 不分大小写前缀 | `CREATE INDEX ... (lower(device_name) text_pattern_ops)` + 查询写 `lower()` | 变相 ILIKE |
| 列存表 | 同上语法适用，但列存索引能力本就受限，前缀扫描收益需实测 | 本案未覆盖列存验证 |

---

## 附：完整复现脚本

```sql
DROP TABLE IF EXISTS t_log;
CREATE TABLE t_log (id varchar(64) NOT NULL PRIMARY KEY,
                    created_at bigint NOT NULL DEFAULT 0,
                    level varchar(32) NOT NULL DEFAULT '',
                    message text NOT NULL DEFAULT '',
                    payload text NOT NULL DEFAULT '{}',
                    device_name varchar(128) NOT NULL DEFAULT '');
CREATE INDEX idx_t_log_device_name ON t_log (device_name);
INSERT INTO t_log (id, created_at, level, message, payload, device_name)
SELECT g::text, 1786000000000, 'info', 'msg'||g, '{}',
       'DEV' || lpad((g % 10000)::text, 6, '0')
FROM generate_series(1, 1000000) g;
ANALYZE t_log;

-- 确认行存
SELECT relname, reloptions FROM pg_class WHERE relname='t_log';
-- 确认 collation
SHOW lc_collate; SHOW lc_ctype; SHOW server_encoding;

-- 现象
EXPLAIN SELECT id FROM t_log WHERE device_name = 'DEV000001';
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000%';
EXPLAIN SELECT id FROM t_log WHERE device_name ILIKE 'DEV000%';

-- 修复
CREATE INDEX idx_t_log_device_name_pat ON t_log (device_name varchar_pattern_ops);
ANALYZE t_log;
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000%';
EXPLAIN SELECT id FROM t_log WHERE device_name LIKE 'DEV000001';
```