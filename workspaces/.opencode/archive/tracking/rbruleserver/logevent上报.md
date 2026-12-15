---
title: logevent 上报（add-logevent-reporting）
type: task
topic: rbruleserver-logevent
status: 已完成
date: 2026-09-21
updated: 2026-11-04
repo: rbruleserver
summary: 业务日志上报通道与门面解耦完成
---

# logevent 上报（add-logevent-reporting）

> 2026-11-04 归档：openspec change `2026-09-24-add-logevent-reporting` 已归档，tasks 31/31。

> 本文承载本 change 的讨论过程与被否方案（openspec design 只写采纳方案）；openspec 文档见 `openspec/changes/add-logevent-reporting/`。

## 背景

用户提问："链路追踪只记录了 span，没有 logevent，该怎么记录？"——追问后收敛为：本服务补业务日志上报通道，接入 rblogserver `POST /save/log/v2`（`rb_log_event` 表，带 trace_id/span_id），并在"记什么内容"上达成明确口径：

- **span 记框架**（起止/耗时/成败/父子），**logevent 记细节**（发生了什么/为什么失败/现场数据）
- 成功：只记业务里程碑（如 actuator 下发控制指令成功），不记技术步骤
- 失败：必记（error.message + stack + 现场字段），span 上只有一个红点，细节在 logevent
- 不是每个 span 都配 logevent，否则量翻倍无价值

## 用户拍板（2026-09-21）

| 问题 | 拍板 |
|---|---|
| 记录范围 | 仅 logrus 日志适配；span events（rb.drop/exception）投影**不做**（仍仅 Jaeger 可见） |
| 级别门槛 | **info**（成功里程碑也报）；配置项可调；off 关闭 |
| 异步通道 | 用户初判"没必要异步"；给出 platform/log 2026-08-27 事故证据（远端挂起时同步 POST 吃满超时+锁穿透卡死业务）后按方案采用**有界队列异步** |
| 本地文件 | **保留**（双写：本地全量兜底/人读/离线排障，远端按门槛过滤）——两者互补非替代 |
| 流程 | 走 openspec change |

## 被否方案与权衡（openspec design 不写，留此）

1. **复用 rblogclient（平台现成非阻塞客户端）**：
   - `replace ../rblogclient` → 否决：rblogclient 是独立 module（`module rblogclient` 无域名路径），build.sh/Docker 基于仓库自包含构建（只 COPY 仓库内文件），跨仓路径依赖会断构建
   - 复制其代码进 `internal/` → 否决：其 `fillDefaults` 自动生成 UUIDv7 traceId，与"无 ctx 留空、不伪造"语义冲突；核心机制仅百行，自建更干净
2. **同步直发** → 否决：platform/log 事故（远端挂起型崩溃时每个 POST 吃满超时，业务被卡）
3. **span events 投影为 LogEvent** → 本次否决：分流点日志与 span event 会重复（需去重设计），且用户要求先只做日志适配；列入已知限制
4. **门槛 warn（成功不报）** → 否决：用户要成功里程碑可查
5. **门槛 warn + 关键成功显式 Report 绕过门槛** → 否决：机制两套（hook + 显式 API）复杂；直接用 info 门槛 + 热路径降噪对冲
6. **调用点强制 errors.WithStack 包装（保原始错误栈）** → 否决：改造面大；改为 hook 侧取携带的 error 对象 `%+v`，无则 `debug.Stack()` 兜底

## 关键契约事实（实施依据）

- rblogserver LogEvent 必填：`id>0`（客户端生成）、`timestamp>0`、`level∈[0,4]`、`message` 非空；**proto 注释写 1-5（DEBUG-FATAL）是旧版，实现以 0-4（DEBUG-CRITICAL）为准**
- **ERROR(3)/CRITICAL(4) 强制 `content.error.message` + `content.error.stack` 非空**，否则 400 拒绝（映射坑）；content ≤64KB
- 写入路径：Redis Stream 异步 → `rb_log_event` 月分区表；查询 `/query/log/v2` 支持 trace_id/span_id/resource_id
- `platform/log` 库（老通道 `/save/log`→`c_log`）无 trace 字段，不可直接用于本需求；`rblogclient` 是 v2 客户端但为独立 module
- 测试环境 rblogserver（117.175.150.62:18008）v1.2.1 已支持 /save/log/v2

## 当前状态

- openspec change `add-logevent-reporting` 已建立：proposal / specs(logging delta) / design / tasks 4/4，`validate --strict` 通过
- 方案要点：`internal/logevent` 独立包（LogEvent 模型 + Hook + 异步 Client）、`[tracing]` 新增 `log_event_min_level`（默认 info）/`log_event_queue_size`（默认 1024）、装配挂 hook 退出排空
- **待用户审核 change 后进入 apply（实施 tasks 1.x-6.x）**

## apply 实施记录（2026-09-21，19/19 完成）

### 代码落点
- `internal/logevent/`：config.go（ParseMinLevel）/ model.go（LogEvent+mapEntry）/ fields.go（traceIdsFromCtx）/ client.go（有界队列+单 worker+CloseAll）/ hook.go（Levels 门槛+error 结构+裁剪）；测试 4 文件全绿
- 装配：rbruleserver.go（InitTracer 后 ParseMinLevel→off 不挂 / Init+AddHook，退出 CloseAll→ShutdownTracer）；config/logger WithContext；config 增 LogEventMinLevel/LogEventQueueSize（默认 info/1024）+两份 conf 注释
- 调用点：actuator 4 处失败+成功日志带 ctx/error/device_id/topic；sensor JS 失败补 ERROR；emq_client 发布成功+HealthCheck 降噪 debug

### E2E 踩坑（关键认知）
1. **本地 E2E 的 log_server_url 必须用 127.0.0.1:18008**：repo config.conf 的 117.175.150.62:18008 是远端中央测试服务器（地址可达但写入远端库），rule 容器上报全发远端→本地 rb_log_event 永远为空。上次 tracing E2E 也是用 127.0.0.1。build.sh 复制 repo config 时注意改。
2. **rblogserver 本地库缺表/分区坑**：手工 CREATE TABLE 的分区边界算错（VALUES LESS THAN 应为下月 1 日毫秒），16:00 后时间戳落分区空档被消费端丢弃；正确做法 DROP 后重启 logserver 让 EnsureSchema 自建（p_202609 上界=10月1日）。
3. **content.error 必须是嵌套 JSON 对象**：服务端 validateErrorContent 用 GetStructValue 断言，字符串形态（map[string]string 序列化产物）被 400 拒绝；LogEvent.Content 用 map[string]any，error 值放 map[string]string{message,stack}。初版单测按错误实现断言（字符串再反解），E2E 才暴露——**跨服务字段契约要以服务端校验源码为准，不能只看自家序列化**。
4. logrus 级别数值越小越严重（Panic=0…Trace=6），Levels 构造循环方向曾写反（空集=hook 静默失效，测试 Levels() 断言才暴露）。

### E2E 结果
- INFO 成功下发落库：traceId/spanId(mqtt.publish)/resourceId=dev001/content.topic 全对
- ERROR（停 EMQX 构造 PublicMsg 失败）：content.error.message=错误文本、stack=真实 pkg/errors 调用栈
- off 回归：rbruleserver 行数零新增、本地文件正常、链路无影响
- 全量回归 build+vet+test 绿；openspec validate --strict 通过

## 架构修订（2026-09-21，用户拍板 A：弃 hook 改纯门面，未实施待审核）

用户质疑 hook 方案粒度（所有 info+ 全上报，含引擎/第三方日志），讨论后拍板：**不新开 change，直接修订本 change artifacts，不做实施**。

修订要点（4 个 artifacts 全改，validate --strict 通过）：
- **design**：Context 加修订说明；决策 2 重写为"纯门面解耦"（logevent 零 import logrus、config/logger 门面 ReportInfo/ReportError 一次调用双落地、粒度=显式接入清单、与 tracing 显式调用模式对称）；决策 5 映射改 Report(ctx,...) 参数来源、门槛过滤移入 Report；决策 6 error 来源改 WithError 选项；决策 7 防递归简化（解耦后物理不存在）；决策 10 装配去 AddHook；决策 4 降噪保留但动机改为本地噪音治理；风险增"未接入门面的 error 不上报（接受）"
- **spec**：Req1 语义改门面（门槛内/外、off、未启用、非阻塞场景重写）；**新增 Req"上报边界显式化"**（不经门面的日志永不产生上报请求，含引擎/第三方场景）；Req2 改"上报事件到 LogEvent"映射；Req3 明确 error 为嵌套 JSON 对象；Req4 改"门面双落地与失败语义"（本地必有留痕）
- **proposal**：What Changes 加修订说明并重写（门面/API/装配/调用点）；Capabilities 与 Impact 更新；已知限制增"未接入门面的 error 不上报"
- **tasks**：追加第 7 节解耦重构任务（7.1-7.7 未勾选：logevent API 重构→门面→调用点/装配→回归→E2E 含"引擎/重连日志不落库"新验证点）；1-6 节保留为 hook 批次历史

关键设计契约：门面一次调用双落地（本地 logrus 写文件=兜底事实源 + logevent.Report 异步上报）；off/enable=false/门槛外退化为纯本地日志；`go list -deps ./internal/logevent` 无 logrus 为解耦验收线。

## 解耦重构实施记录（2026-09-22，tasks 7.1-7.7 全部完成，26/26）

### 代码落点（最终形态）
- `internal/logevent/`：**零 logrus import**（验收线 `go list -deps` 通过）。config.go（自有 Level 枚举 0-4 + ParseMinLevel 返回 Level/off，兼容 panic/fatal/warning 别名）、model.go（LogEvent + buildEvent(Report 参数来源) + toString）、report.go（Option 模式 WithField/WithDeviceId/WithError + Report 门槛过滤 + Init(name,url,level,queue) + CloseAll + trimContent/stackOf）、fields.go（traceIdsFromCtx 吃 context.Context）、client.go（有界队列+worker 不动）；hook.go/hook_test.go/model_test.go 已删（移至 /tmp/opencode/*.deleted，遵守 mv 红线）
- `config/logger/logger.go`：门面 `ReportInfo(ctx,msg,fields...)`/`ReportError(ctx,msg,err,fields...)` 双落地；`withFields` 复用 Option；**WithContext 旧辅助已删**（grep 确认唯一消费方是调用点）
- 调用点：actuator 5 处（3 ReportError + 1 ReportInfo + 网关 2 ReportError）、sensor 1 处 ReportError（均带 device_id/topic）；rbruleserver.go 去 AddHook/SetServiceName，服务名并入 `logevent.Init(name,...)`
- 测试：logevent 新增 report_test.go（11 场景）、config_test.go 改自有 Level；logger 新增 facade_test.go（5 场景，经生产 Init 注入真实 Client 到 httptest）

### 实施决策（与 design 的差异记录）
1. **无测试专用导出**：初版设计 SetReporterForTesting/SetMinLevelForTesting 接口注入，评审后改回**生产 Init/CloseAll 直测**——测试不再依赖测试口子，门面测试直接装配真实 Client 打到 httptest（tdd skill 第 6 条精神：不鼓励为测试导出生产符号）
2. **错误结构触发条件**：ERROR/CRITICAL **无条件**构造 content.error（带 error→message=err.Error()+其堆栈；无→message=上报文本+debug.Stack；普通 error 无堆栈同样兜底）——spec "stack 缺失不得被拒"要求两值恒非空
3. `ParseMinLevel` 额外接受 panic/fatal/warning 别名（logrus 历史配置兼容），`trace` 映射 LevelDebug
4. Report 门槛比对在**未启用/门槛外均先于事件构造返回**（零开销路径）

### E2E 实测（2026-09-22，本地 compose 重建 rule 镜像）
- **INFO**：traceclient -trace -device dev001 全链（trace c90244f2…续链一致）→ rb_log_event 1 条：level=1、span_id=actuator 节点 span、resource_id=dev001、content.topic ✓
- **ERROR**：停 EMQX → 2s 超时失败 → level=3、content.error.message="remote PublicMsg 消息失败, Publish timeout"、stack=真实 emq_client.go 调用栈、resource_id/topic ✓
- **边界（新验证点，核心价值）**：Debug 模式本地文件出现引擎节点 info 日志（chainId=dev001_chain,flowType=IN/OUT）与 MQTT 重连日志（重启后 5 次"开始 remote emqx 连接"）→ rb_log_event 新批次**恰为 2 条（INFO+ERROR）、噪声 0 条**——hook 批次的意外上报问题根治实锤
- **off**：切 log_event_min_level=off 重启 → "log event reporting disabled" → 跑链成功、行数 68→68、本地日志正常、链路无影响
- **enable=false**：切 enable=false 重启 → "tracing disabled" → 跑链成功、行数 68→68、本地文件照常
- 回归：`go build` + `go vet` + `go test ./... -vet=off` 全绿；`openspec validate --strict` 通过
- 踩坑：build.sh 编译需 CGO_ENABLED=0（local bin 二进制替换后 alpine 镜像报 "no such file or directory"=glibc 动态链接不兼容）

### 状态
tasks 26/26 完成（1-6 节 hook 批次历史 + 7 节解耦重构），change 规划 4/4 artifacts；**下一步：verify → archive**（归档时主 specs/logging 将合入本 change 的 5 个增量需求）

## verify 终验与修复（2026-09-22）

三维核验：Completeness 26/26、Correctness 5/5 需求 12/12 场景有证据、Coherence 决策 1-10 全对上。发现 2 WARNING + 2 SUGGESTION，**全部已修复**：

1. **W1 撒谎契约（"非法值回退 info 并告警"从未实现）**：`ParseMinLevel` 签名改三值 `(Level, off, ok)`——ok=false 表示非法回退；装配侧 rbruleserver.go 据 ok `logger.Warnf` 告警；config_test 增 ok 列 + "非法带空白"用例；空串视为缺省（合法不告警）。采纳方案①（补实现）而非②（改注释），因 design 决策 10 本就要求告警
2. **W2 R2S1"引擎/第三方日志不上报"无自动化测试**：facade_test 增 `TestFacade_DirectLogrusNotReported`——logrus 直写（引擎节点日志形态）+ 标准库 log 重定向（paho 形态）两条路径均不产生上报请求，用哨兵+FIFO 顺序确定性断言
3. **S1 门面 ctx→traceId 透传无单测**：facade_test 增 `TestReportInfo_TraceContext`（sdk span 注入 ctx，断言远端 traceId/spanId==span 上下文）
4. **S2 bin/image/config.conf 缺 node_span_min_ms**：已补键+注释（与 repo config.conf 对齐；注意 bin/ 是 gitignored，仅本地部署产物）

修复后回归全绿（build/vet/test）。

### trace_id/span_id 绑定答疑（2026-09-22，用户问"logevent 与 trace 绑定是否考虑到"）

**结论：已考虑，三层保证 + 一个已接受的孤儿语义**：
- API 强制：门面第一参数即 ctx，`traceIdsFromCtx`（fields.go）从 ctx 提取，无 span 留空不伪造；6 个调用点全部经 `ctxFromRc(rc)`（节点执行期 ctx 已被 NodeSpanAspect 写入节点 span）
- E2E 实锤：ERROR 行 span_id=39fe03fa… 恰为 rb_trace 的 rulechain.node act1 span（可 join）；INFO 行 trace_id 与 8 个 span 同源
- `/query/log/v2` 按 trace_id/span_id/resource_id 过滤 = 服务端已支持
- **孤儿语义（design 决策 8 + proposal 已知限制）**：记录的 span_id 是节点 span（publish span 局部创建未回写 ctx，拿不到）；节点 span 被 node_span_min_ms=5 过滤时不落 rb_trace（E2E INFO 行 span_id 无 rb_trace 对应行）——trace_id 永远是可靠 join 键，span_id 是辅助信息
- **澄清**：EmqRuleMessageData.TraceId（uuid 业务 id，MQTT 报文字段）≠ logevent 的 traceId（OTel 32hex），后者与 rb_trace 同源

## 门面归属修订（2026-09-22，用户拍板：职责分离；代码+artifacts 已实施）

**根因**：`client.go` 为 Close 超时告警 import `config/logger`，形成 `config/logger ↔ internal/logevent` 包环（facade 在 config 侧、client 在 logevent 侧互相依赖）。

**用户定位（拍板）**：logevent = 与 trace span 关联的业务事件（仅远端）；本地文件 = 应用日志（配置错误/启动/引擎/第三方）。两者职责分离，不再是"一次调用双落地"。

**采纳方案**：
- 门面 `ReportInfo`/`ReportError` 迁至 `internal/logevent`（facade.go），仅走 `Report` 远端；`config/logger` 删除门面/withFields 及 logevent import，只承担本地应用日志
- `client.go` 删 `config/logger`/logrus import 与未用字段；Close 超时告警改 `fmt.Printf`（维持 design 决策 7 防递归约定）
- 6 个调用点（actuator 5 + sensor 1）改 `logevent.ReportInfo/ReportError`；`facade_test.go` 迁 `internal/logevent` 并改写：远端字段断言 + **门面事件不落本地** + off 空操作 + 直写 logrus 不上报边界
- 不变量：`go list -deps ./config/logger` 无 logevent、`./internal/logevent` 无 logrus、包环消失
- openspec 4 artifacts 同步修订：Req「门面双落地与上报失败语义」→「上报门面与上报失败语义」（仅远端、不写本地），off/门槛外/双落地场景改"空操作"；design 决策 2/3/5/10 与 Risks 同步；tasks 追加 §8（8.1-8.4 已完成，8.5 E2E 待做）；`validate --strict` 通过

**被否方案**：保留双落地、仅将 client 告警改 `fmt.Printf`（最小修复）——否因：同一事件两处留痕与"业务事件 / 应用日志"的通道定位不符。

**行为影响（已接受的取舍）**：logevent off / 未启用 / 门槛外时，6 个调用点不再有任何留痕——本地应用日志不承担这些事件（调用点未另调 logger.Error）。这是"职责分离"的直接代价：需要远端留痕的点必须经门面，且只在追踪开启且级别达标时可见。

## 8.5 E2E 复测（2026-09-22，verify 修复轮，31/31 完成）

三维 verify 的唯一 CRITICAL（任务 8.5 未做）已闭环，**E2E 全部通过，31/31 任务完成**：

- **开启态**：INFO 落库 2 条（actuator 成功 span_id=节点 span / 链走通 span_id=链 span，trace_id 与 rb_trace 同源、resource_id=DEMO001、content.topic）；停 EMQX → ERROR 落库 2 条（Publish timeout 真实调用栈 + 链终止 debug.Stack 兜底，content.error 嵌套对象）；本地 rulego.log grep 4 类门面事件全 0 条（职责分离实锤）
- **off 态**：跑链 7 span 正常、rb_log_event 零新增（9→9）、本地 0 门面事件、链路无影响
- **环境踩坑（重要，后续 E2E 都会踩）**：
  1. **local-edge-1 退出 → EMQX exhook 认证全拒**：EMQX 挂了 `rbedgeserver-local` exhook 做认证，edge 容器退出后所有 MQTT 连接 econnrefused→deny（`failed_action => deny`），rule 无限重连 + Publish timeout。症状伪装成上报故障，实为环境问题；`docker start local-edge-1` 即恢复
  2. **rblogserver 测试配置的 15s 级联清理**：nacos `log_server/run.yaml`（e2e 测试配置）`clean_interval=15 + retention_ttl=1（分钟）`，CleanExpired 每 15s 按 rb_trace 过期根级联 `DeleteByTraceIDs` 删 rb_log_event——落库行肉眼"消失"实为被清。排查时先查 nacos retention_ttl，调大（1440）并重启 logserver（nacos 热更对 cleaning 定时器不生效）再观察
  3. **查 rb_log_event 必须用 rb_log_service 用户**（`postgres://rb_log_service:<test-env 口令>@127.0.0.1:5432/rb_log`）；test_user 无权限，误报 "does not exist/permission denied"
  4. rblogserver 进程被另一会话 `go test`（Dataflow 等）替代时会重置 rb_log_event 且 18008 被测试进程短暂持有——复测前 `ps` 确认没有 rblogserver.test 进程
- 修复后回归：rule/logserver 服务保持运行（rule=仓根 bin/rbruleserver 后台裸跑 config info，logserver=run-local.sh nacos retention_ttl=1440），nacos run.yaml 已改 retention_ttl=1440

### 状态
**tasks 31/31 完成，verify 通过，可 archive**

## LevelCritical 移除（2026-09-22 追加，用户决策）

**决策**：移除 `logevent.LevelCritical`（原 4 档）——全仓库无业务代码产生 CRITICAL（门面仅 ReportInfo=1/ReportError=3），该档位在 rbruleserver 无对应业务语义，属 rblogserver 契约预留档。

- `ParseMinLevel` 的 `panic`/`fatal` 兼容映射（→LevelCritical）一并移除，改为**非法值回退 info 并告警**（ok=false）：注意语义变化——此前配置 `log_event_min_level=panic/fatal` 会把门槛拉到 4（等效全过滤），现在直接按误配置处理回退 info，行为更明确
- `Report` 的 error 结构触发条件改判据 `level >= LevelError`（原已如此实现，仅注释去掉 CRITICAL 字样）；本服务产生域 0-3
- rblogserver 侧枚举 CRITICAL(4) 仍在（透传层面兼容，level∈[0,4] 校验不变），仅本服务不产生
- 测试：config_test 删 fatal 兼容用例、新增 fatal/panic 非法回退用例；report_test 的 LevelPassthrough 0-4→0-3、ErrorStructure 删 CRITICAL 分支
- openspec artifacts（spec/design/proposal）同步改为"ERROR 及以上 + CRITICAL(4) 本服务不产生"措辞，validate --strict 通过；`go test ./... -vet=off` 全绿

## 接入点边界答疑（2026-09-22 实测，用户问"为什么本地数据库 logevent 没有记录"）

**现象**：via-edge 演示（trace_demo 链 sensor 条件为假止步）跑完，rb_log_event 表零记录。

**结论：预期行为，非故障**——logevent 上报粒度 = 3 类显式接入点（actuator 指令下发成功/失败、sensor JS 执行失败）：

- sensor 返回 False 是正常业务结果（非 JS 执行失败）→ 不报
- 链止于 sensor，actuator 从未执行 → 无"下发成功/失败"事件

**通道验证（同会话）**：gRPC 直连模式（sensor True → actuator 执行 → publicMessage）立即产生 1 条：
`level=1(INFO), content=发送设备控制消息成功, payload: {"switch":true}, resource_id=DEMO001, trace_id=f95130f2...`（与 rb_trace 同源）——rbruleserver → /save/log/v2 → rb_log_event 全链正常。此前表内 count=0 纯属"从未有接入点事件发生"（历史运行要么链断于 sensor、要么在功能上线前的旧代码）。

**排查口诀**：logevent 零记录先看"本轮是否发生了接入点事件"，再看通道；不要直接怀疑上报故障。

### 口径澄清（2026-09-22）：链正常走通 vs 执行器发送成功

**用户问**："链正常走通和执行器发送控制消息成功不是同一个场景吗？"

- 在"感知→执行"型链（trace_demo）上两者**高度重合**（actuator 是终点且必执行时一一对应），但**不是同一事件**：发送成功是 UDF/动作级（"控制指令已发布"，时点在发布完成）；链走通是链/框架级（OnEnd Success/True 收尾）。一般链上不等价——无 actuator 的链走通≠有发送成功；actuator 非链尾时发送成功≠链走通；actuator 可被死区跳过（走通但无发送）。
- **口径定型（最终）**：logevent 记"业务里程碑 + 链路结果 + 异常"——actuator 成功是业务里程碑（payload/topic/device 有独立信息量）；链执行结果双向上报（走通 INFO 每链一次 / 中止 ERROR 含原因）；真执行错误由各失败接入点报 ERROR。链 span 的 status/拓扑仍由 rb_trace 承载（互补：trace 记路径与状态，logevent 记业务事件流水）。
- **决策（用户拍板 2026-09-22，最终）**：actuator 成功上报保留；**链走通也记一条**（INFO 级、每链一次、OnAllNodeCompleted 收尾判定——有 Success/True 收尾且无中止/错误才报）——链路执行结果双向上报（走通 INFO / 中止 ERROR，互斥不误报）。过程中曾讨论"删 actuator 成功"与"链走通不记"，均被最终决策取代。

**链走通上报实现（2026-09-22，第三/四轮）**：`entry.go` ChainSpanOpts 闭包内加 `completed`/`aborted` 原子标志（OnEnd 多分支并发安全）：err→aborted、False/Failure→aborted、Success/True→completed；OnAllNodeCompleted 收尾时 `completed && !aborted` → `reportCompleted`（INFO，span_id=链 span，device 提升 resourceId），在 span.End 前上报。测试：走通正向（INFO/trace 关联/无 error）+ 终止负向（500ms 内不得出现第二条 INFO；反证：无条件上报时负向断言必失败——注意终止用例 logevent Init 门槛须为 info，LevelError 会挡掉误报检测）。E2E（17:45）：直连 2 条 INFO（actuator 成功 + 链走通）、via-edge 仅 1 条 ERROR（不误报）。

## actuator 事件锚点修复：span_id 改锚 mqtt.publish span（2026-09-23，用户拍板）

**背景**：用户发现 node_span_min_ms 过滤断 join——"快且成功出边"的节点 span 不落 rb_trace，但 logevent span_id 正指向它们。核实后受影响的只有 actuator 的 5 处上报：publicMessage 成功 INFO（relation=True 快节点被滤）；publicGatewayBroadcastMessage 失败 ERROR（该 UDF 恒返回空串，节点仍按 True 出边收尾、同样可被滤）。其余接入点安全：sensor ERROR（Error 恒留）、publicMessage 失败（errInfo 非空 → relation=False 恒留）、链终止 ERROR（False/Failure 恒留）、链走通 INFO（链 span 不过滤）。

**决策（用户拍板）**：保持 node_filter 不动，actuator 5 处上报的锚点从节点 span 改为 mqtt.publish span（非 node span 恒落库；失败时该 span 自身标 Error）——零容量代价、语义更贴切（"发送成功/失败"本就属于发布操作）。修复后 4 类接入点锚点全部必落在 rb_trace，孤儿语义消灭。

**被否方案**：
- 移除 nodeSpanMinMs 过滤：rb_trace 写入 +~50%（测试环境 21h node span 137,529/260,611），降噪收益归零，需改主 spec——代价最大
- 事件节点 span 恒留（打 keep 属性豁免过滤）：节点锚点保留但改动更多、引入跨层标记耦合
- 维持现状（孤儿语义已文档化）：用户不接受 span_id 引用悬空

**实现**：`actuator_tracing.go` 新增 `logCtx(rc, pubSpan)`（trace.ContextWithSpan 包装）；`actuator.go` 5 处 `ctxFromRc(rc)` → `logCtx(rc, pubSpan)`；sensor.go 不动。测试：`actuator_logevent_test.go` 两用例（成功 INFO 锚 publish span 且 ≠ 节点 span；广播失败 ERROR 锚 publish span、无节点 ctx 时 span_id 非空）——RED 实锤旧行为（成功锚节点 span / 失败 span_id 空），GREEN 全过。

**残留已知边界（非本次范围）**：node_filter 仍会使保留子 span 的 parent_span_id 指向被滤节点（rb_trace 树有洞，线上无 Jaeger 不可回补）；logevent join 已不受影响。

### 追加（2026-09-24）：archive 前 verify 复核

`/opsx-verify` 全维度复核通过（build/vet/test 全绿重跑 + validate --strict 通过），确认可 archive。唯一新发现（SUGGESTION 级）：`internal/logevent/report.go:110` trimContent 注释称"嵌套 error.stack 一并覆盖"，实际只裁剪顶层字符串值（`Content["error"]` 为 map 内层不被裁剪）——契约注释与实现不符待修；另 content 总量 ≤64KB 仅靠单字段 48KB 估算（字段少风险极低）。主 spec 合入留待 archive 时 delta 合并。

### 更正 (2026-09-24)：注释修正 + archive 完成

- trimContent 契约注释已修正（`internal/logevent/report.go:109-111`）：删"error.stack 一并覆盖"的错误表述，改为"仅顶层字符串值裁剪；嵌套 content.error（map）内层不裁剪——堆栈远小于上限，实践无需处理"。verify 报告的 SUGGESTION #1 闭环。
- openspec change `add-logevent-reporting` 已 archive：`openspec/changes/archive/2026-09-24-add-logevent-reporting/`；delta 5 条 Requirement（15 场景）合入主 spec `openspec/specs/logging/spec.md`（3 旧 + 5 新 = 8 条，validate --specs 通过）。
