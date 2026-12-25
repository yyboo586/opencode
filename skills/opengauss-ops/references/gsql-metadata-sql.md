# gsql、元数据与 SQL 写法

> 场景：容器内 gsql 连接、元数据速查、SQL 写法/索引/Go/JSONB 与 MySQL→openGauss 迁移速查。本文件是这些操作命令与结论的唯一真相源。

## 容器内 gsql 连接

gsql 不在 PATH，必须绝对路径 + LD_LIBRARY_PATH：

```bash
docker exec -it opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234'"
```

- `-h localhost` 强制走 TCP，避免 socket 认证问题
- 默认连 test_db_pg（PG 兼容）；切换兼容模式 = 只换 `-d` 库名（test_db_pg / test_db_mysql / test_db_oracle）
- 容器内执行前先确认执行环境与监听地址（教训：容器内连宿主机映射端口必 refused；gsql command not found 需绝对路径）
- 上述 `test_user` / `test_db_pg` 凭据**仅限本地 `run-local` 环境**；现场/测试机容器查库前，先只读探测容器环境变量名（只看键名、不打印口令值）与 `pg_hba.conf` 认证方式，再确认 `-U` / `-d` 参数。

## 元数据速查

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

## 写 TIMESTAMP 列

显式 `TIMESTAMP WITHOUT TIME ZONE`（PG 模式默认）；需时区语义才用 `WITH TIME ZONE`。

## 写 SQL 占位符

用 `$1`（所有模式可用）；`?` 仅 B+dolphin 可用。

## 执行多条 SQL（gsql）

单条 `-c` 或 heredoc：`gsql ... <<'EOF' ... EOF`

## 建 LIKE 前缀索引

`CREATE INDEX idx_<t>_<c>_ops ON <t> (col varchar_pattern_ops);`

## 建 ILIKE 索引

`CREATE INDEX idx_<t>_<c>_lower ON <t> (lower(col));` 查询写 `WHERE lower(col) LIKE lower('abc%')`

## 连接 openGauss（Go）

executor 封装 `NewFromDriver("pgx", dsn, ...)`，不直接用 pgx 原生驱动；占位符 `$1`

## 建 JSON/JSONB 列

用行存表（列存报 `type not supported in column store`）

## 迁移 LIKE 查询（MySQL→openGauss）

大小写不敏感：`ILIKE`（简单）或 `lower(s) LIKE lower(?)`（可走 lower 索引）；PG 库禁用 utf8mb4_* collation
