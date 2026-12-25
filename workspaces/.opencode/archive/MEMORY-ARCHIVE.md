# Memory Archive

> 集中归档索引（除 Deployment / Practice 外，各仓 archive/tracking 已迁入工作区）。
> 只追加、不删除；文档本体在 `archive/tracking/<repo>/`。

## rblogserver
- [查询接口优化设计草案（trace-service）](tracking/rblogserver/trace-query-api.md) — 已被取代（2026-11-04）
- [查询超时错误分类 → 504 QUERY_TIMEOUT](tracking/rblogserver/error-mapping-timeout.md) — 已完成（2026-11-04）
- [c_log 旧形态迁移审核记录（审核员 A）](tracking/rblogserver/clog-migrate-audit-a.md) — 已完成（2026-10-12）
- [c_log 旧形态迁移（单列 PK → 复合 PK + 日分区）](tracking/rblogserver/clog旧形态迁移.md) — 已完成（2026-10-12）
- [rb_trace 链路追踪巡检 SQL 手册（v1.2.1 基线）](tracking/rblogserver/rb_trace巡检SQL手册-v1.2.1基线.md) — 已归档（2026-12-16）

## rbEdgeServer
- [四仓 DDL 声明风格统一（rbEdgeServer 侧）](tracking/rbEdgeServer/design-ddl-schema风格统一.md) — 已完成（2026-10-11）
- [platform-conn 迁移批（2026-11-03）](tracking/rbEdgeServer/platform-conn-migration-20261103.md) — 已完成（2026-11-03）
- [边缘控制命令回执超时（2026-12）](tracking/rbEdgeServer/边缘控制命令回执超时-2026-12.md) — 已被取代（2026-12-07）
- [边缘控制规则链测试自触发（12/03）](tracking/rbEdgeServer/边缘控制规则链测试自触发-12-03.md) — 已完成（2026-12-10）
- [rbEdgeServer 0.77 观察与 pending 分析](tracking/rbEdgeServer/rbEdgeServer_0.77观察与pending分析.md) — 已归档（2026-12-24）

## rbstorage
- [span 日志写入优化专题：两次写入 → upsert](tracking/rbstorage/upsert-专题.md) — 已放弃（2026-08-11）
- [upsert 契约差异与方案 A（updateColumns）](tracking/rbstorage/upsert-契约与方案A.md) — 已放弃（2026-08-18）
- [rbstorage v1.0 剩余 API（New 注入缝）](tracking/rbstorage/v1.0-剩余API.md) — 已放弃（2026-11-09）


## rbIotDataserver
- [审核遗留项收口](tracking/rbIotDataserver/review-remediation.md) — 已完成（2026-11-04）

## rbiotserver
- [测试门禁扩充](tracking/rbiotserver/fix-gate-include-repo-tests.md) — 已完成（2026-11-04）
- [Version 统一 main（rbiotserver）](tracking/rbiotserver/design-version统一到main.md) — 已完成（2026-11-04）
- [登录会话生命周期审查](tracking/rbiotserver/登录会话生命周期审查.md) — 已完成（2026-11-04）
- [docker 镜像构建 arm64 基座陷阱](tracking/rbiotserver/docker镜像构建arm64基座陷阱.md) — 已完成（2026-11-04）

## rb-mqtt-server-page
- [侧栏顶部 logo 隐藏](tracking/rb-mqtt-server-page/2026-09-28-sider-logo-hide.md) — 已完成（2026-11-04）
- [右上角转圈排查 → 会话/分区修复](tracking/rb-mqtt-server-page/navbar-spin.md) — 已完成（2026-11-04）

## rbruleserver
- [链路追踪实施与验证档案](tracking/rbruleserver/链路追踪实施验证.md) — 已完成（2026-11-04）
- [logevent 上报](tracking/rbruleserver/logevent上报.md) — 已完成（2026-11-04）

## log
- [cache 管线重构方案（v1）](tracking/log/cache-pipeline-redesign.md) — 已被取代（2026-11-04）
- [rblog 日志上行管线 v2](tracking/log/log-uplink-v2-文件队列.md) — 已被取代（2026-11-04）

## 工作区
- [链路追踪可读性与业务验证](tracking/链路追踪可读性与业务验证.md) — 已被取代（2026-11-04）
- [应用日志落盘与轮转（三服务）](tracking/runtime-log-rotation.md) — 已完成（2026-11-04）
- [中央两仓本地启动阻塞](tracking/中央仓本地启动阻塞.md) — 已完成（2026-11-04）
- [记忆机制 v2 重构（状态机 + 归档 + 硬约束）](tracking/记忆机制v2重构.md) — 已完成（2026-11-04）
- [服务侧 Schema 自管与启动链统一](tracking/服务侧Schema自管与启动链统一.md) — 已完成（2026-11-04）
- [edge 消息链路压测](tracking/edge消息链路压测.md) — 已完成（2026-11-04）
- [rbruleserver 链路追踪原理问答](tracking/rbruleserver/链路追踪原理问答.md) — 已归档（2026-12-25）
