---
title: 连接池与故障排查
type: doc
domain: 数据库
order: 6
tags: [连接池, Too many connections, database/sql, MaxOpenConns, 故障排查, 性能诊断]
summary: 连接池理论（最大并发量 vs 最大连接数、合理配置）+ Too many connections 处理 + Go database/sql 连接池最佳实践 + 压测性能差距诊断。2026-06-24 从 11-Go/testing/ 迁入。
---

# 连接池与故障排查

> 本篇聚焦**连接池配置与故障排查**。性能测试分类（微基准/负载/压力/尖峰）见 [11-Go/testing/08-性能测试类型.md](../../11-Go/testing/08-性能测试类型.md)。

## 压测问题时诊断思路

### MySQL vs openGauss 性能差距分析

压测中 MySQL 比 openGauss 快，可能原因：

| 原因 | 影响方面 | 说明 |
|------|---------|------|
| 连接池配置差异 | 连接等待 | MySQL 和 openGauss 连接池参数不同 |
| 事务处理机制 | 写入性能 | MySQL InnoDB 的 group commit 更高效；openGauss WAL 提交使用全局锁 |
| 驱动差异 | 总体表现 | pgx 驱动的批处理和连接管理方式 vs MySQL 驱动 |

排查方向：

| 排查方向 | 检查什么 |
|---------|---------|
| 连接池配置 | 最大连接数、最小空闲连接数、超时时间 |
| 数据库配置 | `innodb_buffer_pool_size` vs `shared_buffers` |
| 压测方式 | 并发数、单个事务大小、读写比例 |
| 系统资源 | CPU、内存、磁盘 I/O、网络延迟 |

---

## 连接池理论

### 最大并发量 vs 最大连接数

```
最大并发量 = 同时正在执行任务的线程数
最大连接数 = 连接池中最大的连接数

连接池数量 > 并发量时 → 有连接空闲
连接池数量 < 并发量时 → 部分线程等连接
```

### 合理配置

```
连接池大小 ≈ 2 × CPU 核心数 + 1     ← 理论公式
          ≈ 10-30（大多数应用）      ← 实践经验
```

| 场景 | 推荐连接池大小 | 说明 |
|------|--------------|------|
| 普通 CRUD 服务 | 10-20 | 每个请求很快，不需要很多连接 |
| 慢查询较多 | 20-30 | 连接占用时间长，需要更多连接 |
| 批处理/ETL | 5-10 | 每个连接处理大量数据，减少冲突 |
| 压测工具 | 50-200 | 模拟大量并发 |

### 连接数过多的坏处

```
连接不是越多越好：
  - 每个连接消耗内存（约 400 字节 - 几 MB 不等）
  - 多连接导致上下文切换频繁
  - 数据库端连接数有限（MySQL max_connections）
  - 过多连接反而降低吞吐量（连接争用数据库资源）
```

---

## Too many connections 处理

### 原因

MySQL 的最大连接数满了，新的连接请求被拒绝（Error 1040）。

### 临时处理

```sql
-- 查看当前最大连接数
SHOW VARIABLES LIKE 'max_connections';

-- 在线调大（不需要重启，重启后恢复）
SET GLOBAL max_connections = 500;
```

### 长效方案

```ini
[mysqld]
max_connections = 500           # 调大最大连接数
wait_timeout = 600              # 空闲连接存活时间（秒）
interactive_timeout = 600       # 交互式连接超时
```

### 排查方向

```
① 确认是不是连接泄漏（连接数持续上升不下降）
② 确认是不是突发流量（平时 50，今天突然 500）
③ 确认是不是压测工具配置过高（连接池设了 1000）
```

## DB 连接池最佳实践

Go `database/sql` 连接池关键参数：

```go
db, _ := sql.Open("driver", "dsn")

db.SetMaxOpenConns(25)        // 最大打开连接数
db.SetMaxIdleConns(10)        // 最大空闲连接数
db.SetConnMaxLifetime(5 * time.Minute)  // 连接最大存活时间
```

| 参数 | 作用 | 建议 |
|------|------|------|
| `MaxOpenConns` | 限制最大连接数，默认 0（无限制） | 业务服务 10-30 |
| `MaxIdleConns` | 空闲连接数，默认 2 | ≤ MaxOpenConns |
| `ConnMaxLifetime` | 连接最大存活时间，默认 0（永远不回收） | 5-30 分钟 |

连接池配置只出现在测试文件而生产代码缺失，是常见问题。生产代码也应显式配置。
