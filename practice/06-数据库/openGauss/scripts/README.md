# scripts —— openGauss 写入超时监控工具集

> 排查 rbEdgeServer `storage.Write` 5s 超时（openGauss 内部 vs 宿主机系统环境）的监控工具集。
> 运行环境：**openGauss 所在主机（宿主）**，root 用户。数据目录默认 `/userdata/monitor/`。
> 排查方法与判别表见 `Deployment/.opencode/tracking/opengauss.md`。

## 工具总览

| 脚本 | 用途 | 常驻/一次 |
|------|------|-----------|
| `monitor.sh` | **长期监控（核心）**：5s 采样 CSV（probe 耗时/checkpoint/磁盘 IO/会话）+ 事件快照 | 常驻 |
| `iotrace.sh` | 进程级写入溯源：谁在写磁盘（/proc/<pid>/io 增量） | 两者皆可 |
| `diskbench.sh` | 磁盘基线测试：该机写路径物理上限（判"超载 vs 异常"参照） | 一次 |
| `diskstats.sh` | 磁盘 IO 1s 增量速查（轻量版，手动排查用） | 一次 |
| `probe.sh` | 慢窗口探测：单条 INSERT >1s 即抓 pg_stat_activity 快照 | 一次 |
| `stats.sh` | 容器 CPU/内存/blockIO + 主机内存，每 10s | 一次 |
| `bgwriter.sh` | checkpoint 计数监控，每 10s | 一次 |
| `run.sh` | RC1/RC3 对比压测一键采集（清表→监控→归档 tar.gz） | 一次 |

> `bgwriter.sh` / `stats.sh` / `diskstats.sh` 功能已被 `monitor.sh` 覆盖（含于 CSV 与事件快照），仅压测场景或手动排查使用。

## 部署与前置

```bash
# 1. 拷贝脚本到目标机
scp -r scripts/ root@<host>:/usr/local/monitor/   # 或直接放 /userdata/monitor/
cd /usr/local/monitor
chmod +x *.sh                                     # ⚠️ scp 后无执行权限，须赋 x（或始终用 bash x.sh 调用）

# 2. 前置检查（脚本预检会做，这里确认环境）
docker ps | grep opengauss                    # 容器名（默认 opengauss，可用 CONTAINER 覆盖）
docker exec opengauss env | grep -i gauss     # OG_HOME 默认 /usr/local/opengauss
# 数据库用户默认 gaussdb / Password@1234，可用 GSQL_USER / GSQL_PASS 覆盖
```

## 一键部署（nohup 后台进程）

```bash
cd <脚本所在目录>        # 目标机上的 scripts 目录（含 monitor.sh/iotrace.sh）
./install-monitor-service.sh 30
# 参数=iotrace 间隔秒（默认 30）
```

动作：chmod +x → 停旧实例 → nohup 后台启动 monitor + iotrace（原地运行，无拷贝、无开机自启）。

- 机器重启后恢复：回到该目录重新执行本脚本即可
- 停止：`pkill -f "<脚本目录>/monitor.sh"` + `pkill -f "<脚本目录>/iotrace.sh"`
- 进程确认：`ps -ef | grep -E "monitor.sh|iotrace.sh"`

## 一、monitor.sh —— 长期监控（核心）

```bash
./monitor.sh start     # nohup 后台启动（首次自动建探测表）
./monitor.sh status    # 运行状态 + 探测健康 + 最近 5 行 + 事件数
./monitor.sh stop      # 停止
```

- 数据目录默认 `/userdata/monitor/`，覆盖：`DATA_ROOT=/xxx ./monitor.sh start`
- 探测库默认 `rb_log rb_edge`（不存在的库自动跳过），覆盖：`PROBE_DBS="rb_log" ./monitor.sh start`
- 输出文件：
  - `2026-08-27.csv` 采样行（ts,probe_ms,timed,req,sync_ms,buf,io_ms,write_kb,active,waiting,w_ms,io_active,wio_ticks,nr_dirty）
  - `events.log` 事件快照（触发：`probe>1s` 或 `io_ms>1000` 或 `write_kb>50MB/5s`；含 pg_stat_activity + checkpoint 计数 + **WAL 位置** + 进程写入溯源 top10 + 盘级 I/O）
  - `monitor.log` 脚本日志（启动/停止/事件/探测状态翻转）
- **重要**：`write_kb/io_ms` 为整盘计数（/proc/diskstats），含同机所有容器与进程

## 二、iotrace.sh —— 进程级写入溯源

```bash
./iotrace.sh top 5      # 前台：采样 5s 后输出 top 写入进程
./iotrace.sh log 30      # 后台常驻：每 30s 记 top5 到 iotrace.log（建议生产机常驻）
./iotrace.sh status      # 后台状态 + 最近 5 行
./iotrace.sh stop        # 停止
```

- 读 `/proc/<pid>/io` 的 write_bytes 增量，写者名=write() 执行者；bash 名=内建重定向/解释执行；子进程独立记账
- 短命进程可能漏采（采样间隔内退出后 /proc 不可读）；事故现场追查主力是 monitor 事件快照的溯源段，iotrace 作常态留证

## 三、diskbench.sh —— 磁盘基线（判断"超载 vs 异常"参照）

```bash
./diskbench.sh quick       # dd 顺序写/读吞吐（零依赖，推荐先跑）
./diskbench.sh wal         # WAL 模拟：fio 8k+fsync，p99 提交延迟（需 fio）
./diskbench.sh full        # seqw + randrw + wal 三段全量（需 fio）
```

- `TARGET_DIR` 默认 `/userdata`（数据盘挂载点），`SIZE` 覆盖总写入量；结果 `$TARGET_DIR/diskbench-<时间戳>.log`
- 跑在**宿主 root**，TARGET_DIR 必须是被测磁盘真实挂载点（脚本校验，防测到内存/页缓存）
- 建议每台生产机建一次基线：之后事故窗口 io_ms/write_kb 与基线对比可判断磁盘是否被外部写打爆

## 四、排查期手动工具

```bash
./diskstats.sh sda     # 磁盘 IO 1s 增量：io_ms（持续 900+ 高负载）、write_kb
./probe.sh             # 单条 INSERT 慢窗口探测，>1s 抓 pg_stat_activity 快照
./stats.sh             # 容器 CPU/内存/blockIO + free，每 10s
./bgwriter.sh          # checkpoint timed/req/sync_ms/buf 计数，每 10s
```

## 常用环境变量（三个脚本共用）

| 变量 | 默认 | 说明 |
|------|------|------|
| `GSQL_USER` | `gaussdb` | 数据库用户 |
| `GSQL_PASS` | `Password@1234` | 密码 |
| `CONTAINER` | `opengauss` | openGauss 容器名 |
| `OG_HOME` | `/usr/local/opengauss` | 容器内安装目录 |
| `DATA_ROOT` | `/userdata/monitor` | 数据输出目录 |

## 生产部署建议

1. 一键部署：在脚本目录执行 `./install-monitor-service.sh 30`（nohup 后台进程：monitor + iotrace 常驻；机器重启后回该目录重跑）
2. `diskbench.sh quick` 建基线（跑一次即可，判断"超载 vs 异常"参照）
3. 慢查询日志调 1s：`gs_guc reload -D <data> -c "log_min_duration_statement=1s"`（omm 用户）
4. 超时事件后按 SOP §六 动作清单取证
