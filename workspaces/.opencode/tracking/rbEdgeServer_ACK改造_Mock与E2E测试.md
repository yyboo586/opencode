---
title: rbEdgeServer ACK 改造：Mock 与 E2E 测试实录
type: note
topic: edge-ack-overwrite
date: 2026-12-23
updated: 2026-12-24
repo: rbEdgeServer
summary: 阶段一单飞 ACK 改造的 0.77 真实流量回放、故障注入（18/18）、补充修复回归、Trace E2E（26/26）及与 0.77（1.11.2）对比实录
template: note-v1
tags: [ack, mock, e2e, trace]
---

# rbEdgeServer ACK 改造：Mock 与 E2E 测试实录

> 背景：独立归集阶段一同设备单飞 ACK 改造的本地 Mock 回放、故障注入、补充修复单测回归、Trace E2E 与 0.77（1.11.2）对比实录；需求、决策台账（D1–D11）与边界总览见主需求文档 [rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md)。
> 结论：本地 Mock 18/18 PASS、Trace E2E 断言 26/26 PASS（原 18 例回归 18/18 PASS），补充修复（发布重试中 ACK 到达即中止 / F2 / F3 / F5 / F7）及 P0–P2 单测补齐均通过 `go test` / `-race` / `go vet`。
> 本文不记录 MQTT/云平台凭据、密码或密钥。

### 2026-12-23

#### 本地 Mock 测试（真实流量回放 + 故障注入）

> 上一轮：用 0.77 真实流量回放 + 本地故障注入（gateway-sim 模拟）验证阶段一 ACK 改造在正常与异常场景下的行为；与本次 E2E trace 测试分列。
> 环境：run-local 依赖（openGauss / Nacos / EMQX / mock endpoint+http）+ 隔离状态目录启动 `rbedgeserver-local`（1.11.3）+ 增强后的 `mock-gateway-sim`（gateway `CE18ADB08289`，devices `C14482010373`、`DEV-SIM-01..03`，`-ack-async`）。
> 结果：**18/18 PASS**；脚本 `/tmp/opencode/rbedge-e2e/e2e_rt_ex.py`，结果 `/tmp/opencode/rbedge-e2e2/result.log`（临时目录）。

##### 真实流量采集（0.77 只读）

- 方式：rblog `POST /query/log`（10 分钟窄窗、size≤100、串行分页）定窗口 + 用户现场执行只读 `docker logs -t rbedge` 导出 `发布 local mqtt...` 与 `转发消息成功 .../attributes/response`（容器 `rbedge`，宿主日志 `/userdata/local/edgeserver/logs/logger.log`）。
- 定稿流量：S1 `08:25–08:53`（周期双发/超时重试/回执错配）、S2 `09:16–09:30`（高频 `powerstate_2=1` + 三连发）、S3 `09:35–09:45:30`（独立二次样本）；静默对照 `08:00–08:20 / 09:00–09:10 / 09:58–10:06` 无控制命令。
- 真实规模：203 条唯一命令 / 208 次发布 / 230 条回执；198 条首次成功回执延迟 min 57.8ms / p50 228.8ms / p95 350.6ms / max 459.1ms；设备均为 `C14482010373`（属性 `powerstate_2/3`）。命令经规则链 → `platform.http` → edge `POST /api/command/property`（async）下发（0.77 trace 核实，`ruledata.consume`=0）；「`respChan 未找到`」是 API 路径不登记 respChan 的正常日志，不代表规则链旁路（2026-12-23 更正）。窗口时间为容器 UTC（本地 +8h）。
- 真实异常样本：5 组 ACK 覆盖（A 无回执/B 双回执，S1 3 组、S3 2 组；均 300ms 双发 + 延迟>300ms）、5 次 ACK 超时后旧 1.11.2 约 6.0s 同 id 重试成功、24 组重复回执（2–3 次）、3 组「回执与最后一次命令不一致」（`adfcb7c5`/`ef009292`/`09da36fb`）。24 组重复回执按时间特征拆分：14 组孤立命令（最近邻命令 1.7s–61s 外，其中 3 组两次仅隔 9–14ms）、5 组为 300ms 对的 B（A 已先回执）、5 组覆盖型；后经网关日志复核，孤立与 B 类多为网关自身重发（见需求文档「复核补充」），9–14ms 的 3 组暂定归因网关侧（疑似网关缺陷，未证实），见需求文档「复核补充」。
- 夹具与原始导出：`/tmp/opencode/rblog-077/traffic-fixtures.json`、`s1_docker.txt`、`s2_docker.txt`、`s3_docker.txt`（临时目录，未入库）。

##### 工具增强

- run-local `assets/mock/gateway-sim` 新增脚本化回执：`script`（按命令到达顺序消费步骤）、`ack_count`、`ack_gap_ms`；可组合 drop/多次回执/late/error，POST `/behavior` 重置游标；已补单测、README 并重编译 `assets/mock/bin/mock-gateway-sim`。

##### 用例与结果

| 编号 | 用例 | 结果 / 关键证据 |
|---|---|---|
| RT-01~03 | 真实双发 / 最大延迟 / 晚回执回放（S1/S2 样本，延迟 219/210ms、459ms、384ms） | 新代码严格单飞 `recvA→ackA→recvB→ackB`，overwritten=0，无 mismatch 日志 |
| RT-04 | 真实高频序列（S2 `powerstate_2=1` 取 15 条，500ms 压缩） | FIFO 按序完成，各 1 次 recv/ack，无超时 |
| RT-05 | 真实三连发多属性（`powerstate_3×2 + powerstate_2`） | FIFO 顺序与回执归属正确 |
| RT-06 | 真实重复 ACK 回放（2/3 次） | 仅收尾一次；多余记未匹配日志（r1=1，r2=2），后续命令正常 |
| RT-07 | 真实覆盖对重放（S1 `822f3512`/`0cb84129`） | A 5s 超时无重试（recv=1），B 5.4s 后下发且回执各 1 次，overwritten=0；口径说明：A 的 drop 是脚本把旧代码结果当模拟输入，验证的是「超时后不重试 + 队列提升」，不是覆盖对经单飞后被修复（真实单飞下 A 应拿到自己的回执） |
| RT-08 | 负向对照：绕过 edge 直发 | 复现 A ack=0 / B ack=2 / overwritten+1（验证模拟器按单 pending 模型工作；真实网关行为以网关日志复核为准） |
| EX-01 | 本地发布失败重试（EMQX stop） | sync 返回 500/50000 failed（<4s）；async accepted 且发布失败日志 6 条；恢复后 probe completed；恢复后被补发：sync×2、async-a×3、async-b×3（两轮一致，见 D9） |
| EX-02 | 发布结果未知（EMQX pause，D9） | 3 次 PUBACK 超时失败；unpause 后 sim 实收同一 id **3 次**（结果未知重发风险实测）；重启模拟器后 probe completed |
| EX-03 | ACK 超时不重试 + 释放 | 5.1s 终态、recv=1；释放后下一条 completed |
| EX-04 | A 超时后 B 排队提升 | A drop 不重试；B 5.3s 后提升并回执 1 次，overwritten=0 |
| EX-05 | 脚本化覆盖 / 重复回执 | A drop/B 双回执：A recv1/ack0，B recv1/ack2，重复记未匹配，无重叠下发 |
| EX-06 | 迟到 ACK（6.5s） | 仅记未匹配日志；中间/后续命令正常；仅覆盖带原 id 的未匹配回执，未模拟贴到新 requestId |
| EX-07 | 错误 / 畸形回执 | status=1 透传并释放；未知 id/not-json/缺 id 仅日志，后续命令正常 |
| EX-08 | sync 等待超时早于 / 晚于 ACK 超时 | 500ms API 超时不释放（40902）且最终回执；6000ms 时 5s ACK 超时已释放（5.3s），并发下一条 completed |
| EX-09 | 队列 / 准入 / TTL 回归 | 40902/42900 不缓存重试成功；TTL 30s：7 条下发 drop、2 条过期，过期后 probe completed |
| EX-10 | API 幂等异常回归 | 参数校验、并发合并、完成后回放、不同 payload 40901、timeout 回放均符合预期 |

> 备注：首轮运行 13/18，5 项因测试环境恢复问题失败（EMQX 重启后管理面未就绪就注册 exhook、paho 离线队列串扰；EX-07 直发未用网关 clientId 导致 response topic 不匹配），修正测试脚本后全新环境重跑 18/18 通过，非产品缺陷；首轮原始输出被重跑覆盖（未留存），会话记录可查。基础 18 例在两套全新环境（10:45、11:25）各跑一遍结果一致。

#### 补充修复与回归

- 覆盖盲区：① 发布重试期间 ACK 已到但重试未中止（sync 可能返回 500/408、async 重复发布且误报发布失败）；② EX-06 未覆盖旧回执被网关贴成下一条 requestId 的外溢型；另处理 FINDING F1–F3（F1 不做处理，F2/F3 修复）。
- 修复 ①（RED→GREEN）：`visualdevice/device_lane.go` 增加 `ackDone` 收尾信号；`visualdevice/gateway_worker.go` 在 `resolveCommandAck` 标记、`publishWithRetry` 重试/退避中检测到 ACK 即中止，`publishCommand`/`onPublishResult` 按成功收口（顶层 publish span 不标错、不报发布失败 logevent；无 ACK 仍重试 3 次）。
- 修复 F2（RED→GREEN）：`web/auth.go` `auth.failed` 继承上游 `traceparent`（无效/缺失回退自建链路）。
- 修复 F3（RED→GREEN）：`visualdevice/command_trace.go` 发布失败 logevent 补 `command.request_id`/`command.topic`/`command.attempt`，不补 payload。
- 修复 F5（RED→GREEN）：`command.ack.failed` 统一承载 ACK 失败，失败原因放 `command.error_reason`（`ack_timeout` / `gateway_status`）；移除 `command.ack.timeout`；`status!=0` 的 async/sync 均生成 `command.ack.failed`（描述含 status/msg、附 `command.status`/`command.msg`），`command.ack` 仅表示收到回执、不再标错。用例：`dispatcher_test.go` 的 `TestCommandAckStatusErrorSpan`、`TestCommandAckStatusFailureSpanSync`、`TestCommandAckTimeoutDoesNotRetryAsync`、`TestCommandAckTimeoutFinalFails`。
- F6 决定（2026-12-23）：Pending TTL 保持现状（30s 懒清理，不新增定时器）。
- 修复 F7（RED→GREEN）：忙拒/队满的 `command.scheduling` 因准入拒绝标 Error 并附 `command.reject_reason`（`busy`/`queue_full`/`expired`/`closed`）；TTL 过期、忙拒/队满拒绝与调度关闭丢弃补 `logevent.ReportError`（含 device、`command.request_id`/`topic`/`gateway`/`reject_reason`）。用例：`gateway_worker_test.go` 的 `TestCompleteExpired_ReportsErrorSpan`、`TestGatewayWorkerSubmit_BusyRejectSpanAndLogEvent`、`TestGatewayWorkerSubmit_QueueFullRejectSpanAndLogEvent`。
- 新增用例：`visualdevice/gateway_worker_test.go` 的 `TestGatewayWorkerPublish_StopsRetryWhenAckResolved`、`TestGatewayWorkerPublish_RetriesWhenNoAck`；`api/command_test.go` 的 `TestCommandServiceSync_PublishRetryStopsAfterAck`（200 completed）、`TestCommandPropertyAsync_PublishRetryStopsAfterAck`（accepted 且仅发布 1 次）；`visualdevice/dispatcher_test.go` 的 `TestSingleFlightSpilloverAckWithNextRequestIDAccepted`（外溢边界，不改生产代码）；`web/auth_test.go` 的 `TestJWTAuthMiddleware_AuthFailedSpanInheritsUpstreamTraceparent`、`TestJWTAuthMiddleware_AuthFailedSpanInvalidUpstreamCreatesOwnTrace`；`visualdevice/command_trace_test.go` 的 `TestPublishFailureLogEventFields`。
- 验证：`go test ./...`、`go test -race ./api ./visualdevice ./web -count=1`、`go vet ./api ./visualdevice ./web` 均通过；本次为 Go 单测/集成用例，未重跑 Docker 模拟器完整 E2E。

#### E2E 测试与 0.77（1.11.2）对比

> 目标：验证 1.11.3 ACK 改造在 API/旁路控制链路的 Trace Span 规范（名称/父子/traceId/attributes/error/logevent 关联），并与 0.77（1.11.2）trace 对比；同时回归上一轮 18 条用例。
> 环境：run-local 基础依赖 + 本地临时 Nacos `tracing.otlp-endpoint=http://127.0.0.1:4318/v1/traces`（副本 `/tmp/opencode/rbedge-trace/run.yaml`，仓库 `configs/run.yaml` 未改）+ rblogserver(:18008) + Jaeger(:16686) + `rbedgeserver-local` 1.11.3 + `mock-gateway-sim`。
> 结果：**Trace 断言 26/26 PASS**；原 18 条用例回归 **18/18 PASS**（共校验 107 条 trace、18 条错误 logevent）；发现既有/低风险 FINDING，未改生产代码。
> 测试对象：见需求文档「实施现状」测试对象与版本标识（单飞实现 `dfaced2`；版本串 1.11.3 未升，不可按版本号识别）。

##### 预期 span 规范与校验范围

- `POST /api/command/service|property`(server) → `command.build`、`command.scheduling`(internal) → `mqtt.publish return`(producer) → `mqtt.publish.attempt`(producer)；sync 另有 `command.publish.wait`/`command.reply.wait` 与 `command.ack`(parent=POST)；async `command.ack` parent=`mqtt.publish return`；ACK 失败统一生成 `command.ack.failed`（Error，约 5s 超时；`command.error_reason=ack_timeout`；`status!=0` 另记 `gateway_status`；原 `command.ack.timeout` 已移除）；TTL/关闭/拒绝走 `command.scheduling` error/rejected；规则旁路为 `ruledata.consume`→`mqtt.publish return`。
- 覆盖：真实双发/最大延迟/晚回执回放、高频序列、三连发、重复 ACK、ACK 超时/迟到/覆盖、发布失败重试（EMQX stop/pause）、busy/队满、TTL、API 早/晚超时、幂等合并/回放/冲突、上游 traceparent（sync/async）、规则旁路 MQTT、校验/未知设备/auth。
- 双后端：Jaeger 校验全量 attributes/error/父子/traceId；rblogserver 校验 107 条 trace 的 spanId/name/parent/status/errorCode/resourceId/route 与 Jaeger 对齐；logevent 校验 traceId/spanId(=publish span)/level=3/resourceId/content 对齐（「正常 trace 无非预期事件」为抽检 ≤12 条，非全量；18 条为脚本预登记的期望事件数）。

##### 与 0.77（1.11.2，改造前）对比

- 0.77 只读采样：`/version=1.11.2`；rblog 窄窗（6s/9s）+ 精确 trace_id 回查，未用 SSH/控制/写接口、无 504。
- 0.77 控制路径：规则链 `node_17`→`platform.http /api/command/property`→edge `POST /api/command/property`（async）。
- 正常 async：0.77 与本地均 6 span、同名同父子同 traceId（POST→build/scheduling、publish→attempt/ack(parent=publish)）；0.77 POST parent=`platform.http`，本地 TR-01/02 用上游 traceparent 验证同一父子语义。
- ACK 超时：0.77 为 `command.ack.timeout`(5s Error)→`command.retry`→二次 scheduling→二次 publish→attempt→`command.ack`（旧重试）；本地为单个 `command.ack.failed`（5s Error，reason=`ack_timeout`），无 `command.retry`/二次发布/`command.ack` —— D4 合理版本差异（`command.ack.timeout` 已移除），非缺失回归。
- 重复 ACK 均只 1 个 `command.ack`；HTTP 方法/状态码在 rblogserver 均丢失（既有映射缺陷，非本次回归）。
- 0.77 日志统计（只统计 12-12～12-23 约 11:56；12-04～12-11 旧版无 `控制命令属性已回写 lastdata` 日志，不纳入；只读 `logger.log*` awk 聚合，`logger_err.log` 不重复计数）：
  - 12-12～12-23：`网关控制回执超时` **388 事件 / 384 唯一 requestId**（占同期发布成功事件 11,372 的 ≈3.4%）；**恢复成功 383**、**最终失败 1**（12-20，`网关控制重试耗尽或未启用重试`）、非零状态 ACK 0、unresolved 0；唯一成功回写 11,028，真最终 ACK 失败率约 1/11,029≈0.009%，超时请求恢复率 383/384≈99.7%。重复成功回写 ≥2 次 1,500 个 requestId（13.6%）；`回执与最后一次命令不一致` 76。注：2026-12-23 网关日志复核显示多回执 13.8% = 网关自身重发 6.3% + 覆盖型 4.7% + 外溢型 3.3%，「重复成功回写 13.6%」主要是网关自身重发，不是覆盖。恢复率 383/384 是旧 1.11.2 重试机制的性质，新代码不重试时同类超时即最终失败；388 个超时仅抽样 5 个 + 网关日志窗口 20 个确认是覆盖型，未全量配对。
  - 近 7 天（12-17～12-23，含今日半天）：超时 211 事件 / 发布成功事件 5,587（≈3.8%）、最终失败 1；近 10 天（12-14～12-23）：387 / 9,572（≈4.0%）、最终失败 1（发布成功事件含重试，仅作近似分母；12-14 另有 3 条发布失败日志，非 ACK 超时）。
  - 恢复成功口径：超时 requestId 后续出现 `控制命令属性已回写 lastdata`（ACK `status=0` 成功回写）；对应旧 1.11.2 异步命令 5s 超时后同 requestId 自动重试（约 +1s，首发后约 6s）收到 `status=0` ACK 并回写；`status!=0`、无 ACK 最终失败分别归 `timeout_status_error` / `timeout_final_failed`。同步命令不重试会直接记最终失败，不计入恢复。此前回看样本 5/5 超时均为约 300ms 同设备覆盖对且重试恢复。
  - 口径更正（2026-12-24）：上述 `网关控制回执超时`（5s）是**边缘程序侧等待匹配 ACK 超时**，根因是同设备 ACK 覆盖（A 回执被贴给 B），**不是设备/命令真的执行超时，也不代表命令未执行**；383 次同 id 重试恢复只是重试时拿到了自己的回执，不是命令真的超时。

##### 问题/缺口（2026-12-23 处置更新）

- F1（中，既有，2026-12-23 决定不做处理）：API 写 `http.method`/`http.status_code`，`LogServerSpanExporter` 读 `http.request.method`/`http.response.status_code` → rblogserver HTTP 方法空、状态码 0（105/105 POST；0.77 同）；保持现状。
- F6（观察，2026-12-23 决定保持现状）：TTL 30s 懒清理，过期 span 实测 ≈34.9s；不加定时器。

##### 测试用例补齐分析（2026-12-23）

- **已有覆盖（不重复补）**：`visualdevice/dispatcher_test.go` / `device_lane_test.go` / `gateway_worker_test.go` 已较完整覆盖单飞、FIFO、队列/TTL/关闭、发布重试、ACK 超时/迟到/重复与路由释放；`api/command_test.go` 覆盖基本 HTTP/幂等/校验；`tracing`、`logevent`、`localEmqxClient` 有基础单测。缺口集中在 Trace Span 树/attributes/error 断言、幂等副作用与 logevent 业务调用点。
- **可立即补（不改生产代码，确定性用例）**：
  1. ✅ P0 Trace 树（2026-12-23 已补）：`TestCommandSyncTracingChain` 精确 8 span、完整父子/attributes/无多余；新增 async 6 span `TestCommandPropertyAsyncTracingChain`（`command.ack` parent=`mqtt.publish return`、`command.request_id/status/attempt=1`）；`visualdevice` ACK 用例补 parent/kind/attrs 与 `command.ack.failed` 失败原因断言；`TestDispatcherTracingSpans` 补 scheduling/attempt attrs；`TestDispatcherPublishRetry` 补 3 attempt 的 parent/backoff(100/300/无)/Error；TTL/关闭/rejected 的 `command.scheduling` 属性/错误描述断言。
  2. ✅ P0 幂等（2026-12-23 已补）：`TestCommandIdempotency` 补回放/冲突不重新发布及冲突 POST-only trace（POST Error 409）；新增 `TestIdempotencyStore_BeginFinish` 直接用例（同 id 同 hash 合并等待、不同 hash 冲突、瞬态 `cache=false` 完成后移除）。
  3. ✅ P1 边界与关联（2026-12-23 已补）：`TestCommandErrorSpanShapes`（校验失败/未知设备/空属性）+ `TestCommandAdmissionRejectSpanShapes`（忙拒/队满）表驱动 span 形状；`TestCommandTraceparentMissingOrInvalidFallsBack` + `TestCommandUpstreamW3CTraceparent` 补 `trace.upstream_*`；`auth.failed` 继承上游（F2，`web/auth_test.go`）；`tracing/logserver_exporter_test.go` 补 `http.response.status_code` 映射；`visualdevice/command_trace_test.go` 补 `TestAckTimeoutLogEventFields`、`TestAckStatusFailureLogEventFields`（logevent traceId/spanId/resourceId/content 对齐）。
  4. ✅ P2（2026-12-23 已补）：`exhook` `TestStampForwardTrace_IngestSpanParentAndDeviceID`（`edge.message.ingest` parent 为当前 hook span/上游 traceparent、device.id/edge.message_type attrs、kind/status）；`localEmqxClient` `TestStartPublishSpan_FailureMarksError`（发布失败 span Error、parent/trace 与 device.id/attrs）。
- **暂不能补成通过用例（先决策/修复，避免把缺陷写成契约）**：F1 已定不做处理（保持现状）；F6 TTL 30s 严格性（已定保持懒清理现状）。修复或拍板后按 RED→GREEN 补契约测试。
- **不补 Go 单测（保留 E2E/现场）**：EMQX stop/pause、PUBACK 500ms 超时、paho 离线队列/重连；真实网关单 pending 覆盖与物理执行；5s/6s/250ms/30s 墙钟时长；rblogserver+Jaeger 双写/落库/查询。

##### 证据与脚本

- 脚本：`/tmp/opencode/rbedge-trace/e2e_trace.py`；结果：`/tmp/opencode/rbedge-trace/result.log`；证据：`/tmp/opencode/rbedge-trace/evidence.json`（107 traces）、`trace-trees.txt`、`report.md`、`go-test-current.log`。
- 0.77 对比证据：`/tmp/opencode/rbedge-trace/077-trace-normal-e86.json`、`077-trace-timeout-2bc.json`、`077-traces-082539-082545.json`、`077-traces-083932-083941.json`。
- 收尾：已停业务容器 `rbedgeserver-local`/`mock-gateway-sim`/`rblogserver-local`；Nacos `rbEdgeServer/run.yaml` 已恢复仓库原值；基础依赖保留。

相关会话：`ses_d5f83f154ffemZRP1fKBywgdII`、`ses_d5f2881aaffeQYxXU6QVtzGQA3`、`ses_d5e91a1a2ffevqJHgNWj2SYBlT`。
