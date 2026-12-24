---
title: rb_trace 链路分析
type: note
topic: rb-trace-analysis
date: 2026-11-23
updated: 2026-12-24
repo: workspace
related_repos: [rbEdgeServer, rbruleserver, rblogserver, rb_log_go]
summary: 字段语义、正常形态、慢链定位流程与代码锚点（rblogserver v1.2.10 口径）
template: note-v1
---

# rb_trace 链路分析

### 2026-11-23
- 初版：整理 rb_trace 字段语义、正常形态与慢链定位流程。

### 2026-12-16
- 按 rblogserver v1.2.10 复核取数接口与代码锚点；工作区移除 `memory/` 层，转 tracking note。

### 2026-12-24
- 按 rblogserver `fcf19bf`（12-24）与 rbEdgeServer `3ff640d`（12-23）/暂存区 ACK 单飞改造复核：`name` 查询改精确匹配，写入校验 `trace_id`/`span_id` TrimSpace 后写回；`edge.message.publish` 已移除，改为 `edge.message.ingest`；控制命令链路 span 见下表（暂存区改动提交后以代码为准）。

## 现状

- 输入：rb_trace 链路数据（`GET /api/v1/rb-log-server/traces/slowest` 或 `GET /api/v1/rb-log-server/traces` 返回的 trace JSON；按日慢链用 `/traces/slowest/daily`）。输出：带数字证据的问题清单。
- 规则来自源码经验，可能过时——**代码是事实源，本文是经验规则**；发现冲突以代码为准，并在输出末尾给修正建议。
- 两种模式：
  - Mode A 纯数据分析：不能访问源码（外部 AI / 纯粘贴），输出首行标注「纯数据分析模式（未经源码校验）」。
  - Mode B 源码校验：能访问工作区时启用，先数据后代码，只读定向。
- 触发：用户贴 trace JSON / 提到慢链、链路追踪、分析 trace、解释链路；或出现 `traceId / spanId / parentSpanId / costNs / totalCost`、特征 span 名 `rulechain.execute / rulechain.node / ruledata.consume / rulego.send ruleserver / emqx.exhook*`。

## 关键事实

### 字段语义

- trace 级：`traceId` / `totalCost`（毫秒，= max(end) − min(start) 的墙钟包络）/ `startTimeMs` / `endTimeMs` / `spans[]`（按 startTimeUnixNano 升序）。
- span 级：`spanId` / `parentSpanId`（空串 = 根）/ `name` / `status`（int32：0=PROCESSING 1=COMPLETED 2=FAILED 3=TIMEOUT；JSON 输出数字，成败以 `errorCode` 判定，空=成功）/ `startTimeUnixNano` / `endTimeUnixNano`（字符串纳秒，**源进程本地时钟**，在 span Start()/End() 时打点）/ `costNs`（= end − start）/ `resourceId`（device.id）/ `errorCode`。
- 换算：统一 ms，保留 1~2 位小数；跨服务比较存在 ±ms 级时钟偏差。

### 取数

| 用途 | 接口 |
|---|---|
| 慢链列表 | `GET /api/v1/rb-log-server/traces/slowest?window_days=&limit=`（缺省 1 天/10 条，上限 30 天/100 条；v1.2.8 起） |
| 按日慢链 | `GET /api/v1/rb-log-server/traces/slowest/daily?date=&limit=`（`date=YYYY-MM-DD`，Asia/Shanghai，缺省今天；`limit` 缺省 10/上限 100） |
| 单链详情 | `GET /api/v1/rb-log-server/traces?trace_id=`（忽略时间过滤） |
| 配套日志证据 | `GET /api/v1/rb-log-server/log-events?trace_id=`（logevent） |

### 服务归属（数据无 service 字段，按 name 判断）

| name 模式 | 归属 | 说明 |
|---|---|---|
| emqx.exhook.v2.HookProvider / OnMessagePublish | rbEdgeServer | trace 根（EMQX exhook gRPC 回调，server span） |
| edge.message.ingest | rbEdgeServer | OnMessagePublish 入口 span，继承/注入 traceparent 后入队（原 `edge.message.publish` 已移除） |
| rulego.send ruleserver | rbEdgeServer | 异步 worker job：向 rbruleserver 发送设备数据 |
| rulechain.DeviceService / SendDeviceData | 两条同名 | resourceId 空 = edge 的 gRPC client span；resourceId 非空 = rbruleserver 的 server span（client 的子节点） |
| rulechain.execute `<chainId>` | rbruleserver | 一条规则链执行；同一设备数据可并行多条链 |
| rulechain.node `<nodeId>` | rbruleserver | 链内节点执行，父子 = 执行路径 |
| mqtt.publish `<topic>`（如 v1/rbruleserver/data） | rbruleserver | 下行控制指令发布（producer），traceparent 注入点 |
| ruledata.consume | rbEdgeServer | 下行消费（MQTT 订阅端），经报文 traceparent 续链 |
| mqtt.publish return | rbEdgeServer | 下行回执发布（producer，span 名固定） |
| command.build / command.publish.wait / command.reply.wait | rbEdgeServer | 控制命令 HTTP 入口子 span（`api/command.go`） |
| command.scheduling | rbEdgeServer | 命令调度/排队（`visualdevice/dispatcher.go` / `command_trace.go`） |
| mqtt.publish.attempt | rbEdgeServer | 控制命令单次发布尝试（`command_trace.go`） |
| command.ack / command.ack.failed | rbEdgeServer | 控制命令回执及失败标错（`device_response.go` / `command_trace.go`） |

> 2026-12-24 复核口径：控制命令链路 span 含工作区暂存区 ACK 单飞改造（未提交）；旧 `command_ack_tracker` 的 `command.ack.timeout` / `command.retry` 随该改造移除，提交后以代码为准。

### 判定原则

- `span.cost` 只是「该 span Start 到 End 的钟表段」，≠ 业务处理耗时。
- 时间构成 = 真实工作 + 未埋点等待 + 故意等待（间隔 sleep）+ 排队/传递等待 + 阻塞（锁 / IO / 日志 / 网络）。
- `totalCost` 是包络（含所有等待）。判断「谁慢」回到：**是否存在一个主体从 min(start) 等到 max(end)**；没有主体在等 ≠ 用户感知耗时。
- 证据等级：① 数据可直接证明；② 数据支持的推测（标注「需验证」）；③ 未知（明说不知道，禁止硬编原因）。

### 已知阻塞模式（候选方向，需验证，不得直接定案）

- rbEdgeServer：rblog 日志包锁缺陷 + 设备写锁级联（writeVisualdevice 持锁调 log）→ 设备缓存扫描 RLock 卡住 → `rulego.send` / `ruledata.consume` 出现秒级「无子 span」等待。验证：边端 app.log 时间窗、goroutine 快照。
- 设备间隔 sleep（规则链 ExecuteInteval > 0）：`ruledata.consume` 尾部 gap；多设备时出现多个 `mqtt.publish return`。验证：链配置。
- 队列语义（JobCacheQueue 缓冲 50 + worker 50）：生产者背压（队列满）体现在根 span 时长；消费者饱和（worker 全忙）体现在 job.start 延迟。

## 分析流程

1. 用 spanId / parentSpanId 重建树；父 id 不存在 → 标记「孤儿 span」。
2. 输出时间线表：相对起点(ms) | 时长(ms) | 名称 | resourceId | 备注（根 / 叶子 / 有无子 span）。
3. 逐 span 估算 self-time ≈ cost − 直接子 span 时间并集；self 大且无子 span → 标记「未埋点等待 / 阻塞嫌疑」。
4. 列出所有 ≥50ms 的 gap（父 end → 子 start、相邻动作之间），每个都要给出解释或标注「无法从 trace 解释」。
5. 异常扫描：单 span 占 totalCost >50%；秒级 span；status ∈ {2,3}（FAILED/TIMEOUT）或 errorCode 非空；status=0（PROCESSING）记为未收口；无根 / 无法确认链尾；时间倒挂（负 gap）；同名歧义对。
6. 每个嫌疑给出：现象（数字）→ 影响（哪个环节、谁在等）→ 原因候选（区分「可证 / 需验证」）→ 验证方法（边端 app.log、rb_log_event、链配置 ExecuteInteval、goroutine 快照等）。
7. 证据不足时明确列出「还需要什么」，禁止硬编原因。

输出格式：

1. 结论块（≤5 行）：最慢的 1~2 个环节 + 性质（工作 / 等待 / 阻塞）+ 建议动作；首行标注分析模式。
2. 时间线表。
3. 问题清单（按严重度，每条带 spanId 与数字证据）。
4. 「易误读但正常」清单（无则写「无」）。
5. 修正建议（仅 Mode B 发现冲突时出现）。
6. 末行可选 JSON 摘要：`{"traceId":"…","totalMs":0,"suspect":"name@spanId","kind":"gap|blocked-work|error|normal","need":"…"}`。

多条 trace：逐条分析后给共性汇总（高频嫌疑名、共性 gap 形态、需要批量验证的假设）。

## 决策台账

### D1 流程以代码为事实源（2026-11-23，采纳）

- 背景：本文由 `rb-trace-analysis` skill 转为记忆文档，需保留「规则 vs 源码」的优先级。
- 选择：数据与本文冲突时以代码为准继续分析，输出末尾列冲突点 / 代码证据 / 建议改法。
- 被否：以文档为准（会把过时经验当契约）。
- 失效条件：分析流程被工具自动化、不再需要人工判读。

## 边界与坑

### 固有语义（以下形态正常，不得报为问题）

1. 异步队列：父 span 先 End、子 span 后 Start（如 `edge.message.ingest` → `rulego.send ruleserver`，gap 常为亚毫秒~几毫秒）。
2. 根 span 很短（如 0.2ms）：入队前即结束，整条链可远长于根。
3. `rulechain.execute` 可并行多条；`rulechain.node` 的父子由引擎上下文决定，可能晚于兄弟节点结束。
4. SendDeviceData 同名两条是 client→server 一对，不是重复数据。
5. 同一 trace 可出现两个设备身份（上报设备 → 控制目标设备），正常。
6. 大 span 无子 span、且实际动作集中在末尾（如 `ruledata.consume` 内发布在最后几毫秒）是「未埋点等待」的特征形态。

### Mode B 规则

- 代码路径解析：工作区根按 `~/platform/` → WSL `/mnt/d/platform/` 顺序探测，取首个存在的；仓库路径 = `<工作区根>/<仓库名>/`。
- 读代码触发：需要归因（大 cost 无子 span / 无法解释的 gap）；数据与固有语义矛盾；出现未收录的 span 名或形态；用户要求深挖根因。
- 只读、定向：按锚点表读，不通读全仓；引用给「文件:符号」；不修改任何代码与文档。
- 时钟：span 时间是源进程本地时钟，跨服务比较有 ±ms 偏差，秒级结论不受影响。

## 未决问题

| # | 待验证 | 倾向 | 影响 |
|---|---|---|---|
| U1 | 三种「已知阻塞模式」的定量占比（日志锁 / 间隔 sleep / 队列背压） | 用边端 app.log + goroutine 快照逐类取证 | 决定优先修哪类 |
| U2 | `rulechain.node` 5ms 阈值过滤后，trace 里还剩多少未埋点等待 | 对照落库前后 span 数 | 影响慢链归因完整性 |
| U3 | 新 span 名（未收录）的归属判定 | 查到代码后补入「服务归属」表 | 避免误判服务 |

## 验证与来源

- 原 skill：`~/.config/opencode/skills/rb-trace-analysis/SKILL.md`（2026-11-23 转为本文，skill 已移出）。
- 2026-12-16 按 rblogserver `v1.2.10`（CHANGELOG 1.2.6–1.2.10）复核：接口路径、status 数字编码、慢链参数与按日慢链接口已同步。
- 2026-12-24 按 rblogserver `fcf19bf` 与 rbEdgeServer `3ff640d`/暂存区 ACK 单飞改造复核：`name` 精确匹配、trace/span id TrimSpace、入口 span 更名 `edge.message.ingest` 并补控制命令链路 span。
- 代码锚点（符号为准，行号可能漂移）：

| 主题 | 位置 |
|---|---|
| edge 根 span / 消息锚点 / 入队 | rbEdgeServer `exhook/exhook.go`（OnMessagePublish）、`exhook/trace.go`（stampForwardTrace） |
| 控制命令链路 span | rbEdgeServer `api/command.go`、`visualdevice/command_trace.go`、`visualdevice/device_response.go`、`visualdevice/dispatcher.go` |
| 上行 job | rbEdgeServer `worker/rulego_job.go`（RuleGoJob.Do） |
| 队列与 worker 池 | rbEdgeServer `worker/dispatcher.go`、`worker/worker.go` |
| 下行消费入口 | rbEdgeServer `localEmqxClient/localClient.go`（ruleDataMessageHandler） |
| 下行处理（缓存查询 / 间隔 sleep / 发布） | rbEdgeServer `localEmqxClient/rule_job.go`（Do / deviceActuator） |
| consume / 发布 span 与 traceparent 提取 | rbEdgeServer `localEmqxClient/tracing.go` |
| 设备缓存扫描 | rbEdgeServer `visualdevice/visualdevice.go`（GetVisualDevicesDto） |
| gRPC 埋点过滤器 | rbEdgeServer `tracing/tracer.go`（GrpcSpanFilter） |
| ruleserver server span / 多链派发 | rbruleserver `internal/service/device_data.go` |
| 链 span / 节点 span | rbruleserver `internal/tracing/entry.go`、`internal/tracing/aspect.go` |
| 下行发布与 traceparent 注入 | rbruleserver `internal/component/actuator_tracing.go`、`actuator.go` |
| 导出层静默过滤 | rbruleserver `internal/tracing/drop.go`（silentFilterExporter） |
| totalCost 口径 / 慢链组装 | rblogserver `internal/biz/trace.go`（ListSlowestTraces / assembleSlowestTraces） |
| 慢链 SQL | rblogserver `internal/data/trace.go`（SlowestTraceSummaries / ListByTraceIDs） |
| rblog 锁缺陷背景 | rb_log_go `http.go`（`z_rb/rb_log_go/http.go`，Log / startA） |

- 相关笔记：[rulego.send ruleserver 慢链取证](../tracking/rulego-send-ruleserver-慢链取证.md)（个案）、[日志与链路治理](../tracking/日志与链路治理.md)（治理方向）。
