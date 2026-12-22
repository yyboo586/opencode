---
title: openGauss 时区与时间类型
type: doc
domain: openGauss
tags: [openGauss, 时区, 时间类型, DATETIME, TIMESTAMP, TIMESTAMPTZ, pgx, 精度]
summary: openGauss 视角的时区与时间类型专题（以 PG 模式为主线，仓库当前唯一使用场景）：PG 模式类型映射（TIMESTAMP = MySQL DATETIME / TIMESTAMPTZ = MySQL TIMESTAMP）、DATETIME 在 PG 模式不可用、pgx 驱动不归一化、openGauss 端到端数据流。精度四舍五入和跨库方案见通用文档。
---

# openGauss 时区与时间类型

> 本文档讲 **openGauss 视角**的时区与时间类型行为。
> 通用原理（UTC 概念、`time.Time` 内部结构、决策树、Go 速查、跨库实践） → [06-数据库/docs/时区与时间处理.md](../../docs/时区与时间处理.md)
> MySQL 视角 → [MySQL/docs/时区与时间类型.md](../../MySQL/docs/时区与时间类型.md)

---

## 一、PG 模式时间类型语义（仓库当前唯一使用场景）

### 1.1 TIMESTAMP 类型映射（PG 模式 ↔ MySQL）

| openGauss PG 模式写法 | 实际类型 | MySQL 对应 | 说明 |
|----------------------|---------|-----------|------|
| `TIMESTAMP`（裸写） | `timestamp without time zone` | **= `DATETIME`** | 字面存，不随时区变化 |
| `TIMESTAMPTZ` | `timestamp with time zone` | **= `TIMESTAMP`** | UTC 归一化，按 session timezone 显示 |
| `TIMESTAMP WITHOUT TIME ZONE` | `without time zone` | = `DATETIME` | 显式等价于裸写 `TIMESTAMP` |
| `TIMESTAMP WITH TIME ZONE` | `with time zone` | = `TIMESTAMP` | 显式等价于 `TIMESTAMPTZ` |

**结论**：PG 模式（RC3）下裸写 `TIMESTAMP` 已是 `timestamp without time zone`，**与 MySQL `DATETIME` 语义一致**。但**建议统一显式写 `TIMESTAMP WITHOUT TIME ZONE`**——裸写行为随版本/模式变化（RC1 三模式带时区、B 模式至今仍带时区），显式写法跨版本、跨模式无歧义，防御未来切版本。

> 📚 RC3 实证（2026-06-30，三模式对照）：[investigation/调查-类型与时间.md §三](investigation/调查-类型与时间.md)

### 1.2 `DATETIME` 在 PG 模式下不可用

| 兼容模式 | 写 `DATETIME` 结果 |
|---------|-------------------|
| **PG 模式**（仓库统一） | ❌ 直接报 `type "datetime" does not exist` |
| A 模式 | ❌ 同上 |
| B 模式 | ✅ dolphin 解析器别名 → `timestamp without time zone` |

**业务影响**：PG 模式下从 MySQL `DATETIME` 迁移，业务层用 `TIMESTAMP`（裸写即可，见 §1.1）。如果不确定当前库是不是 PG 模式，写 `DATETIME` 试一下——报错就是 A/PG 模式，安全。

> 📚 调查实证：[investigation/调查-类型与时间.md §一](investigation/调查-类型与时间.md)

---

## 二、精度

openGauss `TIMESTAMP`（默认 `TIMESTAMP(0)`）对微秒**四舍五入**到整秒：≥ 500 进位，< 500 舍去。详细验证 + 跨数据库对照见 [通用文档 §精度对比](../../docs/时区与时间处理.md)。

| 精度声明 | 适用场景 |
|---------|---------|
| `TIMESTAMP` | 业务精度到秒（四舍五入可能造成边界 bug） |
| `TIMESTAMP(3)` | 毫秒精度 |
| `TIMESTAMP(6)` | **推荐**：微秒精度，跨数据库行为一致 |

> 列存额外行为见 [og-通用-列存指南.md](og-通用-列存指南.md)。

---

## 三、pgx 驱动时区归一化缺失

### 3.1 与 MySQL 驱动的对比

| 驱动 | 时区归一化行为 | DSN 参数 |
|------|--------------|---------|
| **MySQL 驱动**（`go-sql-driver/mysql`） | DSN `loc=UTC` 时自动转 UTC；`loc=Local` 时去时区 | `loc=UTC` / `loc=Local` |
| **pgx 驱动**（openGauss / PG） | **不自动**——`time.Time` 用 RFC3339 序列化（保留 `loc` 偏移）后原样发送，DB 层（`TIMESTAMPTZ` 列）做时区归一化 | `timezone=UTC`（只影响 SELECT 输出） |

**核心差异**：MySQL 驱动在**客户端**做时区归一化，pgx 在**服务端**做。pgx 的 DSN `timezone` 只影响 SELECT 输出（`time.Time` 解析后的 loc），**不影响写入**——写入时 pgx 永远保留 `time.Time.loc` 指向的偏移。

### 3.2 实际 bug 案例

```go
// Save 方法 - 写入
t_date := time.Now()  // 本地时间 CST (UTC+8)

// Query 方法 - 查询
builder.Where("date <= ?", q.EndDate.UTC())  // 转成 UTC 比较
```

| 操作 | 时间值 | 说明 |
|-----|--------|------|
| Save 存入 | 14:30:00 CST | 本地时间 |
| Query 比较 | 06:30:00 UTC | `.UTC()` 转换后 |
| 差距 | 8 小时 | CST = UTC+8 |

如果 `date` 列是 `TIMESTAMP WITHOUT TIME ZONE`，`date <= 06:30:00` 条件不满足，查不到刚插入的数据——**墙钟错位 8 小时**。

**根因**：MySQL DSN 带 `loc=UTC`，Go MySQL 驱动自动将所有 `time.Time` 转成 UTC 收发，"部分掩盖"了时区问题。pgx 驱动对 `TIMESTAMP WITHOUT TIME ZONE` 列不做此转换，真实暴露 8 小时偏移。

### 3.3 解决方案

**方案 A：使用 `TIMESTAMPTZ` 列（推荐）**——DB 层归一化，墙钟错位不会发生。

```sql
CREATE TABLE log (
    date TIMESTAMPTZ NOT NULL
);
```

**方案 B：写入前显式 `.UTC()`**——让 RFC3339 序列化结果带 `+00:00` 偏移。

```go
t_date := time.Now().UTC().Truncate(time.Second)
```

**方案 C：BIGINT 时间戳**——彻底规避时区问题，跨数据库一致。详见 [通用文档 §跨库实践](../../docs/时区与时间处理.md)。

### 3.4 常见错误模式：pgx 写入 `TIMESTAMP WITHOUT TIME ZONE` + 不设 DSN `timezone`

| 配置组合 | 后果 |
|---------|------|
| pgx 驱动 + `TIMESTAMP WITHOUT TIME ZONE` 列 + DSN 不设 `timezone` | 写入侧 pgx 用 RFC3339 序列化 `time.Time` 时保留 `+08:00` 偏移；openGauss 收到后按字面存（WITHOUT TIME ZONE 不感知偏移），墙钟值被当作字面字符串存入 → 读取时再被解读，**墙钟错位 8 小时** |

**对照 MySQL**：MySQL `DATETIME` + DSN `loc=UTC` 时，驱动会自动 `t.In(UTC)` 转换墙钟——pgx 不做这个转换，所以同样代码从 MySQL 迁到 openGauss 后真实暴露了 8 小时偏移。

**规避**：见 §3.3 方案 A/B。

---

## 四、端到端数据流（openGauss 视角）

```
前端 CST 字符串 "2026-06-09 19:30:00"
    │
    ▼ ① ParseInLocation(loc=CST)
    │   wall-clock "19:30 CST" → 绝对时刻 11:30 UTC
time.Time{ext: 11:30 UTC, loc: CST}
    │
    ▼ ② pgx 写入: RFC3339 序列化（保留时区偏移）
"2026-06-09T19:30:00+08:00"
    │
    ▼ ③ openGauss 入库: 看到 +08:00 → 标准化为 UTC
openGauss 内部: 11:30 UTC（绝对时刻正确）
    │
    │  ═══════════ DB 边界 ═══════════
    │
    ▼ ④ openGauss 查询输出
    │   session timezone=UTC: 内部 11:30 UTC → 输出 "11:30+00"
    │   session timezone=CST: 内部 11:30 UTC → 输出 "19:30+08"
pgx 解析 → time.Time{ext: 11:30 UTC, loc: 取决于返回的 offset}
    │
    ▼ .Local() 或 .In(cstLoc)
time.Time{ext: 11:30 UTC, loc: CST}
    │
    ▼ ⑤ Format("2006-01-02 15:04:05")
    │   绝对时刻 11:30 UTC + loc CST → 墙上时钟 "19:30"
"2026-06-09 19:30:00" → 前端 ✅
```

| 步骤 | 位置 | 做什么 | 时区换算？ |
|------|------|--------|----------|
| ① | Go Parse | CST 字符串 → 11:30 UTC 绝对时刻 | ✅ |
| ② | pgx 序列化 | RFC3339 保留偏移 | ❌（带偏移字符串化） |
| ③ | openGauss 入库 | +08:00 offset → 标准化为 UTC | ✅ |
| ④ | openGauss 查询 | UTC 内部 → session timezone 输出 | ✅（UTC-UTC 时是 identity） |
| ⑤ | Go Format | 绝对时刻 + loc → 墙钟字符串 | ❌（展示计算） |

**关键差异（与 MySQL 链路对比）**：

- MySQL 链路：只有步骤 ① 是真正的绝对时刻换算；其余是 wall clock 字符串处理
- **openGauss 链路：步骤 ③ 和 ④ 都是真正的绝对时刻换算**（DB 层标准化 + 输出换算）
- 后果：MySQL `DATETIME` 存的是字面字符串，openGauss `TIMESTAMPTZ` 存的是绝对时刻

---

## 关联文档

| 文档 | 关系 |
|------|------|
| [06-数据库/docs/时区与时间处理.md](../../docs/时区与时间处理.md) | 通用原理：UTC 概念、time.Time、决策树、Go 速查、**跨库实践（BIGINT / 迁移清单 / DSN 对照）** |
| [MySQL/docs/时区与时间类型.md](../../MySQL/docs/时区与时间类型.md) | MySQL 视角：DSN loc 详解、DATETIME/TIMESTAMP 对比、端到端流程图 |
| [README.md](README.md) | 版本相关特殊行为清单（含裸写 TIMESTAMP 默认带时区 §A5） |
| [og-基础操作.md](og-基础操作.md) | 日常操作单一入口（部署、连接、查询） |
| [og-通用-列存指南.md](og-通用-列存指南.md) | 列存专属行为（含时间精度） |

---

## 文档决策记录

- [2026-06-11] 替换原 openGauss-时区.md → 新建教学型时区与时间类型.md — 用户确认最终 3 份文档结构，原文档偏验证计划与教学型专题不匹配
- [2026-06-11] 保留 5 块 openGauss 特性：DATETIME 别名、TIMESTAMP 默认带时区、行/列存精度、SET TIME ZONE、pgx 不归一化 — 用户确认
- [2026-06-11] 原验证计划（12 条断言）不迁入 — 与教学型专题角色冲突；如需重新验证，新建 openGauss-时区-验证.md
- [2026-06-15] 追加 §1.4 常见错误模式（裸写 TIMESTAMP 误以为 WITHOUT TZ）、§5.6 常见错误模式（pgx + TIMESTAMP WITHOUT TIME ZONE + 不设 timezone） — 从通用文档 §四 错误组合 #3/#5 迁入
- [2026-08-05] 三份时区文档去重重构：主线改为 PG 模式（RC3）；删除 §5.2/5.3（pgx 写入/读取流程图与 §四 端到端重复）；§5.5 BIGINT 方案迁至通用文档"跨库实践"；精度节精简（仅留 openGauss 特有部分 + 链接通用文档）；修复章节编号断裂与 §1.2 空标题、修正 TIMESAMP 拼写；删除 SET TIME ZONE（与 PG 模式实际使用无关）。文档行数 309 → 232
