---
title: HTTP 与 MCP 入口埋点（暂不实施）
type: knowledge
topic: rbruleserver-trace-http-mcp
status: 现行
date: 2026-09-20
updated: 2026-11-04
repo: rbruleserver
summary: HTTP/MCP 入口埋点分析；决策暂不实施
template: topic-v1
---

# HTTP 与 MCP 入口埋点（暂不实施）

> 2026-09-20 用户决策暂不实施；2026-11-04 由 note 提升为 knowledge（决策已明确，不再属于探索中）。

## 现状

- gRPC 入口 `SendDeviceData` 已随 change `add-opentelemetry-tracing` 接入链路追踪。
- HTTP / MCP / WebSocket 入口未接入；用户 2026-09-20 决策先不做更改，保持现状。
- 本文只沉淀分析结论，无代码改动。未来立项时为独立 change；`add-opentelemetry-tracing` 的 design.md 已将 HTTP/MCP 入口埋点列为 Non-Goal，不应扩入旧 change。

## 关键事实

### gRPC 路径的三步自动化

```text
rbIotServer ──metadata: traceparent──> otelgrpc StatsHandler
                                        | ① 提取/新建 trace
                                        | ② 建 SERVER span
                                        v ③ 写入 ctx
                          deviceData(ctx, data) ── MarkDrop 分流路径
                                        |
                        ChainSpanOpts(ctx, ...) 每条链一个链 span
                                        |
                        Before/After 切面 → 节点 span（SetContext 下传）
                                        |
                        actuator JS UDF → mqtt.publish span + 注入 traceparent
```

关键：otelgrpc 把「提取 traceparent、建 SERVER span、塞进 ctx」三件事全自动做了，业务代码只拿到带 span 的 ctx 往下传。其它入口没有这个免费午餐，需自己补齐这三步。

### 入口盘点（2026-09-20 读代码核实）

| 入口 | 活跃 | 进规则链 | 代码位置 |
|------|------|----------|----------|
| HTTP REST 管理类（/rules CRUD、/components、/login、/locales、/logs、marketplace、dynamic-components） | 是 | 否 | `internal/router/http.go` |
| HTTP 数据面 Execute `/rules/:id/execute`（同步 Wait） | 是 | 是 | `internal/controller/rule.go:263` |
| HTTP 数据面 PostMsg `/rules/:id/notify`（异步不等待） | 是 | 是 | `internal/controller/rule.go:295` |
| MCP SSE/message 传输层 | config 可选 | 间接 | `internal/controller/mcp.go` → ServeHTTP 透传 |
| MCP 工具执行规则链 executeRuleChain 等 | 随 MCP | 是 | `internal/service/mcp.go:274,293,437`（直调 OnMsgAndWait） |
| MCP 组件单测工具（componentToolHandler） | 随 MCP | 单节点 | `internal/service/mcp.go:204`（NewRuleContext） |
| WebSocket 调试通道 | 是 | 否（旁观者） | `internal/router/websocket.go`（debug 观察者） |
| MQTT / schedule 端点 | 已注释 | - | `internal/router/mqtt.go` 全注释 |
| gRPC HealthCheck | 是 | 否 | otelgrpc 已自动覆盖 |

### 三个关键机制

#### HTTP 端点底层是 net/http，但无中间件注入点

RuleGo rest endpoint 自建 `http.Server` 且 Handler 写死（rulego v0.33.0 `endpoint/rest/rest.go:1292`，`startServer()` 内 `Handler: rest.router`）。`Registry.New` 只收配置，**不提供注入 otelhttp 中间件的机会**。`rest.Server` 是导出字段，Start() 后可偷换 Handler，但存在竞态窗口且时机 hack。

#### 异步路由会丢 request context（最容易踩的坑）

```go
// rulego rest.go:1211-1215
var ctx = r.Context()
if !isWait {
    //异步不能使用request context，否则后续执行会取消
    ctx = context.Background()
}
rest.DoProcess(ctx, router, exchange)
```

**光在 handler 外包一层 otelhttp 不够**——PostMsg（异步）的 ctx 是 Background，包在外面的 span 传不到规则链。但 HTTP headers 还在 `exchange.In` 上，所以 traceparent 提取必须发生在能看到 exchange 的钩子里。

#### 幸运钩子：RouterOptions.WithContextFunc

RuleGo 官方注释点名该钩子适用 "Enable Tracing"（`api/types/endpoint/options.go:239`）。执行链路：

```text
rest.handler → DoProcess → createContext
                              |
          router.GetContextFunc()(baseCtx, exchange)  ← 钩子在这
                              | 返回 span ctx
                              v
          To.Execute(ctx) → ChainExecutor（impl/endpoint.go:965）
                              | opts append types.WithContext(ctx)  ← 链基底 ctx 就是 span ctx
                              v
          ruleEngine.OnMsg(msg, opts)
                              |
          NodeSpanAspect.Before(ctx.GetContext())  ← 节点 span 自动挂上来
```

**只要 ContextFunc 返回带 span 的 ctx，现有节点切面、mqtt.publish span、出口 traceparent 注入整条下游全白捡，一行不用改。** 与 gRPC 路径「ctx 一路下传」是同一接缝。

### 方案对比

```text
方案 A：otelhttp 包住整个 http.Server.Handler
-----------------------------------------------------------------
ep.GetServer().Handler = otelhttp.NewHandler(原handler, "rbruleserver")
+ 标准 semconv，全路由（含 CRUD/静态/登录）一把梭
- PostMsg 异步路径 ctx=Background，span 断链 → 仍需配 ContextFunc
- span 结束时机 = ServeHTTP 返回，对异步恰好对（响应即完）
- Start() 后换 Handler 有竞态窗口
- 管理类 API span 量大、价值低（纯 CRUD 无跨服务意义）

方案 B：数据面路由上 ContextFunc（分析倾向，未定案）
-----------------------------------------------------------------
Execute / PostMsg / MCP 路由各加 WithContextFunc：
  1. propagator.Extract(exchange.In.Headers())  ← headers 异步下也可用
  2. tracer.Start(parent, "http.execute chain:${id}", SpanKindServer)
  3. 返回 spanCtx → 链基底 ctx
  span 收尾：路由尾部加一个 Process（Execute 已有尾结点，PostMsg 补一个）
+ 精确覆盖数据面；管理类 API 天然不埋
+ 与 gRPC 路径形态一致（入口 span → 节点 span → mqtt.publish）
- 无 otelhttp 标准属性，method/status/route 手写 semconv
- 每条路由挂一次（可包 helper 收敛成一行）
```

### 链 span 缺层问题

gRPC 路径每条链有 `ChainSpanOpts` 建的 `rulechain.execute <id>` 链 span（`OnAllNodeCompleted` 收口）。但 endpoint 驱动的链不走 deviceData，opts 是路由构建期静态的（`SetOpts`），**无法 per-message 注入链 span**——`WithOnAllNodeCompleted(func())` 回调签名无 ctx，闭包拿不到当次消息的 span。

```text
形态 1（ContextFunc 只建入口 span，分析倾向）   形态 2（入口+链 span 双层）
http.execute chain:xxx (SERVER)                http.request (SERVER)
  ├─ rulechain.node sensor                       └─ rulechain.execute chain:xxx
  │    └─ mqtt.publish                               ├─ node ...
  └─ rulechain.node ...                              └─ mqtt.publish

  简单；链 id 编码进入口 span 名                 形态统一，但收尾要自己解决：
  无链 span 层，与 gRPC 形态不对称               OnAllNodeCompleted 不可用，
                                                 只能挂路由尾 Process（异步时
                                                 链还在跑，收尾时机失真）
```

形态 1 的不对称可解释：gRPC 路径链 span 是为「一条消息扇出多条链」每链一个分支；HTTP Execute 天然一请求一链，入口 span 兼任链 span。

### MCP 的两个层次

- **MCP SSE/HTTP 传输层**：本质是 HTTP 请求，走方案 B 的 ContextFunc 即可覆盖。
- **MCP 工具 handler 层**：ctx 来自 mcp-go server，直接可用。
  - `ruleChainToolHandler`（mcp.go:274）：ctx → tracer.Start("mcp.tool ...") → **ChainSpanOpts(spanCtx, ...) 传给 ExecuteAndWait（复用现成函数，其签名本收 opts）** → 链 span 层形态与 gRPC 完全对齐。
  - `componentToolHandler`（mcp.go:204）：ctx → NewRuleContext(spanCtx, ...) → 单节点 span 挂上来。

MCP 侧几乎零改动能接上（工具 handler 的 ctx 是现成的，不像 HTTP 需要提取 headers）。

## 决策台账

### D1 暂不实施（2026-09-20，采纳）

- 背景：gRPC 已接入；HTTP/MCP 入口的范围、形态、落点三问未定，立即实施收益不明确。
- 选择：只分析不实施，保持现状。
- 理由：避免把 HTTP/MCP 入口扩入已接近完成的 `add-opentelemetry-tracing`；先保留分析结论，未来立项再评估。
- 被否：立即实施（范围/收益不明确，且会扩大旧 change 的 Non-Goal）。
- 失效条件：业务需要 HTTP/MCP 入口的跨服务链路，或现有 gRPC 路径无法覆盖排障需求。
- 状态：现行。

### D2 note → knowledge（2026-11-04，采纳）

- 依据：决策已明确（暂不实施），不属于“探索中”；按记忆机制转 knowledge，保留未来立项入口。
- 后果：后续立项另开 task / openspec change，先读本文档；不直接在本篇上改代码。

## 边界与坑

- 旧组件直发 MQTT（`emq_client.PublicMsg`，sensor 等非 actuator 路径）无 traceparent——若扩大范围需触碰 PublicMsg 签名（传 ctx），波及面大。
- WebSocket 调试通道：旁观性质，建议继续不做。
- 子链 TellFlow 不传 ctx：引擎内部限制，维持不动。
- HTTP 异步 PostMsg 的 ctx 是 Background，外层 otelhttp 的 span 传不进规则链；traceparent 必须从 `exchange.In.Headers()` 提取。
- 管理类 REST API span 量大、价值低，分析倾向不埋。
- 链 span 形态 1 无独立链 span，与 gRPC 形态不对称；形态 2 异步收尾时机失真。二者取舍未定。

## 未决问题

1. **范围**：管理类 REST API（登录、规则 CRUD）要不要埋？分析倾向不埋（噪声 > 价值）。
2. **形态**：接受「HTTP 数据面无独立链 span」（形态 1）吗？还是强行对齐形态 2（代价是异步收尾时机失真）？
3. **落点**：新开独立 change（建议），不扩入 `add-opentelemetry-tracing`。

## 验证与来源

- 代码位置：入口表、rulego v0.33.0 `endpoint/rest/rest.go`、`api/types/endpoint/options.go:239`、`impl/endpoint.go:965`。
- 2026-09-20 分析并决策暂不实施；2026-11-04 由 note 提升为 knowledge。
- 关联：openspec change `add-opentelemetry-tracing`（design.md 将 HTTP/MCP 入口埋点列为 Non-Goal）。
