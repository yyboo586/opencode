---
title: 查询接口优化设计草案（trace-service）
type: task
topic: trace-query-api
status: 已被取代
date: 2026-09-28
updated: 2026-11-04
repo: rblogserver
summary: 场景与口径已定，接口细节待拍板
superseded_by: tracking/日志与链路治理.md
---

# 查询接口优化设计草案（trace-service）

> 背景：链路追踪新形态（锚点删除 + node 合并）已部署验证，进入查询接口优化。
> 方法：先场景后接口。本草案 = 场景收敛 + 口径定义（error_kind 等）+ 接口形态 + 性能容量评估。
> 关联：全局 skill `rb-trace-analysis`。
> 状态：**草案（2026-09-28 更新）**。已定：接口集合（2 路由）、窗口参数形态（datetime + 7 天硬上限 + sort 分档）、性能结论（无需新增 DDL）。剩余待拍板见 §5.2。

## 0. 实测事实与设计目标（2026-09-28，117.175.150.62）

**数据量**
- 库内数据跨度约 4.5 天（09-24 起，首日 7 万；此后每日 ~67~76 万 span 行）；30 天窗口合计 2,918,180 行。
- 近 24h：761,092 span 行；status=2 共 15,461 条。
- **生产设计目标：100 万 span/天**（用户拍板）。

**失败信号分布**
- 最新 1,500 条 status=2 分类：`terminated … relation=False` 1,479（98.6%，业务未触发）；真异常 21（**一次 6 秒事故**：16:53:36–42，edge→ruleserver `grpc 连接未准备就绪`）；`relation=Failure` 0；status=3 = 0。
- 结论：**失败信号必须分类**，否则 99% 业务噪音淹没有效故障。

**性能实测（客户端观测，含网络；详见 §3.4）**
- slowest 1d = 1.10s；7d = 4.14s；30d = 4.16s（7d≈30d 因库内仅 4.5 天数据）；详情 traceId = 0.02s；列表 count(30d) = 2.33s。
- 聚合扫描速率 ~1.4µs/行；单笔 DB 操作 5s 硬兜底（`repoOpCtx`）→ 大窗口聚合存在超时风险。

**链路形态**
- 单闭环链 9 span（root/job/client/server/execute×2/publish/consume/return）；被拦消息 = 仅 root（无 device）。

## 1. 场景收敛（→ 三批接口）

| 批 | 场景 | 能力 |
|---|---|---|
| P1 | A1 变更验证（最新链）、B2 单链根因、C1 慢链巡检 | 链级摘要列表（时间/耗时排序）+ 详情增强 |
| P2 | B4 错误聚合、C2 失败/超时巡检 | `error_kind` 过滤（P1 接口的过滤维度） |
| P3 | B1 设备排障、D1 AI 取数 | 链摘要加 `device` 过滤；健康标注（缺根/孤儿） |

不在本草案范围：C3 画像/容量、C4 数据健康、E2 全量导出（维持 SQL/DB 工具）；D2 告警、D3 看板（潜在，后续评估）。

## 2. 口径定义（先定后写接口）

### 2.1 error_kind —— span 级派生维度（**不改 status 域、不落库**）

| error_kind | 判定（status + error_code） | 语义 |
|---|---|---|
| ok | status=1 | 正常 |
| aborted | status=2 且 `terminated at <node> relation=False` | 业务未触发（正常业务，非故障） |
| node_failure | status=2 且 `terminated at <node> relation=Failure` | 节点执行失败（真异常） |
| error | status=2 且其他 error_code | 异常（真故障） |
| timeout | status=3 | 客户端超时（预留，当前 0 条） |

- **兜底**：匹配不上 → `error`（宁可响，不静默）。
- **命名**：`error_kind`（禁用 `kind`——与 OTel SpanKind 撞名）。
- **依赖协议**：error_code 格式 `terminated at <nodeId> relation=<False|Failure>` 需协议化：rbruleserver 侧加格式测试防文案漂移；解析集中在 rblogserver 一处（前端/AI 不 parse 字符串）。
- 落地形态（可组合）：a) 仅过滤参数（契约零改动）；b) 响应派生字段 `errorKind`（proto 加字段）；c) 链摘要 `errorKindCounts` / `errorSpans[]`。

### 2.2 链级失败口径（不合成单值）

- 不提供"trace 成功/失败"单值；提供事实：`root.status`、各 `rulechain.execute` 的 error_kind、`errorSpans[]` 摘要。
- 失败查询 = **"已观测到失败"**（sound 但不完备——在途/悬垂不可见，见 2.3）。

### 2.3 在途 / 完整性

- 窗口改为显式 `start_time/end_time`（见 §3.1）；右边界是否默认留白（规避导出批 ≤5s 与消费延迟）为待定项（§5.2）。
- 悬垂（span 永不 End）永不入库 → 只能靠端侧超时兜底（status=3 已设计、未启用），另立 producer 议题。
- 完整性：缺根/孤儿标注放详情（P3）；链型期望表暂缓。

### 2.4 设备归属

- **任一 span 命中即算该设备的链**；摘要带 `devices[]`（链中涉及的设备集合）；根 span 作链身份，根缺失→标注。
- 效率：`resource_id` 无索引（候选索引见 §3.4）。
- 覆盖率缺口（producer 议题，另立）：被拦消息无 device；edge job/client span 无 device（logevent 有 device 可 join 兜底）。

### 2.5 "未完成"的口径修正（重要）

- 真"未完成"存在三个不可查/难查的硬边界：**在途**（秒级不可见）、**悬垂**（span 不 End，永不入库）、**缺尾**（需链型期望表，已暂缓）。
- 因此**不提供"未完成查询"**；对应查询需求由"失败分类"承接（`error_kind`）。
- 未来若要查"疑似缺尾"：需先建链型期望表（如 publish→return），归入健康面（P3+），另立议题。

## 3. 接口草案

### 3.0 接口集合（2 个）与需求映射（已决策）

**已决策（2026-09-28）：走 2 路由方案**——`summary`（链视角）+ `detail`（span 视角）；`/slowest` 功能并入 summary（`sort=cost`，`include=spans` 可平替），旧路由保留兼容。不拆 4 个独立接口（同一"链级聚合 + 过滤"查询的不同视图，拆开会产生 4 套校验/契约/分页逻辑）。

| 需求 | 落地 |
|---|---|
| 获取最慢的 Trace | summary `sort=cost`（吸收原 `/slowest`） |
| 获取失败的 Trace（原"未完成"，口径见 §2.5） | summary `error_kind=aborted,node_failure,error` |
| 获取设备最近 Trace | summary `device=X&sort=start&order=desc` |
| 获取 Trace 详情 | `GET /query/log/trace?traceId=`（`include=derived`） |
| （补充）最新链列表（变更验证场景） | summary `sort=start`（无需新接口） |

### 3.1 链级摘要列表（新，P1 核心）

```
GET /query/log/trace/summary
```

| 参数 | 类型 | 默认 | 说明 |
|---|---|---|---|
| start_time / end_time | string 或 int64 ms | — | 显式窗口：`YYYY-MM-DD HH:MM` 或纯日期（Asia/Shanghai，纯日期=当日 00:00 / 23:59:59.999）；值格式最终形态待定（§5.2）。与 `window_days` 兼容别名二选一（待定） |
| 窗口跨度 | — | — | **硬上限 7 天**（超出 400）；`sort=start` 可用满 7 天；`sort=cost` 暂限 **3 天**（rollup 后放开，见 §3.5） |
| sort | enum | start | `start`（链起点）/ `cost`（totalCost） |
| order | enum | desc | desc / asc |
| limit | int | 20 | [1,100] |
| min_cost_ms | int | — | 链 totalCost 下限（P1 可选） |
| device | string | — | resource_id 精确，任一命中（P3） |
| name | string | — | span 名，命中即算链（与 ListTrace 过滤对齐） |
| status | 多值 | — | 逗号分隔（1/2/3），与 ListTrace 对齐 |
| error_kind | 多值 | — | `aborted,node_failure,error,timeout`（P2） |
| with_total | bool | false | 默认不返回 total（count 成本高，见 §3.4） |

响应（草稿）：

```json
{
  "windowStartMs": 0, "windowEndMs": 0,
  "traces": [{
    "traceId": "…",
    "startTimeMs": 0, "endTimeMs": 0, "totalCost": 26,
    "spanCount": 9,
    "root": {"name": "emqx.exhook…", "status": "COMPLETED", "resourceId": "A…", "missing": false},
    "devices": ["A…", "C…"],
    "errorKindCounts": {"aborted": 0, "node_failure": 0, "error": 1, "timeout": 0},
    "errorSpans": [{"spanId": "…", "name": "rulego.send ruleserver", "errorKind": "error", "errorCode": "RuleServer - grpc 连接未准备就绪"}]
  }]
}
```

SQL 骨架（沿用 slowest 两步法；方言约束同现有 spec）：

```sql
-- 第一步：候选链（分区裁剪）
--   注意：sort=start 推荐"根子集"形态（免 GROUP BY/HAVING，见 §3.4 有界设计）；
--   下方为 sort=cost 的全量聚合形态。
SELECT trace_id,
       min(start_time_unix_nano) AS start_ns,
       max(end_time_unix_nano)   AS end_ns
FROM rb_trace
WHERE timestamp BETWEEN ? AND ?
  -- [AND resource_id = ?]                     -- device（P3）
  -- [AND status = 2 AND error_code LIKE …]     -- error_kind 预筛（P2）
GROUP BY trace_id
HAVING sum(CASE WHEN parent_span_id='' THEN 1 ELSE 0 END) > 0
ORDER BY (end_ns - start_ns) DESC   -- sort=cost；sort=start 时改为按 start_ns
LIMIT ?;
-- 第二步：WHERE trace_id IN (…) AND timestamp BETWEEN … 取回全链 span（带窗口约束走分区裁剪）
-- → 组装摘要；totalCost 从 spans 重算（与 slowest 口径一致：max(end)−min(start)）
```

- error_kind 预筛：`aborted` → `error_code LIKE 'terminated at %'`；`error` → `status=2 AND error_code NOT LIKE 'terminated at %'`；False/Failure 细分在取回后 Go 侧解析（单一解析器）。
- 排序语义：`sort=start` 按链起点（min start），不是 span end（修复"最新"语义错位）；跨窗链取全链（与 slowest 一致）。

### 3.2 单链详情（改造现有 `GET /query/log/trace?traceId=`）

- 默认行为不变（全 span 升序）；可选 `include=derived` 增加派生字段：
  - 顶层：`totalCost`、`longestSpan{spanId,name,costNs}`、`maxGapMs`、`rootMissing`、`orphanSpans[]`
  - 每条 span：`errorKind`（P2）
- 全部读取侧计算，不落库。

### 3.3 失败类查询（= 3.1/3.2 的过滤组合，P2）

- 链级：`/query/log/trace/summary?start_time=…&end_time=…&error_kind=error` → 真异常链（对照：24h 全量 status=2 有 15.4k，真异常仅 21 条 span）
- span 级：`/query/log/trace?status=2&error_kind=error`（现 ListTrace 加 `error_kind` 参数）

**统一校验风格**（沿用现有 spec）：越界 400、多值逗号分隔并 trim 首尾空格、参数命名绑定策略与现状一致（不引入新风格）。

### 3.4 性能与容量评估（2026-09-28 实测）

**实测（当前 4.5 天 / 292 万行）**

| 查询 | 实测 | 扫描量 |
|---|---|---|
| slowest 1d | 1.10s | ~76 万行 |
| slowest 7d / 30d | 4.14s / 4.16s | 292 万行（库内全部） |
| 详情（traceId） | 0.02s | `idx_trace_id` 命中 |
| 列表 count(30d) | 2.33s | 292 万行 |

**外推（按 ~1.4µs/行，1M span/天）**

| 查询类型 | 1 天 | 3 天 | 7 天 | 31 天 |
|---|---|---|---|---|
| 最新链（有界实现） | ms | ms~0.3s | ~1.1s | ~4.8s |
| 最慢链（全窗聚合，**无界**） | 1.4s | 4.2s | **~10s** | ~43s |
| count | 0.8s | 2.4s | 5.6s | 25s |

**DDL 结论：功能上无需新增**。现有：`idx_trace_id`（详情/回捞）、`idx_status_time`（失败过滤）、日分区（窗口裁剪）、PK/unique。
- 候选**性能**索引（待真机 EXPLAIN + 写入代价评估，§5.2）：`(resource_id, timestamp)`（设备查询）、`(parent_span_id, start_time_unix_nano)`（最新链排序；注意第二列是 start_time 而非 timestamp）。

**有界查询设计（从接口设计上解决超时，而非全局调大 `repoOpCtx`）**
- latest-N（`sort=start`、device 过滤）→ 根/设备子集 + `ORDER BY … LIMIT` 提前终止（分区 MergeAppend）→ 与窗口大小基本无关；
- cost 类天然无界 → rollup 前限窗 3 天；rollup 后走读模型提前终止（§3.5）；
- `total` 默认不做 count；fetch 步骤补窗口约束走分区裁剪；
- 保持 `repoOpCtx` 5s 全局安全网不动（调大会削弱写入/消费的故障快速退出）。

### 3.5 rollup（链摘要读模型）设计草案 —— 先设计不实施

- **目的**：把"每次查询对几百万 span 行 GROUP BY"换成"扫预先算好的链表"（~11 万行/天，30 天 330 万**窄行**）。
- **表草图**：`rb_trace_chain(trace_id, day, start_ms, end_ms, total_cost_ns, span_count, root_name, root_status, root_resource_id, device_ids, aborted_cnt, node_failure_cnt, error_cnt)`；按 day 分区；索引 `(day, total_cost_ns desc)`、`(day, start_ms desc)`。
- **构建方案**：① 日维护批聚合（推荐，简单：把"昨天分区"聚合进链表；导出延迟仅秒级，日边界安全）；② 消费侧增量 upsert（实时好，但半成品链/乱序/冲突复杂，不建议）。
- **查询拼装**：历史整天走 rollup + 今天/近期走实时聚合（Lambda 式）。
- **触发条件**：`sort=cost` 需要 >3 天窗口成为真实需求时立项；在此之前不实施。

### 3.6 异步导出（未来路线，未立项）

- **本质**：把重查询从同步接口搬到后台任务（不受 5s 交互预算约束）：`POST /query/log/trace/export`（同查询参数）→ 202 `{jobId}` → 后台执行 → `GET …/export/{jobId}` 状态 → `…/download` 下载产物。
- **产物**：JSONL（程序/AI 流水线）或 CSV（人工/Excel——Excel 只是它的一个消费形态）。
- **适用**：>7 天窗口、AI 批量取数（一次导出几百条链）、审计留档。
- **代价**：任务状态管理、产物存储与清理、并发控制。触发条件 = 出现 >7 天或批量导出的真实需求。

## 4. 分期

| 期 | 内容 | 覆盖场景 | 依赖 |
|---|---|---|---|
| P1 | 3.1（sort=start/cost）+ 3.2 派生 | A1 B2 C1 | 无口径争议 |
| P2 | error_kind（3.1 过滤 + 详情字段 + 2.1 协议化） | B4 C2 | error_kind 口径确认（§5.2） |
| P3 | 3.1 加 device 过滤 + 健康标注（缺根/孤儿） | B1 D1 | 设备语义已定（任一命中）+ 索引评估 |
| P2+/P3+ | rollup（§3.5）、异步导出（§3.6） | 大窗口/批量 | 需求触发（当前不实施） |

## 5. 已决策与待拍板

### 5.1 已决策（2026-09-28）

1. **接口集合**：2 路由（summary + detail），`/slowest` 并入 summary（旧路由保留兼容）。
2. **窗口参数**：改为显式 `start_time/end_time`（datetime，分钟粒度，Asia/Shanghai 语义），**硬上限 7 天**；上限按 sort 分档（start 7d / cost 3d 至 rollup）。
3. **性能结论**：无需新增 DDL（功能层面）；同步接口按"有界查询"设计；`repoOpCtx` 5s 保持不动。
4. **"未完成"口径**：不提供查询；由 error_kind 失败分类承接（§2.5）。
5. **rollup/异步导出**：先设计，不实施（需求触发）。

### 5.2 待拍板清单

1. 参数值格式：只收 `YYYY-MM-DD HH:MM` 字符串，还是同时收毫秒（与现有列表接口一致）？
2. 窗口必填，还是缺省 1 天（避免隐式漂移）？`window_days` 兼容别名去留？
3. `sort=cost` 的 3 天上限（rollup 前）确认？
4. `error_kind` 落地形态：仅过滤参数 a，还是加响应字段 b/c（动 proto 契约）？
5. 右边界是否默认留白？留几秒（0/5/30）？
6. 候选索引评估：`(resource_id, timestamp)`、`(parent_span_id, start_time_unix_nano)` + 真机 EXPLAIN——现在做还是 P3 前？
7. 实现流程：走 openspec change，还是"直接改 + 本地测"口径？

## 6. 验证 / 测试要点

- 分类器单测：样本字符串 fixture（False / Failure / 其他 / 空）。
- 协议防漂移：rbruleserver 侧加 `terminated at …` 格式测试。
- e2e：造 aborted 与 error 两类链，summary `error_kind` 过滤命中。
- 性能回归：1d/3d/7d 窗口的 P95 响应时间；cost 3 天上限的 400 分支。
- 数据回归软基线（环境相关）：24h 量级 aborted≈15.4k、真 error=21、timeout=0。

## 7. 关联与待办

- skill `rb-trace-analysis` 待补规则：`terminated … relation=False` = 正常业务（否则 AI 会把 15k 条业务中止报成异常）；skill 服务归属表 `edge.message.publish` 行已过时（等锚点粒度调整时一并更新）。
- openspec `specs/trace-service` 为现有接口契约来源，定稿后同步。
