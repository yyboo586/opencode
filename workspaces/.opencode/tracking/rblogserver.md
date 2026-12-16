---
title: rblogserver 事实与待办
type: note
topic: rblogserver-todo
date: 2026-12-16
updated: 2026-12-16
repo: rblogserver
summary: rblogserver 事实（写入链路现状/批量写入接口）与待办
template: fact-todo-v1
---

# rblogserver 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、机制与参考；`## 待办` 收敛需求、讨论与待办；rbruleserver exporter 侧见 `rbruleserver.md`。

## 事实

### 批量写入接口（暂不实施，方案备查）

> 2026-09-20 分析；2026-11-04 决策暂不实施，同日由 note 提升为 knowledge。

#### 变更记录
- 2026-09-20：分析 rblogserver 写入链路与 rbruleserver `LogServerSpanExporter`，形成批量写入备选方案。
- 2026-11-04：决策暂不实施；同日由 note 提升为 knowledge。
- 2026-12-16：修正过时端点/代码锚点（现行为 `/api/v1/rb-log-server/spans`）；工作区移除 `memory/` 层，转回 tracking note；按仓库拆分：rblogserver 侧接口/契约在本篇，exporter 侧见 `rbruleserver.md`。

#### 现状

- 本文是**方案备查**，不是已实施功能。
- 2026-11-04 决策：**暂不实施**；当前 rbruleserver 仍逐条 POST，rblogserver 没有批量写入 API。
- **代码零改动**，本文仅记录分析结论与完整方案，未来实施时直接引用。
- 重新评估触发条件：
  - rblogserver 新增批量写入 API；
  - trace 写入量 / HTTP 往返成为瓶颈或成本项。
- 实施时另开 task / openspec change，先加载 `tdd` skill，不直接在本篇上改代码。

#### 关键事实

##### rblogserver 侧（写入链路现状）

- API 层唯一写入端点：`POST /api/v1/rb-log-server/spans`（`api/rblog/v1/rb_log.proto:163-165`，`body:"trace"` 单数字段）→ `TraceService.PostTrace`（`internal/service/trace_service.go:31`）→ `TraceUsecase.PostTrace`（校验单闸门 + XADD，`internal/biz/trace.go:82`）→ Redis Stream（每 span 一次 Lua XADD，`internal/data/stream_client.go:179`）
- **无批量 API**：proto 无 `BatchPostTrace`、无 repeated Trace 写入消息；`repeated traces` 只出现在查询响应（ListTraceReply）
- 批量发生在**内部消费层**：ConsumerManager → `TraceUsecase.HandleBatch`（`internal/biz/trace.go:334`，逐条解析+校验过的消息 → `InsertTraces` 单条多行 SQL → 按 InsertError.Class 决策 Ack/Retry/Dropped）
- Stream 读取批大小 `readCount` 默认 10、block 5s（`internal/data/stream_client.go:118-126`）
- Stream 满：Lua XADD 原子检查，返回 `ErrStreamFull` → `mapDependencyError` 映射 503 SERVICE_UNAVAILABLE（`error_mapper.go:17`）
- 逐条 API 失败语义：校验失败 400（status=0 等）、Stream 满 503

#### 决策台账

##### D1 暂不实施（2026-09-20 分析 / 2026-11-04 决策，采纳）

- 背景：逐条 POST 有重复往返，但本地 loopback 收益中等；批量需要 rblogserver 跨仓契约先行。
- 选择：保持现状，逐条 POST；本文保留完整方案备查。
- 理由：rblogserver 当前只有单条写入 API；先改 rbruleserver 只能做半套，收益与复杂度不匹配。
- 被否：立即批量改造（需先改 rblogserver 契约，跨仓成本高）。
- 失效条件：rblogserver 新增批量写入 API；或 trace 写入量 / HTTP 往返成为瓶颈、成本项。
- 状态：现行。

##### D2 note → knowledge（2026-11-04，采纳）

- 依据：决策已明确（暂不实施），不属于“探索中”；按记忆机制转 knowledge，方案备查。
- 后果：触发条件满足时另开 task / openspec change；不直接在本篇上改代码。

#### 边界与坑

- 响应契约 per-item vs 整批未定；实施前确认。
- openspec 归属取决于 `add-opentelemetry-tracing` 是否已归档；若已归档则新开小 change。

#### 验证与来源

- 代码位置：`rblogserver` 的 `api/rblog/v1/rb_log.proto:163-165`、`internal/service/trace_service.go:31`、`internal/biz/trace.go:82,334`、`internal/data/stream_client.go:118-126,179`、`error_mapper.go:17`。
- 2026-09-20 两侧源码核实；2026-11-04 决策暂不实施并提升为 knowledge。
- 关联：openspec change `add-opentelemetry-tracing`。

## 待办

| 编号 | 事项 | 状态 | 说明 |
|---|---|---|---|
| T1 | 提供批量写入接口（暂不实施，方案备查） | 待触发 | 触发条件：rblogserver 新增批量写入 API，或 trace 写入量/HTTP 往返成为瓶颈；契约见下方完整方案 |

### 批量写入接口（未决问题）

#### 未决问题

1. 响应契约：per-item 结果 vs 整批结果？
2. openspec 落点：并入 `add-opentelemetry-tracing` 还是新开？
3. 是否等待 rblogserver 侧 pipeline 批量 XADD 再实施？

### 批量写入接口（完整方案契约备查）

#### 完整方案（未来实施时引用）

##### 契约（rblogserver 新增端点，另开会话实施）

```text
POST {base}/api/v1/rb-log-server/spans/batch   ← 建议路径，按现行单条端点命名对齐；实施时以新 proto 为准
body: {"traces": [ {...logServerTrace JSON 形态...} ]}
2xx: {"rejected":[{"index":2,"span_id":"...","reason":"..."}]}   ← 有效条目已入流，失败条目列出（per-item 结果）
404: 旧版 rblogserver → 客户端永久降级逐条（自动兼容，无需配置项）
其他 4xx → 本批逐条回放隔离毒 span（好 span 不陪葬）
5xx/网络错误 → return err → BSP 整批重试（语义不变，重复靠主键幂等兜底）
```

- 响应契约倾向 **per-item 结果**（与 rblogserver 内部 HandleBatch 的逐条 Dropped 语义同构，客户端无需回放逻辑）——提案时用户未选定，实施前再确认
- rblogserver 侧改造点：proto 新增 `BatchPostTrace`（repeated Trace）+ HTTP handler；service 层逐条 `validateTrace` + XADD 收集 rejected；可选优化 pipeline 批量 XADD（对齐 HandleBatch 风格）

##### openspec 归属（用户决策时倾向）

并入现有 change `add-opentelemetry-tracing`（spec.md 双后端导出 requirement 增补批量语义）——但 change 已核验完 10/11，实施时若 change 已归档则新开小 change。

## 相关专题

- [logserver_exporter 批量写入（rbruleserver 侧）](rbruleserver.md)
