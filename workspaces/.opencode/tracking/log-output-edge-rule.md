---
title: edge / rule 日志输出去向（现状）
type: note
topic: log-output
date: 2026-11-03
updated: 2026-12-24
repo: [rbEdgeServer, rbruleserver, rb_log_go]
summary: 结构化日志只进文件；docker logs 是 fmt 打印；rb_log_go v0.4.0 指标行单独走 stdout
template: note-v1
---

# edge / rule 日志输出去向（现状）

### 2026-11-03
- 核对五仓日志输出去向：rblogserver/rbiotserver/rbIotDataserver 文件+stdout 双写；rbEdgeServer/rbruleserver 结构化日志只进文件，docker logs 主要是 fmt 打印；rule stdout 双写尝试已撤回。

### 2026-11-24
- 文档迁入工作区记忆并记录统一方向（未排期）。

### 2026-12-16
- 复核并转 tracking note：`rb_log_go v0.4.0` 的 `stats.go` 每 60s 用 slog 向 stdout 输出一行指标；更新 fmt.Print 计数（edge 40 / rule 62，含 traceclient 29）与版本/符号锚点；统一方向仍未实施。

### 2026-12-24
- 按 `rbEdgeServer` 12-23 提交 `3ff640d` 复核：清理调试输出（生产代码净删 5 行 `fmt.Print` 相关行，含 2 行注释；有效输出 3 行；订阅成功日志 `Error`→`Info`）；同口径现测 `fmt.Print` edge **53** 处（非测试；remoteEmqxClient 20、localEmqxClient 10、logevent 8、rulego 4、ntp 4、visualdevice 3、其余 4），rule 33（含 traceclient 共 62）未变；统一方向仍未实施。

## 结论

- **结构化应用日志一律只进文件**：`rbEdgeServer` 用共享 `rb_log_go` 包写 `logs/logger.log` + `logger_err.log`；`rbruleserver` 用自家 logrus/lumberjack 写 `log/rulego.log`。
- **`docker logs <container>` 里的内容不是日志包写的**：来自业务代码里的 `fmt.Print*`（edge 53 处、rule 服务侧约 33 处）＋未接管的 stdlib `log`（edge 2 处）＋崩溃栈；`rb_log_go v0.4.0` 另有每 60s 的一行 stdout 指标（见下）。
- 五仓口径分两类：
  - `rblogserver` / `rbiotserver` / `rbIotDataserver`：**文件 + stdout 双写**（`io.MultiWriter(writer, os.Stdout)`）。
  - `rbEdgeServer` / `rbruleserver`：**只写文件**，stdout 只有零散 fmt / 崩溃栈。
- 2026-11-03 曾给 rule 实现 `io.MultiWriter(os.Stdout, lumberjack)` 双写并通过测试（未发版），按用户决定**撤回**，维持现状；统一留待后续，未排期。

## 关键事实

| 服务 | 日志实现 | 默认轮转 | stdout |
|---|---|---|---|
| rblogserver | `cmd/rblogserver/logger.go`：kratos logger + `io.MultiWriter(writer, os.Stdout)` | 30MB / 10 份 / 14 天，硬上限 200/20/30 | 双写 |
| rbiotserver | `log/log.go:75`：`log.SetOutput(io.MultiWriter(writer, os.Stdout))` | 同上（`app_log` 节） | 双写 |
| rbIotDataserver | `internal/pkg/log/app_log.go:111`：同 rbiotserver | 同上 | 双写 |
| rbEdgeServer | 共享 `rb_log_go` 包（模块 `codeup.aliyun.com/638574b811e7e265d480be8a/rb_log_go`；源码在工作区 `z_rb/rb_log_go`）→ `NewLogger` 只挂 lumberjack | `FileConfig` 默认 30/10/14/true/true/info | 只写文件 |
| rbruleserver | `config/logger`：logrus + lumberjack，硬编码 | 50MB / 7 份 / 7 天，gzip | 只写文件 |

- 共享日志包（`rb_log_go v0.4.0`，`/mnt/d/platform/z_rb/rb_log_go`）：结构化日志本体只写 lumberjack 文件（`logData.go` 的 `fmt.Fprintf(loggerFile/loggerErrFile, ...)`），**但 `stats.go` 每 60s 用 `slog` 向 `os.Stdout` 输出一行上行指标**（dropped/send_ok/send_fail/send_slow/cache/chan；不写文件、不进上报队列）。v0.4.0 同时修复了锁外发送与 HTTP 超时分层。
- 共享包拆两个文件：主日志 + `*_err.log`（`errorFilename`）；rblogserver / rule 都是单文件。
- rule 1.1.x 起（当前 `1.2.0`）的关键变化：`rbruleserver.go` 增加 `log.SetOutput(logger.Logger.Writer())`（当前约 :89），把 paho / rulego 等 **stdlib log 归一进文件**；1.0.5 没有这行，stdlib 日志走 stderr → 当时 `docker logs rule` 能看到。
- edge 未接管 stdlib log：`sse/sse.go`（ants 协程 panic）、`data/jwt.go`（Fatal）走 stderr。
- edge 高频 stdout 打印（每消息一行）：
  - `localEmqxClient/localClient.go:196` `local mqtt.client 发布消息成功：...`
  - `endPointClient/sendMsg.go:43` `... - ForwardPhp - (耗时) - code - time - type - data`
  - `remoteEmqxClient/client.go` 20 处、`logevent/client.go` 8 处、`ntp` 4 处、`visualdevice` 3 处等。
- rule 的 fmt 打印多在错误分支：`internal/component/scene_switch_*`、`switch.go`、`smart_plug.go` 等，正常执行不打印；另有 `cmd/traceclient`（29 处）是联调 CLI，不属于服务进程。
- 配置文件里的日志键：edge `rbEdgeServer/run.yaml` 的 `app_log`（Nacos）；rule `config/rule/config/config.conf` 的 `log_file = ./log/rulego.log` + `log_level`（无轮转字段）。

## 边界与坑

- `docker logs` 有输出 ≠ 日志包在工作：那些 fmt 行**不受日志级别、轮转、保留天数控制**，容器重建即丢，也不能按级别过滤。
- 反过来，`docker logs` 为空也不代表进程没起：rule 正常运行时结构化日志全在文件里；判断存活要看 `pgrep`/端口。
- rule 1.1.x 起把 stdlib 日志归一到文件后，现场「升级后 docker logs 变空」的观感变化就来自这一行（当前 1.2.0 仍如此），不是镜像坏；另外 `rb_log_go v0.4.0` 的 stats 指标行仍会在 docker logs 中每 60s 出现一行。
- 结构化日志与 fmt 打印在格式上可区分：文件行形如 `[YYYY-MM-DD HH:MM:SS] [级别] - 函数 | 设备 | 服务 | 版本 | 消息`（共享包）；rule 是 logrus text（`time=... level=... msg=...`）。
- 如果要统一，建议方向（未排期）：
  1. rule 补 `[app_log]` 配置段（filename / max_size / max_backups / max_age / local_time / compress / level，默认 30/10/14/true/true/info，硬上限 200/20/30，语义照抄 rblogserver `resolveAppLog`），并选择是否 stdout 双写；
  2. edge 二选一：共享 `rb_log_go` 包加 tee，或把 53 处 fmt 收进日志包；
  3. 两边都会影响现场 0.77 的可观测习惯，需要同批文档说明。

## 验证与来源

- 代码位置：`rb_log_go/logData.go` + `rb_log_go/stats.go`（共享包）、`rbEdgeServer/rbEdgeServer.go`（`rblog.NewLogger`）、`rbruleserver/config/logger/logger.go`、`rbruleserver/rbruleserver.go`（`log.SetOutput`）、`rblogserver/cmd/rblogserver/logger.go`（`initAppLogger` / `newAppLogWriter`）。
- 现场区分命令：
  ```bash
  docker logs rbedge 2>&1 | head -5                     # 看到 ForwardPhp / local mqtt.client 即 fmt 打印
  docker exec rbedge tail -3 /usr/local/edgeserver/logs/logger.log
  docker logs rule 2>&1 | head -5
  docker exec rule tail -3 /usr/local/rbruleserver/log/rulego.log
  ```
- 计数方法：`grep -rn 'fmt.Print' --include='*.go' . | grep -v _test | wc -l`（2026-12-24 复核：edge 53 / rule 62，rule 含 traceclient 29）。
- 2026-11-03 会话内核对：逐仓读实现 + 本机构建验证；双写改动 `MultiWriter` 曾通过 `go test ./config/logger`，随后按用户要求 `git restore` 撤回。
- 2026-12-16 按 `rbEdgeServer 1.11.3` / `rbruleserver 1.2.0` / `rblogserver 1.2.10` / `rbiotserver 2.8.14` / `rbIotDataserver 1.5.7` / `rb_log_go v0.4.0` 复核。
- 2026-12-24 按 `rbEdgeServer` `3ff640d`（提交日期 2026-12-23）复核日志输出去向与 fmt 计数。
