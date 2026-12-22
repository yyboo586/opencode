---
title: 时区练手任务
type: task
domain: 时间处理
tags: [时区, UTC, time.Time, Parse, ParseInLocation, DSN, MySQL, 练手, 端到端]
summary: 时区 5 个递进练手任务（编号 0-4 连续）：概念/Go 构造/Parse 陷阱/MySQL 端到端/全景状态转换。所有 Go 代码集中在 lab/ 下的 mytz module。
---

# 时区练手任务

<!-- STATUS: 2026-07-09 | 5 个练手任务全部待开始 | 编号规则：Task 0-4 连续，子任务 n.m | Go 代码集中 lab/mytz -->

> 跨 5 个任务，从纸笔概念 → Go 代码 → MySQL 端到端 → 全景追踪，把"差 8 小时"类 bug 的根因练到手。
> **环境**：Go 1.21+ + MySQL（用户自行准备容器）。
> **代码集中**：所有 Go 代码在 `lab/` 下一个 module，文件名按子任务编号。

---

## 任务路线图

| # | 主题 | 代码 | MySQL | 状态 |
|---|------|:---:|:---:|------|
| 0 | 时区核心概念 | ✗ | ✗ | 待开始 |
| 1 | Go time.Time 构造 | ✓ | ✗ | 待开始 |
| 2 | Parse 陷阱合集 | ✓ | ✗ | 待开始 |
| 3 | MySQL 端到端 | ✓ | ✓ | 待开始 |
| 4 | 全景状态转换追踪 | ✓ | ✓ | 待开始 |

---

## Task 0: 时区核心概念（纸笔，不写代码）

**场景**：用"绝对时刻 vs 墙上时钟"两个概念 + UTC + 时区存储策略，扫清后端时区术语盲区。

**参考**：[时区与时间处理.md §1](../../06-数据库/docs/时区与时间处理.md)

**代码**：不需要。

### 任务 0.1 — 绝对时刻 vs 墙上时钟

- 目标：用纸笔画"同一个绝对时刻 11:30 UTC" 在三地钟表上看到的不同墙钟
- 操作：在纸上画三个钟面，填上 `2026-06-09 11:30 UTC` 这个绝对时刻
  - 北京钟面：`19:30` (UTC+8)
  - 伦敦钟面：`11:30` (UTC+0)
  - 纽约钟面：`06:30` (UTC-5)
- 验证：能解释"为什么 `Unix()` 同一份代码 = 同一秒数，不同时区看着墙钟不同"

### 任务 0.2 — UTC + 存储策略二选一

- 目标：理解"为什么永远用 `Asia/Shanghai`，不要用 `CST`" + DB 端如何选择 `DATETIME` vs `TIMESTAMP`
- 操作：
  - 写出 `CST` 的 3 种含义（China Standard Time / Central Standard Time / Cuba Standard Time）—— 歧义
  - 写表对比：MySQL `DATETIME`（字面时间，无时区标记） vs `TIMESTAMP`（内部归一化为 UTC）
  - 关键问答："写 `19:30:00` 进 `DATETIME` 后，DB 怎么知道这是哪个时区的 19:30？" → **不知道，全凭约定**
- 验证：能解释"绝对时刻 = `Unix()` 秒数 = `time.Time{ext}`；墙上时钟 = `Format()` 字符串 = 展示层产物"

---

## Task 1: Go time.Time 结构 + 构造方式

**场景**：亲手验证 time.Time 三字段 + 四种构造方式 + `In()` 只换标签。

**参考**：[时区与时间处理.md §2](../../06-数据库/docs/时区与时间处理.md)

**文件**：`lab/task01_time_struct_test.go`（建议表驱动）

### 任务 1.1 — time.Time 三字段 + In() 只换标签

- 目标：验证 `t.In(loc)` 不改绝对时刻，只换 `loc` 标签
- 操作：
  ```go
  t := time.Date(2026, 6, 9, 11, 30, 0, 0, time.UTC)
  cst := time.FixedZone("CST", 8*60*60)
  t2 := t.In(cst)
  // 断言：t.Equal(t2) 为 true（绝对时刻相同）
  // 断言：t2.String() != t.String()（墙钟不同：19:30 vs 11:30）
  ```
- 验证：`Unix()` 两个值相等；`String()` 不相等

### 任务 1.2 — Parse vs ParseInLocation 差异

- 目标：复现"字符串 `19:30` 是北京时间，被 `Parse` 当作 UTC 处理" → 偏 8h
- 操作：
  ```go
  t1, _ := time.Parse("2006-01-02 15:04:05", "2026-06-09 19:30:00")
  // t1 = {ext: 19:30 UTC, loc: UTC}
  
  cst, _ := time.LoadLocation("Asia/Shanghai")
  t2, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-06-09 19:30:00", cst)
  // t2 = {ext: 11:30 UTC, loc: Asia/Shanghai}
  
  // 断言：t1.Unix() != t2.Unix()（差 28800 秒 = 8 小时）
  ```
- 验证：理解 `Parse` 暗藏的"layout 无时区 = UTC"陷阱

### 任务 1.3 — Format 两种风格

- 目标：对比"丢时区"和"带时区"两种序列化
- 操作：同一个 `t = {ext: 11:30 UTC, loc: CST}`，分别：
  - `t.Format("2006-01-02 15:04:05")` → `"2026-06-09 19:30:00"`（丢时区）
  - `t.Format(time.RFC3339)` → `"2026-06-09T19:30:00+08:00"`（带 +08:00）
- 验证：知道 `go-sql-driver/mysql` 用前一种，`pgx` 用后一种

---

## Task 2: Parse 陷阱合集（5 常见错误的前 3 个）

**场景**：亲手复现 → 修复，每个错误用独立测试函数 + 1 个表驱动整合。

**参考**：[时区与时间处理.md §4 错误 #1/#4/#5](../../06-数据库/docs/时区与时间处理.md)

**文件**：`lab/task02_parse_traps_test.go`

### 任务 2.1 — 错误 #1：time.Parse vs ParseInLocation

- 目标：复现"前端传 `19:30` 不带时区，后端用 `Parse` 当作 UTC"
- 操作：
  ```go
  // 错误代码
  t, _ := time.Parse("2006-01-02 15:04:05", "2026-06-09 19:30:00")
  // 用户实际在北京 → 期望 19:30 CST = 11:30 UTC
  // 实际：t.Unix() = 北京 19:30 CST 的秒数 = 偏 8h
  ```
- 修复：`time.ParseInLocation(..., cst)` → 绝对时刻正确
- 验证：表驱动测试 #1 错误 vs #2 修复后的 Unix() 对比

### 任务 2.2 — 错误 #4：前端不带时区 + 后端裸 Parse

- 目标：模拟 HTTP 请求场景，JSON 不带时区信息
- 操作：定义一个 `Req{Date string}` 结构体，模拟 `{"date": "2026-06-09 19:30:00"}` 进来
  - 错误路径：直接 `time.Parse` → 偏 8h
  - 正确路径：先 `time.LoadLocation("Asia/Shanghai")` → `ParseInLocation`
- 验证：表驱动测试错误 vs 正确

### 任务 2.3 — 错误 #5：DB 读出 time.Time 不调 Local() 直接 Format

- 目标：模拟从 DB 读出 time.Time 后，前端看到 UTC 时间
- 操作：
  ```go
  // 模拟从 MySQL DATETIME 读出的 time.Time
  t, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-06-09 19:30:00", time.UTC)
  // t = {ext: 19:30 UTC, loc: UTC}
  
  // 错误：直接 Format
  t.Format("2006-01-02 15:04:05")  // → "2026-06-09 19:30:00"（UTC 墙钟）
  
  // 正确：t.In(cst).Format(...)
  t.In(cst).Format("2006-01-02 15:04:05")  // → "2026-06-09 03:30:00"（CST 墙钟 = UTC+8）
  ```
- 验证：表驱动测试 错误/正确

---

## Task 3: MySQL 端到端

**场景**：用真实 MySQL 容器 + DSN loc 参数，验证"差 8 小时"在 Go → DB → Go 链路上怎么发生。

**前提**：用户自行起 MySQL 容器（建议 MySQL 8.0+）—— `docker run -d -e MYSQL_ROOT_PASSWORD=test -p 3306:3306 mysql:8.0`

**参考**：[MySQL/时区与时间类型.md](../../06-数据库/MySQL/docs/时区与时间类型.md)

**文件**：`lab/task03_mysql_tz_test.go`

### 任务 3.1 — DSN loc + DATETIME vs TIMESTAMP 对比

- 目标：用同一个 Go time.Time，分别写入 DATETIME 和 TIMESTAMP 列，验证 DSN loc 的转换效果
- 操作：
  ```go
  loc, _ := time.LoadLocation("Asia/Shanghai")
  cst := time.FixedZone("CST", 8*60*60)
  t := time.Date(2026, 6, 9, 19, 30, 0, 0, cst)  // 北京 19:30 = UTC 11:30
  
  db, _ := sql.Open("mysql", "root:test@tcp(127.0.0.1:3306)/tzlab?loc=Asia%2FShanghai&parseTime=true")
  
  // 写入
  db.Exec("INSERT INTO dt_col VALUES (?)", t)
  db.Exec("INSERT INTO ts_col VALUES (?)", t)
  
  // 读出 + 验证
  // DATETIME: 存的是 wall-clock = "2026-06-09 19:30:00"（无时区），读出仍是 19:30 UTC（无时区标记）
  // TIMESTAMP: 存的是 UTC 绝对时刻，读出时 DSN loc 换标签 → 19:30 CST
  ```
- 验证：理解"为什么 prod 用 TIMESTAMP 不用 DATETIME"（TIMESTAMP 保留时区信息）

### 任务 3.2 — 驱动写 DB 的真实链路

- 目标：理解驱动做了什么 → 理解 wall-clock 怎么进入 DB
- 操作：先打 `t` 写入前的 `String()`、再打驱动内部转换后的 wall-clock 字符串
  ```go
  fmt.Println(t.String())  // "2026-06-09 19:30:00 +0800 CST"
  // go-sql-driver 做的事：
  // 1. t.In(DSN.loc)  // 换标签（如果 loc 已是 DSN.loc 则不动）
  // 2. 取 wall-clock  // 墙钟数字 = 年月日时分秒
  // 3. 拼成 "2026-06-09 19:30:00"
  // 4. 发送到 MySQL
  ```
- 验证：能回答"驱动层是否做 `t.In(DSN.loc)`？绝对时刻还是墙钟进入 DB？"

### 任务 3.3 — 读回验证

- 目标：DATETIME 列读出无时区，TIMESTAMP 列读出按 DSN loc 转换
- 操作：
  ```go
  var dtRead time.Time
  var tsRead time.Time
  db.QueryRow("SELECT * FROM dt_col WHERE id=1").Scan(&dtRead)
  db.QueryRow("SELECT * FROM ts_col WHERE id=1").Scan(&tsRead)
  
  fmt.Println(dtRead.Location())  // UTC（默认无时区）
  fmt.Println(tsRead.Location())  // Asia/Shanghai（DSN loc 生效）
  ```
- 验证：理解"DATETIME 丢时区 = 不知道原始是哪个时区；TIMESTAMP 保留时区 = 读出时按 DSN loc 还原"

---

## Task 4: 全景状态转换追踪

**场景**：从 Parse 到 HTTP JSON 输出，追踪一个值在所有组件间的每次状态转换。

**参考**：[时区与时间处理.md §4 实战答错根因](../../06-数据库/docs/时区与时间处理.md)

**文件**：`lab/task04_e2e_trace_test.go`

### 任务 4.1 — 端到端 7 步状态转换日志

- 目标：写一个模拟 HTTP handler 链路，**在每一步打印 `t.String() / t.Unix() / t.Location()`**
- 操作：
  ```
  1. 前端 JSON `{"date": "2026-06-09 19:30:00"}` 进 → 后端 ParseInLocation
  2. 后端 t.In(cst) → 业务处理
  3. 写入 MySQL DATETIME 列（驱动 In(DSN.loc)）
  4. MySQL 存储 wall-clock
  5. MySQL 读出 t → DSN loc 换标签
  6. t.In(cst).Format("2006-01-02 15:04:05") → HTTP JSON
  7. 前端显示
  ```
  每一步打 `t.Unix()`（绝对时刻，跨步骤应保持不变）+ `t.Location()`（标签，可能变）+ 墙钟字符串

- 验证：理解"为什么 `Unix()` 全程不变 = 绝对时刻未变；`Location()` 全程可能变 = 标签可换"

### 任务 4.2 — 决策树走一遍（差 8 小时排查）

- 目标：用决策树排查一个真实的"差 8 小时"bug
- 操作：自己造一个 bug（任选 5 个常见错误之一），用决策树 [§4](../../06-数据库/docs/时区与时间处理.md) 逐步排查
  - "DB 存的时间和预期差 N 小时"
  - N=8 → 时区偏移（CST vs UTC 之争）
  - 写入侧检查 → 定位到根因 → 修复
- 验证：能用决策树语言描述一个真实排查案例

---

## 完成标志

- 5 个 Task 的验证步骤全部通过
- 能解释：`time.Parse` vs `ParseInLocation`、`DATETIME` vs `TIMESTAMP`、DSN loc 的作用
- 能用决策树语言描述一个真实的"差 8 小时"排查案例
- 端到端链路的每一步能说出"绝对时刻变不变 / 标签变不变"
