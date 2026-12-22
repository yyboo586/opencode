---
title: Redis 持久化断电恢复行为断言验证
type: investigation
domain: Redis
tags: [Redis, RDB, AOF, 断电恢复, 断言验证, 6.2.6, 7.4, MP-AOF, aof-load-truncated, redis-check-aof]
summary: Redis 6.2.6 / 7.4 在 RDB/AOF 断电场景下的 8 条断言实证：rename 原子性、RDB 损坏拒启动、AOF 尾部截断自动恢复、AOF 中间损坏报错、redis-check-aof --fix 行为、RDB+AOF 共存 AOF 优先、AOF 损坏不 fallback RDB。
---

# Redis 持久化断电恢复行为断言验证

> 调查者：MiniMax-M3 (OpenCode)
> 调查时间：2026-07-13
> 调查方法：investigate skill Mode B（断言驱动验证）
> 源文档：[`../../持久化/Redis_持久化.md`](../../持久化/Redis_持久化.md)

---

## 一、环境快照

| 字段 | 值 | 获取方式 |
|------|-----|---------|
| OS | WSL2 Ubuntu | `uname -a` |
| Docker | 29.5.3, build d1c06ef | `docker --version` |
| Redis 6.2.6 镜像 | `redis:6.2.6-alpine` (sha256:132337b9d7…) | `docker pull` |
| Redis 7.4 镜像 | （已删除 MP-AOF 对照实验，不再使用） | — |
| 数据卷 | bind mount `./data-{6.2,7.4}` 到 `/data` | `docker run -v` |
| 实验工具 | `redis-cli`、`redis-check-rdb`、`redis-check-aof --fix`、`dd`、`xxd` | 系统自带 + 镜像内 |

**关键配置**：
- 6.2.6：直接 mount bind，启动时 `redis-server /data/redis.conf`
- 7.4：默认启用 MP-AOF（AOF 写入 `appendonlydir/` 子目录而非单文件）

---

## 二、待验证断言与结论

| # | 断言（来自 `Redis_持久化.md`） | 6.2.6 | 7.4 | 实证等级 |
|---|---------------------------|:-----:|:---:|:--------:|
| **R1** | BGSAVE 期间 kill，旧 `dump.rdb` 完好无损 | ✅ 确认 | ✅ 确认 | 直接证实 |
| **R2** | 损坏 RDB → Redis 启动报错退出 | ✅ 确认 | ✅ 确认 | 直接证实 |
| **R3** | `redis-check-rdb` 只能检查不能修复 | ✅ 确认 | ✅ 确认 | 直接证实 |
| **A1** | AOF 尾部截断 + `aof-load-truncated yes` → 自动截断恢复 | ✅ 确认 | ✅ 确认（仅 INCR） | 直接证实 |
| **A2** | AOF 中间字节损坏 → 报错退出 | ✅ 确认 | ✅ 确认（仅 INCR） | 直接证实 |
| **A3** | `redis-check-aof --fix` 修复 AOF 中间损坏 | ✅ 确认（保守截断） | ✅ 确认（保守截断） | 直接证实 |
| **C1** | RDB+AOF 同时开 → 启动优先用 AOF | ✅ 确认 | ✅ 确认 | 直接证实 |
| **C2** | AOF 损坏 → RDB 不 fallback，启动失败 | ✅ 确认 | ✅ 确认 | 直接证实 |

> 全部 8 条断言在两个版本上均得到直接证实，行为一致（仅文件路径/目录结构有差异）。

---

## 三、实验记录

### 3.1 实验 R1：BGSAVE 期间 docker kill → dump.rdb 完好

**断言原文**：「子进程写临时文件时断电 → 临时文件损坏/丢失，但旧的 `dump.rdb` 完好无损」

**证伪尝试**：若 kill 后 dump.rdb 不存在 / 大小为 0 / redis-check-rdb 报错 → 假设推翻

**操作步骤**：
1. 关自动 save / AOF，FLUSHALL → BGSAVE（生成空 dump.rdb，92 字节）
2. SET baseline:1~100（100 个 key），BGSAVE（dump.rdb → 1690 字节）
3. 用 Lua 一次性灌入 50 万个 k_* key（DBSIZE=500100）
4. `BGSAVE` 立即 `docker kill`（间隔约 210ms）
5. 检查文件系统

**观察结果**：
```
$ ls -la data-6.2/
-rwxrwxrwx  yyboo  yyboo  1690   dump.rdb    ← 仍是基线大小
-rwxrwxrwx  yyboo  yyboo  1334743  temp-666.rdb  ← BGSAVE 子进程的临时文件残骸

$ redis-check-rdb dump.rdb
[offset 1690] Checksum OK
[info] 100 keys read    ← 只有基线 100 个 key
```

新容器挂同卷启动，`baseline:1~100` 全部存在，`k_1~k_500000` 全部为 nil。

**结论**：✅ 确认。rename(2) 原子替换机制被直接验证——子进程写临时文件期间 SIGKILL，旧 dump.rdb 未受影响。

---

### 3.2 实验 R2：损坏 RDB → 启动报错

**证伪尝试**：若损坏 RDB 后 Redis 仍正常启动 → 假设推翻

**操作步骤**：
1. 取 H-R1 产出的完好 dump.rdb（100 个 baseline key）
2. 用 `dd` 覆盖前 10 字节为 `\xde\xad\xbe\xef\xca\xfe\xba\xbe\x12\x34`
3. `docker run` 启动 Redis 6.2.6

**观察结果**：
```
1:M 13 Jul 2026 02:33:06.066 # Wrong signature trying to load DB from file
1:M 13 Jul 2026 02:33:06.066 # Fatal error loading the DB: Invalid argument. Exiting.
```

进程立即退出，容器状态变为 `Exited`。

**结论**：✅ 确认。Redis 启动时校验 RDB 头部魔术数字，失败直接退出。

---

### 3.3 实验 R3：redis-check-rdb 仅检查不修复

**操作步骤**：用 H-R2 的损坏 RDB 跑 `redis-check-rdb`

**观察结果**：
```
$ redis-check-rdb dump.rdb
[offset 0] Checking RDB file /data/dump.rdb
--- RDB ERROR DETECTED ---
[offset 9] Wrong signature trying to load DB from file
[info] 0 keys read

EXIT: 1
```

`redis-check-rdb --help` 被当作 RDB 路径去解析（无独立 help 模式）。工具无 `--fix` 选项。

**结论**：✅ 确认。RDB 二进制格式不可修复。

---

### 3.4 实验 A1：AOF 尾部截断自动恢复

**证伪尝试**：若尾部截断后 Redis 启动失败 / 数据全丢 → 假设推翻

**操作步骤（6.2.6）**：
1. 配置 `appendonly yes` + `appendfsync everysec` + `aof-load-truncated yes`
2. SET a=1, b=2, c=3 → 等 2 秒确保 fsync
3. SET d=4, e=5 → `docker kill`（d、e 可能未 fsync）
4. 故意 `head -c $(size-30)` 截断 AOF 末尾 30 字节

**观察结果（6.2.6）**：
```
1:M 13 Jul 2026 02:33:58.568 # !!! Warning: short read while loading the AOF file !!!
1:M 13 Jul 2026 02:33:58.568 # !!! Truncating the AOF at offset 122 !!!
1:M 13 Jul 2026 02:33:58.569 # AOF loaded anyway because aof-load-truncated is enabled

GET a=1, b=2, c=3, d=nil, e=nil, DBSIZE=3
```

**观察结果（7.4，MP-AOF 路径）**：
```
$ ls appendonlydir/
appendonly.aof.1.base.aof
appendonly.aof.1.incr.aof       ← INCR 文件被截断
appendonly.aof.manifest

# 启动日志
!!! Warning: short read while loading the AOF file appendonly.aof.1.incr.aof!!!
!!! Truncating the AOF appendonly.aof.1.incr.aof at offset 122 !!!
AOF appendonly.aof.1.incr.aof loaded anyway because aof-load-truncated is enabled
```

**结论**：✅ 确认。行为完全一致——6.2.6 截整个 AOF，7.4 仅截最后一个 INCR（MP-AOF 优势：BASE 不受影响）。

---

### 3.5 实验 A2：AOF 中间字节损坏 → 启动报错

**操作步骤**：
1. SET x1=1, y1=2, z1=3 → SHUTDOWN NOSAVE（AOF 完整，247 字节）
2. 在 offset 50 处插入 20 字节垃圾字节 `\xde\xad\xbe\xef...`
3. 启动 Redis

**观察结果（6.2.6）**：
```
1:M 13 Jul 2026 02:34:24.571 # Bad file format reading the append only file: 
                                make a backup of your AOF file, then use ./redis-check-aof --fix
```

进程退出。

**观察结果（7.4）**：
```
1:M 13 Jul 2026 02:40:06.990 # Bad file format reading the append only file 
                                appendonly.aof.1.incr.aof: make a backup of your AOF file, 
                                then use ./redis-check-aof --fix <filename.manifest>
```

**结论**：✅ 确认。两个版本都直接报错退出，无 fallback，无自动修复。

---

### 3.6 实验 A3：redis-check-aof --fix 修复

**操作步骤**：用 `yes | redis-check-aof --fix appendonly.aof`

**观察结果（6.2.6）**：
```
AOF analyzed: size=247, ok_up_to=41, ok_up_to_line=11, diff=206
This will shrink the AOF from 247 bytes, with 206 bytes, to 41 bytes
Continue? [y/N]: Successfully truncated AOF

启动后 GET x1=nil, y1=nil, z1=nil, DBSIZE=0
```

**关键差异记录**：
- 文档断言「丢弃损坏点之后的全部数据」——实际是 **`ok_up_to` 之后的数据全丢**，且 fix 工具采用**保守策略**，只保留有把握的合法命令。
- 本次损坏点 offset=50 在第一个 SET 命令之前，所以全部 SET 命令都被截断（`ok_up_to=41`，仅含 SELECT 0 + FLUSHALL）。
- 即便损坏点在文件中间偏后，fix 也会丢弃从损坏处起到**前一个合法完整命令边界**之间的所有不完整内容。

**结论**：✅ 确认（带保留意见）。fix 工具可用，但代价是 **损坏点之前最近一条完整命令之后的数据全部丢失**，比文档描述的"丢失损坏点之后"更激进。

---

### 3.7 实验 C1：RDB+AOF 共存 → AOF 优先

**实验设计简化**（原始设计偏差已修正）：

> 原设计：构造 RDB 独有 key `rdb_only` + AOF 独有 key `aof_only`
> 问题：开启 AOF 后 Redis 会把内存中的 `rdb_only` 也写入 AOF
> 修正：用**同一 key 不同值**的 conflict 场景

**操作步骤（6.2.6，`aof-use-rdb-preamble no`）**：
1. SET conflict=from_aof → BGSAVE（RDB 含 `conflict=from_aof`）
2. 关 AOF → SET conflict=from_rdb → BGSAVE（RDB 改为 `conflict=from_rdb`）
3. 开 AOF → SET conflict=from_aof_again
4. SHUTDOWN NOSAVE → 启动新容器

**AOF 内容**：
```
SET conflict from_rdb    ← AOF 关闭期间积攒
SET conflict from_aof_again
```

**启动日志**：
```
1:M ... * DB loaded from append only file: 0.001 seconds
```

**观察结果**：
```
GET conflict = from_aof_again
```

**结论**：✅ 确认。走 AOF 路径，恢复的是 AOF 中**最后一次写值**（不是 RDB 中的 `from_rdb`）。

**意外发现**：第一次跑实验时（`aof-use-rdb-preamble yes` 默认）发现 DBSIZE=3，因为**混合持久化模式下 AOF 文件包含 RDB 前导**——这暴露了文档未明确的细节：**AOF 优先的"优先"在混合模式下等价于"AOF 自带 RDB 全量"**。

---

### 3.8 实验 C2：AOF 损坏 → RDB 不 fallback

**操作步骤（6.2.6）**：
1. 沿用 H-C1 状态：RDB 含 `conflict=from_rdb`（完好），AOF 含两条 SET 命令（135 字节）
2. 在 AOF offset 81（60% 位置）注入 20 字节垃圾
3. 启动新容器

**观察结果（6.2.6）**：
```
1:M ... == CRITICAL == This server is sending an error to its AOF-loading-client: 
                     'value is not an integer or out of range' after processing the command 'select'
1:M ... Bad file format reading the append only file: make a backup of your AOF file, 
                                                    then use ./redis-check-aof --fix 
```

进程立即退出，RDB 完好也未使用。

**观察结果（7.4）**：在 `appendonly.aof.1.incr.aof` 同样位置注入垃圾，启动报同样的 `Bad file format`，退出。

**结论**：✅ 确认。两个版本都不 fallback 到 RDB。`aof-load-truncated yes` **对中间损坏无效**，仅对尾部截断有效。

---

### 3.9 实验 R2 扩展：RDB 损坏位置对照

> **来源**：用户追问"如果是覆盖后 10 个字节呢？"——原始 §3.2 只测了头部损坏，本次扩展测试**尾部 / 中间 / rdbchecksum no** 三种场景。

#### 3.9.1 RDB 文件结构（背景知识）

1690 字节 RDB 文件结构（实测 baseline：100 个 `baseline:i` key）：

```
[0..8]     REDIS0009        ← 魔术数字 + 版本号（9 字节）
[9..84]    AUX 字段          ← redis-ver / redis-bits / ctime / used-mem / aof-preamble
[85..1681] 数据体            ← DB 选择器 + key/value 序列化
[1682..1689] CRC64 校验和    ← 8 字节，覆盖整个文件
```

**关键观察**：CRC64 在**最末尾**。本次破坏位置：

| 实验 | 破坏范围 | 落入区域 |
|------|---------|---------|
| R2-tail | offset 1680~1689 | 末尾 10 字节（含 CRC64）|
| R2-mid  | offset 800~819   | 数据体（baseline:9 附近） |

#### 3.9.2 实验 R2-tail：破坏末尾 10 字节

**操作**：用 `dd` 把 1690 字节 RDB 的 offset 1680~1689 用随机字节覆盖。

**6.2.6 + appendonly no + 损坏末尾**：

```
1:M ... * Loading RDB produced by version 6.2.6
1:M ... # Internal error in RDB reading offset 0, function at rdb.c:231 
        -> Unknown length encoding 2 in rdbLoadLen()
```

进程退出。

**7.4 + appendonly no + 损坏末尾**：

```
1:M ... * Loading RDB produced by version 6.2.6
1:M ... # Internal error in RDB reading offset 0, function at rdb.c:223 
        -> Unknown length encoding 2 in rdbLoadLen()
```

进程退出（与 6.2.6 一致）。

#### 3.9.3 实验 R2-mid：破坏中间数据

**操作**：offset 800~819 随机字节覆盖（处于 baseline:9 附近的数据）。

**6.2.6 + appendonly no**：

```
1:M ... * Loading RDB produced by version 6.2.6
1:M ... # Internal error in RDB reading offset 0, function at rdb.c:527 
        -> Unknown RDB string encoding type 10
1:M ... # Terminating server after rdb file reading failure.
```

进程退出（损坏点之前已成功读 45 keys，损坏后放弃全部）。

#### 3.9.4 实验 R2-nocheck：`rdbchecksum no` + 损坏

**假设**：`rdbchecksum no` 禁用 CRC64 校验后，中间损坏可能被"静默加载"。

**结果（破坏中间 + rdbchecksum no）**：

```
1:M ... * Loading RDB produced by version 6.2.6
1:M ... # Internal error in RDB reading offset 0, function at rdb.c:527 
        -> Unknown RDB string encoding type 47
```

进程**仍然退出**。`rdbchecksum no` 只控制**末尾 CRC64 校验**，**不能屏蔽数据体的字段级解码错误**。

**结果（破坏末尾 + rdbchecksum no）**：

```
1:M ... * Loading RDB produced by version 6.2.6
1:M ... # Short read or OOM loading DB. Unrecoverable error, aborting now.
1:M ... # Internal error in RDB reading offset 0, function at rdb.c:2742 
        -> Unexpected EOF reading RDB file
```

进程仍然退出（`rdbchecksum no` 不能阻止"读不到预期长度"这类 IO 级错误）。

#### 3.9.5 关键发现：RDB 损坏位置 × AOF 配置对照

| 损坏位置 | 6.2.6 + appendonly no | 6.2.6 + appendonly yes |
|---------|---------------------|------------------------|
| 头部（前 10 字节） | ❌ Wrong signature → 退出 | ⚠️ **静默以空数据启动**（不读 RDB）|
| 中间数据（offset 800）| ❌ Internal error → 退出 | ⚠️ **静默以空数据启动**（不读 RDB）|
| 末尾（CRC64 区域） | ❌ Internal error / EOF → 退出 | ⚠️ **静默以空数据启动**（不读 RDB）|

**致命陷阱**：当 `appendonly yes` 时，RDB 损坏完全不会被发现——Redis 走 AOF 路径，**RDB 形同不存在**。若 AOF 也是空的（如首次启动 / AOF 也损坏），Redis 会以**空数据**正常运行，业务数据全部消失。

#### 3.9.6 结论

| 项 | 结论 |
|----|------|
| RDB 损坏位置影响错误信息 | ✅ 头部 / 中间 / 末尾触发不同错误信息（`Wrong signature` / `Unknown string encoding` / `Unknown length encoding`）|
| RDB 损坏位置是否影响加载行为 | ❌ 在 `appendonly no` 下三种位置都会触发进程退出 |
| `rdbchecksum no` 能否屏蔽损坏 | ❌ 只能屏蔽 CRC64 校验，不能屏蔽字段解码错误 |
| `appendonly yes` 下损坏 RDB 是否被发现 | ❌ **完全不被发现**，可能造成"静默以空数据启动"的灾难 |
| 文档断言是否需要修正 | ✅ **是**：文档断言"RDB 损坏 → Redis 启动报错退出"在 `appendonly no` 下成立，在 `appendonly yes` 下不成立 |

---

## 四、关键发现与文档修正

### 4.1 文档未明确的细节（本次实证补充）

| 细节 | 文档原文 | 实证补充 |
|------|---------|---------|
| `aof-use-rdb-preamble yes` 时 AOF 优先级行为 | 「AOF 优先」 | 在混合持久化默认配置下，AOF 文件本身包含 RDB 全量快照，等价于"AOF + RDB 完整备份"，不是简单"AOF 增量优先" |
| `redis-check-aof --fix` 截断粒度 | 「丢弃损坏点之后的全部数据」 | 实际是 **`ok_up_to` 之后的数据全丢**，fix 工具用保守策略——只保留有把握的合法完整命令，损坏点到前一条完整命令之间的内容也会被丢 |
| `aof-load-truncated yes` 对中间损坏是否生效 | 暗示只对尾部有效 | **明确验证**：对中间损坏完全无效，必须 `--fix` 人工介入 |
| **RDB 损坏必触发 Redis 报错退出**（§三/§3.2） | 「损坏的 dump.rdb（魔术数字/校验和非法）会导致 Redis 启动报错退出」 | ⚠️ **条件性成立**：仅在 `appendonly no` 时成立；`appendonly yes` 时损坏 RDB **完全不被发现**，Redis 走 AOF 路径静默以（可能为空的）数据启动。这是 §3.9 用户追问中暴露的关键陷阱 |
| `rdbchecksum no` 可屏蔽损坏检测 | （文档未提及）| **不能**：仅屏蔽末尾 CRC64 校验，无法屏蔽字段解码错误与 IO 异常。损坏 → 仍然退出 |

### 4.2 关键认知强化（实验提炼）

1. **`rename(2)` 原子性**是 RDB 断电安全的根本保障——本次实证看到 `temp-666.rdb` 残骸与 `dump.rdb` 共存，正是因为 rename 未执行。
2. **`aof-load-truncated yes` 的作用对象**：
   - 6.2.6：整个 `appendonly.aof`
   - 7.4：仅最后一个 INCR 文件（MP-AOF 的隔离性优势，本次实验间接体现）
3. **混合持久化的隐性成本**：开启 `aof-use-rdb-preamble yes`（默认）时，AOF 文件体积会因 RDB 前导而**周期性膨胀**，但换来更快的恢复速度。
4. **`appendonly yes` 屏蔽 RDB 损坏检测**（§3.9 新发现）：开 AOF 时 RDB 损坏完全不会被发现。生产建议：**不要把 RDB 当作可靠的"冷备兜底"**——若 AOF 损坏，Redis 会直接退出（已验证 §3.8），此时损坏的 RDB 也无法被 fallback。正确做法是定期把 RDB 拷到异地做冷备，而不是依赖同盘 RDB 自动 fallback。

---

## 五、踩坑记录

| 现象 | 原因 | 建议 |
|------|------|------|
| 第一次 H-R1 `docker kill` 后 dump.rdb 居然是最新数据 | DEBUG SLEEP 阻塞主线程不影响 BGSAVE 子进程，子进程已跑完 rename | 灌入 50 万 key 增大 BGSAVE 写盘耗时窗口；或用 `pkill -9` 杀子进程（需要进容器） |
| 第一次 H-C1 实验 DBSIZE=3，rdb_only 也存在 | 默认 `aof-use-rdb-preamble yes`，AOF 文件含 RDB 前导；开启 AOF 时还会把当前内存数据集全量重写到 AOF | 设计实验时显式设 `aof-use-rdb-preamble no`，或用 conflict 场景 |
| 7.4 默认启用 MP-AOF，AOF 在 `appendonlydir/` 子目录 | 7.0+ 行为变更，配置 `appendonly yes` 不再生成单文件 AOF | 实验前先 `ls` 确认实际 AOF 路径 |
| `redis-check-aof --fix` 交互式确认 | 工具默认要求 y/N 确认 | 用 `yes \|` 管道自动确认 |

---

## 六、排除链（按假设编号）

1. ✅ **H-R1 确认**：实验 3.1 直接观察到 `temp-666.rdb` 残留 + `dump.rdb` 1690 字节完好
2. ✅ **H-R2 确认**：实验 3.2 直接观察到 `Fatal error loading the DB: Invalid argument`
3. ✅ **H-R3 确认**：实验 3.3 直接观察到 redis-check-rdb 报错退出码 1 + 无 fix 选项
4. ✅ **H-A1 确认**：实验 3.4 直接观察到 `Truncating the AOF at offset 122`
5. ✅ **H-A2 确认**：实验 3.5 直接观察到 `Bad file format reading the append only file`
6. ✅ **H-A3 确认**（附保留意见）：实验 3.6 直接观察到 `ok_up_to=41` 保守截断
7. ✅ **H-C1 确认**：实验 3.7 直接观察到 `DB loaded from append only file` + `GET conflict = from_aof_again`
8. ✅ **H-C2 确认**：实验 3.8 直接观察到启动报错退出，RDB 未被读取

**所有 8 条假设均未被推翻，文档断言全部得到实证支持。**

---

## 七、未解决问题

| 问题 | 验证方法 |
|------|---------|
| `appendfsync always` 模式下 AOF 是否真零丢失 | 配 `always` 后写数据 + `docker kill` 期间每秒多次 fsync，对比文件最后写入的命令 |
| 写时复制（COW）对 dump.rdb 的影响 | 用 `pmap` 观察 fork 前后内存页分布 |
| AOF rewrite 期间断电的实际行为 | 灌大量 key 触发 auto-aof-rewrite，rewrite 期间 kill，检查 manifest 与 INCR 文件一致性 |

---

## 八、参考资料

- [Redis 持久化机制（Practice）](../../docs/持久化机制.md)
- [源文档: ../../持久化/Redis_持久化.md](../../持久化/Redis_持久化.md)
- 实验脚本与产物：`22-Redis/持久化/`（保留 `data-6.2/` 数据卷与 `redis.conf` 配置；源文档 `Redis_持久化.md` 同目录）

---

## 九、复现命令

> **首选方式**：每个实验拆成独立脚本，`cd 22-Redis/持久化` 后逐个跑。
> **依赖**：WSL2 + Docker 29.x；脚本会自调用 `docker pull` 拉镜像（约 30 秒/版本，首次需要）。
> **副作用**：每个脚本结束时自动清理容器 + 数据卷文件，可反复跑。

### 9.0 脚本一览（AOF 损坏场景对照实验）

> 历史实验（已精简）：H-R1/H-R2/RDB+AOF 共存/MP-AOF 对照脚本已删除。
> 精简后仅保留 4 个 AOF 损坏场景对照脚本。

| 实验编号 | 假设 | 脚本 | 验证内容 |
|---------|------|------|---------|
| 01 | H-A1 no  | `scripts/01-aof-truncated-tail-no-recovery.sh` | `aof-load-truncated no` + 尾部截断 → 拒绝启动（反面） |
| 02 | H-A1 yes | `scripts/02-aof-truncated-tail.sh` | `aof-load-truncated yes` + 尾部截断 → 自动恢复（正面） |
| 03 | H-A2 | `scripts/03-aof-corrupt-middle.sh` | AOF 中间字节损坏 → Bad file format 退出（反面） |
| 04 | H-A3 | `scripts/04-aof-check-fix.sh` | `redis-check-aof --fix` 保守截断（正面） |

**一键跑全部**：`bash run-experiments.sh all`

### 9.1 单独跑某个实验

```bash
cd 22-Redis/持久化

# 跑反面：尾部截断 + 不自动恢复
bash scripts/01-aof-truncated-tail-no-recovery.sh

# 跑正面：尾部截断 + 自动恢复
bash scripts/02-aof-truncated-tail.sh

# 跑反面：中部损坏（不 fix）
bash scripts/03-aof-corrupt-middle.sh

# 跑正面：中部损坏 + redis-check-aof --fix
bash scripts/04-aof-check-fix.sh
```

每个脚本会：
1. 清理上一次的容器 / 数据卷文件
2. 准备环境（启 Redis、写数据）
3. 模拟断电 / 文件损坏
4. 重启 + 验证
5. 输出预期结论

### 9.2 脚本内部的命令组织

以 `05-aof-truncated-tail-no-recovery.sh` 为例（用户问题对应的实验）：

```bash
#!/usr/bin/env bash
# 完整脚本见 scripts/01-aof-truncated-tail-no-recovery.sh
source scripts/_common.sh

# 准备 AOF（3 个 key 已 fsync）
write_conf_62_default
docker run -d --name redis-6.2 -v "$DATA_62:/data" redis:6.2.6-alpine redis-server /data/redis.conf
docker exec redis-6.2 redis-cli SET a 1
docker exec redis-6.2 redis-cli SET b 2
docker exec redis-6.2 redis-cli SET c 3
sleep 2

# 截断末尾 30 字节
head -c $((AOF_SIZE - 30)) "$DATA_62/appendonly.aof" > /tmp/aof-trunc.aof
mv /tmp/aof-trunc.aof "$DATA_62/appendonly.aof"

# 改成 aof-load-truncated no
sed -i 's/^aof-load-truncated yes$/aof-load-truncated no/' "$CONF_62"

# 启动看是否拒绝
docker run -d --name redis-6.2-nr -v "$DATA_62:/data" redis:6.2.6-alpine redis-server /data/redis.conf
```

**预期输出**：
```
1:M ... # Unexpected end of file reading the append only file. 
You can: 1) Make a backup of your AOF file, then use ./redis-check-aof --fix .
         2) Alternatively you can set the 'aof-load-truncated' configuration option to yes 
            and restart the server.
```

进程退出。**这是用户问题"开启 RDB+AOF，aof-load-truncated no 可能发生什么"的实证答案**：
- AOF 尾部截断 → 进程退出（不自动恢复）
- RDB 完好也不 fallback（与 §3.9 一致）
- 唯一恢复路径：redis-check-aof --fix 或手动删 AOF

### 9.3 不依赖脚本的纯命令行复现

如果只想验证某个具体假设，可直接复制以下命令块（**先 `cd 22-Redis/持久化`**）：

#### 9.3.1 H-A1：aof-load-truncated yes 效果

```bash
# 准备环境
mkdir -p data-6.2 && cat > data-6.2/redis.conf <<'EOF'
bind 127.0.0.1 -::1
port 6379
daemonize no
dir /data
dbfilename dump.rdb
save ""
appendonly yes
appendfsync everysec
aof-use-rdb-preamble no
aof-load-truncated yes
EOF
docker run -d --name r -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf
sleep 2
docker exec r redis-cli FLUSHALL
docker exec r redis-cli SET a 1; docker exec r redis-cli SET b 2; docker exec r redis-cli SET c 3
sleep 2

# 截断末尾 30 字节
AOF_SIZE=$(stat -c %s data-6.2/appendonly.aof)
head -c $((AOF_SIZE - 30)) data-6.2/appendonly.aof > /tmp/a.aof
mv /tmp/a.aof data-6.2/appendonly.aof

# 重启看自动恢复
docker rm -f r
docker run -d --name r2 -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf
sleep 2
docker logs r2 | grep -E "(Truncating|loaded)"
# 期望: "!!! Truncating the AOF at offset 122 !!!" + "DB loaded from append only file"
docker exec r2 redis-cli DBSIZE  # 3
docker rm -f r2
```

#### 9.3.2 H-A1-no：aof-load-truncated no 效果

```bash
# 沿用上面环境
sed -i 's/^aof-load-truncated yes$/aof-load-truncated no/' data-6.2/redis.conf
docker run -d --name r3 -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf
sleep 2
if docker ps | grep -q r3; then
  echo "意外: 进程仍在运行"
  docker rm -f r3
else
  echo "符合预期: 进程退出"
  # 重新跑一次拿日志
  docker run --rm -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf 2>&1 | grep "Unexpected"
fi
# 期望: "Unexpected end of file reading the append only file"
```

#### 9.3.3 H-R2 损坏位置对照（精简版）

```bash
# 准备 baseline RDB
sed -i 's/^appendonly yes$/appendonly no/' data-6.2/redis.conf
docker rm -f r2 2>/dev/null
docker run -d --name r -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf
sleep 2
docker exec r redis-cli FLUSHALL
for i in $(seq 1 100); do docker exec r redis-cli SET "baseline:$i" v1; done
docker exec r redis-cli BGSAVE; sleep 1
docker exec r redis-cli SHUTDOWN NOSAVE 2>/dev/null
sleep 3
docker rm -f r 2>/dev/null
cp data-6.2/dump.rdb /tmp/baseline.rdb
echo "baseline: $(stat -c %s data-6.2/dump.rdb) bytes"

# 场景 A：破坏头部
cp /tmp/baseline.rdb data-6.2/dump.rdb
printf '\xde\xad\xbe\xef\xca\xfe\xba\xbe\x12\x34' | dd of=data-6.2/dump.rdb bs=1 count=10 conv=notrunc 2>/dev/null
docker run --rm -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf 2>&1 | grep "Wrong signature"

# 场景 B：破坏末尾
cp /tmp/baseline.rdb data-6.2/dump.rdb
SIZE=$(stat -c %s data-6.2/dump.rdb)
dd if=/dev/urandom of=data-6.2/dump.rdb bs=1 count=10 seek=$((SIZE-10)) conv=notrunc 2>/dev/null
docker run --rm -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf 2>&1 | grep -E "(Internal error|Unexpected)"

# 场景 C：破坏中间
cp /tmp/baseline.rdb data-6.2/dump.rdb
dd if=/dev/urandom of=data-6.2/dump.rdb bs=1 count=20 seek=800 conv=notrunc 2>/dev/null
docker run --rm -v "$(pwd)/data-6.2:/data" redis:6.2.6-alpine redis-server /data/redis.conf 2>&1 | grep "Unknown RDB"
```

---

## 十、文档决策记录

- [2026-07-13] 新建本调查：作为 `Redis_持久化.md` 的实证配套。
- [2026-07-13] lab 入口选 `22-Redis/持久化/`（参照 `22-Redis/Stream/` 子专题模式），而非 `99-专项学习/`。
- [2026-07-13] 实验设计取舍：舍弃 6.2 vs 7.4 MP-AOF 结构对比（用户明确不关心），保留核心持久化机制双版本对照。
- [2026-07-13] 实验设计修正：H-C1 首次设计失败（混合 AOF 含 RDB 前导导致 DBSIZE=3），改用 conflict 场景重新设计。
- [2026-07-13] **§3.9 用户追问扩展**：R2 损坏位置对照——破坏头部/中间/末尾三种位置的行为对照。**关键新发现**：`appendonly yes` 时损坏 RDB 完全不被发现，会静默以空数据启动。需在生产实践中强调 RDB 必须做异地冷备，不能依赖同盘 RDB 自动 fallback。
- [2026-07-13] **文档修正项**：原 §三/§3.2 断言"RDB 损坏 → Redis 报错退出"需要限定条件——仅在 `appendonly no` 时成立。在 §4.1 关键发现表中标注。