# MySQL 性能与配置

## MySQL 组提交（Group Commit）

### 一句话

把多个事务的提交操作**攒一批**，一次写入磁盘，而不是来一个写一次。

### 为什么需要

事务提交最慢的操作是刷盘（内存 → 磁盘），磁盘写入是机械运动远慢于内存。组提交将 N 次刷盘合并为 1 次，性能提升巨大。

### 是否默认开启

**是，默认开启，无需配置。** MySQL 5.6 引入 binlog 组提交（BLGC）后就是默认行为——只要开了 binlog，组提交就生效。

控制参数：

| 参数 | 默认值 | 作用 |
|------|--------|------|
| `binlog_group_commit_sync_delay` | **0** | 等待多少微秒再刷盘（0 = 不额外等） |
| `binlog_group_commit_sync_no_delay_count` | **0** | 攒够多少事务就刷（0 = 不设上限） |

默认 delay=0 意味着：**不刻意等，有事务同时到就组提交**，但不人为延迟来凑更多人。

### 验证方法

**方法 1：看状态变量**
```sql
SHOW STATUS LIKE 'Binlog_group_commit%';
```
`snyc_count >> sync_delay_count` 说明大部分组提交是"事务同时到"自然形成的。

**方法 2：查看配置**
```sql
SHOW VARIABLES LIKE 'binlog_group_commit%';
SHOW VARIABLES LIKE 'sync_binlog';
```

### 批量操作 vs 组提交：本质相同

> 把 N 次小开销合并成 1 次大开销 + (N-1) 次零开销，总时间更短。

常见批量场景：

| 场景 | 不批量 | 批量 | 省了什么 |
|------|--------|------|---------|
| SQL 插入 | 逐条 INSERT | 多值 INSERT | N-1 次网络往返 + SQL 解析 |
| Redis | 逐条 SET | Pipeline / MSET | N-1 次网络往返 |
| HTTP | 逐条请求 | 批量 API | N-1 次 TCP 握手 |
| 文件写入 | 每字节 flush | 攒 4KB flush | N-1 次磁盘寻道 |

注意：**批量不是越大越好**，存在最佳拐点（MySQL 约 500~1000 条一批）。

### MySQL vs openGauss 组提交对比

| | MySQL | openGauss / PostgreSQL |
|----------|--------|----------------------|
| 攒的对象 | binlog 的一批事务 | WAL 的一批事务 |
| 谁控制延迟 | `binlog_group_commit_sync_delay` | `commit_delay` |
| 攒的条件 | 来一个加一个，到时间/数量就刷 | 需 `commit_siblings` 个并发才触发 |
| 默认行为 | 默认开启，delay=0 | 默认关闭（delay=0） |

**关键区别**：MySQL 的组提交自动且始终生效；openGauss 的 `commit_delay` 默认为 0（不特意等），但高并发下多个事务同时到达 Commit 阶段时，WAL Writer 会自然合并写入。

---

## MySQL innodb_buffer_pool_size

### 默认值

| MySQL 版本 | 默认值 | 说明 |
|-----------|--------|------|
| **5.7** | **128 MB** | 固定值，不管机器有多大内存 |
| **8.0+** | **自动计算**（约机器内存的 75%） | 如 32G 机器默认约 24G |

### 生产建议

```
[mysqld]
innodb_buffer_pool_size = 容器可用内存 × 70% ~ 80%
```

注意：**容器中默认仍按 128 MB 算**，不会根据容器内存限制自动放大，需要手动配置。

### Docker memory limit ≠ MySQL buffer pool

Docker 的 `memory=3G` 和 MySQL 的 `innodb_buffer_pool_size` 是两个完全不同的东西：

| | Docker `memory=3G` | MySQL `innodb_buffer_pool_size` |
|------|-------|-------|
| 谁管的 | 操作系统内核（cgroups） | MySQL 进程自己 |
| 作用 | 容器最多用 3G，超了被 OOM Kill | MySQL 用多少内存来缓存数据和索引 |
| 默认值 | 不限 | 128 MB（MySQL 5.7） |

**Docker 的 3G 是"上限"，不是"分配"。** 它不会告诉 MySQL"你有 3G 可以用"。

常见错误：Docker 设了 3G，但 MySQL buffer pool 只有 128 MB → 剩余 2.87G 全浪费了。

### 与 openGauss 参数对应

| MySQL | openGauss |
|-------|-----------|
| `innodb_buffer_pool_size` | `shared_buffers`（主缓存） + `cstore_buffers`（列存） |
| `sort_buffer_size` | `work_mem` |
