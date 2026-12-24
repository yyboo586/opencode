---
title: rb_log_go 事实与待办
type: note
topic: rbloggo-todo
date: 2026-12-16
updated: 2026-12-24
repo: rb_log_go
related_repos: [rbEdgeServer]
summary: rb_log_go 事实（日志上行管线现状/决策/边界）与 v2 方案待办
template: fact-todo-v1
---


# rb_log_go 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、机制与参考；`## 待办` 收敛需求、讨论与待办。


## 事实


### rblog 日志上行管线（文件队列 v2）

#### 变更记录
- 2026-08-27：v2 文件队列方案定稿（JSONL 段队列 + shipper + 批量 + 分流 + 抑制），取代 v1 内存缓存方案。
- 2026-11-20：`rb_log_go v0.4.0`：`startA` 改为锁外发送；HTTP 超时分层（连接 300ms/总 1s）；新增 60s stdout 指标；v1 仍 best-effort，v2 未实施。
- 2026-12-16：复核并转 tracking note：`rbEdgeServer` 已引用 `rb_log_go v0.4.0`；`/save/log` 仍由 rblogserver Greeter 路由提供；边缘 1.7.3 `install_edge.sh` 已去掉 `-it`（stdout 进 `docker logs`，1.7.0 为历史问题）；v2 待拍板项不变。
- 2026-12-24：复核 `rbEdgeServer` 12-23 提交 `3ff640d`（清理调试输出/优雅退出），无事实变化；修正 `start.sh` 锚点为 `rbEdgeServer/scripts/start.sh`。

#### 现状

- v2 方案已设计完成，**尚未实施**；当前代码仍是 v1 内存双层缓存管线。
- 2026-11-20 `rb_log_go v0.4.0`：`startA` 改为锁外发送；HTTP 超时改为连接 300ms / 总 1s；新增 60s stdout 指标。v1 仍是 best-effort：cache 满丢弃、失败不重试、无断电持久化。
- v1（2026-08-01）已被 v2 取代：v1 决定“不做落盘”，v2 因设备断电常态化改为“磁盘上限内尽量不丢”。
- 实施前硬阻塞：批量接收端归属与重复语义未拍板。

#### 决策台账

##### D1 v1 内存双层缓存（2026-08-01，已被 D2 取代）

- 采用：内存 cache + dataChan + 3 worker，按 0.6 条/s 简化管线。
- 被否/失效：核心决策“不做落盘（YAGNI）”被设备断电需求推翻。
- 失效条件：设备断电常态化、要求磁盘上限内尽量不丢。

##### D2 v2 文件队列（2026-08-27，当前方案）

- 采用：JSONL 段队列 + shipper + 批量 + 分流 + 抑制。
- 理由：断电存活、空间可回收、整段原子消费、零位点状态文件。
- 被否：继续纯内存缓存（断电丢日志）；单写合并砍掉 lumberjack（现场排障价值不足）。

##### D3 不 fsync（2026-08-27，采纳）

- 进程崩溃不丢（页缓存）；整机断电丢尾部 ≤ 缓冲几条，接受。

##### D4 磁盘上限默认 100MB（2026-08-27，采纳）

- 触顶删最老未发段 + 计数，保新鲜日志。

##### D5 at-least-once（2026-08-27，采纳）

- 发完未删段即崩溃 → 该段重发；接收端不去重。

##### D6 批量端点 /save/log/batch（2026-08-27，采纳）

- LogData 数组；整批原子（任一非法 → 400 全拒；合法 → 200 {received:N}）。

##### D7 本地全量 + 上行子集（2026-08-27，采纳）

- 本地 lumberjack 行为不变；上行仅 WARN+ 与生命周期白名单。

##### D8 抑制器（2026-08-27，采纳）

- 本地+上行都抑制；默认开；1s→60s；10min 重置；map 上限 512。

#### 边界与坑

- 背压曾穿透锁直通业务调用方（v0.3.0）：startA 持写锁阻塞 `logDataChan`，HTTP 挂起时业务 `Log()` 卡死。v0.4.0 已把发送移到锁外，channel 满只阻塞 startA；`startB` 仍每秒持写锁扫描，cache 大时 `Log()` 会等 ms 级。
- edge stdout：repo `scripts/start.sh` 自 2026-11-02 起不再重定向 `/dev/null`；边缘 1.7.3 `install_edge.sh` 已不带 `-it`（2026-11-21），stdout 进 `docker logs`；1.7.0 旧包的 `docker run -it` 会让 `nohup` 写 `nohup.out`、`docker logs` 看不到，属历史问题。`rbEdgeServer.go` 的 `r.Run` 返回值仍未处理，端口占用会静默死亡。
- bufio 低流量可能久不满，断电丢整缓冲；实施时 JSONL 直写或 1s 定时 Flush。
- active 旋转 rename 与并发追加必须同锁，否则旋转窗口丢写。
- LogData 当前无产生时间戳；批量补发会导致接收端时间失真，需加可选 timestamp，服务端另打接收时间。
- 设备时钟漂移存在，统计以服务端接收时间兜底。
- 唯一依赖方是 rbEdgeServer；当前 `rbEdgeServer/go.mod` 已引用 `rb_log_go v0.4.0`（公开 API 不变，升级无感）。

#### 验证与来源

- 原始 v2：`../archive/tracking/log/log-uplink-v2-文件队列.md`
- 原始 v1：`../archive/tracking/log/cache-pipeline-redesign.md`
- 代码证据：`rb_log_go/http.go`、`rb_log_go/logData.go`、`rbEdgeServer/scripts/start.sh`、`rbEdgeServer/rbEdgeServer.go`
- 测试矩阵：单元（JSONL/旋转/触顶/残行/退避/抑制）、httptest（失联恢复/kill -9 重复/触顶）、bench（K/T/段大小/抑制参数）、ARM 实机断电验证。
- 2026-12-24 复核 `rbEdgeServer` `3ff640d`：`r.Run` 返回值仍未处理，本文结论不变。

## 待办


### rblog 日志上行管线 v2（需求与方案）


#### 需求与设计

##### 需求输入

| # | 问题 | 拍板 |
|---|------|------|
| R1 | 远端失联容忍度 | 磁盘上限内尽量不丢（默认 100MB 可配），超限删最老未发段 |
| R2 | 设备重启/断电是否常见 | 会突然断电（常态）→ 缓存必须存活于非易失介质 |
| R3 | 改造形态 | 文件队列（本地持久队列，非内存缓存） |

##### 目标架构

```text
Log()/logImpl
  ├─ 本地全量文本 lumberjack（人读，现状保留）
  ├─ L1 级别门 → 上行 WARN+ / 生命周期白名单
  └─ L2 抑制器（签名去重 + 指数退避）
        └─ seg-N.jsonl 段队列（整段消费，发完即删）
              └─ shipper ×1 → POST /save/log/batch
```

##### 组件要点

- 段队列：JSONL；active 满（~1MB/8000 条）rename 为 `seg-NNNNNN.jsonl`；总字节超上限删最老未发段；残行跳过。
- shipper：单 goroutine；K=100 条或 T=1s 双触发；失败整段原位 + 1s→60s 退避；at-least-once。
- 分流：本地保留全量（含 DEBUG）；上行仅 WARN+ 与生命周期白名单。
- 抑制器：签名 = Level+FuncId+归一化消息；1s→60s 封顶；10min 静默重置；map 上限 512；本地+上行都抑制。
- 负载依据：v1 §5 实测 rblog 约 0.6 条/s，edge_php 占 93.2%；参数以 bench 后调。

### rblog 日志上行管线 v2（未决问题）


#### 未决问题

| # | 待拍板项 | 倾向 | 阻塞性 |
|---|---------|------|--------|
| B1 | 接收端归属：`/save/log` 仍由 rblogserver 的 Greeter 路由提供；新增批量端点 `/save/log/batch` 尚未实现，加在哪个服务 | 待用户确认 | 硬阻塞 |
| B2 | 接收端入库重复语义 | 接受重复行，不加唯一约束 | 阻塞联调 |
| N3 | LogData 增加可选 timestamp | 加字段，服务端另打接收时间 | 设计项 |
| N5 | 配置入口 | config.yml 可选节 `log-uplink:` | 设计项 |
| — | 抑制器/批量参数 | 默认值 + bench 后调 | 低 |