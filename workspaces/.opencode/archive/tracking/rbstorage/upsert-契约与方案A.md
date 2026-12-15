---
title: upsert 契约差异与方案 A（updateColumns）
type: task
topic: upsert-契约
status: 已放弃
date: 2026-08-18
updated: 2026-10-24
repo: rbstorage
summary: upsert 契约差异与方案 A 设计；已放弃，仅存档
tags: [upsert, 契约差异, 合并语义, 设置语义, updateColumns, 方案A]
---

> **结案（2026-10-11 用户拍板放弃）**：方案 A（updateColumns）不再推进。Executor 模块不含 Upsert（2026-10-08 独立化时移除，原 v1.0 设计的 UpsertPolicy 一并放弃，见 Executor README §演进边界）。

# upsert 契约差异与方案 A（updateColumns）设计

> 来源：2026-08-18 会话（"executor upsert 是原子性的吗"→ 测试覆盖核查 → 两仓库契约差异 → 方案 A 设计 → 用户拍板"暂不考虑 rbiotserver，优先 rblogserver"）。
> 本文锁定：三层关系（现状/方案一/方案二）+ 两种 upsert 契约 + 方案 A 设计（搁置备选）+ 术语澄清教训。

---

## 一、三层关系（术语澄清，防再绕）

| 层 | 是什么 | 代码位置 | 落地状态 |
|----|--------|---------|---------|
| **现状** | span 两次写入反模式：create → INSERT，update → UPDATE（顺序依赖，end 先到即丢） | `rblogserver/internal/data/trace_repo.go:32,50` + `internal/biz/trace.go:182-203` | 生产现状 |
| **方案一** | 应用层 INSERT → 撞唯一键 → 按消息类型分支（start 丢弃 / end 条件 UPDATE） | `Practice/06-数据库/benchmark/rowstore/bench_upsert_test.go:92-107`（`handleMessageInsertUpdate`，bench 对照组） | 未采用 |
| **方案二** | 数据库原子 upsert + COALESCE（单条 SQL，NULL 永不覆盖） | `Practice/06-数据库/benchmark/executor/`（`Executor.Upsert` / `UpsertBatch`） | **方案已定，未实施**（`rblogserver/.opencode/tracking/upsert-落地.md`） |

**易错点**：executor 包实现的是**方案二**，不是方案一。方案一在 rowstore 包（benchmark 对照组）。rblogserver 现状既不是方案一也不是方案二，是问题本身。

**方案一 vs 方案二机制差异**：

| | 方案一 | 方案二 |
|---|---|---|
| 消息类型 | 有（start/end 分支） | 无（统一调用，end_time 传 NULL 或值） |
| start 冲突 | 分支判断 → 丢弃，**不写** | COALESCE(NULL, 旧值)=旧值，**写但值不变** |
| end 冲突 | 条件 UPDATE 补全 | COALESCE(新值, 旧值)=新值，覆盖 |
| 同值重放 | WHERE 不命中 → SQL 不执行 | **照写**（MySQL 同值 affected=0；openGauss MERGE 返回处理总行数） |
| 增量判定 | "行缺这个信息"（end_time 仍 NULL） | "值非 NULL"（NULL 才不写，同值也写） |

**选型结论**（upsert-专题.md §2.5/§7/§8）：openGauss 方案二必选（p6 并发 20.3x，规避失败 INSERT 异常路径）；MySQL 性能在噪声内（1.09~1.27x），方案二靠正确性+简洁性胜出。

---

## 二、两种 upsert 契约（需求场景驱动）

### 契约 1：合并（merge）— rblogserver

- 消息流：start（半行）/ end（完整行）**两条消息汇聚成一行**
- 原则：**无增量不写**（字段已存在于行中 ⟹ 无增量 ⟹ 不写）
- NULL 永不覆盖（COALESCE）；重放安全；乱序收敛
- 更新列集：全列（除 conflictKey）；幂等来源：COALESCE 防重放

### 契约 2：设置（set）— rbiotserver streams_url

- 业务：productId→url 键值设置，每次 set 是"最新意图"
- url 直接覆盖（last-write-wins）；主键/元数据列保留（id/created_at 不动）
- 更新列集：**子集**（仅 url/updated_at）；无 NULL 概念；同值覆盖天然幂等
- 对应 Mongo 版（rbiotserver2）：`UpdateOne(filter, $set, upsert)` —— `$set` 部分更新语义

### 契约差异表

| 维度 | 合并（rblogserver） | 设置（rbiotserver） |
|------|---------------------|---------------------|
| 更新列集 | 全列（除 conflictKey） | 子集（仅业务字段） |
| NULL 语义 | NULL 永不覆盖 | 无 NULL 概念（字段全必填） |
| 幂等来源 | COALESCE 防重放 | 同值覆盖天然幂等 |
| 冲突后行为 | 补缺 | 换新 |

**结论**：差异是需求场景驱动的**契约差异**，不是实现缺陷。现有 `Upsert(columns, args, conflictKey, valueTypes)` 签名只能表达"对称全列 + COALESCE"（契约 1），表达不了契约 2 的"非对称列集 + 直接覆盖"。

---

## 三、方案 A：updateColumns 参数化（搁置备选）

### 设计

给 `Upsert` / `UpsertBatch` 增加 `updateColumns []string`，使**更新列集独立于插入列集**：

```go
// 现状：columns 同时决定 INSERT 列和 UPDATE SET 列（对称）
exec.Upsert(ctx, table, columns, args, conflictKey, valueTypes)

// 方案 A：updateColumns 单独指定更新列（非对称）
exec.Upsert(ctx, table, columns, args, conflictKey, valueTypes, updateColumns)
// streams_url 场景：columns = [id, created_at, updated_at, product_id, url]（插全列）
// updateColumns = [url, updated_at]（只更新业务字段，id/created_at 保留）
```

- `updateColumns = nil` → 现有全列行为，向后兼容（rblogserver 不受影响）
- MySQL：`ON DUPLICATE KEY UPDATE url=VALUES(url), updated_at=VALUES(updated_at)`（只列子集）
- openGauss：`WHEN MATCHED THEN UPDATE SET url=source.url, updated_at=source.updated_at`
- 单条 SQL 原子性顺带关闭 streams_url 两步走的 Delete 竞态丢失窗口（`rbiotserver/storage/streams_url.go:17` 已登记限制）

### 为什么现有 API 表达不了（对称列集死路）

- **传 5 列**：UPDATE SET 含 `id = COALESCE(新id, 旧id)`、`created_at = COALESCE(新值, 旧值)`。业务每次生成新 uuid（`rbiotserver/streams/productid_2_url.go:80`）→ 非 NULL 覆盖旧 id/created_at → 违反 U2 契约（`streams_url_test.go:93-96` 断言 id/created_at 不变）→ 且每次更新改主键
- **传 3 列（product_id, url, updated_at）**：更新侧正确，但 INSERT 缺 `id varchar(64) NOT NULL PRIMARY KEY`（无 DEFAULT）→ 插入必失败
- **传 NULL 技巧被 PK 约束杀死**：COALESCE 只能保护更新路径，救不了插入路径（NOT NULL 列插 NULL 直接失败），而两者是同一条 SQL

### 与 Mongo $set 的对齐边界

| 维度 | Mongo `UpdateOne(upsert)` | 方案 A | 对齐？ |
|------|--------------------------|--------|--------|
| 更新分支 | `$set` 只改指定字段 | UPDATE SET 只列子集 | ✅ |
| 插入分支 | 新文档 = filter + $set 字段，缺失字段不存在（无 schema） | INSERT = 全部 columns | ❌（对 streams_url 无害：业务每次构造完整 item） |
| NULL 语义 | `$set: {col: null}` 真覆盖 | COALESCE 保护 | ❌（对 streams_url 不触发：无 NULL 场景） |

### 决策状态（2026-08-18 用户拍板）

**暂不考虑 rbiotserver 使用场景，优先 rblogserver** → 方案 A **不实施**，降级为已分析备选。rblogserver 的合并语义（全列 + COALESCE）现有 API 已完全覆盖。若未来 rbiotserver 迁移到 Executor.Upsert，再启用本设计。

### 补充：NOT NULL 场景下的契约实现修正（2026-08-24 实测）

rblogserver rb_trace 全列 NOT NULL + DEFAULT 0/''，现有 API 的 COALESCE **不直接可用**（实测：start 消息 end_time=0 会把已有 end 覆盖成 0，见 upsert-专题.md §4.6）：

- 数值/字符串列：业务传 NULLIF 哨兵值（0/''）→ `COALESCE(NULLIF(?, 0), 旧值)`（executor 生成层当前无 NULLIF，需业务侧自定义 SQL 或扩展 executor）
- status 列：值域 0/1/2/3 全合法枚举，NULLIF(status,0) 会把 PROCESSING(0) 当"没带"——**终态保护需 CASE 优先级判断（决策点 6.1 选项 A 落地细节），与方案 A 正交**：方案 A（updateColumns）解决"更新列集子集"问题，NULLIF/CASE 解决"NOT NULL 哨兵"问题，两者可叠加

### 补充：UpsertPolicy 方案（2026-08-24 拍板暂定，未实施）

> 决策链：NULLIF 哨兵 + status CASE 若由业务侧写 → 双方言各写一份，违反「业务无方言感知」→ 拍板复杂度藏进 executor，业务只声明列语义一次。完整设计见 upsert-专题.md §4.7。

**与方案 A 的边界（可叠加，不冲突）**：

| 维度 | 方案 A（updateColumns，搁置） | UpsertPolicy（暂定） |
|---|---|---|
| 解决 | 更新列集独立于插入列集（非对称） | NOT NULL 哨兵（NULLIF）+ 终态保护（CASE） |
| 触发场景 | rbiotserver streams_url 子集覆盖 | rblogserver rb_trace 全列 NOT NULL + 状态机 |
| 状态 | 搁置（用户拍板暂不考虑 rbiotserver） | 暂定（2026-08-24 拍板，待实施） |

**rblogserver 落地形态**（§3.3 同步）：`UpsertPolicy{Sentinel: {end_time_unix_nano:0, cost_ns:0, http_route:""}, TerminalStatus: {status:0}}`——决策点 6.1 选项 A（先到者胜）的落地细节 = TerminalStatus policy。

---

## 四、测试覆盖核查结论（2026-08-18）

Practice 现有测试（`upsert_integration_test.go` 用例 A-H + `upsert_correctness_test.go` 5 用例）覆盖了 rblogserver 核心收敛语义（start/end 乱序、COALESCE NULL 保护、路线 B 单列冲突键、批量、三库）。

**rblogserver 落地时未覆盖缺口**：

1. **status 列终态保护**：决策点 6.1 选项 A 要求 status 列 COALESCE 保护（先到者胜），测试表无 status 列
2. **timeout 并发**：`UpdateTimeoutTrace` CAS（`WHERE status=PROCESSING`）与 upsert 并发，测试未覆盖
3. **部分列更新**：update 报文只带部分字段（http 字段 `COALESCE(NULLIF)` 保护），测试是全列 upsert
4. **非 NULL 不同值覆盖**：start 后到携带**不同** start_time 会被 COALESCE 覆盖（只保护 NULL 不保护旧值），用例 A 是同值场景，未测不同值

---

## 五、相关文档

| 主题 | 路径 |
|------|------|
| upsert 专题主文档（方案对比/语法/性能/落地） | `.opencode/tracking/upsert-专题.md` |
| rblogserver 落地清单（独立项目 tracking） | `rblogserver/.opencode/tracking/upsert-落地.md` |
| streams_url 契约 | `rbiotserver/storage/streams_url.go` + `storage/repository/streams_url.go` |
| Mongo 版同源逻辑 | `rbiotserver2/streams/productid_2_url.go:55-59` |
