---
title: TiDB Docker 集群部署排障
type: doc
domain: TiDB
tags: [TiDB, Docker, 集群部署, 排障, TiKV, TiFlash]
summary: TiDB Docker 集群部署常见问题排障：TiKV/TiFlash 启动、cluster ID mismatch。
---

# TiDB Docker 集群部署排障

## 根因

TiDB 集群（PD + TiKV + TiDB + TiFlash）的 Docker 配置有多个常见陷阱：

- TiKV gRPC/status 默认绑定 `127.0.0.1`，跨容器不可达
- TiDB v8.5+ 默认 `--store=unistore`（嵌入式），不连接 TiKV/TiFlash
- TiFlash 不支持 `--join`，需 TOML 配置文件注册 PD
- 数据卷重建不一致导致 `cluster ID mismatch`

## 诊断

### 1. 集群是否完整启动

```bash
docker compose ps
# 期望：pd/tikv/tidb/tiflash 全部 healthy 或 running
```

### 2. TiDB 连接测试

```bash
# 从宿主机
mysql -h 127.0.0.1 -P 4000 -u root -e "SELECT 1;"

# 或从 MySQL 容器
docker exec <mysql容器名> mysql -h <tidb容器名> -P 4000 -u root -e "SELECT 1;"
```

### 3. 检查各组件模式

```sql
-- 检查 TiDB 是否连接了 TiKV（而非 unistore）
SHOW CONFIG WHERE name LIKE '%store%';
-- 期望: store=tikv, path=pd:2379

-- 检查 TiFlash 副本是否注册
SELECT * FROM information_schema.tiflash_replica;
```

### 4. 检查常见症状

| 现象 | 原因 | 解决 |
|------|------|------|
| TiDB 报 `Region is unavailable` | TiKV gRPC 绑定 127.0.0.1 | 加 `--addr=0.0.0.0:20160` |
| TiFlash 初始化卡住，日志报连接拒绝 | TiKV status 绑定 127.0.0.1 | 加 `--status-addr=0.0.0.0:20180` |
| TiDB config-dump 显示 `unistore` | 未指定 `--store=tikv` | 加 `--store=tikv --path=pd:2379` |
| TiFlash 报 `Found argument '--join'` | TiFlash 不支持 `--join` | 删掉 `--join`，改用 TOML 配置 |
| TiDB 报 `get tiflash sync progress failed` | TiFlash proxy status 绑定 127.0.0.1 | TOML 中设置 `status-addr=0.0.0.0:20292` |
| TiFlash 启动后退出，`cluster ID mismatch` | 数据卷重建不一致 | 重建时序：删除全部数据卷后一起重建 |

## 正确配置

### docker-compose.yml 关键配置

```yaml
services:
  pd:
    image: pingcap/pd:v8.5.0
    ports: ["2379:2379"]
    command:
      - --name=pd
      - --client-urls=http://0.0.0.0:2379
      - --peer-urls=http://0.0.0.0:2380
      - --advertise-client-urls=http://pd:2379
      - --advertise-peer-urls=http://pd:2380
    healthcheck:
      test: ["CMD-SHELL", "wget -O /dev/null http://localhost:2379/health 2>/dev/null || exit 1"]

  tikv:
    image: pingcap/tikv:v8.5.0
    command:
      - --pd-endpoints=pd:2379
      - --addr=0.0.0.0:20160          # 必须：跨容器访问
      - --advertise-addr=tikv:20160
      - --status-addr=0.0.0.0:20180    # 必须：TiFlash proxy 连接
    depends_on:
      pd: { condition: service_healthy }

  tidb:
    image: pingcap/tidb:v8.5.0
    command:
      - --store=tikv                  # 必须：默认是 unistore
      - --path=pd:2379
    ports: ["4000:4000"]
    depends_on:
      tikv: { condition: service_healthy }

  tiflash:
    image: pingcap/tiflash:v8.5.0
    command:
      - server
      - --config-file=/config/tiflash.toml
    depends_on:
      tikv: { condition: service_healthy }
```

### TiFlash TOML 配置

```toml
[raft]
pd_addr = "pd:2379"                    # 注册到 PD

[flash.proxy]
status-addr = "0.0.0.0:20292"          # 必须：跨容器访问
advertise-status-addr = "tiflash:20292"
```

### 启停顺序

```
启动: pd → tikv → tidb + tiflash（并行）
停止: 无严格要求，down --remove-orphans 即可
```

## Cluster ID Mismatch

### 原理

PD 首次初始化生成唯一 cluster ID，TiKV/TiFlash 首次连接时接收并持久化该 ID。PD 重建后生成新 ID，但 TiFlash 仍持旧 ID，导致 mismatch。

### 解决

```bash
# 全量重建（推荐）
docker compose down -v
docker compose up -d

# 只重建 TiFlash（PD 正常时）
docker compose rm -s -f tiflash
docker volume rm <项目>_tiflash-data
docker compose up -d tiflash

# 只重建 PD（不推荐，除非知道在做什么）
# 必须同时清理 TiKV 和 TiFlash 的数据卷
```
