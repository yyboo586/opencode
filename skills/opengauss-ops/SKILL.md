---
name: opengauss-ops
description: openGauss 日常操作知识（容器部署/建库/授权/账号易主/gsql/元数据查询/排障/踩坑/兼容模式/分区表维护）。触发：部署 openGauss / 起 openGauss 容器 / docker run openGauss / 目录挂载 / 数据目录挂载 / openGauss 建库 / 授权 / 账号易主 / 库属主迁移 / REASSIGN OWNED / permission denied for schema / gsql / 查元数据 / 排障 / 踩坑 / 兼容模式 / ADD PARTITION / DROP PARTITION / 分区表维护
---

# opengauss-ops：openGauss 日常操作知识

> 本 skill 只装**结论与命令**（可直接执行），深度机制与实验原文在 Practice 仓库 `06-数据库/openGauss/docs/`，按 §来源标注回查。

## 触发方式

**显式触发**（用户直接表达 openGauss 意图）：
- "部署 openGauss / 起一个 openGauss 容器 / 带目录挂载部署"
- "openGauss 建库 / 授权 / 账号易主 / gsql / 查元数据 / 排障 / 踩坑 / 兼容模式"

**被动触发**（任务上下文出现 openGauss 特征，AI 主动加载）：
- DSN 为 `postgres://...:5432` 且目标库是 test_db_pg / test_db_mysql / test_db_oracle
- 出现 openGauss 专属词：gsql / pgx / DBCOMPATIBILITY / dolphin / datcompatibility / PARTITION / pg_partition
- 用户排查"SQL 慢 / 不走索引 / 连不上 / 时区不对"，上下文涉及 openGauss
- 写 DDL 涉及 TIMESTAMP / 兼容模式 / 授权，且目标库是 openGauss

## 默认原则

**所有 openGauss 操作默认在 PG 兼容库（test_db_pg）执行**。仅用户明确指定其他兼容模式（B/A）时才切换库。

**方言断言先实测**：openGauss 行为（SQL 语法/数据类型/索引机制）与 MySQL 或标准 PG 有差异，先建表实验/SHOW/最小复现验证再下结论，未验证显式标注"待验证"（教训：假设方言语法支持 → 生产 SQL 报错）。

## 场景速查

### 部署容器（非 root + 目录挂载）

> 独立持久化实例：数据落宿主目录，容器可重建。日常测试环境走 `run-local` skill（容器名 `opengauss`、端口 5432 相同，二者互斥；部署前先停并改名旧容器）。镜像 `opengauss:7.0.0`（本地已有；无则先 pull/load）。

**前提**：`opengauss` 已被 run-local 实例占用时，停并改名（不删，保留原数据；该实例无卷，删了即丢）：

```bash
docker stop opengauss && docker rename opengauss opengauss-old
```

**1) 准备宿主目录**（必须在 Linux 原生块设备文件系统，ext4/xfs）

```bash
HOST_DATA="$HOME/opengauss-data"
sudo mkdir -p "$HOST_DATA"
sudo chown 70:70 "$HOST_DATA"   # omm uid/gid
sudo chmod 700 "$HOST_DATA"
```

没有 sudo 时用一次性 root 容器代劳（本机实测可用）：

```bash
mkdir -p "$HOST_DATA" && docker run --rm --entrypoint bash -v "$HOST_DATA":/d opengauss:7.0.0 -c 'chown 70:70 /d && chmod 700 /d'
```

**2) 以 omm（uid 70）非 root 启动**

```bash
docker run -d --name opengauss \
  --user 70:70 \
  --privileged=true --shm-size=1g \
  -p 5432:5432 \
  -e GS_PASSWORD='Test@1234' \
  -v "$HOST_DATA":/var/lib/opengauss/data \
  opengauss:7.0.0
```

`--user 70:70` 即镜像内 `omm`。entrypoint 只在 root 启动时把 PGDATA chown 给 omm；非 root 启动会跳过该分支、直接以当前用户运行，所以第 1 步的属主必须提前就绪，否则初始化阶段 `chmod 700` 即失败退出。

**3) 就绪等待（最长 180s）**

```bash
for i in $(seq 1 60); do docker exec opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U gaussdb -d postgres -W 'Test@1234' -c 'SELECT 1'" >/dev/null 2>&1 && echo READY && break; sleep 3; done
```

**文件系统红线**（2026-11-19 本机实测）：

| 挂载点 | 结果 |
|--------|------|
| ext4（`$HOME`） | ✅ 正常：数据目录 70:70 / 700，容器进程 uid 70，gsql 可连 |
| 9p（`/mnt/d`） | ❌ 容器 root `chown` 返回成功但属主不变（仍 1000:1000 / 777） |
| tmpfs（`/tmp`） | ❌ `gs_initdb` PANIC：`Could not create file "global/pg_dw_meta": Invalid argument`（O_DIRECT 不支持） |

**其他要点**：

- `PGDATA=/var/lib/opengauss/data`；属主必须 `omm`(70:70)、权限 700。
- 挂载目录为 `70:70`+`700` 后宿主普通用户读不了，查看/备份用 `sudo`。
- `/docker-entrypoint-initdb.d/*` 只在 PGDATA **为空**时执行；复用已有数据目录会跳过初始化，不会重放建库 SQL。
- 启停：`docker stop opengauss` / `docker start opengauss`；不要删容器或清目录，数据只在宿主目录里。
- 初始账号 `gaussdb`（密码即 `GS_PASSWORD`）；`docker exec` 默认继承 `--user 70:70`，gsql 可直接执行。

### 容器内 gsql 连接

gsql 不在 PATH，必须绝对路径 + LD_LIBRARY_PATH：

```bash
docker exec -it opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234'"
```

- `-h localhost` 强制走 TCP，避免 socket 认证问题
- 默认连 test_db_pg（PG 兼容）；切换兼容模式 = 只换 `-d` 库名（test_db_pg / test_db_mysql / test_db_oracle）
- 容器内执行前先确认执行环境与监听地址（教训：容器内连宿主机映射端口必 refused；gsql command not found 需绝对路径）

### 初始化配置（建库 / 授权 / Search Path）

```sql
-- 由超级用户 omm 执行
-- 1. 建用户
CREATE USER test_user WITH LOGIN PASSWORD 'Test@1234';

-- 2. 建库（显式指定兼容模式）
CREATE DATABASE test_db_pg OWNER test_user DBCOMPATIBILITY = 'PG';  -- PG 兼容（默认，仓库统一）
CREATE DATABASE test_db_mysql OWNER test_user DBCOMPATIBILITY = 'B'; -- MySQL 兼容（仅明确指定时用）
CREATE DATABASE test_db_oracle OWNER test_user DBCOMPATIBILITY = 'A'; -- Oracle 兼容（仅明确指定时用）

-- 3. 切到目标库
\c test_db_pg

-- 4. 建 schema 并授权
CREATE SCHEMA test_schema;
GRANT CREATE ON SCHEMA test_schema TO test_user;
GRANT USAGE ON SCHEMA test_schema TO test_user;

-- 5. 设置 search_path（写服务端配置，对该用户所有连接生效）
ALTER USER test_user SET search_path TO test_schema, public;
```

> ⚠️ 不显式指定 `DBCOMPATIBILITY` 时**默认 A 模式**（Oracle 兼容）——A 模式 `''` 被当 NULL，`NOT NULL DEFAULT ''` 建表失败。**始终显式写明**。

**授权两组合**（覆盖 90% 场景）：
- 只读用户：`GRANT USAGE ON SCHEMA` + `GRANT SELECT ON TABLE`
- 应用账号：再加 schema 的 `CREATE` + 表的 `INSERT/UPDATE/DELETE`

权限层级：数据库 (CONNECT/CREATE/TEMP) → schema (USAGE/CREATE) → 表 (DML)，逐层放行，缺任何一层都不行。Owner 隐式拥有自己对象全部权限，不用 GRANT。

**Search Path 为什么**：`SET search_path` 是 session 级，只对当前连接生效；连接池/DSN 覆盖后不可控。人工会话可用 `ALTER USER ... SET search_path` 写服务端配置；**平台服务（rblog / edge / iot）不使用 role 级 search_path**，统一由 DSN 的 `search_path=<私有 schema>` 指定，避免 public 兜底把缺表/权限问题静默掉。

### 账号易主 / 库属主迁移（2026-11-02 实证，7.0.0）

**结论：`ALTER DATABASE ... OWNER TO <新账号>` 只改库属主，库内 schema / 表 / 序列的属主不变。** 应用切到新账号后典型报错：

```
panic: ensure schema c_log: ERROR: permission denied for schema log (SQLSTATE 3F001)
```

`CREATE TABLE` / `ALTER TABLE ADD COLUMN`（服务启动 EnsureSchema）要的是**对象属主**，`GRANT ALL` 补不出来，必须 `REASSIGN OWNED`。

**`current_schema()` 判据**：`SET search_path=log; SELECT current_schema();` 返回 NULL，表示 search_path 首个 schema 不存在或当前账号没有 `USAGE`。这是 schema 层权限，不是表 owner；只 `ALTER TABLE ... OWNER` 不会恢复，必须改 schema owner 或 `GRANT USAGE ON SCHEMA`。随后 `information_schema` 查询会返回 0 行，容易被误判成“表结构太老/字段缺失”。

**标准顺序（幂等，逐库执行；每条 `-c` 只放一条 DDL）**：

```bash
# 0) 建账号：openGauss 支持 IF NOT EXISTS，已存在只发 NOTICE 不报错
gsql -d postgres -c "CREATE USER IF NOT EXISTS rb_app WITH LOGIN PASSWORD '<密码>';"

# 1) 建库 + 修正库属主（CREATE DATABASE 与其它语句不能挤同一个 -c：隐式事务会报 cannot run inside a transaction block）
gsql -d postgres -c "CREATE DATABASE IF NOT EXISTS rb_iot OWNER rb_app DBCOMPATIBILITY = 'PG';"
gsql -d postgres -c "ALTER DATABASE rb_iot OWNER TO rb_app;"

# 2) 对象归属迁移（关键步骤；必须连到目标库，只迁本库对象）
gsql -d rb_iot -c "REASSIGN OWNED BY rb_iot_service TO rb_app;"

# 3) 兜底授权（仅 Nacos 等非业务 schema；rb_edge / rb_log / rb_iot 业务库不要给 rb_app public CREATE，
#    业务 schema 由服务自建，属主天然是新账号）
gsql -d rb_iot -c "GRANT ALL ON SCHEMA public TO rb_app; GRANT ALL ON ALL TABLES IN SCHEMA public TO rb_app; GRANT ALL ON ALL SEQUENCES IN SCHEMA public TO rb_app;"
```

**验证**：

```sql
-- 库属主（pg_get_userbyid 取角色名）
SELECT datname, pg_get_userbyid(datdba) AS owner FROM pg_database WHERE datname IN ('rb_log','rb_iot');
-- schema 属主
SELECT nspname, pg_get_userbyid(nspowner) AS owner FROM pg_namespace
WHERE nspname NOT LIKE 'pg_%' AND nspname <> 'information_schema';
-- 表属主（定位漏网对象）
SELECT schemaname, tablename, tableowner FROM pg_tables
WHERE schemaname IN ('log','iot','public') ORDER BY 1,2;
-- 新账号权限自检（两条都要 t）
SELECT has_schema_privilege('rb_app','log','USAGE') AS usage, has_schema_privilege('rb_app','log','CREATE') AS create_priv;
```

**换账号前巡检**（一次列出所有业务库，谁还是旧账号一目了然）：

```sql
SELECT datname, pg_get_userbyid(datdba) AS owner FROM pg_database
WHERE datname NOT IN ('postgres','template0','template1') ORDER BY 1;
```

**批量形态**（旧账号命名规律为 `<库名>_service` 时；单个失败不影响后续库）：

```bash
for db in rb_log rb_iot rb_edge; do gsql -d postgres -c "ALTER DATABASE $db OWNER TO rb_app;"; gsql -d "$db" -c "REASSIGN OWNED BY ${db}_service TO rb_app;"; done
```

**坑**：

- `REASSIGN OWNED BY` 需超级用户（或同时属于新旧两角色）；**多库要逐库跑**，它只处理当前库对象。
- `ALTER TABLE ... ADD PARTITION` 需要**表 owner**，普通 `GRANT` 不够；owner 迁移后必须用 `pg_tables.tableowner` / `has_table_privilege` + 启动服务验证分区维护。
- 旧角色不存在会直接报错：先查真实属主再迁 —— `SELECT DISTINCT tableowner FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema');`，schema 属主看 `pg_namespace`。
- **禁止** `REASSIGN OWNED BY omm TO ...`：openGauss 系统对象（coverage / db4ai / dbe_pldeveloper 等）属主是 omm，会被一起迁走。
- `ALTER USER x PASSWORD '<与旧值相同>'` 会被拒绝（`New password should not equal to the old ones`）；改密用 `ALTER USER x IDENTIFIED BY '<新密码>';`。
- 迁移后旧账号失权（这正是目的）：旧角色**保留不删**便于回滚，回滚 = 反向 REASSIGN 或给旧账号补授权；若旧账号仍在跑别的服务，它的新建对象仍归旧账号，需要再迁一次或同步改配置。
- 别把 `docker exec ...` 之类的 shell 命令敲进 `gsql` 提示符（`rb_log=>` 下会被当 SQL 语法错误，且不执行）。

### 元数据速查

```sql
-- 查库兼容模式（最常用）
SELECT datname, datcompatibility FROM pg_database WHERE datname = current_database();
-- ⚠️ 不要用 SHOW dbcompatibility（报 unrecognized parameter）

-- 查字符集与排序规则
SELECT datname, datcollate, datctype FROM pg_database WHERE datname = current_database();
```

| 需求 | 命令 |
|------|------|
| 表结构（列+类型+索引+约束） | `\d <schema>.<table>` |
| 索引 | `\di <schema>.*` 或 `SELECT indexname, indexdef FROM pg_indexes WHERE schemaname='<s>' AND tablename='<t>';` |
| 约束 | `SELECT conname, contype, pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='<s>.<t>'::regclass;` |
| 活动连接（排查卡住） | `SELECT datname, pid, usename, state, query FROM pg_stat_activity WHERE datname = current_database();` |
| 锁（排查卡住） | `SELECT relation::regclass, mode, granted, pid FROM pg_locks WHERE relation IS NOT NULL AND database = (SELECT oid FROM pg_database WHERE datname = current_database());` |
| 执行计划 | `EXPLAIN (ANALYZE, VERBOSE, BUFFERS) SELECT ...;` |

### 写 TIMESTAMP 列

显式 `TIMESTAMP WITHOUT TIME ZONE`（PG 模式默认）；需时区语义才用 `WITH TIME ZONE`。

### 写 SQL 占位符

用 `$1`（所有模式可用）；`?` 仅 B+dolphin 可用。

### 执行多条 SQL（gsql）

单条 `-c` 或 heredoc：`gsql ... <<'EOF' ... EOF`

### 建 LIKE 前缀索引

`CREATE INDEX idx_<t>_<c>_ops ON <t> (col varchar_pattern_ops);`

### 建 ILIKE 索引

`CREATE INDEX idx_<t>_<c>_lower ON <t> (lower(col));` 查询写 `WHERE lower(col) LIKE lower('abc%')`

### 连接 openGauss（Go）

executor 封装 `NewFromDriver("pgx", dsn, ...)`，不直接用 pgx 原生驱动；占位符 `$1`

### 建 JSON/JSONB 列

用行存表（列存报 `type not supported in column store`）

### RANGE 分区运维速查（2026-09-03 实证，7.0.0-RC3 PG 模式）

**DDL 形态**：

```sql
-- 追加分区：上界必须严格递增（超过最后一个已有分区），数字/时间字面量均可
ALTER TABLE t ADD PARTITION p_YYYYMMDD VALUES LESS THAN (<毫秒或'日期字面量'>);
-- 删除分区（行存分区 PK 为 GLOBAL 索引，UPDATE 子句维持索引有效——推荐始终携带）
ALTER TABLE t DROP PARTITION p_YYYYMMDD UPDATE GLOBAL INDEX;
```

**三报错对照**：

| 报错 | 一句话处置 |
|------|-----------|
| `inserted partition key does not map to any table partition` (P0002) | 数据时间超出最后分区上界 → 升序补建分区 |
| `upper boundary of adding partition MUST overtop last existing partition` | 追加上界必须递增 → 过滤低上界候选（跳期空隙由新分区范围自动覆盖，无需回补） |
| `can not add partition against NON-PARTITIONED table` | 普通表无补分区捷径 → 只能 DROP 重建分区表 |

**三方向数据语义**（RANGE 无下界 + 有上界硬墙）：

```
date < 最老分区上界   → 落现存最老分区，不报错（范围自动向过去扩展）
date 在分区范围内     → 正常落区（裁剪生效，EXPLAIN 见 Selected Partitions: 1）
date > 最后分区上界   → P0002 拒写（预建窗口未跟上 / 时钟漂移）
```

**分区表元数据**（比 pg_inherits 直接）：

```sql
SELECT relname FROM pg_partition
WHERE parentid = (SELECT oid FROM pg_class WHERE relname = '<table>') AND parttype = 'p';
```

**按日分区健康验证（生产只读巡检，2026-09-07 实证通过）**：

> 适用前提：程序日维护语义 = 预建「当天..+6 天」分区 + 删除上界 ≤ now−maxlife(7) 天的过期分区；分区名 `c_log_p_YYYYMMDD`（UTC 日），上界 = 次日 00:00 UTC 毫秒。覆盖两服务：rblogserver（表 c_log，生产库 rb_log）+ rbEdgeServer（表 iot_message，生产库 rb_edge，schema=edge）。SQL #1/#2 以 c_log 为例硬编码；#4/#5 双服务词表共用。

```sql
-- 1. 分区清单：命名连续、含当天分区、newest ∈ [今天+5, 今天+6]
--    （+6 需当日 24h 维护已 tick；午夜后未 tick 前最长为 +5，正常）
SELECT relname FROM pg_partition
WHERE parentid = (SELECT oid FROM pg_class WHERE relname = 'c_log') AND parttype = 'p'
ORDER BY relname;

-- 2. 行落区分布：除最老分区（RANGE 无下界吸收早期数据，E9 语义）外，
--    每区行的 date 必须落在「本区日 00:00:00.000 ≤ date < 次日 00:00:00.000」（UTC）
SELECT pr.relname,
       count(*) AS rows,
       to_timestamp(min(c.date)/1000.0) AT TIME ZONE 'UTC' AS min_utc,
       to_timestamp(max(c.date)/1000.0) AT TIME ZONE 'UTC' AS max_utc
FROM c_log c JOIN pg_partition pr ON pr.oid = c.tableoid
GROUP BY pr.relname ORDER BY pr.relname;
```

```bash
# 3. DB 服务端日志：观察期不应有客户端取消语句记录
#    （业务 SQL 挂起被兜底 ctx 取消 → openGauss 留 cancel due to user request；
#    rblogserver 5s / rbEdgeServer 10-30s 兜底，两服务共用同一 openGauss 实例则并查）
grep -iE 'cancel.*due to user request|statement due to user' /userdata/local/opengauss/data/pg_log/*.log

# 4. 程序维护日志 — 不存在性判据（应为空，双服务统一词表）
#    词表覆盖 rblogserver(c_log) + rbEdgeServer(iot_message)：
#    共同短语 = 清理前置查询失败 / 删除过期分区失败（两服务逐字一致）；
#    任务级包装差异 = clog_daily_maintenance failed vs iot_message 日维护失败。
#    日志布局差异：rblogserver 单文件 app.log（INFO+ERROR 同文件）；
#    rbEdgeServer 按级别分文件 logger.log / logger_err.log / logger_warn.log。
grep -nE 'clog_daily_maintenance failed|iot_message 日维护失败|清理前置查询失败|删除过期分区失败|context deadline exceeded' \
  /userdata/local/rblogserver/logs/app.log \
  /userdata/local/rbEdgeServer/logs/logger.log /userdata/local/rbEdgeServer/logs/logger_err.log /userdata/local/rbEdgeServer/logs/logger_warn.log

# 5. 程序维护日志 — 存在性判据（应非空：预建/删除动作确实发生过）
grep -nE 'created partition (c_log|iot_message)_p_|已删除过期分区' \
  /userdata/local/rblogserver/logs/app.log /userdata/local/rbEdgeServer/logs/logger.log
```

判定注意：
- 「已删除过期分区」日志只在分区上界落进 `now−maxlife` 后才出现（整分区过期 + 每日一轮 → 实际保留 N~N+2 天）；**部署不足 maxlife 天看不到删除日志属正常**，别误判失败
- `context canceled` 出现在请求路径（如 SaveRbLog failed）＝客户端断连噪声，与分区维护无关；`context deadline exceeded` 任何路径出现都需排查（单笔操作兜底超时被触发 = 有 SQL 挂起，rblogserver 5s / rbEdgeServer 10-30s）
- 上界毫秒对齐自查：分区名后缀 D 的期望上界 = `((to_date(D,'YYYYMMDD') - DATE '1970-01-01') + 1) * 86400000`，与 pg_partition 存储值比对

更多（DROP 三形态对照 / 排障表 / 行归属查询 / 至少保留一分区约束）见来源标注 §分区运维。

### 迁移 LIKE 查询（MySQL→openGauss）

大小写不敏感：`ILIKE`（简单）或 `lower(s) LIKE lower(?)`（可走 lower 索引）；PG 库禁用 utf8mb4_* collation

## 来源标注

> 本 skill 是 Practice 仓库 openGauss 文档的**结论快照**（2026-08-14 提炼）。事实源在仓库，更新时按下列路径回查同步：

| 本 skill 内容 | 事实源 |
|--------------|--------|
| 建库/授权/gsql/元数据/排障 | `06-数据库/openGauss/docs/og-基础操作.md` |
| 写 TIMESTAMP 列 | `og-版本行为矩阵.md §A5` |
| 写 SQL 占位符 | `og-版本行为矩阵.md §A10` |
| 执行多条 SQL（gsql） | `og-版本行为矩阵.md §B1` |
| 建 LIKE 前缀索引 / 建 ILIKE 索引 | `og-通用-LIKE与索引.md` |
| 连接 openGauss（Go） | `og-版本行为矩阵.md §A12` |
| 建 JSON/JSONB 列 | `og-版本行为矩阵.md §E2` |
| 迁移 LIKE 查询（MySQL→openGauss） | `06-数据库/docs/调查-openGauss-PG兼容模式字符集与LIKE大小写.md` |
| RANGE 分区运维速查 | `06-数据库/openGauss/docs/og-通用-分区.md §6` |

> 「按日分区健康验证」小节为 rblogserver 生产验证实证快照（2026-09-07），非 Practice 仓库内容，Practice 无对应原文。

> 「账号易主 / 库属主迁移」小节为 2026-11-02 平台统一账号 rb_app 的现场实证快照（rblogserver 换账号后 `permission denied for schema log` → REASSIGN 修复；2026-11-03 补充 `current_schema()` NULL 判据与 `ADD PARTITION` owner 要求），Practice 仓库无对应原文。

> 「部署容器（非 root + 目录挂载）」小节为 2026-11-19 本机 `opengauss:7.0.0` 实证快照：`--user 70:70` + ext4 挂载部署成功（数据目录 70:70/700、进程 uid 70、gsql 可连）；9p（`/mnt/d`）上 chown 静默失效、tmpfs（`/tmp`）因不支持 O_DIRECT 导致 `gs_initdb` PANIC，两种失败形态均为实测。Practice 仓库无对应原文。
