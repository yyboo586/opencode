---
title: Docker 持久化练手任务
type: task
domain: Docker
tags: [Docker, 数据卷, 持久化, mount, bind mount, 命名卷, VOLUME, openGauss, Redis, 练手]
summary: Docker 持久化 5 个递进练手任务（编号 0-4 连续）：mount 基础 → 三种存储方式 → Redis → openGauss → VOLUME 语义。
---

# Docker 持久化练手任务

<!-- STATUS: 2026-07-09 | 5 个练手任务全部待开始 | 编号规则：Task 0-4 连续，子任务 n.m -->

> 用 docker CLI + shell 脚本 + Compose 文件，逐一跑通 Docker 持久化三大类型 + 生产实战 + 底层语义。
> **环境**：WSL2 + Docker Desktop + `sudo` 权限。

---

## 任务路线图

| 阶段 | # | 主题 | 匿名卷 | 命名卷 | bind mount | Compose | 理论深度 | 状态 |
|------|---|------|:---:|:---:|:---:|:---:|:---:|------|
| 0 前置 | 0 | mount 基础 | ✗ | ✗ | **✓** | ✗ | 中 | 待开始 |
| 1 卷实战 | 1 | 三种存储方式 | **✓** | **✓** | **✓** | ✗ | 低 | 待开始 |
| | 2 | Redis 持久化 | ✗ | **✓** | ✗ | ✗ | 低 | 待开始 |
| | 3 | openGauss DB 持久化 | ✗ | **✓** | **✓** | **✓** | 高 | 待开始 |
| 2 理论 | 4 | VOLUME 语义 + 分层冲突 | **✓** | ✗ | **✓** | ✗ | 深 | 待开始 |

---

## Task 0: mount 基础

**场景**：Docker 数据卷本质是 Linux mount。补"mount 直觉"——理解 tmpfs、shadowing、bind mount 三个概念后，再做 Docker 卷练习。

**参考**：[学习-数据卷前置-mount与分层.md](../../24-Docker/docs/学习-数据卷前置-mount与分层.md) §二 30 分钟动手实验。

**目录与代码**：`lab/00-mount/`（shell 脚本 + 手工实验记录）。**不预先创建，由你手写**。

### 任务 0.1 — tmpfs mount

- 目标：亲手挂载 tmpfs 到一个空目录，创建文件，umount 后验证文件消失
- 操作顺序：`mkdir -p /tmp/voltest` → `sudo mount -t tmpfs none /tmp/voltest` → `touch /tmp/voltest/hello` → `ls /tmp/voltest` → `sudo umount /tmp/voltest` → `ls /tmp/voltest`（hello 消失）
- 验证：umount 后 hello 不存在；再次 mount 后也不预期恢复

### 任务 0.2 — shadowing 实验

- 目标：理解 mount 的"遮罩"语义——mount 到已有数据的目录 = 旧数据被隐含。
- 操作顺序：`mkdir -p /tmp/voltest && touch /tmp/voltest/original` → `sudo mount -t tmpfs none /tmp/voltest` → `ls /tmp/voltest`（original 消失）→ `touch /tmp/voltest/newfile` → `sudo umount /tmp/voltest` → `ls /tmp/voltest`（original 恢复，newfile 消失）
- 验证：original 从未被物理删除；umount 后原内容恢复

### 任务 0.3 — 对应 Docker 卷操作

- 目标：把 `docker run -v $(pwd):/data` 分解成 Linux mount 步骤，建立"宿主编排 → 容器内可见"的直觉
- 操作顺序：读 [`数据卷与持久化.md` §5.1 因果链](../../24-Docker/docs/数据卷与持久化.md)，然后执行 `docker run -v $(pwd):/data alpine ls /data`——跑后自检
- 验证：回答"docker run 在后台使 mount 的路径生效的每步"

---

## Task 1: 三种存储方式对比

**场景**：匿名卷、命名卷、bind mount 三种方式各创一个，docker volume inspect / docker rm 删容器验证持久化差异。

**参考**：[数据卷与持久化.md §1 全景图](../../24-Docker/docs/数据卷与持久化.md)

**目录与代码**：`lab/01-volumes/`（docker CLI 命令 + 对比笔记）。**不预先创建**。

### 任务 1.1 — 匿名卷

- 目标：docker run 时用 `-v /data`（只指定容器路径），Docker 自动创建匿名卷
- 操作顺序：`docker run -v /data --name test-anon alpine touch /data/hello` → `docker volume ls`（找 64 位 hash）→ `docker volume inspect <hash>` → `docker rm test-anon` → `docker volume ls`（卷不随容器删）
- 验证：删容器后匿名卷仍在；`docker volume prune` 删除无引用卷

### 任务 1.2 — 命名卷

- 目标：预定义命名卷，显式挂载，删容器后重建复用
- 操作顺序：`docker volume create mynamed` → `docker run -v mynamed:/data --name named1 alpine touch /data/named` → `docker rm named1` → `docker run -v mynamed:/data --name named2 alpine ls /data`（named 还在）
- 验证：命名卷可被多容器复用；删卷才丢数据（`docker volume rm mynamed`）

### 任务 1.3 — bind mount

- 目标：直接挂载宿主路径，容器内文件变化与宿主编排实时同步
- 操作顺序：`mkdir /tmp/hostdir && touch /tmp/hostdir/bindfile` → `docker run -v /tmp/hostdir:/data:ro alpine ls /data` → 改 `rw` → `docker run -v /tmp/hostdir:/data alpine touch /data/new` → `ls /tmp/hostdir/new`（容器内文件由宿主编排可见）
- 验证：docker rm 后宿主路径内容不变；无匿名卷生成

---

## Task 2: Redis 持久化

**场景**：Redis 容器 + 命名卷存 RDB/AOF。删容器 → 重建 → 数据还在。

**参考**：[数据卷与持久化.md §1-3](../../24-Docker/docs/数据卷与持久化.md)；Redis 容器可通过 `redis:alpine` 镜像直起。

**目录与代码**：`lab/02-redis/`（docker CLI + shell 脚本 + 本 Redis 容器的持久化验证）。**不预先创建**。

### 任务 2.1 — 命名卷挂载 Redis /data

- 目标：启 Redis 容器，用命名卷挂载 `/data`，SET 一条 key
- 操作顺序：`docker volume create redis-data` → `docker run -d -v redis-data:/data --name myredis redis:alpine redis-server --save 60 1` → `docker exec myredis redis-cli SET foo bar` → `docker exec myredis redis-cli GET foo`（bar）
- 验证：命名卷比 bind mount 简洁——不依赖宿主路径

### 任务 2.2 — 删容器 + 重建 + 验证持久化

- 目标：验证"命名卷不随容器删"的持久化语义
- 操作顺序：`docker stop myredis && docker rm myredis` → `docker run -d -v redis-data:/data --name myredis2 redis:alpine redis-server --save 60 1` → `docker exec myredis2 redis-cli GET foo`（应输出 bar）
- 验证：删容器 ≠ 丢数据（命名卷是数据源）

### 任务 2.3 — 卷迁移（预备备份/恢复）

- 目标：手动备份命名卷数据到指定宿主目录
- 操作顺序：`docker run --rm -v redis-data:/src -v /tmp/backup:/dst alpine cp -a /src/. /dst/` → `ls /tmp/backup`（dump.rdb 在）
- 验证：卷数据可移到任意路径——生产备份的底层机制

---

## Task 3: openGauss DB 持久化

**场景**：openGauss 容器 + Compose + 命名卷 + bind mount + PGDATA 验证。

**参考**：[数据卷与持久化.md §4-5](../../24-Docker/docs/数据卷与持久化.md) + [compose-guide.md §Volumes](../../24-Docker/docs/compose-guide.md)

**前提**：了解 openGauss `run-local` 容器化部署。Compose 文件先显式声明卷 + 绑定 PGDATA。

**目录与代码**：`lab/03-opengauss/`（docker-compose.yml + shell 脚本 + 数据验证 SQL）。**不预先创建**。

### 任务 3.1 — Compose 命名卷 + PGDATA 路径对齐

- 目标：Compose 文件声明命名卷 + PGDATA 路径对齐到 bind mount 的目标路径
- 关键点：openGauss 镜像 VOLUME 声明 ≠ 真实 PGDATA；显式绑定才能保证 Compose down 后数据持久
- 操作顺序：分析 [数据卷与持久化.md §3-5](../../24-Docker/docs/数据卷与持久化.md) 中的 opengauss PATH 不一致问题 → 自己设计 Compose + 命名卷方案

### 任务 3.2 — 建库建表 + INSERT + compose down/up 验证

- 目标：启 openGauss → 建库建表 → `compose down` → `compose up` → 验证数据还在
- 操作顺序：compose up → psql CREATE TABLE + INSERT → compose down → compose up → psql SELECT（应返回原数据）
- 验证：compose down 不删命名卷（除非加 `--volumes` 标志）

### 任务 3.3 — `compose down --volumes` 删除规则

- 目标：对比主机路径映射和 Docker 管理卷对 `--volumes` 的不同反应
- 操作顺序：命名卷 + bind mount 混合声明 → compose down vs compose down --volumes 对比
- 验证：主机路径映射（bind mount）不受 `--volumes` 影响；命名卷和匿名卷被 `--volumes` 删除

---

## Task 4: VOLUME 语义 + 分层冲突

**场景**：Dockerfile VOLUME 指令与运行时 -v 的深层交互。理解"镜像构建 vs 运行时"的数据覆盖逻辑。

**参考**：[数据卷与持久化.md §3-5](../../24-Docker/docs/数据卷与持久化.md)，尤其是 §3.1 绕过 overlay2 / §4 同路径覆盖 / §5.1 shadowing。

**目录与代码**：`lab/04-v语义/`（Dockerfile + 验证脚本 + 对比记录）。**不预先创建**。

### 任务 4.1 — VOLUME 指令 + 匿名卷自动生成

- 目标：写一个 Dockerfile（FROM alpine + VOLUME /data + RUN 写入），构建镜像后 docker run 不指定 -v 验证匿名卷
- 操作顺序：Dockerfile 写入内容 → 构建 → `docker run <image>` → `docker volume ls`（找自动生成的匿名卷 hash）→ `docker volume inspect <hash>` → 验证内容
- 验证：VOLUME /data 声明的路径自动挂载为匿名卷

### 任务 4.2 — 运行时 -v 覆盖 VOLUME

- 目标：验证 `docker run -v /tmp/hostreal:/data <image>` 完全覆盖镜像的 VOLUME /data 内容
- 操作顺序：build 一个含 VOLUME /data + RUN 写入的镜像 → `docker run -v /tmp/hostreal:/data <image>` → 查看 /data 内容
- 验证：来自绑定 mount 的内容替代了镜像 VOLUME 内容（绑定优先）

### 任务 4.3 — VOLUME 后 RUN 覆盖率

- 目标：Dockerfile 中 RUN 写入 /data 后声明 VOLUME /data → 验证 overlay2 层被"跳过"
- 操作顺序：Dockerfile（RUN 写入 → VOLUME /data → 不能有 RUN 再写）读到关键链路：RUN 写入 → 写入 overlay2 层；VOLUME 声明跳过 overlay2 → 匿名卷为空
- 验证：理解"为什么 prod Dockerfile 的 VOLUME 写在文件末尾"

---

## 完成标志

- 5 个 Task 的验证步骤全部通过
- 能解释：删容器 vs 删卷 vs 删 compose 三者的持久化行为差异
- 能解释：bind mount / 命名卷 / 匿名卷 各自的适用场景（开发 / 数据库 / 临时数据）
