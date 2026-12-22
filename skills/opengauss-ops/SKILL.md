---
name: opengauss-ops
description: openGauss 日常运维：容器部署、建库授权、库表换属主（REASSIGN OWNED / permission denied）、gsql 查元数据、兼容模式与分区表维护。触发：部署 openGauss、建库、授权、gsql、排障。
---

# opengauss-ops：openGauss 日常操作知识

> 本 skill 只装**结论与命令**（可直接执行）。
> 进入具体场景前必读对应 `references/` 文件。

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

## 场景路由

| 场景 / 触发词 | 必读 reference | 覆盖内容 |
|---|---|---|
| 部署容器（非 root + 目录挂载）：部署 / 起容器 / 挂载 / 镜像 / 就绪等待 / 文件系统 | `references/deploy-container.md` | 前提与 run-local 互斥、宿主目录、非 root 启动、180s 就绪等待、文件系统红线、其他要点 |
| 建库 / 授权 / Search Path：建用户 / 建库 / 授权 / DBCOMPATIBILITY / 权限层级 | `references/db-auth-account.md` §初始化配置 | 建用户、建库、授权两组合、权限层级、Search Path |
| 账号易主 / 库属主迁移：owner / REASSIGN OWNED / permission denied / SQLSTATE 3F001 / current_schema | `references/db-auth-account.md` §账号易主 | 标准顺序、验证 SQL、换账号前巡检、批量形态、坑 |
| RANGE 分区运维 / 按日分区巡检：PARTITION / pg_partition / P0002 / 上界 / 过期分区 / 日志巡检 | `references/range-partition.md` | DDL、三报错对照、三方向数据语义、元数据、生产只读巡检 SQL/日志/判定 |
| gsql / 元数据 / SQL 写法 / 迁移：gsql / 连接 / EXPLAIN / 锁 / 占位符 / TIMESTAMP / 索引 / Go / JSONB / LIKE 迁移 | `references/gsql-metadata-sql.md` | 容器内 gsql 连接、元数据速查、SQL 写法、索引、Go/JSONB、迁移 LIKE |

排障路由：`permission denied` / owner 问题 → `db-auth-account.md`；`P0002` / 分区报错 / 维护日志 → `range-partition.md`；gsql 连接 / 元数据 / 锁 → `gsql-metadata-sql.md`；挂载 / 9p / tmpfs / chown → `deploy-container.md`。

## 不可协商安全红线

- **目标库**：默认在 PG 兼容库 `test_db_pg` 执行；仅用户明确指定 B/A 才切换库；方言断言未验证时显式标“待验证”。
- **部署与数据**：禁止删除 openGauss 容器或清空数据目录；日常测试环境走 `run-local` skill（容器名 `opengauss`、端口 5432 相同，二者互斥），占用时只 `docker stop opengauss && docker rename opengauss opengauss-old`（保留原数据）。数据目录必须 Linux 原生块文件系统（ext4/xfs），禁止 9p（`/mnt/d`）/tmpfs（`/tmp`）；先 `chown 70:70` + `chmod 700` 再 `--user 70:70` 非 root 启动；`PGDATA=/var/lib/opengauss/data`；`/docker-entrypoint-initdb.d/*` 仅 PGDATA 为空时执行。
- **gsql**：必须绝对路径 + `LD_LIBRARY_PATH=/usr/local/opengauss/lib` + `-h localhost`；禁止把 `docker exec ...` 等 shell 命令敲进 gsql 提示符；容器内执行前先确认执行环境与监听地址。
- **建库/授权/账号**：`DBCOMPATIBILITY` 必须显式指定（不指定默认 A 模式，`''` 被当 NULL，`NOT NULL DEFAULT ''` 建表失败）；`CREATE DATABASE` 与其它语句不能挤在同一 `-c`，每条 `-c` 只放一条 DDL；`ALTER DATABASE ... OWNER TO` 只改库属主、不迁对象，必须连目标库 `REASSIGN OWNED`；**禁止 `REASSIGN OWNED BY omm TO ...`**；`REASSIGN OWNED BY` 需超级用户或同时属于新旧两角色，多库逐库执行；旧角色保留不删；业务库（rb_edge/rb_log/rb_iot）不要给 `rb_app` public CREATE；平台服务用 DSN `search_path=<私有 schema>`，不用 role 级 search_path；改密用 `ALTER USER ... IDENTIFIED BY`（同旧密码被拒绝）；owner 迁移后必须用 `pg_tables.tableowner` / `has_table_privilege` + 启动服务验证分区维护（`ALTER TABLE ... ADD PARTITION` 需表 owner，普通 `GRANT` 不够）。
- **分区与生产巡检**：追加分区上界必须严格递增；删除分区推荐始终携带 `UPDATE GLOBAL INDEX`；普通表无补分区捷径，只能 DROP 重建分区表；生产巡检只读；`context canceled`（请求路径断连噪声）与 `context deadline exceeded`（任何路径需排查）按分区 reference 判定；部署不足 maxlife 天看不到删除日志属正常；不要用 `SHOW dbcompatibility`。

## 来源与维护

> 本 skill 是 openGauss 日常操作结论与命令的现行快照（2026-08-14 提炼，含后续实证补充）；以本 skill 自身为准，不引用外部仓库文档路径。
