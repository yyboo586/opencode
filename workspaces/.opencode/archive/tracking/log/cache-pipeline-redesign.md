---
title: cache 管线重构方案（rblog v1）
type: note
topic: log-uplink-pipeline
status: 已被取代
date: 2026-08-01
updated: 2026-11-04
repo: log
summary: v1 内存缓存方案，已被 v2 文件队列取代
superseded_by: tracking/rb_log_go.md
---

> 2026-11-04 归档：v1 已被 v2 文件队列方案取代，canonical 见 [日志上行管线](../../../tracking/rb_log_go.md)。

# cache 管线重构方案（rblog）

> **2026-08-27 被取代**：见 `log-uplink-v2-文件队列.md`。核心冲突：§8 Q7「不做落盘（YAGNI）丢日志可接受」被推翻——新需求（设备断电常态化 + 磁盘上限内尽量不丢）要求本地持久队列。本档保留作历史决策记录（含 §5 生产负载数据，v2 复用）。
>
> 日期：2026-08-01 ｜ 状态：**方案定稿，未实施**
> 基线：当前工作区代码（Logger 结构体版，非 initial commit 的包级变量版）

## 1. 背景与动机

当前异步上报管线为"双层缓冲"结构：内存 cache（`container/list`，上限 10000）→ startA 搬运 → dataChan（cap 10）→ 3 个 HTTP worker。该结构存在多处设计缺陷，核心病灶是 **startA 持写锁阻塞发 channel**，导致 HTTP 慢时反向拖累业务调用方。

经生产数据调研（§5）确认：rblog 库真实负载为 **~0.6 条/s**，现有管线（6 goroutine + 双层缓冲 + TTL + 3 worker）复杂度过剩约两个数量级，需大幅简化。

## 2. 现状管线

```
Log() [业务goroutine]
  ├─ LogServer 空 → return
  ├─ RLock 检查 cache.len >= 10000 → 满则丢弃（打 stdout）
  ├─ Lock → PushBack(LogData+Timestamp) → Unlock
  └─ cacheCond.Signal()
startA  [1个]  cache队首 → dataChan(cap 10)
startB  [1个]  每秒扫描清理 >600s 过期条目
startC/D/E [3个] dataChan → POST 上报（httpClient.Timeout 1500ms）
```

## 3. 问题清单

| # | 问题 | 位置 |
|---|------|------|
| 1 | **startA 持写锁阻塞发 channel**：`dataChan <-` 在 `cacheMu.Lock()` 内。慢后端时 dataChan 满 → startA 卡住 → 业务 `Log()` 的 PushBack 全被堵，异步上报退化成同步阻塞；startB 也被堵 | http.go |
| 2 | **startB 清理 O(n²)**：每清一条从头重扫，最坏 10000 条全过期 = 1 亿次遍历 | http.go |
| 3 | **满则丢无感知**：丢日志只打 stdout，无统计 | http.go |
| 4 | **双层缓冲语义重叠**：list(10000) + dataChan(10) 都是缓冲；list 手动加锁+cond 可被单个有界 channel 整体替代 | — |
| 5 | **cond 与锁分离**（cond 基于 cacheMuL 非 cacheMu）：检查-等待非原子，理论 Signal 丢失窗口 | logData.go |
| 6 | **Log() 两段式锁**：RLock 检查 → Lock 插入，TOCTOU，上限可能被突破 | http.go |
| 7 | **startA 卡 cond.Wait 泄漏**（Stop 后无法打断，泄漏到进程结束） | http.go |

## 4. HTTP 慢时业务阻塞链（问题 #1 放大）

```
worker 卡在 httpClient.Do（最多 1.5s 超时）
  → dataChan(cap 10) 满
  → startA 卡在 `dataChan <-`，且攥着 cacheMu 写锁
  → 业务 Log() 的 PushBack 拿不到锁，排队等
  → 业务被阻塞，吞吐被锁成"每 1.5s 一批 10 条"
```

## 5. 真实负载调研（生产库 rb_log.c_log，07/28 ~ 07/29）

### 5.1 原始查询结果

| 查询 | 结果 |
|------|------|
| 每日总量 | 07-28：9,077,960 条 / 81 台设备 |
| 级别分布 | level 1 (DEBUG) 6,418,132 ｜ level 2 (INFO) 2,890,285 ｜ level 4 (ERROR) **2,752,863** ｜ level 3 (WARN) 14,775 ｜ level 0 5,751 |
| Top 设备 | **edge_php（device_id 为空）：11,267,283（93.2%）** ｜ edgeserver（Go 端）：102,954 ｜ 其余设备 5 千 ~ 5 万 |
| 峰值小时 | ~106 万条/h（≈296 条/s），全部由 edge_php 大户贡献 |
| 单条体积 | 平均 290B，最大 41KB |

### 5.2 关键结论

| 结论 | 依据 |
|------|------|
| **全局量大 ≠ rblog 库问题** | 93.2% 来自 edge_php（PHP 直报 rblogserver，**不经过 rblog Go 库**） |
| **rblog 真实负载 ~0.6 条/s** | edgeserver 102,954 条 / 2 天 / 86,400s |
| **复杂度过剩约两个数量级** | 为 0.6 条/s 维护 6 goroutine + 双层缓冲 + TTL + 3 worker |
| Error 占比 22.8% | 主要来自 PHP 源；Go 端 Error 压力可控 |
| 双写需求成立 | 本地文件（现场排障）+ 远端上报（集中监控）各有用途，砍实现不砍需求 |

## 6. 候选方案

| 方案 | 做法 | 优点 | 代价 |
|------|------|------|------|
| **A** | 删 cache/list/cond/startA/startB，`dataChan` cap=10000；`Log()` 非阻塞 `select` 发送满则丢；3 worker 直接消费 | 无锁无阻塞，代码减半，Stop 干净（close chan） | 完全丢失 TTL 语义 |
| **B** | 保留双层，最小修复：startA 先 Unlock 再 send；startB 改单次扫描 | 改动小，TTL 语义不变 | 复杂度仍在，#3/#4/#5/#6 不解决 |
| **C（选定）** | A 的结构 + 单 worker + 小缓存 | 无锁无阻塞、代码减半、贴合真实负载（§5） | TTL 语义移除（数据证明无意义） |

## 7. 定稿设计（方案 C + 数据修正参数）

### 7.1 数据流（重构后）

```
Log()  [业务goroutine]：非阻塞 send，无锁
   └─ select { case dataChan <- data: default: 丢 + 计数 }
dataChan  [chan *LogData, cap=1000]
startC  [1个]：取条 → POST 上报（httpClient.Timeout 1500ms）
Stop：close(dataChan) + wg.Wait（零泄漏）
```

### 7.2 组件变化

| 组件 | 处置 |
|------|------|
| `cache`（list）、`cacheMu`、`cacheMuL`、`cacheCond` | 删除 |
| `startA`、`startB`、`startD`、`startE` | 删除（worker 3 → 1） |
| `logDataCacheData{LogData, Timestamp}` | 删除（TTL 移除，`LogData` 直接入队） |
| `dataChan` | cap 10 → **1000**，元素改为 `*LogData` |
| `Log()` | 两段式锁 → 非阻塞 select + 丢弃计数（atomic） |
| `startXSig` / `supervise` | 删除（单 worker，panic 直接 recover 返回；或保留最小重启） |
| `Stop()` | close(dataChan) + wg.Wait，修复泄漏 |

### 7.3 参数定值依据（§5 数据）

| 参数 | 定值 | 依据 |
|------|------|------|
| worker 数 | **1** | 0.6 条/s，单 worker 预算 1.6s/条，富余 1000 倍 |
| maxCache | **1000** | 0.6 条/s ≈ 27 分钟积压余量 |
| TTL 600s | **移除** | 0.6 条/s 永不积压，TTL 无触发场景；省掉 Timestamp 字段与消费端判断 |

### 7.4 行为语义（与现状对比）

| 场景 | 现状 | 定稿 |
|------|------|------|
| 缓存满时 | 丢新日志，打 stdout | 丢新日志，原子计数（可查询） |
| HTTP 慢时业务 | **被阻塞**（#1 病灶） | **永不阻塞** |
| server 挂 30 分钟恢复 | 发最近 ~10 分钟窗口 | 发积压的全部（≤1000 条，无 TTL 丢弃） |
| Stop | startA 可能泄漏 | 零泄漏 |

> 取舍立场：**日志可以丢，业务不能被拖**。HTTP 慢/不可用时宁可丢最新日志（积压 >1000 后），也不阻塞业务调用方。

## 8. 决策点结论（已定稿）

| # | 决策点 | 结论 |
|---|--------|------|
| Q1 | TTL 是否保留 | **移除**（0.6 条/s 永不积压，§5 数据支撑） |
| Q2 | 满时策略 | 丢新 + atomic 丢弃计数 |
| Q3 | worker 数量 | **3 → 1** |
| Q4 | panic 重启机制 | 删除 supervise（单 worker + sendLogData 已自 recover）；保留与否实施时定 |
| Q5 | Stop 语义 | close(dataChan) + wg.Wait，修复泄漏 |
| Q6 | 丢弃计数暴露 | 内部计数 + 导出只读方法（如 `DroppedCount()`），供观测 |
| Q7 | 落盘 fallback | 不做（YAGNI）；丢日志可接受 |

## 9. 验证手段（已有基础设施）

- `BenchmarkLogInfo_FileAndHTTP_Slow` / `BenchmarkLogInfo_Parallel_SlowBackend`：暴露 #1 病灶，重构后应为"cache_len 不涨、业务零阻塞"
- `TestStopGraceful`：验证 Stop 无泄漏
- `TestLogFormatNoTypeMismatch`：fmt 回归守卫，必须单独跑（`go test -run TestLogFormatNoTypeMismatch -timeout 60s`）
- 新增：丢弃计数断言（HTTP 慢 + 超量日志时 `DroppedCount > 0` 且业务不阻塞）
- benchmark 与 mock server 基建（`newTestLogger` / `newMockLogServer` / `latencyCollector`）整体保留复用

## 10. 风险与边界

- 公开 API（`NewLogger` / `LogInfo` / `LogError` 等签名）不变，下游 rbEdgeServer（35+ 处 import）无感知
- `reqPool` 的 New 闭包绑定构造时 LogServer 的行为保留（测试基建已处理）
- 重构仅限 http.go 内部管线 + logData.go 的 Logger 字段，不动文件写入路径与 slog.Handler
- 行为差异（§7.4）：TTL 移除后，server 长挂恢复时补发全部积压（≤1000 条），无陈旧丢弃——量级极小，可接受
