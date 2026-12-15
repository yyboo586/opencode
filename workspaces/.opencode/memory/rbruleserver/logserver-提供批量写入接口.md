---
title: logserver_exporter 批量写入（暂不实施，方案备查）
type: knowledge
topic: rbruleserver-logserver-batch-write
status: 现行
date: 2026-09-20
updated: 2026-11-04
repo: rbruleserver
summary: 批量写入收益有限，暂不实施；触发条件备查
template: topic-v1
---

# logserver_exporter 批量写入（暂不实施，方案备查）

> 2026-09-20 分析；2026-11-04 决策暂不实施，同日由 note 提升为 knowledge。

## 现状

- 本文是**方案备查**，不是已实施功能。
- 2026-11-04 决策：**暂不实施**；当前 rbruleserver 仍逐条 POST，rblogserver 没有批量写入 API。
- **代码零改动**，本文仅记录分析结论与完整方案，未来实施时直接引用。
- 重新评估触发条件：
  - rblogserver 新增批量写入 API；
  - trace 写入量 / HTTP 往返成为瓶颈或成本项。
- 实施时另开 task / openspec change，先加载 `tdd` skill，不直接在本篇上改代码。

## 关键事实

### rblogserver 侧（写入链路现状）

- API 层唯一写入端点：`POST /save/log/trace`（`rb_log.proto:124`，`body:"trace"` 单数字段）→ `TraceService.PostTrace`（`trace_service.go:27`）→ `TraceUsecase.PostTrace`（校验单闸门 + XADD，`biz/trace.go:127`）→ Redis Stream（每 span 一次 Lua XADD，`stream_client.go:173-182`）
- **无批量 API**：proto 无 `BatchPostTrace`、无 repeated Trace 写入消息；`repeated traces` 只出现在查询响应（ListTraceReply）
- 批量发生在**内部消费层**：ConsumerManager → `TraceUsecase.HandleBatch`（`biz/trace.go:158`，逐条解析+校验过的消息 → `InsertTraces` 单条多行 SQL → 按 InsertError.Class 决策 Ack/Retry/Dropped）
- Stream 读取批大小 `readCount` 默认 10、block 5s（`stream_client.go:118-126`）
- Stream 满：Lua XADD 原子检查，返回 `ErrStreamFull` → `mapDependencyError` 映射 503 SERVICE_UNAVAILABLE（`error_mapper.go:17`）
- 逐条 API 失败语义：校验失败 400（status=0 等）、Stream 满 503

### rbruleserver 侧（exporter 现状）

- `LogServerSpanExporter`（`internal/tracing/logserver_exporter.go`）作为第二个 Batcher 挂 TracerProvider（`tracer.go:61`）
- BSP 本来就攒批（默认 512 条或 5s 触发一次 `ExportSpans`，`batch_span_processor.go:33,51`），exporter 拿到的已是 `[]ReadOnlySpan` 整批，**当前只是逐条 POST**
- 现状语义：逐条 `exportOne`；无效 span/时间倒序跳过；4xx 丢弃记日志（防毒批）；5xx/网络错误 return err → BSP 整批重试；`seq` 原子自增生成 id（start 纳秒 + 序列）
- **无 exporter 专属测试**（`tracer_test.go`/`leak_test.go` 均不覆盖 `ExportSpans`/`exportOne`；openspec tasks 1.4 的核验由 design 阶段人工核对 + e2e 手动验证覆盖）
- 已核实无测试引用 `LogServerSpanExporter`/`logServerTrace`（grep 全仓 0 命中），改造成本不扩散

### 收益评估（诚实结论）

- 8 span/链从 8 次 HTTP 往返 → 1 次；中途故障整批原子重试（现状逐条部分成功后 BSP 重发全批，靠 rblogserver 主键幂等兜底，有重复 XADD 流量）
- 本地 loopback 下收益中等，属整洁性/前瞻性改造，非瓶颈修复
- 真正放大收益的是 rblogserver 侧配套 pipeline 批量 XADD（未来会话）

### 完整方案（未来实施时引用）

#### 契约（rblogserver 新增端点，另开会话实施）

```text
POST {base}/save/log/trace/batch
body: {"traces": [ {...logServerTrace JSON 形态...} ]}
2xx: {"rejected":[{"index":2,"span_id":"...","reason":"..."}]}   ← 有效条目已入流，失败条目列出（per-item 结果）
404: 旧版 rblogserver → 客户端永久降级逐条（自动兼容，无需配置项）
其他 4xx → 本批逐条回放隔离毒 span（好 span 不陪葬）
5xx/网络错误 → return err → BSP 整批重试（语义不变，重复靠主键幂等兜底）
```

- 响应契约倾向 **per-item 结果**（与 rblogserver 内部 HandleBatch 的逐条 Dropped 语义同构，客户端无需回放逻辑）——提案时用户未选定，实施前再确认
- rblogserver 侧改造点：proto 新增 `BatchPostTrace`（repeated Trace）+ HTTP handler；service 层逐条 `validateTrace` + XADD 收集 rejected；可选优化 pipeline 批量 XADD（对齐 HandleBatch 风格）

#### rbruleserver 侧改动（可先行部署，落点全在 exporter 内部）

1. 新增 `logServerBatchRequest/Reply` 结构 + `exportBatch()`；`ExportSpans` 改为：转换整批（沿用现有过滤）→ 降级标记开启则逐条，否则整批一次 POST
2. `degraded atomic.Bool`：收到 404 置位，本批 + 后续批次全走现有 `exportOne` 逐条路径——对老版 rblogserver 行为与现状完全等价
3. 逐条回放复用 `exportOne`；`seq` 自增 id、字段映射、4xx 丢弃语义全部不动

#### 测试计划（实施时先加载 tdd skill）

httptest 服务覆盖：2xx+rejected 解析、404 降级后行为等价现状、其他 4xx 回放、5xx 报错、空批 no-op、`ExportSpans` 端到端一次 POST 断言；`TestTracingE2E`（logServerURL=""）不受影响。

#### 部署顺序（无耦合）

rbruleserver 先上 → 走降级逐条（现状等价）；rblogserver 升级后自动切换批量。向前兼容，与 rbIotServer traceparent 先例同模式。

#### openspec 归属（用户决策时倾向）

并入现有 change `add-opentelemetry-tracing`（spec.md 双后端导出 requirement 增补批量语义）——但 change 已核验完 10/11，实施时若 change 已归档则新开小 change。

## 决策台账

### D1 暂不实施（2026-09-20 分析 / 2026-11-04 决策，采纳）

- 背景：逐条 POST 有重复往返，但本地 loopback 收益中等；批量需要 rblogserver 跨仓契约先行。
- 选择：保持现状，逐条 POST；本文保留完整方案备查。
- 理由：rblogserver 当前只有单条写入 API；先改 rbruleserver 只能做半套，收益与复杂度不匹配。
- 被否：立即批量改造（需先改 rblogserver 契约，跨仓成本高）。
- 失效条件：rblogserver 新增批量写入 API；或 trace 写入量 / HTTP 往返成为瓶颈、成本项。
- 状态：现行。

### D2 note → knowledge（2026-11-04，采纳）

- 依据：决策已明确（暂不实施），不属于“探索中”；按记忆机制转 knowledge，方案备查。
- 后果：触发条件满足时另开 task / openspec change；不直接在本篇上改代码。

## 边界与坑

- 响应契约 per-item vs 整批未定；实施前确认。
- 404 降级逐条，行为与现状等价；5xx 整批重试，重复靠 rblogserver 主键幂等兜底。
- 无 exporter 专属测试；改造需补 httptest，先加载 `tdd` skill。
- 批量收益在 loopback 下中等，真正放大收益依赖 rblogserver 侧 pipeline 批量 XADD。
- openspec 归属取决于 `add-opentelemetry-tracing` 是否已归档；若已归档则新开小 change。

## 未决问题

1. 响应契约：per-item 结果 vs 整批结果？
2. openspec 落点：并入 `add-opentelemetry-tracing` 还是新开？
3. 是否等待 rblogserver 侧 pipeline 批量 XADD 再实施？

## 验证与来源

- 代码位置：`rblogserver` 的 `rb_log.proto:124`、`trace_service.go:27`、`biz/trace.go:127,158`、`stream_client.go:118-126,173-182`、`error_mapper.go:17`；`rbruleserver` 的 `internal/tracing/logserver_exporter.go`、`tracer.go:61`、`batch_span_processor.go:33,51`。
- 2026-09-20 两侧源码核实；2026-11-04 决策暂不实施并提升为 knowledge。
- 关联：openspec change `add-opentelemetry-tracing`。
