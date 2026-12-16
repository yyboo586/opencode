---
title: rulego.send ruleserver 慢链取证
type: note
topic: rulego-send-slow-chain
date: 2026-11-05
updated: 2026-11-24
repo: rbEdgeServer
related_repos: [rb_log_go, rblogserver]
summary: openat 定案；P1 已修；P0 暂缓（观察至 11-26），P2 留
template: note-v1
tags: [debug]
---

# rulego.send ruleserver 慢链取证

> 2026-11-05 立项。当前只做证据收集，不改生产行为；修复方案等证据闭环后另立任务。
> 关联治理文档：`tracking/日志与链路治理.md`（链路内容/查询契约）、`tracking/rb_log_go.md`（log 包 v1 双层缓存与已知背压缺陷）。
> 2026-11-05 转为时间线笔记（note-v1），未完成，保留在 tracking。

## 时间线

### 2026-11-05 08:57 — 背景与已有 trace 证据

#### 目标

##### 背景

- rblogserver 已是 1.2.7，`/query/log/trace/slowest` 读 `rb_trace_summary`。
- 10-27 的 30-47s 异常链已清理；当前 30 天 Top10 为 10-12/10-15/10-17 的 3.1-3.75s 链。
- edge 文件日志 `logger.log` 于 11-03 09:41 重建，10-27 文件日志已丢失；`docker logs` 11-03 才上线；c_log 仍保留 10-27 app log。
- 11-03 `logger_err` 里的 `RuleServer - grpc 连接不可用` 是升级/重启瞬态，与本次慢链无关。

##### 要回答的问题

`rulego.send ruleserver` 的 pre-RPC gap 占主导：

- 6109b2e0：`rulego.send` 3713ms，pre-RPC 3707ms；otelgrpc 客户端 span 6ms；ruleserver 服务端 span 仅 0.151ms；post 0。
- 6353f814 / c849a08d / b4e03ffe / 6a4975a7：3476 / 3306 / 3300 / 3295ms，模式相同。

需要确认：

1. pre-RPC 时间是否全部消耗在 `visualdevice.GetVisualDevicesDto`；
2. 如果是，持锁者是谁：log 包背压、endpoint gRPC、文件写，还是进程级暂停；
3. 这些慢链与 c_log 中的 app log 时序、10-27 磁盘/DB 事件是否相关；
4. 在修复前拿到可复现、可证伪的栈与 trace 证据。

##### 非目标

- 不在本任务内改生产行为或提交修复。
- 不给每条 app log 建 trace；不在 `LogInfo`/`sendLogData` 里按条埋点。
- 不在生产长期开 pprof；只在慢链出现时短抓。
- 不把“日志包背压”当成既定根因；先让 trace/pprof 说话。

#### 排查路径

##### 1. 已确认的 trace 证据（2026-11-05，只读）

| trace | 路径/设备 | 慢 span | 释放时刻（CST） | 备注 |
|---|---|---|---|---|
| 6109b2e0 | 上行 A557 | `rulego.send` 3713ms | 10-12 10:31:31.609 | 客户端 span 在 +3708.7ms 才出现 |
| 66920d15 | 下行 C144 | `ruledata.consume` 2871ms | 10-12 10:31:31.609 | 与上行同毫秒释放 |
| 1a425c08 | 下行 C144 | `ruledata.consume` 3519ms | 10-12 10:29:34.843 | c_log：10:29:31 收到，10:29:34 才 deviceActuator |
| 3e87239e | 下行 C144 | `ruledata.consume` 3312ms | 10-17 16:56:03.492 | c_log：16:56:00 收到，16:56:03 才 deviceActuator |
| 6353f814 | 上行 C144 | `rulego.send` 3476ms | 10-15 05:05:30.773 | c_log：05:05:27 心跳后到 30 才有 ping |
| c849a08d / b4e03ffe / 6a4975a7 | 上行 | `rulego.send` 3306/3300/3295ms | 10-17 16:56:03.492 / 10-15 05:05:30.772 | 同上 |

关键判断：

- 上行 `rulego.send` 与下行 `ruledata.consume` 在同一毫秒级释放；两条路径唯一共用的代码是 `visualdevice.GetVisualDevicesDto`（`worker/rulego_job.go:50`、`localEmqxClient/rule_job.go:187`）。
- `GetVisualDevicesDto` 遍历**全部**设备并对每个设备 `RLock`，命中目标也不提前退出（`visualdevice/visualdevice.go:396-410`）。因此任意一个设备的写锁都可能阻塞所有 lookup，形成跨设备、跨路径的队头阻塞。
- `rulechain.DeviceService/SendDeviceData` 的 6ms 是 otelgrpc 客户端 span；其子 span 才是 ruleserver 服务端，只有 0.151ms；slow 不在 gRPC。

##### 2. 代码链与候选持锁者

| 路径 | 代码位置 | 说明 |
|---|---|---|
| 上游 lookup | `worker/rulego_job.go:44-50` | `rulego.send` span 后立即 `GetVisualDevicesDto` |
| 下游 lookup | `localEmqxClient/rule_job.go:99,187` | `marginGateway` 内 `GetVisualDevicesDto` |
| 锁扫描 | `visualdevice/visualdevice.go:396-410` | Range 全部设备 + 每设备 RLock，无提前退出 |
| 设备更新 | `visualdevice/visualdevice.go:97-119` | 持锁做 `SetLastData` + `json.Marshal` + `writeVisualdevice` 文件写 |
| SSE/endpoint | `visualdevice/visualdevice.go:164-188` | 持锁做 `GetChangeProperties` + `sse.Broadcast` + `utils.SendEventWithData` |
| endpoint 超时 | `endPointClient/sendMsg.go:33` | gRPC 调用 2s 超时；`SendDeviceStateChangeSSEEvent` 持锁期间同步调用 |
| 心跳日志 | `visualdevice/visualdevice.go:452-458` | `VisualdeviceHeart` 持锁调用 `log.LogInfo` |
| log 背压链 | `rb_log_go/http.go:110-118,240-253,258-285` | `startA` 持写锁阻塞在 `logDataChan`；`Log()` 等锁；3 个 sender 各 1.5s HTTP 超时 |
| log 本地文件 | `rb_log_go/logData.go:236-248` | `LogInfo` 先同步写 lumberjack，再 `Log()` 入队 |

候选假设（均未定论）：

- **A log 背压**：`/save/log` 慢 → `logDataChan` 满 → `startA` 持 `logLookRW` 阻塞 → `VisualdeviceHeart` 等 `Log()` 时仍持设备锁 → lookup 阻塞。已知 `tracking/rb_log_go.md` 记录过“背压穿透锁直通业务调用方”。
- **B endpoint 2s 持锁**：`SendDeviceStateChangeSSEEvent` 在设备锁内同步调 endpoint，超时 2s；同一设备上连续消息可叠加。
- **C 文件写/磁盘**：`UpdateVisualDeviceData` 在设备锁内 `writeVisualdevice`；10-27 磁盘满事件（`/mnt/d/platform/Deployment/.opencode/tracking/opengauss-disk-full-recovery.md`）与 30-47s 量级吻合。
- **D 进程级暂停**：GC/CPU/IO 停顿也会让所有 span 在同一时刻释放；需 lookup span 与 pprof 区分。

##### 3. c_log 核对（2026-11-05）

- c_log 仍保留 10-27 数据；`POST http://117.175.150.62:18008/query/log` 可用。
- 10-27 11:49:00–11:51:00：1808 行，`id` 升序与 `date` **0 处错位**；edge 日志有 17s 级空档。
- 10-12/10-15/10-17 慢链窗口：同样 0 处错位。
- **口径限制**：`c_log.date` 是 rblogserver 落库时 `time.Now().UTC().UnixMilli()`（`rblogserver/internal/data/greeter.go:164`），不是 edge 事件时间。id/date 错位只能证明接收端插入无乱序，不能证明 edge 侧上报延迟；要测上报延迟，需 c_log 接收时间 vs trace/事件时间，或给 `LogData` 加产生时间戳（v2 文件队列方案）。
- 实际 API 返回 `svrName=rbEndPointServer_go`、`rbDockerUpgrade_go`；原 SQL `svr_name_s IN ('edgeserver','rbEndPointServer')` 可能匹配不到 `_go` 后缀，建议 `SELECT DISTINCT svr_name_s` 或 `LIKE 'rbEndPointServer%'`。
- 10-12 10:31:30 c_log 有 2 条 `worker.errorHandler` 的 `写入storage失败`，与 10:31:31.6 trace 释放重叠；提示当时可能同时存在磁盘/DB 争用，需 pprof/计时区分。

### 2026-11-05 09:28 — 取证方案与决策

#### 验收标准

- [x] `visualdevice.get` 子 span 出现在 `rulego.send ruleserver` 下，能区分 lookup 与 gRPC 调用。
- [x] 下游 `ruledata.consume` 下也有同名 `visualdevice.get`，能验证两条路径是否被同一设备锁阻塞。
- [x] log 包仅在 `sendLogData` 超过 500ms 时输出 stderr 诊断，带 `log_server/dur_ms/cache/chan/err`；不引入逐条 trace。
- [x] 本地 baseline、log 背压、endpoint 持锁三条复现路径至少各跑一次，留存 pprof 与 trace。
- [ ] 生产若再次出现慢链，按授权短抓 `:6264/debug/pprof/goroutine?debug=2`，单次 ≤5 分钟。
- [x] 候选 diff 仅含 3 个生产文件 + 2 个测试文件；隔离 harness 改动（Nacos group/端口）单独列出，不混入。
- [x] 输出证据报告：lookup 耗时 vs pre-RPC gap、持锁栈、c_log 对照、根因结论与候选修复方向。
- [x] 生产代码零改动；所有试验在 `/tmp/opencode/diag` 副本内完成；本 tracking 文档按用户要求写入。

#### 决策台账

##### D1 先在本机 run-local 取证（2026-11-05，采纳）

依据：本地可跑 run-local 全栈，pprof 与 trace 都可控；现场只保留短抓 pprof，不部署诊断 build。
被否：

- 现场部署诊断 build（需要替换生产二进制，影响面大）。

失效条件：本地无法复现且现场也抓不到慢链。

##### D2 暂不加 visualdevice 写路径锁计时（2026-11-05，采纳）

依据：先靠 pprof 的 goroutine 栈定位持锁者，避免在生产代码里增加诊断分支。
被否：

- 在 `UpdateVisualDeviceData` / `SendDeviceStateChangeSSEEvent` / `VisualdeviceHeart` 内加 `wait_ms/hold_ms` 计时（后续若 pprof 不够再补）。

失效条件：pprof 抓不到、或需要量化每段持锁时长。

##### D3 下游 `marginGateway` 也加 `visualdevice.get` span（2026-11-05，采纳）

依据：`localEmqxClient/rule_job.go:187` 的 `marginGateway` 与 `worker/rulego_job.go:50` 共用同一个 lookup；下游 `ruledata.consume` 的慢也需要可归因。
被否：

- 只加 RuleGoJob 一处，保持最小改动（无法直接证明下游同源）。

失效条件：span 量或导出成本不可接受。

##### D4 log 包只加慢发送计时，不加 `Stats()`（2026-11-05，采纳）

依据：原目标需要 `cache/chan` 观测，但公开 `Stats()` 会扩大 log 包 API；慢发送行内用 `TryRLock` 读取 `logDataCache.Len()` 与 `len(logDataChan)` 即可。
被否：

- 暴露 `Stats()` 供外部轮询（API 面变大，且调用方容易在 `startA` 持锁时被阻塞）。
- 按条 trace（孤儿 span、无法关联 `rulego.send`、量太大）。

失效条件：需要持续监控而非一次性取证。

##### D5 允许现场短时 pprof（2026-11-05，采纳）

依据：本地复现只能证明机制，生产根因仍需现场栈；`:6264` 已由 `install_edge.sh:64` 映射到 `127.0.0.1:6264`，`rbEdgeServer.go:7` 已导入 `net/http/pprof`。
约束：只在慢链出现时抓，单次 ≤5 分钟，用完关闭；不常驻。

##### D6 慢 endpoint 用 run-local mock 副本加 `-delay`（2026-11-05，采纳）

依据：复用现有 `RbIotMessage` gRPC 契约，最小改动；不修改全局 `~/.config/opencode/skills/run-local`，复制到 `/tmp/opencode/diag/mock-endpoint` 后加延迟。
被否：

- 修改全局 run-local 资产（会污染其他会话）。
- 用 `tc netem` 延迟整个 loopback（会同时影响 DB/Nacos）。

失效条件：mock 副本无法复用 pb 生成物。

##### D7 慢 `/save/log` 用 18009 独立 mock + 手动播种 Nacos（2026-11-05，采纳）

依据：rblogserver 仍占 18008 收 span；`log-server` 单独指到 18009 慢 mock，可独立复现 log 背压。手动播种临时 `run.yaml`，不改仓库 `configs/run.yaml`。
被否：

- 临时改 tracked 配置再还原（容易误提交）。
- 停 rblogserver 让 `/save/log` 连接失败（是快速失败，不是 1.5s 超时，复现不出背压）。

失效条件：18009 被占用或 mock 无法并发处理。

##### D8 用 scratch copy 隔离，不使用 git worktree（2026-11-05，采纳）

依据：用户工作区不能被诊断改动影响；副本连 `.git` 都不碰，最干净。
做法：

- `/tmp/opencode/diag/rbEdgeServer`、`/tmp/opencode/diag/log` 从工作区 rsync，排除 `.git/bin/logs`。
- 副本内把 Nacos group 改为 `rbEdgeServer-diag` / `DEFAULT_GROUP_DIAG`，避免覆盖现有本地配置。
- 端口冲突时副本内改 `6265/9021/9093`。
- 最终只把候选文件 diff 回生产；harness 改动不产出。

被否：

- git worktree（会在用户 `.git/worktrees` 下加元数据，且缺失未跟踪的 vd/licenses/alerts 资产，需要再拷贝）。
- 直接改工作区（用户明确反对）。

##### D9 候选 diff 暂不应用（2026-11-05，采纳）

依据：用户要求先审 diff；工作区保持原样，候选改动只留在 `/tmp/opencode/diag`。
被否：

- 立即写回 `/mnt/d/platform`（未经 diff 审阅）。

失效条件：用户审阅后明确要求应用。

### 2026-11-05 09:34 — 隔离实施与本地复现

#### 本地复现（2026-11-05，已完成）

隔离环境：`/tmp/opencode/diag` 副本；Nacos `8849`（diag 实例，group `rbEdgeServer-diag` / `DEFAULT_GROUP_DIAG`）；EMQX `1883`；Jaeger `16686`；edge 端口 `9021/9093/6265`；fast/slow mock `18010/18009`；endpoint mock `9096`。

##### baseline（fast log + fast endpoint）

- 消息：`v1/gateway/dev001/data`。
- Jaeger：`visualdevice.get` 约 3µs，`rulego.send` 约 145µs。
- 说明：无锁竞争时 lookup 本身不是瓶颈。

##### endpoint 持锁复现（slow endpoint 2s）

- 配置：mock-endpoint 副本 `-delay 2s`；`vd/dev001` 增加 `[[moniter]]` 监控 `temperature`。
- 数据洪峰：10 条 dev001 data 消息；同时抓 pprof。
- Jaeger 最大 `visualdevice.get`：`1996.205ms`（trace `794ecc36efb0b21dec15ca44cc64275c`），同链 `rulego.send` `1996.291ms`；pre-RPC gap 与 lookup 基本相等。
- pprof（`evidence/pprof-endpoint-2..4.txt`）：
  - `RuleGoJob.Do` → `GetVisualDevicesDto` → `sync.(*RWMutex).RLock`（`visualdevice.go:399`）
  - 持锁者：`UpdateVisualDevice.Do` → `SendDeviceStateChangeSSEEvent`（`visualdevice.go:188`）→ `utils.SendEventWithData` → `endPointClient.SendMessage` → gRPC
- 结论：endpoint 在设备锁内同步调用 2s 超时，足以单独制造 ~2s lookup 阻塞；与当前 3.3-3.7s 慢链同一机制。

##### log 背压复现（slow /save/log 2s + 心跳洪峰）

- 配置：`log-server` 指到 18009 慢 mock（返回前 sleep 2s）；endpoint 恢复 fast；向 `v1/gateway/dev001/event` 发 200 条 `Heart:ping`。
- `[rblog] slow_send`：216 条，`dur_ms=1500`，`chan` 1-4，`cache=0`（`startA` 持锁把 cache 项弹出后阻塞在 channel send）。
- Jaeger 最大 `visualdevice.get`：`1502.801ms`（trace `adb8b7ac3a7646bd24357b0f7d038c4d`），同链 `rulego.send` `3002.982ms`（lookup 1.5s + 失败错误日志再等 1.5s）。
- pprof（`evidence/pprof-log-1..10.txt`）：
  - `UpdateVisualDevice.Do` → `VisualdeviceHeart`（`visualdevice.go:458`）持设备锁 → `log.LogInfo` → `log.Log` → `sync.RWMutex.Lock`（`rb_log_go/http.go:249`）
  - `RuleGoJob.Do` → `GetVisualDevicesDto` → `RLock`（`visualdevice.go:399`）
  - `startA` 停在 `logDataChan <- ...`（`rb_log_go/http.go:117`），`startB` 等 `logLookRW`
- 结论：log 背压可独立制造设备锁持有 + lookup 阻塞，是有效的叠加因素。

##### 代码与测试

- 副本候选实现：`worker/rulego_job.go`（lookup span）、`localEmqxClient/rule_job.go`（marginGateway ctx + lookup span）、`rb_log_go/http.go`（slow_send）。
- 测试：`worker/rulego_job_test.go`、`localEmqxClient/rule_job_test.go` 各加“持锁 300ms → lookup span ≥250ms”用例；`go test ./worker ./localEmqxClient -count=1` 通过。
- 候选 diff：`/tmp/opencode/diag/evidence/candidate.diff`（213 行，仅 3 个生产文件 + 2 个测试文件；harness 改动未混入）。
- 生产工作区未改动；副本为 `/tmp/opencode/diag`。

### 2026-11-05 09:59 — 结论、遗留与来源

#### 已有结论

- pre-RPC gap 不是 gRPC 调用；它发生在 otelgrpc 客户端 span 之前。
- 上行与下行慢链在同一时刻释放，最合理的共用点是 `GetVisualDevicesDto` 的全设备 `RLock` 扫描。
- c_log 没有 id/date 乱序；但 `date` 是服务端接收时间，不能据此判断 edge 上报延迟。
- 本地已证明：只要任意设备写锁被长时间持有，`GetVisualDevicesDto` 就会阻塞，且新 `visualdevice.get` span 能完整覆盖这段等待。

#### 尚未完成

- 生产慢链再次出现时短抓 pprof，确认现场持锁者（endpoint / 文件写 / log / 进程暂停）。
- 根因结论仍待生产证据；修复方案未实施。

#### 遗留 / 下一步

已完成：

1. 隔离副本 `/tmp/opencode/diag/{rbEdgeServer,log}`。
2. 两个 lookup span 单测 + 候选实现；`go test ./worker ./localEmqxClient` 通过。
3. 本地 baseline、endpoint 持锁、log 背压三条复现与 pprof/trace 证据。
4. 候选 diff：`/tmp/opencode/diag/evidence/candidate.diff`。

待办：

1. **生产 pprof**：慢链再次出现时，按 D5 短抓 `:6264`（副本为 `:6265`），单次 ≤5 分钟；重点看 `GetVisualDevicesDto` 的持锁者是 `SendDeviceStateChangeSSEEvent`、`writeVisualdevice`、`VisualdeviceHeart→Log` 还是 runtime 暂停。
2. **对照 c_log**：把生产 pprof 时间点与 c_log 的 edge 日志突发/空档对齐，判断是否伴随磁盘/DB 争用。
3. **修复方案**：证据闭环后另立任务，候选方向（仅记录，未拍板）：
   - `GetVisualDevicesDto` 建 device→entry 索引或按目标提前退出，避免全表 RLock。
   - `SendDeviceStateChangeSSEEvent` / `UpdateVisualDeviceData` 把 endpoint/文件写移出设备锁。
   - `log.startA` 改为“锁内摘取、锁外发送”，切断 `logLookRW` 背压向业务锁传播。
4. **候选 diff 评审**：用户已选择“先审 diff，暂不应用”；等审阅 `/tmp/opencode/diag/evidence/candidate.diff` 后再决定是否写回工作区。

#### 来源

##### Trace / 数据

- rblogserver slowest：`GET http://117.175.150.62:18008/api/v1/rb-log-server/traces/slowest?windowDays=30&limit=10`
- 单链详情：`GET http://117.175.150.62:18008/api/v1/rb-log-server/traces?traceId=<id>`
- c_log：`POST http://117.175.150.62:18008/query/log`（startDate/endDate/page/size）
- pre-RPC SQL：

```sql
SELECT p.trace_id, p.start_time_unix_nano AS parent_start,
       c.start_time_unix_nano AS child_start,
       div(c.start_time_unix_nano - p.start_time_unix_nano, 1000000) AS pre_rpc_ms,
       div(c.end_time_unix_nano - c.start_time_unix_nano, 1000000) AS server_ms,
       div(GREATEST(p.end_time_unix_nano - c.end_time_unix_nano, 0), 1000000) AS post_rpc_ms
FROM rb_trace p
JOIN rb_trace c ON c.trace_id = p.trace_id AND c.parent_span_id = p.span_id
WHERE p.name = 'rulego.send ruleserver'
  AND c.name = 'rulechain.DeviceService/SendDeviceData'
  AND p.timestamp >= 1791763200000 AND p.timestamp < 1792281600000
ORDER BY pre_rpc_ms DESC LIMIT 20;
```

##### 本地复现证据（2026-11-05）

- 候选 diff：`/tmp/opencode/diag/evidence/candidate.diff`
- endpoint 持锁 pprof：`/tmp/opencode/diag/evidence/pprof-endpoint-2..4.txt`
- endpoint 持锁 Jaeger：`/tmp/opencode/diag/evidence/jaeger-endpoint.json`（trace `794ecc36efb0b21dec15ca44cc64275c`）
- log 背压 pprof：`/tmp/opencode/diag/evidence/pprof-log-1..10.txt`
- log 背压 Jaeger：`/tmp/opencode/diag/evidence/jaeger-log.json`（trace `adb8b7ac3a7646bd24357b0f7d038c4d`）
- log 慢发送原始输出：`/tmp/opencode/diag/edge.log-slow.out`（`[rblog] slow_send` 216 条）
- 本地环境：Nacos diag `8849`、EMQX `1883`、Jaeger `16686`、edge `9021/9093/6265`、fast/slow mock `18010/18009`、endpoint mock `9096`

##### 代码

- `rbEdgeServer/worker/rulego_job.go:44-83`
- `rbEdgeServer/localEmqxClient/rule_job.go:97-187`
- `rbEdgeServer/visualdevice/visualdevice.go:97-119, 164-188, 396-410, 452-458`
- `rbEdgeServer/endPointClient/sendMsg.go:33`
- `rbEdgeServer/worker/updateVisualDevice.go:39-43`
- `rbEdgeServer/rulego/client/rule_server_client.go:188`
- `rb_log_go/http.go:39-45, 110-118, 240-253, 258-285`
- `rb_log_go/logData.go:216-248`
- `rblogserver/internal/data/greeter.go:164, 237`
- `Deployment/边缘服务器/1.7.0/sh/install_edge.sh:64`（`:6264` 映射）
- `rbEdgeServer/rbEdgeServer.go:7`（pprof 导入）

##### 文档 / 规范

- `tracking/日志与链路治理.md`
- `tracking/rb_log_go.md`
- `~/.config/opencode/skills/run-local/references/run-local-rbEdgeServer.md`
- `~/.config/opencode/skills/run-local/references/run-local-rblogserver.md`
- `archive/tracking/rblogserver/rb_trace巡检SQL手册-v1.2.1基线.md`
- `/mnt/d/platform/Deployment/.opencode/tracking/opengauss-disk-full-recovery.md`
- run-local skill：`assets/mock/{endpoint,http,device-sim}`、`scripts/{nacos,emqx,jaeger,mock}.sh`

### 2026-11-05 10:23 — 可视化

#### 可视化

- 图产物：`/mnt/d/platform/z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/rulego-send-slow-chain.html`
- 规格/README：同目录 `rulego-send-slow-chain.workflow.json`、`README.md`
- 说明：WSL snap Chromium 截图缺中文字体，中文显示为方块；用 Windows 浏览器打开正常。

### 2026-11-09 — 历史 trace 复盘、本地复现与现场诊断包

#### 历史 trace 复盘（零部署）

此前只用 traceId 单链下钻；本轮改用 `GET /api/v1/rb-log-server/traces?start_time=&end_time=` 拉“释放时刻 ±5.5s”的全部 span，7 次事件结果：

| 事件（CST） | 被阻塞 span | 涉及设备 | 停顿期间其它 span |
|---|---|---|---|
| 10-12 10:29:34.848 | 2 下行 + 2 上行（3519/3531/780/777ms） | — | ✅ hook 0.3-0.6ms |
| 10-12 10:31:31.614 | 8 条（3713→263ms） | 6 台 | ✅ 12 条 hook 0.6-0.9ms |
| 10-15 05:05:30.778 | 7 条（3476→2870ms） | 6 台 | ✅ 8 条 hook |
| 10-17 16:56:03.500 | 4 条（3312→1588ms） | 4 台 | ✅ 2 条 hook |
| 11-03 09:27:51.007 | 3 条（526/414/216ms） | 2 台 | ✅ 2 条 hook |
| 11-03 14:33:42.917 | 2 条（505/500ms） | 2 台 | 无旁证 |
| 11-08 09:59:22.613 | 2 条（277/272ms） | 1 台 | 无旁证 |

结论：

- 同一毫秒释放、上行/下行同时被堵，单次最多 6 台设备；被堵 span 100% 是 `rulego.send` 与 `ruledata.consume`。
- 停顿期间 EMQX hook 回调仍以 0.3-0.9ms 完成 → **排除进程级暂停**，指向设备锁内的慢操作。
- 10-12 10:31:30 c_log 有 2 条 `写入storage失败`，释放后日志突发；I/O/DB 争用同窗存在，但历史 span 无写路径，不能指认持锁者。
- 近 7 天仍有 250-526ms 同类事件（11-03/06/07/08），机制仍活跃，不必等 3s 事件。

#### 本地复现与诊断增强（E1+E2+E3）

- E1：`visualdevice.get` span（`worker/rulego_job.go`、`localEmqxClient/rule_job.go`）+ `[rblog] slow_send`（`rb_log_go/http.go`）。
- E2：`visualdevice/slowdiag.go`；lookup ≥200ms 抓全量 goroutine，限频 30s、保留 10 份。
- E3：lookup/file/sse/heart 四类慢路径 >100ms 输出 `[vd] slow_hold ...`，全部在释放锁后写 stderr。
- 本地 diag 环境：标准 Nacos 8848（group `rbEdgeServer-diag` / `DEFAULT_GROUP_DIAG`）、EMQX、endpoint mock 2s、slow log mock 18009。
- endpoint 2s：`path=sse device=dev001 total_ms=2000 endpoint_ms=2000`；9 条 lookup 等待 ~2s；dump 含 `SendDeviceStateChangeSSEEvent` 持锁栈。
- log 背压：`path=heart log_ms=1004/2998`；lookup 等待最高 4499ms；dump 含：

```text
rblog.Log (rb_log_go/http.go:241)          ← RWMutex.RLock 阻塞
rblog.LogInfo (rb_log_go/logData.go:248)
visualdevice.VisualdeviceHeart (visualdevice.go:504)
worker.(*UpdateVisualDevice).Do
```

- `[rblog] slow_send` 39 条，`dur_ms=1502`。
- Jaeger：30 条 trace 中 8 条含 `visualdevice.get`，父 span 为 `rulego.send ruleserver`。

#### 现场部署（v1.5.8）

- 构建：`bash build.sh`；arm64 26,411,160 B，sha256 `b5d3d194c2afd55f3847d4508e72de0529c9b43e753eba52fc29062830e9451b`。
- 热更新到 `192.168.0.77` 容器 `rbedge`；旧二进制备份 `/userdata/edge/rbEdgeServer.bak.20261109103049`。
- 验证：`http://127.0.0.1:9092/version` 返回 `{"version":"1.5.8"}`（6069 不是版本端口）；进程在；容器内 sha256 一致。
- 生产 E1：近 2 小时 132 条 `visualdevice.get`，父 span `rulego.send ruleserver`，正常 ~0.09ms。

#### 决策台账（2026-11-09）

##### D10 诊断包采用 E1+E2+E3 + 热更新（采纳）

依据：300-500ms 事件人工抢 pprof 不现实；victim 在 200ms 触发抓栈可拿到持锁者。
被否：

- 只上 E1，等现场 3s 事件再抓 pprof。
- 只做 E2，不做持锁耗时（抓栈漏掉时无兜底）。

失效条件：dump 抓不到、或抓栈开销影响业务。

##### D11 观察期改为 2-3 天数据（采纳）

依据：近 7 天已有 6 起 250-526ms 同类事件，2-3 天足够覆盖一次；到期无事件再评估。
被否：

- 固定 7 天 / 5 次事件（原口径，等待时间过长）。

失效条件：2-3 天无任何 ≥200ms 事件。

##### D12 本地代码处理（采纳）

- `rbEdgeServer`：本地分支 `diag/rulego-slow-chain`，本地 commit `f5242b9`，不 push。
- `log`：`slow_send` 已从工作区撤回，仅保留 `log-slowsend.patch`，避免混入用户进行中的 `package logger` 重构。
- 产物/证据：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/diag-1.5.8/`（README、patch、两份 dump）。

#### 尚未完成

- 现场 2-3 天数据：等 ≥200ms 慢链，收集 `[vd]` / `[rblog]` 行与 dump，对照 trace 定案持锁路径（endpoint / 文件写 / log / 其它）。
- 修复方案仍未实施；候选方向不变：
  - `GetVisualDevicesDto` 按名 `Load`，消除全表 `Range` 放大。
  - `SendDeviceStateChangeSSEEvent` / `UpdateVisualDeviceData` 把 IO 移出设备锁。
  - `log.startA` 锁内摘取、锁外发送。

#### 来源

- 归档：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/diag-1.5.8/`
- 本地分支：`rbEdgeServer` `diag/rulego-slow-chain` `f5242b9`
- 现场：`192.168.0.77` `rbedge`，旧二进制 `/userdata/edge/rbEdgeServer.bak.20261109103049`
- 历史 trace：`GET /api/v1/rb-log-server/traces?start_time=&end_time=`（时间窗全量 span）
- 生产 span：`GET /api/v1/rb-log-server/traces?name=visualdevice.get&start_time=&end_time=`

### 2026-11-10 — 现场 v1.5.8 数据：file 写路径定案，新增 positionMu 阻塞点

#### 输入

- 10 条慢链（24h 窗口 Top10）：A 11-10 11:28:44（4 条）、B 11-09 22:10:22（5 条）、C 11-10 11:26:38（1 条）。
- A 窗口 `[vd]`/`[rblog]` 行与 `slow-goroutine-20261110-112845.922.txt` 摘录。
- 原始数据：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261110/`。

#### 已确认

- 10/10 条慢链的 97.5%–99.9% 在 `visualdevice.get`（832.6–1743.3ms），`SendDeviceData` 仅 1.1–29.2ms。
- A 事件 7 台设备 `path=file`：`wait_ms=0`、`marshal_ms=0`、`write_ms` 736–2078ms；5 台在 45.919–45.922 的 3ms 内一起结束。
- 跨设备阻塞实证：
  - `31ac` 目标 A957E90003D9，实际等 A957D60003FE 1506ms；
  - `cc75` 目标 A557320003B6，实际等 A957D60003FE 1359ms；
  - `b8cb` 等 A957D60003FE 1740ms；`624e` ≈ A9575F000346 1629ms（dump `dur_ms=1629 devices=[A957D000035D]`）。
- 08:49（刷新窗口外）：`path=file device=A55721000344 total_ms=770 write_ms=770`，`path=lookup device=A55721000344 wait=761`；trace 目标是 C14482010373，被 A55721000344 挡住 → file 写路径不是刷新专属。
- 根因链：文件系统/磁盘 I/O 卡顿 → 数据路径 `writeVisualdevice` 在设备锁内耗时 0.7–2.1s → `GetVisualDevicesDto` 全表 `Range` + `RLock` → 所有设备 lookup 排队。

#### 补充：1d Top20 新事件（17:45 抓取）

- 08:49:50.659/.666（刷新窗口外）：上游 `rulego.send` 1.7/3.6ms；下游 `ruledata.consume` 774.6/774.7ms，`visualdevice.get` 765.2/765.1ms，`mqtt.publish return` 8.8/7.2ms。
- 11:33:19.293/.298/.304（刷新窗口内）：下游 `ruledata.consume` 485/481ms，`visualdevice.get` 482/469ms；`b4b459fc` 上游 `rulego.send` 483ms。
- 结论：下游 `marginGateway` 与上游 `RuleGoJob` 共用 `GetVisualDevicesDto`，两条路径都会被同一设备写锁堵住；08:49 事件在 24h 刷新窗口外，说明存储/文件写问题不是刷新专属。
- 08:49 `[vd]` 日志已确认：`path=file device=A55721000344 total_ms=770 write_ms=770`；`path=lookup device=A55721000344 wait=761`。dump 头（51.437693）与 file 行（51.437767）几乎同一瞬间，所以 dump 没抓到栈；holder 是 A55721000344，不是 trace 目标 C14482010373。

#### 新阻塞点：positionMu

A 事件 dump（11:28:45.922）显示：

- `goroutine 8 [syscall]`：`storage.SavePosition` 持 `positionMu` 写 13 字节 position，卡在 `syscall.write`；
- `goroutine 229 [syscall]`：Nacos cache `WriteConfigToFile` 的 3.9KB `openat` 同时卡住；
- goroutine 状态：2 个 syscall 均为文件操作，35 个 IO wait（网络），11 个 runnable，3 个 `sync.Mutex.Lock`、1 个 `sync.RWMutex.Lock`。

结论：不是单个文件/目录锁，是文件系统/磁盘级 I/O 卡顿；`storage.SavePosition` 是继 `visualdevice` 设备锁之后的第二个“持锁做文件 I/O”阻塞点，forward 路径也会排队。

#### 24h 刷新关联（推断）

- dump 中 `rblog.Start.func1 [select, 1817 minutes]` 反推进程启动约 11-09 10:31（与热更新备份 10:30:49 吻合）。
- 24h 循环在 11-10 10:31 触发；`updateDevcieVdtoFromRemote` 的 11:26–11:38 窗口与 11:26:39 / 11:27:19 / 11:28:45 / 11:33:19 / 11:38:13 的 dump 吻合。
- 刷新在 `updateVisualdevice` 持设备锁做 `UpdateTsl/GetMoniterProperties`，并在锁外批量 `writeVisualdevice`；数据路径与刷新写同一批 `vd` 文件，形成 CPU + 文件系统争用。
- 这是高置信度推断，不是 dump 直接证据；B 事件（11-09 22:10）、08:49 事件和 16:16/16:48 事件在刷新窗口外，说明存储/文件写本身已处于边缘状态，刷新只是放大器。
- **2026-11-19 更正（证伪）**：现场应用日志实际为 `11-10 10:30:57 ～ 10:32:07`，A 事件在 11:28:44、B 事件在 11-09 22:10；刷新不在这些事件窗口内，不能作为触发源。

#### 决策台账（2026-11-10）

##### D13 保留现场原始数据，继续现有采集（采纳）

- 保留 A/B/C trace、A 窗口日志、A dump 摘录到 `z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261110/`。
- 不新增现场脚本；继续运行 v1.5.8 诊断 build 的 E1/E2/E3，`[vd]`/`[rblog]` 走现有 `docker logs`，dump 按现有 10 份滚动。
- 被否：新增现场定时捕捉脚本（用户明确“不是写新脚本，是让现有采集继续跑”）。

##### D14 修复方向（候选，未实施）

- P0：`UpdateVisualDeviceData` 锁内只改内存 + Marshal，`writeVisualdevice` 移出设备锁；按设备保证写入顺序。
- P1：`GetVisualDevicesDto` 按名 `Load` / 提前退出，消除全表 `Range` 放大。
- P2：`storage.SavePosition` 不在 `positionMu` 内写文件；批量/定时/异步落盘。
- P3：降低 `vd` 写放大（debounce/批量/只写变更）；24h 刷新批量写限速、避开高峰。
- P4：查存储（`dmesg`、`iostat`、eMMC 健康、挂载选项），必要时分盘/换介质。
- 未拍板：P0/P1 先做还是等 storage 证据；修复需另立任务，不在本笔记直接改代码。

#### 待验证

- A dump 的 `writeVisualdevice` 栈被 `head` 截掉，需针对性 grep 确认是 `syscall.write`/`openat` 还是 `[runnable]`（CPU 调度）。
- 08:49 已确认 file 写路径（A55721000344 770ms）；触发源仍未知（数据突发/磁盘抖动），需结合 `dmesg` 或后续事件。
- 刷新 goroutine 是否在 11:28 窗口持有设备锁（dump 未直接抓到，可能处于 5s sleep）。
- 磁盘是否伴随 mmc/SD 超时、I/O 错误或写放大；需 `dmesg`/`iostat`。
- B 事件触发源（日志/dump 已丢，只能靠后续捕捉）。

#### 来源

- 原始数据：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261110/`
  - `traces.json`、`traces-1d-top20-20261110.json`、`docker-logs-20261110-1128.txt`、`docker-logs-20261110-0849.txt`、`dump-20261110-112845.922-excerpt.txt`、`dump-20261110-084951.437-excerpt.txt`、`README.md`
- 现场：`192.168.0.77` 容器 `rbedge`，v1.5.8 诊断 build。
- 代码：`rbEdgeServer/visualdevice/visualdevice.go`（`UpdateVisualDeviceData`、`GetVisualDevicesDto`、`writeVisualdevice`）、`rbEdgeServer/storage/storage.go`（`SavePosition`）、`rbEdgeServer/worker/updateVisualDevice.go`、`worker/rulego_job.go`。

#### 后续

> 2026-11-19 收口：观察期数据已闭环，见下一条目；其中“刷新窗口 11:26–11:38”推断被证伪。

### 2026-11-19 — 观察期收口：1.7.0 前后对比，openat 卡顿定案

#### 输入

- 现场 `192.168.0.77` 容器 `rbedge`：诊断 build 1.5.8 从 11-09 10:30 跑到 11-16 18:11；1.7.0 二进制 `Nov 16 18:11`，进程 18:22 重启。容器未重建（`StartedAt 11-03`）。
- 保留 10 份 `slow-goroutine-*.txt`，覆盖 11-14 16:48 ～ 11-15 16:45；更早 dump 已被 10 份滚动覆盖。
- `docker logs` 的 `[vd]`/`[rblog]` 已被轮转清空（`--since 11-09` 计数 0）；只保留 dump 与 trace。
- trace API 按天拉 `slowest/daily` + 按 10 分钟窗口拉 `rulego.send ruleserver`/`ruledata.consume` 做前后对比。

#### 事件表（11-09 ～ 11-15）

| 时间（CST） | 慢 span | 目标设备 | 现场证据 | 结论 |
|---|---|---|---|---|
| 11-09 22:10 | `rulego.send` 1704ms | C1444202038A | 日志/dump 已丢 | 机制同下，触发源不可得 |
| 11-10 08:49 | 下行 `ruledata.consume` 774.6/774.7ms；`visualdevice.get` 765.2/765.1ms | C14482010373 | `[vd] path=file device=A55721000344 total_ms=770 write_ms=770` | 刷新窗口外仍 file 写；holder 是另一台设备 |
| 11-10 11:28 | 上行 `rulego.send` 3713→1743ms，7 台 | 多设备 | `[vd] path=file write_ms 736–2078`；dump `SavePosition` `syscall.write` + Nacos `openat` | 单设备 file 写 + 全表 Range 放大；5 台在 3ms 内一起释放 |
| 11-11 | `rulego.send` 446.1/434.4ms | A9577B0003A6 | trace | 同类 |
| 11-12 | `rulego.send` 1049.3ms | A9575F000346 | trace | 同类 |
| 11-13 | 下行 `ruledata.consume` 1086.2/1084.0ms；`visualdevice.get` 1078.5ms | C14482010373 | trace | 同类 |
| 11-14 16:48 | `visualdevice.get` 351.9ms | C14482010373 | dump 344ms；SSE goroutine 是 `[runnable]` 等 `Lock` 的 waiter | 持锁者未抓到（事后快照） |
| 11-14 19:14 | 下行 `ruledata.consume` 736.0/738.0ms；`visualdevice.get` 725.8/734.3ms | C14482010373 | dump 724ms；无 `writeVisualdevice`/`VisualdeviceHeart`/`RWMutex.RLock` 栈 | 事后快照，持锁者已释放 |
| 11-14 21:00 | `visualdevice.get` 268.9/265.1ms | C14482010373 | dump 259ms | 同上 |
| 11-15 03:50 | `visualdevice.get` 358.1ms | A55721000343 | dump 350ms | 同上 |
| 11-15 04:44 | `visualdevice.get` 232.5ms | A55721000343 | dump 218ms；**`[syscall] openat` 持锁栈** | 直接定案：文件 open 卡在设备写锁内 |
| 11-15 08:15 | `visualdevice.get` 454.9ms | C144420203BE | dump 293ms | 事后快照 |
| 11-15 13:08 | `visualdevice.get` 211.5ms | C144180203AA | dump 203ms | 事后快照 |
| 11-15 14:08 | `visualdevice.get` 365.5ms | C14482010373 | dump 357ms；SSE 在锁前 `json.Unmarshal` | 不能证明 SSE 持锁 |
| 11-15 14:11 | `visualdevice.get` 303.8/289.1ms | A55721000344 | dump 294ms | 事后快照 |
| 11-15 16:45 | `visualdevice.get` 234.0ms | C14482010373 | dump 230ms；同一 dump 内 Nacos `WriteConfigToFile` 卡 `openat(0x80241)` | 文件系统级卡顿旁证 |

#### 直接证据

- **04:44 持锁栈**：`goroutine 1058485662 [syscall]` → `syscall.openat(..., 0x80242)` → `os.OpenFile` → `writeVisualdevice`（`visualdevice.go:900`）→ `UpdateVisualDeviceData`（`visualdevice.go:123`）。`0x80242` = `O_RDWR|O_CREAT|O_TRUNC|O_CLOEXEC`，与代码完全一致；不是 `[runnable]`/GC/CPU 调度。
- **Nacos 旁证**：11-15 16:45 dump 里 `os.WriteFile` → `openat(0x80241)` 同时卡住；说明不是 `vd` 单文件/单目录锁。
- **positionMu 旁证**：11-10 A dump 里 `storage.SavePosition` 在 `positionMu` 内 `syscall.write` 卡住；position 文件是宿主 `last-read-position.txt`（bind mount）。
- **eMMC**：`/sys/block/mmcblk0/device`：`name=SLD128`、`life_time=0x07 0x00`（约 60–70% 寿命已用）、`pre_eol_info=0x01`（正常）；`dmesg` 无 mmc/IO 错误；`/userdata` 41%、`/` 85%；抓取时 `vmstat` `wa=0`、`bi=0`、load 3.8/8 核。
- **vd 目录**：容器内 `/usr/local/edgeserver/vd`，64 个文件/199K，不在宿主 bind mount（走 overlayfs → `/userdata` ext4）。

#### 对旧结论的修正

1. **E2 dump 是事后快照**：`maybeDumpSlowLookup` 在 `GetVisualDevicesDto` 返回后的 `defer` 里执行（`slowdiag.go:30-35`）。9/10 份 dump 抓不到持锁者/受害者是**采样时机限制**，不能据此排除文件写路径；只有 04:44 因 `openat` 卡了 2s 才抓到。
2. **刷新窗口不成立**：应用日志实际是 `11-10 10:30:57 ～ 10:32:07`（1.5.8）；A 事件在 11:28:44，B 事件在 11-09 22:10（首次刷新之前）。所有保留 dump 都不在刷新窗口内，刷新不是这批慢链的触发源，只能算潜在放大器。
3. **SSE 两次出现均非持锁者**：11-14 16:48 的 `SendDeviceStateChangeSSEEvent` 是 `[runnable]` 等 `Lock` 的 waiter；11-15 14:08 的 SSE 在锁前 `json.Unmarshal`。不能据此认定 SSE/endpoint 是现场持锁者。

#### 10 份 dump 逐份判读（2026-11-19）

> dump 是 `GetVisualDevicesDto` 返回后的 post-mortem 快照（`slowdiag.go:32-35`）；除 04:44 外，持锁者通常已释放，表中“无 holder”是采样限制，不是排除结论。

| dump | 慢 span | dump 时刻的锁/IO 证据 | 判读 |
|---|---|---|---|
| 11-14 16:48 | 351.9ms | SSE `[runnable]` 等 `RWMutex.Lock`；`DeviceAlert` `[sync.Mutex.Lock]` 等锁；无 holder；5 条 `storage` IO wait | 锁竞争存在；holder 已释放 |
| 11-14 19:14 | 734.3/725.8ms | 无锁等待；2 条 `storage.Write` IO wait；`rblog.startA` idle | 同上 |
| 11-14 21:00 | 268.9/265.1ms | 无锁等待；2 条 `storage.Write`；1 条 net write runnable | 同上 |
| 11-15 03:50 | 358.1ms | 无锁等待；2 条 `storage.Write` | 同上 |
| 11-15 04:44 | 232.5ms | **`writeVisualdevice` `[syscall] openat`**；`DeviceAlert` 等锁；4 条 `storage` IO wait | **直接定案** |
| 11-15 08:15 | 454.9ms | **Nacos `openat` `[syscall]`**；无 vd holder；2 条 `storage.Write` | 文件系统级卡顿；vd holder 已释放 |
| 11-15 13:08 | 211.5ms | 无锁等待；1 条 `storage.Write` | post-mortem |
| 11-15 14:08 | 365.5ms | SSE `[runnable]` 锁前 `json.Unmarshal`；`deviceActuator` `json.Marshal` runnable（不在锁内）；2 条 `storage.Write` | SSE 非持锁；CPU/JSON 活动 |
| 11-15 14:11 | 303.8/289.1ms | **Nacos `openat` `[runnable]`**；8 条 `storage` IO wait；RuleGo gRPC stream 创建 runnable | I/O + gRPC/CPU 混合 |
| 11-15 16:45 | 234.0ms | **Nacos `openat` `[syscall]`**；无 vd holder；2 条 `storage.Write` | 文件系统级卡顿 |

关键判读：

- **log 背压被排除**：10 份 dump 的 `rblog.startA` 全部停在 `http.go:107` 的 `sync.Cond.Wait`（缓存为空、空闲），没有一份停在 `logDataChan <-`。本批事件不是日志包背压。
- **直接 vd holder 只有 04:44**：`writeVisualdevice` 的 `openat` 仍在 syscall，说明 lookup 扫过它之后它还没释放；其余 9 份 holder 已释放，不能据“无 holder”排除文件写。
- **新增 P0 路径：`DeviceAlert`**：`alert.go:17` 持设备写锁，`DeviceAlertHandler` 在锁内回调 `forwardPhpJob.go`，回调里同步 `endPointClient.SendMessage`（2s 超时）。16:48/04:44 只抓到它是 waiter，但代码上它和 SSE 一样能把 endpoint 延迟带进设备锁。
- **SSE 现场表现均非持锁**：16:48 是 waiter，14:08 是锁前 `json.Unmarshal`；本批 dump 没有 SSE 持锁证据，但本地 2s 复现与代码路径仍成立。
- **Nacos `openat` 三次同窗**（08:15/14:11/16:45）：`os.WriteFile` 3.9KB 卡在 `openat`，与 vd 文件写同一文件系统；说明卡顿是文件系统级，不是 vd 单文件。
- **DB 写持续在飞**：每份 dump 有 2–8 条 `rbstorage.(*Executor).Exec` 处于 `[IO wait]`，payload 约 400–450B；openGauss 与 vd/Nacos/logs 共用 `/userdata` eMMC，是持续 I/O 负载来源。
- **04:44 holder 设备名未解析**：`writeVisualdevice` 参数是 12 字符设备名，lookup 目标是 A55721000343；holder 可能是另一台设备，符合 1.5.8 `Range` 跨设备放大。

#### 1.7.0 前后对比

- P1（`GetVisualDevicesDto` 按名 `Load`，消除全表 `Range`）落在 **v1.6.0 `e2d0d2a`（2026-11-14）**，随 **v1.7.0 `a732f55`（2026-11-16 17:55）** 部署；现场二进制 `Nov 16 18:11`，sha256 `7a6ded88...`。
- 10 分钟窗口采样（`rulego.send` max / `ruledata.consume` max）：

| 窗口 | 版本 | `rulego.send` | `ruledata.consume` |
|---|---|---|---|
| 11-14 19:10 | 1.5.8 | 12.6ms | 738.0ms（2 条 ≥200ms） |
| 11-15 04:40 | 1.5.8 | 235.4ms（1 条 ≥200ms） | 无 span |
| 11-17 10:00 | 1.7.0 | 15.6ms | 23.0ms |
| 11-18 10:00 | 1.7.0 | 23.2ms | 32.8ms |
| 11-19 10:00 | 1.7.0 | 15.3ms | 20.0ms |
| 11-19 17:00 | 1.7.0 | 14.9ms | 16.8ms |

- 11-17/18/19 的 `slowest/daily` top100 里 `rulego.send`/`ruledata.consume` ≥200ms 为 **0**（11-14/15 同期为 18–20 条）。
- 结论：P1 对“跨设备 Range 放大”有效；**同设备写锁（P0）仍未修**，v1.7.0 `UpdateVisualDeviceData` 依旧在 `vDevice.Lock` 内调 `writeVisualdevice`。

#### 待验证收口

| 项 | 结论 |
|---|---|
| `writeVisualdevice` 栈被截断 | ✅ 已确认 `[syscall] openat`，非 CPU/GC/runnable |
| 磁盘健康 | ⚠️ 无 `dmesg` mmc/IO 错误；eMMC 60–70% 寿命已用、pre-EOL 正常；`/` 85% 满；当前 `wa=0`；间歇性 I/O 卡顿，无硬错误 |
| 刷新 goroutine 持锁 | ❌ 证伪：所有 dump 无 refresh 栈；事件均在刷新窗口外 |
| B 事件触发源 | ❓ 不可得：日志/dump 已覆盖；机制与已确认链一致 |
| 08:49 触发源 | ⚠️ 部分：`[vd] path=file write_ms=770` 已确认；触发源（突发/磁盘抖动）未知 |

#### D14 更新

| 优先级 | 项 | 状态 |
|---|---|---|
| P0 | 设备锁内只做内存变更/短 CPU；`writeVisualdevice`、SSE endpoint、`DeviceAlert` 回调 endpoint、`VisualdeviceHeart` 日志全部移出锁；按设备保证写入顺序 | **仍建议做**；v1.7.0 未修；范围扩大到 SSE/Alert/heart |
| P1 | `GetVisualDevicesDto` 按名 `Load` / 提前退出 | ✅ 已完成（v1.6.0 / v1.7.0） |
| P2 | `storage.SavePosition` 不在 `positionMu` 内写文件，批量/异步落盘 | **仍建议做**；11-10 A dump 已见 `syscall.write` |
| P3 | 降 `vd` 写放大（debounce/批量/只写变更）；24h 刷新批量写限速 | 可选；`vd` 仅 64 文件/199K |
| P4 | eMMC 健康与 I/O 监控；`iostat` 未安装，可用 `/proc/diskstats` 替代 | 建议保留巡检 |
| 新增 | `vd` 目录挂宿主卷（便于观测/持久化）；清理 `/`（85% 满） | 不解决卡顿根因 |

> P0 范围由“只移文件写”扩大为“移所有锁内 I/O”：`writeVisualdevice`（文件）、SSE `utils.SendEventWithData`（endpoint）、`DeviceAlert` 回调 `endPointClient.SendMessage`（endpoint）、`VisualdeviceHeart` 的 `LogInfo`（日志包）。`json.Marshal` 是 CPU，可留在锁内，但不要在锁内做全量深拷贝/大对象序列化。

#### P0 实施要点（分析结论）

1. `UpdateVisualDeviceData`：锁内只更新内存状态 + `json.Marshal`；解锁后按设备顺序写 `vd` 文件。顺序保证用 per-device 单 writer（buffered channel）或 `seq` + 丢弃旧版本；不能简单 unlock 后直接写，否则并发消息会乱序。
2. `SendDeviceStateChangeSSEEvent`：锁内算 `GetChangeProperties` + Marshal；解锁后 `sse.Broadcast` + `utils.SendEventWithData`（endpoint）。
3. `DeviceAlert`：锁内跑 `DeviceAlertHandler` 收集 `[]*alert.AlertData`；解锁后逐个回调（endpoint + log）。
4. `VisualdeviceHeart`：锁内只改状态；解锁后 `LogInfo`。
5. 验收：`go test ./visualdevice ./worker ./localEmqxClient`；新增“慢 endpoint/慢文件时 lookup 不被阻塞”的回归用例；诊断 build 下 `visualdevice.get` 不再 >100ms。
6. 暂不做：把 `json.Marshal` 移出锁（CPU，且需要深拷贝）；先把 I/O 移出，观察 1.7.0 同设备事件是否还出现。

#### D15 暂不修 P0，继续观察 1.7.0（2026-11-19 采纳）

- 依据：11-17/18/19 采样无 ≥200ms 慢链；P1 已修；先确认同设备慢链是否复发，再决定 P0 投入。
- 观察窗口：2026-11-19 ～ 2026-11-26（7 天），11-22 做一次中期检查。
- 指标：
  - 每日 `slowest/daily?date=<date>&limit=100`：统计 `rulego.send ruleserver` / `ruledata.consume` ≥200ms 的条数与最大耗时。
  - 每日 10 分钟窗口（10:00、17:00）：`rulego.send`/`ruledata.consume` 的 n / max / p99 / ≥200ms。
  - 任一 ≥200ms：拉单链详情，算 `rulego.send` → `rulechain.DeviceService/SendDeviceData` 的 pre-RPC gap；gap 大说明 lookup/锁，gap 小说明 gRPC。
  - 同时抓现场：`:6264/debug/pprof/goroutine?debug=2`（1.7.0 仍 import pprof，单次 ≤5 分钟）、`docker logs --since 5m rbedge`、`dmesg -T | tail`、`vmstat 1 5`、`df -h`。
- 升级条件：
  - 7 天内 ≥2 次 ≥200ms，或任一次 ≥1s → 开 P0。
  - 同设备模式（目标设备自己的锁被持）→ P0；跨设备模式（P1 回归）→ 先查 `GetVisualDevicesDto` 是否按名 Load。
  - 7 天无 ≥200ms → 关闭观察，P0 作为已知风险保留。
- 约束：不改生产代码、不新增诊断 build；pprof 只在慢链出现时短抓。
- 工具：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261115/observe-1.7.0.py`（本地 WSL 运行，只读 trace API）。

#### 来源

- dump：`/userdata/local/edgeserver/logs/slow-goroutine-2026111*.txt`（10 份，11-14 16:48 ～ 11-15 16:45）；归档目录 `z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261115/`（10 份已复制并校验大小）
- trace JSON：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261115/traces-20261114-15.json`、`slowest-20261117-19.json`
- trace：`GET http://117.175.150.62:18008/api/v1/rb-log-server/traces`（`trace_id`、`name`、`start_time/end_time`、`slowest/daily`）
- 代码（v1.7.0）：`visualdevice/visualdevice.go` `UpdateVisualDeviceData`（95-130）、`GetVisualDevicesDto`（402-428）、`writeVisualdevice`（900）；`storage/storage.go` `SavePosition`（301-316）；`worker/updateVisualDevice.go:39-43`
- eMMC：`/sys/block/mmcblk0/device/{name,life_time,pre_eol_info}`；`/proc/diskstats`；`dmesg -T`
- 现场：`192.168.0.77` 容器 `rbedge`；1.7.0 二进制 11-16 18:11，进程 18:22 重启

### 2026-11-20 — 锁临界区图解：文件、endpoint、日志分别卡在哪

> 目的：把 P0 的“锁内 I/O”画清楚。四张图对应 data 落盘、心跳日志、告警回调、读者排队；代码位置按 v1.7.0。
> 图内用“设备锁”作为独立参与者，Lock 与 Unlock 之间的箭头就是临界区，避免依赖 `rect` 等渲染器支持不一致的语法。
> 2026-11-20 仓库整理：旧目录 `log` 已删除，日志包仓库为 `rb_log_go`；本笔记路径已按新目录更新。

#### 图 1：data 消息——文件 I/O 与 endpoint 各占一个临界区

```mermaid
sequenceDiagram
    participant W as worker 协程
    participant LK as 设备锁
    participant D as 设备对象
    participant FS as vd 文件
    participant EP as endpoint gRPC

    W->>LK: Lock
    Note over LK: 临界区 A 改内存并落盘
    W->>D: 改 Status 和 LastOnlineTime
    W->>D: SetLastData 改 LastDataMap
    W->>D: json.Marshal 整台设备
    W->>FS: OpenFile O_TRUNC
    W->>FS: Write 2-4KB
    W->>LK: Unlock

    W->>LK: Lock 第二次
    Note over LK: 临界区 B 发 SSE 和 endpoint
    W->>D: GetChangeProperties 读监控属性
    W->>EP: sse.Broadcast 入队
    W->>EP: SendEventWithData gRPC 超时 2s
    W->>LK: Unlock
```

- 临界区 A：`visualdevice.go:97-119`；`writeVisualdevice`（`visualdevice.go:896-905`）在锁内 `open` + `write`，正常亚毫秒，11-10 现场卡到 736-2078ms。
- 临界区 B：`SendDeviceStateChangeSSEEvent`（`visualdevice.go:164-188`）重新加锁；`sse.Broadcast` 只入队（`sse/sse.go:357-373`），慢的是同步 gRPC `SendEventWithData`（`utils/send_event.go:53`），超时 2s（`endPointClient/sendMsg.go:33`）。
- 只有 Tsl 正常的设备才落盘（`visualdevice.go:112-117`）；只有属性有变更才发 SSE 和 endpoint（`visualdevice.go:172`）。

#### 图 2：心跳消息——日志上报被关在设备锁里

```mermaid
sequenceDiagram
    participant W as worker 协程
    participant LK as 设备锁
    participant D as 设备对象
    participant L as logger.LogInfo
    participant F as logger.log
    participant Q as 日志队列

    W->>LK: Lock
    Note over LK: 持锁调用日志
    W->>D: 改 Status 和 LastOnlineTime
    W->>L: LogInfo 设备心跳
    L->>F: lumberjack 同步写一行
    L->>Q: Log 申请 logLookRW 并入队
    Note over Q: 队列满时 startA 持写锁卡在 chan 送
    Q-->>L: Log 返回被推迟
    L-->>W: LogInfo 返回被推迟
    W->>LK: Unlock
```

- `VisualdeviceHeart`（`visualdevice.go:500-511`）在锁内 `LogInfo`。
- `LogInfo` 先同步写 `logger.log`（`rb_log_go/logData.go:237`），再 `Log()` 入队（`rb_log_go/logData.go:248`）；`Log()` 要拿 `logLookRW`（`rb_log_go/http.go:240-253`），而 `startA` 持写锁阻塞在 `logDataChan <-`（`rb_log_go/http.go:110-118`，chan 缓冲 10），三个 sender 各 1.5s HTTP 超时（`rb_log_go/http.go:33-39`）。

#### 图 3：告警回调——endpoint 藏在回调里，仍在锁内

```mermaid
sequenceDiagram
    participant R as forwardPhpJob
    participant LK as 设备锁
    participant D as 设备对象
    participant EP as endpoint gRPC

    R->>D: DeviceAlert 传入回调
    D->>LK: Lock
    Note over LK: 回调在锁内执行
    D->>D: DeviceAlertHandler 匹配告警
    D->>R: 执行 callback
    R->>EP: SendMessage FORWARD_EVENT
    R->>R: LogInfo 报警成功
    D->>LK: Unlock
```

- `DeviceAlert`（`visualdevice/alert.go:17-19`）持锁调用 handler；handler 内执行 `forwardPhpJob` 传入的回调（`worker/forwardPhpJob.go:66-79`、`105-118`），回调同步 endpoint（2s）并写日志。

#### 图 4：读者视角——被挡在锁外的时间就是慢链

```mermaid
sequenceDiagram
    participant A as 持锁写者
    participant LK as 设备锁
    participant R1 as RuleGo lookup
    participant R2 as 同设备下一条消息

    A->>LK: Lock
    R1->>LK: RLock 等待
    R2->>LK: Lock 等待
    Note over LK: 锁内 IO 卡住 0.7-2.1s
    A->>LK: Unlock
    LK-->>R1: 获得 RLock
    LK-->>R2: 获得 Lock
```

- 1.5.8：`GetVisualDevicesDto` 全表 `Range` + 每台 `RLock`，R1 代表所有设备的读；
- 1.7.0：按名 `Load`（`visualdevice.go:402-428`），只剩同设备排队。

#### 汇总

| 路径 | 锁内 I/O | 正常 | 卡顿上界 | 代码 |
|---|---|---|---|---|
| data 更新 | 文件 open + write | <1ms | 736-2078ms | `writeVisualdevice` |
| data 变更通知 | endpoint gRPC | 约 ms | 2000ms | `SendDeviceStateChangeSSEEvent` |
| 心跳 | lumberjack 写文件 + 日志队列 | 约 µs | 1500ms 每条，叠加可达 3s | `VisualdeviceHeart` |
| 告警 | 回调内 endpoint gRPC | 约 ms | 2000ms | `DeviceAlert` |

判读要点：

- 锁持有时间 = 临界区内 I/O 时间之和；一条 data 消息连续加两次锁。
- 1.5.8 的读侧是全表 `Range`，一台设备卡住会挡住所有设备；1.7.0 改为按名 `Load`，只剩同设备排队。
- 修复方向：锁内只改内存并 marshal 快照，文件/endpoint/日志全部移到 `Unlock` 之后；锁外写文件要按设备保序。

#### 来源

- 代码（v1.7.0）：`visualdevice/visualdevice.go`、`visualdevice/alert.go`、`worker/forwardPhpJob.go`、`utils/send_event.go`、`endPointClient/sendMsg.go`、`sse/sse.go`、`rb_log_go/{http.go,logData.go}`
- 现场：11-10 A 事件 `[vd] path=file write_ms 736-2078`；11-15 04:44 dump `openat` 持锁栈

### 2026-11-20 — `rb_log_go v0.4.0` 修复落地

#### 变更

- commit `76f061d`：`startA` 的 `logDataChan <-` 移到 `logLookRW` 锁外；`Log()` 只负责 cache 入队/满丢弃。
- commit `76f061d`：HTTP 超时改为连接 300ms / 总 1s（原 1.5s）；`sendLogData` 按 2xx 判定成败，补 marshal/URL 错误处理、body drain、`req.URL` 重设。
- 新增 `stats.go`：每 60s 通过 `slog.TextHandler` 向 stdout 输出 `dropped/send_ok/send_fail/send_slow/cache/chan`，不写文件、不进上报队列。
- 远端手工测试移入 `manual` build tag，`go test ./...` 不再挂起一小时。
- release commit `3f84a76`，tag `v0.4.0`（annotated）。

#### 本地验证

- 挂起型 mock LogServer + 真实 `NewLogger`/`LogInfo`，10s、约 200 条/s：
  - v0.3.0：33 次调用，max 1.488s，>100ms 7 次；
  - v0.4.0：1754 次调用，max 1.218ms，>100ms 0 次；`-race` 无报告。
- log 包 goroutine 固定（startA/B/C/D/E、stats、supervisor 各 1），无逐条泄漏。
- `go test ./...` 1.6s；`go test -race ./...` 2.6s；`go vet`/`gofmt` 通过。

#### 状态

- `v0.4.0` 目前只在本地：未 push；`rbEdgeServer/go.mod` 仍引用 `v0.3.0`，edge 仍跑旧行为。
- 下一步：push master + tag → `rbEdgeServer` 升级 `go.mod` → 重建/部署 edge。
- 现场验证注意：edge 容器 `Tty=true` + `start.sh` 的 `nohup` 会把 stdout/stderr 写到 `/usr/local/edgeserver/nohup.out`，`docker logs rbedge` 看不到 `fmt.Printf` 和 `slog` 指标。
- 本修复只拆掉 log 背压这个放大器；11-14/15 现场 dump 的 `startA` 是空闲的，不是那批慢链的根因；设备锁 P0 与 1.7.0 观察期仍未收口。

### 2026-11-20 14:40 — 观察期 D+1/D+2：11-19、11-20 均无 ≥200ms

#### 口径

- 工具：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261115/observe-1.7.0.py`（只读 trace API）。
- `daily`：`slowest/daily?date=<date>&limit=100`，统计整条链内 `rulego.send ruleserver` / `ruledata.consume` 的 span；只覆盖当天最慢 100 条链，不是全量扫描。
- `window`：`10:00`、`17:00` 各 10 分钟，按 span name 拉全量后算 n / max / p99 / ≥200ms。
- 执行时刻：2026-11-20 14:27 CST。**11-20 的 17:00 窗口尚未发生**，`n=0` 是未来窗口，不是数据缺失。

#### 结果（CST）

| 日期 | 窗口 | `rulego.send` n / max / p99 / ≥200ms | `ruledata.consume` n / max / p99 / ≥200ms |
|---|---|---|---|
| 11-19 | 10:00+10m | 1244 / 15.3ms / 8.6ms / 0 | 117 / 20.0ms / 19.0ms / 0 |
| 11-19 | 17:00+10m | 1207 / 14.9ms / 8.7ms / 0 | 96 / 16.8ms / 16.8ms / 0 |
| 11-20 | 10:00+10m | 1222 / 16.1ms / 8.2ms / 0 | 109 / 24.1ms / 18.9ms / 0 |
| 11-20 | 17:00+10m | 未到（14:27 执行） | 未到 |

| 日期 | daily top100 内 ≥200ms | daily 最大 `rulego.send` | daily 最大 `ruledata.consume` | top100 门槛（链最大 span） |
|---|---|---|---|---|
| 11-19 | 0 / 0 | 139.5ms（trace `8a19ffb7`） | 160.6ms（trace `bbd988f7`） | top1 30032.1ms（`device-change`，见下）；top10 96.0ms |
| 11-20 | 0 / 0 | 73.4ms（trace `76c6d3b8`） | 87.2ms（trace `fe4f671a`） | top1 87.2ms；第 100 名 2.9ms |

#### 近阈值事件判读（<200ms，仅记录）

- 11-19 `8a19ffb7` `rulego.send` 139.5ms：子 span `rulechain.DeviceService/SendDeviceData` 仅 5.8ms，pre-RPC gap **133.6ms**（139.5-5.8），与 P0 同签名——时间花在 lookup/设备锁，不在 gRPC。发布设备 A55721000344；1.7.0 无 `visualdevice.get` span，无法从 trace 直接区分同设备/跨设备。
- 11-19 `bbd988f7` `ruledata.consume` 160.6ms：其中 `mqtt.publish return` 160.3ms，lookup 段仅约 0.2ms——慢在 publish 子路径，不是设备锁。
- 11-20 `fe4f671a` `ruledata.consume` 87.2ms：`mqtt.publish return` 86.7ms，同为 publish 子路径。
- 11-19 daily top1 30032.1ms 为 `device-change`（`resourceType=device`，`resourceId=883`，`status=2`，`errorCode=DEVICE_CHANGE_FAIL`），不在本任务两条目标 span 内；与本观察无关，未展开。

#### 现场存活核对

- 11-20 当天截至 14:29 仍有 span 入库：`rulego.send` total 71901（最新 14:29:09）、`ruledata.consume` total 4734（最新 14:29:07）→ 1.7.0 进程与 trace 上报正常。
- 无 ≥200ms 事件，按 D15 未触发 `:6264` pprof / 现场日志抓取。

#### 判定

- 11-19、11-20 均无 ≥200ms，也无 ≥1s；升级条件未满足。
- 连续窗口（11-17、11-18、11-19、11-20）均为 0；P1 的跨设备放大未回归。
- **不开 P0**；继续观察到 11-22 中期检查。P0（设备锁内 I/O）按 D14 保留为已知风险，139.5ms/133.6ms pre-RPC gap 说明机制仍在，只是幅度低于阈值。

#### 来源

- 观察命令：`python3 observe-1.7.0.py --date 2026-11-19`、`--date 2026-11-20`
- 补充统计：`/tmp/opencode/observe-extra-20261120.py`（daily 最大值/门槛，只读）
- 单链明细：`GET http://117.175.150.62:18008/api/v1/rb-log-server/traces?trace_id=<id>`
- trace ID：`8a19ffb7` / `bbd988f7` / `76c6d3b8` / `fe4f671a` / `f2ad79fa`

### 2026-11-20 15:41 — 暂缓 P0，保留观察

#### 观察数据

- 11-17～11-20 daily 均 0 条 ≥200ms；11-19 最大 `rulego.send` 139.5ms（pre-RPC gap 133.6ms），`ruledata.consume` 160.6ms（其中 `mqtt.publish return` 160.3ms）；11-20 截至 14:29 最大 73.4 / 87.2ms。
- 详细窗口、单链与存活核对见上一条「2026-11-20 14:40」。

#### P1 归属与边界

- `GetVisualDevicesDto` 按名 Load 由 shopman 在 v1.6.0 `e2d0d2a`（2026-11-14）随大提交带入，不是独立修复；CHANGELOG v1.6.0 第 4 条有对应说明。
- P1 只修读侧跨设备放大，不修写侧锁内 I/O；1.7.0 的 `UpdateVisualDeviceData` 仍在设备锁内 `json.Marshal` + `writeVisualdevice`。

#### 残余风险

1. **P0-A**：data 路径锁内写 vd。唯一现场 holder 直接证据：11-15 04:44 `writeVisualdevice` 的 `openat` 持锁栈；11-10 `write_ms 736–2078ms`。
2. **P0-B/C/D**：SSE endpoint、DeviceAlert 回调、Heart 的 `LogInfo` 在锁内，属潜在放大器；现场 dump 未抓到 holder，本地有复现/代码路径。
3. **P2**：`storage.SavePosition` 在 `positionMu` 内 `syscall.write`（11-10 dump），属 forward 链路，不影响 lookup。
4. **环境**：eMMC 寿命已用 60–70%、`/` 85% 满；Nacos 与 vd 的 `openat` 同窗，文件系统级卡顿是根因背景。
5. **观测缺口**：1.7.0 无 `visualdevice.get` span，11-19 139.5ms 的 holder 未知；dump 9/10 是 lookup 返回后的事后快照。

#### 决策

- **问题暂时搁置，不启动 P0。** 观察期继续到 11-22 中期检查、11-26 收口。
- 重新启动条件：7 天内出现 ≥2 次 ≥200ms，或任一次 ≥1s。
- 后续启动首选 **A1**：数据消息不再写 vd 文件（需先确认现场/外部无消费者）；若必须保留磁盘 lastdata，则走 **A2**：锁外 per-device seq + writer 保序写。
- 1.7.1 与 `rb_log_go v0.4.0` 一起验证；v0.4.0 当前只在本地打 tag，需先 push/tag。

#### 未定项

- vd 文件外部消费者：现场待查（`docker inspect` 挂载、进程 fd、宿主脚本）。
- 11-19 139.5ms 事件持锁者：未知，需 1.7.1 加回 `visualdevice.get` span 或事件时 pprof。
- `ruledata.consume` 的 `mqtt.publish return` 160ms 子路径：未深挖，目前 <200ms。
- 11-19 30s `device-change` 失败 span（设备 883）：与本慢链无关，单独 triage。

### 2026-11-23 11:54 — D+3/D+4 观察：11-21～11-23 无 ≥200ms（补做 11-22 中期检查）

#### 口径

- 工具：`z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/field-20261115/observe-1.7.0.py`（只读 trace API）。
- 11-21 / 11-22 跑 `10:00`、`17:00` 两个 10 分钟窗口；11-23 只跑 `10:00`（执行时刻 11:54，17:00 未到）。
- `daily`：`slowest/daily?date=<date>&limit=100`，只覆盖当天最慢 100 条链，不是全量扫描。
- D15 中期检查按计划应在 11-22 做，本次 11-23 补做。

#### 结果（CST）

| 日期 | 窗口 | `rulego.send` n / max / p99 / ≥200ms | `ruledata.consume` n / max / p99 / ≥200ms |
|---|---|---|---|
| 11-21 | 10:00+10m | 1200 / 11.1ms / 8.4ms / 0 | 102 / 17.0ms / 16.5ms / 0 |
| 11-21 | 17:00+10m | 1226 / 23.4ms / 8.4ms / 0 | 99 / 23.0ms / 23.0ms / 0 |
| 11-22 | 10:00+10m | 734 / 13.4ms / 9.1ms / 0 | 98 / 22.7ms / 22.7ms / 0 |
| 11-22 | 17:00+10m | 759 / 15.7ms / 9.3ms / 0 | 105 / 26.8ms / 19.0ms / 0 |
| 11-23 | 10:00+10m | 1227 / 18.4ms / 9.2ms / 0 | 103 / 13.3ms / 11.5ms / 0 |

| 日期 | daily top100 内 ≥200ms | daily 最大 `rulego.send` | daily 最大 `ruledata.consume` |
|---|---|---|---|
| 11-21 | 0 / 0 | 92.8ms（trace `e76977cf`） | 116.4ms（trace `10515eec`） |
| 11-22 | 0 / 0 | 68.4ms（trace `8fb997aa`） | 154.0ms（trace `e6e831f0`） |
| 11-23 | 0 / 0 | 23.6ms（trace `e3c0575d`） | 106.5ms（trace `f81307a3`） |

注：11-23 daily 为截至 11:54 的部分数据；11-22 窗口 span 量约平日 60%（734/759 vs ~1200），原因未查，只影响窗口样本量。

#### 近阈值判读（均 <200ms）

- 11-21 `e76977cf` `rulego.send` 92.8ms：子 span `SendDeviceData` 16.4ms，pre-RPC gap **76.4ms** → P0 lookup/设备锁签名。
- 11-22 `8fb997aa` `rulego.send` 68.4ms：子 span 3.1ms，pre-RPC gap **65.3ms** → 同上。
- 11-21 `10515eec` `ruledata.consume` 116.4ms：其中 `mqtt.publish return` 116.2ms → publish 子路径，不是设备锁。
- 11-22 `e6e831f0` `ruledata.consume` 154.0ms：其中 `mqtt.publish return` 152.5ms → 同上。
- 11-23 daily 最大 23.6 / 106.5ms 未展开。

#### 仓库 / 版本核对

- `rb_log_go v0.4.0`：origin 已有 tag `v0.4.0`；`rbEdgeServer` v1.7.1 `2b9a603`（11-21）已把 `go.mod` 升到 `v0.4.0`。
- 边缘 1.7.1 包已构建：`Deployment/.opencode/tracking/2026-11-21-边缘服务器1.7.1发版清单.md` 记录 edge `v1.7.1` + rblog `v1.2.10` 入包。
- 现场 `192.168.0.77` 是否升级到 1.7.1 未见记录 → 本批观察数据版本口径待确认；若仍是 1.7.0，则不含 `v0.4.0` log 修复。
- `rbEdgeServer` v1.8.0（`8260ac9`，11-23）`v1.7.1..v1.8.0` 只改 CHANGELOG / `rbEdgeServer.go` / `web/auth.go` / `api/command_test.go`，为控制 API JWT 鉴权，未动 `visualdevice`；P0 仍为锁内 `writeVisualdevice`，P2 仍为 `positionMu` 内写文件。

#### 判定

- 11-21～11-23 均无 ≥200ms、无 ≥1s；11-19～11-23 连续 5 天为 0。
- 升级条件（7 天内 ≥2 次 ≥200ms，或任一次 ≥1s）未触发；**不开 P0**。
- P0 机制仍在：两次 pre-RPC gap 65–76ms，幅度低于阈值；继续观察到 11-26 收口。
- 11-22 中期检查补做完成。

#### 来源

- 观察命令：`python3 observe-1.7.0.py --date 2026-11-21 --hours 10,17`、`--date 2026-11-22 --hours 10,17`、`--date 2026-11-23 --hours 10`
- 单链下钻：`GET /api/v1/rb-log-server/traces?trace_id=<id>`
- trace：`e76977cf1ce3760bf7d8d50dbf1b9c10` / `10515eec0e406753e0985997f897b20a` / `8fb997aa6208062819b23a7844f9e812` / `e6e831f09a3a43e0fa372865a93e0877` / `e3c0575d2b59b0fe10a172f36c343f7b` / `f81307a3858f8649be3683c45b16a747`
