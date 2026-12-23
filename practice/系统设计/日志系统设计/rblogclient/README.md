# rblogclient（v1 非阻塞直发客户端，代码主维护地）

> **2026-09-29 起为唯一维护地**：2026-09-07 自工作区同级仓库 `rblogserver/../rblogclient/` 归档至本目录；2026-09-29 并入工作区最新版（日志级别 0..3 对齐服务端 proto + 压测数据补全）后，工作区原副本已移除。
> 设计文档见上级目录 `client-v1-非阻塞最小直发.md` / `client-v2-内存直发落盘兜底.md`；压测数据结论见 v2 文档 §十。
> 压测脚本（`../log-server-mvp/` 的三个脚本 + 本目录 `scripts/run-bench.sh`）均按本目录定位 `bin/bench`。

## 内容

| 路径 | 说明 |
|------|------|
| `client.go` | 非阻塞客户端 v1：`NewClient(opts)` → `client.LogEvent(e)`，有界 channel + N worker 并发逐条直发（`Options.Workers`，默认 4），超载/失败丢弃 + 原子计数；含 nextID 时钟回退防护（2026-09-07 修复）；日志级别 0..3（DEBUG/INFO/WARN/ERROR，2026-09-22 对齐服务端 proto LogLevel） |
| `client_test.go` | 单测（captureServer 假服务端）：自动填充/字段保留/nil no-op/失败计数/溢出不阻塞/Close 排空/时钟回退无碰撞 |
| `cmd/bench/main.go` | 阶梯压测工具：`-rate -clients -duration -payload`，输出 JSON 摘要 + CSV 采样 |
| `scripts/run-bench.sh` | 压测编排：依赖检测（容器名自动探测）→ 构建 → 起服务端 → L1/L2/L3 阶梯 → 数据收集落 `bench-results/<ts>/` |
| `scripts/bench-results/` | 压测数据（**git 忽略，本地证据**）：`20260907-094012/` 有效基线（L1 零丢失零重复）；`20260907-111525/` 批量档；`20260907-092847/` 修复前对照（含 nextID 碰撞数据）；`20260904-175939/` 首轮（服务端未就绪，无效） |

## 用法

```bash
# 前置：run-local 起 opengauss + redis + nacos，Nacos 播种 run.yaml（group=log_server）
bash scripts/run-bench.sh                          # 默认 L1:115/s L2:1150/s L3:11500/s
bash scripts/run-bench.sh -levels "L1:115:60:1:512" # 自定义阶梯 name:rate:duration_s:concurrency:payload
bash scripts/run-bench.sh -keep-server              # 压测后保留服务端（调试）

# 单轮手动压测（不开服务端）
go run ./cmd/bench -endpoint http://127.0.0.1:18008 -rate 115 -duration 60s -payload 512
```

## 压测结果速览

**单条档（20260907-094012）**

| 级别 | 目标 | 实发 | 丢弃 | 实测吞吐 | DB 落库 |
|------|------|------|------|---------|---------|
| L1 115/s | 6900 | 6900 | 0 | 115/s | 6900（100%） |
| L2 1150/s | 61715 | 16612 | 74% | 255/s | 16612 |
| L3 11500/s | 189393 | 15652 | 97% | 240/s | 15652 |

结论：单条链路服务端吞吐天花板 ≈ 250~270 条/s；突发丢弃 74%~97% → v2 批量 + 落盘兜底价值实证（详见 v2 文档 §十）。

**批量档（20260907-111525，服务端批量消费上线后）**

| 级别 | 目标 | 实发 | 丢弃 | 实测吞吐 |
|------|------|------|------|---------|
| L1 115/s | 6900 | 6900 | 0 | 115/s |
| L2 1150/s | 65169 | 62890 | 2279 发送失败 | 1048/s |
| L3 11500/s | 278530 | 83000 | 195530 队列溢出 | 1315/s |

结论：批量消费后 L2 255→1048/s、L3 240→1315/s（4~5x）。消费端多 consumer 极限（~4900/s）与全链路结论见 v2 文档 §十。

## 已知事项

- 压测原始服务端日志（server-stdout.log / server-app.log，共 ~200MB）不在本目录（数据已提炼进 v2 文档 §十），需要时跑 `run-bench.sh` 重新生成
- `bin/` 为编译产物目录（git 忽略），二进制按需重建：`go build -o bin/bench ./cmd/bench`
- `go.mod` 模块名 `rblogclient`，独立可构建（`go build ./...` / `go test ./...`）
