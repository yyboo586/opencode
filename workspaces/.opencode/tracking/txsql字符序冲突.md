---
title: TXSQL 字符序冲突：4 对大小写设备名撞 uk_t_device_name
type: task
topic: txsql字符序冲突
status: 受阻
date: 2026-11-04
updated: 2026-11-04
repo: rbiotserver
summary: TXSQL ci 撞唯一键：4 对设备、3 行 license
template: task-v2
blocker: 待拍板 D2：改 utf8mb4_bin / 注销 4 个闲置身份 / 接受差异
---

# TXSQL 字符序冲突：4 对大小写设备名撞 uk_t_device_name

## 目标

- 记录并收口 TXSQL（MySQL 8.x 同）`utf8mb4_0900_ai_ci` 与 openGauss/PG 大小写敏感不一致导致的唯一键冲突（F1）。

## 验收标准

- 生产 TXSQL 能完整承接现有设备/license 数据，且唯一键语义明确（与 PG 一致，或有据可查地接受差异）。

## 决策台账

### D1 回放阶段跳过闲置身份（2026-10-10，采纳）

- 依据：4 对仅大小写不同的设备名中，每对一个闲置直连身份（空 lastdata、无数据、3/4 无授权）+ 一个活跃网关身份；引用面 t_forever/t_forever_data/tree 为 0。
- 动作：`basecopy -skip` 跳过 4 个闲置身份，其余 4247 行照拷；生产治理与 repo DDL 是否改 `utf8mb4_bin` 另行拍板。
- 被否：照现 DDL 全量拷贝（TXSQL 直接 1062 拒绝 4 对）。
- 失效条件：生产决定注销闲置身份，或 DDL 改为 `utf8mb4_bin`。

### D2 生产方案（待拍板）

- 方案 A：name-UK 列改 `utf8mb4_bin`，保持 PG 大小写敏感语义；需评估 LIKE/排序/索引影响，同步 `initdb/txsql/init.sql` 与 repo DDL 常量，补 4 对设备可共存的回归。
- 方案 B：注销/合并 4 个闲置身份，并处理 3 行 license；不改 DDL。
- 方案 C：接受差异，仅回放跳过（不推荐：生产仍会 1062）。
- 拍板前不实施。

## 排查路径

- 现象：TXSQL 建表/回放时 `uk_t_device_name` 报 1062；openGauss 可共存 8 行。
- 机制：`utf8mb4_0900_ai_ci` 的 `ci` = case-insensitive，唯一索引比较时 `1c62f400032f` 与 `1C62F400032F` 视为同一值；openGauss/PG 大小写敏感。
- 数据画像：4 对仅大小写不同的 12 位十六进制 MAC 设备名；每对 = 同一物理设备双注册（memo 相同 / 同产品 / 注册相隔 1 小时）。
- 引用面：`t_forever` / `t_forever_data` / `tree` 引用为 0；license 除 A957 双行外其余 3 对只有活跃形态；lastdata 内部 device=大写。
- 连锁：`t_device -4`（跳过闲置身份）、`t_license -3`（3 个闲置 INSERT 被 ci 拦截；`A957d90003c9` 的 code 被同名变体覆盖）。均为 F1 连锁。
- 证据：txsql 回放验证记录 §F1（原件已清理）；`initdb/txsql/init.sql:25`；`rbstorage/dialect.go:114-122`（LikeClause 只兜底查询，不解决唯一键语义）。

## 结果

- 回放：4247 行照拷，4 个闲置身份跳过；双端内容级一致（F1 连锁差异已对账）。
- 生产：未治理；照现 DDL 上 TXSQL 仍会拒 4 对设备。
- 当前语义：openGauss 大小写敏感；TXSQL `utf8mb4_0900_ai_ci` 大小写不敏感。
- 未验证：日维护 DROP 侧在 TXSQL 的 24h 周期行为（关联 txsql 回放验证记录，原件已清理）。

## 遗留 / 下一步

1. 拍板 D2 方案 A/B/C。
2. 若 A：评估 collation 变更对 LIKE/排序/索引的影响；同步 `initdb/txsql/init.sql` 与 repo DDL 常量；补 4 对设备共存 + 查询语义回归。
3. 若 B：注销 4 个闲置身份，处理 A957 双行 / 3 行 license；补迁移脚本与验收 SQL。
4. 若 C：在 README / 部署文档明确“TXSQL 不接受仅大小写不同的设备名”，并保留回放跳过参数。

## 来源

- 2026-11-04 会话（TXSQL 字符序冲突排查与回放验证）。
- 证据：`initdb/txsql/init.sql:25`；`rbstorage/dialect.go:114-122`；txsql 回放验证记录（原件已清理）。
