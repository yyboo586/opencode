---
title: TiDB docs 目录索引
type: doc-index
tags: [索引, TiDB, 快速入门, 部署, 分区, 排障]
summary: TiDB 文档目录索引：4 篇文档覆盖快速入门/部署/分区/排障 + 学习路径。
---

# TiDB docs 目录索引

> TiDB 是 MySQL 协议兼容的分布式数据库。

---

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [01-快速入门.md](01-快速入门.md) | doc | TiDB | TiDB, 快速入门, 分布式数据库, MySQL 兼容, 架构 | TiDB 快速入门：定位、架构图、MySQL 兼容性、常用命令与连接方式。 |
| [02-部署指南.md](02-部署指南.md) | doc | TiDB | TiDB, 部署, Docker Compose, 集群部署, 单机部署 | TiDB 集群 Docker Compose 部署指南：单机快速部署 + 完整集群部署。 |
| [03-分区详解.md](03-分区详解.md) | doc | TiDB | TiDB, 分区, Range, List, Hash, 分区表, TiFlash | TiDB 分区详解：分区 vs 分表、Range/List/Hash 分区、唯一约束与分区键、TiFlash 列存。 |
| [tidb-deploy-troubleshooting.md](tidb-deploy-troubleshooting.md) | doc | TiDB | TiDB, Docker, 集群部署, 排障, TiKV, TiFlash | TiDB Docker 集群部署常见问题排障：TiKV/TiFlash 启动、cluster ID mismatch。 |
| [踩坑记录.md](踩坑记录.md) | pitfall-record | TiDB | TiKV, TiFlash, bind-address, 容器化, gRPC, 端口 | TiDB 集群容器化部署实战踩坑：TiKV addr/status-addr 默认绑定 127.0.0.1、TiFlash 初始化失败等。 |

---

## 文档目录

| 编号 | 文档 | 内容 | 阶段 |
|------|------|------|------|
| [01](01-快速入门.md) | 快速入门 | TiDB定位、架构图、MySQL兼容性、常用命令 | 入门 |
| [02](02-部署指南.md) | 部署指南 | Docker Compose部署、资源配置、启停流程 | 基础 |
| [03](03-分区详解.md) | 分区详解 | 分区类型、日期分区实战、唯一约束与分区键、TiFlash列存 | 进阶 |
| [04](tidb-deploy-troubleshooting.md) | 排障记录 | TiKV/TiFlash常见问题、cluster ID mismatch | 排错 |
| [05](踩坑记录.md) | 踩坑记录 | TiKV/TiFlash 容器化部署实战踩坑 | 排错 |

## 学习路径

```
01-快速入门 → 02-部署指南 → 03-分区详解 → 04-排障记录
    入门         基础          进阶          排错
```

## 快速连接

```bash
mysql -h 127.0.0.1 -P 4000 -u root
```
