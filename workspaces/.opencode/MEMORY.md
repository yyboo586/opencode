# MEMORY.md

工作区统一记忆索引（`~/.config/opencode/workspaces/.opencode/`，随全局仓 Git）。tracking/archive 分两处：工作区（代码/跨仓域）与 `Deployment/.opencode/`（部署域，随库 Git）；Practice 为未迁仓存量。本文件 `## Tracking` 只列工作区/服务仓活跃条目；Deployment/Practice 的活跃条目与状态只在本仓 `MEMORY.md` 维护，本文件只在 `## 仓库记忆入口` 提供链接、不复制详情。服务仓以本文件为准。单仓 memory 存本文件 `memory/<repo>/`；Deployment/Practice 例外。

## Memory — 项目事实与参考

- [rblog 日志上行管线](memory/日志上行管线.md) — 现行（2026-11-20）
- [archify 产物索引与组织约定](memory/archify产物索引.md) — 现行（2026-11-24）
- [edge / rule 日志输出去向（现状）](memory/log-output-edge-rule.md) — 现行（2026-11-24）
- [rb_trace 链路分析](memory/rb_trace链路分析.md) — 现行（2026-11-23）

## Memory — 各仓迁入

> 服务仓（rbEdgeServer / rbiotserver / rblogserver / rbruleserver / rbIotDataserver）的 memory 文档已迁入本目录；各仓不再保留 `MEMORY.md` / `memory/`。
> Deployment / Practice 例外，仍在各仓 `.opencode/`。

### rbEdgeServer
- [rbEdgeServer 构建、测试与本地启动](memory/rbEdgeServer/run-local.md) — 现行（旧格式）（2026-11-24）
- [生产部署准备清单（1.4.5 → 1.5.3）](memory/rbEdgeServer/deploy-prep.md) — 待部署（旧格式）（2026-11-24）
- [rblog 模块设计缺陷分析](memory/rbEdgeServer/rblog模块设计缺陷分析.md) — 现行（旧格式）（2026-11-24）
- [网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](memory/rbEdgeServer/网关设备-CE18ADB08289.md) — 现行（2026-12-09）

### rbiotserver
- [存储机制与 collection 业务](memory/rbiotserver/存储机制与collection业务.md) — 现行（旧格式）（2026-11-24）
- [架构与消息流](memory/rbiotserver/架构与消息流.md) — 现行（旧格式）（2026-11-24）
- [rbiotserver 生产部署准备清单](memory/rbiotserver/deploy-prep.md) — 现行（2026-11-24）
- [MQTT 消息处理逻辑分析](memory/rbiotserver/MQTT消息处理逻辑.md) — 现行（旧格式）（2026-11-24）
- [MQTT 消息 hook 处理链路分析](memory/rbiotserver/mqtt-hook处理链路.md) — 现行（旧格式）（2026-11-24）
- [rbiotserver 性能分析 Q&A](memory/rbiotserver/perf-diagnosis.md) — 现行（2026-11-24）
- [本地启动服务（rbiotserver）](memory/rbiotserver/run-local.md) — 现行（旧格式）（2026-11-24）
- [visualdevice 接口逻辑](memory/rbiotserver/visualdevice接口逻辑.md) — 现行（2026-11-24）

### rblogserver
- [生产部署准备清单（1.0.10 → v1.2.2）](memory/rblogserver/deploy-prep.md) — 现行（2026-11-24）
- [本地启动服务（rblogserver）](memory/rblogserver/run-local.md) — 现行（2026-11-24）
- [rb_trace 链路追踪数据分析 SQL 手册](memory/rblogserver/trace-sql-playbook.md) — 现行（2026-11-24）

### rbruleserver
- [rbruleserver 链路追踪原理问答](memory/rbruleserver/链路追踪原理问答.md) — 现行（2026-11-24）
- [rbruleserver 生产部署准备清单](memory/rbruleserver/deploy-prep.md) — 现行（2026-11-24）
- [本地启动服务（rbruleserver）](memory/rbruleserver/run-local.md) — 现行（旧格式）（2026-11-24）
- [HTTP 与 MCP 入口埋点（暂不实施）](memory/rbruleserver/HTTP与MCP入口埋点分析.md) — 现行（2026-11-24）
- [logserver_exporter 批量写入（暂不实施，方案备查）](memory/rbruleserver/logserver-提供批量写入接口.md) — 现行（2026-11-24）

### rbIotDataserver
- [本地启动服务（rbIotDataserver）](memory/rbIotDataserver/run-local.md) — 现行（旧格式）（2026-11-24）
- [测试环境 Mongo 标准（rbIotDataserver）](memory/rbIotDataserver/test-env-mongo.md) — 现行（旧格式）（2026-11-24）

## 仓库记忆入口

> 服务仓记忆见上方 `## Memory — 各仓迁入`；项目层不再维护 `MEMORY.md` / `memory/`。
> Deployment / Practice 例外，仍在各仓 `.opencode/`。

- Practice → [MEMORY](/mnt/d/platform/Practice/.opencode/MEMORY.md) · 知识库（未迁仓）
- Deployment → [MEMORY](/mnt/d/platform/Deployment/.opencode/MEMORY.md) · 部署/现场（笔记/归档在本仓）

## Tracking — 正在追踪

> 2026-11-06 起工作区新记录用 `note`（时间线，无 status）。

### 工作区（跨仓）
- [日志与链路治理](tracking/日志与链路治理.md) — 受阻（2026-11-04）

### rblogserver

### rbEdgeServer
- [rulego.send ruleserver 慢链取证](tracking/rulego-send-ruleserver-慢链取证.md) — 2026-11-24
- [rbEdgeServer 服务待办与问题台账](tracking/rbEdgeServer.md) — 进行中（2026-12-15）

### rbiotserver
- [rbIotServer 服务待办与问题台账](tracking/rbiotserver.md) — 进行中（2026-12-15）

### rbIotDataserver
- [rbIotDataserver 服务待办与问题台账](tracking/rbIotDataserver.md) — 进行中（2026-12-15）

### rbruleserver

### rbstorage
> 历史归档在工作区 `archive/tracking/rbstorage/`。

### rb_log_go
> 历史归档在工作区 `archive/tracking/log/`（旧目录名 `log`）。

## Assets

- [gw-ack-race](assets/gw-ack-race/README.md) — 网关回执覆盖 Go 模拟
- [gw-mqtt-test](assets/gw-mqtt-test/README.md) — 网关直连 MQTT 回执归属测试

> 归档索引见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)；检索：memory-lint --search <关键词>。
