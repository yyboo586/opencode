# TDSQL（MySQL 系）方言差异与踩坑集

> 来源：2026-10-08 全平台 executor 模块化 + 四仓（rblogserver/rbEdgeServer/rbiotserver/rbIotDataserver）
> openGauss → TDSQL 双后端单元/集成测试实战。核心结论：**协议兼容 ≠ 行为兼容**。
> 验证环境：TXSQL 8.0.30（txsql 容器 :3307）/ openGauss 7.0（opengauss 容器 :5432）。
> 通用篇（字符集/字符序：存储 vs 比较、字符序家族差异、迁移与速查）：[`../../docs/字符集与字符序-通用.md`](../../docs/字符集与字符序-通用.md)。

## 一、总规律

TDSQL 在"语法/协议层"几乎零阻力（TXSQL 号称 100% 兼容 MySQL），但四类差异必须逐个处理：

| 类别 | 说明 | 代表案例 |
|---|---|---|
| DDL 扩展语法 | PG 系扩展 MySQL 没有 | `IF NOT EXISTS` 索引/列、序列、`varchar_pattern_ops`、`ANALYZE t` |
| 约束规则 | 各自的建表硬约束 | 分区键须含于唯一键（1503）、TEXT 列默认值（1101）、AUTO_INCREMENT 须为索引列 |
| 转换哲学 | 类型转换/空值的宽松度 | 严格 cast vs 宽松 cast、JSON null 归一 |
| 排序/字符序 | 排序权重跨方言不可全等 | ci 字符序 vs locale |

## 二、踩坑明细（现象 / 根因 / 解决）

### 1. TEXT 列不能有 DEFAULT（MySQL Error 1101）

- **现象**：`text NOT NULL DEFAULT ''` 在 TDSQL 建表报 `BLOB, TEXT, GEOMETRY or JSON column '...' can't have a default value`。
- **根因**：MySQL 早期版本禁止大文本列字面量默认值；8.0.13+ 起支持**表达式默认**。
- **解决**：单份 DDL 双兼容——改写为 `DEFAULT ('')` / `DEFAULT ('{}')`（表达式括号形式；
  openGauss/PG 同样接受 `DEFAULT (expr)`，实测双方言均可）。

### 2. IF NOT EXISTS / 序列 / opclass / ANALYZE（MySQL Error 1064 族）

- **现象**：`CREATE INDEX IF NOT EXISTS` / `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` /
  `DROP INDEX IF EXISTS` / `CREATE SEQUENCE` / `varchar_pattern_ops` / `ANALYZE t` 均语法错。
- **根因**：均为 PG 系扩展，MySQL 无。
- **原解决（2026-11-05 前，已移除）**：语句级差异收口到 `schemaexec.ExecStmts`——去 `IF NOT EXISTS`、
  错误码容错、序列跳过、opclass 剥离、`DROP INDEX` 补 `ON <table>`。
- **现方案**：各业务仓按方言维护两套完整 DDL 直接执行，不再做 SQL 改写：
  - openGauss：保留 `IF NOT EXISTS` / `CREATE SEQUENCE IF NOT EXISTS` / `varchar_pattern_ops`
  - MySQL：索引写原生 `CREATE INDEX`，只忽略 1061（已存在）/1091（不存在）；1072/1064/1146 等一律 fail-fast
  - 索引定义变更（同名不同定义）与表结构变更由运维维护，启动链不自动改已存在对象

### 3. 分区键必须含于唯一键（MySQL Error 1503）

- **现象**：openGauss 形态的分区表（PK 单列 id）搬到 MySQL 建表报
  `A PRIMARY KEY must include all columns in the table's partitioning function`。
- **根因**：MySQL 分区表硬约束（每个唯一键都必须包含分区键列）；openGauss 行存分区主键走 GLOBAL 索引无此要求。
- **解决**：MySQL 版复合 PK：`PRIMARY KEY (id, <分区键>)`；涉及唯一键的业务表同步调整
  （如 `UNIQUE (span_id)` → `UNIQUE (span_id, timestamp)`，唯一性语义随之"按天生效"——
  与 openGauss 分支既有形态对齐）。AUTO_INCREMENT 列保持复合 PK 首列。

### 4. 保留字 `key`（Error 1064）

- **现象**：`key varchar(64)` 列在 MySQL 建表/INSERT/SELECT/WHERE **全部**解析失败。
- **根因**：`KEY` 是 MySQL 保留字（DDL 尤其歧义）；openGauss 无碍。
- **解决**：SQL 里写 MySQL 风格反引号 `` `key` ``（openGauss 侧由 `ConvertQuery` 转双引号）。
  ⚠️ **Go 工程坑**：Go raw string（反引号定界）**不能内嵌反引号**——含该列的 SQL 必须用
  双引号字符串或 `"\x60key\x60"` 拼接；批量替换时极易把源码字符串定界搞坏（本轮实踩）。

### 5. no SEQUENCE：nextval 列（Error 1064）

- **现象**：`device_number ... DEFAULT nextval('seq')` 建表失败。
- **根因**：序列是 PG 概念。
- **解决**：MySQL 版 `AUTO_INCREMENT` + **普通索引**（`KEY idx_... (device_number)`）。
  注意：**不要加 UNIQUE**——AUTO_INCREMENT 只要求"某索引首列"，UNIQUE 会引入 openGauss 序列版
  没有的唯一性语义（本轮实测：UNIQUE 版导致显式插值场景误伤，I3/I4 用例翻车）。

### 6. 宽松 cast vs 严格 cast（静默降级，危险性最高）

- **现象**：`CAST('abc' AS DOUBLE)` 在 MySQL 静默返回 0（warning）；openGauss `'abc'::double precision` 报错。
- **根因**：类型转换哲学不同。
- **解决**：契约保真的场景**用预检查询模拟严格语义**——非数值行显式报错，禁止静默为 0
  （例：`JSON_TYPE(...) NOT IN ('INTEGER','DOUBLE','NULL')` 计数 > 0 → 返回 error）。

### 7. JSON null 归一差异（min 值静默变 0）

- **现象**：JSON 字段值 `null` 时，聚合 min 期望忽略（取其他行），实际取 0。
- **根因**：MySQL `JSON_UNQUOTE(JSON_EXTRACT(x, path))` 对 JSON null 产出**字符串 `'null'`**
  （cast 后 0）；openGauss `->>` 直接 SQL NULL。
- **解决**：`NULLIF(..., 'null')` 归一为 SQL NULL。

### 8. 字符序排序差异（断言不可依赖）

- **现象**：同一数据 `user_name` 排序，MySQL ci 字符序与 openGauss locale 顺序不同
  （'alice2' vs 'Alice_' 权重反转）。
- **根因**：跨方言排序权重不可全等（详见 `openGauss/docs/og-通用-大小写与字符序.md`）。
- **解决**：测试断言勿依赖非唯一/字符序敏感排序键（改确定序字段）；契约层记录"排序依赖字符序"。

### 9. MySQL 子查询限制（Error 1235 / 1093）

- **现象**：`DELETE ... WHERE id IN (SELECT ... ORDER BY ... LIMIT 1)` 报
  1235（IN 子查询带 LIMIT）且同表直引报 1093（不能引用目标表）。
- **解决**：派生表包一层（materialized 后即合法，openGauss 同语法可跑）：
  ```sql
  DELETE FROM t WHERE id IN (
    SELECT id FROM (SELECT id FROM t WHERE ... ORDER BY id ASC LIMIT 1) AS x
  )
  ```

### 10. 存量表升级（IF NOT EXISTS 的盲区）

- **现象**：schema 已分区化，但库里旧表（非分区版）存在——`CREATE TABLE IF NOT EXISTS`
  永远 no-op，旧表结构升级不会发生；日维护预建直接报"表无分区"。
- **解决**：测试环境 DROP 重建；**生产需要独立 ALTER 升级路径**（待办：复合 PK + PARTITION BY
  手术方案设计与现场脚本）。

### 11. 跨仓共享测试库污染（工程债）

- **现象**：多仓（rbiotserver/rbIotDataserver）共享 test_db_pg 同名表；一仓测试 DROP+重建
  会用**自己 module 里的 DDL**——若两仓 DDL 形态不一致（分区 vs 非分区），后跑的仓直接红。
- **根因**：同表 DDL 双源 + 跨包共享库。
- **解决**：各仓 DDL 形态**逐列对齐**（本平台已对齐：rbIotD 的 t_log/t_forever_data 分区化）；
  测试用 `-p 1` 串行；残留数据测试前后自清。长期建议：关键仓用独立库或用例级 schema 隔离。

## 三、解法模式总结（可复用）

1. **能双兼容就双兼容**：`DEFAULT ('')` 一类双方言都吃的写法优先（单份 DDL，零分支）。
2. **语句级差异 → 各仓两套完整 DDL**：2026-11-05 起不再收口 `schemaexec`；openGauss/MySQL
   各维护一套原生语句，执行时 MySQL 索引只忽略 1061/1091（禁各仓复制“半套 DDL + 文本修补”）。
3. **文本级差异 → 方言分支**：分区表复合 PK、序列→AUTO_INCREMENT 等按 driver 生成两份。
4. **语义级差异 → 该报错就报错、该归一就归一**：严格 cast 用预检、JSON null 用 NULLIF；
   绝不引入"静默 0"式降级（脏数据必须可见地失败）。
5. **测试断言避开不可全等域**：排序顺序、字符序敏感匹配不做跨方言等值断言。
6. **方言断言先实测**：建最小表跑一遍再下结论（与 opengauss-ops 同一原则）。
