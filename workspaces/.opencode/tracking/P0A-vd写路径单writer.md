---
title: P0-A：vd 写路径移出设备锁（单 writer + rename）
type: task
topic: rbedge-vd-write-path
status: 进行中
date: 2026-11-30
updated: 2026-12-05
repo: rbEdgeServer
summary: 锁内 marshal+置槽，锁外单 writer 写 vd/tmp 再 rename；方案 v2.1 定稿，12-05 完成 init 拆分与测试基建，实现待手写
template: task-v2
tags: [performance]
---

# P0-A：vd 写路径移出设备锁（单 writer + rename）

## 目标

消除慢链 P0 放大器：`UpdateVisualDeviceData` 在设备写锁内同步 `writeVisualdevice`（`O_RDWR|O_CREATE|O_TRUNC` 原地写，`visualdevice/visualdevice.go:116`）。eMMC 卡 0.7–2s 时同设备所有 lookup（`GetVisualDevicesDto` RLock）排队，上行 `rulego.send` 与下行 `ruledata.consume` 同被堵。直接证据：11-15 04:44 `writeVisualdevice` 的 `openat` 持锁栈、11-10 `write_ms 736–2078`；触发事件：11-24 12:01 C144 等锁 3.4s（满足 D15 升级条件"任一次 ≥1s"）。

P0-A 只做这一个放大器。非目标：磁盘/DB 本身慢、锁内 SSE/Alert/Heart/状态日志、RuleServer 可用性（11-26 connection refused，独立问题）、positionMu、网关离线全表加锁、newVisualDevice 并发首建（P2-6）。

## 方案（v2.1，2026-11-30 定稿）

> 协作模式（D6）：**实现与测试代码全部由用户手写**；AI 只答疑（Go 语义/代码位置/行为核对）、协议对照、diff 审核、跑测试与验收。本文只记协议，不记实现代码。

### 定义

```text
数据路径（设备锁内）：改内存 + marshal + 置槽 slots[设备名]=字节 + 入脏集合
刷新/新建（锁外）：字节来自远程 JSON，只置槽 + 入脏集合（都在 w.mu 下）
锁外（writer）：进程级单 goroutine，写 vd/tmp/设备名 → rename 成 vd/设备名
锁序恒定单向：设备锁 → w.mu；writer 只拿 w.mu，不碰设备锁（无环）
```

writer 状态 = 一个小互斥锁 + 脏设备集合（`map[设备名]struct{}`，天然去重）+ 槽位（`map[设备名][]byte`，按设备名挂 writer 名下，不挂设备对象）+ 谓词等待。

### 协议四要点（实现形态可换，要点不可换）

1. 置槽 / 入脏集合只在 writer 自己的互斥锁下；
2. 整批换走（dirty + slots 同时换新 map），写盘期间不持任何锁；
3. 按谓词等待（`sync.Cond`；若用 notify channel 必须带 1 缓冲 + 非阻塞发送——裸 `for range <-notify` 有丢唤醒陷阱：writer 忙碌期间信号走 default 丢失，写完直接睡会漏掉脏集合里的活）；
4. 写完一批先回查集合、空才睡。

### 单 writer 而非 per-device writer（D1）

eMMC 单物理盘；11-15 现场证据（vd `openat`、Nacos 3.9KB `openat`、`SavePosition` `write` 同窗卡）表明卡顿是文件系统级——多 writer 的"并发写"在瓶颈处本来就是串行。per-device 的真实代价是 goroutine 生灭管理，不是 64 个 G 本身。单 writer：同设备保序天然成立；跨设备文件写串行但不阻塞任何东西（lookup 等锁内 CPU，不等文件）。

### 三个写入口（统一走 writer）

| 入口 | 位置 | 规则 |
|---|---|---|
| 数据消息 | `visualdevice.go:116` | 设备锁内置槽（**else 分支，Tsl 正常时**；置槽留在锁内紧跟 marshal，保证文件=最后一次锁内快照） |
| 24h 刷新 | `visualdevice.go:711` | 直接遍历 vdList 置槽（一页 10 台）；**红线：禁止复用 `updateVisualdevice:748` 的 Range 全表骨架**（64×10=640 次锁，会把 P1 拆掉的"全表加锁"装回来；内存更新部分维持现状） |
| 新建设备 | `visualdevice.go:581` | 置槽保持在 cache `Store` 之前（与现状 writeVisualdevice 位置一致，避免旧字节覆盖 Store 之后的新数据发布） |

### 删除语义（`visualdevice.go:113`，定稿）

- Tsl 异常分支原样：Delete cache、不置槽；槽位按设备名挂 writer 名下，**Delete 对 writer 完全透明**；
- 坏 Tsl 循环（删 → newVisualDevice 远程取 → 置槽 → Store → 再删）是既有行为（P2-6 一族），不修不恶化；
- Tsl"生下来就定"（`newVisualDevice:588` / 刷新 `:761` 都只在远程 Tsl 有效时才 UpdateTsl）→"置槽后对象被删"只剩理论可能；防御性默认 pending 字节照写（文件=重建源，生产代码从不删 vd 文件，现状"文件不因删除回滚"语义保持）。

### 解决了什么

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

### 没解决什么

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

### 实施注意

- G4 红线（见入口表）；
- G1（P3）：启动清一次 `vd/tmp/`（纯卫生：vd 在容器内 overlayfs → /userdata ext4 41%，固定 tmp 名残留上界 ~64×3KB≈200KB，与 `/` 85% 无关）；
- G6：`/mnt/d` 是 9p/Windows 盘，rename 覆盖语义与 Linux 不同，rename 测试结论以 Linux 侧为准（生产 overlayfs/ext4 原子性成立）。

## 验收标准

1. 在第 5 级写失败测试（TDD，仓宪法；D8 已把该集成红测试后置）：注入慢写（阻塞 writer 或 fake 慢盘），断言 `GetVisualDevicesDto` 100ms 内返回；
2. `go test ./visualdevice ./worker ./localEmqxClient` 全绿；
3. crash 重启：旧文件完整、`vd/tmp` 有残留、清理后正常；
4. 丢唤醒：writer 忙碌时 publish，写完当前批后无需新消息即落盘；
5. 删除循环：坏 Tsl 设备消息序列后 goroutine 数不增长；
6. 部署后（现场 192.168.0.77）：不再出现文件写型 ≥200ms 慢链（`visualdevice.get` / `rulego.send`）。

## 决策台账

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

## 进展记录

### 2026-12-05 — init 拆分与测试基建

- `init()` 删除，显式入口：`LoadFromLocalFile() error`、`StartRefreshLoop(ctx)`、`StartHeartbeat(ctx)`、`SyncAlertsOnce()`。
- 加载顺序修正为 vd → alert；目录创建/读取错误 fail-fast，单文件解析失败跳过（保持“坏文件下条数据远程重建”）。
- 启动链接线：本地加载在 Web/Worker/MQTT 之前；心跳在 endpoint 之后；24h 刷新与首次 alert 同步异步；`storage.StartCleanupLoop` 使用 `appCtx`，SIGTERM 取消。
- 测试：`getTsl()` 复合字面量重构（array2 死代码删除，JSON 等价验证）；`Test_UpdateVisualDeviceData` 改按需 setup + 临时目录 + 语义/落盘断言；新增 `LoadFromLocalFile` 成功/失败用例。
- 验证：`go test ./... -run '^$'`、相关用例与 `-race` 通过；`Test_testlock*` 等仍因 Windows 配置路径在 Linux 失败（存量环境问题，不是本次引入）。

## 结果

进行中。方案 v2.1 已定稿；2026-12-05 完成 init 拆分、启动链接线与测试基建。P0-A writer 生产实现仍未开始（`visualdevice/vd_writer.go` 仅 9 行骨架）。

## 遗留·下一步

1. 下周用户按 TDD 手写 P0-A 实现，从阶梯第 1 级开始（D8）：0 读测试热身已完成（`getTsl` 重构 + 按需测试基建）→ 1 首条手写测试 → 2 tmp+rename 纯函数 red→green → 3 writer 状态逻辑（无协程）→ 4 writer 协程循环 → 5 三入口接入 + "慢写不阻塞 lookup" 集成测试 → 6 SIGTERM flush + `vd/tmp` 清理 + 全量 go test；
2. 配速约定：一次只做一级，AI 只给当级目标与提示（不给代码），做完对照再进下一级；
3. AI 陪跑：协议对照 / diff review / 跑验收标准 1–5；
4. 完成后：本任务转已完成归档；慢链取证 note 补 11-24～11-30 时间线与实施结果（另行授权）；
5. 部署验证（验收标准 6）后视情况收口 D15 观察期。

## 来源

- 方案讨论与定稿：opencode 会话「慢链取证任务进度」`ses_df9765eabffecFHFe4rVq8dAlp`（11-24/11-26 取证、阻塞点索引 #1–#11、方案 A/B/C 对比、v2→v2.1 审核与单 writer 讨论）。
- 方案审核与 D7：opencode 会话「审核 vd 文件写方案 P0-A」`ses_dd5ae4a81ffeDN6HFczPcd3FkD`（11-30，F1–F4/G1–G7 修正、v2.1 定稿、D8）。
- 实施陪跑与拆分：opencode 会话「审核 vd 文件方案 P0-A」`ses_dbbe0f99effeYj7uxWl43FTJrt`（12-05，getTsl 重构、init 拆分、启动链接线、测试基建）。
- 取证与 P0 定义：`tracking/rulego-send-ruleserver-慢链取证.md`（11-15 04:44 `openat` 持锁栈、11-10 `write_ms 736–2078`、D14/D15；其内容截至 11-23，11-24 后证据在上述会话）。
- 代码（v1.10.0 `d9ed6ec`）：`visualdevice/visualdevice.go`（`UpdateVisualDeviceData:81-145`、`SendDeviceStateChangeSSEEvent:148-193`、`UpdateVisualDeviceOnlineState:365-402`、`GetVisualDevicesDto:406-432`、`VisualdeviceHeart:496-520`、`newVisualDevice:522-605`、`updateDevcieVdtoFromRemote:687-771`、`loadVDFromFile:823-872`、`writeVisualdevice:874-910`）、`visualdevice/alert.go:10-25`、`worker/worker.go:30-51`、`worker/dispatcher.go:8-16`、`worker/updateVisualDevice.go`、`storage/storage.go:297-334`、`visualdevice/TODO-lock-optimization.md`（P0 / P2-6 / P2-7 编号来源）。
- 现场：192.168.0.77 容器 rbedge v1.10.0；vd 目录容器内 `/usr/local/edgeserver/vd`（64 文件/199K，overlayfs → /userdata ext4 41%）；`/` 85% 为另一挂载点，与本任务无关。
