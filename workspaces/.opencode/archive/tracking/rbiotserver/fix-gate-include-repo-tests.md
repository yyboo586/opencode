---
type: debug
date: 2026-10-09
status: 已完成
repo: rbiotserver
---

# 测试门禁扩充：storage/repository + database 纳入 make test 矩阵

> 2026-11-04 归档：Makefile GATE_PKGS 与 DROP 降级已提交（89974ee / 1b28ac4）。

## 决策（2026-10-09，用户拍板）

- **采纳 ①：`deviceSchema` 补 `DROP INDEX IF EXISTS uk_t_device_iot_username`**——存量库 uk→普通索引降级契约落地（测试注释自 1b28ac4 起的既定意图；AGENTS.md「存量表结构升级路径」要求）。fresh 库 no-op；MySQL 系走 schemaexec 转换 + 1091 容错。
- **采纳 ②：GATE_PKGS 纳入 `./database ./storage/repository`**——原排除登记理由经实测均解除：脏数据登记（4349 license/492 log/58928 mqtt）早已不存在；159 用例唯一失败即 uk 迁移用例（结构性红：生产代码从未实现该 DROP，非环境问题）。
- **采纳 ③：测试自清理补齐**——`appendTslRow` helper 内 t.Cleanup（覆盖全部 RMW/corrupt 场景）+ lua corrupt 用例 + uk 迁移用例（均为精确 id 删除）。
- **采纳 ④：双库（test_db_pg / txsql test_db）存量残留一次性清理**——用户显式授权；systest fixture（alertTsl1_id/alertTsl2_id）保留。
- **被否 A**：修改 uk 迁移测试放弃断言——删除存量升级路径覆盖，违背测试规范。
- **被否 B**：TestMain 全表前缀清扫——与既有 per-test pre-clean 机制重复，无增量价值。

## 现状

- `make test` 双后端 16 包全绿；`make lint`（vet 扩围）干净；双库测试残留清零。
- 稳态特征：per-test pre-clean 设计下，每轮运行末会留少量「最后执行用例」的行，自愈于下轮（不影响 gate）；高风险场景（corrupt 行、uk 迁移用例）已由 t.Cleanup 覆盖。
