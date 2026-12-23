---
title: openGauss 基础操作
type: doc
domain: openGauss
tags: [openGauss, 基础操作, gsql, 元命令, 元数据查询, 备份, 删库, 故障排查, Docker, 配置, postgresql.conf, pg_hba.conf]
summary: openGauss 基础操作单一入口：部署（docker-compose 关键点）、连接（gsql 全路径 + LD_LIBRARY_PATH + GS_PASSWORD 三种取法）、gsql 元命令速查、只读元数据查询（查库/查表/查索引/查约束/查连接/查锁）、备份恢复、删库、故障排查 SOP、配置文件关键项。DDL/索引"写"类不在本文档（用户决策：不手写 DDL，需要时查官方手册）。版本相关的特殊行为（B 模式 INT 失效、A 模式空串=NULL 等）见技术预研 README.md。
---

# openGauss 基础操作

> 本文是 openGauss **日常操作的单一入口**。
>
> 不在本文档的内容：
> - **版本相关的特殊行为**（INT 索引失效 / 空串=NULL / gsql 多 `-c` 陷阱 / Docker 启动失败等）→ [技术预研 README.md](README.md)
> - **DDL 写类模板**（CREATE TABLE / ALTER / CREATE INDEX）→ 用户决策不手写，需要时查 [官方文档](https://docs.opengauss.org)
> - **机制深度内容**：自增序列 → [og-通用-自增序列.md](og-通用-自增序列.md)；分区 → [og-通用-分区.md](og-通用-分区.md)；权限 → [og-通用-用户与权限体系.md](og-通用-用户与权限体系.md)；时区 → [og-通用-时区与时间类型.md](og-通用-时区与时间类型.md)
> - **兼容模式选型**（为什么用 PG 模式）→ [README.md §一 兼容模式决策](README.md)

---

## §1. 建库、建schema、建表

```sql
-- 由超级用户 omm 执行

-- 1. 建用户
CREATE USER test_user WITH LOGIN PASSWORD 'Test@1234';

-- 2. 建库
CREATE DATABASE IF NOT EXISTS test_db_pg OWNER test_user DBCOMPATIBILITY = 'PG'; -- PG 兼容模式（仓库统一）
CREATE DATABASE IF NOT EXISTS test_db_mysql OWNER test_user DBCOMPATIBILITY = 'B'; -- MySQL兼容模式
CREATE DATABASE IF NOT EXISTS test_db_oracle OWNER test_user DBCOMPATIBILITY = 'A'; -- Oracle兼容模式

-- 3. 切到目标库
\c test_db_pg

-- 4. 创建 schema 并授权
CREATE SCHEMA test_schema;
GRANT CREATE ON SCHEMA test_schema TO test_user;
GRANT USAGE ON SCHEMA test_schema TO test_user;

GRANT ALL ON SCHEMA public TO test_user; -- openGauss（基于 PG 9.2）默认所有用户对 public 就有 CREATE+USAGE 权限, 等同于下面两条命令
GRANT CREATE ON SCHEMA public TO test_user;
GRANT USAGE ON SCHEMA public TO test_user;

-- 5. 设置search_path
ALTER USER test_user SET search_path TO test_schema,public;
```

**权限层级**（自上而下逐层放行）：

```
数据库 (CONNECT / CREATE / TEMP)
  └── schema (USAGE / CREATE)
        └── 表/视图 (SELECT / INSERT / UPDATE ...)
              └── 列 (更细粒度)
```

**规则三条**：

1. 访问要逐层放行：连接库 → USAGE 进 schema → 表的 DML，缺任何一层都不行。
2. Owner 隐式拥有自己对象的全部权限，不用给自己 GRANT。
3. 日常 90% 场景只需要记住两个组合：
   - 只读用户：`GRANT USAGE ON SCHEMA` + `GRANT SELECT ON TABLE`
   - 应用账号：再加 schema 的 `CREATE` + 表的 `INSERT/UPDATE/DELETE`

---

## §2. 连接

### 2.1 容器内 gsql 连接（推荐）

gsql 不在 PATH 上，**必须使用完整路径 + `LD_LIBRARY_PATH`**：

```bash
docker exec -it opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234'"

docker exec -e LD_LIBRARY_PATH=/usr/local/opengauss/lib -it opengauss \
  /usr/local/opengauss/bin/gsql  -h localhost -U test_user -d test_db_pg -W 'Test@1234'
```

参数说明：
- `-h localhost`：强制走 TCP，避免 socket 认证问题
- `-U <user>`：用户名
- `-d <db>`：库名
- `-W '<password>'`：密码

### 2.2 宿主机 Go 程序连接（pgx）

```go
dsn := "postgres://test_user:Test@1234@localhost:5432/test_db_pg?sslmode=disable"
// github.com/jackc/pgx/v5@v5.7.4
```

### 2.3 GS_PASSWORD 三种取法（按优先级）

排障时需要拿到容器密码，按以下优先级取：

```bash
# 方式 2（推荐）：从运行中容器的配置取（最直接，避免翻 docker-compose.yml）
GS_PASSWORD=$(docker inspect opengauss --format='{{range .Config.Env}}{{println .}}{{end}}' | grep '^GS_PASSWORD=' | cut -d= -f2)

# 方式 3（备选）：进入容器从 entrypoint 历史找
docker exec opengauss cat /entrypoint.sh 2>/dev/null | grep -i password

# 方式 1（兜底）：从项目的 docker-compose.yml 里找
grep -E "GS_PASSWORD|^\s*image" docker-compose.yml
```

## §3. gsql 元命令速查

| 命令 | 作用 |
|------|------|
| `\conninfo` | 当前连接信息 |
| `\l` | 查看所有数据库 |
| `\du` | 查看所有用户/角色 |
| `\dn` | 查看所有 schema |
| `\dt` | 查看当前库所有表 |
| `\dt <schema>.*` | 查看 schema 下所有表 |
| `\d <表名>` | 查看表结构（含列、类型、索引、约束） |
| `\dv` | 查看视图 |
| `\df` | 查看函数 |
| `\di` | 查看索引 |
| `\dT` | 查看类型 |
| `\q` | 退出 |
| `\c <db>` | 切换数据库（⚠️ 会重置 session 缓存，详见 [技术预研 D3](README.md#d3-\c-重置-session-缓存)） |
| `\x` | 切换扩展显示（垂直布局，宽表友好） |
| `\timing` | 切换 SQL 执行计时 |

> 💡 **推荐用 `-c` 一次性命令**而非交互模式：适合 CI/脚本场景，一次执行一条 SQL 退出。交互模式已可用（RC3 已链接 readline），详见 [技术预研 B1](README.md#b1-多个--c-只执行最后一条)（多 `-c` 只执行最后一条是这个陷阱）。

---

## §4. 元数据查询（只读）

### 4.1 查库兼容模式

```sql
-- 查当前库的兼容模式（最常用）
SELECT datname, datcompatibility
FROM pg_database
WHERE datname = current_database();

-- 查所有库的兼容模式
SELECT datname, datcompatibility FROM pg_database ORDER BY datname;

-- 查库详细信息（兼容模式 + 大小 + owner + ACL）
SELECT
    d.datname,
    d.datcompatibility,
    pg_size_pretty(pg_database_size(d.datname)) AS size,
    r.rolname AS owner,
    d.datacl
FROM pg_database d
JOIN pg_roles r ON r.oid = d.datdba
ORDER BY d.datname;
```

### 4.2 查字符集与排序规则

```sql
SELECT
  datname, datcollate, datctype
FROM pg_database
WHERE datname = current_database();
```

### 4.3 查表结构

```sql
-- gsql 元命令（推荐，含列+类型+索引+约束+默认值）
\d <schema>.<table>

-- 纯 SQL 查列
SELECT column_name, data_type, character_maximum_length,
       is_nullable, column_default
FROM information_schema.columns
WHERE table_schema = '<schema>' AND table_name = '<table>'
ORDER BY ordinal_position;
```

### 4.4 查索引

```sql
-- gsql 元命令
\di <schema>.*

-- 纯 SQL（查索引结构/定义）
SELECT indexname, indexdef
FROM pg_indexes
WHERE schemaname = '<schema>' AND tablename = '<table>';
```

### 4.4.1 索引使用统计（评估索引是否被用 / 写放大瘦身依据）

> 2026-08-17 索引瘦身评估实践沉淀。`pg_stat_user_indexes` 统计自**服务启动/统计重置以来累计**（非实时窗口），跨时段对照时注意时间跨度。

```sql
SELECT indexrelname, idx_scan, idx_tup_read, idx_tup_fetch
FROM pg_stat_user_indexes
WHERE relname = '<表名>'
ORDER BY idx_scan DESC;
```

**列语义**：

| 列 | 含义 |
|----|------|
| `idx_scan` | 该索引被扫描次数 |
| `idx_tup_read` | 通过索引读取的元组数（含排序/索引-only 场景） |
| `idx_tup_fetch` | 其中回表（heap fetch）次数；远小于 idx_tup_read = 走索引-only 或排序场景 |

**判读要点**（c_log 8 索引实例：idx_c_log_user_id/svr_ver 的 idx_scan=0）：

- `idx_scan = 0` → **死索引候选**（只增写放大成本，无查询收益）
- `idx_tup_read` 远大于 `idx_scan` → 每次 scan 扫大量元组（选择性差 / 统计失真致计划退化）
- 高写入表（写放大型，如 c_log 8 索引）：此查询是**索引瘦身评估的第一依据**——保留 vs 删除按 scan 收益 / 写放大成本权衡

### 4.5 查约束

```sql
SELECT conname, contype, pg_get_constraintdef(oid) AS definition
FROM pg_constraint
WHERE conrelid = '<schema>.<table>'::regclass
ORDER BY contype, conname;
-- contype: c=CHECK, f=FOREIGN KEY, p=PRIMARY KEY, u=UNIQUE, n=NOT NULL
```

### 4.6 查当前连接 / 活动连接

```sql
-- 当前连接信息
SELECT pg_backend_pid(), current_database(), current_user,
       session_user, inet_client_addr();

-- 当前库活动连接（排查"卡住"/"删库被阻塞"）
SELECT datname, pid, usename, application_name, client_addr, state, query
FROM pg_stat_activity WHERE datname = current_database();

-- 查库是否允许新连接 + 最大连接数
SELECT datname, datallowconn, datconnlimit
FROM pg_database WHERE datname = current_database();

INSERT INTO t_log (id, created_at, level, message, payload, device_name) SELECT g::text, 1786000000000, 'info', 'msg'||g, '{}', 'DEV' || lpad((g % 10000)::text, 6, '0') FROM generate_series(1, 1000000) g;
```

### 4.7 查锁

```sql
-- 当前库的锁（排查"卡住"）
SELECT relation::regclass, mode, granted, pid
FROM pg_locks
WHERE relation IS NOT NULL
  AND database = (SELECT oid FROM pg_database WHERE datname = current_database());
```

---

## §5. 备份恢复

```bash
# 逻辑备份（容器内执行）
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gs_dump \
   -d <db_name> -U gaussdb -W 'Test@1234' -f /backup/<db_name>.sql"

# 从宿主机拷出备份文件
docker cp opengauss:/backup/<db_name>.sql ./<db_name>.sql

# 恢复到测试库
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -d <restore_db> -U gaussdb -W 'Test@1234' -f /backup/<db_name>.sql"
```

---

## §6. 删库

```sql
-- 标准流程：先断开所有连接，再删
\c postgres                              -- 切到其他库（不能在目标库内删自己）
SELECT pg_terminate_backend(pid)
FROM pg_stat_activity WHERE datname = '<目标库>';

DROP DATABASE <目标库>;
```

---

## §7. 故障排查 SOP

### 7.1 连不上数据库

```bash
# 1. 检查容器状态
docker inspect --format='{{.State.Health.Status}}' opengauss

# 2. 检查端口是否监听
ss -tlnp | grep 5432   # 或 netstat -an | grep 5432

# 3. 查容器日志（默认只看到 WARNING，需要 FATAL 看 pg_log）
docker logs opengauss --tail 50 | grep -i "error\|fail\|could not"

# 4. 查 pg_log 里的 FATAL（启动失败根因定位）
docker exec opengauss bash -c "tail -50 /var/lib/opengauss/data/pg_log/postgresql-*.log"
```

```sql
-- 检查当前用户和已有角色
\du
SELECT current_user;
```

> 启动失败（`could not start server`）的根因诊断矩阵见 [技术预研 §C](README.md#c-docker部署行为)。

### 7.2 锁等待与慢 SQL

```sql
-- 查看执行计划
EXPLAIN SELECT * FROM app.orders WHERE order_no = 'A001';
EXPLAIN (ANALYZE, VERBOSE, BUFFERS) SELECT * FROM app.orders WHERE order_no = 'A001';

-- 查看当前锁等待
SELECT blocked_locks.pid AS blocked_pid,
       blocked_activity.query AS blocked_statement,
       blocking_locks.pid AS blocker_pid,
       blocking_activity.query AS blocker_statement
FROM pg_catalog.pg_locks blocked_locks
JOIN pg_catalog.pg_stat_activity blocked_activity ON blocked_activity.pid = blocked_locks.pid
JOIN pg_catalog.pg_locks blocking_locks ON blocking_locks.locktype = blocked_locks.locktype
JOIN pg_catalog.pg_stat_activity blocking_activity ON blocking_activity.pid = blocking_locks.pid
WHERE blocked_locks.granted IS FALSE;
```

### 7.3 日志查"超时取消"（openGauss 写入超时排查）

日志目录 `/var/lib/opengauss/data/pg_log/`，文件名中的日期 = **服务启动时间**（非日志内容时间），正在写入的是最新 `.log` 文件。

```bash
# 全量扫描所有日志（含 .gz 压缩历史；zgrep 同时支持未压缩与压缩）
# ⚠️ glob 必须用 postgresql-*.log*：logrotate dateext 归档名是 .log-YYYYMMDD[.gz]，
#    不匹配 *.log.*.gz —— 0.218 实测首轮漏掉全部归档，548 条误报为 11 条（2026-09-03）
cd /var/lib/opengauss/data/pg_log
find . -maxdepth 1 -type f -name "postgresql-*.log*" -exec zgrep -l "canceling statement due to" {} +

# 带命中次数
find . -maxdepth 1 -type f -name "postgresql-*.log*" -exec sh -c 'n=$(zgrep -c "canceling statement due to" "$1" 2>/dev/null); [ "${n:-0}" != "0" ] && echo "$1: $n 条"' _ {} \;
```

**关键词判别表**（判谁主动超时）：

| 关键词 | 触发方 | 含义 |
|--------|--------|------|
| `canceling statement due to statement timeout` | 服务端 | `statement_timeout` 到期（`SHOW statement_timeout;` 确认，默认 0 = 不超时） |
| `canceling statement due to lock timeout` | 服务端 | 锁等待超时（openGauss **无** `lock_timeout` 参数，报 unrecognized） |
| `canceling statement due to user request` | **客户端** | 客户端主动取消（应用超时/断连，pgx 等驱动自动发 CancelRequest） |

**判读要点与坑**：

- **无 `statement timeout` 日志 + 客户端报超时 → 超时发生在客户端侧**（服务端 `statement_timeout=0` 时必然如此），配合应用日志时间对齐（客户端秒级 vs DB 毫秒级，只能对齐到秒；先 `date` 核对两端时区）
- 普通 `grep` 不能读 `.gz`（压缩二进制），必须 `zgrep`；对未压缩 `.log` 同样适用
- 客户端日志（如 rblog `logger_err.log`）若含二进制 payload（错误消息嵌入消息原文），grep 检测到二进制后**静默截断**（输出 `Binary file`），必须 `grep -a` 强制文本模式
- lumberjack 类轮转日志文件名 = **轮转时刻**（非日志内容时刻）；未满 MaxSize 的历史记录仍躺在当前文件
- 慢 SQL 抓取：`log_min_duration_statement` 默认 30min（形同虚设），排障时调 1s：
  `gs_guc reload -D <data目录> -c "log_min_duration_statement=1s"`
- **实证结论（2026-09-04，7.0.0-RC3）**：单独调 `log_min_duration_statement=1s` **不产生任何记录**（正常完成/超时取消/info 级别均无 duration）——该参数是 PG 兼容占位；**必须同时开总开关 `log_duration=on`**（与 MySQL slow_query_log 同构），阈值才生效：实测开 `log_duration=on` 后 4.4s SQL 记录 `duration: 4369ms ... statement:`、0.4s SQL 不记录（阈值过滤正常）。正确配置：
  `gs_guc reload -D <data目录> -c "log_duration=on" -c "log_min_duration_statement=1s"`
- 取消后 `could not send data to client ... Broken pipe` + `connection to client lost` = 客户端取消后断连的常态尾迹，非故障本身
- `Postmaster shutdown, the last standby snapshot is written, thread role is N` 为高频背景噪音（0.218 实测 ~285 条/小时、24 小时均匀，节拍≈探测/短会话周期，语义待验证）——**勿据此判"数据库重启"**；重启判据 = 出现新 base 日志文件（`postgresql-*_HHMMSS.log`）+ 容器 `StartedAt`/`RestartCount` 变化

---

## §8. 配置文件关键项

### 8.1 数据目录结构

| 路径 | 说明 |
|------|------|
| `postgresql.conf` | 主配置文件 |
| `pg_hba.conf` | 客户端认证配置 |
| `pg_log/` | 运行日志（出问题先看这里） |
| `pg_xlog/` | WAL 日志（预写日志） |

容器内默认路径：`/var/lib/opengauss/data/`。

### 8.2 postgresql.conf 关键参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `max_connections` | 200 | 最大连接数 |
| `shared_buffers` | 1024MB | 共享缓冲区 |
| `bulk_write_ring_size` | 2GB | 批量写入缓冲区 |
| `log_min_messages` | warning | 日志级别（排障时改 `log_min_messages = log` 或更低） |

完整可编辑的配置文件参考仓库 [`scripts/postgresql.conf`](../scripts/postgresql.conf)（含中文注释）。

### 8.3 pg_hba.conf 认证规则

```
local   all   all   trust          # Unix Socket 免密
host    all   all   127.0.0.1/32 trust  # 本地 TCP 免密
host    all   all   0.0.0.0/0    md5     # 远程需密码
```

完整可编辑的认证文件参考仓库 [`scripts/pg_hba.conf`](../scripts/pg_hba.conf)（含中文注释）。

---
