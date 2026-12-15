---
title: 查询超时错误分类 → 504 QUERY_TIMEOUT
type: task
topic: trace-error-mapping
status: 已完成
date: 2026-10-08
updated: 2026-11-04
repo: rblogserver
summary: 超时归 504，读写分流，e2e 全绿
---

# 查询超时错误分类 → 504 QUERY_TIMEOUT（决策记录）

> 2026-11-04 归档：openspec change 已 archive；真容量级慢查询 e2e 作为剩余验证项，数据量具备时再补。

> openspec change: `openspec/changes/query-timeout-504/`（proposal/specs/design/tasks 同址）
> 本文档记"为什么"，change 记"改什么"。互补不重复。

## 背景：503 的根因链路（2026-10-08 会话定位）

`GET /query/log/trace/slowest?window_days=10&limit=10` 返回 `503 SERVICE_UNAVAILABLE "service temporarily unavailable"`：

```
window_days=10 → 粗排聚合（GROUP BY trace_id + HAVING 根span）扫 10 天全量 span
  ├─ openGauss：10 个日分区逐分区扫 + 哈希聚合
  └─ MySQL：无分区 + 无 timestamp 前导索引 → 全表扫
→ data 层 repoOpCtx 单笔 SQL 硬预算 5s（internal/data/utils.go repoOpTimeout）
→ SQL 未完成 → 错误串含 "context deadline exceeded"
→ biz.IsDependencyUnavailable 字符串命中（utils.go 该关键词注释原文即「R7 慢查询超时」）
→ mapDependencyError → 503 SERVICE_UNAVAILABLE
```

实锤证据：message `"service temporarily unavailable"` 在 kratos v2.5.0 源码零命中，唯一出处是项目自身 `internal/service/error_mapper.go`（grep 验证）——503 确由本项目错误映射层产生，非框架超时中间件。

关键事实：粗排聚合扫描量与 `limit` 无关、只随 `window_days` 线性走——`limit=10`/`1` 都救不了，结构性超时，非偶发抖动。

## 决策记录

### D1 超时单独分类，HTTP code=504（2026-10-08，用户拍板「504」）

- **采纳**：超时类 → `504 QUERY_TIMEOUT`；reason/message 见 D2。
- 采纳依据：与 Kratos 官方语义映射 `codes.DeadlineExceeded → http.StatusGatewayTimeout(504)`（v2.5.0 transport/http/status/status.go:74-75 已查证）一致；前端可按状态码直接区分「可重试依赖故障(503)」与「查询太重(504)」。

- **被否 A：维持 503 + reason=QUERY_TIMEOUT**——HTTP 语义 503=「服务暂不可用」（超时只是其成分之一），前端永远要多解析一层 reason 字符串；用户明说 reason 必须是「查询超时」且最终拍板 504。
- **被否 B：408 REQUEST_TIMEOUT**——语义为客户未及时发送请求，与「服务端查询超时」相反。
- **被否 C：不动**——故障定位每次多绕一跳（分不清查询重 vs 依赖宕机）。

### D2 响应定形：`reason=QUERY_TIMEOUT, message="query timed out"`

- **采纳**：message 用统一短句。mapper 为 5 个 RPC 共用，「请缩小时间范围」只对查询接口成立、对写路径无意义——行动指引留给前端按 reason/接口自行组装。

### D3 超时匹配策略：errors.Is + 裸串兜底；i/o timeout 有意排除

- **采纳**：`IsQueryTimeout(err)` = `errors.Is(err, context.DeadlineExceeded)` ∨ 错误串含 `deadline exceeded`。真库驱动证据：pgx deadCtx 错误链 Is 穿透已被既有真库测试证实（trace_test.go:287 / logevent_test.go:266 双写路径）。
- **排除 `i/o timeout` 的权衡**：TCP 层超时既来自网络分区（R6）也来自连接池耗尽（D7），无法从错误串区分「查询超时」——维持 503。已知代价：驱动层 readTimeout 型超时（错误串 i/o timeout 且无 deadline 链）会维持 503；主超时源是 repoOpCtx 的 ctx deadline（占绝大多数），可接受。
- **被否**：把 `i/o timeout` 一并归 504——网络分区被误报为「查询超时」，误导更糟。

### D4 IsDependencyUnavailable 与 IsQueryTimeout 正交化

- **采纳**：`deadline exceeded` / `context deadline exceeded` 两关键词从 IsDependencyUnavailable **移除**，超时判定独立函数；mapper 阶梯先查超时再查依赖。
- **被否**：保留原关键词、靠 mapper 判定顺序决定优先级——两个分类函数语义重叠，测试矩阵（同错误串在两函数下均为 true）无法表达「互斥分类」意图。

### D5 openapi.yaml 不手改

- **采纳**：openapi.yaml 为 protoc-gen-openapi 生成物（Makefile:43，`default_response=false`），错误响应本就不入生成范围，手改会被下次 `make api` 冲掉。错误契约以 error-mapping spec 为权威。**被否**：手工补 504 段。

### D6 mapper 按读写语境分流（2026-10-08，实施期 e2e 揭示后采纳）

- **采纳**：`mapDependencyError` 拆读写薄入口——写路径（PostTrace/CreateLogEvent）不启用超时分类（等待耗尽一律 503）；读路径（3 个查询接口）执行期 deadline → 504。IsQueryTimeout 负责形状识别（dial 排除 + errors.Is + 裸串兜底），IsDependencyUnavailable 保留 deadline 关键词 + 新增 dial tcp 兜底。
- **采纳依据（e2e 实证）**：Redis 宕机（docker stop）时 XADD 建连重试耗尽 1s ctx，go-redis 返回**纯 context.DeadlineExceeded 哨兵**——错误串无 "dial tcp" 字样，与 DB 慢查询超时形状完全重叠，首版实现把 RedisDown 从 503 误变成 504（e2e FAIL：`phase2-post: status = 504, want 503`）。形状不可分 → 唯一稳定区分信息是接口的依赖语境（写=Redis / 读=DB）。
- **被否**：stream_client 层把 dial 失败翻译成独立错误类型——改动大，超「只改错误分类」范围；维持首版互斥判读——依赖宕机被误报 504「查询超时」，前端误导。

### 更正 (2026-10-08)：D3 的「dial tcp 排除」认知演进

D3 原推断 Redis 宕机错误形态为 `dial tcp ...: context deadline exceeded`（混合串）——e2e 实测**不成立**：最终错误是纯哨兵（pool 内部日志含 dial 字样，但返回值不带）。dial 排除在 IsQueryTimeout 中保留的意义变为：**读路径 DB** 建连耗尽变体（database/sql dial 失败由 net.OpError 包装，串含 dial tcp）→ 落 503 而非 504。

## 决策（2026-10-12，双审裁决后用户拍板）

- **D7 连接池等待耗尽（读路径）归 504**：database/sql 池等待超时 = 裸 DeadlineExceeded 哨兵（无 dial tcp），与执行期超时错误形态不可分——读路径一律 504，"503=资源耗尽"旧口径在池等待形态下不成立；IsDependencyUnavailable / error_mapper 注释同步落字。
- **D8 范围口径：仅三 List 接口**：读写分流仅覆盖 TraceService 五接口；c_log RbLogQuery 维持老代码风格 Code:500 直返，刻意不纳入（error_mapper 头注释已声明，防后人误改）。
- **openspec 工件补齐**：`changes/query-timeout-504/`（proposal/design/tasks/delta spec）已创建（change 起始 2026-10-08 补记）；主 spec `specs/error-mapping/spec.md` 已同步终态（读写分流 + 504 Requirement + 补 ## Purpose），与其他三 change 一同批量归档（2026-10-12，openspec sync 时以 delta 覆盖主 spec 对应块——error-mapping 同步为 delta 终态版，块间 `---` 分隔线已成 delta 形态）。

## e2e 实证（2026-10-08）

- 首版（无分流）：`TestFaultInjection_RedisDown_Post503_Get200` FAIL（504 vs 503）——发现形状重叠。
- 终版（读写分流）：e2e 全套件 PASS；`DBDown_Get503`（DB 宕机 connection refused → 503）、`RedisDown_Post503`（纯哨兵 deadline → 503）、StreamFull/OOM → 503 全部保住；读路径慢查询 504 由单测 + data 真库 deadCtx 断言闭环。

## 待实测

- ~~双方言读路径真库 deadCtx 断言~~ ✅ 已补（data/logevent_test.go `deadCtx error chain keeps DeadlineExceeded`，openGauss 实测过）
- 真容量级慢查询 e2e（window_days=10 大数据量）依赖数据量，留待根因 change 的性能基线时验证；当前闭环 = data deadCtx（错误形状）+ service 分类（映射）两层。


## 关联

- 2026-09-21 add-slowest-traces-api（粗排两步法引入）
- 2026-09-23 clear-dialect-leak-slowest-traces（IDX 删除：idx_parent_time 曾删除，timestamp 前导索引缺陷是本根因的一半）
- TODO DB 层超时排查手册：.opencode/memory/trace-sql-playbook.md（若后续要查生产慢查询可复用其巡检 SQL）
