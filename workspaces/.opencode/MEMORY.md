# MEMORY.md

工作区统一记忆索引（`~/.config/opencode/workspaces/.opencode/`，随全局仓 Git）。2026-12-16 起工作区移除 `memory/` 层：活跃文档只有 `tracking/`（任务与 note 时间线）与 `assets/`；各服务 `run-local.md` 已迁入全局 `run-local` skill 的 `references/`。tracking/archive 分两处：工作区（代码/跨仓域）与 `Deployment/.opencode/`（部署域，随库 Git）；Practice 原记忆文档暂存 `~/.config/opencode/practice/wiki/memory/`（2026-12-23 记忆根已停用，待整理）。本文件 `## Tracking` 只列工作区/服务仓活跃条目；Deployment 的活跃条目与状态只在本仓 `MEMORY.md` 维护，本文件只在 `## 仓库记忆入口` 提供链接、不复制详情。

## 仓库记忆入口

> 工作区不再维护 `memory/`；Deployment 以 `tracking/` 的 `fact-todo-v1` 事实+待办文档承载长期事实（2026-12-16 起无 `memory/`）；Practice 原文档暂存 `wiki/memory/`，待整理。

- Practice → [MEMORY](/home/yyboo/.config/opencode/practice/wiki/memory/MEMORY.md) · 知识库（原记忆文档暂存 `wiki/memory/`，待整理）
- Deployment → [MEMORY](/mnt/d/platform/Deployment/.opencode/MEMORY.md) · 部署/现场（笔记/归档在本仓）

## Tracking — 正在追踪

> 2026-11-06 起工作区新记录用 `note`（时间线，无 status）；2026-12-16 起不再设 `memory/`，各仓主文档 `<repo>.md` 固定分 `## 事实` 与 `## 待办` 两节，大专题保留独立 note 并在主文档中链接。

### 工作区（跨仓）
- [日志与链路治理](tracking/日志与链路治理.md) — 受阻（2026-12-24）
- [rb_trace 链路分析](tracking/rb_trace链路分析.md) — 2026-12-24
- [edge / rule 日志输出去向（现状）](tracking/log-output-edge-rule.md) — 2026-12-24
- [网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](tracking/网关设备-CE18ADB08289.md) — 现行（2026-12-24）
- [代码架构学习记录](tracking/代码架构学习记录.md) — 2026-12-23
- [本地测试环境 0.77 开发排查入口](tracking/0.77-开发排查.md) — 现行（2026-12-24）
- [物联网服务器链路机制（跨仓速查）](tracking/物联网服务器-链路机制.md) — 现行（2026-12-24）
- [边缘服务器链路机制（跨仓速查）](tracking/边缘服务器-链路机制.md) — 现行（2026-12-24）

### rblogserver
- [rblogserver 事实与待办](tracking/rblogserver.md) — 现行（2026-12-24）

### rbEdgeServer
- [rbEdgeServer 事实与待办](tracking/rbEdgeServer.md) — 现行（2026-12-24）
- [rbEdgeServer 边缘控制回执异常：同设备 ACK 覆盖](tracking/rbEdgeServer_边缘控制回执异常_同设备 ACK 覆盖.md) — 进行中（2026-12-24）
- [rulego.send ruleserver 慢链取证](tracking/rulego-send-ruleserver-慢链取证.md) — 2026-11-24
- [rblog 模块设计缺陷分析](tracking/rblog模块设计缺陷分析.md) — 2026-12-16
- [rbEdgeServer ACK 改造：Mock 与 E2E 测试实录](tracking/rbEdgeServer_ACK改造_Mock与E2E测试.md) — 2026-12-24
- [rbEdgeServer ACK 单飞：方案差异与网关重发复核](tracking/rbEdgeServer_ACK单飞方案差异与网关重发复核.md) — 2026-12-24

### rbiotserver
- [rbiotserver 事实与待办](tracking/rbiotserver.md) — 现行（2026-12-24）

### rbIotDataserver
- [rbIotDataserver 事实与待办](tracking/rbIotDataserver.md) — 现行（2026-12-16）

### rbruleserver
- [rbruleserver 事实与待办](tracking/rbruleserver.md) — 现行（2026-12-16）
- [rbruleserver 链路追踪原理问答](tracking/链路追踪原理问答.md) — 2026-12-16

### rbstorage
> 历史归档在工作区 `archive/tracking/rbstorage/`。

### rb_log_go
- [rb_log_go 事实与待办](tracking/rb_log_go.md) — 现行（2026-12-24）
> 历史归档在工作区 `archive/tracking/log/`（旧目录名 `log`）。

## Assets

- [gw-ack-race](assets/gw-ack-race/README.md) — 网关回执覆盖 Go 模拟
- [gw-mqtt-test](assets/gw-mqtt-test/README.md) — 网关直连 MQTT 回执归属测试

> 归档索引见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)；检索：memory-lint --search <关键词>。
