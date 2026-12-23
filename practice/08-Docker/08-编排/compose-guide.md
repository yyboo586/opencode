---
title: Docker Compose 配置说明
type: doc
domain: Docker
tags: [Docker Compose, 配置, 多容器, YAML, 服务编排]
summary: Docker Compose 配置说明：核心思维、YAML 语法、服务编排、网络与卷。
---

# Docker Compose 配置说明

## 核心思维

- **容器 = 临时进程**，删了就没了
- **数据卷 = 持久存储**，删容器数据还在
- **网络 = 虚拟局域网**，同网容器可以互相通信

## 字段速览

| 字段 | 通俗解释 |
|------|---------|
| `services` | 要启动的容器列表 |
| `image` | 用哪个镜像，格式 `作者/名字:版本` |
| `container_name` | 给容器起名字，方便操作 |
| `ports` | 端口映射 `"宿主机:容器"` |
| `environment` | 设置环境变量，容器里的程序会读 |
| `volumes`（services下） | 挂载数据卷，实现持久化 |
| `shm_size` | 共享内存大小，部分数据库（如 openGauss）默认 64MB 不够 |
| `privileged` | 特权模式，部分容器需要访问内核参数 |
| `networks`（services下） | 把容器加入哪个网络 |

## Volumes（数据卷）

### 三种挂载方式

| 类型 | 写法 | 特点 |
|------|------|------|
| 命名卷（推荐数据库用） | `ogdata:/容器/路径` | Docker 管位置，性能好 |
| 匿名卷 | `/容器/路径`（不写冒号左边） | Docker 随机命名 |
| 绑定挂载 | `./data:/容器/路径` | 自己管位置，方便改配置 |

数据库数据推荐用命名卷，Docker 在写入性能、权限管理方面做了优化。

### 命名卷的实际路径

Docker Compose 自动给卷名加项目前缀（yml 文件所在目录名）：

```yaml
volumes:
  ogdata:
    driver: local
```

卷名变为 `{目录名}_ogdata`，实际宿主机路径为：

```
/var/lib/docker/volumes/{目录名}_ogdata/_data
```

三种定义方式对比：

| yml 写法 | 卷名规则 | 宿主机路径 |
|----------|---------|-----------|
| `ogdata:/path`（默认） | `{目录名}_ogdata` | `/var/lib/docker/volumes/{目录名}_ogdata/_data` |
| 指定 `name: ogdata` | `ogdata`（无前缀） | `/var/lib/docker/volumes/ogdata/_data` |
| `./data:/path`（绑定挂载） | 无卷名 | yml 同级的 `data/` 目录 |

```bash
# 查看实际卷名
docker volume ls | grep ogdata

# 查看宿主机物理路径
docker volume inspect 01-quickstart_ogdata | grep Mountpoint
```

### down 与卷删除行为

`docker compose down` 默认不删除任何卷。加 `--volumes` 参数时，主机路径映射和命名卷的行为不同：

| 命令 | 主机路径映射（`./data:/...`） | 命名卷（`nacos-data:/...`） |
|------|------|------|
| `docker compose down` | 不删 | 不删 |
| `docker compose down --volumes` | **不删**（主机目录不受 Docker 管理） | **删**（Docker 管理的卷被清除） |

**原因**：主机路径映射只是挂载了本地目录，Docker 没有所有权，不会动。命名卷是 Docker 创建和管理的，`--volumes` 会把它清掉。

## Networks（网络）

### 作用

让容器之间能互相发现并通信。同一网络里的容器可以用**容器名**互相访问，不用记 IP。不同网络的容器互相隔离。

不写 networks 也会自动有一个默认网络（`项目名_default`），自定义的好处是名字可控、多个 compose 文件可共享。

### 网络模式对比

| 模式 | 写法 | 效果 |
|------|------|------|
| **bridge**（默认） | `driver: bridge` | 容器独立 IP，和宿主机隔离，需 ports 映射 |
| **host** | `network_mode: host` | 容器用宿主机网卡，无隔离，性能最好（仅 Linux 有效） |
| **none** | `network_mode: none` | 容器没网，最高安全隔离 |
| **overlay** | `driver: overlay` | 跨多台主机的容器互联（Swarm 集群） |
| **macvlan** | `driver: macvlan` | 给容器分配独立 MAC，像一台物理机 |

### bridge vs host 区别

**bridge**：每个容器有自己的 IP → 通过端口映射暴露 → 安全隔离
**host**：容器直接用宿主机 IP 和端口 → 不需要 port 映射 → 性能好但隔离差

```yaml
# host 模式示例
services:
  opengauss:
    network_mode: host    # 不需要 ports 映射
```

### 跨网络连接

业务容器和数据库不在同一网络也能连：

| 方式 | 条件 | 说明 |
|------|------|------|
| 宿主机端口映射 | 数据库有 `ports` 映射 | 业务连 `localhost:5432`，简单可靠 |
| 容器名直连 | 必须在同一 Docker 网络 | 代码里写 `opengauss:5432` |
