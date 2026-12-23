---
title: openGauss 技术预研与文档索引
type: doc-index
tags: [索引, openGauss, PG兼容, 技术预研, 版本行为, 基础操作, 分区表, 列存, 自增序列, 时区, 决策记录, ILIKE, RETURNING, ON-CONFLICT, 兼容模式选型, JSON, JSONB, GIN]
summary: openGauss 技术预研与文档索引（2026-08-15 由 INDEX.md 与 og-版本行为矩阵.md 合并）。§一 兼容模式决策：为什么用 PG，不用 A/B（仓库统一 PG，A/B 模式被放弃的依据）。§二 技术预研结论清单：PG 面回归 checklist（A5/A6/A11/A12/A16 + B1-B2 gsql + C1 部署 + D1-D5 init 脚本 + F1-F5 LIKE 索引，2026-06-30 全量 RC3 重实证）。§三 文档索引：核心文档 + 机制类 + 封存 + 聚合调查。
---

# openGauss 技术预研与文档索引

> **三个用途**：
> 1. **为什么用 PG 模式 / 兼容模式选型** → 看下方 §一 兼容模式决策
> 2. **切版本回归 / 排查已知特殊行为** → 看下方 §二 技术预研结论清单（每条断言一行：ID + 一句话 + RC3 状态）
> 3. **文档导航** → 看下方 §三 文档索引

---

## 一、兼容模式决策：为什么用 PG，不用 A/B

> **决策记录**（2026-06-30 初版 / 2026-06-30 RC3 重实证后更新 / 2026-08-15 自 og-兼容模式速查.md 迁回）：
> - **做了什么**：仓库后续统一使用 PG 兼容模式，**放弃 A 模式和 B 模式**
> - **放弃 A 模式原因**（依据仍成立 ✅）：A 模式下 SQL 字面量 `''` 在解析层被强制转为 `NULL`（**硬行为不可配置**），导致：
>   - MySQL 风格 `NOT NULL DEFAULT ''` 列插入失败（`null value in column "val" violates not-null constraint`）
>   - `WHERE val = ''` 永远返回 0 行；`WHERE val IS NULL` 意外匹配到空串插入的行
>   - ORM (GORM/sqlx) 默认 schema 失效
>
>   详见 [调查-兼容模式行为.md §二](investigation/调查-兼容模式行为.md)（2026-06-30 在 7.0.0-RC3 上完整实证）
> - **放弃 B 模式原因**（依据部分变化 🔄）：
>   - ✅ **仍成立**：B+dolphin 库内 `DROP DATABASE` 被 dolphin 拦截转 `DROP SCHEMA`，需切到 A 模式库（如 postgres）执行（[调查 §七](investigation/调查-兼容模式行为.md)）
>   - ✅ **仍成立**：B 模式裸写 `TIMESTAMP` 仍默认 `timestamp(0) with time zone`（A/PG 模式已修复，B 未修复，[调查-类型与时间 §三](investigation/调查-类型与时间.md)）
>   - ✅ **仍成立**：dolphin 加载机制复杂（首次连接需 original role 触发自动加载，[调查 §三](investigation/调查-兼容模式行为.md)）
>   - 🔄 **原依据已失效**：~~`PREPARE(unknown int)` 被推断为 double precision → PK 索引失效（Seq Scan）~~——RC3 已修复，PREPARE 正确推断为 bigint 走 Index Scan（[调查 §一](investigation/调查-兼容模式行为.md)）
> - **PG 模式行为参考**：行为最接近原生 PostgreSQL：
>   - `'' IS NULL` 返回 false
>   - PREPARE 参数正确推断为 bigint 走 Index Scan
>   - 裸写 `TIMESTAMP` 默认 `without time zone`（RC3 已与原生 PG 一致）
>   - 无 dolphin 加载机制开销
> - **应用方式**：所有新库建库统一 `DBCOMPATIBILITY = 'PG'`；老 A/B 库逐步迁移到 PG

> 📚 完整实证（含命令 + 终端输出）：A/B 模式专属行为见 [investigation/调查-兼容模式行为.md](investigation/调查-兼容模式行为.md)（§一-§七）、[调查-类型与时间.md](investigation/调查-类型与时间.md)。

---

## 二、技术预研结论清单

> 所有断言**已经在 2026-06-30 于 openGauss 7.0.0-RC3 build 01b7e318 重新实证**。仓库统一 **PG 模式**（见 §一），本清单只保留 **PG 模式使用面**断言；A/B 模式专属行为的完整断言与实证见 [investigation/调查-兼容模式行为.md](investigation/调查-兼容模式行为.md)（§一-§七）。

### §A 兼容模式操作

> 实证详见 [调查-兼容模式行为 §四/§六](investigation/调查-兼容模式行为.md)、[调查-类型与时间 §三](investigation/调查-类型与时间.md)。

| ID | 断言 | RC3 状态 |
|----|------|---------|
| A5 | 裸写 TIMESTAMP 默认带时区（与原生 PG 相反） | ⚠️ **部分已修复**：A/PG 模式改回 `without time zone`（PG 原生）；**B 模式仍带时区** |
| A6 | `SHOW dbcompatibility` 报 unrecognized parameter（应改用 `SELECT datcompatibility`） | ✅ |
| A11 | DBCOMPATIBILITY 不改通信协议（openGauss 协议层就是 PostgreSQL）| ✅ |
| A12 | pgx 能连 / go-sql-driver/mysql 连不上 openGauss（协议不匹配） | ✅ |

### §A' 类型与时间行为

> 实证详见 [调查-类型与时间 §四](investigation/调查-类型与时间.md)。

| ID | 断言 | RC3 状态 |
|----|------|---------|
| A16 | TIMESTAMP(0) 微秒四舍五入到整秒（≥500 进位 / <500 舍去） | ✅ |

### §B gsql 行为

> 实证详见 [og-基础操作 §3 gsql 元命令](og-基础操作.md)。

| ID | 断言 | RC3 状态 |
|----|------|---------|
| B1 | 多个 `-c` 只执行最后一条（与 psql 不一致，静默丢弃前面的） | ✅ |
| B2 | gsql 未链接 readline（交互模式 ↑↓/Tab 无效） | ❌ **RC3 已链接** libreadline.so.8 |

> **注意**：原矩阵的 B3（`~/.gsql_history` 中文污染 → `invalid byte sequence`）从 checklist 删除（2026-06-30 决策不再验证、不再保留）。

### §C Docker / 部署行为

> 实证详见 [调查-部署与启动 §二](investigation/调查-部署与启动.md)。

| ID | 断言 | RC3 状态 |
|----|------|---------|
| C1 | WSL2 / Linux x86_64 启动必须 `--privileged`（否则 `waitpid failed`，无 MOT PANIC） | ✅ |

### §D init 脚本设计陷阱（PG/openGauss 通用，**永久行为**）

> 非版本相关，不会随版本变化——但反直觉、易踩，所以 checklist 化提醒。实证详见 [调查-init脚本设计](investigation/调查-init脚本设计.md)。
>
> ⚠️ **D4 在 RC3 已变化**：原断言"DO 块 DDL 失败时前面 DDL 已生效"在 RC3 **已不成立**（失败时整个 DO 块前面 DDL 回滚）。

| ID | 断言 | RC3 状态 |
|----|------|---------|
| D1 | `SET search_path` 是 session 级（用 `ALTER USER ... SET` 写服务端配置） | ✅ |
| D2 | DBCOMPATIBILITY 创建后不可 ALTER（重建库才能改） | ✅ |
| D3 | `\c` 元命令重置 session 缓存（search_path / role / 临时表全失效） | ✅ |
| D4 | `DO $$ $$` 匿名块无事务保护（DDL 不能回滚，用 IF NOT EXISTS 守卫） | ❌ **RC3 已变化**：DO 块现在是事务敏感的，DDL 失败时前面 DDL 也回滚；用 `BEGIN ... EXCEPTION` 包裹可保留 |
| D5 | `currval()` 是 session-local（跨 session 取值用 `pg_sequences`） | ✅ |

### §F LIKE/ILIKE 索引行为（2026-08-14 新增）

> **PG 系永久行为，非 openGauss 特有**（2026-08-13 百万行实测）。根因与机制详见 [og-通用-LIKE与索引](og-通用-LIKE与索引.md)。

| ID | 断言 | 状态 |
|----|------|------|
| F1 | `lc_collate` 非 C（如 en_US.utf8）时，普通 B-tree 索引不支持 `LIKE 'prefix%'`（Seq Scan） | ✅ |
| F2 | 非 C collation 下建 `varchar_pattern_ops` 索引后，`LIKE 'prefix%'` 走 range scan（`~>=~ AND ~<~`） | ✅ |
| F3 | `ILIKE` 任何 collation 都不走普通 B-tree（opclass 无 `~~*` 操作符）| ✅ |
| F4 | `=` 与 LIKE 前缀同时优化需建**两个**索引（普通 + pattern_ops），PG 不自动复用 | ✅ |
| F5 | 换裁判（citext / 改 collation）后必须重建索引，否则索引按旧裁判排队失效 | ⏳ **待验证**（citext 在 openGauss 未实测；PG 通用行为）|

### 待验证优先级

> 2026-06-30 已在 RC3 全量重新验证，**目前没有 ⏳ 待验证条目**。
>
> 2026-09-03 新增：JSON/JSONB 实测（[og-通用-JSON与JSONB](og-通用-JSON与JSONB.md)）新增 2 条 ⏳ 待验证：json vs jsonb 纯写入对比未隔离测量；`json_build_object(...)::jsonb` 绕法未实测。

下一次切版本（7.0.0 LTS、8.x 等）时，按本清单的 ✅ / ❌ / ⚠️ 全表重新回归。

---

## 三、文档索引

| 文件 | 摘要 |
|------|------|
| [og-基础操作.md](og-基础操作.md) | 日常操作单一入口：部署、PG 模式建库模板、连接、gsql 元命令、只读元数据查询、备份删库、故障排查 SOP。 |
| [og-通用-分区.md](og-通用-分区.md) | 行存分区表：RANGE/LIST/HASH 语法、分区键原理、PK/UNIQUE 约束。 |
| [og-通用-自增序列.md](og-通用-自增序列.md) | 自增序列机制：SERIAL/BIGSERIAL、三种实现方式、GAP 坑点。 |
| [og-通用-时区与时间类型.md](og-通用-时区与时间类型.md) | 时区与时间类型（PG 模式视角）：TIMESTAMP 映射、DATETIME 不可用、pgx 行为。 |
| [og-通用-LIKE与索引.md](og-通用-LIKE与索引.md) | LIKE/ILIKE 索引机制：collation 与 B-tree 索引、pattern_ops、三种解法、裁判一致性。 |
| [og-通用-42P38与valueTypes.md](og-通用-42P38与valueTypes.md) | 42P38 错误码归属 + upsert valueTypes 必传根因与方案对比。 |
| [og-通用-JSON与JSONB.md](og-通用-JSON与JSONB.md) | JSON/JSONB：操作符符号对照、RC3 支持矩阵（缺失函数清单）、真实 TSL 三档性能、GIN 索引、数组元素查询三写法、文档模型迁移建议（TSL 案例）。 |
| [og-通用-列存指南.md](og-通用-列存指南.md) | 列存引擎原理与限制（暂未使用，**封存**）。 |
| [investigation/](investigation/) | 4 篇聚合调查（已结案，RC3 实证）：[调查-兼容模式行为](investigation/调查-兼容模式行为.md)（A/B 模式 + PG 模式 CRUD/分页/pgx）/ [调查-类型与时间](investigation/调查-类型与时间.md)（DATETIME、TIMESTAMP 裸写、微秒精度）/ [调查-部署与启动](investigation/调查-部署与启动.md)（privileged、tag 大小写、MOT）/ [调查-init脚本设计](investigation/调查-init脚本设计.md)（search_path、DO 块、currval）。 |
