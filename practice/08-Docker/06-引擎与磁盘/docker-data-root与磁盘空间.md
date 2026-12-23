---
title: Docker data-root 与磁盘空间
type: doc
domain: Docker
tags: [Docker, data-root, 磁盘空间, /var, daemon.json, docker load, 镜像迁移]
summary: >
  Docker data-root 机制与磁盘空间：默认路径与统一容纳物（镜像层/容器可写层/volume/load 临时解压）、
  业务安装目录 ≠ data-root 两套空间、改 data-root 后旧镜像不自动迁移（docker images 为空是假象）、
  核查与迁移操作口径。
---

# Docker data-root 与磁盘空间

> 来源：Deployment2 中央服务器 1.7.0-成都银行现场（2026-10-19）——`sh/load_all.sh` 解压镜像报 `no space left on device`，出问题的分区是 `/var` 而非业务安装目录。本文蒸馏其机制部分；现场处置与包内收口决策留在原仓排障档（纯文本线索，非链接）。

---

## 一、data-root 是什么，里面装什么

- Docker 默认 `data-root=/var/lib/docker`（Kylin/Debian 系均同）。
- **Docker 侧一切磁盘消耗都落在 data-root 所在分区**：
  - `image/<driver>/imagedb`：镜像元数据
  - `overlay2/`：镜像层数据
  - `containers/`：容器可写层 + stdout json 日志（`*-json.log`）
  - `volumes/`：本地匿名/命名卷
  - `tmp/`：`docker load` 的临时解压中间态

含义：镜像多少、容器多少、卷多大、load 多大的包——全部压在 data-root 所在分区上，与业务装在哪个目录无关。

## 二、两套空间（现场翻车的认知根因）

```
业务安装目录 INSTALL_DIR            ← 手册「安装目录 > 50GB」管的是它
Docker data-root (/var/lib/docker)  ← docker load 打满的是它
```

- 两者是**独立路径、常常独立分区**；确认安装目录空间充足 ≠ data-root 有空间。
- 部署手册只写"安装目录 >50GB"时，`/var` 是盲区。
- 核查实际 data-root：`docker info -f '{{.DockerRootDir}}'`

## 三、改 data-root 的语义与坑

操作：改 `/etc/docker/daemon.json` 的 `data-root` 指向大分区 → `systemctl restart docker`。三个必知：

1. **只对"之后"生效**：新 `docker load` / 新建容器才落新目录；旧 `/var/lib/docker` 里的镜像、容器**不会自动迁移**。
2. **`docker images` 看起来为空是假象**：引擎指向了新空目录，旧镜像还在旧目录里躺着——不是丢了。确认新目录可用后，旧目录可整体清理。
3. restart docker 会中断运行中的容器，存量环境操作前知会现场。

## 四、核查与迁移操作口径

```bash
# 1. 确认现状
docker info -f '{{.DockerRootDir}}'    # 实际 data-root
df -h /var                             # 所在分区余量

# 2. 空间不足两条路（择一）
#    a. /etc/docker/daemon.json 的 data-root 指向大分区 → systemctl restart docker
#    b. 扩 /var（现场特定动作，不可复用到其他环境）

# 3. 迁移后
docker load < 镜像包                    # 重新导入（旧镜像不跟随）
docker images                          # 确认新目录就位

# 4. 确认可用后清理旧 /var/lib/docker
```

---

> 关联：[容器日志daemonjson与logrotate职责辨析.md](../05-日志/容器日志daemonjson与logrotate职责辨析.md)（daemon.json 另一职责 log-opts 的通道辨析）、[数据卷与持久化.md](../04-存储与数据/数据卷与持久化.md)（volumes 与 bind mount 的路径语义）。
