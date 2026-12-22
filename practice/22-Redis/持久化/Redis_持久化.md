# Redis 6.2.6 vs 7.4：RDB / AOF 持久化与断电恢复对比

> 本文聚焦 Redis 6.2.6 与 7.4 在 RDB、AOF 及其组合配置下的断电恢复行为差异。
> 持久化原理详见 [`../../Practice/22-Redis/docs/持久化机制.md`](../../Practice/22-Redis/docs/持久化机制.md)。

---

## 一、持久化方式概览

Redis 三种持久化方式：

| 方式 | 原理 | 优点 | 缺点 |
|------|------|------|------|
| **RDB** | 定时把整个内存快照存盘（dump.rdb） | 恢复快、文件小、断电时旧快照不受影响 | 两次快照之间宕机会丢数据 |
| **AOF** | 每次写命令追加到日志文件 | 丢数据少（最多 1 秒） | 文件大、恢复慢、断电可能损坏 |
| **混合（4.0+）** | RDB 全量快照 + AOF 增量命令 | 兼顾两者优点 | 4.0 以下不支持 |

### 1.1 RDB + AOF 共存时的恢复优先级（关键技术事实）

同时开 RDB 和 AOF 时，**启动优先用 AOF**（官方原文）：

> "In the case both AOF and RDB persistence are enabled and Redis restarts the AOF file will be used to reconstruct the original dataset since it is guaranteed to be the most complete."

**关键事实**：AOF 损坏到无法启动时，**即使 RDB 完好也用不上** —— Redis 直接报错退出，不会自动 fallback 到 RDB。

所以"同时开 AOF+RDB 就双保险"是误解：AOF 损坏仍会导致 Redis 起不来，RDB 兜不上。这是 6.2.6 和 7.4 共有的行为。

### 1.2 启动时恢复检测顺序（两版本一致）

1. 检查 `appendonly yes` → 走 AOF 恢复路径
2. 7.4：读 manifest，按 BASE → INCR 顺序加载；6.2.6：直接读 `appendonly.aof`
3. AOF 尾部截断 → `aof-load-truncated yes` 自动截断
4. AOF 中间损坏 → 报错退出，不 fallback RDB

---

## 二、RDB 持久化

RDB 是**时间点快照**，通过 `fork()` + `rename(2)` 原子替换实现：

```mermaid
sequenceDiagram
    participant M as 主进程
    participant C as 子进程
    participant FS as 文件系统

    Note over M: save 60 10000 触发 / BGSAVE
    M->>C: fork()
    activate C
    Note over M,C: 共享内存页 (Copy-On-Write)
    M->>M: 继续服务客户端<br/>(写操作触发 COW 复制新页)
    C->>FS: 写入临时文件 temp-xxx.rdb
    Note over C,FS: 遍历内存，序列化全部键值
    C->>FS: rename() 原子替换为 dump.rdb
    deactivate C
    Note over FS: 旧 dump.rdb 被替换<br/>整个过程外部无感知
    C-->>M: 子进程退出
```

- **Copy-On-Write (COW)**：子进程共享父进程内存页，父进程修改时内核复制新页，子进程始终读旧页
- **rename(2) 原子性**：外部永远看不到"正在写"的中间状态 —— 要么是旧文件，要么是新文件
- **BGSAVE 期间的增量数据**：不在本次快照中（快照以 fork 时刻为准），留到下一次 BGSAVE 周期

### 2.1 RDB 常用配置（redis.conf）

```conf
# RDB 快照触发条件：N 秒内至少有 M 个 key 被修改，就触发 BGSAVE
save 900 1       # 15 分钟内 ≥1 次修改
save 300 10      # 5 分钟内 ≥10 次修改
save 60 10000    # 1 分钟内 ≥10000 次修改

# 设为 "" 则完全禁用自动 RDB（仍可手动 BGSAVE）
# save ""

stop-writes-on-bgsave-error yes   # BGSAVE 出错时拒绝写入请求，避免用户在不知情情况下丢数据
rdbcompression yes                # 对 RDB 文件做 LZF 压缩，省磁盘但耗 CPU
rdbchecksum yes                   # 文件末尾写 CRC64 校验和，启动时检测损坏
dbfilename dump.rdb               # RDB 文件名
dir /var/lib/redis                # 工作目录（RDB、AOF 都保存在这里）
```

---

## 三、AOF 持久化

### 3.1 一条 SET 命令的完整 AOF 链路（everysec）

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant R as Redis 主线程
    participant B as bio_aof_fsync 线程
    participant K as 内核
    participant DC as 磁盘控制器
    participant M as 物理介质

    C->>R: SET foo bar
    R->>R: 执行命令，修改内存 dict
    R-->>C: +OK
    Note over C,R: ⚠️ 关键分界点<br/>Client 已收到成功响应<br/>但持久化还没开始！

    R->>R: feedAppendOnlyFile()<br/>编码为 RESP，存入 aof_buf
    R->>K: write(fd, aof_buf)
    Note over K: 数据进入 Page Cache<br/>⚠️ 断电即丢失！

    Note over R: 主线程继续处理其他请求

    B->>K: fsync()（每秒一次）
    K->>DC: 刷到磁盘控制器缓存
    Note over DC: ⚠️ 断电仍可能丢失！
    DC->>M: 写入盘片 / NAND 闪存
    Note over M: ✅ 真正持久化，断电安全
```

| 步骤 | 发生了什么 | 断电后果 |
|---|---|---|
| 1-3 | Client 发命令、Redis 执行、返回 `+OK` | Client 以为成功了，但 AOF 还没写 |
| 4-5 | `feedAppendOnlyFile` + `write()`，数据到 Page Cache | **数据在 Page Cache（内存），断电丢失** |
| 6 | 主线程继续处理其他请求，`fsync` 由后台线程负责 | 主线程不被阻塞 |
| 7-8 | 后台线程触发 `fsync`，数据到磁盘控制器缓存 | 若磁盘有写缓存，仍可能丢 |
| 9 | 磁盘控制器写入物理介质 | ✅ 真正持久化，断电安全 |

**核心认知**：
1. 步骤 3 返回 `+OK` 时，数据只在 Redis **内存**里。AOF 的 `write()`、`fsync()`、磁盘写入全在 `+OK` 之后发生
2. `everysec` 模式下，`write()` 由**主线程**执行，`fsync()` 由**后台线程 `bio_aof_fsync`** 每秒批量执行一次
3. 从 `+OK` 返回到 `fsync` 完成，中间存在**最多 1 秒**的窗口期，断电最多丢失这 1 秒内所有命令的 AOF 记录

> **为什么 everysec 模式下 `write()` 也留在主线程？**
>
> 1. **`write()` 足够便宜**：仅用户态→内核态内存拷贝，微秒级；`fsync()` 才触发物理磁盘 I/O，毫秒级。不值得为 `write()` 开销线程切换。
>
> 2. **Linux 内核序列化同一 fd 的 write/fsync**：`flushAppendOnlyFile()` 源码注释明确写 "on Linux write(2) will be blocked by the background fsync anyway"。即使把 `write()` 丢到后台线程，也会被并发的 `fsync()` 阻塞。所以主线程先检查 `sync_in_progress`，若后台 `fsync` 在跑就直接推迟 `write()`（最多推迟 2 秒）。
>
> 3. **`aof_buf` 无锁设计**：`server.aof_buf` 是简单 sds 缓冲区，无锁保护。如果把 `write()` 移到后台线程，要么加锁（引入主线程 append 与后台线程 write 的竞争），要么双缓冲（徒增内存）。主线程自己 `write()`、用完清空最简洁。
>
> | 操作 | 成本 | 线程 | 原因 |
> |---|---|---|---|
> | `write()` | 内存拷贝，μs 级 | 主线程 | 足够快 + `aof_buf` 无锁设计 |
> | `fsync()` | 磁盘 I/O，ms 级 | 后台 bio 线程 | 真正的瓶颈，必须卸载避免阻塞主线程 |
>
> `always` 模式不同：主线程连 `fsync()` 也自己做，是因为语义要求"落盘后才返回 `+OK`"——那是**正确性约束**，不是性能选择。

6.2.6 与 7.4 在 AOF 写入链路上行为一致。

### 3.2 AOF 常用配置（redis.conf）

```conf
appendonly yes                    # 开启 AOF

# AOF 刷盘策略
#   always:  每次写命令都 fsync，最安全但最慢
#   everysec: 每秒 fsync 一次（默认），最多丢 1 秒
#   no:      由操作系统决定何时刷盘，不可控
appendfsync everysec

# 启动遇到 AOF 尾部截断时自动修复（截断到最后一个完整命令）
aof-load-truncated yes

# 混合持久化（4.0+，默认 yes）：AOF rewrite 后新文件 = RDB 快照 + AOF 增量命令
#   yes: rewrite 文件前半段是 RDB 二进制快照，后半段是 AOF 增量命令
#        → 文件小、恢复快（先 fast-load RDB，再 replay AOF 增量）
#   no:  rewrite 文件纯 AOF 文本（每条命令一行 RESP 协议）
#        → 文件大、恢复慢（逐条 replay 所有命令）
# 注意：此选项与 save 触发的 RDB 快照（dump.rdb）独立，
#       即使设为 no，dump.rdb 仍会按 save 规则生成，只是不参与 AOF 文件的混合格式
aof-use-rdb-preamble yes

# 自动触发 AOF rewrite 的阈值（超过上次 rewrite 后文件大小的百分比）
auto-aof-rewrite-percentage 100

# 自动触发 AOF rewrite 的最小文件大小（低于此值不触发）
auto-aof-rewrite-min-size 64mb

# 在 RDB 子进程 / AOF rewrite 子进程运行期间是否禁止 fsync
#   no:  不禁止（默认），rewrite 期间可能产生 fsync 延迟
#   yes: 禁止 fsync，减少 I/O 压力，但 rewrite 期间可能丢数据
no-appendfsync-on-rewrite no

# 混合持久化（4.0+）：rewrite 时先写 RDB 快照，再追加增量命令
aof-use-rdb-preamble yes

# 以下参数为 7.0+ 引入
appenddirname appendonlydir       # Multi-Part AOF 目录名
aof-timestamp-enabled no          # AOF 中记录时间戳（用于 PITR，按时间点恢复）
```

### 3.3 AOF 启用前的数据会被持久化吗？

**场景**：Redis 启动时 AOF **未开启**，运行一段时间积累了若干数据，运行时通过 `CONFIG SET appendonly yes`（或修改配置后重启）开启 AOF。开启前已存在的数据会被持久化吗？

**结论**：**会**。Redis 会在 AOF 首次开启时**自动触发一次 AOF rewrite**，把当前全部内存数据以 RESP 命令的形式写入 AOF 文件。

**机制**（两版本行为一致）：

```c
// src/aof.c — startAppendOnly()
server.aof_state = AOF_WAIT_REWRITE;               // 标记等待首次 rewrite
rewriteAppendOnlyFileBackground();                 // 立即触发后台 rewrite
```

执行流程：

1. **状态切换**：`AOF_OFF` → `AOF_WAIT_REWRITE`，AOF 文件尚未开始追加
2. **后台 rewrite**：子进程遍历所有 key，生成等价的 SET/SADD/HSET 等 RESP 命令，写入新 AOF 文件
3. **增量累积**：rewrite 期间主进程接收的新写命令暂存到 aof_buf / aof_rewrite_buf
4. **rewrite 完成**：`AOF_WAIT_REWRITE` → `AOF_ON`，新 AOF 文件落定，开始正常追加
5. **追加期间累积的命令**：由后台子进程在 rewrite 完成时回放到新 AOF 末尾，保证完整性

**和"运行一段再开 AOF"的对比**：

| 场景 | 是否能持久化已存在数据 | 原理 |
|---|---|---|
| 启动时 `appendonly yes` | ✅ | AOF 文件从空开始追加，无需补救 |
| 运行时 `CONFIG SET appendonly yes` | ✅ | 立即触发 AOF rewrite |
| 启动时 `appendonly no` → 后改配置重启 | ✅ | 同上，重启后首次 AOF rewrite 覆盖全部数据 |

**风险点**：如果在 rewrite 完成前进程被强杀（AOF_WAIT_REWRITE 阶段），AOF 文件还不存在或未完整，下次启动 Redis 检测不到 AOF，回退到纯内存或 RDB 恢复（若有 RDB）。生产环境应监控 `aof_rewrite_in_progress` 和 `aof_last_rewrite_time_sec`，确保 rewrite 成功完成。

---

## 四、RDB / AOF 文件损坏对比

### 4.1 RDB 文件损坏

断电或磁盘故障可能导致 RDB 文件损坏。

**检测**：Redis 启动时检测到 `dump.rdb` 格式非法（校验和错误、魔术数字不对等），直接报错退出。

**修复难点**：
- RDB 是二进制格式，**几乎无法手动修复**（不像 AOF 是文本协议）
- 没有自动修复工具，只能检查后决定下一步动作

**修复方法**（按推荐顺序）：
1. `redis-check-rdb dump.rdb` —— 仅检查，不修改
2. 从最近的备份恢复 RDB
3. 删除损坏的 RDB —— 若同时开启了 AOF，Redis 会用 AOF 恢复数据

**6.2.6 与 7.4 的差异**：RDB 文件结构本身两版本基本一致，损坏检测与处理逻辑相同。

### 4.2 AOF 尾部截断（最常见）

断电时 Redis 正在写最后一条命令，AOF 文件结尾不完整。

| 版本 | 行为 |
|---|---|
| 6.2.6 | `aof-load-truncated yes`（默认）自动截断到最后一条合法命令，记录 warning 后正常启动 |
| 7.4 | MP-AOF 把损坏隔离到最后一个 INCR 文件，只 ftruncate 那一个文件，BASE 和早期 INCR 不受影响 |

两个版本都能自动恢复，但 7.4 影响面更小。

**7.4 实际日志**（尾部截断 + `aof-load-truncated yes`）：

```
Reading RDB base file on AOF loading...
Loading RDB produced by version 7.4.9
RDB is base AOF
DB loaded from base file appendonly.aof.1.base.rdb: 0.001 seconds
!!! Warning: short read while loading the AOF file appendonly.aof.1.incr.aof!!!
!!! Truncating the AOF appendonly.aof.1.incr.aof at offset 173925 !!!
AOF appendonly.aof.1.incr.aof loaded anyway because aof-load-truncated is enabled
DB loaded from incr file appendonly.aof.1.incr.aof: 0.001 seconds
Opening AOF incr file appendonly.aof.1.incr.aof on server start
Ready to accept connections
```

**若 `aof-load-truncated no`**：Redis 遇到尾部截断直接报错退出，进程不启动。恢复路径只有两条：
- `redis-check-aof --fix appendonly.aof`
- 手动删除 AOF 文件，让 Redis 用 RDB 启动

**关键陷阱**：即使 RDB 完好，因 `appendonly yes` 时启动优先加载 AOF，**RDB 不会自动 fallback**（见 §1.1）。

### 4.3 AOF 中间字节损坏（罕见但致命）

写入的中间字节没落盘（torn write / 文件系统元数据损坏），AOF 中间出现非法字节。

| 版本 | 行为 |
|---|---|
| 6.2.6 | Redis 报 `Bad file format reading the append only file` 拒绝启动，需人工 `redis-check-aof --fix` |
| 7.4 | 仍可能复现，但 `redis-check-aof --fix` 在 MP-AOF 上只 fix 最后一个 INCR 文件，影响面小 |

两个版本都需要人工介入或自愈脚本，7.4 的 fix 影响范围更小。

**7.4 实际日志**（中间字节损坏）：

```
Reading RDB base file on AOF loading...
DB loaded from base file appendonly.aof.1.base.rdb: 0.001 seconds
Bad file format reading the append only file appendonly.aof.1.incr.aof
make a backup of your AOF file, then use ./redis-check-aof --fix <filename.manifest>
```

> 如果启用了 [entrypoint.sh](scripts/entrypoint.sh) 自愈 wrapper，上述错误会被自动检测并修复，日志变为：
>
> ```
> [entrypoint] 启动 Redis
> [entrypoint] 检测到 AOF 中间损坏，尝试修复...
> Successfully truncated AOF appendonly.aof.1.incr.aof
> [entrypoint] fix 完成，重新尝试启动
> [entrypoint] 上次启动失败，重新尝试 (第 2/2 次)
> ```

**`aof-load-truncated yes` 对中间损坏完全无效**，只对尾部截断有效——遇到中间损坏仍直接 `Bad file format` 退出。

**`redis-check-aof --fix` 的实际行为比想象中激进**：采用保守策略，只保留 `ok_up_to` 之前的完整命令。**损坏点之前最后一条完整命令之后的所有内容全部丢弃**——并非仅跳过损坏字节本身。例如损坏点 offset=50 落在第一个 SET 命令之前，全部 SET 命令都会被丢弃。

### 4.4 启动行为对照表

| 损坏场景 | 6.2.6（单文件 AOF） | 7.4（Multi-Part AOF） |
|---|---|---|
| **RDB 文件损坏** | 报错退出，几乎无法手动修复 | 报错退出，几乎无法手动修复 |
| **AOF 尾部截断** | `aof-load-truncated yes` 自动截断整个 AOF | `aof-load-truncated yes` 自动截断最后一个 INCR |
| **AOF 中间字节损坏** | 报错退出，需 `redis-check-aof --fix` 整个 AOF | 报错退出，需 `redis-check-aof --fix` 最后一个 INCR |
| **BASE 文件损坏** | N/A（无 MP-AOF） | 极罕见（BASE 由子进程原子生成） |
| **AOF rewrite 期间断电** | 可能留下半成品文件 | manifest 原子更新 + 回滚机制，crash-safe |

---

## 五、单节点持久化的硬天花板

无论 6.2.6 还是 7.4，单节点都有一条无法消除的硬天花板。

### 5.1 即使 `appendfsync always` 也未必不丢

| 场景 | 为什么丢 |
|---|---|
| **断电 / OS 崩溃** | fsync() 返回成功 ≠ 数据写到物理盘。可能还在磁盘控制器的缓存里，掉电就丢 |
| **磁盘损坏** | AOF 文件所在磁盘物理损坏 |
| **AOF 文件被误删 / 磁盘满** | 文件本身没了 |
| **AOF 重写期间崩溃** | 主进程 + 子进程同时挂掉，缓冲区里的命令没合并进新 AOF |

最阴险的是第一种：fsync 返回 0 不等于落盘，还要看磁盘控制器、RAID 卡、SSD 的写入行为。

### 5.2 单节点的"硬天花板"

AOF 是**本地文件**，不会自动复制到别处。主从复制默认是**异步**的，主挂了刚写入的命令可能没复制到从，**从节点升主后那部分数据就丢了**。

### 5.3 真正"接近不丢"的做法

| 方案 | 做法 | 优点 | 缺点 |
|---|---|---|---|
| 方案 1 | 单节点 + `appendfsync always` | 进程级崩溃能扛住 | 性能差（QPS 降到几百）、断电/磁盘损坏照样丢 |
| 方案 2 | 主从 + 同步复制（`WAIT 1 1000` + `min-replicas-to-write 1`） | 主挂了从上有数据 | 仍有同步窗口，主挂的瞬间丢 |
| 方案 3 | 业务层兜底（幂等 + 对账 + 补偿重发） | 最稳 | 需要业务配合改造 |

---

## 六、消息可靠性决策表

| 业务对丢消息的容忍度 | 推荐方案 |
|---|---|
| 允许丢 1 小时（统计、日志） | RDB 即可，`save 3600 1` |
| 允许丢 1 秒（普通业务） | AOF + `appendfsync everysec`（默认） |
| 不允许丢 1 秒（金融、订单） | AOF + `always` + 主从同步复制 + 业务幂等 |
| 绝对不能丢（支付、计费） | **不要用 Redis**，用 RocketMQ + 本地消息表 |

---

## 七、生产实践建议

1. **RDB + AOF 都开**：RDB 做冷备（恢复快、文件小），AOF 兜底（最多丢 1 秒）
2. **AOF 选 `everysec`**：性能和不丢数据的平衡点
3. **不要单点**：至少一主一从，从节点也开 AOF 做冗余
4. **监控 AOF 文件大小**：避免磁盘撑爆，定期检查 `auto-aof-rewrite-*` 触发情况
5. **Stream 加 MAXLEN**：避免消息堆积撑爆内存
6. **业务层兜底**：幂等 + 对账 + 补偿，技术层做到极限也会丢
7. **断电自愈**：无人值守场景下，启动失败时自动跑 `redis-check-aof --fix`（备份后），避免卡现场

---

## 八、参考文档

- [Redis 持久化机制（Practice）](../../Practice/22-Redis/docs/持久化机制.md) —— RDB/AOF 原理、AOF 损坏与恢复、单节点硬天花板
- [Redis 官方持久化文档](https://redis.io/docs/latest/operate/oss_and_stack/management/persistence/)
- [Redis 7.0 Multi-Part AOF 设计（阿里云）](https://www.alibabacloud.com/blog/design-and-implementation-of-redis-7-0-multi-part-aof_599199)
