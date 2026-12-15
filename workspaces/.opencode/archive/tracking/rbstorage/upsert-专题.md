---
title: span 日志写入优化专题：两次写入 → upsert
type: task
topic: upsert-专题
status: 已放弃
date: 2026-08-11
updated: 2026-10-24
repo: rbstorage
summary: span 两次写入 → 原子 upsert 专题；已放弃，仅存档
tags: [upsert, span, 两次写入, COALESCE, MERGE, ON-DUPLICATE-KEY, batch, span日志]
domain: 数据库 + Benchmark
---

> **结案（2026-10-11 用户拍板放弃）**：专题不再推进，未实施。executor 的 Upsert/UpsertBatch 实现与用例已随 `06-数据库/benchmark/` 归档删除（git 历史可查）；Executor 模块自 2026-10-08 独立化起即不含 Upsert。rblogserver UpsertLogEvents 移植副本为生产现状。

> **迁移记录（2026-08-18）**：本文档自 `06-数据库/docs/upsert-专题.md` 移入 tracking/。原因：专题未处理完（rblogserver 落地 5 项待办 + 决策点 6.1/6.2/6.4 未拍板），属"正在做什么"而非"项目事实"，归 tracking 更合适。落地完成闭环后按 §6 规则标记 status 并压缩 MEMORY.md 条目。

# span 日志写入优化专题：两次写入 → upsert

> **本专题定位**：单一主文档，吸收原 6 份相关文档（design-log §六 + 调查 + 验证 + benchmark 设计 + bench-result ×3）。结构按重要性分主次：核心问题/方案对比/性能结论/落地建议为详；语法验证表/踩坑点/affected 方法论为简表。
>
> **合并来源**（已删除）：
> - `Practice/系统设计/日志系统设计/client-v2-内存直发落盘兜底.md`（原 `design-log-上报客户端架构.md` 第六章，2026-08-11 迁移至 rblogserver tracking；2026-09-04 两文档合并并迁至本仓库 `系统设计/日志系统设计/`，内容位于前者 §八 附录存档）
> - `Practice/06-数据库/docs/调查-upsert语法兼容性验证计划.md`（08-03 首轮三库语法）
> - `Practice/06-数据库/docs/验证-upsert-executor-COALESCE不覆盖.md`（08-10 重测 + COALESCE + API）
> - `Practice/06-数据库/benchmark/docs/02-upsert-vs-insert-update.md`（方案对比 + bench 设计）
> - `Practice/06-数据库/benchmark/docs/bench-result/upsert-benchmark-2026-08-10.md`（并发结果）
> - `Practice/06-数据库/benchmark/docs/bench-result/upsert-benchmark-serial-2026-08-10.md`（串行结果）
> - `Practice/06-数据库/benchmark/docs/bench-result/upsert-benchmark-batch-2026-08-11.md`（批量 vs 单行结果）

---

## 一、问题定义

### 1.1 span 两次写入反模式

**用户原话锚点**：*"我们的系统有一个奇怪的设计，一个 span 不是包含起止时间吗，他把这两步分开了。也就是先写一条只有开启时间的日志，再写一条只有结束时间的日志，当前后面这个是 UPDATE 操作。这就比较操蛋了，形成了消息的顺序"* — `Practice/系统设计/日志系统设计/client-v2-内存直发落盘兜底.md` §八（合并自原 design-log-上报客户端架构.md §六）

**问题本质（不是排序，是写入因果依赖）**：

```
span.start → INSERT 写一行
span.end   → UPDATE 同一行
```

UPDATE 依赖 INSERT 已落地——写入时的因果依赖，不是查询时的展示顺序。序号排序救不了：end 消息先到下游、UPDATE 执行时记录不存在，直接丢失（当前 rblogserver 处理：`ErrTraceNotFound` → ACK 丢弃）。

### 1.2 反模式的代价（消费端被锁死）

| 维度 | 现状 | 影响 |
|------|------|------|
| 顺序依赖 | create→update 必须先落库 | 多 consumer 并行 / worker 池无法启用 |
| 批量能力 | 每条消息独立 Exec | 无法攒批 INSERT/UPDATE |
| PEL 恢复 | 串行阻塞主循环（consumer.go:87-99） | 重启恢复慢 |
| 失败路径 | openGauss 失败 INSERT 路径比 MySQL 重 ~13x | openGauss 单 span 串行 8.91ms |
| 客户端切换边界 | 同 span 两消息跨通道 | 客户端保序救不了（end 产生时已不知 start 在文件里） |

**根治方向**：服务端原子 upsert — 不依赖传输顺序，记录不存在时补插完整行。

---

## 二、方案对比（详）

### 2.1 消息语义

按 **end_time 是否为空** 区分消息类型：

| 消息 | end_time | 携带信息 |
|------|---------|---------|
| start span | 空（NULL） | `{traceid, spanid, start_time}` |
| end span | 有值 | `{traceid, spanid, start_time, end_time}`（完整 span） |

### 2.2 方案一：应用层 INSERT + UPDATE（消息分支）

```go
// 尝试 INSERT
_, err := exec.Exec(ctx,
    "INSERT INTO t_upsert (traceid, spanid, start_time, end_time) VALUES (?, ?, ?, ?)",
    tr, sp, start, end)
if err == nil { return nil }                                    // 新行
if !exec.IsDuplicateKey(err) { return err }                     // 其他错误
if !end.Valid { return nil }                                    // start 冲突：丢弃
// end 冲突：条件 UPDATE，单列 spanid 定位
_, err = exec.Exec(ctx,
    "UPDATE t_upsert SET end_time = ? WHERE spanid = ? AND end_time IS NULL",
    end, sp)
return err
```

**冲突子情况完整推演**：

- **start 消息冲突（end=NULL）** — 行已存在（end 先到完整行 / start 重放半行）→ `start_time` 必已在行中 → **无增量 → 丢弃**
- **end 消息冲突（end 有值）** — 半行（start 先到）→ 条件 UPDATE 补 `end_time`；完整行（end 重放）→ WHERE 不命中 → **跳过**

**统一原则**：消息的字段已存在于行中 ⟹ 无增量 ⟹ 不写。

**收敛矩阵（4 顺序均收敛同一完整行）**：

| 消息顺序 | 行演化 | 最终 |
|---------|--------|------|
| start → end | INSERT 半行 → end 条件 UPDATE 补全 | start=X, end=Y ✓ |
| end → start | INSERT 完整行 → start 丢弃 | start=X, end=Y ✓ |
| start → end 重放 | 行已完整 → end 条件 UPDATE 不命中 | start=X, end=Y ✓ |
| end 重放 → start | 行已完整 → start 丢弃 | start=X, end=Y ✓ |

**SQL 数**：新增 span（start→end 顺序）= **3 SQL**（1 成功 + 1 失败 + 1 UPDATE）；重写 = **2 SQL**。

### 2.3 方案二：数据库原子 Upsert（COALESCE 幂等保护）

```go
res, err := exec.Upsert(ctx,
    "t_upsert",
    []string{"traceid", "spanid", "start_time", "end_time"},
    []interface{}{tr, sp, start, end},
    "spanid",                                                  // 冲突键
    valueTypes,                                                // openGauss 必传
)
```

**双方言 SQL 形态**：

| 数据库 | SQL |
|--------|-----|
| MySQL/TiDB | `INSERT INTO t (cols) VALUES (?,...) ON DUPLICATE KEY UPDATE col=COALESCE(VALUES(col),col),...` |
| openGauss PG | `MERGE INTO t AS target USING (VALUES (?::TYPE,...)) AS source(cols) ON target.<key>=source.<key> WHEN MATCHED THEN UPDATE SET col=COALESCE(source.col,target.col),... WHEN NOT MATCHED THEN INSERT (cols) VALUES (source.col,...)` |

**COALESCE 幂等语义**：NULL 永不覆盖。`COALESCE(NULL, 已有) = 已有`。

**SQL 数**：新增 span = **2 SQL**（2 Upsert）；重写 = **1 SQL**（1 Upsert）。

### 2.4 冲突键选型（路线 B：单列 spanid）

| 决策 | 理由 |
|------|------|
| **冲突键 = 单列 spanid**（非复合 traceid+spanid） | 业务语义：span ID 全局唯一（OpenTelemetry 标准，64-bit 随机）；一行由 spanid 唯一定位 |
| 同 trace 多 span 不冲突 | `tr-shared/sp-1` / `tr-shared/sp-2` → spanid 不同 → MERGE ON 唯一命中 |
| API 零改动 | `conflictKey string` 单列参数够用 |
| **openGauss 行存分区表支持** | GLOBAL 索引跨分区保证唯一（单列 UNIQUE(spanid) 无需含分区键） |

### 2.5 两方案对比

| 维度 | 方案一 | 方案二 |
|------|--------|--------|
| 机制 | 应用层消息分支 + 条件 UPDATE | 数据库原子 upsert + COALESCE |
| 正确性保证 | 消息类型判断 + SQL WHERE | 数据库引擎原子语义 |
| 方言依赖 | 无（标准 INSERT/UPDATE） | MySQL `ON DUPLICATE KEY` / openGauss `MERGE INTO` |
| 应用层复杂度 | 冲突处理分支 | 一次调用，无分支 |
| **正确性风险** | 应用层逻辑错误（漏分支、WHERE 条件写错） | 无（数据库原子语义） |
| **SQL 数（start→end 顺序）** | **3**（1 成功 + 1 失败 + 1 UPDATE） | **2**（2 Upsert） |
| **SQL 数（重写半行）** | **2**（1 失败 + 1 UPDATE） | **1**（1 Upsert） |
| **并发性能（ns/span，p6=48g）** | MySQL 186µs / openGauss **2,581µs**（失败 INSERT 路径并发争抢放大） | MySQL 170µs / openGauss **127µs**（MySQL 1.09x / openGauss **20.3x**） |
| **批量性能（ns/span，攒 50 行，p6=48g）** | —（方案一无可批量形态） | MySQL **14.7µs** / openGauss **17.7µs**（相对方案一 ~12.7x / ~145x；相对单行 upsert 11.6x / 7.2x） |
| **串行批量（ns/span，单消费者攒批）** | — | MySQL 113µs / openGauss 534µs（相对串行单行 26x / 5.9x） |

**结论**：方案二在**正确性**、**并发性能**（openGauss 上）、**批量性能**三方面全面优于方案一。**openGauss 生产必选方案二**（不仅是性能优化，是必须规避失败 INSERT 异常路径的架构要求）。

---

## 三、三库语法支持（简表）

| 数据库 | upsert 语法 | 批量多行 | 幂等保护 | affected rows 语义 |
|--------|------------|---------|---------|-------------------|
| **MySQL 5.7** | `INSERT ... ON DUPLICATE KEY UPDATE` | ✅ | `COALESCE(VALUES(col), col)` | 插入=1 / 更新(值变)=2 / 未变=0 |
| **TiDB** | `INSERT ... ON DUPLICATE KEY UPDATE` | ✅ | `COALESCE(VALUES(col), col)` | 同 MySQL |
| **openGauss PG 兼容** | **`MERGE INTO ... USING ... WHEN MATCHED/NOT MATCHED`** | ✅ | `COALESCE(EXCLUDED.col / source.col, target.col)` | `MERGE N` = 处理总行数（不区分插入/更新/值变化） |
| **openGauss B 兼容** | 同 MySQL（`ON DUPLICATE KEY UPDATE`） | ✅ | 同 MySQL | 同 MySQL |
| **PG 原生** | `INSERT ... ON CONFLICT ... DO UPDATE` | ✅ | `COALESCE(EXCLUDED.col, col)` | 插入=1 / 更新(值变)=2 / 未变=0 |

**关键事实**：

- ❌ openGauss PG 兼容模式**不支持 `INSERT ... ON CONFLICT`**（与 PostgreSQL 9.5+ 行为不同；openGauss 内核基于早期 PG），正确姿势是 **`MERGE INTO`**
- ❌ openGauss 列存**不支持 UPSERT**（列存不支持 GLOBAL 索引 → upsert 不可用）—— 但当前代码已行存（schema.go 无 ORIENTATION=COLUMN），约束已失效
- ✅ openGauss 行存分区表使用 GLOBAL 索引，**单列 UNIQUE(spanid) 跨分区保证唯一**，**不需要含分区键**（与 PG 分区表强制含分区键不同）—— 见 `06-数据库/openGauss/docs/og-通用-分区.md` §5 E4 实证
- ✅ TiDB 与 MySQL 5.7 行为完全一致（共享 MySQL 协议），可作为等价替代

### 3.1 affected rows 语义差异（方法论）

| 模式 | 依赖 affected 判断的内容 | openGauss 表现 |
|------|---------------------|---------------|
| 乐观锁 CAS | WHERE 不命中 → affected=0 | ✅ 安全（version 匹配必递增） |
| 守卫条件幂等 | `WHERE status='PENDING'` | ✅ 安全（命中即值必变） |
| 同值型幂等 | `UPDATE SET status='DONE'` 无守卫 | ❌ **跨库失效**（openGauss 同值返回 1） |
| MERGE affected | 处理总行数 | ❌ 不可用（N = 插入+更新+未变总和） |

**统一结论**：openGauss 下 affected 只能用于"WHERE 不命中"判断（跨库一致），不能用于"值是否变化"判断（跨库失效）。Executor.Upsert 用 COALESCE 幂等保护（不读 affected）—— **跨库一致**。

---

## 四、COALESCE 幂等保护（详）

### 4.1 SQL 形态

```sql
-- MySQL/TiDB
ON DUPLICATE KEY UPDATE
  start_time = COALESCE(VALUES(start_time), start_time),
  end_time   = COALESCE(VALUES(end_time),   end_time);

-- openGauss PG
WHEN MATCHED THEN UPDATE SET
  start_time = COALESCE(source.start_time, target.start_time),
  end_time   = COALESCE(source.end_time,   target.end_time);
```

### 4.2 关键性质

- `COALESCE(NULL, 已有) = 已有` —— NULL 永不覆盖
- 双方言语义一致：VALUES / source 中为 NULL 的列不覆盖目标行已有值
- UPDATE SET 子句**跳过 conflictKey 列**（双方言统一）：
  - PK/UK 字段"更新"无意义
  - openGauss/PG 严格禁止 ON 子句引用的列出现在 UPDATE SET 中（SQLSTATE 42P10）

### 4.3 三库集成验证（`upsert_integration_test.go`）| 用例 | 场景 | MySQL | TiDB | openGauss-PG |
|------|------|-------|------|--------------|
| A | end 完整先 → start（end=NULL）后到：end_time 保留 | ✅ | ✅ | ✅ |
| B | start 先 → end 后：完整行 | ✅ | ✅ | ✅ |
| C | 重复 end 幂等重放：数据不变 | ✅ | ✅ | ✅ |
| D | 批量 NULL 不覆盖已有 end_time | ✅ | ✅ | ✅ |
| E | openGauss MERGE 占位符化（$N 推断） | — | — | ✅ |
| F | 同 trace 多 span（路线 B 单列冲突键） | ✅ | ✅ | ✅ |
| **G（新增）** | **多行混合单 SQL UpsertBatch（2 新 + 3 冲突，COALESCE 多行生效）** | ✅ | ✅ | ✅ |
| **H（新增）** | **批量幂等重放（同 SQL 两次 → 数据不变）** | ✅ | ✅ | ✅ |

### 4.4 openGauss 多行 42P38 风险（关键发现）

- 单行 MERGE 中 NULL 占位符：依赖 pgx 驱动推断，**有概率容忍**
- 多行 MERGE `USING (VALUES (?,...), (?,...))`：**必触发 42P38**（COALESCE text/timestamp 不匹配）
- **解决**：每行每列 `$N::TYPE` 显式类型标注（valueTypes 应用到所有行的每个列），不是仅第一行
- 集成测试 G 三库通过已验证：多行混合 + 双 NULL 时间列不触发 42P38

### 4.5 错误码更正 + valueTypes 硬性必需（2026-08-24 实测定稿）

> 来源：test_db_pg 实测（gsql 字面量 + pgx 驱动探针，探针表已清理）。本节更正 §4.4 两个错误前提。

**错误码实锤：42804（datatype_mismatch）而非 42P38（INDETERMINATE_DATATYPE）**

- 实测错误消息：`ERROR: COALESCE types text and smallint cannot be matched (SQLSTATE 42804)`——消息文本一样，**但 SQLSTATE 是 42804 不是 42P38**
- 42P38 是 openGauss 特有的"不确定的数据类型"码（PG 对应 42P18），此前文档全篇按 42P38 记录系错误码误读（42P38 与 42804 在 openGauss 错误码表共存，本场景实际报 42804）
- **PG 官方对同场景报 42P18（indeterminate datatype）**——openGauss 7.0 实测 42804，两库行为差异

**valueTypes 是硬性必需，不是"可空时间戳列才需要"（推翻 §4.4 前提）**

| 场景（pgx 驱动实测） | valueTypes=nil | valueTypes 显式 |
|---|---|---|
| 单行 + 全值参数（0/空串哨兵，无 NULL） | ❌ 42804 | ✅ |
| 单行 + 含 NULL | ❌ 42804 | ✅ 或 23502（NULL 撞 NOT NULL） |
| 多行 + 全值参数 | ❌ 42804 | ✅ |
| 多行 + 含 NULL | ❌ 42804 | ✅ 或 23502 |

- **"单行有概率容忍"不成立**：单行全 BIGINT 值参数也 42804，与 NULL 无关——**USING (VALUES (?,...)) 子查询无论参数有无 NULL，pgx 都推断不出列类型**（USING 子查询缺列类型标注 → 全占位回退 text → COALESCE 与目标列类型不匹配）
- **结论**：openGauss 走 MERGE 的 upsert（单行/多行）**valueTypes 必须传**，不做任何推断依赖。MySQL/TiDB（ON DUPLICATE KEY）无此问题，传 nil
- **rblogserver 落地影响**：valueTypes = 与 rb_trace 列对应的类型数组（VARCHAR/BIGINT/SMALLINT/...），必传——DDL 列类型与 valueTypes 需同步维护（新增列时容易漏，建议集中定义）

### 4.6 NOT NULL + DEFAULT 0 列的 COALESCE 失效与 NULLIF 哨兵（2026-08-24 实测）

> 来源：test_db_pg 实测。本文档 §二/§四的 COALESCE 幂等方案假设列可空（t_upsert 测试表 start_time/end_time TIMESTAMP NULL），**rblogserver rb_trace 全列 NOT NULL + DEFAULT 0/''（schema.go:207-210）——假设不成立**。

**原方案直接落地会把已收敛的行清零（实锤）**：

```sql
-- rb_trace 列 end_time_unix_nano BIGINT NOT NULL DEFAULT 0
-- start 消息 Go 零值 end_time=0（不是 NULL）→ NULLIF 前 COALESCE(0, 已有12345) = 0 → 覆盖！
MERGE ... UPDATE SET end_time_unix_nano = COALESCE(source.end_time_unix_nano, target.end_time_unix_nano)
-- 实测：12345 → 0（Q1）
```

**修正：NULLIF 哨兵模式（0 → NULL → COALESCE）**：

```sql
-- 数值列哨兵（0 表示"没带"）：
end_time_unix_nano = COALESCE(NULLIF(source.end_time_unix_nano, 0), target.end_time_unix_nano)
-- 字符串列哨兵（'' 表示"没带"，http 字段沿用现有代码模式）：
http_route = COALESCE(NULLIF(source.http_route, ''), target.http_route)
-- 实测：传 0 保留旧值 67890 ✓ / 传 77777 覆盖 ✓ / 传 '' 保留 /api/v1 ✓ / 传 /api/v2 覆盖 ✓
```

**实测行为表**：

| 场景 | 原 COALESCE | NULLIF 哨兵 |
|---|---|---|
| start 消息后到（end=0） | ❌ 覆盖成 0 | ✅ 保留 |
| end 消息（end=77777） | ✅ | ✅ 覆盖 |
| NOT NULL 列传 NULL | SQLSTATE 23502（约束违规） | 同左（**不能传 NULL，哨兵必须用 0/空串**） |
| 空串字段 | 覆盖成 '' | ✅ 保留（rblogserver 现有 NULLIF 模式同款） |

**对 §八 生产落地建议的修正**：

1. §8.1 原"COALESCE 幂等保护"→ **NULLIF 哨兵**（数值 0 / 字符串 ''），DDL 零改动（NOT NULL + DEFAULT 0/'' 即哨兵基础）
2. §8.1/§8.2 "valueTypes：列含可空时间戳时必传"→ **openGauss 必传（无条件）**，见 §4.5
3. **status 列除外**：status 值域 0/1/2/3 全是合法枚举，`NULLIF(status, 0)` 会把 PROCESSING(0) 当"没带"→ 终态无法从 0 变 1。status 的 CAS 保护需要**终态优先级 CASE 判断**（决策点 6.1 选项 A 的落地细节），不能用 NULLIF 哨兵
4. executor 的 Upsert/UpsertBatch 生成层目前只有 COALESCE 无 NULLIF——**rblogserver 落地需在业务 SQL/executor 层引入 NULLIF 哨兵支持**（executor 改动方案未定，可业务侧自定义 SQL 或扩展 executor）

### 4.7 UpsertPolicy 方案设计（2026-08-24 拍板暂定，未实施）

> 决策链：§4.6 暴露 NULLIF 哨兵 + status CASE 需求 → 若由业务侧写 → 双方言各写一份（MERGE vs ON DUPLICATE KEY），违反「业务无方言感知」设计原则 → 拍板：**复杂度藏进 executor**，业务只声明列语义一次。

**核心约束（为什么 executor 不能全自动）**：executor 无法从列名/值推断"0 对 end_time 是哨兵、对 status 是合法值"——两个 0 语义相反。所以形态是：**业务声明一次列语义（policy），executor 承担全部双方言 SQL 生成**。

**API 形态**（可选参数，nil = 现状行为，向后兼容）：

```go
// UpsertPolicy 声明 upsert 的列级更新语义；nil 字段 = 默认 COALESCE 行为
type UpsertPolicy struct {
    // Sentinel 哨兵列：值等于哨兵视为"没带"，不覆盖已有值
    // 生成：col = COALESCE(NULLIF(source.col, 哨兵), target.col)
    // 例：{"end_time_unix_nano": 0, "cost_ns": 0, "http_route": ""}
    Sentinel map[string]interface{}
    // TerminalStatus 终态列：目标已是终态（≠哨兵值）时锁死，后到消息不覆盖
    // 生成：col = CASE WHEN target.col <> 哨兵 THEN target.col ELSE source.col END
    // 例：{"status": 0}   // 0=PROCESSING 非终态，1/2/3 终态
    TerminalStatus map[string]interface{}
}
```

**rblogserver 调用点**（一次声明，rb_trace 一张表）：

```go
exec.Upsert(ctx, "rb_trace", columns, args, "span_id", valueTypes, &UpsertPolicy{
    Sentinel:       map[string]interface{}{"end_time_unix_nano": 0, "cost_ns": 0, "http_route": ""},
    TerminalStatus: map[string]interface{}{"status": 0},
})
```

**双方言 SQL 生成**（差异全在 executor 模板内）：

| 列 | openGauss | MySQL |
|---|---|---|
| 哨兵列 | `end_time_unix_nano = COALESCE(NULLIF(source.end_time_unix_nano, 0), target.end_time_unix_nano)` | `COALESCE(NULLIF(VALUES(end_time_unix_nano), 0), end_time_unix_nano)` |
| 终态列 | `status = CASE WHEN target.status <> 0 THEN target.status ELSE source.status END` | `CASE WHEN status <> 0 THEN status ELSE VALUES(status) END` |
| 普通列 | `COALESCE(source.col, target.col)`（现状） | `COALESCE(VALUES(col), col)`（现状） |

**设计要点**：

- 业务调用点不变：一行 Upsert + 多传一个 policy；复杂度确实进 executor（双方言模板、valueTypes、NULLIF、CASE 全在内部，业务零方言感知）
- 通用性：哨兵问题（NOT NULL + DEFAULT 0 的表）与终态问题（状态机表）是通用模式，非 rblogserver 特例——进 executor 合理
- 向后兼容：policy=nil 生成现状 SQL，现有集成测试 A-H 零改动
- 与方案 A（updateColumns，design-upsert-contract.md §三）**正交可叠加**：A 解决"更新列集子集"，policy 解决"NOT NULL 哨兵 + 终态保护"
- 参数校验：policy key 必须在 columns 中、不能是 conflictKey

**实施范围（待实施）**：

- executor：UpsertPolicy 类型 + Upsert/UpsertBatch 签名加可选参数 + UpsertSQL/UpsertBatchSQL 模板加哨兵/终态分支（双方言）
- 测试：单元（SQL 生成断言）+ 集成（三库哨兵/终态用例，复用现有框架）
- 文档：README Upsert 章节 + 代码注释同步

**被否选项（决策记录）**：

| 方案 | 否决理由 |
|---|---|
| 业务侧手写 upsert SQL | 双方言各写一份，违反方言屏蔽原则，放弃 executor 三库集成测试保障 |
| 业务侧包一层 | 无法绕开 executor 生成层，等于手写 |
| DDL 改可空（DEFAULT NULL） | 读路径 3 处硬伤（ListTraces/ListTimeoutTraces Scan NULL 进 int64 报错、biz.Trace 实体改 NullInt64）+ 存量迁移 + start_time 也会 NULL（end 先到补插）+ 几乎每列都有"某类消息不带"——复杂度转移且总量更大；status 的 CASE 仍躲不掉 |
| 枚举重排（PROCESSING=1 起） | 全链路破坏性变更（协议/数据迁移/调用方），收益仅文档心智层；终态保护 CASE 仍必需（`<> 0` 变 `<> 1`） |

---

## 五、executor Upsert API（详）

### 5.1 单行 Upsert

```go
// Executor.Upsert 执行原子 upsert（含 COALESCE 幂等保护）
exec.Upsert(ctx, table, columns []string, args []interface{},
            conflictKey string, valueTypes []string) (sql.Result, error)
```

| 参数 | 说明 |
|------|------|
| `table` | 目标表名 |
| `columns` | 所有写入列（含 conflictKey），VALUES 顺序一致 |
| `args` | 列参数值，len(args) == len(columns) |
| `conflictKey` | 冲突分辨列（必须为 columns 之一；路线 B：单列 spanid） |
| `valueTypes` | 与 columns 对应的 SQL 类型（MySQL 传 nil；openGauss 含可空时间戳时必传） |

**ctx 无 deadline 且 defaultTimeout > 0 时自动附加默认超时；已有 deadline 透传**。

### 5.2 批量 Upsert（新增）

```go
// Executor.UpsertBatch 执行多行原子 upsert（rows 多行，单条 SQL）
exec.UpsertBatch(ctx, table, columns []string, rows [][]interface{},
                 conflictKey string, valueTypes []string) (sql.Result, error)
```

| 参数 | 说明 |
|------|------|
| `rows` | 多行参数，len(rows) = rowCount，len(rows[i]) == len(columns) |
| 其他 | 同 Upsert |

**调用约束**：
- 单条 SQL 处理多行，SQL 往返从 N 降为 1
- 多行原子：单条 SQL 中所有行独立判断冲突/更新，全批要么全成功要么全失败
- openGauss 列含可空时间戳时 valueTypes **必须传**（多行场景每行每列 `$N::TYPE`）

### 5.3 三坑实战（必读）

| 问题 | 触发场景 | 修复 |
|------|---------|------|
| **MySQL Scan error: `[]uint8` → `time.Time`** | 集成测试读 TIMESTAMP 列 | DSN 加 `parseTime=true&loc=UTC` |
| **openGauss 42P38: "COALESCE types text and timestamp cannot be matched"** | 单行 NULL 时间列 / 多行 VALUES 子查询 | UpsertSQL/UpsertBatchSQL 接受 `valueTypes` 参数；openGauss 生成 `$N::TYPE` |
| **openGauss 42P10: "Columns referenced in the ON Clause cannot be updated"** | UPDATE SET 含 conflictKey 列 | 双方言统一跳过 conflictKey 列 |

---

## 六、批量写入（详 — 阶段 1 新增）

### 6.1 为什么需要批量

单行 upsert 已消除顺序依赖（span 两次写入因果依赖解锁），但单 span 仍需 2 SQL（start + end）。**批量攒批**进一步减少 SQL 往返次数：

- 攒批 N 行 → 1 条 UpsertBatch 单 SQL
- 适合消费端攒批落库场景（消息缓冲到 N 条后一次写入）
- rblogserver 消费端 XReadGroup count=10 天然可与攒批契合

### 6.2 双方言多行 SQL 生成

| 数据库 | SQL |
|--------|-----|
| MySQL/TiDB | `INSERT INTO t (cols) VALUES (?,...),(?,...),... ON DUPLICATE KEY UPDATE col=COALESCE(VALUES(col),col),...`（UPDATE SET 仅一份；多行 VALUES 用逗号连接） |
| openGauss PG | `MERGE INTO t AS target USING (VALUES (?::TYPE,...), (?::TYPE,...), ...) AS source(cols) ON target.<key>=source.<key> WHEN MATCHED THEN UPDATE SET ... WHEN NOT MATCHED THEN INSERT ...`（每行每列 `$N::TYPE`） |

**单行=多行一致性**：`UpsertBatchSQL(..., rowCount=1, ...)` 输出与 `UpsertSQL(...)` 完全相同。

### 6.3 性能结论（统一口径 ns/span）

| 数据库 | 并发档位 | 单行 ns/span | 批量 ns/span（batchSize=50） | 加速（batch vs 单行 upsert） |
|--------|---------|------------|-----------------------|--------------------------|
| MySQL | p6 (48g) | 170µs | **14.7µs** | **11.6x** |
| MySQL | p12 (96g) | 147µs | **12.5µs** | **11.7x** |
| openGauss PG | p6 (48g) | 127µs | **17.7µs** | **7.2x** |
| openGauss PG | p12 (96g) | 134µs | **19.9µs** | **6.7x** |

**关键事实**：
- **批量相对单行 upsert 的加速比随并发升高而收敛**：MySQL 11.6x (p6) ≈ 11.7x (p12)；openGauss 7.2x → 6.7x。低并发下攒批省 SQL 往返收益最大；高并发 group commit 已摊薄往返，批量收益缩小。
- **openGauss 批量追平 MySQL**：p6/p12 下 openGauss batch 17.7/19.9µs vs MySQL 14.7/12.5µs（差距 ~1.3 倍）。之前的"openGauss 慢"结论（单行档位 2-20 倍）在批量下被打破——批量是 openGauss 性能追平 MySQL 的关键。
- **绝对延迟**：批量单 span 已降至微秒级（10-30µs 量级），比单行并发方案再上一个量级。
- **p12 vs p6 边际收益趋零**：MySQL upsert 170→147µs、batch 14.7→12.5µs；openGauss upsert 127→134µs、batch 17.7→19.9µs。**96 goroutine 没有额外收益**——消费端 worker 配到 p6（48g）已到平台期。

### 6.4 方案选择决策矩阵

| 场景 | 推荐方案 | 理由 |
|------|---------|------|
| 低延迟要求（< 1ms 尾延迟） | 单行 Upsert | 攒批本身引入 buffer 等待延迟（batchSize=50 × 单条延迟 ≈ 几十 ms 积累） |
| 高吞吐（消息缓冲后批量落库） | UpsertBatch | SQL 往返减少 25x（batchSize=50），绝对吞吐上一个量级 |
| rblogserver 消费 Redis Stream | UpsertBatch | XReadGroup 已攒批（read_count=10），与 UpsertBatch 攒批天然契合 |
| 落地建议 | 单行+批量双轨 | 默认单行（低延迟）；攒批窗口开启时切批量（高吞吐）—— 业务指标驱动 |

### 6.5 单元 + 集成测试覆盖

- 单元测试（`upsert_test.go`）：双方言单行=多行一致性 / 多行占位符数 / ConvertQuery 端到端 $N 连续编号 / 参数校验 / nil db 守卫
- 集成测试（`upsert_integration_test.go`）：用例 G 多行混合 + 用例 H 批量幂等重放（三库全过）

---

## 七、性能结论（详）

### 7.0 测试矩阵与口径

**矩阵（3 方案 × 4 形态 × 2 库）**：

| 方案 | 串行 (1g) | p1 (8g) | p6 (48g) | p12 (96g) |
|------|----------|---------|----------|-----------|
| INSERT+UPDATE | ✅ | ✅ | ✅ | ✅ |
| Upsert | ✅ | ✅ | ✅ | ✅ |
| UpsertBatch (50行/批) | ✅（阶段 2 补测） | ✅ | ✅ | ✅ |

`SetParallelism(p)` 是 GOMAXPROCS 倍率：实际 goroutine 数 = p × GOMAXPROCS（当前环境 GOMAXPROCS=8）。

**统一口径 ns/span**：
- 单行档位：1 迭代 = 1 span（start+end 双消息 / 2 SQL）→ ns/op = ns/span
- 批量档位：1 迭代 = 25 span（50 行 / 1 SQL）→ ns/span = ns/op ÷ 25

**轮次**：count=3（p1 档波动较大，3 轮仅作方向参考；p6/p12 相对稳定，结论可用）。

### 7.1 性能矩阵（ns/span，3 轮中位）

**MySQL 5.7**

| 形态 | INSERT+UPDATE | Upsert | UpsertBatch |
|------|--------------|--------|-------------|
| Serial (1g) | 3,450µs | 2,963µs | **113µs** |
| p1 (8g) | 618µs | 838µs* | 31.5µs |
| p6 (48g) | 186µs | 170µs | **14.7µs** |
| p12 (96g) | 186µs | 147µs | **12.5µs** |

**openGauss 7.0（PG 模式）**

| 形态 | INSERT+UPDATE | Upsert | UpsertBatch |
|------|--------------|--------|-------------|
| Serial (1g) | 9,539µs | 3,158µs | **534µs** |
| p1 (8g) | 2,088µs | 770µs* | 55.8µs |
| p6 (48g) | **2,581µs** | **127µs** | **17.7µs** |
| p12 (96g) | **2,579µs** | **134µs** | 19.9µs |

\* p1 档波动大（8 goroutine 下 group commit 摊薄不足 + 启动竞争），3 轮样本不足，只作参考不作结论。

### 7.2 加速比（vs 同形态 INSERT+UPDATE）

**MySQL**

| 形态 | Upsert | UpsertBatch |
|------|--------|-------------|
| Serial | 1.16x | 30.5x |
| p6 | 1.09x | 12.7x |
| p12 | 1.27x | 14.9x |

**openGauss**

| 形态 | Upsert | UpsertBatch |
|------|--------|-------------|
| Serial | 3.02x | 17.9x |
| p6 | **20.3x** | **145x** |
| p12 | **19.3x** | **129x** |

### 7.3 批量相对单行 upsert 加速（关注"攒批本身的收益"）

| 数据库 | p6 | p12 |
|--------|----|----|
| MySQL | 11.6x | 11.7x |
| openGauss | 7.2x | 6.7x |

低并发下攒批省 SQL 往返收益最大；高并发 group commit 已摊薄往返，批量收益缩小。

### 7.4 核心发现

1. **openGauss 方案一并发退化（新发现）**：方案一（INSERT+UPDATE）p1 2.09ms → p6 2.58ms——失败 INSERT 路径在并发下争抢放大；而 Upsert 随并发持续下降（770→127µs，group commit 生效）。所以 openGauss 加速比从 p1 的 2.7x 飙到 p6 的 **20.3x**。

2. **openGauss 批量追平 MySQL（重大发现）**：p6/p12 下 openGauss batch 17.7/19.9µs vs MySQL 14.7/12.5µs——**差距从单行的 2-20 倍缩小到 ~1.3 倍**。之前的"openGauss 慢"结论被批量打破：批量是 openGauss 性能追平 MySQL 的关键。

3. **MySQL 单行两档（INSERT+UPDATE vs Upsert）性能接近**（1.09~1.27x）——选型应基于正确性/简洁性（方案二代码更简单，正确性风险更低），不基于性能。

4. **p12 vs p6 边际收益趋零**：batch 两库基本持平或略退化；upsert 单行同理。**96 goroutine 没有额外收益**——消费端 worker 配到 p6（48g，约等于 `SetParallelism(6)` 在 8 核机器上）已到平台期。

5. **串行批量（单消费者攒批，rblogserver 现状）**：MySQL 113µs、openGauss 534µs——相对串行单行提升 26x / 5.9x。**不动架构（单 consumer）也能拿主要收益**——这是补测串行批量的最大价值，rblogserver 落地不必先做并行化即可拿到批量收益。

6. **多轮稳定性纪律**：count=3 不足以稳定 p1 档（低并发下 group commit 摊薄不足，噪声敏感）；p6/p12 相对稳定（group commit 摊薄到位）。方向性结论（"openGauss 批量追平 MySQL""p6 到平台期"）成立；精确数字待 count=10 定稿。

---

## 八、生产落地建议

### 8.1 openGauss 生产

**方案二必选**：
- p6/p12 单行加速 19~20x（3 轮中位，对比方案一并发争抢退化放大）
- 串行加速 3.02x
- 批量相对方案一 p6/p12 加速 129~145x；相对单行 upsert 6.7~7.2x
- openGauss 批量追平 MySQL（17.7µs vs 14.7µs，差距从单行 2-20x 缩小到 1.3x）
- 不仅是性能优化，是**必须规避失败 INSERT 异常路径的架构要求**

**关键配置**：
- DSN：`postgres://...?sslmode=disable&timezone=UTC`
- valueTypes：**必传**（无条件，见 §4.5）——按 rb_trace 列类型集中定义（VARCHAR/BIGINT/SMALLINT/...）
- 路线 B：`UNIQUE(spanid)` 单列唯一 + 冲突键单列 spanid
- **COALESCE 修正落地形态 = UpsertPolicy**（§4.7，暂定待实施）：Sentinel 哨兵列（end_time_unix_nano/cost_ns=0、http_route=''）+ TerminalStatus（status=0）——业务声明一次，executor 生成双方言 SQL

### 8.2 MySQL 生产

**方案二仍推荐**，理由从性能修正为**简洁性 + 未来扩展**：
- 性能差距 1.09~1.27x（p6/p12）在噪声内
- 决策依据：方案二单条原子 SQL + 无应用层分支 → 正确性天然由 DB 保证

**关键配置**：
- DSN：`...?charset=utf8&loc=UTC&parseTime=true`
- valueTypes：传 nil

### 8.3 客户端协议前提

upsert NOT MATCHED 补插需要完整行重建字段。**生产落地建议**（关键前提）：

- **上游业务（客户端）发送 end 日志时携带完整 span 信息（start_time + end_time）**
- start 日志只带 start_time（end_time=NULL）
- 服务端无需关心两条消息到达顺序，原子 upsert 收敛成完整单行

rblogserver 侧落地需配套：`validateUpdate` 不再清除创建字段、end 报文携带创建字段（涉及调用方协议改造 + rblogserver 端校验调整）。

### 8.4 批量落地权衡

| 场景 | 推荐 | 实测支撑 |
|------|------|---------|
| 低延迟（< 1ms 尾延迟） | 单行 Upsert | 攒批本身引入 buffer 等待延迟（batchSize=50 × 单条延迟） |
| 高吞吐（消息缓冲后批量落库） | UpsertBatch（batchSize=50） | MySQL 12-15µs/span、openGauss 17-20µs/span（p6/p12 下） |
| rblogserver 单 consumer 现状（不改造架构） | UpsertBatch + 攒批 | 串行批量 MySQL 113µs / openGauss 534µs（vs 串行单行 26x / 5.9x 提升） |
| worker 池并发度 | `SetParallelism(6)` 级别（≈48 goroutine @ 8 核） | p12 (96g) 无额外收益，到 p6 已平台期 |
| 混合 | 单行+批量双轨，按业务指标驱动切换 | — |

### 8.5 rblogserver 落地指针

详见 `rblogserver/.opencode/tracking/upsert-落地.md`（独立项目 tracking）：
- 协议改造（双侧）/ DDL 调整（单列 UNIQUE）/ repo 接入 Upsert / 消费者解除串行 / CAS 语义决策点

---

## 九、文档与代码索引

### 9.1 内部文档

| 主题 | 路径 |
|------|------|
| openGauss 行/列存分区表 PK/UNIQUE 规则（E1-E4 实证） | `Practice/06-数据库/openGauss/docs/og-通用-分区.md` §5 |
| 数据库方法论（含 affected 跨库一致性） | `Practice/06-数据库/docs/数据库指南.md` |
| rblogserver 落地清单（独立项目 tracking） | `rblogserver/.opencode/tracking/upsert-落地.md` |

### 9.2 代码

| 模块 | 路径 |
|------|------|
| executor Dialect 接口（UpsertSQL + UpsertBatchSQL） | `Practice/06-数据库/benchmark/executor/dialect.go` |
| MySQL 方言 Upsert / UpsertBatch 实现 | `Practice/06-数据库/benchmark/executor/mysql.go` |
| openGauss 方言 Upsert / UpsertBatch 实现 | `Practice/06-数据库/benchmark/executor/opengauss.go` |
| Executor.Upsert / UpsertBatch | `Practice/06-数据库/benchmark/executor/executor.go` |
| 单元测试（SQL 生成 + 参数校验 + 守卫） | `Practice/06-数据库/benchmark/executor/upsert_test.go` |
| 集成测试（用例 A-H 三库） | `Practice/06-数据库/benchmark/executor/upsert_integration_test.go` |
| benchmark 代码（4 函数 × 2 库） | `Practice/06-数据库/benchmark/rowstore/bench_upsert_test.go` |
| benchmark 正确性测试（5 用例 × 2 库） | `Practice/06-数据库/benchmark/rowstore/upsert_correctness_test.go` |
| rblogserver repo 侧（待改造） | `rblogserver/internal/data/trace_repo.go` |
| rblogserver 消费者（待改造） | `rblogserver/internal/biz/consumer.go` |

### 9.3 设计依据

| 主题 | 路径 |
|------|------|
| 客户端架构设计（丢失治理 / 文件治理 / 状态机 / 积压死锁 / B' 档终稿） | `Practice/系统设计/日志系统设计/client-v2-内存直发落盘兜底.md`（合并自原 design-log-上报客户端架构.md） |
| 性能测试方法论 | `Practice/11-Go/testing/09-数据库性能测试.md` |
| 测试场景配置（t_upsert 表设计） | `Practice/06-数据库/benchmark/docs/01-scenarios.md` |