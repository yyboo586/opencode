---
title: 调查：openGauss init 脚本设计陷阱
type: investigation-report
domain: openGauss
date: 2026-06-30
tags: [openGauss, init脚本, 设计陷阱, search_path, DBCOMPATIBILITY, session, 匿名块, currval, 事务, PG继承, 调查聚合]
status: concluded
related-docs:
  - path: ../og-基础操作.md
    relation: 部署/连接/备份等日常操作
  - path: ../README.md
    relation: 断言 D1-D5 清单（checklist 形态）
  - path: ./调查-兼容模式行为.md
    relation: D2 DBCOMPATIBILITY 相关的兼容模式行为
summary: openGauss init 脚本设计与执行中的反直觉陷阱聚合（2026-06-30 RC3 重置）。5 个问题章节：search_path 是 session 级 / DBCOMPATIBILITY 创建后不可 ALTER / \c 重置 session 缓存 / **DO 匿名块 RC3 改为事务敏感（DDL 失败时前面 DDL 回滚）** / currval 是 session-local。都是 PG/openGauss 设计原则。
---

# 调查：openGauss init 脚本设计陷阱

> 📋 **状态**：已结案
> 📅 **日期**：2026-06-30
> 🏷️ **领域**：openGauss init 脚本设计
>
> 本调查聚合 init 脚本设计与执行中的反直觉陷阱。每章节包含完整的命令 + 终端输出。**日常操作**（连接、查询、备份）→ [og-基础操作.md](../og-基础操作.md)。**版本相关断言**（RC3 状态）→ [README.md](../README.md)。

---

## §一. `SET search_path` 是 session 级，不服务端兜底

### 1.1 现象

同一个 service 用户连两次数据库，两次 `SHOW search_path` 结果不同；或者应用代码明明设置了 `search_path = xxx`，连进库后却看到默认值。

### 1.2 RC3 验证（2026-06-30）

**两个独立 docker exec = 两个独立 session**：

```bash
# session A: SET
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U test_user -d test_db_pg -W Test@1234 -tA \
   -c \"SET search_path TO public,pg_catalog; SHOW search_path;\""
# → public, pg_catalog

# session B (independent connection)
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U test_user -d test_db_pg -W Test@1234 -tA \
   -c \"SHOW search_path;\""
# → public  (init 脚本 ALTER USER 设的服务端默认)
```

**注**：RC3 在 SET `search_path TO public, pg_catalog` 时触发 warning：

> `WARNING: It is invalid to set pg_temp or pg_catalog behind other schemas in search path explicitly. The priority order is pg_temp, pg_catalog and other schemas.`

PG 11+ 引入的语法层防护——pg_catalog 必须在其他 schema 之前。

### 1.3 根因

`SET search_path TO ...` 是 **session 级**配置，只对当前连接生效。如果客户端在连接串/驱动层拼 DSN 时被覆盖、连接池归还-重借链路上别的 session 污染过这个变量、或应用每次新建连接，结果就不可控。

### 1.4 修复

写服务端配置，存进 `pg_db_role_setting` 系统表：

```sql
ALTER USER <service_user> SET search_path TO <schema1>, <schema2>, public;
```

写入服务端配置后：
- 新连接一建立就生效，连接池透明
- 客户端连接串无法覆盖（除非显式 `SET` 重置）

这是 [`init.opengauss.sql`](../../scripts/init.opengauss.sql) 的核心设计点。

---

## §二. DBCOMPATIBILITY 创建后不可 ALTER

### 2.1 现象

init 脚本跑完，发现选错了兼容模式，想 `ALTER DATABASE xxx SET DBCOMPATIBILITY = 'B';` 报错。

### 2.2 RC3 验证

```bash
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U gaussdb -d postgres -W Test@1234 \
   -c \"ALTER DATABASE test_db_pg SET DBCOMPATIBILITY = 'A';\""
# → ERROR:  unrecognized configuration parameter "dbcompatibility"

# 对照：ALTER DATABASE SET 普通 GUC 应可用
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U gaussdb -d postgres -W Test@1234 \
   -c \"ALTER DATABASE test_db_pg SET search_path = 'public';\""
# → ALTER DATABASE  (成功，证明 ALTER DATABASE 自身可用)
```

详见 [调查-兼容模式行为 §四](./调查-兼容模式行为.md)。

### 2.3 根因

openGauss 把 `DBCOMPATIBILITY` 当作库的"创建期属性"（creation-time property），而非"运行时配置"（runtime config）。

7.0.0-RC3 同样把 `dbcompatibility` 实现为 `pg_database` 表字段而非 GUC，所以 `ALTER DATABASE SET` 走 GUC 路径时报"参数未识别"。

### 2.4 修复

```sql
-- 1. 先断开所有连接
\c postgres
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'xxx';

-- 2. DROP + CREATE
DROP DATABASE xxx;
CREATE DATABASE xxx ... DBCOMPATIBILITY = 'B';
```

> 预防：建库前先确认业务是 O 风格（A）、PG 风格（PG）、还是混合（B 兼容 O 与 PG）。详见 [README.md §一 兼容模式决策](../README.md)。
>
> ⚠️ B 模式下 DROP DATABASE 会被 dolphin 拦截，详见 [调查-兼容模式行为 §七](./调查-兼容模式行为.md)。

---

## §三. `\c` 重置 session 缓存

### 3.1 现象

`CREATE DATABASE xxx; \c xxx;` 之后，跨库执行的视图/函数/物化视图引用不到。

### 3.2 RC3 验证（2026-06-30）

`\c` 在 heredoc/脚本模式下强制密码提示，无 `expect` 的环境需用 `docker exec -i` 喂两次密码：

```bash
docker exec -i opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U test_user -d test_db_pg" << 'OUTEREOF'
Test@1234
SET search_path TO public, pg_catalog;
SHOW search_path;
\echo '-- before \c --'
\c test_db_pg
Test@1234
SHOW search_path;
\q
OUTEREOF
```

输出：

```
SET
    search_path
--------------------
 public, pg_catalog
(1 row)

-- before c --
You are now connected to database "test_db_pg" as user "test_user".
 search_path
-------------
 public
(1 row)
```

> `\c` 后从 `public, pg_catalog` 重置为 `public`（init 脚本 `ALTER USER` 设的服务端默认）

### 3.3 根因

`\c` 是 gsql/psql 的**客户端元命令**（meta-command），不是 SQL。它会：
1. 关掉当前连接
2. 用同套 host/port/user 重连到目标库
3. **重置 session-level 变量**（search_path、role、临时表、prepared statement 等）

新库的 catalog（pg_class / pg_namespace 等）在新 session 里需要重新加载，旧 session 缓存的对象引用会失效。

### 3.4 修复

- 跨库操作要么用 `dblink` / `postgres_fdw`（真正的跨库查询），要么拆成两个独立 session
- init 脚本里 `\c` 之后所有 DDL/DML 都视为"新库新 session"，不要假设旧 session 的临时对象、prepared statement 还在
- ⚠️ `\c` 在脚本模式下强制密码提示——自动化场景需用 `expect` 或 `docker exec -i` 喂密码

---

## §四. `DO $$ ... $$;` 匿名块事务行为 — **RC3 已变化**

### 4.1 现象（变化前后）

| 版本 | DO 块内 DDL 失败时，前面成功的 DDL 状态 |
|------|----------------------------------------|
| RC1 / 6.0.x | **仍生效**（不回滚）——DDL 在 PG/openGauss 里本身不可回滚的旧行为 |
| **RC3** | **回滚**（前面 DDL 不存在）——DO 块现在是事务敏感的 |

### 4.2 RC3 验证（2026-06-30）

**主实验（V2 + 独立 session 查 pg_class）**：

```sql
DROP TABLE IF EXISTS t_do_test;
DROP TABLE IF EXISTS t_do_test2;
DO $$
BEGIN
    CREATE TABLE t_do_test (id int);          -- 成功
    CREATE TABLE t_do_test2 (id int);         -- 成功
    CREATE TABLE t_do_test (id int, name varchar);  -- 失败：重复表名
END $$;
```

跑完 DO 块的完整终端输出：

```
gsql:/tmp/D4_v2.sql:1: NOTICE:  table "t_do_test" does not exist, skipping
DROP TABLE
DROP TABLE
gsql:/tmp/D4_v2.sql:8: ERROR:  relation "t_do_test" already exists in schema "public"
DETAIL:  creating new table with existing name in the same schema
CONTEXT:  SQL statement "CREATE TABLE t_do_test (id int, name varchar)"
PL/pgSQL function inline_code_block line 5 at SQL statement
```

独立 session 查 `pg_class`：

```
=== 独立 session 查 t_do_test / t_do_test2 是否存在 ===
No matching relations found.

=== 用 SELECT 查 pg_class ===
 relname
---------
(0 rows)
```

**t_do_test 和 t_do_test2 都没建**——RC3 把前面两条都回滚了，与 RC1 的"部分生效"行为相反。

**对照实验（V3a 无 EXCEPTION / V3b 用 BEGIN/EXCEPTION）**：

```sql
-- V3a: 无 EXCEPTION → 整个 DO 块前面 DDL 回滚
DO $$
BEGIN
    CREATE TABLE t_a (id int);
    CREATE TABLE t_b (id int);
    CREATE TABLE t_a (id int, name varchar);  -- 失败
END $$;
-- pg_class → (0 rows)

-- V3b: 用 BEGIN/EXCEPTION 包裹失败 DDL → 前面 DDL 保留
DO $$
BEGIN
    CREATE TABLE t_c (id int);
    BEGIN
        CREATE TABLE t_c (id int, name varchar);
    EXCEPTION
        WHEN OTHERS THEN
            RAISE NOTICE 'caught: %', SQLERRM;
    END;
END $$;
-- pg_class → t_c (1 row)
```

**V3a/V3b 结论**：
- V3a（无 EXCEPTION）：DO 块失败时**整块回滚**（pg_class 0 行）
- V3b（BEGIN/EXCEPTION 包裹）：子块失败被捕获，**前面 DDL 保留**（pg_class 有 t_c）

### 4.3 根因

**RC3 的 DO 块现在是事务敏感的**——可能因为 RC3 实现了更严格的隐式事务管理，把整个 DO 块执行纳入单一原子单元。中间任何一条 DDL 失败，前面的 DDL 也回滚。

但用 `BEGIN ... EXCEPTION WHEN OTHERS THEN NULL; END;` 显式包裹失败 DDL——PG/openGauss 的 subtransaction（SAVEPOINT）机制可以挽救前面 DDL（V3b 验证）。

> ⚠️ 这与 RC1 的"DDL 不能回滚"经验**相反**。init 脚本如果有"依赖重复建表报错"的幂等设计，**必须重写**。

### 4.4 修复

1. **每条 DDL 加 `IF NOT EXISTS` 守卫**（最稳）：

```sql
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_class WHERE relname = 't1') THEN
        CREATE TABLE t1 (id int);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_class WHERE relname = 't2') THEN
        CREATE TABLE t2 (id int);
    END IF;
END $$;
```

2. **失败 DDL 用 `BEGIN/EXCEPTION` 显式捕获**（适合"允许失败"的场景）：

```sql
DO $$
BEGIN
    CREATE TABLE app.t_x (id int);
    BEGIN
        CREATE TABLE app.t_x (id int, name varchar);  -- 可能因重复失败
    EXCEPTION
        WHEN duplicate_table THEN
            NULL;  -- 静默忽略重复
    END;
END $$;
```

3. **拆成多个 init 文件**——每个文件单独跑、单独验证，避免一个 DO 块内多条 DDL 的事务耦合

4. ❌ **不能再用"重复表名报错"作为幂等检查**——RC3 已不会让前一次成功保留

---

## §五. `currval()` 是 session-local

### 5.1 现象

session A 调 `nextval('t_id_seq')` 后，session B 调 `currval('t_id_seq')` 报 `currval of sequence "t_id_seq" is not yet defined in this session`。

### 5.2 RC3 验证（2026-06-30）

**session A**：nextval + currval

```bash
docker cp /tmp/D5_create.sql opengauss:/tmp/D5_create.sql
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U test_user -d test_db_pg -W Test@1234 -f /tmp/D5_create.sql"
```

输出：

```
SELECT nextval('test_seq');
 nextval
---------
       1
(1 row)

SELECT currval('test_seq');
 currval
---------
       1
(1 row)
```

**session B（独立 docker exec）**：没跑过 nextval 直接 currval

```bash
docker cp /tmp/D5_currval.sql opengauss:/tmp/D5_currval.sql
docker exec opengauss bash -c \
  "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql \
   -h localhost -U test_user -d test_db_pg -W Test@1234 -f /tmp/D5_currval.sql"
```

输出：

```
gsql:/tmp/D5_currval.sql:1: ERROR:  currval of sequence "test_seq" is not yet defined in this session
CONTEXT:  referenced column: currval
```

### 5.3 根因

`currval()` 是 **session-local 的"上一次 nextval 结果"**，**不读跨 session 的当前值**。

这是 PG/openGauss 的**有意设计**——避免并发场景下读出"未提交的值"（事务隔离考虑）。

### 5.4 修复

- 取"序列当前值"用 `last_value` 视图：

```sql
SELECT * FROM pg_sequences WHERE sequencename = 't_id_seq';
```

- 但注意 `last_value` 在高并发下也不准（nextval 之后事务回滚不回退序列）
- 真正能用的"序列快照"——业务应该用 `nextval()` 显式取值后用这个值，**不要依赖"取序列最新值"**

---

## 关联文档

| 文档 | 关系 |
|------|------|
| [og-基础操作.md](../og-基础操作.md) | 日常操作单一入口 |
| [README.md](../README.md) | D1-D5 checklist（每条一句话索引到本调查对应章节） |
| [README.md](../README.md) | 断言 D1-D5 清单（RC3 状态） |
| [调查-兼容模式行为.md](./调查-兼容模式行为.md) | §二 DBCOMPATIBILITY 不可改的兼容模式衍生细节 |
| [og-通用-自增序列.md](../og-通用-自增序列.md) | §五 currval 行为的机制类权威说明 |
| [og-通用-用户与权限体系.md](../og-通用-用户与权限体系.md) | §一 search_path 与权限模型 |

---

## 实证记录

> 2026-06-30 RC3 重置。6.0.x/RC1 历史对比数据已删除。

| 章节 | 日期 | 环境 | 备注 |
|------|------|------|------|
| §一 | 2026-06-30 | 7.0.0-RC3 | search_path session 级；服务端默认 `public`（init 脚本 ALTER USER 设） |
| §二 | 2026-06-30 | 7.0.0-RC3 | DBCOMPATIBILITY 不可改，行为与 RC1 一致 |
| §三 | 2026-06-30 | 7.0.0-RC3 | `\c` 重置 session-level（search_path `public, pg_catalog` → `public`） |
| §四 | 2026-06-30 | 7.0.0-RC3 | **DO 块现在是事务敏感的**——DDL 失败时前面 DDL 回滚；用 BEGIN/EXCEPTION 可挽救 |
| §五 | 2026-06-30 | 7.0.0-RC3 | currval session-local，行为与 RC1 一致 |
