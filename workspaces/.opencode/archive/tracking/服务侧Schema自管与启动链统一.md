---
title: 服务侧 Schema 自管与启动链统一
type: task
topic: schema-bootstrap
status: 已完成
date: 2026-10-24
updated: 2026-11-04
repo: platform（工作区级：四仓 + rbstorage + Deployment）
summary: 四仓服务侧自管 schema/search_path；部署侧只建库授权
template: task-v1
---

# 服务侧 Schema 自管与启动链统一

> 2026-11-04 归档：四仓 schema 自举/search_path/current_schema 已落地（rblogserver 5a7c099、rbiotserver 99be285、rbIotDataserver 89af6bd、rbEdgeServer 7c3dc0f/082b535、rbstorage d3a938b）；原排期 blocker 失效。

## 目标

- 统一四仓启动链：服务侧负责建 schema、设 search_path、建表/索引/序列/分区；部署侧只建库 + 授权。
- 消除“部署设 public、代码又建私有 schema”的双真相源，避免升级时同名表跨 schema 触发 SQLSTATE 21000。
- rbstorage 分区查询按当前 schema（`current_schema()`）限定；迁移窗口/遗留同名表不再炸启动。
- rblogserver edge 库 public → `log` 迁移；中央 MySQL 不变。
- 写死共享库例外：rbiotserver + rbIotDataserver 在 `rbiot` 库共用一个 schema，不按服务拆。

## 决策台账

### D1 服务侧自管 schema/search_path（2026-10-24，采纳）
依据：部署侧只建库 + 授权；服务自己建 schema、设 search_path、建对象，避免两套真相源。rbEdge 已是该形态。
被否：
- 部署侧建 schema + 设 search_path（原 public 方案）：与代码自建 `edge` 冲突，本次事故根因；`init_db.sh` 的 `SCHEMA_NAME` 是全局变量，同时用于 rb_edge/rb_log/nacos，改私有 schema 要拆参数。
- 共享 bootstrap 放 rbstorage：用户拍板各服务留一份，避免共享库承担启动策略。
失效条件：客户环境禁止服务用户 `CREATE SCHEMA`，且无法授 DB owner / `CREATE ON DATABASE`。

### D2 私有 schema 的粒度是“服务数据库”，不是“服务”（2026-10-24，采纳）
- edge：`rb_edge` → `edge`；`rb_log` → `log`（两个库）。
- 中央 MySQL：database 即 schema；`rb_log`、`rbiot` 两库，不做 schema 逻辑。
- 中央 pgx（如有）：rbiotserver + rbIotDataserver 共用 `rbiot` 库里的 `iot` schema；rblogserver 用 `log`。共享表不能拆 schema。
被否：
- 每服务一个 schema 且共享一个 `rbiot` 库：会把 `t_forever_data` / `t_log` 拆散，破坏 rbiotserver/rbIotDataserver 共享表。

### D3 rbstorage 分区查询仍要修（2026-10-24，采纳；2026-10-30 已实现）
依据：`ListPartitionsSQL` 按 `relname` 反查、不看 search_path；迁移窗口/遗留 public 表仍会 SQLSTATE 21000。策略只减少新重复，不能保证查询正确。
方案：`pg_partition` join `pg_class` + `pg_namespace`，加 `n.nspname = current_schema()`；补“双 schema 同名表”回归测试。
被否：只靠“不再产生重复表”不修查询（迁移窗口不可控，失败形态是整服务起不来）。
实现（2026-10-30）：`opengauss.go` 的 ListPartitionsSQL 改为 `pg_partition p JOIN pg_class t ON t.oid = p.parentid JOIN pg_namespace n ... WHERE n.nspname = current_schema()`；`EstimateRowCountQuery(schema=="")` 同步按 current_schema() 限定；回归用例 `TestIntegration_ListPartitions_SchemaScoped`（真库双 schema 同名表，各自只列自己的分区）+ dialect 字符串断言。

### D4 每服务复制同一套 bootstrap（2026-10-24，采纳）
函数：`ensureDatabase` / `ensureServiceSchema` / `dsnWithSearchPath`；MySQL 全部 no-op。
2026-10-30 调整：不实现 `verifyCurrentSchema` —— DSN 已固定 `search_path`，schema 缺失时首条建表 DDL 直接报错，代码内不再重复校验。
- `dsnWithSearchPath` 强制：DSN 已有 `search_path` 且不等于服务 schema → fail-fast；没有则追加 `search_path=<schema>`，不写 `,public`。
- ~~`verifyCurrentSchema`~~：2026-10-30 移除（用户拍板）：DSN 固定 search_path 后，schema 缺失在建表 DDL 阶段即报错，无需额外校验。
被否：rbstorage 提供共享 bootstrap（用户拍板各服务留一份）。

### D5 rblogserver public→log 同轮迁移（2026-10-24，采纳）
依据：用户拍板“一起做”。
实测（本地 PG 16）：`ALTER TABLE parent SET SCHEMA` 移动父表/索引/owned sequence，但不移动子分区；分区需逐个 `SET SCHEMA`。
openGauss 需 test-env rehearsal；回滚 = 反向 `SET SCHEMA` + 旧镜像。

## 排查路径

- 2026-10-24 现场：1.7.0 边缘盒更新 rbEdge 1.5.4 二进制后 panic `预建 iot_message 分区失败: ... SQLSTATE 21000`。
- 诊断：`public.iot_message`（未分区，5,372,063 行，position == max，backlog=0）与 `edge.iot_message`（分区表，1 个当天分区，0 行）同名；`ListPartitionsSQL` 子查询返回 2 行。
- 处置：public 表让名 `iot_message_bak_20261024`；热替换的 1.5.4 启动；30s 采样 `edge.iot_message` +251 行、position 前进 30.6s、7 个日分区、日志无错；旧表（5.3GB）经用户确认后清理。
- 旧镜像 `rbedgeserver:v1.4.6-arm64` 是 edge schema 之前版本，用 public；新二进制 1.5.4 用 edge；容器镜像标签仍是 v1.4.6（热替换，未换镜像）。
- 审计：
  - rblogserver：无 schema/search_path，edge 用 public；同款 `ListPartitions` 调用。
  - rbiotserver：主库 MySQL；pgx 仅 etl；分区维护 MySQL `DATABASE()` 限定。
  - rbIotDataserver：支持 pgx/mysql；自己不维护分区，依赖 rbiotserver 维护共享表。
  - rbruleserver：无 SQL DB。
  - 部署 edge `init_db.sh`：固定 `SCHEMA_NAME=public` + `ALTER USER SET search_path=public`。
  - 中央 1.7.0：`DB_KIND=mysql`，`rb_log` / `rbiot` 两库，database 即 schema。

## 结果

- 现场已恢复：edge 服务 1.5.4 运行在 `edge` schema；public 旧表已清理；rblog 仍在 public。
- 2026-10-30 复现：`rb_edge` 库先按 search_path=public 建过 edge 表分区，后 search_path 改 `edge`，
  服务启动在分区预建阶段报错（同 `ListPartitionsSQL` 缺陷）。
- 2026-10-30 已实现 rbstorage 侧修复（D3）与四仓服务侧 bootstrap（D4：建 schema + DSN search_path）；
  Deployment edge `init_db.sh` 已收敛为「只建库 + 授权」，AGENTS.md 增加 schema 规则；存量 public→私有 schema 迁移仍未开始。

## 遗留 / 下一步

1. ✅ rbstorage：`ListPartitionsSQL` 已按 `current_schema()` 限定；`EstimateRowCountQuery` 空 schema 分支同步收口；回归用例 `TestIntegration_ListPartitions_SchemaScoped`（真库，双 schema 同名表）已绿（2026-10-30）。
   - 待办：四仓升 rbstorage v0.2.0（含 rbEdgeServer 当前 pin v0.1.0）后该修复才生效；本地已用 `replace ../rbstorage` 联调。
2. ✅ 四仓 bootstrap（2026-10-30）：`ensureServiceSchema` + DSN `search_path` + `verifyCurrentSchema` 已落地；
   `ensureDatabase` 仍只在 rbEdge（其余服务假定库由部署侧建好）。
   - rbEdge：`edge`，已去掉 `,public` 兜底（原 `edge,public`），新增 `CurrentSchema == edge` 自检；
   - rblogserver：`log`（`internal/conf/service_identity.go`），`NewData` 内自举 + 自检；
   - rbiotserver / rbIotDataserver：`iot`（MySQL 侧校验库名 `rbiot`）。
   - ⚠️ rblogserver 切 `log` 后，边缘 `rb_log` 库的 public 旧表将不再可见——必须先完成第 4 条迁移再发镜像。
3. ✅ 部署包 edge `init_db.sh`（2026-10-30）：`rb_edge` / `rb_log` 只保留建用户、建库（`OWNER $user`）；
   已删 `GRANT public`、`ALTER USER SET search_path`、`has_schema_privilege(public)` 校验；Nacos public 不动；central 1.7.0 不动（MySQL）。
   服务侧统一：四仓 `bootstrapServiceSchema`（建 schema + `CurrentSchema` 自检）、DSN 带 `search_path` + `timezone=UTC`
   （rbEdge 原先 `edge,public` 与无时区参数，已一并统一）。
4. rblogserver edge 库 public→log 迁移：停 logserver → 建 `log` → 父表 `SET SCHEMA` → 子分区逐个 `SET SCHEMA` → 校验 → 起新镜像；test-env openGauss rehearsal；回滚反向。
5. rbIotDataserver 分区维护归属：rbiotserver 维护 `rbiot` 库的 `t_log` / `t_mqtt_message` / `t_forever_data`；单独 pgx 部署是否补维护待定。
6. 待确认：schema 名 `log` / `iot`；中央是否有 pgx 部署；rblog 迁移窗口；rbIotDataserver 是否补维护。
