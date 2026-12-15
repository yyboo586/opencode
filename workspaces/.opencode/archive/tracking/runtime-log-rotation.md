---
title: 应用日志落盘与轮转（三服务）
type: task
topic: runtime-log-rotation
status: 已完成
date: 2026-10-20
updated: 2026-11-04
repo: workspace
related_repos: [rblogserver, rbiotserver, rbIotDataserver]
summary: 三服务 app_log、stdout 与 Nacos SDK 轮转已落地
template: task-v2
---

# 应用日志落盘与轮转（三服务）

> 2026-11-04 从 `三服务日志管理通道与轮转-20261020.md` 拆出已完成部分；剩余审计 t_log 与部署层治理见 `../../tracking/审计日志与部署层日志治理.md`。

## 目标

让 rblogserver / rbiotserver / rbIotDataserver 的运行日志可落盘、可轮转、可从 docker logs 查看；Nacos SDK 日志有上限。

## 验收标准

- rblogserver `app_log` 文件轮转，`compress` 开启。
- rbiotserver / rbIotDataserver `start.sh` 不再把 stdout 丢到 `/dev/null`。
- 三服务应用日志文件 + stdout 双写，lumberjack 轮转。
- 三服务 Nacos SDK 日志落 `./logs`，关闭 stdout，配置 rolling。
- rbiotserver 移除 `negroni.NewLogger()` 访问日志双写。

## 决策台账

| 决策 | 结论 | 依据 |
|---|---|---|
| 运行日志主通道 | stdout 可直接查看，同时保留文件归档 | 三服务 `start.sh` + `app_log` 双写 |
| 文件轮转 | lumberjack，默认 30MB × 10 份 / 14 天 / gzip | `app_log` 默认值与 Nacos 覆盖 |
| Nacos SDK | 落 `./logs`、关闭 stdout、配置 rolling | 三服务 Nacos client 配置 |
| 访问日志 | rbiotserver 移除 negroni 访问日志 | `rbiotserver.go` 启动链 |

## 排查路径

1. 确认 `start.sh` 没有 `> /dev/null`。
2. 确认 `log.Init` / `initAppLogger` 使用 `io.MultiWriter(writer, os.Stdout)`。
3. 确认 Nacos client 使用 `WithLogRollingConfig` + `WithLogStdout(false)`。
4. 查 `./logs/app.log`、`./logs/nacos-sdk.log` 与 `docker logs` 是否都有输出。

## 结果

已落地：

- rblogserver：`cmd/rblogserver/logger.go` 文件轮转，`configs/run.yaml` `compress: true`；Nacos SDK `AppendToStdout: false`。
- rbiotserver：`99be285`（v2.8.4）`config/app_log.go`、`log/log.go`、`config/nacos.go`；`start.sh` 恢复 stdout；移除 `negroni.NewLogger()`；openspec `2026-11-03-platform-conn-schema-and-app-log` 已归档。
- rbIotDataserver：`89af6bd`（v1.5.5）`internal/pkg/log/app_log.go`、`internal/pkg/utils/config.go`；`start.sh` 恢复 stdout；openspec `2026-11-03-platform-conn-and-applog` 已归档。
- 三服务 Nacos SDK 均配置 rolling，关闭 stdout。

## 遗留 / 下一步

- 部署层容器 `log-opts`、装前 `docker logs` dump、装后 `LogConfig` 断言：未落地，见 `../../tracking/审计日志与部署层日志治理.md`。
- `t_log` 审计化、文件 sink 默认开关、core dump、`fireware/` / `devicelog/` 保留策略：见同一篇。

## 来源

- `rblogserver/cmd/rblogserver/logger.go`、`configs/run.yaml`
- `rbiotserver/99be285`、openspec `2026-11-03-platform-conn-schema-and-app-log`
- `rbIotDataserver/89af6bd`、openspec `2026-11-03-platform-conn-and-applog`
- 原任务：`audit-log-deploy-governance`（审计/部署层剩余项）
