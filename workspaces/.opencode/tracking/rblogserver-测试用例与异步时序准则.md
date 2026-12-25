---
title: rblogserver 测试用例与异步时序测试准则
type: note
topic: rblogserver-test-async
date: 2026-12-25
updated: 2026-12-25
repo: rblogserver
summary: rblogserver 现有测试用例挑刺，以及对 tdd 4.1 异步/时序规则赞同与保留意见，作为后续调整测试用例的依据
template: note-v1
tags: [test, tdd, async]
---

# rblogserver 测试用例与异步时序测试准则

> 背景：评估 rblogserver 现有测试用例（重点异步/时序），并对照 tdd skill 新增 4.1 节决定后续调整方向。
> 结论：赞同 4.1 的底线，但不赞同把它执行成所有异步测试都要搭复杂同步装置；测试难写先看设计，能抽同步核心就抽、能注入时钟就注入，再用确定性同步点补测试。

## 现行事实

### 对 tdd 4.1 的赞同点

- 不稳定测试（flaky）禁止提交；`time.Sleep` 不能当同步手段。
- 时间只允许三类用途：poll-until 轮询间隔、超时保护 deadline、被测时间语义本身（且优先可控时钟/预置状态）。
- 同步优先级：测试可控事件 → 可观察真实状态 → 可控时钟/调度器 → 预置目标状态。
- 负向断言（“不应发生”）必须有因果证据（确定性状态/计数/阶段、哨兵事件或 gate），不能拿固定时间窗当唯一证据。
- 异步任务/timer/goroutine 用例结束前必须明确收尾；用 `-race -cpu 1 -count=20` 验证确定性；无法确定性同步则不写并注释原因。

### 不赞同 / 保留意见

1. **缺“先问要不要写这层测试”的前置闸门**：4.1 直接讲怎么同步，容易把 loop/ticker/backoff 全部拉到单元测试里用 channel、gate、hook 精密编排。应先把同步决策逻辑抽成纯函数/小函数直测（如 `executeBatch`、`claimOnce`），异步外壳只保留少量关键行为测试。
2. **同步点优先级把测试可控事件/hook 排第一，容易耦合实现细节**：hook/channel 很精确，但常需向生产代码加测试口子或等待内部第 N 次调用，与规则 10“断言契约、不锁实现细节”有张力。优先用契约可观察状态/可控时钟，内部 hook 作为最后手段。
3. **缺成本闸门**：如果为了确定性同步需要新增多个生产 hook、fake 调度器、复杂 channel 编排，测试复杂度明显超过被测行为本身，应停下来拆小被测单元、注入时钟/ticker/sleeper，或把场景留给集成测试，而不是继续堆测试机械。
4. **“无法确定性同步就不写”容易被当成合法弃测**：应先评估能否通过最小重构或下沉集成测试获得确定性；确实不写时记录原因与风险。
5. **验证命令不应全量滥用**：`-cpu 1 -race -count=20` 是有效的确定性检测手段，适合时序敏感用例与本次改动范围，不必每次全量测试都跑 20 遍。

### rblogserver 现有测试摸底

- 规模：生产 Go 代码约 7345 行，测试代码约 10769 行；25 个测试文件、118 个 `Test` 函数。
- 分层：biz/service 用同包 gomock；data 用真实 DB（openGauss + TXSQL 矩阵）/Redis 集成；server 测路由与中间件。整体断言具体、表驱动和错误分支覆盖较好。
- 好实践：`executeBatch` / `claimOnce` 等决策逻辑直接单测；`waitUntilB`、`TestConsumer_MetricsLoop_Lifecycle` 使用 poll-until + deadline；data 层保留真实 Redis 语义，未手写 PEL 状态机 fake。
- 当前验证：`go test ./internal/biz/ -run 'TestTaskRunner' -count=20 -cpu=1`（约 13s）与 consumer 相关子集 `-count=3 -cpu=1` 通过；目前未复现失败，下述为规则违规与潜在 flaky 风险。

### 问题索引（后续调整依据）

| 编号 | 严重度 | 位置 | 问题 |
|---|---|---|---|
| 1 | 高 | `internal/biz/consumer_test.go:249,620,657,795`；`internal/data/logevent_test.go:285-287,373-375`；`internal/data/trace_test.go:297-299` | 用 `time.Sleep` 当同步点：`1ns` 超时后还 `Sleep(10ms)`；其余多处固定 sleep 等 goroutine/退避/重试 |
| 2 | 高 | `internal/biz/task_runner_test.go:14-251` | 整组调度测试依赖真实时钟 + 固定观察窗：`55ms/300ms/30ms`、耗时 `[10,40]ms`；`WithoutRunImmediately` 用 30ms 窗口证明“没发生” |
| 3 | 高 | `internal/biz/consumer_test.go:818-939`（容差 `872-877,892-893,922`） | `recordLatency` 用 `+2ms/条`、`[900,902]`、正则 `150[012]` 容忍内部二次 `time.Now()`；注释已写“09-23 已定位，MEMORY 待办③”，属于把已知缺陷容差写进契约 |
| 4 | 中 | `internal/data/stream_client_test.go:491-557`（sleep 在 `534`） | 真实 Redis `min-idle` 用 `time.Sleep(minIdle+100ms)` 等时序；非 poll-until/预置状态 |
| 5 | 中 | `internal/biz/consumer_test.go:228-260,605-635` | 负向/生命周期断言未先证明被测循环确实运行过；mock 立即返回 nil 是热循环空转，并非“约 10 个空闲轮” |
| 6 | 中 | `internal/data/clog_schema_check_test.go:207,355,377` | 按数据库方言 `t.Skipf` 条件跳过，与规则 4“不允许 skip”冲突（矩阵会分别跑两后端，但单后端局部跑时绿色不完整） |
| 7 | 低 | `internal/biz/trace_test.go:957,991-1006`；`internal/data/schema_ensure_test.go:235-282` 等 | 依赖 `time.Now()` / 当日窗口 / 2s 容差，跨午夜或长时间调度暂停会边界脆弱 |
| 8 | 低 | `internal/biz/consumer.go:196-205` + `internal/biz/consumer_test.go:79-84,651` | 用包级可变 `minBackoff/maxBackoff` + `setGlobalBackoff` 注入测试参数，违反 `AGENTS.md` 3.2“禁止全局变量传状态” |

## 待办

| 编号 | 事项 | 范围 | 备注 |
|---|---|---|---|
| P1 | 消除 `1ns timeout + Sleep(10ms)` 等同步写法 | `data/logevent_test.go`、`data/trace_test.go` | 2026-12-25 已完成；改 `WithDeadline(past)`，无 sleep |
| P2 | consumer 测试 sleep 改显式同步点 | `biz/consumer_test.go` | 2026-12-25 已完成；channel/阻塞 mock 计数同步；顺带修正 StopInterrupts 的 30s 退避被 `defer fastBackoff()()` 立即覆盖为 5ms 的问题 |
| P3 | min-idle 等待改预置 idle 状态 | `data/stream_client_test.go` | 2026-12-25 已完成；`XCLAIM IDLE 600000 JUSTID` 预置 idle（不增 delivery_count），替代真实时钟等待/poll |
| P4 | TaskRunner 测试去真实时间窗 | `biz/task_runner_test.go`、`biz/task_runner.go` | 2026-12-25 已完成（第二档已确认）：注入未导出 `newTicker`/`withTimeout` 字段，测试改 fake ticker + channel 同步 + 预算值断言，无真实时间窗 |
| P5 | recordLatency 去时间容差 | `biz/consumer_test.go`、`biz/consumer.go` | 2026-12-25 已完成（第二档已确认）：`recordLatency` 增加 `nowMs` 显式参数，测试固定 now 精确断言，删除 `+2ms/条`、`[900,902]`、`150[012]` 容差 |
| P6 | 方言 skip 与时间边界项评估 | `data/clog_schema_check_test.go`、`biz/trace_test.go`、`biz/trace.go` | 2026-12-25 已完成（第二档已确认）：方言测试改 `TestCheckCLogSchema` 按 driver 分派无 `t.Skip`；`TraceUsecase` 注入未导出 `now` 字段，慢链窗口测试固定时钟并精确断言；其余 data 层 `time.Now` 多为数据构造，`schema_ensure_test.go` 跨午夜风险需 Data 级时钟注入，记录待办不扩改 |

## 历史记录

### 2026-12-25

- 只读摸底 rblogserver 测试用例（25 文件 / 118 Test；生产 7345 行 vs 测试 10769 行），定位异步/时序问题 8 项（见问题索引）。
- 对照 tdd 4.1 形成“赞同/保留意见”，决定后续先做纯测试层 P1–P3，再评估涉及源码接缝的 P4/P5。
- 当前基线：`go test ./internal/biz/ -run 'TestTaskRunner' -count=20 -cpu=1` 通过；consumer 子集 `-count=3 -cpu=1` 通过。
- 第一批 P1–P3 调整完成（仅测试文件）：
  - `data/logevent_test.go`、`data/trace_test.go`：`WithTimeout(1ns)+Sleep(10ms)` → `WithDeadline(past)`。
  - `biz/consumer_test.go`：4 个用例改 channel/阻塞 mock/计数同步；`StopInterruptsBackoffSleep` 恢复真实 30s 退避配置并修正 defer 覆盖问题。
  - `data/stream_client_test.go`：发现本机 Redis 墙钟会回拨，等待 min-idle 真实时钟会间歇失败；改用 `XCLAIM IDLE 600000 JUSTID` 预置目标状态。`-count=30` mysql、`-count=30` pgx 均通过。
  - 验证：`go test ./internal/biz/ -race -cpu 1 -count=1`、consumer 4 用例 `-race -cpu 1 -count=20`、data 目标用例双方言、`make lint` 全部通过。
- P4 调整完成：
  - `biz/task_runner.go`：新增未导出 `newTicker` / `withTimeout` 字段，`NewTaskRunner` 初始化标准库默认实现；`runLoop` 经字段调用（行为不变）。
  - `biz/task_runner_test.go`：全部改 fake ticker 手动推进 + channel 同步；`WithoutRunImmediately` 在 ticker 创建后、发 tick 前断言 `calls==0`；`WithTimeout`/`PerTickTimeout` 断言超时预算值而非真实耗时；无固定观察窗/sleep 同步。
  - 验证：`go test ./internal/biz/ -run '^TestTaskRunner' -race -cpu 1 -count=20`、`go test ./internal/biz/ -race -cpu 1 -count=1`、`make lint` 均通过。
- P5 调整完成：
  - `biz/consumer.go`：`recordLatency(nowMs int64, msgs, verdict)` 显式传入裁决时刻，`executeBatch` 传 `time.Now().UnixMilli()`；生产行为不变。
  - `biz/consumer_test.go`：3 个 `TestRecordLatency*` 固定 `const now int64 = 1_700_000_000_000`，精确断言聚合值（`100/0/400`、max `900`）与日志 `max_delay_ms=1500, over=2`，删除容差注释与 `regexp` 依赖。
  - 验证：`go test ./internal/biz/ -run '^TestRecordLatency' -race -cpu 1 -count=20`、`go test ./internal/biz/ -race -cpu 1 -count=1`、`make lint` 均通过。
- P6 调整完成：
  - `data/clog_schema_check_test.go`：删除 3 处 `t.Skipf`；单一入口 `TestCheckCLogSchema` 按 `TEST_DB_DRIVER` 分派 MySQL / openGauss 场景族，未知 driver `t.Fatalf`；pgx/mysql 双方言实测通过。
  - `biz/trace.go`：`TraceUsecase` 新增未导出 `now func() time.Time` 字段，`NewTraceUsecase` 默认 `time.Now`；`ListSlowestTraces`/`ListDailySlowestTraces` 改 `uc.now()`（生产行为不变）。
  - `biz/trace_test.go`：新增 `fixedSlowestNow()`；窗口/日查询测试固定 now 精确断言 `[startMs,endMs]`，删除恒真 `res.EndMs-capturedEnd` 断言。
  - 验证：`TestCheckCLogSchema` 双方言通过；`go test ./internal/biz/ -run '^TestTraceUsecase_List(SlowestTraces|DailySlowestTraces)' -race -cpu 1 -count=20`、全量 `biz -race -count=1`、`make lint` 通过；全仓已无 `t.Skip`，仅剩 poll-until 轮询间隔 `time.Sleep`。
