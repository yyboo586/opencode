---
title: c_log 旧形态迁移（单列 PK → 复合 PK + 日分区）
type: task
topic: clog-migration
status: 已完成
date: 2026-10-12
updated: 2026-10-12
repo: rblogserver
summary: 原地 ALTER 方案，双后端矩阵与 openspec 全归档
template: task-v1
---

# c_log 旧形态迁移（单列 PK 非分区 → 复合 PK + 日分区）

> 状态：**已提交（2026-10-12, 6053031, 分支 tmp）**——实现 + 双后端矩阵/e2e 全绿 + 双审终审裁决 + DT 时代纳入 + openspec 工件齐；openspec 四 change 已归档（openspec/changes/archive/2026-10-12-*）
> 代码：`internal/data/clog_migrate.go`（新）/ `greeter.go EnsureSchema` / `data.go 日维护段`
> 测试：`internal/data/clog_migrate_test.go`（mysql 场景族 7 项 + pgx 门禁 1 项 + 纯函数 2 项）

## 问题与拍板

- 问题：HEAD e863e5d 起 MySQL 系 c_log DDL 已分区化（RANGE(date) + 复合 PK(id,date)，
  满足 1503 分区键约束），但存量环境存在旧形态表（单列 PK(id)、非分区）——其上日维护
  ADD PARTITION 必报 1505（MEMORY.md 遗留待办②），无法进入三表日分区生命周期。
- 用户拍板（2026-10-12）：
  1. **A 方案直接原地 ALTER**（不换影子表；数据不动、自增计数器天然保留）
  2. **每步独立 30s 预算**；失败 → fail-fast 并在 error 内嵌可复制的完整手工 SQL，
     反馈运维手工执行（10M+ 行推算分钟级，预算内自动迁移不现实）
  3. 逻辑本地严格测试，**openGauss 与 txsql 双后端**

## 实现要点

- 状态机（information_schema 四轻查询：date 类型/PK 列序/分区存在/分区方法）：
  - 目标态（RANGE 分区 + PK(id,date)）→ no-op
  - 状态 I（PK=id 非分区）→ ALTER① DROP PK+ADD PK(id,date) → ALTER② PARTITION BY
  - 状态 II（PK=id,date 非分区）→ 仅 ALTER②（中断续跑态，检测天然识别）
  - 其余（date 非 BIGINT/缺 date 列/主键异常/**非 RANGE 分区**）→ unsupported「需人工处理」
- 顺序契约：建表体 → 迁移 → 索引（迁移先于索引：远古形态缺列报"人工"而非误导 1072）
- 数据越界预检：MAX(date)（走 idx 秒回）≥ 明天上界 → 拦下报"改数据"而非盲跑 ALTER（1526）
- 1526 错误码专项文案（检测与执行间隙写数据场景，手工 SQL 无法解决越界）
- 预算：无外部总秒表，逐条/逐笔自管（建表/索引 DDL 10s/条 / 迁移步 30s / 维护·检测 5s/笔；
  2026-10-12 终审重设计替代原 WithoutCancel+分段预算形态，见下「双审终审裁决与预算重设计」）

## 关键裁决（双审 A/B 共识 + 主审裁决）

1. **WithoutCancel 语义**：stdlib 行为 = 父 cancel 与父 deadline **一并截断**（无单独
   继承 cancel 的 stdlib 手段；AfterFunc 合并会把父 30s deadline 带回 = 死预算回潮）。
   启动链调用方（buildApp）在 EnsureSchema 返回前无人触发取消 → detach 无损。注释如实。
2. rblogserver 的 30s 独立预算上限是有意运营口径（用户拍板），非 bug。
3. mysql driver 1.6.0→1.9.2 为 MVS 强制（../Executor replace pin 1.9.2；现 rbstorage 同）。
   注意 1.8.0 起 DSN 只给 charset 不给 collation 时走 `SET NAMES utf8mb4`（吃服务端
   默认 collation——与 utf8mb4_0900_ai_ci 显式化决策对齐需留意）；本次双后端全量回归已覆盖。

## Spike 实证（TXSQL 8.0.30 容器）

- **1503 正面报错**（用户追问后补的实锤）：单列 PK 表直接 PARTITION BY →
  `ERROR 1503: A PRIMARY KEY must include all columns in the table's partitioning function`
- 两步 ALTER 成功；10 万行：分区化 2.9s（PK 复合化同量级）→ 10M 行推算分钟级 ✓ 预算口径
- 数据/自增计数器/七个二级索引迁移后无损；手工 SQL 逐条可执行（有真库测试背书）

## 测试矩阵（双后端全绿 2026-10-12）

mysql（txsql）：迁移达成目标态（行数/自增/索引 8 个断言）、状态 II 续跑、幂等、
date 非 BIGINT、缺 date 列、未来数据越界预检、MDL 锁 800ms 超时 fail-fast（原子回滚
+ 状态仍 I + 行数无损）。
pgx（openGauss）：门禁直测——非 mysql 驱动零查询早退（反证：误发检测必报
`database() does not exist` 42883）+ 遗留形态幂等 no-op + 分区预建可用。
MDL 手法实证稳定（TXSQL）；原生 MySQL 8.x 未显式实测（协议同源，Executor README 口径）。

## 踩坑记录

- 测试中 AUTO_INCREMENT 列须在 CREATE TABLE 内联键化（`ADD PRIMARY KEY` 分两步必撞 1075）
- 1526（no partition for value）在 EXISTING Future 数据处触发——OK 提醒数据内写入越界
- `assertCLogTargetForm` 索引探针按 `INDEX_NAME` 去重计数 = 8（PRIMARY + 7 二级）
- 瞬时 hang 一次（TEMP 环境态：kill 遗留连接/MDL 残影），processlist 清空后稳定复现消失
- rbstorage 迁移（用户 2026-10-12 12:18 并行重构）：全仓 Executor→rbstorage 纯包名演进，
  API 同构；rbstorage@v0.0.0-20261012053344 远端依赖（非 replace）

## 双审终审裁决与预算重设计（2026-10-12）

- **启动链预算重设计（用户拍板，替代原 WithoutCancel 形态）**：
  - 无外部总秒表——buildApp 直传 Background（原 30s 总预算删除，过期秒表穿底窗口问题连根消失）
  - 每条/每笔 SQL 自管计时：建表与索引 DDL 每条 10s（`execSchemaStmts`，utils.go）；迁移步 30s；维护/检测每笔 5s（repoOpCtx 既有）
  - WithoutCancel 三处（greeter/日维护/迁移步）全删——父 ctx 已是 Background、无取消源，detach 变冗余
  - `cLogMigrateBudget` var → const + `migrateCLogLegacy(ctx, exec, logger, budget)` 参数显式注入（宪法 3.2；测试直调传 800ms）
  - `cLogIndexBudget`（30s 索引段）/ `ensureSchemaCtx`（整链 10s）/ `tablesMaintenanceBudget`（日维护 30s 整体）三个概念删除，口径收敛为三条规则（5s 笔 / 10s DDL 条 / 30s 迁移步）
  - 审核员 A 的 P1-1（WithoutCancel 注释失真 3 处）与 P1-2（父预算穿底窗口）随本重设计整体消解
- **范围前提落字（用户拍板）**：仅 c_log 有 MySQL 协议侧旧形态存量——rb_trace/rb_log_event 功能未正式上线、从未建表，无迁移需求（clog_migrate.go 头注释 + AGENTS.md 1.5 均已声明）；日维护 ADD PARTITION 报 1505 时 ensureDayPartitions 给专属人工指引（防手工建过旧形态两表的场景）
- **COLLATE 收敛（用户拍板：以 0900_ai_ci 为准）**：c_log MySQL DDL 补显式 `COLLATE=utf8mb4_0900_ai_ci`；rb_trace/rb_log_event 由 `utf8mb4_bin` 改 `0900_ai_ci`（两表功能未上线，无存量漂移面）；initdb 镜像逐列/表级子句/索引三方自动比对 ALL_OK
- **手工 SQL 时效文案**：cLogMigrationFailErr 补"跨日执行须重算分区名/上界（否则执行日新写入行无分区可落，1526）"；cLogDataFailErr 上界字面量直接内嵌（去伪占位符）；"一字不差"措辞改"逐条语义等价"
- **TiDB 门禁**：迁移超时场景（MDL 手法）加 VERSION() 探针——TiDB DDL 在线执行无 MDL 等待语义，自动跳过（MATRIX 扩展 tidb 不再假阳性）
- **验证**：双后端矩阵（pgx openGauss 6.5s / mysql txsql 19.8s）全绿 + e2e 全套件 PASS（77s）+ golangci-lint 0 issues

## DT 时代纳入自动迁移（2026-10-12 追加拍板）

- **用户指正**：date 字段演进 DATETIME/TIMESTAMP→BIGINT（历史真实变更）应纳入自动迁移——此前实现把 date 非 BIGINT 一律判"人工"，漏掉 DT 时代存量。
- **考古定案时区**（用户指令"看当时的代码"）：6681bfe（2026-06-08，DT 时代）mysql 分支 `date DATETIME DEFAULT NULL`（可空）、Save 用 `time.Now().UTC().Truncate(time.Second)` 写入 → 老值 = UTC 墙钟、毫秒恒 .000；回填无需拍板时区，锁 UTC 会话即等值转换。openGauss 分支同时代为 `timestamp without time zone`。
- **openGauss 前提收口（用户拍板）**：openGauss 未上线、无 DT 时代存量；若手工建过旧形态表直接 DROP TABLE 由 EnsureSchema 重建——不引入迁移机制，openGauss 维持早退 no-op。
- **用户拍板预算语义**：DT 换列每条 SQL（改名/回填/切换）单独 30s，超预算 fail-fast + 手工 SQL（同 PK 迁移）——程序内回填为单条全表 UPDATE（预算内完成不了即手工，不自动分批重试）。
- **Spike 两证（TXSQL 8.0.30）**：同条 `ALTER ... DROP date_legacy, CHANGE date_ms date BIGINT NOT NULL DEFAULT 0` 换名交换可用；UTC 回填值核对 `'2026-07-01 12:34:56'`→1782909296000、`'2026-01-01 00:00:00'`→1767225600000、NULL→0。
- **实现**：clog_migrate.go 重构——检测产出"date 阶段 + 结构阶段"剩余步计划（date_rename/date_backfill/date_switch/pk/partition），DT/BIGINT 两时代 + 续跑中间态（rename 后中断、switch 前中断）全覆盖；手工 SQL 按剩余阶段拼装（含 UTC 会话锁说明 + 大表 5 万行/批说明）。
- **测试**：TestClassifyCLogStages 14 子测 + mysql 真库 DT 场景 ×4（全量含 NULL→0 与 epoch ms 精确断言 / rename 后中断 / switch 前中断 / 越界未来墙钟）；本地双后端矩阵 + e2e 全绿。踩坑：detect 结果集 cancel 过早会连根取消迭代（"iterate c_log date columns: context canceled"）——cancel 须坚持到 rows 迭代完毕。
- **openspec 追踪归属（用户询问后定案）**：date 字段修改（DT 换列三步）是 `clog-legacy-migration` change 的组成部分（What Changes 第 2 条 + tasks 4.1a/b/c + 主 spec/delta 终态），**不新开 change**；openGauss 前提按"未上线 → 手工建过直接 DROP 重建"收口进主 spec/delta/proposal（delta 与主 spec requirement 文本脚本比对一致，validate 通过）。
- **失败日志可拷贝性（用户要求 + 真库粘贴验证）**：各失败阶段错误文本实测抓取（BIGINT PK 超时 / DT rename、backfill、switch 超时 / 未知结构）；跨日时效声明含"若含分区语句才适用"语义；app.log 里 `迁移阶段[..]失败` Errorf 打完整 wrapped 文本（grep 单条日志即可得可拷贝块，不必翻 panic 堆栈）；**粘贴证明**：DT 全链手工块整块喂 TXSQL 客户端（rename→SET/UPDATE/COMMIT 切换→PK→分区），3 行样例精确落 1782909296000/1767225600000/0 目标形态。

## DT 换列耗时实测（2026-10-12，TXSQL 8.0.30 本地，TestCLogDateLegacyMigration_Perf 探针）

| 行数 | date_rename | date_backfill | date_switch | pk | partition | ensure-index | 总计 |
|---|---|---|---|---|---|---|---|
| 10 万 | 1.6s | 2.4s（4.2 万行/s） | 1.5s | 1.3s | 0.5s | 3.8s | 11.1s |
| 100 万 | 9.8s | **38.5s（越 30s）** | 8.1s | 7.2s | 4.0s | **32.7s（越 30s）** | 100.6s |

- 30 万行以内可全自动（全部阶段 <30s）；百万行级 → 回填/建索引超 30s 按拍板 fail-fast 转手工（手工 SQL 含 5 万行/批版本，10 万行批实测秒级）。
- 探针 `TestCLogDateLegacyMigration_Perf` 默认 skip（`CLOG_PERF_ROWS=...` 本地触发），不进 CI。

## 待办 / 未闭环

- [x] run.yaml 显式补全消费侧 5 个可调参数（claim_min_idle_ms/max_delivery_count/claim_poll_ms/latency_warn_ms/metrics_interval_ms，2026-10-12：模板缺项致"看似硬编码"，实际配置链本已通 conf.Redis→SetClaimParams；显式固化默认值，e2e 冒烟过）
- [x] openspec 回溯补齐（2026-10-12）：`clog-legacy-migration`（本项）/`mysql-partitioned-form`/`rbstorage-access-migration`/`query-timeout-504` 四个 change 全部 validate 通过（主 specs 终态 + delta MODIFIED 幂等形态）；⑤⑥⑦（Nacos 鉴权/构建部署/测试杂项）按拍板不建 change，记入各 proposal 的"不在本 change 的内容"
- [x] ~~openGauss 侧 DT 时代 c_log 是否存量~~（用户拍板 2026-10-12：openGauss 未上线，且若手工建过旧形态表**直接 DROP TABLE** 由 EnsureSchema 重建——不引入迁移机制，openGauss 维持早退 no-op）
- [ ] 1526/原子回滚断言里"行数无损"对超大表意义有限（MDL kill 相位无写入），原生 MySQL 8.x 冒烟一次更稳
- [ ] go.mod mysql 1.9.2 的 SET NAMES collation 语义在生产 DSN 冒烟时确认（发布流程内）
