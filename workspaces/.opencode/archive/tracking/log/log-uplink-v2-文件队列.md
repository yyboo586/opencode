---
title: rblog 日志上行管线 v2：文件队列 + 批量 + 分流 + 抑制
type: note
topic: log-uplink-pipeline
status: 已被取代
date: 2026-08-27
updated: 2026-11-04
repo: log
summary: v2 文件队列设计，已合并到 canonical
superseded_by: tracking/rb_log_go.md
---

> 2026-11-04 合并到 [日志上行管线](../../../tracking/rb_log_go.md)；本文保留完整设计过程。

# rblog 日志上行管线 v2：文件队列 + 批量 + 分流 + 抑制

> 2026-08-27 会话产出。触发：rbEdgeServer 日志接口卡住事故复盘 → 发送端重设计 → 文件队列形态。
> 取代 `cache-pipeline-redesign.md`（08-01 v1 定稿）核心决策 §Q7「不做落盘（YAGNI）」——需求变更后立场翻转，详见 §五。
> 全链路代码证据：`/mnt/d/platform/log/http.go`、`logData.go`、`rbEdgeServer/start.sh`、`rbEdgeServer/rbEdgeServer.go`。

---

## 一、背景与需求输入

### 1.1 触发事故（2026-08-27 用户描述）

rbEdgeServer 记录日志的接口会调用远端 log 服务；某天远端 log 服务崩溃（挂起型），导致 rbEdgeServer 日志接口卡住。

### 1.2 需求输入（用户三问拍板）

| # | 问题 | 拍板 |
|---|------|------|
| R1 | 远端失联容忍度 | **磁盘上限内尽量不丢**（默认 100MB 可配），超限删最老未发段 |
| R2 | 设备重启/断电是否常见 | **会突然断电**（常态）→ 缓存必须存活于非易失介质 |
| R3 | 改造形态 | **文件队列**（本地持久队列，非内存缓存） |

### 1.3 附加讨论结论

- 发送端批量：一次请求多发（效率直觉，无证据 → 计划内 bench 定参）
- 本地/上行分流：本地保留全量文本（人读），上行仅关键子集
- 高频噪声：抑制器（指数退避去重），warn/error 不刷屏
- 单写 vs 双写：A 单写合并被三层分流形态修正（见 §五）

---

## 二、故障根因复盘（代码实证）

### 2.1 卡住链路

```
远端挂起型崩溃（丢包/半开，非 RST）→ 每个 POST 吃满 1.5s 超时（http.go:39, 282）
  → 3 个发送 goroutine 总吞吐 ≈ 2 条/s（http.go:184-224）
  → logDataChan(cap 10) 打满
  → startA 在持有 logLookRW 写锁的状态下阻塞于 `logDataChan <-`（http.go:110-118）
  → 业务 goroutine 的 Log() 卡死在 RLock/Lock（http.go:240-253）
  → startB 清理协程同样抢不到锁 → 全线停摆 → 「日志接口卡住」
```

**本质**：背压链路穿透锁直通业务调用方。连接拒绝型崩溃不会卡（秒失败），「卡住」现象锁定挂起型故障。

### 2.2 连带盲区（stdout/stderr 进黑洞）

`rbEdgeServer/start.sh`：`nohup ./rbEdgeServer > /dev/null 2>&1 &`——设备上所有非 rblog 输出全部丢弃：

| 通道 | 内容 | 设备上归宿 |
|------|------|-----------|
| fmt.Print 系（60+ 处） | emqxclient 连接/断开/重订阅 ×21、localEmqxClient ×10、ntp/license/rulego | /dev/null ❌ |
| gin.Default 中间件 | access log + panic recovery | /dev/null ❌ |
| panic（config 包 13 处） | nacos 配置失败 → 崩溃 | /dev/null ❌（仅 core dump） |
| `r.Run(":9092")` 返回值未处理 | **端口占用 → 静默死亡**（rbEdgeServer.go:117） | 连打印都没有 ❌ |
| nacos-sdk-go | SDK 自带日志 | ✅ log/nacos-sdk.log 独立小文件 |

**结论**：设备上真正落盘仅 rblog 文本文件 + nacos-sdk.log。`r.Run` 错误处理是 bug（静默死亡比崩溃更危险），列为收口修复项。

---

## 三、目标架构（三层分流）

```
                       ┌─ 本地全量文本 lumberjack（人读，现状保留，28天/200MB×5 滚动）
Log()/logImpl ──┬── L1 级别门
                │        └─ 上行流：WARN+ + 生命周期事件白名单
                └── L2 抑制器（签名去重 + 指数退避，[suppressed:N] 摘要）
                        └─ seg-N.jsonl 段队列（JSONL 唯一落盘，发完即删）
                              └─ shipper ×1：整段一批 POST /save/log/batch
                                   ├─ 2xx  → 删段（空间即回收）
                                   ├─ 失败 → 退避 1s→60s 封顶，段原位
                                   └─ 触顶 → 删最老未发段 + 丢弃计数（磁盘上限，默认 100MB）
```

**核心简化**：段即记账单位（≈1MB/8000 条），整段原子消费，零位点状态文件；崩溃恢复最多重发当前段，日志 at-least-once 可接受。

---

## 四、组件设计

### 4.1 段队列（uplink）

| 项 | 规格 |
|----|------|
| 格式 | JSON Lines（每行一个 LogData），`uplink/active.jsonl` |
| 写入 | bufio + mutex；**不 fsync**（断电丢页缓存尾部几条，已认可）；旋转竞态必须同锁（rename 窗口内不丢写） |
| 旋转 | active 满（~1MB 或 8000 条）→ rename 为 `seg-NNNNNN.jsonl` 入待发队列 |
| 触顶 | 总字节超上限（默认 100MB 可配）→ 删最老未发段 + 计数打点（保新鲜日志，FIFO 心智） |
| 残行 | EOF 区坏 JSON 行直接跳过截断（崩溃半行） |

### 4.2 shipper

- 单 goroutine 串行；整段一批 POST（数组 body）
- 触发：K=100 条 或 T=1s 双触发（低流量防首条干等；Ticker 扫描）
- 失败：整段原位 + 指数退避 1s→60s 封顶（等效隐式断路器）；恢复全量补发
- at-least-once：发完未删段即崩溃 → 该段重发；接收端不去重（S 明确豁免，重复量级=段内剩余）

### 4.3 分流（L1）

| 流 | 内容 | 去向 |
|----|------|------|
| 本地 | 全量（含 DEBUG），现状 lumberjack 行为零变化 | logger.log / logger_err.log / logger_warn.log |
| 上行 | WARN+ ERROR + 生命周期白名单（Web listen 成败、MQTT 连接迁移、nacos 结果、license） | 段队列 |

### 4.4 抑制器（L2）

| 项 | 规格 |
|----|------|
| 签名 | hash(Level + FuncId + 归一化 Message)（数字/hex/时间戳 → 占位符） |
| 退避表 | 首条放行 → 1s → 2s → 4s … → **60s 封顶**；封顶期只放第 1 条 |
| 摘要 | 沉默期累计 N，下次放行附 `[suppressed: N in 60s]`——频率信息不丢 |
| 静默重置 | 10min 未出现 → 清状态回「首条放行」 |
| 护栏 | map 上限 512 + TTL 淘汰 |
| 作用范围 | **本地+上行都抑制**（调试开关可关，默认开）——本地 28 天/200MB 窗口不被刷屏挤占 |
| 签名原料 | FuncId 现成（runtime.Caller 已取，logData.go:148-149）；File/LineNo 字段存在但未填充，实施时可顺手填充增强精度 |

### 4.5 HTTP

沿用现 client（1.5s 超时 / keep-alive / sync.Pool）；Content-Encoding: gzip 二期可选项。

---

## 五、与 v1（08-01）决策差异表

| 维度 | v1（cache-pipeline-redesign.md） | v2（本文档） | 关系 |
|------|--------------------------------|--------------|------|
| 缓存形态 | 内存 `dataChan`（cap 1000，无锁非阻塞） | **文件段队列**（断电存活） | 演进：新需求 R2 推翻内存形态 |
| §Q7 落盘 fallback | **不做（YAGNI），丢日志可接受** | **必须落盘**（磁盘上限内尽量不丢） | **推翻**（R1+R2 新需求） |
| worker 数 | 1 | 1（shipper 串行） | 继承 |
| 满时策略 | 丢新 + 原子计数 | 触顶删最老未发段 + 计数（本地文本保留 28 天语义不变） | 演进 |
| TTL 600s | 移除 | 无需（段删除取代老化） | 继承方向 |
| 单条 POST | 逐条 | **批量 POST（数组）** | 新增 |
| 分流/抑制 | 无 | L1 级别门 + L2 抑制器 | 新增 |
| 接收端 | 现状接口 | **新增 /save/log/batch 批量契约** | 新增 |
| 负载数据（§5：0.6 条/s、edge_php 占 93.2%） | 参数定值依据 | **复用**（K/T/段大小定参依据） | 继承 |

**A 单写合并决策修正**：会话中曾拍板「JSONL 为唯一落盘、砍 lumberjack」——后被分流讨论修正：本地全量文本保留（现场排障价值），上行仅子集。写入账本：本地 1.1~1.2x（全量文本+少量子集），远程流量 α≈0.1~0.2x（大幅下降）。

---

## 六、已拍板决策点

| # | 决策 | 结论 |
|---|------|------|
| D1 | 缓存形态 | 文件队列（JSONL 分段，发完即删） |
| D2 | 断电语义 | 不 fsync；进程崩溃不丢（页缓存），整机断电丢尾部 ≤ 缓冲几条，接受 |
| D3 | 磁盘上限 | 默认 100MB 可配；触顶删最老未发段 + 计数 |
| D4 | 重试 | 整段退避 1s→60s 封顶；恢复全量补发 |
| D5 | 重复投递 | at-least-once，接收端不去重 |
| D6 | 批量 | POST /save/log/batch（LogData 数组），整批原子（任一非法→400 全拒；合法→200 {received:N}） |
| D7 | 分流 | 本地全量文本保留（lumberjack 不动）+ 上行 WARN+/白名单子集 |
| D8 | 抑制 | 本地+上行都抑制，调试开关默认开；签名=Level+FuncId+归一化消息；1s→60s；10min 重置；map 上限 512 |
| D9 | 文档归属 | 本仓库 rblog/.opencode/tracking/，v2 新建 + v1 加取代指针（MEMORY.md 不更新） |

---

## 七、待拍板清单（实施前置）

| # | 待拍板项 | 倾向 | 阻塞性 |
|---|---------|------|--------|
| B1 | **接收端归属**：现 `18008/save/log` 不在 rblogserver 路由内（proto 仅 /save/log/trace、/save/log/v2）且结构对不上 LogData——批量端点加在哪个服务 | 待用户确认 | 硬阻塞（联调前必须） |
| B2 | 接收端入库重复语义 | 接收端接受重复行（不加唯一约束，最简符合 at-least-once） | 阻塞联调 |
| N3 | LogData 缺产生时间戳（logData.go:28-39 无字段）→ 批量补发时接收端时间失真 | 加 `timestamp` 可选字段（服务端另打接收时间） | 设计项 |
| N5 | 配置入口 | config.yml 可选节 `log-uplink:`，缺省默认值 | 设计项 |
| — | 抑制器参数（1s/60s/10min/512） | 默认如上，bench 后调 | 低 |

---

## 八、存量注意项

| # | 项 | 要点 |
|---|-----|------|
| N1 | bufio 刷新策略 | 低流量时 bufio 可能久不满 → 断电丢整缓冲；JSONL 直写或 1s 定时 Flush，不比现状脆弱 |
| N2 | 旋转竞态 | active 满→rename→建新段与并发追加必须同锁 |
| N3 | 时间戳（见 §七） | |
| N4 | File/LineNo 现状为空 | 实施时顺手填充（签名更精确） |
| N5 | 配置入口（见 §七） | |
| N6 | 设备时钟漂移 | 设备有 ntpServer 但仍漂移；加时间戳后统计受漂移影响，服务端接收时间兜底 |
| N7 | 指标打点 | suppressed/丢弃/触顶计数现只 fmt.Printf 进黑洞 → 结构化打点进本地 + 摘要行携带 |
| N8 | 部署配套 | tar 包 + watchdog 热更（start.sh 循环 cp 二进制）；配置默认值对存量设备安全 |
| N9 | 抑制器调试开关 | 现场要逐条原文时关闭，默认开 |
| N10 | `r.Run` 返回值未处理 | 端口占用静默死亡（rbEdgeServer.go:117）——独立 bug，收口修复项 |

---

## 九、测试矩阵

| 层 | 用例 |
|----|------|
| 单元 | JSONL 编解码 / 旋转边界 / 触顶删序 / 残行跳过 / 退避序列 / 抑制器退避序列+摘要计数+静默重置+map 淘汰 / 双批上限（条数+字节） |
| httptest 集成 | 正常流 / 失联 N 分钟恢复补发 / `kill -9` 段级重复复现与验证 / 触顶丢老计数 |
| bench | K/T/段大小/抑制参数定值（RTT 0/30ms 两档；复用 v1 基建 newTestLogger/newMockLogServer/latencyCollector） |
| 实机 | linaro-alip 断电拔电循环验证 |

---

## 十、风险与边界

- 公开 API（NewLogger/LogInfo/LogError）签名不变，rbEdgeServer 无感知升级（rblog 唯一依赖方：rbEdgeServer/go.mod:80 `replace rblog => ../log`）
- rblog 库真实负载 ~0.6 条/s（v1 §5 实测），文件队列与批量对量级是富余设计，参数以 bench 后调
- panic/stdout 系不在本管道内（「扩展收口」独立步骤：fmt.Print→LogInfo 迁移 + r.Run 修复）

---

## 十一、执行顺序

1. 确认 B1 接收端归属 + B2 重复语义
2. rblog 段管理 + shipper 重写 + 抑制器 + 分流 + 单测
3. httptest 集成回归（含 kill -9）
4. 接收端 /save/log/batch 对调联调
5. ARM 实机断电验证 → bench 定参 → 发版

---

## 十二、相关文档索引

| 主题 | 路径 |
|------|------|
| v1 方案（被取代，历史决策） | `log/.opencode/tracking/cache-pipeline-redesign.md` |
| 发送管线现状代码 | `/mnt/d/platform/log/http.go` |
| 日志构建/文件写路径 | `/mnt/d/platform/log/logData.go` |
| 部署输出重定向（stdout 黑洞） | `/mnt/d/platform/rbEdgeServer/start.sh` |
| Web 启动（r.Run 未处理） | `/mnt/d/platform/rbEdgeServer/rbEdgeServer.go:82-117` |
| 唯一依赖方 | `rbEdgeServer/go.mod:80` |
