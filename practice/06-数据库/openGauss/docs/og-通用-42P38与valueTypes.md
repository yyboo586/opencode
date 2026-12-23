---
type: analysis
date: 2026-08-20
status: 已处理
repo: Practice
tags: [openGauss, 42P38, INDETERMINATE_DATATYPE, upsert, valueTypes, MERGE, 驱动选型]
---

# Q: openGauss upsert 的 42P38 错误码归属验证 + valueTypes 必传根因？

> 2026-11-04 从 `Practice/.opencode/tracking` 迁入；原文为 2026-08-20 的 42P38 归属验证与 valueTypes 方案记录。

## 现场

- 本地注释多处写 "42P38（COALESCE types text and timestamp cannot be matched）"，把错误码与消息文本混写
- 用户质疑：42P38 是否属实？有没有其它解决方案？

## A: 验证结论

**42P38 属实，是 openGauss 特有扩展码，PostgreSQL 官方错误码表中不存在**：

| 来源 | 42P38 | 42P18 | 42804 |
|------|-------|-------|-------|
| PostgreSQL 官方错误码表（errcodes-appendix.html） | 无此码 | indeterminate_datatype（不确定数据类型） | datatype_mismatch（数据类型不匹配） |
| openGauss 官方文档（docs/zh/database_reference/description_of_sql_error_codes.md） | **不确定的数据类型（INDETERMINATE_DATATYPE）** | 非法临时对象（INVALID_TEMP_OBJECTS） | 数据类型不匹配（DATATYPE_MISMATCH） |

- openGauss 把 PG 的 42P18（indeterminate_datatype）语义**重编号为 42P38**，42P18 被占用为其它错误
- 因果链：`MERGE INTO ... USING (VALUES (?,...))` 占位符类型无法确定（SQLSTATE 42P38）→ 回退 text → `COALESCE(source.col, target.col)` 出现 text/timestamp 不匹配（消息文本 DATATYPE_MISMATCH 风格）——SQLSTATE 与消息文本是两码事
- 本地注释"消息文本"与"码名"来源混写，已全量修正（dialect.go / opengauss.go / executor.go / upsert_integration_test.go / upsert_test.go / bench_test.go / README.md 共 13 处，统一为 `42P38 INDETERMINATE_DATATYPE`）

## 方案对比（让 USING (VALUES) 列类型确定化）

| 方案 | 原理 | 代价/风险 |
|------|------|-----------|
| A. 占位符显式 `?::TYPE`（当前） | SQL 层类型标注 | 调用方需知道列类型；已实测验证，双方言统一 |
| B. 驱动层类型化参数（pgx 传 `pgtype.Timestamp{}` 带 OID 的 NULL） | 协议层确定参数 OID | 依赖 pgx 专有类型，破坏 database/sql 抽象，MySQL 侧不可复用 |
| C. 改写 USING 子查询（SELECT CAST(? AS TIMESTAMP)...） | 同 A 本质 | SELECT 单列参数同样 indeterminate，仍需 CAST；无优势 |
| D. INSERT ON DUPLICATE KEY UPDATE | 插入路径类型由列定义推断 | 仅 dolphin 插件（B 兼容模式）提供（dolphin-INSERT.md）；当前 PG 兼容+pgx 不可直接用；无内建"NULL 不覆盖"，需手写 IFNULL(VALUES(col), col) |
| E. UPDATE + INSERT 两语句（事务包裹） | 完全避开类型推断 | 2 次往返+事务开销；并发键冲突需处理 |
| F. 内联字面量 | 无占位 | SQL 注入风险，不可取 |

**结论：维持方案 A**。已在真实 openGauss 集成测试验证（upsert_integration_test.go 用例 A-D），双方言一致，COALESCE 语义内建于 SQL。

## 边界

- 本会话为只读验证（官方文档 + 本地代码核对），未连真实 openGauss 复测；实测证据来自既有集成测试注释
- 42P38 归属结论基于 openGauss 官方文档镜像 `opengauss-mirror/docs` master 分支（2026-08-20 抓取）
- 关联：`工作区 .opencode/archive/tracking/rbstorage/upsert-专题.md`（42P38 踩坑记录）、`upsert-契约与方案A.md`（契约差异）
