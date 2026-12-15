---
type: design
date: 2026-10-11
status: 已完成（2026-10-11，集成测试通过）
repo: rbEdgeServer
---

# 四仓 DDL 声明风格统一（rbEdgeServer 侧）

## 决策

- **背景**：四仓 DDL 声明风格三分，用户拍板统一到 rbiotserver 形态（`xxxSchema(driver string) []string` + schemaexec.ExecStmts 收口）。统一约定与被否方案详见 rbiotserver 同名 tracking 档。
- **本仓改动（结构变化最大）**：`storage/storage.go` 四件套（`resolveDBName` / `createIotMessage` / `verifyIotMessageIndex` / `iotMessageMySQLDDL`）收敛为 `iotMessageSchema(driver string) []string` + `InitSchema` 一行委托 ExecStmts；driver→"MySQL"/"openGauss" 字面量间接层删除。
- **行为变化（等价或增强）**：MySQL 侧 created_at 索引从建表内联（`INDEX idx_...`）改为独立 `CREATE INDEX` 元素——幂等语义等价（schemaexec 去 IF NOT EXISTS + 1061 容错），并获得"表已存在而索引缺失可自愈"能力，`verifyIotMessageIndex` 补刀职责被自然吸收。非唯一二级索引不受分区表 ERROR 1503 约束，独立建索引合法。
- **范围外**：`ensureDatabase`（pgx 建库 bootstrap）/ `setupEdgeSchema`（CREATE SCHEMA edge）为库级前置，不属表级 DDL，保持原样。
- **测试同步**：`schema_ddl_test.go` 被测单元从 `iotMessageMySQLDDL` 改为 `iotMessageSchema(driver)` 纯函数形态契约，新增 openGauss 分支断言（BIGSERIAL/JSONB/无表尾）。
- **镜像同步（本次唯一需刷新）**：initdb/txsql/init.sql 索引内联改独立裸 CREATE INDEX；双镜像头部真相源函数名更新为 iotMessageSchema。

## 验证

- `go build ./...` + `go vet` 通过；`go test ./storage/`（TestInit 首启建表 / 幂等重跑 / TestWrite，openGauss 后端）全过；schema 形态契约测试双分支全过。本仓测试基建固定 openGauss DSN 无后端切换机制，MySQL 侧执行路径由 schemaexec（Executor 库）+ 形态契约测试覆盖。
