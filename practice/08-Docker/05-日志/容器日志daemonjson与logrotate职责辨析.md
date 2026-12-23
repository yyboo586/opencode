---
type: analysis
repo: Deployment2
tags: [容器日志, daemon.json, logrotate, json-file, stdout, 日志轮转, stdout通道]
date: 2026-10-15
---

# 容器日志轮转：daemon.json log-opts 与 logrotate 职责辨析（Q-A 蒸馏）

## 问题（三连问）

1. 边缘 1.7.1 的 Redis 既装了 logrotate，又有 daemon.json 500m×3——二者限制的是同一个东西吗？能达到同一效果吗？
2. 中央 1.7.0 没有这个 logrotate 任务，是因为它需要 root 权限吗？
3. 「daemon.json 管的是 stdout 到文件的大小，logrotate 管任意文件的体积大小」——这样理解对吗？

## 蒸馏结论

### 1. 不是同一个东西，互不替代；两套机制各管一条日志通道

| | daemon.json log-opts | /etc/logrotate.d/\<app\> |
|---|---|---|
| 目标文件 | docker 引擎用 json-file 驱动落盘的容器 **stdout/stderr 流**（`<data-root>/containers/*/*-json.log`） | 配置里指定的**任意路径文件**（谁写的无所谓） |
| 写入者 | dockerd（引擎侧收集） | 容器内应用进程自己写 |
| 触发机制 | **体积事件驱动**：单文件写满 max-size 立即轮转 | **时间驱动**：cron 到点才转（daily/weekly） |
| 上限性质 | 500m×3 = 1.5GB/容器，即时封顶 | 默认不看体积；轮转点之间单文件可无限涨 |
| 进程持有 fd 场景 | 不存在此问题（驱动自己换文件） | 必须 copytruncate + delaycompress，否则进程继续写旧 inode |

边缘 1.7.1 实锤：

- `config/daemon.json`：`"log-opts": {"max-size":"500m", "max-file":"3"}`，`data-root=/userdata/docker`
- `sh/install_redis.sh`：写 `/etc/logrotate.d/redis`，`daily / rotate 3 / compress / delaycompress / copytruncate`，目标 `/userdata/local/redis/logs/*.log`；**未配 maxsize**，完全日粒度
- `config/redis.config`：`logfile /tmp/logs/redis.log`（bind mount 到宿主）→ Redis 进程日志走文件，**stdout 几乎为空**

⟹ 边缘 1.7.1 的 Redis 是**双通道且互不重叠**：文件通道归 logrotate，stdout 通道（接近空载）归 daemon.json。删掉任何一个，另一通道照常工作、被删通道的文件即刻裸奔——两套并存是全覆盖，不是冗余。

附带发现（不影响主结论）：`install_opengauss.sh` 显式重复 `--log-driver/--log-opt`（与 daemon.json 同值，双层来源）；`clear_log.sh` 路径 `/userdata/docker` 与 daemon.json `data-root` 一致，但只匹配 `*-json.log` 文件名，未覆盖 redis 文件通道（该通道在 logrotate 3 份归档内自循环，现状自洽）。

### 2. 中央 1.7.0 退场 logrotate：确凿，root 正是记录在案的原因

README §差异表（`中央服务器/1.7.0-成都银行/arm/README.md` #8/#9）：

- **#8 应用日志轮转**：root 写 `/etc/logrotate.d/{nacos,redis}` + cron.daily → **退场**；根因 = 部署用户无 root，`/etc/logrotate.d/` 与 root crontab 均写不了
- **#9 docker 日志清理**：root crontab 每天 3:00 `clear_log.sh` 清零 json 日志 → **移除**，理由同 #8（"部署用户对 root 属主 docker 日志无写权限"）

替代承接：

- `config/redis/redis.conf` 改 `logfile ""`——日志走 stdout，上限归 daemon.json 的 json-file 500m×3（模板随包）
- 内置 Nacos 靠**容器内 logback 自轮转**（单文件 10MB、总量 50MB、留 7 天）
- `clear_log.sh` 同步退场的逻辑：500m×3 是真上限，"每天清零"是给无上限形态的兜底，上限存在后无意义

中央 1.6.0 对照（板端 root 形态，全量保留）：`install_redis.sh` 装 redis_logrotate、`install_nacos.sh` 写 `/etc/logrotate.d/nacos`、`delete_all_data.sh` 清单含两份 logrotate 配置。

⟹ 中央 1.7.0 是**有意设计的单通道架构**（全部日志押 daemon.json 一条通道），不是遗漏；root 权限缺失（`/etc/logrotate.d/` 与 root crontab 都写不进去）是退场动因，`logfile ""` 转异 stdout 是配套。

### 3. 理解校准

- ✅ 对的部分：json-file 只管「stdout/stderr → \*-json.log」这一条特定通道；logrotate 配哪个路径就管哪个，任何进程的任何文件都可以
- ❌ 修正：「logrotate 管体积大小」不准确。logrotate 本职是**轮转节奏 + 留存份数**（daily × rotate 3 + compress），体积默认**不参与触发**；`maxsize` 是可选附加条件，且受 cron 频率限制（daily 跑的 cron 配了也只等于日粒度）。同样体积语义（即时封顶）只有 json-file 侧存在。

一句话校准版：**json-file 按"体积"管一条 stdout 通道；logrotate 按"时间"管任意文件，体积只是可选的辅助条件。**

## 三形态通道矩阵（跨版本速查）

| 形态 | 部署权限 | Redis 日志通道 | 兜底机制 | 单日无上限风险 |
|---|---|---|---|---|
| 中央 1.6.0（板端内置） | root | 文件 + logrotate（daily×3） | daemon.json 管 stdout（真上限未知） | 有 |
| 中央 1.7.0-成都银行 | 部署用户无 root | 仅 stdout（`logfile ""`） | daemon.json 500m×3 即时封顶 | 无 |
| 边缘 1.7.1 | root | 文件（logfile /tmp/logs/redis.log）+ logrotate | daemon.json 管 stdout（基本空载） | 有 |

反直觉结论：中央 1.7.0 退 logrotate 看似"少一层防护"，实际换来**实时体积硬封顶**（代价 = 日志变 json 格式，检索走 `docker logs`，可读性差于 redis.log）。对无 root、日志量不可控的客户环境是更硬的保障。

## 风险与核查

中央 1.7.0 的防护完全押注**客户 docker 真的加载了 log-opts**：改 daemon.json 需重启 dockerd；比重启**更老的存量容器不会继承**新 opts（重启后新启的才继承）。现场核查命令：

```bash
docker inspect <容器> --format '{{.HostConfig.LogConfig}}'
# 期望输出: {json-file map[max-file:3 max-size:500m]}
```
