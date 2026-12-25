---
title: rbruleserver 事实与待办
type: note
topic: rbruleserver-todo
date: 2026-12-16
updated: 2026-12-25
repo: rbruleserver
summary: rbruleserver 链路追踪现行设计与机制（1.2.0/1.2.10 口径），及暂不实施的 HTTP/MCP 埋点与批量写入方案备查
template: fact-todo-v1
---

# rbruleserver 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、设计与决策；`## 待办` 收敛待触发需求；跨仓主题另立 note 并在此互链。

## 事实

### 链路追踪（现行设计与机制，rbruleserver 1.2.0 / rblogserver 1.2.10）

**目标 span 树（嵌套式 = 执行路径）**

```text
SendDeviceData (gRPC SERVER span, otelgrpc 自动)     ← 唯一的提取/建根边界
└─ rulechain.execute <chainId>                       ← 链 span（ChainSpanOpts 三选项包夹）
   └─ rulechain.node sensor1                         ← Before/After 切面（node_span=true 时）
      └─ rulechain.node actuator1
         └─ mqtt.publish <topic> (PRODUCER)          ← actuator 内 JS 包装 UDF
            └─ (下游续链)
```

- **核心设计决策**：提取点在 gRPC 传输边界（`Pool.Range` 扇出多链共享 server span 父节点，保持组件干净）；选嵌套树而非扁平以保留“哪个节点发出”的归属；出口 W3C `traceparent`（`00-<trace-id>-<parent-span-id>-<flags>`）单字段写入 `EmqRuleMessageData`（`omitempty` 兼容旧下游，不动旧业务 `trace_id`）；`ParentBased(TraceIDRatioBased)` 整链采样（当前固定 `sample_ratio=1.0`）；`[tracing] enable=false` 默认关闭零侵入。
- **gRPC 入口与静默分流**：`otelgrpc.NewServerHandler()`（`device_data.go`，仅 `Tracing.Enable` 时挂载）在 `TagRPC` 提取 `traceparent` 建 SERVER 根 span 并写入 ctx（无 header 自立新 trace），响应返回即 End（异步链子 span 晚于父结束可正常渲染）。`!HaveDeviceIds` 等 4 类提前 return 保留入口过滤防空跑规则链，并通过 `MarkSilentDrop(ctx)` 打 `rb.silent` 内部属性 + 双通道 `silentFilterExporter` 在导出层整批过滤，使 Jaeger / `rb_trace` 零痕迹。
- **RuleGo AOP 与 `node_span` 开关**：只用节点级 `Before`（开节点 span + `SetContext` 下传）与 `After`（关 span），`Order=500`、引擎实例隔离且热重载保留。`1.1.1` 起节点级 span 受 `[tracing] node_span` 控制（默认 `false` 仅记链 span；`true` 恢复逐节点 span，修改需重启）；`1.2.0` 平台 HTTP 调用已接入 W3C `traceparent`/`tracestate` 传播。弃用 `Around`（返回 `(msg, false)` 直走 `childDone()` 致完成计数提前归零、链 span 截断与丢错）；链级用消息级 `ChainSpanOpts` 而非 `Start/End/Completed` 切面（切面拿不到外部父 ctx）。
- **出口 JS 包装与无父降级契约**：`publicMessage` 为 Init 注册闭包、拿不到 per-message `RuleContext`，改为 Go 实现 `__rbPublicMessage(payload, rc)` + 同名 JS 包装转发 goja 每次执行注入的 `$ctx`（用户脚本零改动、无并发串扰）；在 `internal/component/actuator_tracing.go` 建 `mqtt.publish`（`PRODUCER`）并 `propagation.Inject` 写入 `internal/data/emq_message_data.go` 的 `EmqRuleMessageData.TraceParent`。追踪关闭或无有效父 span（`rc==nil` / `GetContext()==nil` / `!trace.SpanContextFromContext(goCtx).IsValid()`）时，`startPublishSpan` 返回 no-op——**不新建孤立根 span、不注入 `traceparent`**，避免下游续出断链孤立 trace。
- **生命周期、回调时机与防泄漏**：节点 span 横跨切面、协程池与图分支，不可直接 `defer span.End()`：
  - **链 span 不可早 End**：`WithOnEnd` 仅在分支无路可走时触发（链含 `end` 节点时仅 `end` 节点触发），每消息 `0~N` 次，只可叠加 `RecordError`；唯一安全的 `End` 在 `OnAllNodeCompleted`（`childReady`/`childDone` 嵌套归零 + CAS，每消息恰好 `1` 次，含错误/停机路径）。
  - **节点 span 防漏 End**：组件直接 `ctx.DoOnEnd()`（sensor 不匹配、actuator 死区、`end` 节点）会跳过 `TellNext/TellSuccess/TellFailure` 路径上的 `After` 切面，且 BSP 只在 End 时导出；为避免误路由或假失败，维持组件退场语义，靠 `Before` 登记 `nodeSpanTracker` + `OnAllNodeCompleted` 调 `endAll()` 兜底（重复 End 幂等）。
- **出口 UDF 状态收口与 `status` 0–3 映射**：UDF 为同步函数，封装 `endSpan(span, err)`（先 `RecordError` + `SetStatus(codes.Error)` 再 `End`），必须用闭包 `defer func() { endSpan(pubSpan, err) }()`（直接传参在注册时捕获 `nil`）。OTel `codes` 固定三态（`Unset=0 / Error=1 / Ok=2`，仅 `Error` 保存 description），禁直接传入 rblogserver 落库枚举，由 exporter `mapOTelStatus` 转换（`Error→2`，其余 `→1`）。rblogserver `status` 为 int32 `[0,3]`（`0=PROCESSING`、`1=COMPLETED`、`2=FAILED`、`3=TIMEOUT`），`3` 语义为“客户端判定超时”，rbruleserver 生产代码仅产 `1/2`。边界：发布失败只标 `mqtt.publish` 子 span（不向上传播）；去重早退无记录；panic 不 recover 维持 `Unset`。
- **双导出与速率丢弃语义**（`tracer.go`）：`InitTracer` 对同一 `TracerProvider` 挂两条独立 `WithBatcher`——OTLP（Jaeger，仅本地）与 `LogServerSpanExporter`（rblogserver `/api/v1/rb-log-server/spans`，日志事件 `/api/v1/rb-log-server/log-events`，**线上唯一 trace 后端**），失败隔离；exporter 丢弃 OTel `events`；`timestamp` 精度毫秒，查询展示按 `startTimeUnixNano` 升序排序。**业务永不阻塞**（未配 `WithBlocking` 走 `enqueueDrop`、规则链异步、建 span 纯内存），**追踪两级静默丢弃**（无项目日志，仅 `otel.Handle` / BSP `dropped` 计数）：
  - **L1 队列满丢单条**：默认 `MaxQueueSize=2048` / `MaxExportBatchSize=512` / `BatchTimeout=5s`（稳态 ~102 span/s）；LogServer 逐条 POST 慢于 OTLP 批量上报，高并发先满先丢致双后端不一致。
  - **L2 导出失败丢整批**：4xx 丢弃；网络/5xx 返回 error 后，**OTel SDK BSP 不重试、直接清空该批**（OTLP 因 `otlptracehttp` 内置 retry 不受影响；rblogserver 不可用 >5s 即整批丢失）。
  - **缓解优先级**：`sample_ratio` 配置化 > LogServer 批量写入/内部缓冲重试 > 调大 Batcher 参数（不建议 `WithBlocking`）。
- **跨仓背景单 span**：EMQX exhook 回调 `rbEdgeServer` `OnMessagePublish` 不带 `traceparent`，背景转发消息会产生无 `device.id` 的单 span 根 trace；详见 [rb_trace 链路分析](rb_trace链路分析.md) 与 [边缘服务器链路机制](边缘服务器-链路机制.md)。

### HTTP 与 MCP 入口埋点（暂不实施，2026-09-20 决策）

- **现状与决策（D1）**：仅 gRPC `SendDeviceData` 已接入；HTTP 数据面（`/rules/:id/execute` 同步、`/rules/:id/notify` 异步）、管理类 REST API、MCP 工具与 WebSocket 未接入。2026-09-20 决策暂不实施（openspec `add-opentelemetry-tracing` 列为 Non-Goal），未来立项另开独立 change。
- **关键机制与分析倾向**：RuleGo rest endpoint 自建 `http.Server` 无中间件注入点，且异步 `PostMsg` 将 ctx 置为 `context.Background()`（外包 `otelhttp` 会断链）；正确接缝为 `RouterOptions.WithContextFunc(baseCtx, exchange)`（从 `exchange.In.Headers()` 提取 `traceparent` 建入口 span 返回 ctx，下游节点/出口埋点全复用）。分析倾向（未定案）：仅埋数据面（管理类 REST API 噪声大倾向不埋）；接受入口 span 兼任链 span（一请求一链，规避 `WithOnAllNodeCompleted` 回调无 ctx 无法 per-message 收尾链 span 的限制）。
- **MCP 侧**：传输层同 HTTP；工具 handler（`internal/service/mcp.go`）自带 ctx，`ruleChainToolHandler` 可直接复用 `ChainSpanOpts`，`componentToolHandler` 传入 `NewRuleContext`，改动极小。
- **边界**：旧组件直发 MQTT（`emq_client.PublicMsg`）改签名波及面大；WebSocket 调试通道属旁观者不埋；子链 `TellFlow` 不传 ctx（引擎限制）。

### logserver_exporter 批量写入（rbruleserver 侧，暂不实施，2026-11-04 决策）

> rblogserver 侧需求、契约与决策见 [rblogserver 事实与待办](rblogserver.md)「批量写入接口（暂不实施，方案备查）」。

- **现状与收益**：`LogServerSpanExporter`（`internal/tracing/logserver_exporter.go`）拿到 BSP 攒好的 `[]ReadOnlySpan` 后仍逐条 `exportOne` POST（`seq` 自增生成 id；4xx 丢弃防毒批；5xx/网络报错后 BSP 不重试、直接清空该批）。批量 POST 可将 8 span/链由 8 次往返减为 1 次，但本地 loopback 下收益中等，真正放大收益依赖 rblogserver 侧 pipeline 批量 XADD；2026-11-04 决策暂不实施。
- **预研方案要点**：exporter 内部新增 `exportBatch()` 与 `degraded atomic.Bool`——收到老版 rblogserver `404` 自动降级逐条 `exportOne`，支持 rbruleserver 先行部署；若要 5xx 不丢须在 exporter 内部做缓冲重试（重复靠 rblogserver 主键幂等兜底）；实施前须先补 `httptest` 专属单测（当前无 exporter 单测，先加载 `tdd` skill）。

## 待办

| 编号 | 事项 | 状态 | 说明 |
|---|---|---|---|
| T1 | HTTP/MCP 入口埋点（暂不实施） | 待触发 | 业务需 HTTP/MCP 跨服务链路时新开 change；未决：管理类 API 范围、是否接受无独立链 span 形态 |
| T2 | logserver_exporter 批量写入（rbruleserver 侧，暂不实施） | 待触发 | 随 `rblogserver.md` 批量接口触发；按 404 自动降级方案实施并补 `httptest` |

## 相关专题
- [rblogserver 事实与待办](rblogserver.md)
- [rb_trace 链路分析](rb_trace链路分析.md)
- [边缘服务器链路机制](边缘服务器-链路机制.md)
- [edge / rule 日志输出去向（现状）](log-output-edge-rule.md)
