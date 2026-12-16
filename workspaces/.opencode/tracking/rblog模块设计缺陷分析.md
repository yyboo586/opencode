---
title: rblog 模块设计缺陷分析
type: note
topic: rblog-lock-defect
date: 2026-08-01
updated: 2026-12-16
repo: rbEdgeServer
related_repos: [rb_log_go, rblogserver]
summary: 2026-08-01 lastdata 响应不稳根因：rblog 锁设计缺陷；v0.4.0 已修复
template: note-v1
---

# rblog 模块设计缺陷分析

### 2026-08-01
- 定位 `/api/device/lastdata` 响应不稳根因：rblog 自研日志包锁设计缺陷（startA 持锁 chan send 等）；保留压测、goroutine 快照与对照实验证据。

### 2026-11-20
- `rb_log_go v0.4.0` 修复：发送移出缓存写锁（`moveOneLogData`）、HTTP 超时分层与 stdout 指标；共享包路径已迁 `z_rb/rb_log_go`。

### 2026-12-16
- 复核确认缺陷已修复；文档由 memory 转为 tracking note（未归档），以下原文保留，代码路径以现状为准。

> 触发：`/api/device/lastdata` 接口响应时间不稳定（双峰分布：90% < 1ms，5-16% ~1.4s+）。
> 纠正：lastdata 接口慢是表面现象，本质是 rblog 模块的锁设计缺陷导致级联阻塞。
> 方法：压测 + CPU profile + goroutine 阻塞快照 + 对照实验（117 可达性变化）。

## 1. rblog 架构

rblog 是 rb 自研的日志包（`/mnt/d/platform/log/`，go.mod replace `rblog => ../log`）。设计为**双写**：本地 lumberjack 文件 + 异步 HTTP 发送到 LogServer。

### 三级流水线

```
业务代码调 LogInfo/LogError/LogWarn
    ↓
Log()（http.go:226）→ logDataCache.PushBack（链表，容量10000）  ← 生产
    ↓ cacheCondSync.Signal() 唤醒
startA（http.go:89）→ 从 logDataCache.Front 取队首 → logDataChan <-  ← 中转
    ↓
startC / startD / startE（http.go:162/184/205）→ 从 logDataChan 取  ← 消费
    ↓
sendLogData（http.go:258）→ client.Do() HTTP POST 到 LogServer  ← 发送
    ↓ 失败/超时 1.5s → 丢弃
```

### 关键数据结构（`log/http.go:42-46`）

```go
var logLookRW sync.RWMutex                          // 保护 logDataCache 的锁
var logDataChan = make(chan *LogData, 10)           // 中转 channel，容量 10
var logDataCache = list.New()                       // 缓存链表，最大 10000
var maxLogdataCacheCount = 10000
var cacheCondSync = sync.NewCond(&sync.Mutex{})      // 缓存空时休眠/唤醒
```

### HTTP 客户端（`log/http.go:33-40`）

```go
var client = http.Client{
    Transport: &http.Transport{
        MaxIdleConns:        10,
        IdleConnTimeout:     120 * time.Second,
        MaxIdleConnsPerHost: 10,
    },
    Timeout: 1500 * time.Millisecond,   // ← 发送超时 1.5s
}
```

## 2. 设计缺陷定位

### 缺陷 1：startA 持锁期间做 chan send（核心缺陷）

**代码位置**：`log/http.go:89-121`

```go
func startA() {
    go func() {
        cacheLength := 0
        for {
            // ① 检查缓存是否有数据（RLock，快）
            logLookRW.RLock()
            cacheLength = logDataCache.Len()
            logLookRW.RUnlock()

            // ② 缓存空 → 等条件变量唤醒
            if cacheLength <= 0 {
                cacheCondSync.L.Lock()
                cacheCondSync.Wait()
                cacheCondSync.L.Unlock()
            }

            // ③ 取队首 + 送到 channel（★ 持写锁）
            logLookRW.Lock()                                              // 110 持写锁
            cacheItem := logDataCache.Front()
            if cacheItem == nil {
                logLookRW.Unlock()
                continue
            }
            logDataChan <- cacheItem.Value.(*logDataCacheData).LogData  // 116 ★ 持锁 chan send
            logDataCache.Remove(cacheItem)
            logLookRW.Unlock()                                           // 118 释放写锁
        }
    }()
}
```

**缺陷机制**：
- `logDataChan`（容量 10）满时，`logDataChan <-`（第 116 行）**阻塞**
- 阻塞期间 `logLookRW` 写锁**不释放**（第 110-118 行整个临界区）
- chan 满的原因：生产速度（worker 高频日志）> 消费速度（3 个消费者 × HTTP dial 黑洞，见 §3.5）

**为什么是结构性缺陷**：`chan send` 是可能阻塞的操作，不应放在持锁临界区内。应先取数据释放锁，再 chan send。

### 缺陷 2：startB 每秒持写锁遍历链表

**代码位置**：`log/http.go:123-160`

```go
func startB() {
    go func() {
        for {
            time.Sleep(time.Second * 1)   // 每秒一次
            logLookRW.Lock()              // 136 持写锁

            for {                         // 嵌套循环
                isBreak := true
                for e := logDataCache.Front(); e != nil; e = e.Next() {  // 遍历链表
                    msgItem := e.Value.(*logDataCacheData)
                    if (time.Second * time.Duration(time.Now().Unix()-(msgItem.Timestamp/1000))) >= (time.Second * 600) {
                        logDataCache.Remove(e)   // 删超时项
                        isBreak = false
                        break                    // ★ 删一个就 break，外层 for 重新遍历
                    }
                }
                if isBreak { break }
            }
            logLookRW.Unlock()          // 157 释放写锁
        }
    }()
}
```

**缺陷机制**：
- 每秒一次持**写锁**遍历整个 `logDataCache` 链表
- 删一个超时项就 `break`，外层 `for` 重新从头遍历 → 最坏 O(N×K)
- 持锁期间遍历，锁持有时长与链表大小成正比
- 加剧 `logLookRW` 竞争（与 `startA`、`Log()` 争锁）

**为什么是结构性缺陷**：清理逻辑用写锁（`Lock`）保护，但清理是独立操作，可用 `RLock` 读锁检查 + 局部删除，或用非阻塞结构。

### 缺陷 3：logLookRW 用写锁保护所有操作

**Log() 的锁使用**（`log/http.go:226-256`）：

```go
func Log(logData *LogData) {
    // ...
    logLookRW.RLock()                                       // 240 RLock 检查容量
    if logDataCache.Len() >= maxLogdataCacheCount {
        logLookRW.RUnlock()                                  // 243 满则丢弃
        return
    }
    logLookRW.RUnlock()                                      // 246

    logLookRW.Lock()                                         // 248 ★ 写锁 PushBack
    logDataCache.PushBack(&logDataCacheData{
        LogData:   logData,
        Timestamp: time.Now().UnixMilli(),
    })
    logLookRW.Unlock()                                       // 253

    cacheCondSync.Signal()
}
```

**缺陷机制**：
- `Log()` 的 `PushBack` 用 `Lock()`（写锁）
- `startA` 取数据用 `Lock()`（写锁）
- `startB` 清理用 `Lock()`（写锁）
- **三个高频路径全用写锁，互相串行化**，`logLookRW` 成全局瓶颈

**为什么是结构性缺陷**：`PushBack` 是尾部追加，可用更细粒度的锁或无锁队列（如 channel 直接当缓冲，去掉链表中间层）。

### 缺陷 4：业务层持锁期间调 rblog（级联源）

**代码位置**：`visualdevice/visualdevice.go:113-125`

```go
vDevice.Lock.Lock()                          // 113 持 vDevice 写锁
if err := vDevice.SetLastData([]byte(payload)); err != nil {
    log.LogWarn(...)                          // 115
}
writeVisualdevice(...)                        // 116 ★ 持锁期间调 writeVisualdevice
vDevice.Lock.Unlock()                        // 125 释放写锁
```

**writeVisualdevice 内部**（`visualdevice.go:849`）：

```go
log.LogInfo("写入本地 vd 成功 device: " + ...)  // 849 ★ 持 vDevice 写锁调 rblog
```

**缺陷机制**：
- `writeVisualdevice` 持着 `vDevice.Lock`（业务写锁）期间调 `rblog.LogInfo`
- `rblog.LogInfo` → `rblog.Log` → `logLookRW.Lock()`（缺陷 1/2 持锁不放时阻塞）
- vDevice 写锁不释放 → lastdata 的 RLock 等不到

**这是级联源**：rblog 缺陷（1/2/3）本身只影响日志性能，但通过 `writeVisualdevice` 持业务锁调 rblog，把日志锁竞争传导到业务接口。

## 3. 级联影响（实证）

### 压测数据（lastdata 接口作为验证案例）

**BEFORE**（压测 600 次）：
```
总数 600：最小 0.2ms  中位 0.84ms  P90 102ms  P95 1.44s  P99 1.46s  最大 1.48s
```

**AFTER**（压测 20000 次，对照实验）：
```
总数 20000：最小 0.4ms  中位 1.76ms  P90 1.66s  P95 2.91s  P99 5.38s  最大 14.94s
慢请求(>1s)：3308 (16.5%)
```

> ⚠️ **结论修正（08-01 晚）**："117 可达后更差"不能证明任何东西——两个混杂变量：
> 1. 压测规模 600 vs 20000 次（33 倍），慢请求绝对数必然更多
> 2. 改变的可达性端口是 **8008（license）**，日志服务是 **18008**（nacos `log-server` 配置实测），后者从未恢复，一直是黑洞（见 §3.5）——两个实验中日志链路状态根本没变
> 因此"推翻 LogServer 假设"的表述作废；正确结论是：**日志链路结构性黑洞（18008 不可达）导致消费≈0，rblog 锁缺陷在低消费率下必然级联**。

### goroutine 阻塞快照（三次一致验证）

| 快照 | QueryLastdata 卡住 | RLock 阻塞 | Mutex.Lock 阻塞 | rblog.Log 等待 |
|------|-------------------|-----------|----------------|--------------|
| BEFORE-1 | 51 | 63 | 7 | 6 |
| BEFORE-2 | 51 | 66 | 6 | 6 |
| BEFORE-3 | 50 | 59 | 3 | 12 |
| AFTER-1 | 50 | 57 | 14 | 20 |
| AFTER-2 | 52 | 75 | 5 | 10 |
| AFTER-3 | 52 | 62 | 2 | 4 |

**BEFORE/AFTER 阻塞模式几乎不变**——恰好证明日志链路（18008）在两个实验中都是黑洞，消费率从未变化；锁竞争与"117 可达性"（8008）确实无关，但无关的原因是 **18008 从未作为变量被改变过**（见 §3.5）。

### 3.5 证据补强（08-01 晚实测）：日志服务 TCP 黑洞

#### 端口探测（生产机执行）

```
ping 117.175.150.62 → 通（TTL=64，RTT 0.42-0.53ms，同局域网）
22 (SSH)     黑洞    ← SYN 被 DROP
8008(license) 通
443          通
18008(日志)  黑洞    ← SYN 被 DROP / 服务未监听
```
- 生产 LogServer 实测配置：`http://117.175.150.62:18008/save/log`（nacos `log-server`）
- 主机在线但 18008 SYN 无响应 → 白名单式防火墙 DROP 或日志服务已下线

#### 六份快照 dial 逐栈统计（goroutine 数，非行数）

| 快照 | dial 卡 TCP 握手 | 卡 1 分钟+ | 发起者 |
|---|---|---|---|
| BEFORE-1/2/3（07-31 19:22） | 184/185/186 | 103/100/127 | 全为 67/68/69 |
| AFTER-1/2/3（08-01 09:13） | 160/160/160 | 118/114/111 | 全为 67/68/69 |

- 栈顶 `net.(*netFD).connect` 卡 `WaitWrite` = **TCP 三次握手阶段**，SYN 发出后无响应；HTTP 请求从未到达应用层（不是"响应慢"，是"连接从未建立"）
- dial 目标 host 参数长度 0x14=20 字节 = `117.175.150.62:18008`，与配置吻合
- 全部由 rblog 三个消费者（67/68/69 = startC/D/E）发起，无其他组件
- 数量稳定 ≈160 非持续增长 = 系统 TCP 半连接资源动态平衡（client.Timeout 1.5s 只取消请求，不取消卡在握手的 dial，消费者循环拨号累积）

#### 慢峰时长量化关联

慢峰 1.4s ≈ `client.Timeout` 1.5s 超时周期——每次日志消费以超时失败收场，chan 每 1.5s 才腾一个位置，startA 阻塞时长与之一致。

### 完整阻塞链（goroutine 快照实证）

```
startA（goroutine 65）[chan send] 持 logLookRW.Lock() 等 logDataChan <-  http.go:110-116
  ↓ chan 满因为：生产 > 消费（3 消费者 × 18008 dial 黑洞，见 §3.5）
  ↓
startB（goroutine 66）[sync.Mutex.Lock] 等 logLookRW.Lock()            http.go:136
  ↓
writeVisualdevice 持 vDevice 写锁调 rblog.LogInfo → rblog.Log 等 logLookRW  http.go:248
  ↓
vDevice 写锁不释放                                                        visualdevice.go:113-125
  ↓
lastdata GetVisualDevicesDto RLock 等 vDevice 写锁                        visualdevice.go:398
  ↓
51 个 lastdata 请求全部卡住
```

### 双峰分布机制

| 场景 | 机制 | 响应时间 |
|------|------|---------|
| 请求到达时目标设备没被写 | RLock 直接获取 | 0.84ms（快峰，90%） |
| 请求到达时目标设备正被 writeVisualdevice 写 | RLock 等写锁，写锁等 rblog 锁 | 1.4s+（慢峰） |

**不永久卡死**：消费者（startC/D/E）没死，每消费一条 chan 腾位，startA 解除阻塞释放锁，链路恢复。周期性阻塞。

## 4. rblog 修复方案（聚焦 rblog 本身）

### P0：startA chan send 移出锁临界区

**改动**：先取数据释放锁，再 chan send

```go
// 修正
logLookRW.Lock()
cacheItem := logDataCache.Front()
if cacheItem == nil {
    logLookRW.Unlock()
    continue
}
logData := cacheItem.Value.(*logDataCacheData).LogData
logDataCache.Remove(cacheItem)
logLookRW.Unlock()                    // ★ 先释放锁

logDataChan <- logData                // ★ 再 chan send（不持锁）
```

**收益**：chan send 阻塞时不影响其他 goroutine 获取 logLookRW。消除级联阻塞根源。

**风险**：低。取-删原子性仍在锁内保证，chan send 在锁外不影响正确性。

### P0：startB 改用 RLock 或非阻塞

**改动方案 A**：清理用 RLock 检查 + 收集待删项 + Lock 批量删

```go
// 修正
time.Sleep(time.Second * 1)
var toDelete []*list.Element
logLookRW.RLock()                     // ★ RLock 读
for e := logDataCache.Front(); e != nil; e = e.Next() {
    msgItem := e.Value.(*logDataCacheData)
    if time.Since(time.UnixMilli(msgItem.Timestamp)) >= 10*time.Minute {
        toDelete = append(toDelete, e)
    }
}
logLookRW.RUnlock()                   // ★ 释放 RLock

if len(toDelete) > 0 {
    logLookRW.Lock()
    for _, e := range toDelete {
        logDataCache.Remove(e)
    }
    logLookRW.Unlock()
}
```

**收益**：遍历用 RLock（不阻塞 Log 的 RLock 检查），删除批量执行持锁短。消除 startB 长持写锁。

**风险**：中。遍历期间元素可能被 startA 取走，需处理 nil/已删除情况。

### P0：logLookRW 读写分离

**改动**：`Log()` 的 `PushBack` 改用 RLock？不行，PushBack 是写操作。但可考虑：

**方案 B**：去掉链表中间层，直接用 channel 当缓冲

```go
var logDataChan = make(chan *LogData, 10000)   // 直接用大容量 channel
// startA 不需要了，Log() 直接发送到 channel
func Log(logData *LogData) {
    select {
    case logDataChan <- logData:    // 非阻塞发送
    default:                        // 满了丢弃
    }
}
// startC/D/E 直接从 logDataChan 取
```

**收益**：去掉 logLookRW 锁、logDataCache 链表、startA、cacheCondSync 全部中间层。channel 本身并发安全。

**风险**：中。需确认丢弃日志可接受（当前满 10000 也是丢弃）。

### P1：logDataChan 容量 10→1000

**改动**：`log/http.go:43`

```go
var logDataChan = make(chan *LogData, 1000)   // 10 → 1000
```

**收益**：缓解 chan 满，降低 startA 阻塞概率。治标不治本。

**风险**：低。

### P2：writeVisualdevice 日志移出 vDevice 写锁（次要，级联修复）

**改动**：`visualdevice.go:113-125`，把 writeVisualdevice 调用移出锁临界区

```go
vDevice.Lock.Lock()
if err := vDevice.SetLastData([]byte(payload)); err != nil {
    log.LogWarn(...)
}
vDevice.Lock.Unlock()                  // ★ 先释放 vDevice 写锁

writeVisualdevice(...)                   // ★ 再调 writeVisualdevice（不持 vDevice 锁）
```

**收益**：切断"vDevice 写锁等 rblog 锁"的级联。即使 rblog 锁竞争，不传导到业务接口。

**风险**：中。需确认 writeVisualdevice 不依赖 vDevice 写锁保护（它读 vDevice 字段，需 RLock）。

## 5. 排查方法学

| 方法 | 适用场景 | 局限 |
|------|---------|------|
| CPU profile | 定位 CPU 计算瓶颈 | ❌ 采样不到阻塞（goroutine 等锁时不消耗 CPU） |
| goroutine 阻塞快照 | 定位阻塞/锁等待 | ✅ 金标准，看 goroutine 卡在哪个函数 |
| 对照实验 | 验证假设 | 改变一个变量看结果变化 |
| 压测 + 时间统计 | 量化"不稳定" | 只看结果，不定位原因 |

**本次教训**：
- CPU profile 显示 JSON 占 87%，但 1.4s 慢是阻塞不是计算 → CPU profile 误导
- 三次推断被用户纠正（RLock 互斥性、fmt.Println、LogServer）→ 推断必须实证
- ~~对照实验（117 可达）推翻"LogServer 是根因"~~ → **结论修正（08-01 晚）**：该实验有两个混杂变量（压测 600→20000 次；改变的是 8008 而日志链路 18008 从未变），"推翻"不成立；正确事实是 18008 一直 TCP 黑洞
- "HTTP 接口只是响应慢"是未验证假设 → dial 栈（`netFD.connect` 卡 WaitWrite）证明是 **TCP 连接建立失败**，请求从未到达应用层；网络故障排查必须先区分 连接建立失败 vs 响应慢
- 网络故障定位方法：goroutine 栈看 dial 停在哪个阶段（`connect`=握手黑洞 / `getConn`=连接池等待 / `roundTrip`=已发出等响应）

## 6. 源码索引

| 文件 | 路径 | 关键行 |
|------|------|--------|
| rblog http.go | `/mnt/d/platform/log/http.go` | 42-46 数据结构, 89-121 startA, 123-160 startB, 162-224 startC/D/E, 226-256 Log, 258-292 sendLogData |
| rblog logData.go | `/mnt/d/platform/log/logData.go` | 73-116 NewLogger, 162-192 LogInfo, 276-331 logImpl |
| visualdevice.go | `/mnt/d/platform/rbEdgeServer/visualdevice/visualdevice.go` | 113-125 UpdateVisualDeviceData, 395-419 GetVisualDevicesDto, 849 writeVisualdevice 调 rblog |
| lastData.go | `/mnt/d/platform/rbEdgeServer/api/lastData.go` | 26-77 QueryLastdata |