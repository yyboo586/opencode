---
title: rb_trace 链路追踪巡检 SQL 手册（v1.2.1 基线）
type: note
topic: rblogserver-trace-sql
date: 2026-09-20
updated: 2026-12-16
repo: rblogserver
summary: v1.2.1 时期 rb_trace 巡检 SQL 与 DB 超时排查记录；表结构/接口已变化，归档备查
template: note-v1
---

> 2026-12-16 归档说明：本文基于 rblogserver v1.2.1（2026-09-20/23），现行表结构、慢链接口与状态编码已变化，保留作历史 SQL 与故障复盘备查；现行实现以 `rblogserver/internal/data/trace.go`、`api/rblog/v1/rb_log.proto` 与 `CHANGELOG` 为准。

> 2026-09-21 补充：慢链 Top-N 已 API 化——`GET /query/log/trace/slowest?window_days=&limit=`（缺省 1 天即 now−24h/3 条，上限 30 天/10 条，越界 400；2026-09-23 契约调整：原 window_minutes 分钟窗口废除、span_count/error_span_count 响应字段废除、e2e_ms → total_cost、status 输出枚举值名字符串），返回链级摘要 + 链内 span 按开始时间升序（traceclient 同语义）；手工 SQL 仅余单链下钻场景。索引瘦身：idx_parent_time 已随 change add-slowest-traces-api 删除（死索引）。

# rb_trace 链路追踪巡检 SQL 手册（v1.2.1 基线）

### 2026-09-20
- 基于 v1.2.1 生产数据沉淀 `rb_trace` 巡检 SQL、DB 超时排查与基线画像。

### 2026-09-23
- 补充慢链 Top-N API 化与契约调整说明。

### 2026-12-16
- 复核确认内容已过时：`rb_trace` 改为日分区；新增 `rb_trace_summary` 与 `timeout_ms`/`operation`/`resource_type`/`state_before`/`state_after`/`error_code` 等列；状态改 int32（0–3）、慢链查询路径迁至 `/api/v1/rb-log-server/*`、v1.2.8 增加日慢链接口与参数上限调整。本文转 tracking note 并归档。

> v1.2.1 热更新上线后（2026-09-20，172.172.0.23）基于真实生产数据沉淀的分析 SQL。
> 执行环境按 SQL 分：①⑦⑧等标"gsql 直查"的贴到中央服务器 gsql 会话（生产库 rb_log）；B 节 pg_log 扫描在生产机 shell；本地 run-local 容器另有等效命令并已标注区分。
> 表结构权威：internal/data/trace.go（rb_trace 按 timestamp 月 RANGE 分区，date/时间戳均为 BIGINT 毫秒）。

## 表结构速查（写 SQL 需要知道的语义）

| 字段 | 类型 | 语义 |
|------|------|------|
| timestamp | bigint 毫秒 | Span 创建时间（分区键，月分区） |
| trace_id | varchar(36) | 整条调用链 ID |
| span_id | varchar(36) | 单节点 ID（与 timestamp 组成 UNIQUE） |
| parent_span_id | varchar(36) | 空字符串 = 根 Span |
| status | smallint | **1=成功 2=失败 3=超时**（合法域 [1,3]） |
| cost_ns | bigint | 耗时纳秒（÷1e6 = ms） |
| start_time_unix_nano / end_time_unix_nano | bigint | 纳秒时间戳 |
| name | varchar(128) | 操作名（如 rulechain.execute xxx / mqtt.publish topic） |
| resource_id | varchar(128) | 资源 ID（rbruleserver 上报时携带 device.id） |
| http_route / http_request_method / http_response_status_code | - | HTTP 语义字段（logserver 自身上报时才有值） |
| user_id / tenant_id | varchar(64) | 当前 rbruleserver 上报为空串（上游行为，非丢失） |

毫秒转本地时间统一写法：`to_timestamp(timestamp/1000.0) AT TIME ZONE 'Asia/Shanghai'`

## SQL 清单（复制即用）

### ① 调用画像：按操作名统计次数+耗时（最常用，日常巡检首查）

```sql
SELECT name, count(*) AS cnt,
       round(avg(cost_ns)/1e6, 2) AS avg_ms,
       percentile_cont(0.95) WITHIN GROUP (ORDER BY cost_ns)/1e6 AS p95_ms,
       max(cost_ns)/1e6 AS max_ms
FROM rb_trace GROUP BY name ORDER BY cnt DESC;
```

### ② 错误/超时定位（status=2/3 出现时的排障入口）

```sql
SELECT name, status, error_code, count(*),
       to_timestamp(min(timestamp)/1000.0) AT TIME ZONE 'Asia/Shanghai' AS first_seen,
       to_timestamp(max(timestamp)/1000.0) AT TIME ZONE 'Asia/Shanghai' AS last_seen
FROM rb_trace
WHERE status <> 1
GROUP BY name, status, error_code;
```

### ③ 时间趋势：每小时调用量与平均耗时

```sql
SELECT to_char(to_timestamp(timestamp/1000.0) AT TIME ZONE 'Asia/Shanghai',
               'MM-DD HH24:00') AS hour,
       count(*) AS cnt,
       round(avg(cost_ns)/1e6, 2) AS avg_ms
FROM rb_trace GROUP BY 1 ORDER BY 1;
```

### ④ 慢调用 TOP 20（阈值 10ms，按需改 WHERE）

```sql
SELECT to_timestamp(timestamp/1000.0) AT TIME ZONE 'Asia/Shanghai' AS ts,
       name, trace_id, cost_ns/1e6 AS cost_ms, http_route, resource_id
FROM rb_trace
WHERE cost_ns > 10000000
ORDER BY cost_ns DESC LIMIT 20;
```

### ⑤ 链路完整性核对

```sql
SELECT count(*) AS total_spans,
       count(DISTINCT trace_id) AS traces,
       count(*) FILTER (WHERE parent_span_id = '') AS root_spans,
       count(*) FILTER (WHERE parent_span_id <> '') AS child_spans
FROM rb_trace;
```

健康判据：`root_spans = traces`（每条链恰一个根）；不等 = 链路断残（上游上报不全或消费丢消息）。

### ⑥ 分区健康巡检（行落区分布）

```sql
SELECT pr.relname AS partition,
       count(*) AS rows,
       to_timestamp(min(t.timestamp)/1000.0) AT TIME ZONE 'Asia/Shanghai' AS min_ts,
       to_timestamp(max(t.timestamp)/1000.0) AT TIME ZONE 'Asia/Shanghai' AS max_ts
FROM rb_trace t JOIN pg_partition pr ON pr.oid = t.tableoid
GROUP BY pr.relname ORDER BY pr.relname;
```

补充（分区清单与上界，判断预建是否跟上）：

```sql
SELECT relname FROM pg_partition
WHERE parentid = (SELECT oid FROM pg_class WHERE relname = 'rb_trace') AND parttype = 'p'
ORDER BY relname;
```

### ⑦ 单条链路全展开（从 ④慢调用 或 ②错误 记录下钻）

```sql
SELECT span_id, parent_span_id, name, status,
       cost_ns/1e6 AS cost_ms,
       to_timestamp(timestamp/1000.0) AT TIME ZONE 'Asia/Shanghai' AS ts
FROM rb_trace
WHERE trace_id = '<trace_id>'   -- ← 替换
ORDER BY start_time_unix_nano;
```

预期形态：根 span（parent_span_id=''，http_route 有值）→ rulechain.execute → node_* → mqtt.publish，同 trace_id 串成一条链。

### ⑧ 按设备（resource_id）维度的调用画像

```sql
SELECT resource_id, count(*) AS cnt,
       round(avg(cost_ns)/1e6, 2) AS avg_ms,
       max(cost_ns)/1e6 AS max_ms,
       to_timestamp(max(timestamp)/1000.0) AT TIME ZONE 'Asia/Shanghai' AS last_seen
FROM rb_trace
WHERE resource_id <> ''
GROUP BY resource_id ORDER BY cnt DESC LIMIT 30;
```

## DB 层超时排查（中央服务器 openGauss 是否有超时/慢查询）

> 两类证据源：① 业务数据侧（rb_trace status=2/3，客户端感知的失败/超时）；② DB 服务端侧（pg_log 被取消的语句 = 客户端 ctx 超时主动取消 SQL 的显性信号）。
> rblogserver 超时模型见 openspec/specs/timeout-budget/spec.md（在线请求 = HTTP/gRPC 全局 timeout；DB 无 deadline 时由 rbstorage DefaultTimeout 5s 兜底；opengauss-ops skill：`cancel due to user request` = 业务 SQL 挂起被 ctx 取消）。

### A. 业务侧：失败/超时 span 计数（gsql 直查）

```sql
SELECT count(*) FILTER (WHERE status=2) AS failed,
       count(*) FILTER (WHERE status=3) AS client_timeout,
       count(*) AS total
FROM rb_trace;
```

### B. DB 服务端：pg_log 被取消语句扫描（服务器 shell，非 gsql）

pg_log 路径按环境区分（log_directory=pg_log）：
- **中央服务器（生产机）**：`/userdata/local/opengauss/data/pg_log/`（opengauss-ops 2026-09-07 生产巡检实证路径；拿不准在 gsql 以 omm 跑 `SHOW log_directory;`）
- **本地 run-local 容器**：容器内 `/var/lib/opengauss/data/pg_log/`

```bash
# 中央服务器（生产机）直接扫描
grep -c 'canceling statement' /userdata/local/opengauss/data/pg_log/*.log
grep 'canceling statement' /userdata/local/opengauss/data/pg_log/postgresql-<最新>.log | tail

# 本地 run-local 容器
docker exec -u root opengauss bash -c \
  "grep -c 'canceling statement' /var/lib/opengauss/data/pg_log/postgresql-*.log"
```

判读（opengauss-ops skill 结论）：
- **先看取消原因**（`grep 'canceling statement' ... | tail -1` 看行尾短语）：
  - `due to autovacuum task timeout` = openGauss 自动清理任务超时，**DB 内部自维行为，与业务无关，无需处理**
  - `due to user request` = 客户端主动取消（rblogserver 全局/兜底 ctx 到期或断连）——**需要排查**（对照同一时刻 rblogserver 的 app.log：容器部署跑 `docker exec <容器> grep -c 'context deadline exceeded' /usr/local/rblogserver/logs/app.log`）
- `due to user request`：少量零星 + 业务侧无 status=2/3 → 多为客户端断连噪声；批量出现 → 慢查询/锁等待
- 2026-09-20 实测：本地 run-local 容器 3 条 `user request`（当日重启/联调窗口噪声，伴生 xa 时间戳异常）；**中央服务器 94 条全部 `omm@rb_center_data due to autovacuum task timeout`（全量 awk 分组核实，无混入；每 10 分钟 1 条全天规律 = 该库 autovacuum 周期超时节拍）——与 rblogserver 无关，业务零影响**（当日 `user request` 为 0，09-03~09-19 全部日志 0 条取消）
- 全量归因核实命令（按用户+库+原因分组，一条定性所有取消来源）：

```bash
grep 'canceling statement' postgresql-YYYY-MM-DD.log | \
  awk '{print $4, $5, substr($0, index($0,"due to"))}' | sort | uniq -c | sort -rn
```

### C. 实时挂起检查：pg_stat_activity（gsql 直查，看当下有无 SQL 卡住）

```sql
SELECT datname, pid, usename, state,
       now()-query_start AS dur,
       left(query, 80) AS query
FROM pg_stat_activity
WHERE datname = 'rb_log' AND state <> 'idle'
ORDER BY dur DESC;
```

判读：`active` 且 dur 秒级增长 = SQL 正在挂起（对照 query 内容定位来源）；`idle in transaction` > 0 且持续 = 事务未提交泄漏（连接池耗尽前兆）。健康态：仅瞬时的 self 查询（本次查询自身）。

### D. autovacuum task timeout 的成因（为什么会出现这条日志）

`canceling statement due to autovacuum task timeout` 的机制：openGauss autovacuum（自动清理死元组）受 `statement_timeout` 约束——**单表清理耗时超过 statement_timeout 就被取消**，下轮 naptime（默认 600s=10min）再来。

触发条件 = 死元组量大 × 清理慢：
1. **autovacuum_naptime=600s**（实测值，即"每 10 分钟"节拍来源）：autovacuum 每 10 分钟唤醒一轮，逐库逐表清理
2. **statement_timeout**（中央服务器该库可能设了较小值，如 10min 级）：单表 vacuum 超时即取消。本地实测 statement_timeout=0（不限）——中央服务器若设了值，就是超时直接原因
3. **死元组积压大**：表频繁 UPDATE/DELETE（未 VACUUM 的死元组堆积）→ 单表清理耗时长 → 撞 statement_timeout
4. **vacuum_cost_delay=20ms**（实测值）：成本延迟限流拖慢清理速度，大表更容易超时

关键判别：**超时的表是谁？**（pg_log 那行日志只报库不报表；用户是 omm、库是 rb_center_data）——rb_center_data 是中央服务器上另一个业务库（非 rb_log）。若该库有高频写入删除的大表，autovacuum 清它时超时，**锅在 rb_center_data 的业务写入模式/死元组堆积，与 rblogserver 的 c_log/rb_trace 无关**：
- rblogserver 的 rb_log 库：c_log 走分区 DROP（数据过期直接删分区，无行级 DELETE 死元组）；rb_trace 过期清理 openGauss 路径也走分区 DROP（CleanExpired 仅 MySQL 用行级 DELETE）——**rb_log 库几乎不产生死元组，autovacuum 压力极小**（本地实测 c_log/rb_trace n_dead_tup=0、autovacuum_count=0）
- rb_center_data 频繁 autovacuum 超时 → 建议排查该库的死元组大户：`SELECT relname, n_dead_tup FROM pg_stat_user_tables WHERE relname IN (该库表) ORDER BY n_dead_tup DESC;`

**2026-09-20 实测 rb_center_data 死元组画像**（n_live/n_dead 取自 pg_stat_user_tables）：

| 表 | live | dead | last_autovacuum | 判读 |
|----|------|------|-----------------|------|
| pg_cudesc_part_47977 | 219 万 | 12.3 万 | **空** | openGauss **系统目录** CU 描述分区表（列存存储引擎元数据），死元组最大户，autovacuum 清不完 → 超时主力 |
| pg_cudesc_part_47880 | 51.6 万 | 2.5 万 | 空 | 同上，次大户 |
| aggregation_data | 5587 | 3275（死元比 59%） | **空** | 业务表死元比极高但量小；从未 autovacuum 成功（可能被 scale_factor=0.2 的触发线卡住） |
| edge_entity / org_node / schema_version 等 | 小 | 十几~几十 | 近期有 | 正常轮转 |

归因链闭环：**pg_cudesc 系统目录分区表（列存元数据，219 万行/12 万死元）是 autovacuum 超时主力**——系统目录表受 catalog 级保护，autovacuum 清理成本高；业务侧无需动作，属 openGauss 列存引擎元数据膨胀的已知特征。aggregation_data（死元比 59%）可作为该业务方的优化提示点。

**"为什么今天才出现"——2026-09-20 定案（两次证据修订后最终版）**：

第一次证据（历史 .gz 多为 20B 空壳）曾推断"之前 17 天没写日志"；**用户补发完整 ls -la 后修正**：
- 09-03~09-05：部署初期，日志真空（.gz 全 20B）
- **09-06~09-19：日志真实存在且有内容**（每天链头归档 .2.gz~.14.gz 达 70~88 万字节，mtime 逐日 03:10-03:50 = logrotate 每日轮转正常工作）——用户当初配的"每日一文件 log_filename=postgresql-%Y-%m-%d.log"**确实生效了**（每天独立文件链）
- **关键事实：09-06~09-19 有日志且 canceling statement = 0** → "之前没出现"是真的，94 条是 09-20 新发生的
- 09-19.log.1 = 686 万字节（09-20 03:12 轮转产生）= 09-19 全天日志一直在写，直到 09-20 03:12 **DB 重启**（日志量对比：往日 ~80 万B/天 vs 09-20 半天 452 万B，今日活跃度是平日 5 倍+）

最终归因（三证据合流）：**09-20 03:12 openGauss 重启**（注意：与 14:02 的 rblogserver 热更新无关，重启的是 DB 容器自身）→ 触发以下一个或多个机制产生 canceling statement：
1. 重启后 autovacuum 对积压死元组做激进清理轮（含防回卷 vacuum）→ 单表清理耗时暴涨 → 首次撞 statement_timeout
2. 或 statement_timeout 配置在重启前后发生变化（待 `SHOW statement_timeout;` 核实，本地实测为 0=不限）
3. 或 pg_cudesc 系统目录表死元组长期爬坡后，恰在重启后进入"必超时"稳态

**遗留验证（2026-09-20 已跑 statement_timeout → 假设 2 排除，归因收敛）**：中央服务器 `SHOW statement_timeout` = **0（不限）**——排除"超时开关被调小"。同时实测 autovacuum 参数画像：`autovacuum=on`、`autovacuum_naptime=600s`（每 10 分钟唤醒 = 94 条/天节拍来源）、`autovacuum_max_workers=3`、`autovacuum_vacuum_cost_delay=20ms`（本地）。

**'autovacuum task timeout' 与 statement_timeout=0 并存的解释**：该取消**不走 statement_timeout**（其为 0 仍发生）——openGauss autovacuum launcher 有独立的 worker 超时管理：worker 在一轮 naptime 周期（600s）内清不完单表 → launcher 强杀回收（报 autovacuum task timeout）→ 下一轮 naptime 再来 → 循环。触发链 = pg_cudesc 系统目录表死元组大（12.3 万）× cost_delay 限流清理慢 × naptime 周期硬上限。

最终归因（假设 1+3 合流，假设 2 已排除）：**09-20 03:12 DB 重启后 autovacuum 面对重启期间积压 + 长期爬坡的 pg_cudesc 死元组，清理耗时首次稳定超过单轮 600s 预算** → 每 10 分钟 1 条超时，全天 94 条。是否稳态待验证：明后两天 `grep -c 'canceling statement' postgresql-2026-09-2X.log`——仍有 ~94 条/天 = 稳态背景噪声（结案，无需处理）；骤降为 0 = 重启单次事件（同样结案）。

**日志为空的机制根源（Deployment 部署脚本对照，2026-09-20）**：中央服务器 openGauss 的部署脚本在 `Deployment/中央服务器/1.5.1/x86/install/depoly/`（install_rblog.sh 等，rblogserver 镜像 `rblogserver_1.0.8:1.3.1` 走 rbnetwork 172.172.0.23）——**该目录无 openGauss 部署脚本**（中央服务器 1.5.1 的 DB 是 MySQL 5.7.34，openGauss 是后来手工加的）。而 `Deployment/边缘服务器/1.7.0/sh/install_opengauss.sh` 有完整 openGauss 部署脚本（7.0.0-RC3，/userdata/local/opengauss/data bind mount，与中央服务器同款布局），其内置三个日志治理步骤恰好解释了空日志与今天的差异：
1. `log_filename='postgresql-%Y-%m-%d.log'`（每日一文件，同日重启 append 不换名）
2. **logrotate 每日轮转 + `maxage 14`**：`copytruncate` 截断当日文件、归档 gz 保留 14 天——历史 `.gz` 剩 20B = **copytruncate 把当时的日志内容截走后再压缩，若截断前日志本来就空/被 truncate，归档就是空壳**；09-03~09-19 无内容 = 该窗口 DB 无日志输出（可能此期间 log 配置未生效/DB 长期未重启未触发换名写入）
3. 慢查询 `log_duration=on + log_min_duration_statement=1s`（部署脚本 1.7.0 已配）——**与当前线上 `log_min_duration_statement=30min` 不符**，说明线上配置被改回过默认或未跑这段脚本
→ 94 条 canceling statement 能被看见，前提是 09-20 03:12 重启后 log_duration 类日志链路恢复；"今天 vs 之前"的对比基线本身无效（之前无日志）。若要补齐历史可比性，核对 `SHOW log_duration; SHOW log_min_duration_statement;` 是否仍为部署脚本设定的 on/1s（当前实测 30min → 已漂移）。

### E. 慢查询日志门槛（当前宽松，按需收紧）

当前 `log_min_duration_statement = 30min`（几乎不记录慢 SQL）。要抓慢查询时由 omm 调低（如 1s）后观察 pg_log：

```bash
# 中央服务器路径 /userdata/local/opengauss/data；本地容器 /var/lib/opengauss/data
gs_guc set -D /userdata/local/opengauss/data -c "log_min_duration_statement=1000ms"
# 热生效（免重启）：
kill -HUP $(head -1 /userdata/local/opengauss/data/postmaster.pid)
```

## 基线画像（2026-09-20 15:03 首查，后续巡检对照用）

- 规模：2397 span / 703 链路 / root=traces（链路完整）/ 全部 status=1 零失败
- 流量构成：rbruleserver rulechain 链路为主——SendDeviceData 601、node_4 380、node_13 236、node_18 214、node_9 190、execute ×2 各 190、mqtt.publish 56、HealthCheck 24；`probe` 为部署验证报文（分析时 `WHERE name <> 'probe'` 排除）
- 性能基线：avg 0.3~3.3ms、P95 ≤11.7ms、max 20ms
- 慢点定位：`rulechain.execute s8wdG1N3YBD7`（P95 11.7ms）与 `mqtt.publish`（avg 6ms+）——节点处理 + MQTT 发布的串行耗时，业务特征非 logserver 问题；node_13/18 慢于 node_4 一个量级（8~9ms vs 0.8ms），若为 DB/外部调用类节点属预期
- 增速：~1200 span/h；retention_ttl 默认 604800（7 天），CleanExpired + 分区 DROP 走日维护任务

## 巡检节奏建议

| 频率 | 动作 | SQL |
|------|------|-----|
| 排障时 | 错误/超时定位 → 单链路下钻 | ② → ⑦ |
| 每周 | 调用画像 + 链路完整性 + 分区巡检 | ①⑤⑥ |
| 每月初 | 核对新月份分区已被预建（如 rb_trace_p_202610） | ⑥补充 SQL |
