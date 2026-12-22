# 建库授权与账号易主

> 场景：初始化配置（建库 / 授权 / Search Path）与账号易主 / 库属主迁移。本文件是这两类操作的全部 SQL、权限规则与踩坑的唯一真相源。

## 初始化配置（建库 / 授权 / Search Path）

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

## 账号易主 / 库属主迁移（2026-11-02 实证，7.0.0）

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

## 来源与实证

> 「账号易主 / 库属主迁移」小节为 2026-11-02 平台统一账号 rb_app 的现场实证快照（rblogserver 换账号后 `permission denied for schema log` → REASSIGN 修复；2026-11-03 补充 `current_schema()` NULL 判据与 `ADD PARTITION` owner 要求）。
