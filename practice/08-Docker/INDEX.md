---
title: 08-Docker 文档目录索引
type: doc-index
tags: [索引, Docker, Compose, 多阶段构建, 速查, 网络配置, 数据卷, 持久化, uid, bind mount, 权限, 日志轮转, logrotate, data-root, 磁盘空间, hubproxy, 502]
summary: >
  08-Docker 文档目录索引：领域覆盖图（01-11 学习序，状态看板）+ 文档摘要表 + 使用场景。
  文档按领域归目录；跨领域快落区为踩坑记录；组织规则见 文档组织规范.md。
---

# 08-Docker 文档目录索引

> 按领域找文档 / 按场景找文档。领域内涵与学习路径见 [README.md](README.md)；写作与归位规则见 [文档组织规范.md](文档组织规范.md)。

---

## 领域覆盖

> 状态：⚪ 未接触 / 🟡 碰过坑（条目级）/ 🟢 已点亮（有主题文档）/ 🔵 成体系（+实测矩阵）。
> 被动记录器：只随文档落库更新，不排学习计划。

| 领域 | 状态 | 支撑文档 |
|---|---|---|
| 01-基础与运行 | 🟡 | [速查手册.md](01-基础与运行/速查手册.md) |
| 02-镜像与构建 | 🟢 | [multi-stage-build.md](02-镜像与构建/multi-stage-build.md) |
| 03-网络 | 🟢 | [网络配置.md](03-网络/网络配置.md)、[踩坑记录.md](踩坑记录.md)（端口映射/127.0.0.1 条目） |
| 04-存储与数据 | 🟢 | [数据卷与持久化.md](04-存储与数据/数据卷与持久化.md)、[学习-数据卷前置-mount与分层.md](04-存储与数据/学习-数据卷前置-mount与分层.md)、[学习-Docker持久化.md](04-存储与数据/学习-Docker持久化.md)、[lab/task.md](04-存储与数据/lab/task.md) |
| 05-日志 | 🟢 | [容器日志daemonjson与logrotate职责辨析.md](05-日志/容器日志daemonjson与logrotate职责辨析.md) |
| 06-引擎与磁盘 | 🟢 | [docker-data-root与磁盘空间.md](06-引擎与磁盘/docker-data-root与磁盘空间.md) |
| 07-安全与权限 | 🟢 | [docker-container-uid-bind-mount.md](07-安全与权限/docker-container-uid-bind-mount.md) |
| 08-编排 | 🟡 | [compose-guide.md](08-编排/compose-guide.md) |
| 09-镜像仓库与分发 | 🟡 | [踩坑记录.md](踩坑记录.md) 内条目（镜像源/hubproxy 502），未独立成篇 |
| 10-资源与可观测 | ⚪ | — |
| 11-底层原理 | ⚪ | 半个：[学习-数据卷前置-mount与分层.md](04-存储与数据/学习-数据卷前置-mount与分层.md)（mount/overlay 直觉） |

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [速查手册.md](01-基础与运行/速查手册.md) | doc | 01-基础与运行 | Docker, 速查, 命令, 环境搭建, 配置, CMD, shell, exec, 信号传递 | Docker 常用命令、环境搭建、配置速查：容器/镜像/信号传递。网络配置和数据卷持久化见独立文档。 |
| [multi-stage-build.md](02-镜像与构建/multi-stage-build.md) | doc | 02-镜像与构建 | Docker, 多阶段构建, Dockerfile, 镜像体积, 构建优化 | Docker 多阶段构建：原理、Dockerfile 写法与镜像体积优化实战。 |
| [网络配置.md](03-网络/网络配置.md) | doc | 03-网络 | Docker, 网络, bridge, host, IPAM, DNS, 端口映射, veth, netns, iptables, DNAT, 127.0.0.1, 容器通信, 网络模型 | Docker 网络配置完整指南：bridge vs host 模型对比、127.0.0.1 互通真相、IPAM 自动分配、固定 IP、网络选型建议。 |
| [数据卷与持久化.md](04-存储与数据/数据卷与持久化.md) | doc | 04-存储与数据 | Docker, VOLUME, 数据卷, 持久化, bind mount, 命名卷, 匿名卷, overlay, PGDATA, opengauss, compose, 卷声明 | Docker 数据卷与持久化完整指南：VOLUME 指令语义、运行时 -v 交互、三种存储方式对比、compose 卷声明、内核路径前缀路由、WORKDIR vs VOLUME、opengauss VOLUME 路径≠PGDATA 实战踩坑。 |
| [学习-数据卷前置-mount与分层.md](04-存储与数据/学习-数据卷前置-mount与分层.md) | task | 04-存储与数据 | Docker, 学习计划, mount, shadowing, tmpfs, overlay2, 镜像分层, VOLUME, 前置知识 | 读《数据卷与持久化》§3-§5 卡住时的前置补强：30 分钟动手体验 Linux mount + shadowing，建立"路径前缀路由"和"VOLUME 后 RUN 被遮盖"的内核直觉。 |
| [学习-Docker持久化.md](04-存储与数据/学习-Docker持久化.md) | guide | 04-存储与数据 | Docker, 数据卷, 持久化, 学习路线, mount, VOLUME | Docker 持久化学习路线：mount 基础 → 三种存储方式 → Redis/openGauss 持久化实战 → VOLUME 底层语义。 |
| [lab/task.md](04-存储与数据/lab/task.md) | task | 04-存储与数据 | Docker, 数据卷, 持久化, 练手任务, mount, VOLUME | Docker 持久化 5 个练手任务（编号 0-4）：mount 基础、三种存储方式、Redis/openGauss 持久化、VOLUME 语义。 |
| [容器日志daemonjson与logrotate职责辨析.md](05-日志/容器日志daemonjson与logrotate职责辨析.md) | doc | 05-日志 | Docker, 日志, json-file, daemon.json, logrotate, 日志轮转, stdout, copytruncate, 双通道 | 容器日志两通道辨析：daemon.json log-opts 管引擎侧 stdout json 落盘（体积事件驱动、即时封顶），logrotate 管任意文件（时间驱动、节奏+留存、体积默认不参与）；三形态部署矩阵（root 双通道 / 无 root 单通道）与现场核查命令。 |
| [docker-data-root与磁盘空间.md](06-引擎与磁盘/docker-data-root与磁盘空间.md) | doc | 06-引擎与磁盘 | Docker, data-root, 磁盘空间, /var, daemon.json, docker load, 镜像迁移 | Docker data-root 机制与磁盘空间：默认路径与统一容纳物、业务安装目录≠data-root 两套空间、改 data-root 后旧镜像不自动迁移（docker images 为空假象）、核查与迁移操作口径。 |
| [docker-container-uid-bind-mount.md](07-安全与权限/docker-container-uid-bind-mount.md) | doc | 07-安全与权限 | Docker, uid, bind mount, 属主, root, --user, 权限, 拆除 | 容器默认 root + bind mount uid 直通：运行期产物普通账户删不掉的机制（父目录写权限/时点问题）、`--user` 两分区语义（挂载路径可写 / 镜像层 EACCES）、"安装=部署用户、拆除=root" 口径与判据。 |
| [compose-guide.md](08-编排/compose-guide.md) | doc | 08-编排 | Docker Compose, 配置, 多容器, YAML, 服务编排, 卷, down, --volumes | Docker Compose 配置说明：核心思维、YAML 语法、服务编排、网络、卷及 down 删除规则。 |
| [踩坑记录.md](踩坑记录.md) | pitfall-record | 跨领域 | DockerHub, 镜像源, 非root用户, 权限, 网络代理, 端口映射, bind, 127.0.0.1, 0.0.0.0, wslconfig, wsl.conf, 版本兼容, FlClash, TUN, fake-ip, hubproxy, Docker Desktop, 502, registry-mirrors | ⚠️ Docker/WSL 实战踩坑：镜像源、权限、网络、端口映射，.wslconfig / wsl.conf 版本兼容性陷阱，FlClash TUN 虚拟网卡与 WSL2 网络冲突，以及 Docker Desktop hubproxy 502 导致 pull 超时。跨领域快落区：主题成熟后蒸馏进领域目录。 |

> WSL 磁盘运维（空间清理 / vhdx 稀疏化与 compact / 发行版迁移与删除）已于 2026-10-11 迁出，2026-11-24 补稀疏 vhdx 与旧发行版清理：[../wiki/memory/tracking/wsl-c-drive-cleanup.md](../wiki/memory/tracking/wsl-c-drive-cleanup.md)（原 wsl.md / wsl-运维.md / WSL2卡死排查.md 删除，git 历史可查）。

---

## 使用场景

| 场景 | 用什么 |
|------|--------|
| 查命令/搭建环境 | [速查手册.md](01-基础与运行/速查手册.md) |
| 网络模型/IPAM/容器互通/127.0.0.1 | [网络配置.md](03-网络/网络配置.md) |
| 数据卷/持久化/VOLUME 语义/挂载方式对比 | [数据卷与持久化.md](04-存储与数据/数据卷与持久化.md) |
| 容器产物属主异常 / 普通用户删不掉 / --user 适配 / 拆除清不掉 | [docker-container-uid-bind-mount.md](07-安全与权限/docker-container-uid-bind-mount.md) |
| 容器日志轮转 / daemon.json 与 logrotate 分工 / 日志无上限裸奔风险 | [容器日志daemonjson与logrotate职责辨析.md](05-日志/容器日志daemonjson与logrotate职责辨析.md) |
| docker 磁盘空间不足 / no space left on device / data-root 迁移 | [docker-data-root与磁盘空间.md](06-引擎与磁盘/docker-data-root与磁盘空间.md) |
| 多容器编排 | [compose-guide.md](08-编排/compose-guide.md) |
| 缩小镜像体积 | [multi-stage-build.md](02-镜像与构建/multi-stage-build.md) |
| 释放磁盘 / WSL 运维 / vhdx 自动收缩 | [../wiki/memory/tracking/wsl-c-drive-cleanup.md](../wiki/memory/tracking/wsl-c-drive-cleanup.md) |
| 开发中踩坑复盘 | [踩坑记录.md](踩坑记录.md) |
| 读《数据卷与持久化》§3-§5 卡住 / 补 mount 前置 | [学习-数据卷前置-mount与分层.md](04-存储与数据/学习-数据卷前置-mount与分层.md) |
| Docker 持久化系统学习 / 练手 | [学习-Docker持久化.md](04-存储与数据/学习-Docker持久化.md)、[lab/task.md](04-存储与数据/lab/task.md) |
