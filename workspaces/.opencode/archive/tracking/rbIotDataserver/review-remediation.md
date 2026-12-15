---
type: analysis
date: 2026-09-11
status: 已完成
repo: rbIotDataserver
tags: [代码审核, review-remediation, openspec, mongo-driver]
---

# 审核遗留项收口（review-remediation）

> 2026-11-04 归档：c51a90b 已收口 review-remediation（openspec archive）。

## 背景

对 1c1f473..HEAD（7 commit，Mongo→openGauss 迁移 + 聚合下线 + 透传）做了双子代理并行代码审核（Reviewer A/B 独立出报告，主 Agent 裁决）。核心迁移路径判定功能一致（查询区间、upsert 拆分、SQL 参数化、资源管理、约定全过）。遗留 1 MAJOR + 6 MINOR，用户拍板处置后以 openspec change `review-remediation` 收口。

## 裁决记录（审核决策）

| 发现 | 裁决 | 依据 |
|------|------|------|
| MAJOR 透传客户端无 mTLS/JWT（aggregate_query_api.md:8-9 声明 mTLS+Bearer，client 无证书/token） | 关闭 | 用户向端点负责人确认实况无异常；文档描述与实况不符（文档若我方维护可改） |
| rtype=0 不再默认改 1（旧客户端省略 rtype 得空数据） | 不修（允许偏差） | spec.md:11,16 明确 MUST NOT 默认改写（含 rtype=0）+ CHANGELOG 1.5.2，落在用户授权的透传范围 |
| device_name 小写化 / EndDate 吞错 / log 同步写 / log 字段丢弃 | 不修（文档化有意行为） | spec 或 CHANGELOG 登记；bug 级一致性保留 |
| MINOR2 SqlConfig port 无兜底（`default:` tag 无框架消费，漏配 host:0 panic） | 修复 | F1 |
| MINOR3 根 go.mod 残留 mongo-driver（cmd/verify gitignored 内使用） | 修复 | F2 |
| MINOR4 桥不校验响应 body code（HTTP 200 + code≠200 静默整形为空数据） | 修复 | F3；意图未漂移：文档契约 HTTP 200 ⇒ code=200，检查零误报，只拦对端违约 |
| MINOR5 bridgeWindow2 日期解析吞错（rtype=1 fail-loud / rtype=2 编造 0001-01-01 零值日期） | 修复 | F4；意外不对称非有意设计，测试只覆盖合法日期 |
| MINOR6 FindValidByProductOwner 死代码 | 删除 | F5；唯一生产消费方 query_aggregate.go 随 96c8f62 透传切换删除，t_device 为外部共享表 |
| MINOR1 init.sql 缺 t_forever_data DDL | 未修（用户未点名） | 运行时 EnsureSchema 兜底；如需手工装库再补 |

## F5 考古（FindValidByProductOwner 来历）

1. Mongo 时代（≤1c1f473）：`data/query_aggregate.go: AggregateDeviceDataUsercase` → `aggregateserver/pkg.DeviceName2number`（state 过滤）+ `QueryAggregateData`（$lookup device 集合 + product_owner 过滤），gRPC 聚合查询与聚合 cron 共用
2. 7216530 repo 收口：该查询收口为 `FindValidByProductOwner`（JOIN t_device = Mongo device 集合关联的关系版对应物，t_device 属管理侧外部表）
3. 96c8f62 透传切换：query_aggregate.go 删除（powermeter API 对端自解析设备，含逻辑设备自动展开）；f92f742 删 cron → 方法孤儿，spec 未跟着更新

实施时连带清理：`repo_sql_test.go` t_device 影子表 DDL + seedDeviceRowSQL + t_device 清理（仅支撑该 JOIN 测试）；`forever_repo_test.go` 特征常量 frNameD/frNumD/frProdOwner* 删除。`querybuilder-join` spec 的 Join 能力保留（通用封装，builder_test 自足覆盖，t_device 场景仅是测试字面量）。

## 决策

- **采用**：上述 F1-F5 修复方案；spec delta 三个——aggregate-query（信封校验 + 日期 fail-loud 场景）、forever-forward-repo（三方法收口，全场景随 MODIFIED 保留，含退役语义说明场景）、repo-sql-impl（REMOVED Requirements：FindValidByProductOwner 单条 JOIN，含 Reason/Migration）。REMOVED 归属 repo-sql-impl delta 而非 forever-forward-repo——该 requirement 的主 spec 归属在 repo-sql-impl（能力边界按主 spec 目录划分，validate 场景对比校验按 capability 路径逐文件进行）
- **被否方案**：
  - MINOR2 改 Port 必填 panic——违背契约注释声明的意图（Port 可选默认 5432），且 5432 为 openGauss 默认端口
  - MINOR3 直接删根 go.mod require（cmd/verify 本地编译断）或工具移出仓库（无必要）；采用嵌套模块（module path 前缀保 internal 可见性 + replace 指向父目录）
  - MINOR4 删 Code 字段只信 HTTP 状态——结构体已声明该字段即承诺契约地位，校验是零成本收口；采用校验（零误报）
  - MINOR5 维持吞错——零值日期是旧线不可能产出的值，违反逐字段同形契约，下游统计/计费会静默消费垃圾时间戳
  - delta 场景处置：尝试在 MODIFIED 块省略退役场景（FindValidByProductOwner 排除失效与关联缺失行）→ validate ERROR（场景丢失检查 #1477：MODIFIED 整块替换，归档拒绝丢场景）；改为该场景改写为「退役验证语义」保留在 MODIFIED 内

## 验证

- `go build ./...` + `go vet ./...` 全绿；8 包测试全绿
- `Test_mqttforward` 预置环境失败（本地 Nacos 缺 dataId=mqtt_forward → Cron 空串 panic；干净树同样失败；测试内嵌 10⁸ 秒 sleep 属起服型冒烟），与本次改动无关，本次未触及 mqttforward 包
- 根 go.mod/go.sum 零 mongo；cmd/verify 嵌套模块独立编译通过
- TDD 全程：F1/F3/F4 均先红（F1 首版测试误连真库改测 loadSqlConfig+buildPgDSN；F3/F4 红→绿）
- `/opsx-verify`：tasks 22/22 勾完；`openspec validate --all` 8 项全过（初版 forever-forward-repo delta 场景丢失 2 ERROR + REMOVED 缺 Reason/Migration，修复后全过）；无 design.md 跳过一致性设计核对
- CHANGELOG 1.5.4 记录 4 项

## 现状

openspec change `review-remediation` 已归档（2026-09-11，openspec archive: 2026-09-11-review-remediation）：设计文档补写（决策 5 条 + 备选 + 风险）→ sync 主 spec 三 capability（aggregate-query 场景+2、forever-forward-repo 三方法收口、repo-sql-impl 移除 JOIN requirement）→ `openspec validate --all` 8/8 全过。已提交 c51a90b（dev）。