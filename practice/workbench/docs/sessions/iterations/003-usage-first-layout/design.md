# 003 设计：用量优先的会话主界面

## 布局

单列表 + 时间切换，默认 `今日`：

```
┌ 会话浏览 ──────────────────────────────────────────────────────┐
│ [今日] [近7天] [全部]      今日 in 2.90M · out 651.7k · 872 次 · 6 会话 │
├────────────────────────────────────────────────────────────────┤
│ [仓库▾] [搜索…] [按消耗▾] [☐ 仅主会话]          [月份▾]（仅全部）│
├────────────────────────────────────────────────────────────────┤
│ 会话                                   今日 in     今日 out    最后活跃 │
│ Nacos 外置数据库密码安全传递方案         1.47M       227.3k      15:26   │
│   Deployment · deepseek-v4.1-flash · 267 次                            │
│ openGauss 7.0.0-RC3 升级至 LTS ...      491.9k      76.4k       14:58   │
│   Deployment · ... · 130 次                                            │
│ ↳ 子会话：xxx                           ...         ...         ...     │
└────────────────────────────────────────────────────────────────┘
```

- 时间切换同时控制汇总和每行数字；列头随范围变化（今日 in/out、近7天 in/out、累计 in/out）。
- 行：标题 + 运行中/sub 标记；副行仓库 · 模型 · 调用次数（sub 再带父会话标题）；右侧本期 in/out；最后活跃。
- directory/agent/msgs/cost 从主界面移除（详情页仍有 cost/msgs）。
- `月份` 下拉只在 `全部` 出现；今日/近7天不发送 month，API 也忽略它。
- 默认排序 `按消耗`（本期 input+output 降序），可切 `按最近`（time_updated 降序）。
- 运行中标记：`time_updated > time_idle` 且 10 分钟内有更新。`time_idle` 是最近一次 idle 时间戳，不是实时状态；静态判断，不轮询。

## 数据口径

| 项 | 口径 | 依据 |
|---|---|---|
| 今日 | 上海日历日 `[00:00, 次日 00:00)` | `internal/board/clock` 固定 +8 |
| 近7天 | 含今天在内的 7 个日历日 | 同上，`from = today-6d` |
| 本期 input | 范围内每条 assistant 消息 `data.tokens.input` 求和 | 不含 cache；`tokens.input` 是 provider 上报的非缓存输入 |
| 本期 output | `data.tokens.output` 求和 | 不含 reasoning；DeepSeek 实测 output=196 / reasoning=615 |
| reasoning | 汇总脚注“另计”，不并入 output | 用户拍板“只算 output” |
| 归属 | 按 assistant 消息 `time_created` 归日 | 一条消息一次调用 |
| 辅助请求 | 标题生成/摘要只进 `session.tokens_*`，本期不计 | 实测差 <1%；无法按日拆分 |
| 全部 | `session.tokens_input/output/reasoning` 累计 | opencode 维护的账单计数器，毫秒级 |
| 子会话 | 独立成行，默认显示；`top=1` 隐藏并同步从汇总剔除 | 用户拍板“独立成行” |
| 汇总 | 跟随 repo/q/top/month 过滤，是过滤后全集，不是当前页 | 页面展示的就是筛选结果 |

## API

`GET /api/sessions` 新增参数：

| 参数 | 取值 | 默认 | 说明 |
|---|---|---|---|
| `scope` | `all` / `today` / `7d` | `all` | 保持旧调用方行为；前端显式传 `today` |
| `sort` | `recent` / `usage` | `recent` | 前端显式传 `usage` |
| `month` | `YYYY-MM` | 空 | 仅 `all` 生效；period scope 忽略 |
| `top` | `1` | 空（显示子会话） | 与旧参数兼容 |

响应在原 `items`/`total` 基础上新增：

```json
{
  "total": 6,
  "period": { "scope": "today", "from": 1793030400000, "to": 1793116800000 },
  "summary": {
    "sessions": 6, "calls": 872,
    "input": 2896613, "output": 651666, "reasoning": 354749
  },
  "items": [{
    "id": "ses_...", "title": "...", "parent_id": "", "parent_title": "",
    "running": true,
    "usage": { "calls": 267, "input": 1467613, "output": 227314, "reasoning": 16352 }
  }]
}
```

- `summary.calls` 在 `all` 下省略（全库调用计数实测 5s；tokens 才是重点）。
- `usage` 对 `all` 是会话累计；对 `today/7d` 是范围内切片。
- `scope`/`sort` 非法 → 400；`month` 格式非法 → 400。
- 旧 `ListSessions` 保留原签名/行为（忽略 scope/sort），只给既有测试和旧调用方用。

## 查询实现

- v2：`session_message.type='assistant' AND time_created ∈ [from,to)`，先 `json_extract(data,'$.tokens')` 一次再拆 input/output/reasoning（CTE，避免整段 JSON 解析 3 次）。
- v1：只读 `session_message` 不存在的会话；用 `session_id IN (过滤后会话)` + `(session_id,time_created)` 索引，避免全表扫描。
- 只对过滤后的会话 ID 做范围聚合；repo/search 收窄后 7d 查询从 ~220ms 降到 ~30ms。
- `all` 不做消息扫描；分页后只为当前页批量补调用次数（v2/v1 分表，迁移会话只读 v2）。
- 父会话标题、运行中标记只对当前页补齐。

## 性能（真实库，2026-10-27）

| 请求 | 实测 |
|---|---|
| `scope=today` 热态 | ~45ms |
| `scope=7d` 热态 | ~220ms |
| `scope=7d&repo=Practice` | ~30ms |
| `scope=all` | ~42ms |
| 冷启动首次 | 0.4~1.1s（SQLite 页缓存未热 + modernc JSON 解析） |

近7天约 100MB assistant JSON，modernc 的 JSON 解析是主要成本；先接受，后续如需再加快照/日桶缓存。

## 决策表

| 决策 | 选择 | 理由 |
|---|---|---|
| 主界面布局 | B 单列表 + 时间切换 | 交互统一、改动可控；A 卡片/C 两栏被否 |
| 默认范围 | 今日有调用 | 直接回答“今天消耗多少”；7d/全部一键可达 |
| 每行数字 | 只显示本期 | 避免本期/累计两套数字混淆；累计仍在 `all` 视图 |
| output | 只算 `tokens.output` | 与 `opencode stats` 一致；reasoning 另计 |
| 子会话 | 独立成行、默认显示 | 用户要精细；`仅主会话` 可隐藏并从汇总剔除 |
| 全部口径 | `session.tokens_*` | 毫秒级；按消息全量扫 ~2s，不值 |
| 全部汇总调用数 | 不显示 | 全库调用计数 5s；当前页调用数仍显示 |
| 月份过滤 | 仅 `all` | 避免与今日/近7天两套时间条件打架 |
| 运行中 | `time_updated > time_idle` + 10min | `time_idle` 是时间戳不是实时标志；无轮询 |
| 原型 | 跳过 | 用户明确“直接实施”；三轮问答已拍板 |

## 被否方案

- **A 今日卡片 + 折叠全部**：消耗更突出，但卡片和表格两套渲染，改动大。
- **C 左右两栏（会话 + 消耗侧栏）**：桌面直观，但主栏变窄，移动端要堆叠。
- **每行同时显示本期 + 累计**：信息全，但两套数字容易混淆，用户选“只显示本期”。
- **缓存计入 input**：用户明确“不考虑缓存”；今日 cache read ~1.9 亿，会把 input 淹没。
- **按消息全量算 `all`**：口径统一但 ~2s；改用 session 累计。
- **全库调用计数进 `all` 汇总**：5s，砍掉。

## 变更记录

| 日期 | 触发 | 改动 |
|---|---|---|
| 2026-10-27 | 用户“直接实施” | 跳过原型审批，直接落生产代码；设计依据为对话三轮拍板（B / 今日默认 / output only / 子会话独立 / 排序可切） |
