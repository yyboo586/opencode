# openGauss 大小写敏感性与字符序（通用）

> 实证环境：openGauss 7.0.0 容器（run-local），2026-10-08 实验（三种库格式 × 四种字符序 × `=`/LIKE/ILIKE 矩阵，见 §四）。
> 关联：`og-通用-LIKE与索引.md`（LIKE 写法的索引影响）、executor `LikeClause` 契约（Practice/storage/executor）。
> 缘起：executor 跨 MySQL/TDSQL 与 openGauss 做 LIKE 方言适配（MySQL 字符序决定大小写，openGauss 呢？）。
> 通用篇（存储 vs 比较模型、MySQL 字符序家族、跨库速查）：[`../../docs/字符集与字符序-通用.md`](../../docs/字符集与字符序-通用.md)。

## 一 结论速览

| 问题 | 答案 |
|------|------|
| openGauss 里 LIKE 大小写敏感吗？ | **PG 格式库：恒敏感**（与字符序无关）；**B/D 格式库 + MySQL 风格字符序：由字符序决定**（与 MySQL 一致） |
| `=` 相等比较大小写敏感吗？ | 同上模式（PG 格式恒敏感；B/D 格式由字符序决定） |
| 字符序在 PG 格式库管什么？ | **排序（ORDER BY）与 locale 比较规则**；不管 `=`/LIKE 的大小写折叠 |
| 跨库格式唯一稳定的"不敏感"写法？ | **ILIKE**（所有格式、所有字符序下恒不敏感） |
| openGauss 有 MySQL 式字符序吗？ | 有——`utf8mb4_general_ci` / `utf8mb4_bin` / `gbk_chinese_ci` 等，**仅在 B/D 格式库可用**（PG 格式库建表直接报 `this collation only support in B and D format database`） |

## 二 机制：为什么与 MySQL 不同

MySQL 的大小写行为挂在**字符序（collation）**上：`utf8mb4_general_ci` 不敏感、`utf8mb4_bin` 敏感，`=`、LIKE、唯一键冲突判定全部随列字符序走。

PostgreSQL 系（openGauss 的 PG 格式）则是**确定性字符序（deterministic collation）语义**：字符串的逐字符相等性判断与大小写折叠**写死在比较器里**——`=` 和 LIKE 一律区分大小写，字符序（C / en_US.UTF-8）只影响排序和 `</>` 等范围比较的 locale 规则。要看"不敏感"必须显式表达：`ILIKE` 或 `lower(col)`（PG 12+ 的 nondeterministic collation 才有"字符序管相等性"的能力，openGauss 未引入）。

openGauss 的 MySQL 兼容层（dolphin，B/D 格式库）注册了 MySQL 风格字符序，并在该格式下**接管了 `=`/LIKE 的大小写折叠**——行为回到 MySQL 模式。

## 三 行为主体：库格式 + 列字符序

合成矩阵（实测原始数据见 §四）：

| 库格式 | 列字符序 | `'abc' = 'ABC'` | `LIKE 'ABC'` | `ILIKE 'ABC'` |
|--------|----------|:---:|:---:|:---:|
| PG 格式 | C（默认/en_US.UTF-8 库默认） | 假 | 假 | 真 |
| PG 格式 | utf8mb4_* | —— 不支持（建表报错） —— | | |
| B 格式 | **不指定（默认 utf8mb4_general_ci）** | **真** | **真** | 真 |
| B 格式 | utf8mb4_general_ci（显式） | 真 | 真 | 真 |
| B 格式 | utf8mb4_bin（显式） | 假 | 假 | 真 |
| B 格式 | C（显式） | 假 | 假 | 真 |

三个要点：

1. **B 格式库不指定 COLLATE 时默认 `utf8mb4_general_ci`**——`=`/LIKE 全不敏感，包括精确匹配和唯一键冲突判定（大小写不同的两个值视为冲突）。从 PG 格式迁到 B 格式是**行为翻转**，不是等价迁移。
2. ILIKE 在任何组合下都恒不敏感（它不走 collation，显式折叠大小写）。
3. PG 格式库下 C 与 en_US.UTF-8 的 `=`/LIKE 行为一致（都敏感）；二者差异只在排序/locale 比较。

## 四 实测原始数据（2026-10-08）

环境：`opengauss:7.0.0`（run-local），`test_db_pg`（PG 格式，lc_collate=en_US.UTF-8）/ `test_db_mysql`（B 格式），test_user。

```sql
-- PG 格式库
CREATE TABLE cx (v1 VARCHAR(16) COLLATE "C");
INSERT INTO cx VALUES ('abc');
SELECT v1='ABC', v1 LIKE 'ABC', v1 ILIKE 'ABC';   -- f, f, t

CREATE TABLE coll_probe (v VARCHAR(16) COLLATE "utf8mb4_general_ci");
-- ERROR: this collation only support in B and D format database

-- B 格式库
CREATE TABLE coll_x (v1 COLLATE "C", v2 COLLATE "utf8mb4_general_ci", v3 COLLATE "utf8mb4_bin");
INSERT INTO coll_x VALUES ('abc','abc','abc');
-- v1: f, f, t   （C）
-- v2: t, t, t   （utf8mb4_general_ci）
-- v3: f, f, t   （utf8mb4_bin）

CREATE TABLE cd (v VARCHAR(16));  -- 不指定
-- attcollation 落地 = utf8mb4_general_ci
-- cd: v='ABC' → t；v LIKE 'ABC' → t
```

PG 格式库字符序清单（`pg_collation`）：`default / C / POSIX / binary / C.utf8 / en_US / en_US.utf8 / ucs_basic` + MySQL 风格 `utf8mb4_general_ci / utf8mb4_unicode_ci / utf8mb4_bin / utf8_general_ci / gbk_chinese_ci / ...`（后者仅在 B/D 格式库可用）。

## 五 部署事实与选型提醒

| 部署 | 库格式 | 含义 |
|------|--------|------|
| 边缘服务器 1.7.1（rb_edge/rb_log/nacos_config） | `DBCOMPATIBILITY = 'PG'` | `=`/LIKE 恒敏感；ILIKE 是不敏感通道 |
| 中央 1.6.0 center-server（rb_center_data） | 未指定 → 默认 `'A'`（Oracle） | 同为敏感语义（Oracle 兼容不改变确定性字符序行为） |
| 中央 1.7.0 统一库（`sql/gauss/README.md` 建议 `'B'`） | 待落地 | ⚠️ 若采纳 B 格式：默认字符序变 `utf8mb4_general_ci`，`=`/唯一键/LIKE 全部转为不敏感——**存量精确匹配语义（如 trace_id 查找、唯一键冲突判定）将被翻转**，必须逐表评估 |

## 六 工程落点（executor / 业务）

1. **openGauss 侧**：不敏感匹配一律 ILIKE（`executor.LikeClause()` 已封装）；不要依赖"列字符序"——PG 格式下不存在该机制。
2. **"敏感/不敏感"必须显式表达**：`lower(col) LIKE lower(?)` 是双方言（MySQL + openGauss）都稳定、但都放弃索引的写法；需要索引时按方言分开处理（openGauss: `ILIKE` / pg_trgm 或表达式索引；MySQL: 列字符序或 `COLLATE` 显式指定）。
3. **MySQL/TDSQL 侧**：`LikeClause()`（=`LIKE`）在不敏感语义上不可靠——`utf8mb4_bin` 表（如 rblogserver 三表）上会变敏感。需要不敏感时显式 `col COLLATE utf8mb4_general_ci LIKE ?` 或 `LOWER()`。
4. **跨库格式迁移**（如统一库改 B 格式）前，用本矩阵核对涉及列的精确匹配/唯一键行为，并用真实数据回归。
