# MEMORY.md

工作区统一记忆索引（`~/.config/opencode/workspaces/.opencode/`，随全局仓 Git）。tracking/archive 分两处：工作区（代码/跨仓域）与 `Deployment/.opencode/`（部署域，随库 Git）；Practice 为未迁仓存量。本文件 `## Tracking` 汇总全部活跃条目；Deployment/Practice 状态以各根自己的 `MEMORY.md` 为准，服务仓以本文件为准。单仓 memory 存本文件 `memory/<repo>/`；Deployment/Practice 例外。

## Memory — 项目事实与参考

- [本地服务编排](memory/本地服务编排.md) — 已过时（2026-11-24 归档）
- [rblog 日志上行管线](memory/日志上行管线.md) — 现行（2026-11-20）
- [archify 产物索引与组织约定](memory/archify产物索引.md) — 现行（2026-11-24）
- [边缘服务器](memory/边缘服务器.md) — 现行（2026-11-04）
- [edge / rule 日志输出去向（现状）](memory/log-output-edge-rule.md) — 现行（2026-11-24）
- [中央服务器](memory/中央服务器.md) — 现行（2026-11-04）
- [rb_trace 链路分析](memory/rb_trace链路分析.md) — 现行（2026-11-23）
- [网关设备 CE18ADB08289（Wi-Fi Mesh + Modbus RTU）](memory/网关设备-CE18ADB08289.md) — 现行（2026-12-09）

## Memory — 各仓迁入

> 服务仓（rbEdgeServer / rbiotserver / rblogserver / rbruleserver / rbIotDataserver）的 memory 文档已迁入本目录；各仓不再保留 `MEMORY.md` / `TOPICS.md` / `memory/`。
> Deployment / Practice 例外，仍在各仓 `.opencode/`。

### rbEdgeServer
- [rbEdgeServer 构建、测试与本地启动](memory/rbEdgeServer/run-local.md) — 现行（旧格式）（2026-11-24）
- [生产部署准备清单（1.4.5 → 1.5.3）](memory/rbEdgeServer/deploy-prep.md) — 待部署（旧格式）（2026-11-24）
- [rblog 模块设计缺陷分析](memory/rbEdgeServer/rblog模块设计缺陷分析.md) — 现行（旧格式）（2026-11-24）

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
- [本地启动服务（rbIotDataserver）](memory/rbIotDataserver/local-run.md) — 现行（旧格式）（2026-11-24）
- [测试环境 Mongo 标准（rbIotDataserver）](memory/rbIotDataserver/test-env-mongo.md) — 现行（旧格式）（2026-11-24）

## 仓库记忆入口

> 服务仓记忆见上方 `## Memory — 各仓迁入`；项目层不再维护 `MEMORY.md` / `TOPICS.md` / `memory/`。
> Deployment / Practice 例外，仍在各仓 `.opencode/`。

- Practice → [MEMORY](/mnt/d/platform/Practice/.opencode/MEMORY.md) · 知识库（未迁仓）
- Deployment → [MEMORY](/mnt/d/platform/Deployment/.opencode/MEMORY.md) · 部署/现场（笔记/归档在本仓）

## Tracking — 正在追踪

> 2026-11-06 起工作区新记录用 `note`（时间线，无 status）；跨根条目按各根状态词映射（Deployment 旧模板 note 记为 `探索中`）。

### 工作区（跨仓）
- [日志与链路治理](tracking/日志与链路治理.md) — 受阻（2026-11-04）
- [会话效率基线与复测（2026-12）](tracking/会话效率基线-2026-12.md) — 进行中（2026-12-05）

### rblogserver

### rbEdgeServer
- [position 已知缺陷（覆写残留 / 同毫秒跳过）](tracking/position已知缺陷.md) — 受阻（2026-10-24）
- [rulego.send ruleserver 慢链取证](tracking/rulego-send-ruleserver-慢链取证.md) — 2026-11-24
- [P0-A：vd 写路径移出设备锁（单 writer + rename）](tracking/P0A-vd写路径单writer.md) — 进行中（2026-12-05）
- [边缘控制回执异常：同设备 ACK 覆盖](tracking/边缘控制回执异常-同设备ACK覆盖.md) — 进行中（2026-12-10）
- [网关下行 QoS 不一致（边缘 QoS1 / 网关日志 QoS0）](tracking/网关下行QoS不一致-2026-12-07.md) — 探索中（2026-12-07）

### rbiotserver
- [TXSQL 字符序冲突：4 对大小写设备名撞 uk_t_device_name](tracking/txsql字符序冲突.md) — 受阻（2026-11-04）
- [Visualdevice 锁对象复制缺陷](tracking/rbiotserver-visualdevice-lock-copy.md) — 2026-11-05

### rbIotDataserver
- [1.5.x 部署准备](tracking/rbIotDataserver-1.5.x-生产部署准备.md) — 进行中（2026-09-10）

### rbruleserver

### rbstorage
> 历史归档在工作区 `archive/tracking/rbstorage/`。

### rb_log_go
> 历史归档在工作区 `archive/tracking/log/`（旧目录名 `log`）。

### Deployment（部署域，笔记/归档在本仓）
- [边缘服务器右侧网口未插线仍显示已连接](/mnt/d/platform/Deployment/.opencode/tracking/2026-12-07-边缘服务器右侧网口未插线仍显示已连接.md) — 进行中
- [整库打包 WSL 慢（2026-12-04）](/mnt/d/platform/Deployment/.opencode/tracking/2026-12-04-整库打包WSL慢改用GitBash.md) — 未开始
- [物联网服务器 1.7.0 通用版发版](/mnt/d/platform/Deployment/.opencode/tracking/物联网服务器1.7.0通用版发版.md) — 进行中（2026-11-27）
- [局域网 IP 占用设备定位](/mnt/d/platform/Deployment/.opencode/tracking/2026-11-25-局域网192.168.0.180占用设备定位.md) — 受阻
- [部署包共性问题记录](/mnt/d/platform/Deployment/.opencode/tracking/部署包共性问题记录.md) — 探索中（2026-11-23）
- [infopublic 进程退出](/mnt/d/platform/Deployment/.opencode/tracking/2026-12-02-infopublic进程退出.md) — 受阻（2026-12-02）
- [边缘 1.7.1 端口占用](/mnt/d/platform/Deployment/.opencode/tracking/2026-12-05-边缘1.7.1-rbruleserver-9527端口占用.md) — 受阻
- [边缘服务器 1.7.1 刷机包（1.6.2 重置）](/mnt/d/platform/Deployment/.opencode/tracking/2026-12-05-边缘1.7.1刷机包.md) — 进行中

### Practice（未迁仓存量）
- [大模型应用开发学习路径](/mnt/d/platform/Practice/.opencode/tracking/llm-learning-path.md) — 探索中（2026-11-09）
- [鼠标点击无响应（2026-12-08）](/mnt/d/platform/Practice/.opencode/tracking/鼠标点击无响应-2026-12-08.md) — 探索中（2026-12-08）

## Assets

- [gw-ack-race](assets/gw-ack-race/README.md) — 网关回执覆盖 Go 模拟

> 归档索引见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)；检索：memory-lint --search <关键词>。
