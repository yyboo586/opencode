---
title: rbEdgeServer 事实与待办
type: note
topic: rbedge-todo
date: 2026-12-15
updated: 2026-12-22
repo: rbEdgeServer
summary: rbEdgeServer 事实（rblog 缺陷 / 慢链取证摘要）与待办台账
template: fact-todo-v1
---


# rbEdgeServer 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、机制与参考；`## 待办` 收敛需求、讨论与待办；大专题保留独立 note，这里只放摘要与链接。
>
> 相关专题：rulego 慢链取证（944 行）、rblog 模块设计缺陷分析（430 行）；日志输出去向见 `log-output-edge-rule.md`，日志上行管线见 `rb_log_go.md`。


## 事实

### rblog 模块设计缺陷分析（专题）
- 2026-08-01 lastdata 响应不稳根因：`rblog` 锁设计缺陷（startA 持锁 chan send 等）；`rb_log_go v0.4.0` 已修复。详见 [rblog 模块设计缺陷分析](rblog模块设计缺陷分析.md)。

### rulego.send ruleserver 慢链取证（专题）
- 结论摘要：openat 定案；P1 已修；P0 暂缓（观察至 11-26），P2 留。详见 [rulego.send ruleserver 慢链取证](rulego-send-ruleserver-慢链取证.md)。

### 日志输出去向与共享日志包
- `rbEdgeServer` 结构化日志只进文件（`rb_log_go` 共享包），`docker logs` 主要是 `fmt.Print*`；详见 [edge / rule 日志输出去向（现状）](log-output-edge-rule.md)、[rblog 日志上行管线](rb_log_go.md)。


## 待办


| 编号 | 事项 | 状态 | 记录日期 | 说明 |
|---|---|---|---|---|
| T1 | command.ack traceId 未挂到父 span | 待定位 | 2026-12-15 | `TestCommandSyncTracingChain` 偶发失败；HEAD 原版同复现，根因未定位 |
| T2 | position 已知缺陷（覆写残留 / 同毫秒跳过） | 受阻 | 2026-10-24 | SavePosition 未 Truncate + 同毫秒分页跳过；不排期，触发条件出现时重评 |
| T3 | 边缘控制回执异常：同设备 ACK 覆盖 | 进行中 | 2026-12-07 | 网关同设备单 pending 覆盖导致 A 无回执/B 双回执；边缘单飞规避，根治需网关修；详见 [需求文档](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md) |
| T4 | 网关下行 QoS 不一致（边缘 QoS1 / 网关日志 QoS0） | 探索中（暂不处理） | 2026-12-07 | 边缘发布 QoS1，EMQX trace 确认投递也是 QoS1；网关日志 qos:0 是字段语义问题；不改 |
| T5 | P0-A：vd 写路径移出设备锁（单 writer + rename） | 进行中 | 2026-11-30 | 锁内 marshal+置槽，锁外单 writer 写 vd/tmp 再 rename；方案 v2.1 定稿，12-05 完成 init 拆分与测试基建，实现待手写 |
| T6 | 控制 API 瞬态失败幂等回放（阶段一暂缓） | 待办 | 2026-12-17 | 阶段一移除 `finishTransient`；设备忙/队列满被缓存 10 分钟，同 requestId 重试回放失败；后续恢复瞬态失败可重试 |


### T1 command.ack traceId 未挂到父 span

- 现象：`go test ./api/...` 运行 `TestCommandSyncTracingChain` 时偶发失败，`command.ack` span 的 traceId 为随机值，不是请求 `traceparent` 的 traceId（例如 `want 4bf92f3577b34da6a3ce929d0e0e4736`）。
- 复现：`go test ./api/... -count=10` 可复现；单测单独运行 `go test ./api/... -run TestCommandSyncTracingChain -count=10` 通过。
- 对照：HEAD 原版 `git archive HEAD` 后在同一环境执行 `go test ./api/... -count=10` 同样复现；与 2026-12-15 暂存区热更新改动无关。
- 影响：sync 命令的 `command.ack` span 偶发未挂到请求父 span；根因未定位。
- 来源会话：`ses_d86c0b7a5ffeDOerNgupfFeEIk`。

### T2 position 已知缺陷（覆写残留 / 同毫秒跳过）

- 目标：记录 rbEdgeServer position 文件读写链路的两个已知缺陷，明确触发条件、影响与验收标准；缺陷不写成测试契约，测试只验证正确行为。
- 当前处置（2026-10-24）：删除两个断言 bug 行为的测试，缺陷保留；当前不排期，触发条件出现时重新评估。
- blocker：待原子写优化 / position 改用 id（当前不排期）。

#### 缺陷与证据

| # | 缺陷 | 触发条件 | 影响 | 证据 |
|---|---|---|---|---|
| 1 | SavePosition 未 Truncate | 短值覆写长值（如 13 位毫秒时间戳 → 1 位） | 文件残留旧字节，ReadPosition 读到拼接值 717920000000 而非 0 | `storage/storage.go:361` 用 Seek + Fprint；复现：先写 1717920000000，再写 0，文件内容为 `0717920000000` |
| 2 | 同毫秒分页跳过 | 同一毫秒内记录 > 100 条 | 第一批取 100 条并推进 position；第二批 `WHERE created_at > position` 严格大于，剩余记录永久丢失 | `storage/storage.go` Read 的严格大于 + LIMIT 100；复现：同毫秒插入 150 条，第二次 Read 返回 0 条 |

历史锚点：

- 原 `TestSavePosition_KnownBug_覆写残留`、`TestRead_KnownBug_同毫秒LIMIT跳过`（2026-10-24 删除，复现场景见上表）。
- 归档 openspec `2026-06-18-influxdb-to-opengauss-migration/tasks.md:59,104` 曾引用 `需求分析.md` 风险1/附录 B.1.3；该文件已不存在。

#### 决策台账

- D1（2026-10-24，采纳）缺陷登记而非测试固化：依据是断言 bug 行为的测试通过等于把缺陷合法化，修复时测试反而变红；不保留 `*_KnownBug_*` 测试，也不使用 `t.Skip`；失效条件为缺陷修复后本条目转「已完成」并补正确行为的回归测试。

#### 验收标准

| 缺陷 | 验收标准 |
|---|---|
| 覆写残留 | 短值覆写长值后文件无残留，ReadPosition 读回新值 |
| 同毫秒跳过 | position 改 id 后，同毫秒 >100 条记录不丢失 |

#### 遗留 / 下一步

- 原子写（临时文件 + rename）修复覆写残留；修复后补 `TestSavePosition_覆写无残留`。
- position 改用 id 修复同毫秒跳过；修复后补同毫秒分页回归用例。
- 每次版本 review 时检查上述触发条件是否出现。

### T3 边缘控制回执异常：同设备 ACK 覆盖

- 摘要：网关同一子设备只保留一个 pending，同设备并发会 ACK 覆盖（A 无回执、B 双回执）；边缘采用同设备单飞规避，网关固件修仍是根治方向。12/03 规则链测试自触发不纳入。
- 需求详情（目标/验收、方案决策、证据链、实施现状与边界）见需求文档：[边缘控制回执异常：同设备 ACK 覆盖](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md)。
- 2026-12-16 更新：工作区已完成设备状态机合并重构（未提交、未部署）；网关 `requestId` 不去重已实测，非幂等命令重试风险仍在，详见 [需求文档](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md) 与 [网关设备文档](网关设备-CE18ADB08289.md)。
- 2026-12-22 更新：需求分析按 R1–R8 重写并定阶段一口径（覆盖仅 `CommandDispatcher` 控制 API、同网关同设备；ACK 超时不重试、保留 publishWithRetry 风险边界 D9；阶段一不加 cooldown；async 最终结果保持现状；统一网关级 250ms + 测试环境观察）；方案台账移除废弃项、阶段二/暂缓事项后移并重编号 D1–D11，实施现状按 `deviceLane`/`ringQueue` 校正。详见 [需求文档](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md)。

### T4 网关下行 QoS 不一致（边缘 QoS1 / 网关日志 QoS0）

#### 当前理解

- 边缘发布命令时使用 QoS1：`rbEdgeServer.go` 的 publisher 设置 `Qos: 1`；`localEmqxClient/rule_job.go` 也设置 `mqttMessageP0.Qos = 1`。
- MQTT 的投递 QoS = `min(发布 QoS, 订阅 QoS)`。本次 EMQX client trace 已直接看到实际投递是 `PUBLISH(Q1, PacketId=941/942)`，网关回了 `PUBACK`；说明网关订阅和 broker 投递都是 QoS1，没有降级。
- 网关日志的 `[comm_mqtt.c:338] pub, qos: 0` **不是** MQTT PUBLISH 的 QoS；PUBACK 报文固定头 QoS 位本来就是 0，也不能拿来判断。更像是网关日志字段/打印值的问题。
- EMQX `subscriptions list` 显示 `qos:1`，和 trace 一致。
- 网关日志里的 `[comm_mqtt.c:205] puback, packet id: …` 是网关**上行**报文的回执；下行 QoS1 PUBLISH 的 PUBACK 在 trace 里是 `PUBACK(Q0, PacketId=941/942)`（PUBACK 本身固定头 QoS0）。
- 这个问题**不是** 12/05/12/07 回执覆盖的根因：第一条命令已经到了网关并发出 BLE mesh 帧；丢的是业务回执的 requestId 归属。QoS 本身没有降级。

#### 想法与线索

- 实际投递 QoS1 已由 trace 确认；剩下要解释的是：网关日志为什么把收到的 QoS1 命令打印成 `qos: 0`。
- 可能原因：
  1. `comm_mqtt.c:338` 打印的不是报文 QoS，而是网关自己的配置/默认值；
  2. 打印的是网关准备用于回执/上报的 QoS，而不是收到的 PUBLISH QoS；
  3. 日志字段本身有 bug。
- 不再需要改网关订阅 QoS；QoS1 已经生效。
- 边缘的 `mqtt.publish return` 很快，是 broker 给边缘的 PUBACK，不是网关的回执。

#### 决策候选

- D1（当前）：已解释——实际投递 QoS1；`qos: 0` 是网关日志字段问题；暂不处理，只记录。
- D2：后续如果要抠网关日志字段，再看网关源码/日志；不影响控制链路。
- D3：不需要把网关订阅改成 QoS1；它本来就是 QoS1。
- D4：不改。

#### 证据·代码位置

Edge 发布 QoS1：

- `rbEdgeServer.go`：`localEmqxClient.PublicReturnMsgLocal(&data.EmqxMessage{ ... Qos: 1 ... })`
- `localEmqxClient/rule_job.go`：`mqttMessageP0.Qos = 1`

Gateway log（代表性片段）：

```text
20261207 03:40:10.393 ... [comm_mqtt.c:338] pub, qos: 0, topic: v1/gateway/CE18ADB08289/attributes
20261207 03:40:10.698 ... [comm_mqtt.c:338] pub, qos: 0, topic: v1/gateway/CE18ADB08289/attributes
20261207 03:40:10.715 ... [comm_mqtt.c:1348] device_name CE18ADB08289 report success, ... id=16c00d1d...
```

EMQX：

```text
Client(CE18ADB08289, ..., subscriptions=2, inflight=0, ... connected=true)
CE18ADB08289 -> topic:v1/gateway/CE18ADB08289/attributes qos:1
```

EMQX client trace（15:20:00）：

```text
2026-12-07T15:20:00.532276+08:00 [MQTT] ... mqtt_packet_sent, packet: PUBLISH(Q1, ..., Topic=v1/gateway/CE18ADB08289/attributes, PacketId=941, Payload=...id=c4792ded...)
2026-12-07T15:20:00.534869+08:00 [MQTT] ... mqtt_packet_received, packet: PUBACK(Q0, ..., PacketId=941, ReasonCode=0)
2026-12-07T15:20:00.831151+08:00 [MQTT] ... mqtt_packet_sent, packet: PUBLISH(Q1, ..., PacketId=942, Payload=...id=0438d742...)
2026-12-07T15:20:00.832685+08:00 [MQTT] ... mqtt_packet_received, packet: PUBACK(Q0, ..., PacketId=942, ReasonCode=0)
```

关联：

- 根因见 T3：实际投递 Q1 已确认，回执覆盖与 QoS 无关。
- 网关日志：`log0.txt` / `log1.txt` / `log2.txt`；配置 `cfg.tar.gz`。

#### 待验证

- 网关源码/日志里 `comm_mqtt.c:338` 的 `qos` 字段语义：为什么收到的 QoS1 命令被打印成 0。
- 如果后续要彻底解释该字段，再看网关固件；不影响实际投递 QoS1，也不影响本次回执覆盖结论。

#### 来源

- 当前会话：`ses_db0c6cbb1ffeVDNVG6jv7ta56Z`；
- 12/07 复核会话：`ses_db1f7489affer5zCKM2PKmISlU`；
- 网关日志：`log0.txt`、`log1.txt`、`log2.txt`；
- EMQX trace：`gw_ce18.trace`（client）、`ack_ce18.trace`（response topic），2026-12-07 14:55–16:21；
- EMQX：`emqx ctl clients show CE18ADB08289`、`emqx ctl subscriptions list`；
- 关联：本文 T3。

### T5 P0-A：vd 写路径移出设备锁（单 writer + rename）

#### 目标

消除慢链 P0 放大器：`UpdateVisualDeviceData` 在设备写锁内同步 `writeVisualdevice`（`O_RDWR|O_CREATE|O_TRUNC` 原地写，`visualdevice/visualdevice.go:116`）。eMMC 卡 0.7–2s 时同设备所有 lookup（`GetVisualDevicesDto` RLock）排队，上行 `rulego.send` 与下行 `ruledata.consume` 同被堵。直接证据：11-15 04:44 `writeVisualdevice` 的 `openat` 持锁栈、11-10 `write_ms 736–2078`；触发事件：11-24 12:01 C144 等锁 3.4s（满足 D15 升级条件"任一次 ≥1s"）。

P0-A 只做这一个放大器。非目标：磁盘/DB 本身慢、锁内 SSE/Alert/Heart/状态日志、RuleServer 可用性（11-26 connection refused，独立问题）、positionMu、网关离线全表加锁、newVisualDevice 并发首建（P2-6）。

#### 方案（v2.1，2026-11-30 定稿）

> 协作模式（D6）：**实现与测试代码全部由用户手写**；AI 只答疑（Go 语义/代码位置/行为核对）、协议对照、diff 审核、跑测试与验收。本文只记协议，不记实现代码。

##### 定义

```text
数据路径（设备锁内）：改内存 + marshal + 置槽 slots[设备名]=字节 + 入脏集合
刷新/新建（锁外）：字节来自远程 JSON，只置槽 + 入脏集合（都在 w.mu 下）
锁外（writer）：进程级单 goroutine，写 vd/tmp/设备名 → rename 成 vd/设备名
锁序恒定单向：设备锁 → w.mu；writer 只拿 w.mu，不碰设备锁（无环）
```

writer 状态 = 一个小互斥锁 + 脏设备集合（`map[设备名]struct{}`，天然去重）+ 槽位（`map[设备名][]byte`，按设备名挂 writer 名下，不挂设备对象）+ 谓词等待。

##### 协议四要点（实现形态可换，要点不可换）

1. 置槽 / 入脏集合只在 writer 自己的互斥锁下；
2. 整批换走（dirty + slots 同时换新 map），写盘期间不持任何锁；
3. 按谓词等待（`sync.Cond`；若用 notify channel 必须带 1 缓冲 + 非阻塞发送——裸 `for range <-notify` 有丢唤醒陷阱：writer 忙碌期间信号走 default 丢失，写完直接睡会漏掉脏集合里的活）；
4. 写完一批先回查集合、空才睡。

##### 单 writer 而非 per-device writer（D1）

eMMC 单物理盘；11-15 现场证据（vd `openat`、Nacos 3.9KB `openat`、`SavePosition` `write` 同窗卡）表明卡顿是文件系统级——多 writer 的"并发写"在瓶颈处本来就是串行。per-device 的真实代价是 goroutine 生灭管理，不是 64 个 G 本身。单 writer：同设备保序天然成立；跨设备文件写串行但不阻塞任何东西（lookup 等锁内 CPU，不等文件）。

##### 三个写入口（统一走 writer）

| 入口 | 位置 | 规则 |
|---|---|---|
| 数据消息 | `visualdevice.go:116` | 设备锁内置槽（**else 分支，Tsl 正常时**；置槽留在锁内紧跟 marshal，保证文件=最后一次锁内快照） |
| 24h 刷新 | `visualdevice.go:711` | 直接遍历 vdList 置槽（一页 10 台）；**红线：禁止复用 `updateVisualdevice:748` 的 Range 全表骨架**（64×10=640 次锁，会把 P1 拆掉的"全表加锁"装回来；内存更新部分维持现状） |
| 新建设备 | `visualdevice.go:581` | 置槽保持在 cache `Store` 之前（与现状 writeVisualdevice 位置一致，避免旧字节覆盖 Store 之后的新数据发布） |

##### 删除语义（`visualdevice.go:113`，定稿）

- Tsl 异常分支原样：Delete cache、不置槽；槽位按设备名挂 writer 名下，**Delete 对 writer 完全透明**；
- 坏 Tsl 循环（删 → newVisualDevice 远程取 → 置槽 → Store → 再删）是既有行为（P2-6 一族），不修不恶化；
- Tsl"生下来就定"（`newVisualDevice:588` / 刷新 `:761` 都只在远程 Tsl 有效时才 UpdateTsl）→"置槽后对象被删"只剩理论可能；防御性默认 pending 字节照写（文件=重建源，生产代码从不删 vd 文件，现状"文件不因删除回滚"语义保持）。

##### 解决了什么

| 问题 | 现状 | 新方案后 |
|---|---|---|
| lookup 等文件 I/O | 等设备锁，锁内 `O_TRUNC+Write` | 锁内不再写文件，只等内存+槽位（仍有 SetLastData 解析、marshal 的锁内 CPU 和状态切换 LogInfo，见「没解决」） |
| 50 worker 被慢盘占住 | 每条数据消息同步写文件（`dispatcher.go:11` maxWorker=50，`worker.go:39-43` Do 返回才归还槽位） | 文件写移入 writer 不占 worker；⚠️ worker 仍会被锁内 SSE（上限 2s）和 DB INSERT（11-24 实测 6.5s）占用——"不占"仅对文件写成立 |
| 同设备并发写交错 | 数据路径（锁内）vs 刷新 `:711`/新建 `:581`（锁外）vs 并发首建（P2-6），可能交错/旧覆盖新；数据路径内部同设备写已被设备锁串行 | 单 writer 顺序写：同设备文件写串行，文件=最后一次锁内 marshal；不保证按消息到达顺序（现状亦然，非回归） |
| 崩溃留空/半截文件 | `O_TRUNC` 原地写，crash 可能空/半截 | 临时文件+rename，最终文件始终是旧/新完整版本 |
| 坏文件导致设备被跳过 | 启动 Unmarshal 失败跳过，下条数据远程重建 | 文件不会坏，不再触发"跳过→远程重建" |
| 读者半截读 | 读者不加锁（`loadVDFromFile`、`newVisualDevice:539-550`） | 读者看到旧/新完整文件 |
| 写放大 | 每条数据写一次 vd | 脏集合去重：同设备突发 N 条只写 1 次（最新）；marshal 次数不减 |
| 24h 刷新/新建与数据路径并发写 | 三调用点各自直接写 | 统一走 writer，同设备串行 |

##### 没解决什么

| 没解决 | 说明 |
|---|---|
| 磁盘本身慢 | writer 仍写同一块 eMMC；0.7–2s I/O 卡顿还在，只是不再阻塞 lookup |
| 异步丢最新快照 | publish 后、写完前 crash 丢最新一条；SIGTERM flush 只救计划内重启 |
| 断电持久性 | 无 fsync 断电仍可能丢新文件/rename（ext4 `auto_da_alloc` 有缓解非保证） |
| 锁内其它 I/O | 状态 LogInfo（D4 暂不动）、SSE/endpoint（上限 2s）、DeviceAlert 回调、Heart 日志仍在锁内；**频率低于数据写，单次幅度不减**（同一块盘的卡顿同样卡 lumberjack） |
| 锁内 CPU | `SetLastData`、`json.Marshal` 仍在锁内 |
| Storage/DB 超时 | 11-24 `iot_message` INSERT 6.5s 是 DB/磁盘问题；DB 写同样占 worker |
| RuleServer 连接问题 | 11-26 connection refused ×12，独立问题 |
| newVisualDevice 并发首次创建 | TODO P2-6 未做 |
| 24h 刷新写入源 | 仍写远程 JSON（`updateDevcieVdtoFromRemote:706` marshal 远程 vdList），可能较旧 lastdata 覆盖 |
| 网关离线全表加锁 | `UpdateVisualDeviceOnlineState:388-399` Range 全设备逐个写锁+锁内 LogInfo（TODO P1-3） |
| positionMu 写文件 | `storage.SavePosition:301-316` 仍在 mutex 内写盘（TODO P2） |
| 外部消费者/临时文件 | 外部脚本是否读 `vd/` 待查；枚举 `vd/*` 会把 `tmp` 当条目 |
| Go data race | 本来就不是；rename 解决的是文件级半截读 |

##### 实施注意

- G4 红线（见入口表）；
- G1（P3）：启动清一次 `vd/tmp/`（纯卫生：vd 在容器内 overlayfs → /userdata ext4 41%，固定 tmp 名残留上界 ~64×3KB≈200KB，与 `/` 85% 无关）；
- G6：`/mnt/d` 是 9p/Windows 盘，rename 覆盖语义与 Linux 不同，rename 测试结论以 Linux 侧为准（生产 overlayfs/ext4 原子性成立）。

#### 验收标准

1. 在第 5 级写失败测试（TDD，仓宪法；D8 已把该集成红测试后置）：注入慢写（阻塞 writer 或 fake 慢盘），断言 `GetVisualDevicesDto` 100ms 内返回；
2. `go test ./visualdevice ./worker ./localEmqxClient` 全绿；
3. crash 重启：旧文件完整、`vd/tmp` 有残留、清理后正常；
4. 丢唤醒：writer 忙碌时 publish，写完当前批后无需新消息即落盘；
5. 删除循环：坏 Tsl 设备消息序列后 goroutine 数不增长；
6. 部署后（现场 192.168.0.77）：不再出现文件写型 ≥200ms 慢链（`visualdevice.get` / `rulego.send`）。

#### 决策台账

- **D1 单 writer（2026-11-30）**：eMMC 单盘 + 文件系统级卡顿证据（11-15）；替代慢链会话 1631 轮方案 A 的 per-device writer。被否：per-device（goroutine 生灭管理代价）、固定 N 分片（64 设备规模过度工程）。
- **D2 槽位/脏集合挂 writer 名下**（互斥锁保护，不挂设备对象）：`visualdevice.go:113` 的 Delete 对 writer 透明；G2（writer 生命周期）塌缩为"SIGTERM 退出 flush"。
- **D3 rename + `vd/tmp/`，无 fsync**：对应 TODO-lock-optimization P2-7 的弱化版；断电丢新文件记入「没解决」。
- **D4 状态日志 LogInfo 暂不动**（继承慢链取证会话决策）。
- **D5 pending 字节在设备删除后照写**：防御性默认，与现状"文件不因删除回滚、文件=重建源"语义一致。
- **D6 协作模式（2026-11-30，用户拍板）**：用户手写全部实现与测试代码以锻炼编码能力；AI 只答疑、协议对照、diff 审核（code-review 流程）、跑测试与验收清单，**不产出实现代码**。
- **D7 审核修正已落入本文两张表**（2026-11-30 方案审核）：F1"11-24 场景会消失"降级为"文件写份额消失"（该事件含疑似 0.77s SSE 份额，P0-A 后 0.5–2s 级事件仍可复现）；F2 残余锁内 I/O 频率降、幅度不减；F3 并发写交错归因修正为锁外入口/并发首建；F4 worker 行加 SSE/DB 限定。G1 降 P3、G2 塌缩、G3 并入协议四要点、G4 升红线、G5 进「没解决」、G6/G7 进实施注意与验收。
- **D8 阶梯执行顺序（2026-11-30，用户拍板）**：实现按 7 级阶梯推进，"慢写不阻塞 lookup"的集成红测试从第一步后置到第 5 级（彼时缝/fake/writer 均已就位，只剩组装）；TDD 粒度不变——每个小行为仍先红后绿。起因：并发缝合点测试作为第一步难度过高，调整起点保持练习可行。
- **D9 显式初始化拆分（2026-12-05，用户拍板）**：删除 `init()` 的本地加载/5 秒延迟/后台循环，拆为 `LoadFromLocalFile`（同步、目录级 fail-fast、单文件解析失败跳过）、`StartRefreshLoop(ctx)`、`StartHeartbeat(ctx)`、`SyncAlertsOnce`（内部同步，main 用 `go` 调用）。起因：init 异步加载会与测试抢 cache、改全局 vd 目录会触发 data race，导致 `Test_UpdateVisualDeviceData` 偶发失败（约 1/20）。启动链：`LoadFromLocalFile` 在 web/worker/MQTT 之前；`StartHeartbeat` 在 `endPointClient.ConnectEndPoint()` 之后；`storage.StartCleanupLoop` 改用 `appCtx`。
- **D10 测试基建（2026-12-05）**：`getTsl()` 改为复合字面量（删除 array2 死代码，JSON 等价验证）；`Test_UpdateVisualDeviceData` 改按需 builder + `t.TempDir()` + 语义断言 + vd 落盘断言；新增 `LoadFromLocalFile` 成功/失败用例。D6 协作模式不变（P0-A writer 实现仍由用户手写）；本次测试基建与启动链接线由 AI 代改、用户 review。

#### 进展记录

##### 2026-12-05 — init 拆分与测试基建

- `init()` 删除，显式入口：`LoadFromLocalFile() error`、`StartRefreshLoop(ctx)`、`StartHeartbeat(ctx)`、`SyncAlertsOnce()`。
- 加载顺序修正为 vd → alert；目录创建/读取错误 fail-fast，单文件解析失败跳过（保持“坏文件下条数据远程重建”）。
- 启动链接线：本地加载在 Web/Worker/MQTT 之前；心跳在 endpoint 之后；24h 刷新与首次 alert 同步异步；`storage.StartCleanupLoop` 使用 `appCtx`，SIGTERM 取消。
- 测试：`getTsl()` 复合字面量重构（array2 死代码删除，JSON 等价验证）；`Test_UpdateVisualDeviceData` 改按需 setup + 临时目录 + 语义/落盘断言；新增 `LoadFromLocalFile` 成功/失败用例。
- 验证：`go test ./... -run '^$'`、相关用例与 `-race` 通过；`Test_testlock*` 等仍因 Windows 配置路径在 Linux 失败（存量环境问题，不是本次引入）。

#### 结果

进行中。方案 v2.1 已定稿；2026-12-05 完成 init 拆分、启动链接线与测试基建。P0-A writer 生产实现仍未开始（`visualdevice/vd_writer.go` 仅 9 行骨架）。

#### 遗留·下一步

1. 下周用户按 TDD 手写 P0-A 实现，从阶梯第 1 级开始（D8）：0 读测试热身已完成（`getTsl` 重构 + 按需测试基建）→ 1 首条手写测试 → 2 tmp+rename 纯函数 red→green → 3 writer 状态逻辑（无协程）→ 4 writer 协程循环 → 5 三入口接入 + "慢写不阻塞 lookup" 集成测试 → 6 SIGTERM flush + `vd/tmp` 清理 + 全量 go test；
2. 配速约定：一次只做一级，AI 只给当级目标与提示（不给代码），做完对照再进下一级；
3. AI 陪跑：协议对照 / diff review / 跑验收标准 1–5；
4. 完成后：本任务转已完成归档；慢链取证 note 补 11-24～11-30 时间线与实施结果（另行授权）；
5. 部署验证（验收标准 6）后视情况收口 D15 观察期。

#### 来源

- 方案讨论与定稿：opencode 会话「慢链取证任务进度」`ses_df9765eabffecFHFe4rVq8dAlp`（11-24/11-26 取证、阻塞点索引 #1–#11、方案 A/B/C 对比、v2→v2.1 审核与单 writer 讨论）。
- 方案审核与 D7：opencode 会话「审核 vd 文件写方案 P0-A」`ses_dd5ae4a81ffeDN6HFczPcd3FkD`（11-30，F1–F4/G1–G7 修正、v2.1 定稿、D8）。
- 实施陪跑与拆分：opencode 会话「审核 vd 文件方案 P0-A」`ses_dbbe0f99effeYj7uxWl43FTJrt`（12-05，getTsl 重构、init 拆分、启动链接线、测试基建）。
- 取证与 P0 定义：`tracking/rulego-send-ruleserver-慢链取证.md`（11-15 04:44 `openat` 持锁栈、11-10 `write_ms 736–2078`、D14/D15；其内容截至 11-23，11-24 后证据在上述会话）。
- 代码（v1.10.0 `d9ed6ec`）：`visualdevice/visualdevice.go`（`UpdateVisualDeviceData:81-145`、`SendDeviceStateChangeSSEEvent:148-193`、`UpdateVisualDeviceOnlineState:365-402`、`GetVisualDevicesDto:406-432`、`VisualdeviceHeart:496-520`、`newVisualDevice:522-605`、`updateDevcieVdtoFromRemote:687-771`、`loadVDFromFile:823-872`、`writeVisualdevice:874-910`）、`visualdevice/alert.go:10-25`、`worker/worker.go:30-51`、`worker/dispatcher.go:8-16`、`worker/updateVisualDevice.go`、`storage/storage.go:297-334`、`visualdevice/TODO-lock-optimization.md`（P0 / P2-6 / P2-7 编号来源）。
- 现场：192.168.0.77 容器 rbedge v1.10.0；vd 目录容器内 `/usr/local/edgeserver/vd`（64 文件/199K，overlayfs → /userdata ext4 41%）；`/` 85% 为另一挂载点，与本任务无关。

### T6 控制 API 瞬态失败幂等回放（阶段一暂缓）

- 背景：阶段一移除 `finishTransient` 优化；API 幂等表现在把 `40902 设备忙` / `42900 队列满` 也按普通结果缓存 10 分钟（`commandIdempotencyTTL`）。
- 影响：同 `requestId`、同内容重试会直接回放缓存的失败结果，不会重新执行；需换新 `requestId` 或等 10 分钟淘汰后才能重试。
- 待做：后续恢复瞬态失败语义——当前等待者可拿到失败结果，但下一次同 `requestId` 请求允许重新执行（原 `transient` 标记 + `begin` 淘汰方案或等价实现），并补回归测试（原 `TestIdempotencyStore_TransientNotReplayed` 已移除）。
- 关联：需求文档 [边缘控制回执异常：同设备 ACK 覆盖](rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md) D6；阶段一暂不做。


## 相关 tracking 文档

- [rulego.send ruleserver 慢链取证](rulego-send-ruleserver-慢链取证.md)

## 来源

- 2026-12-15：`ses_d86c0b7a5ffeDOerNgupfFeEIk`（rbEdge 暂存区热更新改动本地模拟测试）
- 原 `tracking/position已知缺陷.md`（2026-10-24，内容已并入 T2，原文档删除）
- 原 `tracking/边缘控制回执异常-同设备ACK覆盖.md`（2026-12-07，内容已并入 T3，原文档删除）
- 原 `tracking/网关下行QoS不一致-2026-12-07.md`（2026-12-07，内容已并入 T4，原文档删除）
- 原 `tracking/P0A-vd写路径单writer.md`（2026-11-30，内容已并入 T5，原文档删除）