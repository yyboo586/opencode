---
title: edge 消息链路压测（本地 local/bench）
type: task
topic: edge-bench
status: 已完成
date: 2026-09-18
updated: 2026-11-04
repo: platform
summary: 500/s 安全线；700/s 雪崩；拐点待补
---

# edge 消息链路压测（本地，local/bench）

> 2026-11-04 归档：阶梯压测完成，500/s 安全线、700/s 雪崩；600/s 精确拐点与 seq 对账留作后续。

> 目标：在 `local/` 一键编排环境上，探究 edge 消息链路（device → EMQX → exhook → edge → iot_message/转发）的吞吐上限与阻塞点。
> 方法论沿用 Practice 日志系统设计 E1 那套：注入端先行自证 → 阶梯加压 → 三阶段资源采样 → seq 对账 → pprof。

## 一、决策记录

| 决策点 | 结论 | 来源 |
|---|---|---|
| 探究范围 | 只 edge 消息链路（不含 rule/logserver） | 用户拍板 |
| 注入端 | `local/bench` 独立压测器（device-sim 保留 `-devices` 多设备模拟） | 用户拍板 |
| 对账口径 | seq 对账（DB 侧按 form=1 + device:seq 集合比对，可区分丢失/多出） | 用户拍板 |
| 方法论 | E1：注入端自证 + 三阶段采样 + 对账 diff=0 | 用户拍板 |
| 首轮 | 阶梯压测先行，metrics 埋点按需后补 | 用户拍板 |
| 速率控制 | 每连接独立 ticker（interval=1/perConnRate），QoS1 异步发布防 RTT 拖慢 | AI 代行 |
| 台账设计 | device:seq → 发送毫秒时间戳（可回算端到端延迟，DB created_at 为准） | AI 代行 |
| 用户离线授权 | 后续决策 AI 代行，实验条件/结果必须留痕 | 用户拍板 |

## 二、工具产出（均已完成，测试全过）

### device-sim 改造（local/mock/device-sim）

- `-devices N`：N 个 goroutine，每设备独立 MQTT 连接（clientId=dev001..devNNN），独立 seq
- `stats`：原子计数 sent/failed + 速率汇总，5s 打印一次
- 兼容：N=1 时行为与旧版一致；compose 内默认 command 不变

### local/bench 压测器（local/bench/，二进制 bin/rbedge-bench）

```bash
./bin/rbedge-bench -broker 127.0.0.1:1883 -conns 8 -rate 8000 -duration 30s \
  -prefix bench [-out bench-results/xx-ledger.json]
```

| flag | 默认 | 说明 |
|---|---|---|
| -conns | 8 | MQTT 连接数（每连接一个独立 client） |
| -rate | 100 | 目标总速率（条/秒，全部连接合计） |
| -duration | 30s | 注入时长 |
| -prefix | bench | 设备名前缀（bench001..benchNNN），也是对账隔离键 |
| -out | 空 | 台账导出路径（JSON：device:seq → 发送时间戳） |

- 速率控制：每连接 ticker，interval = conns/rate；下限 200µs 兜底（paho 单连接上限防空转）
- 异步 QoS1：publish 后 goroutine Wait token，failed/sent/延迟样本异步累计
- 对账三件套：`parseReport`（payload 提取 device+seq）、`reconcile`（台账 vs DB 集合 diff）、`delayStats`（p50/p90/p99/max）
- 已知缺口：对账 DB 侧查询脚本未写（等有效压测跑通后补）

## 三、实验条件

- WSL2 x86_64，Docker compose，network_mode: host；test-env 基础设施（openGauss:5432 / EMQX:1883 / Nacos / Redis:6380）
- 服务：edge v1.5.2（:9020 gRPC exhook，pprof :6264）、mock-endpoint（:9096）、rule、logserver
- device-sim 容器已停（`docker rm -f local-device-sim-1`），保证注入源唯一
- 链路与 edge 内部拓扑：

```
bench ──MQTT QoS1──> EMQX:1883 ──exhook(gRPC 同步)──> edge:9020
    → JobCacheQueue(cap 50) → Dispatcher 单 goroutine → 50 Worker(裸 goroutine)
    → WriteStorageJob.Do() 单条 INSERT edge.iot_message → RbCond.Signal 唤醒 forward
```

- 先验阻塞点候选：① JobCacheQueue cap=50 ② Dispatcher 单 goroutine ③ openGauss 单条 INSERT ④ exhook 同步回压传导 EMQX（failed_action=deny）

## 四、实验结果（注入端自证，2026-09-18）

| rate 档 | conns | duration | sent | failed | 结论 |
|---|---|---|---|---|---|
| 2000/s | 4 | 3s | 5150 | 0 | 轻松达标 |
| 8000/s | 8 | 3s | 19669 | 9 | 基本达标 |
| 10000/s | 8 | 3s | 21539 | 957 | 开始丢 |
| 12000/s | 8 | 3s | 17703 | 4044 | 大量丢 |
| 8000/s | 8 | 30s | 195804 | 6 | 实发 ≈6527/s，**注入端天花板 ≈6.5k/s** |

- 天花板由 tick 下限 200µs × 8 连接决定（≈40k/s 理论，实测 6.5k 受 paho 单连接与 WSL 调度限制）
- 对 E1 教训的自证：注入端能力 ≥ 任何后续服务端档位需求（阶梯 ≤2000/s 时注入端零丢）

## 五、关键发现：license 门禁静默拦截（已解除，2026-09-18 定位 / 09-20 解除）

**有效压测未开始**：所有非 dev001 设备的消息在 edge 入口被静默丢弃。

- 位置：`rbEdgeServer/exhook/exhook.go:347` `if !license.IsLicenseDevice(dData.Device) { STOP_AND_RETURN }`
- 本机授权仅一份：`local/runtime/edge/licenses/dev001`（LICENSE_PUBLIC_KEY_PATH 指向测试公钥）
- 证据链：
  1. bench 注入 MQTT PUBACK 全成功；EMQX exhook `message.publish` succeed 照常上涨（STOP_AND_RETURN 也算 gRPC 成功返回）→ 双侧指标全绿，极具迷惑性
  2. DB `edge.iot_message form=1` 恒为 5899；bench 设备在 edge 日志零 `MessageType: 1`
  3. payload 中 `"device":"dev001"` 的消息（无论真实 pub 还是 emqx eval 直调）全部正常落库 → 唯一变量是授权状态
- 影响：若不解除门禁，阶梯压测测的是"门禁拒绝速度"而非消息链路吞吐

### 解除记录（2026-09-20，零代码改动）

- 发现 `rbEdgeServer/licenses/` 已有现成 `soak-dev-001~1000` 授权（此前 soak 测试生成，gen_lic.go + 测试私钥）
- `cp rbEdgeServer/licenses/soak-dev-* local/runtime/edge/licenses/`（1001 个文件）→ `docker restart local-edge-1` → `run.sh exhook` 重注册
- 验证：soak-dev-001 手动 pub 落库成功（DB 5903→5904）✓；加载逻辑 = `license/read.go` 扫描目录全部文件、按解密后 JSON 内 deviceId 入 map
- bench 直接用 `-prefix soak-dev-`（deviceName 生成 soak-dev-001..008 与授权文件名匹配）

## 六、阶梯压测结果（2026-09-20，解除门禁后）

编排脚本：`local/bench/run-ladder.sh`（baseline 15s → inject → drain 追平检测 + 全程 docker stats 采样 + 总数对账）

| rate | duration | sent | failed | ack_p50 | ack_p99 | ΔDB | drain | verdict |
|---|---|---|---|---|---|---|---|---|
| 100/s | 20s | 1976 | 0 | — | — | 1976 | 6s | OK（冒烟） |
| 100/s | 60s | 5943 | 0 | 3ms | 11ms | 5943 | 6s | OK 零丢失 |
| 300/s | 60s | 17100 | 256 | 5ms | 560ms | 17356 | 8s | ΔDB=sent+failed（全落库） |
| 500/s | 60s | 28483 | 0 | 7ms | 356ms | 28483 | 6s | OK 零丢失 |
| 500/s | 60s | 28590 | 0 | 6ms | 477ms | 28590 | 6s | OK 零丢失 |
| 500/s | 90s | 42715 | 0 | 11ms | 1.03s | 42715 | ~10s | OK 零丢失（综合观测） |
| 700/s | 60s | 30052 | 8679 | **8.5s** | 16.5s | 33247 | >300s | **雪崩** |
| 1000/s | 60s | 46712 | 7679 | **5.9s** | 12.8s | 47066 | >120s | **雪崩** |
| 700/s | **15s 短** | 9747 | 104 | **20ms** | 482ms | 9851 | 0 | **全部落库** |

（产物：`local/bench/bench-results/ladder-20260920-*`、`prof-500-103713`）

### 对账口径精确化

- `failed`（EMQX deny）≠ 丢失：deny 只是 EMQX 拒绝转发+返回失败，消息可能已被 exhook 调用过 → 部分 failed 实际落库
- 300/s：ΔDB = sent + failed **精确成立**（256/256 全落库）；700/s：3195/8679 failed 落库，5484 条真未入库（exhook 超时 deny，注入端可见，不计丢失）
- failed=0 的档位（100/500）ΔDB=sent **精确零丢失**；500/s×90s 全程零丢失

## 七、核心结论（2026-09-20）

1. **500/s = 持续负载安全线**：零丢失、drain≈0、ACK p99 <1.1s
2. **edge 消费能力 ≥700/s**：700/s×15s 短注入全部落库（ACK p50=20ms）——edge worker/DB 不是瓶颈
3. **拐点机制 = exhook 同步链路雪崩**（600~700/s 区间）：持续注入 → exhook gRPC RTT 抖动爬升 → EMQX `request_timeout=5s` 超时 → `failed_action=deny` 拒绝发布 → paho AutoReconnect 重发 inflight → 加压 → 恶性循环。60s 注入的 ACK p50 从 20ms 恶化到 8.5s 即此过程
4. **无组件 CPU 饱和**（500/s 稳态 + 30s profile）：edge 55% 单核（syscall.Syscall6 23.9% + futex 4.5% = I/O bound；mallocgc cum 11.5% 分配中等）；opengauss 峰值 281% 后回落 41%；emqx ≤55%
5. **真瓶颈收窄：EMQX exhook 同步调用链**（pool_size=8 条 gRPC 连接 + 每消息同步等响应），候选优化：调大 pool_size / failed_action 改 ignore / edge 侧异步化 exhook 响应

### pprof Top（edge，500/s 负载，30s 采样）

```
runtime/internal/syscall.Syscall6  23.89%   ← 网络/DB socket I/O
runtime.futex                       4.50%   ← 锁/调度
runtime.nextFreeFast                4.02%
runtime.mallocgc (cum)             11.52%   ← 分配压力中等
Total samples = 16.66s / 30.11s (55.33% 单核)
```

## 八、踩坑

1. **EMQX 重启后 exhook 不自动重连生效**：`auto_reconnect=60s` 静默失败，publish hook 不再调用 edge；需 `bash local/run.sh exhook` 重载后恢复。重启 EMQX 后必查。
2. **license 告警 60s/device 限频**：每个未授权设备每分钟只打一条 warn，海量消息被丢时"未授权"日志几乎不可见，严重误导排查方向。
3. **`messages.dropped.no_subscriber` 是正常现象**：无订阅者的 publish 都计入，勿与 exhook 丢弃混淆。EMQX 侧 exhook 指标用 `emqx eval 'emqx_exhook_mgr:server_hooks_metrics(<<"rbedgeserver-local">>).'` 查看（`emqx ctl broker metrics` 的 exhook.* 行会被截断难认）。
4. **调试利器**：`docker exec emqx emqx eval 'emqx_exhook_handler:on_message_publish(emqx_message:make(<<"cid">>, 1, <<"v1/gateway/dev001/data">>, <<"{...}">>)).'` 可绕过 MQTT 层直达 exhook→edge→DB 段，单段验证链路。
5. DB 落库列：`iot_message(form, message, created_at)`，message 是 JSON（名字叫 CompressMessage 但不压缩），`Device`/`Payload` 字段可直接提取做对账；created_at 毫秒时间戳
6. bench 的 MQTT clientId 固定（`{prefix}-connNNN`）：每次运行触发 8×connect/disconnect 事件进 edge（form=2/3，量小可忽略），但 clientId 冲突会引发 EMQX session 互踢
7. run-ladder.sh 单次全量（≥3 档）会超 shell 900s 预算（drain 上限 300s/档）——**大档位逐档跑**（`bash run-ladder.sh "700" 60`）
8. ACK 延迟是发送侧 PUBACK 延迟（EMQX 应答），不是 edge 落库延迟；落库延迟用 drain 时长近似，行级延迟需 created_at − 台账时间戳（seq 级对账时一并算）

## 九、遗留（闭环清单）

1. **600/s 精确拐点**：用户中止二分复测；500 安全 / 700 雪崩已确立，600 复测仅精确化拐点位置
2. **seq 级对账**：当前为总数对账（ΔDB vs sent+failed）；seq 级可区分丢失/重复/乱序，需写 DB 侧解压比对脚本（台账 JSON 已导出）
3. **行级端到端延迟**：created_at − 台账发送时间戳分布（数据都在，脚本未写）
4. **优化实验**（版本化对照，沿 E1 方法）：exhook pool_size 调大 / failed_action=ignore / 700/s 持续验证优化效果
5. 环境残留：runtime/edge/licenses/ 现有 1001 个 soak 授权（生产勿用）；DB iot_message 已积累 ~22 万测试数据（分区表，到期自动清理）

## 十、下一步（原闭环清单，已完成部分打勾）

1. ✅ 生成/复用 bench 设备授权：soak-dev-001~1000 现成授权拷贝放行，零代码改动
2. ✅ 阶梯压测：100/300/500/700/1000（+500×90s 综合观测、700×15s 短注入对照）
3. ✅ 三阶段资源采样：docker stats 每 3s（stats.csv 随产物归档）
4. ✅ 总数对账：ΔDB = sent + failed落库（failed=0 档位精确零丢失）
5. ✅ pprof（edge :6264）：500/s 稳态 30s CPU profile，无 CPU 饱和
6. ⏸ 结论回填：本节完成；600/s 精确拐点与 seq 级对账遗留（见九）

## 相关

- 环境编排：`.opencode/tracking/本地服务编排.md`（run.sh 用法/成功判据）
- 方法论来源：`Practice/系统设计/日志系统设计/log-server-mvp/README.md`（E1 诊断、bench-orch 三阶段采样）
- edge 侧运行事实：`rbEdgeServer/.opencode/memory/run-local.md`
- 产物归档：`local/bench/bench-results/`（ladder-20260920-* 阶梯各档、prof-500-103713 pprof+stats+db-plot；台账 JSON、bench 日志、summary.csv、sampler.csv）
