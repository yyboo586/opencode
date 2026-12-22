# trace-summary-bench

> 验证 rblogserver `/query/log/trace/slowest`（最近 30 天、按整条 trace 的
> e2e = max(span.end) - min(span.start) 取最慢 10 条）在 300 万 trace / 1500 万 span
> 规模下，现状实现与 summary 方案的差距。
>
> 只测 openGauss，不测 MySQL/TDSQL。结论只回传，不改 rblogserver 源码。

## 1. 结论速览

1. **summary 方案成立**：30 天窗口端到端 **26.6s → 1.2ms**（约 2 万倍）。前提是
   summary 上必须有 `(e2e_ns DESC, start_ns ASC)` 复合索引；没有索引时是 **2.34s**
   （仍快 10 倍，但已接近 3s 线）。
   **D1 实测（2026-10-31，3000 万 trace / 1.5 亿 span）：301.8s → 8.4ms（约 3.6 万倍）**，
   规模越大优势越大，见 `results/d1/`。
   **D2 实测（2026-11-01，1.5 亿 trace / 7.5 亿 span）：1,718s → 11.1ms（约 15.5 万倍）**，
   见 `results/d2/`。
2. **列存不值得**：粗排快 2.4 倍（10.3s vs 25.2s），但详情查询 **5.8s vs 0.6ms**（慢 8600 倍），
   端到端反而更差；且列存索引占 61% 体积，整体压缩只有 2.4 倍。
3. **不需要日 Top-N**：summary + 索引已经是亚毫秒级，日 Top-N 只多一份写放大和维护成本。
4. **D3 的 30 天原始 span 不可行**：行存 736GB、列存 301GB，都超过本机 295GB 可用盘；
   即便放得下，旧查询也要 ~44 分钟。
5. **附带修复一个语义问题**：旧接口的 `WHERE timestamp BETWEEN` 会把窗口外的 span 截掉，
   跨窗口边界的链 e2e 被低估（实测 10ms vs 真实 20 天+100ms）；summary 存的是全 span e2e。

## 2. 环境

| 项 | 值 |
|---|---|
| 容器 | `og-trace-bench`（专用，独立端口/数据卷，不碰 run-local 的 `opengauss`） |
| 镜像 | `opengauss:7.0.0-amd64`（7.0.0 x86_64） |
| 端口 | `127.0.0.1:15432` |
| 库 | `trace_bench`，兼容模式 **PG**（与现网 `rb_log` 一致） |
| 规格 | 8C / 12G，shared_buffers 1G，work_mem 64M，max_process_memory 4G |

> 兼容模式必须是 PG：A(Oracle) 模式下 `''` 等同 NULL，`parent_span_id=''` 的根 span 判定会失效。

启动/停止：

```bash
cd deploy && docker compose up -d
cd deploy && docker compose down
```

可移植开关（全部走环境变量，不写死）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `OG_IMAGE` | `opengauss:7.0.0` | 必须是 amd64 |
| `OG_PORT` | `15432` | 宿主端口 |
| `OG_CONTAINER` | `og-trace-bench` | 容器名 |
| `TRACEBENCH_DSN` | 由 `deploy/.env` 的 `GS_PASSWORD` + `127.0.0.1:15432/trace_bench` 拼装 | 直连已有实例时用它覆盖 |
| `TRACEBENCH_HOST` / `TRACEBENCH_PORT` | `127.0.0.1` / `15432` | 仅在不设 DSN 时生效 |

## 3. 数据模型

| 项 | 值 |
|---|---|
| trace | 3,000,000（30 天 × **10 万/天**，与本地存量 399 万同量级） |
| span | 15,000,000（5 span/trace，即 **50 万 span/天**） |
| summary | 3,000,000 行（由同一份 span 聚合） |
| 时间范围 | 2026-09-30 00:00 UTC ~ 2026-10-30 00:00 UTC |
| 时长分布 | 1ms ~ 1s 重尾（r² 分布） |
| 异步 span | 每 5 条 trace 的第 5 个 span 晚于根 span 20%，使 e2e > 根时长 |

schema：

| schema | 内容 |
|---|---|
| `r` | `rb_trace` 行存（生产 22 列 + 30 日分区 + PK/UNIQUE + 2 索引，GLOBAL） |
| `c` | `rb_trace` 列存（`ORIENTATION=COLUMN`，只 RANGE 分区，PK/UNIQUE 含分区键，索引 LOCAL） |
| `s` | `rb_trace_summary` 行存（`trace_id` PK，`start_ns/end_ns/root_ts_ms/e2e_ns`） |
| `t_r` / `t_c` | T0 正确性用的同构小表 |

## 4. 两个接口

| 接口 | 粗排 | 详情 |
|---|---|---|
| `GET /query/log/trace/slowest` | `rb_trace` 全 span `GROUP BY trace_id` | `trace_id IN (...)` 取 10 条链 |
| `GET /query/log/trace/slowest-v2` | `rb_trace_summary` 按 e2e 排序 `LIMIT 10` | 同上 |

两者返回同一份 JSON，`timing_us` 里分别记录 coarse / detail / total。

## 5. 运行

### 5.1 新环境首次（原生 Ubuntu + docker）

```bash
# 1) 起库（镜像必须是 amd64；某些源上 opengauss:7.0.0 是 arm64）
cp deploy/.env.example deploy/.env          # 按需改 OG_IMAGE / OG_PORT / GS_PASSWORD
docker pull --platform linux/amd64 opengauss:7.0.0
cd deploy && docker compose up -d && cd ..

# 2) 编译（Go 1.25；依赖在 go.sum，已联网或已有模块缓存）
mkdir -p bin
for c in gen write verify bench serve probe schema report; do go build -o bin/$c ./cmd/$c; done
```

### 5.2 一键跑

```bash
./run.sh t0          # 10 万 trace / 50 万 span，约 5-8 分钟（练手 + 对账）
./run.sh d0          # 300 万 trace / 1500 万 span / 30 天，与本地存量同量级（新机约 20 分钟）
./run.sh d1          # 3000 万 trace / 1.5 亿 span / 30 天，约 2.5 小时（只跑行存）
VARIANT=r ./run.sh d2 # 1.5 亿 trace / 7.5 亿 span / 30 天，约 9-11 小时（需 ~510 GB 盘，QUICK=1）
VARIANT=both ./run.sh d1   # 再加上列存，约 4-5 小时
QUICK=1 ./run.sh d1        # 大档位查询只跑 1 次（不做 warmup）
SKIP_LOAD=1 ./run.sh d1    # 复用已灌好的 span，只重跑对账/计时
```

`run.sh` 依次执行：预检 → 建表（无索引）→ **写入吞吐（干净实例，先测）** → 灌数 →
建索引 → 回填 summary → 对账 → 查询对比（无 e2e 索引）→ 建 e2e 索引复测 → 汇总。
结果落在 `results/<tier>/*.json`，日志 `results/<tier>/run-*.log`。

> 写入吞吐放在大灌数之前测：灌完后 autovacuum/checkpoint 会干扰，实测同一 batch
> 能从 13k span/s 掉到 1.2k span/s。

### 5.3 档位与容量

按实测 491 B/span（行存，含索引）、201 B/span（列存）、291 B/trace（summary）：

| 档 | trace/天 | 30 天 span | 行存 | 列存 | summary | 300GB 盘 | 预计耗时 |
|---|---|---|---|---|---|---|---|
| D0 | 10 万 | 1500 万 | 7 GB | 3 GB | 0.8 GB | ✅ | 实测 ~1 小时 |
| **D1** | **100 万** | **1.5 亿** | **74 GB** | **30 GB** | **9 GB** | ✅ | 行存 ~2.5h，R+C ~4.5h |
| D2 | 500 万 | 7.5 亿 | 368 GB | 151 GB | 44 GB | ❌ | — |
| D3 | 1000 万 | 15 亿 | 736 GB | 301 GB | 87 GB | ❌ | — |

> 峰值要额外留 WAL/临时文件（约 20–40GB）。`./bin/gen -estimate` 会先打印预估值。
> 2026-11-01 注：D2 的 ❌ 是旧机（295G 盘）口径；新机 743G 下 D2 行存可行且已完成实测
> （343+39 GB，全程 ~12.5h，`results/d2/`）；D3 新机也放不下（表数据 ~820 GB）。

### 5.4 分步（调试用）

```bash
# 建表：分区由 -base/-days 生成，不再硬编码日期
./bin/schema -variant r -schema r -days 30 -part tables -apply
./bin/schema -variant summary -schema s -part tables -apply

# 造数（服务端 INSERT…SELECT，不走客户端；-estimate 先看磁盘）
./bin/gen -estimate -traces 30000000 -days 30 -schema r
./bin/gen -schema r -traces 30000000 -chunk 250000 -days 30 -analyze=false

# 建索引
./bin/schema -variant r -schema r -part indexes -apply

# summary 回填（按天聚合，幂等 UPSERT）
./bin/gen -schema r -traces 0 -summary -days 30
./bin/schema -variant summary -schema s -part indexes -apply
./bin/schema -variant summary -schema s -part e2e -apply   # 需要时再建

# 对账 / 计时 / 两个接口
./bin/verify -schema r -mode d1
./bin/bench -variant r -windows 10,20,30 -quick -e2e-index -out results/bench-r.json
./bin/serve -variant r -addr :18080 -e2e-index &
curl 'http://127.0.0.1:18080/query/log/trace/slowest?windowDays=30&limit=10'
curl 'http://127.0.0.1:18080/query/log/trace/slowest-v2?windowDays=30&limit=10'
```

## 6. 结果

> 全部实测，除标注“外推”的项。查询耗时取 3 次中位数（warmup 1 次；D1 为 QUICK 单次）。
> **两代机器**：下方两表数值来自旧机 8C / 12G WSL（原始数据 `results/d0-wsl/`）；
> 2026-10-31 新机（AMD R5 5600G 6C12T / 30G / nvme，硬件档案 `results/host/host-20261031/`）
> 复测 D0 并首测 D1，见“新机实测”表与 `results/d0/`、`results/d1/` 的 README。
> **缓存敏感**（旧机）：30 天 A 在同一份数据上实测 26.5–38.0s；本机 12G 内存跑完 1500 万行后
> swap 常驻 5–6G，重跑会明显变慢，上表取数据刚灌完、缓存较热时的值。

汇总表（30 天窗口，Top-10）：

| 档位 | 变体 | 数据量 | 写入吞吐（batch 1000） | 实际磁盘 | 旧查询 | 新查询 | 详情 | 正确性 |
|---|---|---|---|---|---|---|---|---|
| 本地 D0（实测） | R 行存 | 300 万 trace / 1500 万 span（10 万 trace/天） | 13,061 span/s | 7.0 GB + summary 0.8 GB | 26.6s | **1.2ms** | 0.6ms | 全过 |
| 本地 D0（实测） | C 列存 | 1500 万 span（10 万 trace/天） | 9,717 span/s | 2.9 GB + summary 0.8 GB | 10.3s | 5.7s（0.6ms 粗排 + 5.7s 详情） | 5.7s | 全过 |
| D1（已实测，新机行存） | R | 1.5 亿 span | 14,613 span/s | 68.6 GB + summary 7.7 GB | **301.8s** | **8.4ms** | 4.8ms | 全过 |
| **D2（已实测，新机行存）** | R | 7.5 亿 span | 15,503 span/s | 343 GB + summary 38.7 GB | **1,718~1,754s** | **11.1ms** | 3.1~7.9ms | 全过 |
| D1（外推，列存） | C | 1.5 亿 span | — | 30 GB | — | — | — | 未实测 |
| D2（外推，列存） | C | 7.5 亿 span | — | 151 GB | — | — | — | 未实测 |
| D3（外推） | R / C | 15 亿 span | — | 736 GB / 301 GB | ~2660s | <1ms | 同量级 | 新机盘也放不下（表数据 ~820 GB） |

新机实测汇总（host-20261031，2026-10-31/11-01，行存；结果档案 `results/d0/`、`results/d1/`、`results/d2/`）：

| 档位 | 数据量 | 旧查询 30d | 新查询 30d（e2e 索引） | 详情 | summary 回填 | 正确性 |
|---|---|---|---|---|---|---|
| D0 | 300 万 trace / 1500 万 span | 18.8~18.9s | **0.7ms** | 0.4~0.6ms | 1m20s | 4/4 + 守卫 |
| D1 | 3000 万 trace / 1.5 亿 span | **301.8s** | **8.4ms** | 4.8ms | 24m04s | 4/4 + 守卫 |
| D2 | 1.5 亿 trace / 7.5 亿 span | **1,718~1,754s** | **11.1ms** | 3.1~7.9ms | 4h57m | 4/4 + 守卫 |

### 6.1 查询（30 天窗口，Top-10）

| 变体 | 粗排 A（全 span） | 粗排 B（summary 无 e2e 索引） | 粗排 B（e2e 复合索引） | 详情 10×5 | 端到端 A | 端到端 B（有索引） |
|---|---|---|---|---|---|---|
| **R 行存** | 26.6s（区间 26.5–38s） | 2.34s | **0.6ms** | 0.6ms | 26.6s | **1.2ms** |
| **C 列存** | 10.3–12.2s | 2.36s（同一 summary） | 0.6ms（同一 summary） | **5.70s** | 16.1s | 5.70s |

窗口缩放（R）：

| 窗口 | span 行数 | A 粗排 | B 粗排（无索引） | B 粗排（有索引） |
|---|---|---|---|---|
| 10 天 | 500 万 | 5.14s | 0.74s | 0.6ms |
| 20 天 | 1000 万 | 17.0s | 1.56s | 0.6ms |
| 30 天 | 1500 万 | 26.6s | 2.34s | 0.6ms |

HTTP 端到端（R，30 天，同一进程）：

| 接口 | 耗时 | coarse / detail |
|---|---|---|
| `/query/log/trace/slowest` | 26.83s | 26.82s / 3.2ms |
| `/query/log/trace/slowest-v2` | **3.6ms** | 2.1ms / 1.0ms |

两个接口返回的 Top-10（trace_id + e2e）**完全一致**。

### 6.2 磁盘

| 表 | 实际占用 | 每行 | 说明 |
|---|---|---|---|
| `r.rb_trace` | 7031 MB | 491 B/span | 1500 万 span，含 4 索引 |
| `c.rb_trace` | 2875 MB | 201 B/span | 压缩 2.4x；索引占 1760MB（61%） |
| `s.rb_trace_summary` | 678 MB | 237 B/trace | 2 索引（pkey + root_ts） |
| `s.rb_trace_summary` + e2e 索引 | 833 MB | 291 B/trace | 5 索引，查询用的形态 |

#### 6.2.1 一条 span 的 ~489 B 都花在哪（2026-11-01 补，D1/D2 同构）

真实样例（生产同构 22 列，`SELECT * FROM r.rb_trace LIMIT 1`）：

```text
id=1  timestamp=1790812800190  tenant_id='tenant-bench'  user_id='user-001'
trace_id='c4ca4238-a0b9-4382-8dcc-509a6f75849b'   span_id='c4ca4238-…'（root 与 trace 同值）
parent_span_id=''  name='root'  status=2
start_ns=1790812800000000000  end_ns=1790812800190887680  cost_ns=190887649  timeout_ms=0
operation='op-01'  resource_type='device'  resource_id='dev-00001'
state_before/after='online'  error_code=''  method='POST'  code=200  route='/api/v1/bench'
```

| 部分 | 构成 | 字节 |
|---|---|---|
| 行存本体 | 8 数值列 62B + 3 个文本 UUID 72~108B + 11 个短文本 ~74B + 行头/8B 对齐 ~35B | **~270** |
| 4 棵 B 树索引 | PK(id,ts) ~36 + UNIQUE(span_id,ts) ~64 + idx_trace_id ~56 + idx_status_time ~32 | **~190（39%）** |
| 页填充率/上层节点 | — | ~25 |
| 合计 | | **489~491** |

三个根源：① 三个 UUID 全按 VARCHAR(36) 文本存（二进制只需 16B）；② UUID 被索引再复制
（每行至少 3 份，root 行 span_id 与 trace_id 同值再存一遍）；③ 索引吃掉 39%——行存常态，
也是 §7.1 列存“索引占 61%、压缩被吃掉”的同一根源。对照：同一条 trace 明细 5×489=2,445B，
summary 一行（含 5 索引摊薄）265B，只有明细的 **11%**。

### 6.3 写入（单分区到达，含同事务 summary UPSERT）

| batch | 行存 span/s | 列存 span/s |
|---|---|---|
| 10 | 1,575 | 200 |
| 100 | 10,965 | 1,779 |
| 1000 | 13,061 | 9,717 |

> 列存 batch=1000 能追到行存的 74%；但 batch=10 只有 1/8。
> 若一批 span 跨 30 个日分区（回填场景），列存会掉到 **147 span/s**。
> 口径注（2026-10-31）：此处 summary 侧仅 pkey，未含 root_ts/end_ns/e2e 复合索引的
> 增量维护成本，详见 §7.2 修正。

### 6.4 正确性

| 项 | 结果 |
|---|---|
| T0 用例（10 项） | 全过：抽样 e2e、root_ts、根 span 晚到、异步 span 晚到、重复批次不漂移、100 span/20 trace 只产生 20 行 upsert、R/C 逐字段一致 |
| D1 抽样 1000 条 e2e | 0 差异 |
| D1 抽样 1000 条 root_ts_ms | 0 差异 |
| R/C 同源抽样 | 0 差异 |
| A/B Top-10 | 完全一致 |
| 跨窗口边界链 | A 10ms vs B 20 天+100ms（A 截断，B 正确） |

### 6.5 外推到生产档位

旧查询耗时与扫描 span 行数近似线性（15M→26.6s，即 ~1.77μs/span）：

| 档位 | 30 天 span | 旧查询 | 行存磁盘 | 列存磁盘 |
|---|---|---|---|---|
| 本地 D0 | 1500 万 | 26.6s（旧机实测）/ 18.8s（新机实测） | 7.0 GB | 2.9 GB |
| D1 | 1.5 亿 | **301.8s（新机实测）**；旧机口径线性外推 ~266s | **68.6 GB（实测）** | 30 GB |
| D2 | 7.5 亿 | **1,718s（新机实测）**；旧机口径外推 ~1330s | **343 GB（实测）** | 151 GB |
| D3 | 15 亿 | 按 2.29 μs/span 外推 ~2870s | 表数据 ~820 GB，新机放不下 | 301 GB |

新查询（summary + 复合索引）30 天窗口：D0 **0.7ms**、D1 **8.4ms**、D2 **11.1ms**（粗排 8.0ms +
详情 3.1ms），与 span 总行数基本解耦；但索引体积线性增长：D3 的 3 亿行 summary ≈ 87GB（其中 e2e 索引约 9GB）。

> 超线性注：A 粗排每 span 代价 D0 1.25μs → D1 2.01μs → D2 2.29μs——表超出页缓存后全扫走盘。
> D1→D2 为 5 倍数据 5.7 倍时间；D2 的 summary 回填超线性更明显（线性 ~2h，实际 4h57m，
> 每日聚合 2500 万 span 排序外溢），存量重刷场景需按天并行或调大 work_mem。

## 7. 结论

### 7.1 列存是否值得

**不值得，对这条链路是净损失。**

- 收益：粗排扫描 4 列，列存 10.3s vs 行存 25.2s（2.4x）；磁盘 2.9GB vs 7.0GB（2.4x）。
- 代价：详情查询 `trace_id IN (...)` + `SELECT *` 必须走 31 个 LOCAL psort 索引分区并重组 22 列，
  10 条链 × 5 span 要 **5.7s**（行存 GLOBAL 索引 0.6ms）。
- 列存的索引占 1760MB（61%），压缩收益被索引吃掉；PK/UNIQUE 还必须含分区键。
- 结论：`rb_trace` **保持行存**。列存只适合“只扫少量列、不做点查回表”的场景。

### 7.2 summary 是否够

**够，但必须建对索引。**

- 无 e2e 索引：2.34s/30 天，快 10 倍但仍逼近 3s 线（全表排序 300 万行）。
- `(e2e_ns DESC, start_ns ASC)` 复合索引：**0.6ms**，端到端 1.2ms。
  单列 `(e2e_ns DESC)` 索引**不会被选中**（ORDER BY 第二列对不上，planner 仍选 Seq Scan + Sort）。
- 写入成本：summary 一次 upsert；batch 1000 时整体仍有 13k span/s（新机实测 15.3k，见 results/d0）。
  **注意（2026-10-31 修正）**：该写吞吐测试的 summary 侧只建了 pkey，**未含** root_ts / end_ns /
  e2e 复合索引的增量维护成本，"e2e 索引维护可接受"此前表述过强；考虑 summary upsert 频率仅为
  span 的 1/5（5 span/trace），影响预计有限，生产增量路径真实成本**待验证**。
- 语义上比现状更正确：summary 存全 span e2e，不受窗口边界截断。
- **提速归因（2026-11-01 补，D1 30 天窗口乘法分解）**：A 301.8s → B 无索引 10.1s（**×30**，
  来自"数据面 span→trace + 聚合移到写路径"）→ B 有索引 3.6ms（**×2,800**，来自"预排序消
  Top-N 排序"）。**数据量缩小只贡献 30 倍、不是关键**——实锤：D2 的 B 无索引 50.5s，比 D0
  全量扫 span 的 A（18.8s）还慢 2.7 倍，不消除排序、数据再小也过不了线。方案精髓是
  "查询时排序 N 行 → 写路径顺手维护一棵有序树"，数据面缩小只是物化的副产品（且它是建索引的前提）。

### 7.3 是否需要日 Top-N

**不需要。**

summary + 复合索引已经是亚毫秒，日 Top-N 只能省掉一次索引扫描，却要多一张表、
一份写放大和一套日维护；在 30 天窗口下收益为零。

### 7.4 D3 的 30 天原始 span 是否可行

**不可行。**

- 行存 736GB、列存 301GB；旧机可用 295GB 放不下；新机 743G 可用盘同样放不下——
  D3 行存 + summary 表数据就要 ~820 GB，超过整机理论可用上限（~780 GB，清光一切），还没算 WAL。
- 就算磁盘够，旧查询按 D2 实测单行代价 2.29 μs/span 外推 15 亿 span ≈ 57 分钟，远超 3s。
- D2（7.5 亿 span）在新机磁盘可行（实测 343+39 GB）且已完成实测：旧查询 29 分钟，
  summary 11.1ms——越往上走越必须走 summary（2026-11-01 实测，`results/d2/`）。

### 7.5 对 rblogserver 的落地建议（不改代码，仅结论）

1. 新增 `rb_trace_summary`（**行存**），`trace_id` PK，`start_ns/end_ns/root_ts_ms/e2e_ns`。
2. 索引：`(e2e_ns DESC, start_ns ASC)` 必建；`root_ts_ms` 单列索引按需（窗口过滤用）。
3. 写入：同批按 trace_id 合并，span INSERT + summary UPSERT 同事务；
   不累加 span_count；`root_ts_ms` 用 NULL 表示本批没有根 span。
4. 查询：summary 选 Top-10 → 按 trace_id 取详情；窗口语义从“任意 span 落窗”改成“根 span 落窗”，
   并接受“e2e 不再被窗口截断”的行为变化。
5. 回填：按天聚合历史 span，实测 30 天 / 1500 万 span 约 2 分 44 秒；
   规模放大超线性——D1（1.5 亿 span）24m04s、D2（7.5 亿 span）4h57m（线性预估 ~2h），
   日聚合量大时排序外溢临时文件，存量重刷需按天并行或调大 work_mem（见 results/d2）。

### 7.6 已评估并否决的优化方向

- **明细表列存**：见 §7.1，点查回表 5.7s vs 0.6ms，净损失。
- **summary 表列存（2026-11-01 分析否决，未实测）**：列存适合"宽表、少列扫描、文本压缩"，
  summary 是"5 列窄表、B 粗排取 10 条几乎读整行、trace_id 点查跳板、高频单行 UPSERT
  （LEAST/GREATEST 合并语义）"——列存收益项一项不沾、短板项全中；关键资产
  `(e2e_ns DESC, start_ns ASC)` 有序 B 树在列存只有 LOCAL psort 且唯一索引受限，性质未必
  能平移；体积收益可忽略（summary 本来只有明细 11%，重尾随机 BIGINT + 随机 UUID 压缩率差，
  D2 全省 ~20GB，对着 343GB 明细是零头）。若未来新增分析型查询（e2e 分布 p95、慢链热力图），
  建独立列存分析副本，不复用线上 summary。
- **日 Top-N**：见 §7.3，30 天窗口下收益为零。

### 7.7 2s 查询预算下的容量上限（解析推算，未实测）

**规模维度撞不到墙**：B 粗排代价 ≈ O(树深 + 跳过条目数)，与总行数近似无关——D0→D2 数据
50 倍，粗排 0.3ms → 8.0ms；外推 D3（3 亿 summary 行）仍为 10~30ms 量级，2s 预算余量 >60x。
规模维度真正的墙是磁盘（D3 明细 736GB 放不下），不是查询。

**真正的上限在窗口宽度**：B 按序扫描时每条候选要回表核对 `root_ts_ms`，窗口越窄、慢链在
时间里越稀，跳过的条目越多：

```text
需检查条目数 ≈ 10 ÷ (窗口 / 30 天)     # 慢链时间均匀分布假设
```

| 窗口（D2 规模，1.5 亿 trace/30 天） | 需检查条目 | 热缓存 ~30μs/条 | 冷缓存 ~200μs/条 |
|---|---|---|---|
| 10 天（本轮实测） | ~30 | ≪1ms | ms 级 |
| 1 小时 | 7,200 | ~0.2s | ~1.4s（贴线） |
| 10 分钟 | 43,200 | ~1.3s（贴线） | ~8.6s（超时） |
| 1 分钟 | 432,000 | ~13s（超时） | 超时 |

结论：**2s 预算下 30 天级窗口无规模上限（磁盘先到）；分钟级窄窗口才需要优化**——届时把
索引前导列改为 `(root_ts_ms, e2e_ns DESC, start_ns ASC)`（窗口过滤走索引前缀，跳条目成本
归零），或将 root_ts_ms 纳入索引键消回表（openGauss 对 INCLUDE 的支持需先验证）。
本节为推算，窄窗口场景未实测；真实流量慢链常集中于高峰时段，对"高峰窗口"有利、对平峰略差。

## 8. 踩坑

1. **兼容模式**：`trace_bench` 初始建成 A 模式，`parent_span_id=''` 被判成 NULL，
   `NOT NULL` 直接拒写、根 span 判定失效。现网 `rb_log` 是 PG 模式，实验库必须一致。
2. **镜像架构**：本地 `opengauss:7.0.0` tag 指向 arm64，在 amd64 宿主上会走模拟；
   已把现有 amd64 镜像重打为 `opengauss:7.0.0-amd64` 使用。
3. **列存跨分区写**：批内 span 落在 30 个日分区时（回填场景），列存掉到 147 span/s
   （每分区都要维护 LOCAL 索引）；单分区到达时 batch=1000 可到 9.7k span/s。
4. **列存索引**：PK/UNIQUE 必须 `ALTER TABLE ADD`，非唯一索引必须显式 `LOCAL`，
   `CREATE UNIQUE INDEX` 走 psort 不支持唯一。
5. **openGauss 的 `/` 不是整数除法**：`SELECT 7/2` 返回 `3.5`（double precision）。
   按天生成必须用 `div(t-1, perDay)`，否则小数部分会被乘成额外的一天
   （实测 30 天数据摊成 31 天，summary 少 1676 行）。
6. **`to_timestamp` 只用于排查**：仓内脚本一律 BIGINT 毫秒，时间在应用侧算。
7. **gen 静默塌缩（2026-10-31，已修）**：`spanInsertSQL` 签名含 `hi` 但 Sprintf 调用未传参，
   generate_series 上界误用 `dayFirst` → 每天 INSERT 只生成 1 条 trace（全库仅 150 span），
   无任何报错；对账 row_counts 只查内部一致性未查绝对量，未能拦截，首轮 D0 "全绿"但数据无效。
   修复：`hi` 补入参数表 + 上界改 `hi`；run.sh 新增 step 3.5 造数守卫（count(*) 对比预期，
   防同类静默塌缩）。另：迁移后 run.sh 丢执行位，`chmod +x` 解决。
