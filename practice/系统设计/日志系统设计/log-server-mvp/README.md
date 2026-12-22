# log-server-mvp — 日志服务最小可用版本（版本化压测）

> ⚠️ **不再可编译（2026-10-11）**：依赖的 `benchmark/executor` 已随 `06-数据库/benchmark/` 归档删除（`/tmp/opencode/benchmark-archive-20261011/`，git 历史可查）；`go.mod` 的 `replace benchmark` 失效。本目录仅作压测结论与历史档案保留。
>
> 自研 MVP 服务端，用于**版本化极限压测**：同一份客户端（`../rblogclient/`）打所有版本，每次优化有对照基线。
> 不依赖 rblogserver 仓库代码；DB 写入曾复用预研库 executor（`replace` 引用 `06-数据库/benchmark`，已失效）。

## 版本矩阵

| 版本 | 启动参数 | 消费模式 | 实测极限（2026-09-07） |
|------|---------|---------|----------------------|
| V1 | `-mode single` | 逐条 INSERT + 单 consumer | ~370/s（清积压速率） |
| V2 | `-mode batch` | 批量 UpsertBatch + 单 consumer | ~1700/s |
| V3 | `-mode batch -consumers 4` | 批量 + 4 consumer 并行 | ~4900/s |

## 用法

```bash
# 构建
go build -o bin/log-server-mvp .

# 手动启动（V3 示例）
./bin/log-server-mvp -mode batch -consumers 4 -addr 127.0.0.1:18008 \
  -dsn "postgres://test_user:Test@1234@127.0.0.1:5432/test_db_pg" -truncate

# 版本化压测（自动：清环境 → 起服务端 → N×8 workers 注入 → 追平 → 对账）
bash bench.sh <mode> <consumers> <进程数> <时长秒>
bash bench.sh single 1 2 30    # V1
bash bench.sh batch 1 2 30     # V2
bash bench.sh batch 4 3 30     # V3
```

## 参数

| 参数 | 默认 | 说明 |
|------|------|------|
| `-mode` | batch | `single`（逐条 INSERT）/ `batch`（批量 UpsertBatch） |
| `-consumers` | 1 | consumer goroutine 数（>1 时 consumerName 自动 consumer-1..N） |
| `-addr` | :18008 | HTTP 监听地址 |
| `-dsn` / `-driver` | test_db_pg / pgx | DB 连接（pgx=openGauss，mysql=MySQL） |
| `-redis` / `-redis-pass` | 127.0.0.1:6379 / Test@1234 | Redis |
| `-stream` / `-group` | rb:logevent:stream / rb-log-server | Stream 与 consumer group |
| `-read-count` / `-block-ms` | 10 / 5000 | XReadGroup 参数 |
| `-stream-max-len` | 500000 | Stream 上限（满则 503） |
| `-truncate` | false | 启动时清空 rb_log_event（压测基线） |

## 契约（对齐 rblogserver）

- `POST /save/log/v2`，JSON camelCase，字段同 `rblogclient.LogEvent`
- 校验：`id>0`、`timestamp>0`、`message` 非空 → 400
- Stream 满 → 503（`STREAM_FULL`）；成功 → 200 `{}`
- 幂等：重复 id 由 PK/UNIQUE 冲突跳过（V1）或 MERGE COALESCE 收敛（V2/V3）

## 关键实现

- **executor 复用**：`go.mod` `replace benchmark => ../../../06-数据库/benchmark`，直接调 `executor.UpsertBatch`（双方言 SQL + COALESCE 幂等，集成测试已过）
- **多 consumer**：`startConsumers` 生成 N 个独立 consumerName 实例（consumer-1..N），Redis group 组内自动负载均衡；各实例独立 PEL
- **容错**：批内按 id 去重（MERGE 源内重复 id → 23505）；批量 23505/40P01（跨 consumer 并发/死锁）降级逐条（单行 MERGE 天然不死锁）
- **消费即删**：XACK+XDEL Lua 原子执行

## 压测结果（2026-09-07）

| 版本 | 注入 | sent | DB | 差（幂等收敛） | 503 | batchFailed | 追平 |
|------|------|------|-----|--------------|-----|-------------|------|
| V1 single-c1 | 2×8w 6081/s | 182447 | 175039 | 7408 | 0 | 0 | 300s |
| V2 batch-c1 | 2×8w 5359/s | 160777 | 153543 | 7234 | 0 | 0 | 72s |
| V3 batch-c4 | 3×8w 5035/s | 151057 | 136651 | 14406 | 0 | 0 | 15s |

> 差 = 多进程 nextID 同毫秒碰撞被幂等收敛，**零丢失**。报告在 `bench-results/<mode>-c<N>-<ts>/`。

## E1 瓶颈诊断（2026-09-07）

结论：**无组件 CPU 饱和**（4×8w 5091/s 注入下：注入进程各 ~100%、MVP ~1.3 核、redis ~0.3 核、openGauss ~0.4-0.9 核）；
消费端 ~5-6k/s 非硬墙，由 DB 提交延迟主导；原 bench-window 扫描单进程注入上限 ~5.6k/s，9000+ 档位失真。
详见 `bench-results/E1-diag-c4-20260907-163946/report-E1诊断.md`。

## 资源限制与组件资源统计（2026-09-07 iso 系列）

工具 `bench-orch.py`（入库）：单进程多 client 注入（对账干净）+ 每 2s 全组件资源采样（baseline/inject/drain 三阶段）；
隔离环境 redis-diag:6380 + opengauss-diag:5433。

```bash
# 宿主跑（资源不限）
python3 bench-orch.py --mvp host --consumers 8 --clients 16 --duration 60 --tag <名> \
  --redis-addr 127.0.0.1:6380 --redis-container redis-diag
# 1C/256M 容器跑
python3 bench-orch.py --mvp container --container log-server-mvp-1c --cpu-limit 1 --mem-limit 256m \
  --consumers 8 --clients 16 --duration 60 --tag <名> --redis-addr 127.0.0.1:6380 --redis-container redis-diag
```

结论：MVP CPU 恒 ~103-127% 与 consumer 数无关（延迟 bound，非 GOMAXPROCS 限制）；
**1C 限制下 MVP 打满 99%（Go 自动 GOMAXPROCS=1），吞吐仅 -13%**；256M 内存无压力（RSS 34MB）。
详见 `bench-results/iso-report-资源限制与组件统计.md`。

## 已知限制

- 无 Trace 链路（只做 LogEvent）
- 无 PEL 崩溃恢复（重启后 PEL 消息由 Redis 保留，但 MVP 不主动重读）
- 无鉴权/脱敏（压测环境）
