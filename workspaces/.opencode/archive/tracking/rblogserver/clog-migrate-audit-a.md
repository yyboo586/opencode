---
title: c_log 旧形态迁移审核记录（审核员 A）
type: task
topic: clog-migration
status: 已完成
date: 2026-10-12
updated: 2026-10-12
repo: rblogserver
summary: 双后端全绿 + 双审发现处置终审
template: task-v1
---

# c_log 旧形态迁移 审核记录（审核员 A，2026-10-12）

独立审核范围：clog_migrate.go / clog_migrate_test.go / greeter.go EnsureSchema / data.go EnsureSchema / go.mod·go.sum。
审核时双后端全绿实证：`TEST_DB_DRIVER=mysql`（TXSQL 8.0.30 容器）TestCLog* 全 PASS（含 MDL 超时场景 4.74s）；`TEST_DB_DRIVER=pgx`（openGauss 容器）门禁场景全 PASS。`CREATE TABLE IF NOT EXISTS` MDL 探针（TXSQL 8.0.30，行锁事务持锁期间）：建表 150ms 直通 / ALTER 对照组 3.5s 阻塞 —— 超时用例前提真实稳定。

## 待主会话裁决的审核发现（A 独立产出）

- **P1-1 WithoutCancel 语义注释失真（3 处）**：clog_migrate.go:188-189（migrateCLogLegacy 注释「父 ctx 的显式取消仍然传播」）、clog_migrate.go:227-228（execCLogMigrationStep「父 cancel 传播不受影响」）、data.go:56-57（日维护「父 cancel 仍传播」）。`context.WithoutCancel` stdlib 语义 = 父 cancel/父 deadline 到期**都不**传导（Done=nil、无 Deadline、保留 Values）；实现行为 = 每步完全脱离父预算/取消、自身 30s 自决。detach 与「每步独立 30s」拍板自洽（父 Done 无法区分 cancel 与 deadline，AfterFunc 保留 cancel 会连死 deadline 一起传导），但三处注释宣称的「保留父取消传播」不成立，须改注释或改实现并向用户确认口径。
- **P1-2 父预算穿底窗口**：greeter.go:126-132 + data.go:59-66。迁移步脱离父预算，但同一父 ctx 的兄弟段（索引段 / rb_trace·rb_log_event EnsureSchema）仍持 buildApp 绝对 30s deadline：两步迁移各自 <30s 但合计吃掉父预算（spike 100k=6.9s，线性放大 ~300k-750k 行入窗）→ 兄弟段拿过期 deadline，报误导性 context deadline exceeded，首次重启失败、二次自愈（detect 目标态跳迁移）。日维护段已用同型 WithoutCancel 处理此问题，兄弟段未覆盖。
- **P1-3 缺 date 列形态报错失真**：greeter.go:123-124 注释宣称「远古形态缺列时，检测先报人工处理」；实现 detectCLogMigration（clog_migrate.go:133-140）对无 date 列表返回 sql.ErrNoRows 包装 "detect c_log date column: sql: no rows in result set"，不含「人工处理」指引，且无测试。顺序契约（先于 1072）仍成立。
- **P2-4 1526 未来数据场景**：date ≥ 新分区上界时分区化 ALTER 报 1526，cLogMigrationFailErr 的手工 SQL 原样重跑必再撞 1526；c_log.date 由 Save 用 now() 写入，仅时钟大幅回拨可触发，概率极低。
- **P2-5 cLogMigrateBudget 可变包级 var**（clog_migrate.go:33）：同包其他预算均 const，宪法 3.2 口径边缘，测试以改全局注入。
- **P2-6 assertCLogTargetForm 缺二级索引存在性断言**（clog_migrate_test.go:480-516）：spike 强调 7 索引无损保留但断言未覆盖，误删索引时测试仍绿。
- **P2-7 cLogManualSQL 注释「一字不差」措辞失真**（clog_migrate.go:248）：步 2 程序内为多行模板、手工版单行，语义同构（兜底测试实测可跑），字面不相等。
- **P2-8 检测不含列集完整性**：date BIGINT 但缺其他列的更老形态会先跑完分钟级迁移再在索引段报 1072。
- **P2-9 wrapcheck 排除面扩大**（.golangci.yml）：豁免 Executor 包 wrap 检查，本 PR 内错误路径均已显式 %w，留意后续。

## 已核事实（免重复验证）

- MySQL 8.0 InnoDB ALTER（含 PARTITION BY 转换）属原子 DDL（官方文档 §Atomic DDL；例外 UPGRADE PARTITIONING 与本链无关）→ failErr 文案的原子性宣称成立；但「已整体回滚（无半成品）」为无条件断言，client 超时与 server 实际终局是两件事（探测自洽性='重启按态续跑'可兜底）。
- 状态机分类（目标/状态 I/状态 II/不支持×4 边界）双后端+纯函数 7 行实测完备；表不存在时 ExecStmts 先建→detect 查到目标态 no-op，无死角。
- 手工兜底 SQL 真库逐条执行落地（TestCLogMigration_MySQLManualSQLFallback PASS）。
- openGauss 早退门禁反证力真实（误发起检测必 42883）；pgx 分支 DDL 在 diff 中未动。
- go.mod：mysql 1.6.0→1.9.2 由 ../Executor replace + MVS 强制（Executor/go.mod 固定 v1.9.2），pgx 5.7.4 不动，edwards25519 为 mysql 新依赖；`charset`/`loc` DSN 参数在 1.9.2 兼容（双后端测试即连真实 TXSQL/openGauss 全绿）。

## 处置结果（2026-10-12 终审）

- **P1-1（WithoutCancel 注释失真 3 处）/ P1-2（父预算穿底窗口）**：已随终审预算重设计整体消解——无外部总秒表、WithoutCancel 全删、逐条/逐笔自管预算（采纳方案与依据见 clog旧形态迁移.md「双审终审裁决与预算重设计」）。
- **P1-3（缺 date 列报错失真）**：已修复（detectCLogMigration ErrNoRows → unsupported「人工处理」文案）+ 测试（clog_migrate_test「缺date列报需人工处理」）。
- **P2-5（cLogMigrateBudget 可变 var）**：已改 const + migrateCLogLegacy budget 参数显式注入。
- **P2-7（「一字不差」措辞）**：已改「逐条语义等价」。
- **P2-6（assertCLogTargetForm 缺索引断言）**：暂存代码已含索引计数断言（idxCnt=8）。
- P2-4（1526 手工 SQL 重跑同败）：已在 cLogMigrationFailErr 补跨日时效声明 + cLogDataFailErr 上界内嵌；「检测与执行间隙新写入」场景保留兜底文案。
- P2-8（检测不含列集完整性）与 P2-9（wrapcheck 豁免面）：维持原判——P2-8 属更早远古形态保守口径（宁可人工），P2-9 记录在案留意后续。
