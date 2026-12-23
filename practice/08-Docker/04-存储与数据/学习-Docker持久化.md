---
title: Docker 持久化学习指南
type: guide
domain: Docker
date: 2026-07-09
tags: [Docker, 数据卷, 持久化, 学习路线, mount]
summary: Docker 持久化学习路线图 + 文档对照表 + 环境准备。
---

# Docker 持久化学习指南

> 本指南 + 5 个练手任务，带你走完"mount 基础 → 三种存储方式 → Redis 实战 → openGauss 实战 → VOLUME 底层语义"。

---

## 学习路线

| 步骤 | 做什么 | 参考文档 |
|------|--------|----------|
| 1 | **Task 0 mount 基础**：亲手做 tmpfs mount + shadowing | [学习-数据卷前置-mount与分层.md](学习-数据卷前置-mount与分层.md) §二 |
| 2 | **Task 1 三种存储方式**：匿名卷 / 命名卷 / bind mount CLI 操作 + 对比 | [数据卷与持久化.md](数据卷与持久化.md) §1 |
| 3 | **Task 2 Redis 持久化**：用命名卷为 Redis 挂载 /data，删容器重建验证持久化语义 | [数据卷与持久化.md](数据卷与持久化.md) §2-3 |
| 4 | **Task 3 openGauss DB 持久化**：Compose + 命名卷 + PGDATA 挂载 + down 后重建验证 | [数据卷与持久化.md](数据卷与持久化.md) §4-5 + [compose-guide.md](../08-编排/compose-guide.md) §Volumes |
| 5 | **Task 4 VOLUME 语义**：Dockerfile VOLUME 指令与运行时 -v 的交互 + overlay2 分层冲突 | [数据卷与持久化.md](数据卷与持久化.md) §3-5 |

---

## 环境准备

- WSL2（真 Linux 内核，能执行 `mount -t tmpfs`）
- Docker Desktop 已安装 + dockerd 运行中
- `sudo` 权限（Task 0 用到 `sudo mount`）

---

## 练手代码

所有练手代码在 `lab/` 下，按 Task 编号组织：

```
lab/
  00-mount/          ← Task 0：shell 脚本 + 手工实验记录
  01-volumes/        ← Task 1：docker CLI 命令 + 对比笔记
  02-redis/          ← Task 2：Redis 持久化 demo
  03-opengauss/      ← Task 3：openGauss Compose + 持久化验证
  04-v语义/          ← Task 4：Dockerfile + 验证步骤
```

**代码骨架不预先创建，由你手写**——保留"边写边理解持久化机制"的学习价值。
