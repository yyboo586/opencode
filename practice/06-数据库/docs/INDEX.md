---
title: 06-数据库 docs 目录索引
type: doc-index
tags: [索引, 数据库, Benchmark, 迁移, 测试, 跨数据库]
summary: 06-数据库 公共 docs 目录的索引：跨数据库通用的迁移标准/测试/Benchmark 文档。
---

# 06-数据库 docs 目录索引

> 用法：跨数据库（MySQL/openGauss/TiDB/PG）共用的方法论、规范、测试与基准文档。
> 单数据库特定文档在子目录（如 `openGauss/docs/`、`TiDB/docs/`）。

---

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [时区与时间处理.md](时区与时间处理.md) | doc | 时间处理 | 时区, UTC, time.Time, 绝对时刻, 墙上时钟, 跨数据库, 通用原理 | 跨数据库通用的时区原理：UTC/时区概念、time.Time 三字段、4 种构造方式、DSN 入口提示、端到端决策树。DSN 参数细节在 MySQL/openGauss 子文档。 |
| [数据库指南.md](数据库指南.md) | doc | 跨数据库 | 数据库, 指南, 避坑, MySQL, openGauss, 行存, AI规则 | AI 规则清单：跨数据库避坑规则的标题汇总，详细内容已拆分到各数据库子文档。 |
| [原理-B+Tree索引.md](原理-B+Tree索引.md) | doc | 索引/存储 | 应用知识, 索引, B+Tree, InnoDB, openGauss, 堆表, 聚簇索引, IOT, MVCC, ③层 | B+Tree 在数据库索引中的应用——InnoDB IOT vs openGauss 堆表的设计动机与查询路径对比。**基础知识见 [01-数据结构和算法/docs/数据结构-B+Tree.md](../01-数据结构和算法/docs/数据结构-B+Tree.md)**，本文不重复基础。 |
| [06-connpool-and-troubleshoot.md](06-connpool-and-troubleshoot.md) | doc | 连接池/排错 | 连接池, Too many connections, database/sql, MaxOpenConns, 性能诊断, 压测 | 连接池理论（最大并发量 vs 最大连接数、合理配置）+ Too many connections 处理 + Go `database/sql` 连接池最佳实践 + 压测性能差距诊断。 |
| [count-精确与预估-专题.md](count-精确与预估-专题.md) | doc | 数据库 + Benchmark | COUNT, MySQL, openGauss, MVCC, 元数据估算, reltuples, table_rows, 基准测试, 磁盘性能, 统计失真, 分页 | COUNT(*) 精确 vs 元数据预估行数专题：MVCC 全表扫原理 + 100万/500万基准（MySQL+openGauss）+ 磁盘性能差→统计失真→预估失真影响路径（17:38 事故 294 倍实证）+ 7 个生产调用点 + executor 双接口设计（Count 精确 / EstimateCount 预估）。整合自 tracking/analysis-count-benchmark.md（已删除）。 |
| [字符集与字符序-通用.md](字符集与字符序-通用.md) | doc | 字符集/字符序 | 字符集, 字符序, collation, charset, MySQL, TXSQL, openGauss, 唯一键, LIKE, PAD, 迁移 | 跨库公共篇：**存储永不折叠、折叠只发生在比较时刻**（=/LIKE/唯一键/GROUP BY/JOIN/ORDER BY）+ MySQL general_ci/0900_ai_ci/bin 实测差异（尾空格 PAD/NO PAD、ß=ss、唯一键折叠）+ openGauss 双体系（PG 原生恒敏感+ILIKE vs B/D 格式 MySQL 式字符序）+ 三方对照与存量迁移（COPY 重建）+ 速查 SQL。 |
| [磁盘与HDD工作模型.md](磁盘与HDD工作模型.md) | doc | 磁盘/存储 | HDD, 机械硬盘, 寻道, 旋转延迟, 顺序IO, 随机IO, SSD, 页式读写 | HDD 工作模型：盘面几何、寻道与平均旋转延迟、顺序/随机 IO 成本，以及数据库按页批量读写摊薄固定 IO 开销的原因。 |

---

## 使用场景

| 场景 | 用什么 |
|------|--------|
| 做性能基准（聚合入口） | [benchmark/INDEX.md](../benchmark/INDEX.md) |
| 时区原理（跨库通用） | 时区与时间处理 |
| MySQL 视角时区/DATETIME/TIMESTAMP | [MySQL/docs/时区与时间类型.md](../MySQL/docs/时区与时间类型.md) |
| openGauss 视角时区/pgx/行列存精度 | [openGauss/docs/og-通用-时区与时间类型.md](../openGauss/docs/og-通用-时区与时间类型.md) |
| openGauss LIKE/ILIKE 索引机制（pattern_ops / collation） | [openGauss/docs/og-通用-LIKE与索引.md](../openGauss/docs/og-通用-LIKE与索引.md) |
| 数据库避坑（MySQL / openGauss） | 数据库指南 |
| B+Tree 索引原理（InnoDB vs openGauss 设计动机） | 原理-B+Tree索引 |
| 连接池配置 / Too many connections / 压测诊断 | 06-connpool-and-troubleshoot |
| COUNT 精确 vs 预估（MVCC 原理 / 基准 / 磁盘影响 / executor 双接口） | count-精确与预估-专题 |
| 字符集/字符序（存储 vs 比较、general/0900/bin、openGauss 双体系、改 collation 迁移） | 字符集与字符序-通用 |
| span 写入优化方案（upsert / 批量 / COALESCE，**已放弃**） | `工作区 .opencode/archive/tracking/rbstorage/upsert-专题.md`（2026-10-24 迁出） |
