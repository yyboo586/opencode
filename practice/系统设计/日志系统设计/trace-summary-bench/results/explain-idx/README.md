# E1~E4：慢链 summary 索引扫描方式验证

> 目的：验证 rblogserver 落地 `rb_trace_summary` 前对索引扫描方式的假设——
> 「`(e2e_ns DESC, start_ns ASC)` 索引从 e2e 顶部扫、按 `root_ts_ms` 过滤、凑够 LIMIT 即停」，
> 并实测 `root_ts_ms` 前缀索引的适用边界（A/B 交叉点）。
>
> 本轮只做实验，不改 rblogserver 源码。结论只回传。

## 0. 结论速览

1. **E1 成立**：openGauss 上 `Index Scan using idx_summary_e2e` + `Filter(root_ts_ms)` + `Limit`，
   **无 Sort**；`Rows Removed by Filter` 就是跳过的条目数。
   1/10/100/1000 的 LIMIT 缩放为 0.42/0.35/0.79/4.96ms —— 早停成立，耗时随返回行数增长，与表总量无关。
2. **E2 成立**：窄窗口的代价是线性增长的「跳过条目」（30 分钟跳过 2,150 条 = 1.85ms）。
   但 openGauss 在窗口 ≤10 分钟时 **planner 放弃 A、改走 Seq Scan + Sort（≈270ms）**，
   即便强制 A 只需 4.6ms（10 分钟）/ 67.9ms（1 分钟）——这是 planner 估价失误，不是索引本身退化。
3. **E3 成立**：B（`root_ts_ms, e2e_ns DESC, start_ns`）只在窗口内行数很少时更快。
   10 万 trace/天、30 天保留下，实测交叉点：**openGauss ≈30 分钟，MySQL ≈3~4 小时**；
   1 天窗口 A 分别是 0.35~0.58ms / 0.24~0.29ms，B 是 27.7ms / 42ms —— **A 全面胜出**。
4. **E4 成立**：MySQL 8.0.30 上 A 全程被选中、无 filesort、早停有效；
   10 天 0.14~0.16ms、1 天 0.24~0.29ms、1 小时 7.7~9.6ms、10 分钟 83~112ms（warm）。
5. 对 rblogserver：**当前接口最小窗口 1 天，只需建 A**；B 的价值要等亚天窗口接口出现，
   且 openGauss 在亚天窗口下存在 planner 误选风险，届时要连同「强制计划/改写 SQL」一起评估。

## 1. 环境

| 项 | openGauss（E1~E3） | MySQL（E4） |
|---|---|---|
| 实例 | `og-trace-bench`，`opengauss:7.0.0-amd64`，127.0.0.1:15432 | `txsql`，`txsql-mysql:8.0.30`，127.0.0.1:3307 |
| 库/schema | `trace_bench` / `s` | `trace_bench_e4` |
| 行数 | 3,000,000（30 天 × 10 万/天） | 1,000,000（10 天 × 10 万/天） |
| 索引 | `idx_summary_e2e2 (e2e_ns DESC, start_ns)` | `idx_summary_e2e (e2e_ns DESC, start_ns ASC)` |
| 兼容模式 | PG | — |

数据只复用既有 D0 档，未重新灌数。测试前执行 `ANALYZE`；MySQL 造数用 6 层数字笛卡尔积
（`results/explain-idx/e4-mysql.json` 记录了生成口径）。

## 2. 工具

新增 `cmd/explain`（本轮唯一的代码改动）：

```bash
go build -o bin/explain ./cmd/explain
./bin/explain -label A -windows 720h,240h,24h -limits 10 -out results/explain-idx/e1-a.json
```

- 每条结果采集：`EXPLAIN (ANALYZE ON, BUFFERS ON)` 全文、`Total runtime`、是否出现 Sort、使用的索引、
  窗口内总行数、客户端中位耗时（warmup 1 + reps 3）；
- 可指定多个窗口与多个 LIMIT，用于 E1/E2；
- E3 通过外部换索引（drop/create）复跑同一个工具；
- MySQL 侧用 `EXPLAIN ANALYZE`（计划形状）+ `SET profiling=1; SHOW PROFILES`（warm 耗时，不含连接开销）。

## 3. E1：A 的扫描方式

SQL（与生产粗排同形）：

```sql
SELECT trace_id FROM s.rb_trace_summary
WHERE root_ts_ms BETWEEN $1 AND $2
ORDER BY e2e_ns DESC, start_ns ASC
LIMIT 10;
```

| 窗口 | 窗口内行数 | 跳过条目（Rows Removed） | 客户端中位 | 计划 |
|---|---|---|---|---|
| 30 天 | 3,000,000 | 0（全落在窗内） | 0.481ms | Index Scan A + Limit，无 Sort |
| 10 天 | 1,000,000 | 20 | 0.572ms | 同上 |
| 1 天 | 100,001 | 50 | 0.35~0.52ms | 同上 |

1 天窗口的完整计划：

```text
Limit  (actual time=0.024..0.146 rows=10 loops=1)
  ->  Index Scan using idx_summary_e2e2 on rb_trace_summary  (actual time=0.023..0.144 rows=10 loops=1)
        Filter: ((root_ts_ms >= 1793210400192) AND (root_ts_ms <= 1793296800192))
        Rows Removed by Filter: 50
        (Buffers: shared hit=43 read=20)
Total runtime: 0.182 ms
```

**判定**：从 e2e 顶部扫 60 条命中 10 条即停；无排序节点；假设成立。

## 4. E2：早停与「跳过条目」成本

### 4.1 LIMIT 缩放（1 天窗口）

| LIMIT | 跳过条目 | 客户端中位 |
|---|---|---|
| 1 | 5 | 0.416ms |
| 10 | 50 | 0.346ms |
| 100 | 500 | 0.785ms |
| 1000 | 5000 | 4.955ms |

耗时随返回行数线性增长、与 300 万总量无关 —— 早停成立。

### 4.2 窄窗口（A 可用时）

| 窗口 | 窗口内行数 | 跳过条目 | 客户端中位 |
|---|---|---|---|
| 6h | 33,334 | 164 | 0.504ms |
| 3h | 16,667 | 320 | 0.533ms |
| 1h | 5,556 | 920 | 0.757ms |
| 30m | 2,779 | 2,150 | 1.846ms |

### 4.3 窄窗口（planner 拐点）

| 窗口 | planner 选择 | 耗时 | 跳过/扫描量 |
|---|---|---|---|
| 10m | **Seq Scan + Sort** | 271.7ms | Removed 2,999,073 |
| 1m | Seq Scan + Sort | 268.1ms | Removed 2,999,907 |
| 10s | Seq Scan + Sort | 263.1ms | Removed 2,999,983 |

同一 10 分钟窗口，强制 A（`SET enable_seqscan=off`）：

```text
Limit  (actual time=0.246..4.570 rows=10)
  ->  Index Scan using idx_summary_e2e2  (actual time=0.245..4.566 rows=10)
        Rows Removed by Filter: 5354
Total runtime: 4.646 ms
```

1 分钟窗口强制 A：`Rows Removed 87,449`，`Total runtime 67.894ms`。

**结论**：A 本身在 10 分钟窗口仍只要 4.6ms，但 openGauss 估价 `201,764`（A）> `82,066`（Seq Scan），
选了 271ms 的计划 —— **窄窗口的风险不是索引退化，而是 planner 误选**。
MySQL 在 10 分钟窗口仍坚持用 A（83~112ms），没有这个问题。

## 5. E3：B 的适用边界与 A/B 交叉点

B = `(root_ts_ms, e2e_ns DESC, start_ns ASC)`。B 必须扫完窗口内全部行再排序（前缀列变化导致非全局 e2e 有序）。

### 5.1 openGauss

| 窗口 | A（客户端中位） | B（客户端中位 / 计划） |
|---|---|---|
| 30 天 | 0.481ms | 725ms（Seq Scan + Sort） |
| 1 天 | 0.35~0.52ms | 55.8ms（Bitmap Index + Sort；EXPLAIN 内 27.7ms） |
| 3h | 0.533ms | 10.36ms |
| 1h | 0.757ms | 3.11ms |
| 30m | 1.846ms | 1.90ms |
| 10m | planner 走 Seq Scan 271.7ms；强制 A 4.65ms | 0.741ms |
| 1m | planner 走 Seq Scan 268.1ms；强制 A 67.9ms | 0.349ms |

交叉点：**≈30 分钟**（30m 两者相等；更窄 B 胜，更宽 A 胜）。

### 5.2 MySQL（warm，profiling）

| 窗口 | A | B |
|---|---|---|
| 1 天 | 0.24~0.29ms | 42.0ms（EXPLAIN ANALYZE） |
| 6h | 1.8~4.5ms | 8.0ms |
| 3h | 5.1~6.7ms | 4.1ms |
| 1h | 7.7~9.6ms | 1.67ms |
| 30m | 22~33ms | 0.85ms |
| 10m | 83~112ms | 0.34ms |

交叉点：**≈3~4 小时**。MySQL 的 A 在窄窗口下变慢得更快（随机回表代价高），B 的区间扫描更占优。

### 5.3 交叉点会随数据量移动

A 的跳过条目数 ≈ `LIMIT × (保留期 / 窗口)`，与每天行数无关；B 的代价 ≈ `每天行数 × 窗口天数`。
因此**每天 trace 数越大，交叉点越向窄窗口移动**（B 更快变差）。
openGauss 在 10 万/天附近是 30 分钟，5 倍、50 倍数据量下会缩到十几分钟甚至几分钟。

## 6. E4：MySQL 8 方言确认

| 窗口 | 计划 | EXPLAIN ANALYZE | warm profiling | 索引扫描发出行数 |
|---|---|---|---|---|
| 10 天 | Index scan A，无 Sort | 0.283ms | 0.14~0.16ms | — |
| 1 天 | Index scan A，无 Sort | 0.858ms | 0.24~0.29ms | 97 |
| 1 小时 | Index scan A，无 Sort | 20.9ms | 7.7~9.6ms | 2,322 |
| 10 分钟 | Index scan A，无 Sort | 359ms | 83~112ms | 14,299 |

- `SHOW INDEX` 确认 `e2e_ns` 的 `Collation=D`（真正的降序索引）；
- 全部窗口都命中 `idx_summary_e2e`，**没有 filesort**；
- 索引扫描节点 `rows` 随窗口收窄增长（97 → 2,322 → 14,299），证明早停按需拉取；
- `EXPLAIN ANALYZE` 的耗时含 instrumentation，比 warm profiling 高 3~4 倍，报告以 profiling 为准。

## 7. 数据偏差与局限（必须一起读）

1. **合成数据的窗口末偏置**：生成器里 `root_ts_ms = span 结束时刻`，慢链耗时更长、结束更晚，
   因此高 e2e 的行天然向数据集末端聚集。实测跳过条目远小于均匀假设：

   | 窗口 | 均匀假设跳过 | 实测跳过 |
   |---|---|---|
   | 1 天 | 300 | 50 |
   | 1 小时 | 7,200 | 920 |
   | 10 分钟 | 43,200 | 5,354 |

   所以本文的窄窗口数字偏乐观。真实流量慢链常集中在高峰时段，对「高峰窗口」有利、平峰略差；
   评估亚天窗口时应按最坏分布（均匀或反向集中）再打一次折。
2. **规模**：openGauss 3M 行、MySQL 1M 行，不是 D1/D2 规模。A 的跳过条目数与规模无关，
   但单条回表成本会随表超出页缓存上升；B 的代价线性于每天行数。
3. **缓存**：全部为热缓存（重复 3~4 次取中位）；冷缓存下 A 的窄窗口会更差。
4. **openGauss planner 误选**只在 ≤10 分钟窗口出现，但说明「依赖 planner 自动选对」不可靠；
   若未来加亚天窗口，必须带 EXPLAIN 门禁或显式控制计划。
5. MySQL 侧只验证了 8.0.30（TDSQL）；TiDB 按既定口径暂缓。

## 8. 对 rblogserver 的落地结论

1. **只建 A**：`(e2e_ns DESC, start_ns ASC)`。当前接口 `window_days` 最小 1 天，
   在 1 天窗口 A 是亚毫秒，B 是几十毫秒。
2. **B 的触发条件写进 spec**：接口支持亚天窗口（或出现分钟级慢查询需求）时，
   先按目标数据量复测交叉点，再建 B；同时补 openGauss 的 EXPLAIN 门禁（≤10 分钟窗口有 planner 误选）。
3. **清理索引保留 `end_ns`**：与查询无关，供 maxlife 分批 DELETE 用。
4. 生产实现仍按上一轮方案：summary 非分区、同事务 upsert、分批 DELETE、SQL 脚本回填。

## 9. 文件与复现

| 文件 | 内容 |
|---|---|
| `cmd/explain/main.go` | 本轮新增的实验工具 |
| `results/explain-idx/e1-a.json` | A：30/10/1 天 |
| `results/explain-idx/e2-a-limits.json` | A：1 天窗口 LIMIT 1/10/100/1000 |
| `results/explain-idx/e2-a-narrow.json` | A：1h/10m/1m/10s（含 planner 拐点） |
| `results/explain-idx/e2-a-bracket.json` | A：6h/3h/30m |
| `results/explain-idx/e3-b.json` | B：30d/1d/1h/10m/1m |
| `results/explain-idx/e3-b-bracket.json` | B：3h/30m/5m |
| `results/explain-idx/e4-mysql.json` | MySQL 8：A/B 与 warm profiling |

复现：

```bash
cd trace-summary-bench
go build -o bin/explain ./cmd/explain
./bin/explain -label A -windows 720h,240h,24h -limits 10 -out results/explain-idx/e1-a.json
./bin/explain -label A-limit -windows 24h -limits 1,10,100,1000
./bin/explain -label A-narrow -windows 1h,10m,1m,10s
```

换索引用 gsql（openGauss）/ `ALTER TABLE`（MySQL），实验后已恢复 A + `end_ns` 两棵索引。
