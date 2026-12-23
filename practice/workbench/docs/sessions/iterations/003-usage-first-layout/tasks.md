# 003 任务清单

> 验收标准写死；跑不出来不算完成。

## 数据层

- [x] `store.Session` 增加 `Usage` / `ParentID` / `ParentTitle` / `Running`；`sessionUnion` 补 `tokens_reasoning`、`time_idle`。
  - 验收：v1 分支 `time_idle=0`，v2 读真实列；迁移会话只读 v2。
- [x] `SessionFilter` 增加 `Scope` / `Sort` / `From` / `To` / `Now`；新增 `ListSessionsPage` 返回 `items/total/summary/period`。
  - 验收：`ListSessions` 旧签名/行为不变，`Scope` 被忽略。
- [x] `today/7d` 按 `assistant.time_created ∈ [from,to)` 聚合；`all` 用 `session.tokens_*`。
  - 验收：迁移会话不双计；v1-only 会话可统计；repo/q/top 过滤后 summary 同步。
- [x] 当前页补父会话标题、批量调用次数、运行中标记。
  - 验收：`ses_v2_sub` 的 `parent_title` 正确；`time_updated > time_idle` + 10min 才 running。
- [x] 单测：`TestListSessionsPage_TodayUsagePerSession` / `..._AllUsesSessionTotals` / `..._TopOnlyAndSummaryFollowFilter` / `..._SortRecent` / `TestListSessions_IgnoresUsageFields`。
  - 验收：`go test ./internal/sessions/store` 全绿。

## API

- [x] `GET /api/sessions?scope=today|7d|all&sort=usage|recent`，响应新增 `summary` / `period` / 每项 `usage`。
  - 验收：`scope=today` summary input/output/reasoning 与 fixture 一致；`scope=all` 省略 `summary.calls`。
- [x] 非法 `scope`/`sort` → 400；period scope 忽略 `month`。
  - 验收：`TestAPI_Sessions_UsageAllAndBadParams` / `..._Usage7dAndFilters`。
- [x] `sessions/web.New` 注入 `Clock` 接口；main 传 board clock。
  - 验收：`go build ./...`；现有 web 测试改用 fake clock 后全绿。

## 前端

- [x] 主界面改为单列表 + `[今日][近7天][全部]`，默认今日。
  - 验收：首屏只显示今日有调用的会话；空态文案“今天还没有调用”。
- [x] 汇总条：本期 in/out、调用次数（全部省略）、会话数、reasoning 另计。
  - 验收：切换 scope/仓库/搜索/仅主会话，汇总同步变化。
- [x] 行：标题 + 运行中/sub 标记 + 副行仓库·模型·调用次数 + 本期 in/out + 最后活跃。
  - 验收：`fmtTokens` 支持 B/M/k；`fmtWhen` 今日只显时间，跨日显月/日 + 时间。
- [x] 排序默认“按消耗”，可切“按最近”；月份下拉只在“全部”。
  - 验收：切换后 offset 归零；`仅主会话` 默认不勾（显示 subagent）。
- [x] `node --check static/sessions/app.js`；无前端构建链。
  - 验收：语法检查通过。

## 验证

- [x] `go build ./...`、`go test ./internal/sessions/...` 全绿。
- [x] 真实库：今日/近7天/全部 API 返回结构正确，今日热态 ~45ms、近7天 ~220ms、全部 ~42ms。
- [x] 与 `opencode stats --days 0 --cost --json` 对账：input/output 差额为标题/摘要辅助请求 + 查询时间差，<1%。
- [x] 截图检查 today/all 两态（Chromium headless，1440px）。
- [x] 文档：本目录 + `docs/sessions/README.md` 数据源/API/交互要求 + `VISION.md` 迭代索引。
- [ ] 用户验收（待）。

## 命令

```bash
cd workbench
go test ./internal/sessions/...
go build -o bin/workbench .
node --check static/sessions/app.js
```
