# 005 任务清单

> 验收标准写死；跑不出来不算完成。

## 数据层

- [x] `Usage` / `Summary` 增加 `CacheRead` / `CacheWrite` / `Total`；`setTotal` 统一公式。
  - 验收：total = input + cache_read + cache_write + output + reasoning。
- [x] `sessionUnion` / `sessionCols` 补 `tokens_cache_read` / `tokens_cache_write`，v1/v2 双代读取。
  - 验收：v1-only 会话累计计数器 cache=0（消息切片仍读 `$.tokens.cache`）；迁移会话只读 v2 不双计。
- [x] `usageInRange` v2/v1 查询补 `$.tokens.cache.read/write` 求和；`scope=all` 用会话计数器。
  - 验收：fixture `ses_v2` today total=3335、`ses_dup` today total=8；all scope `ses_dup` total=9880 排第一。
- [x] `usageTotal` 改用 `Usage.Total`。
  - 验收：缓存主导的迁移会话在 `sort=usage` 下排第一。
- [x] 单测更新 `store/usage_test.go`。
  - 验收：`go test ./internal/sessions/store` 全绿。

## API

- [x] `/api/sessions` 的 `summary` 和每项 `usage` 增加 `cache_read` / `cache_write` / `total`。
  - 验收：`scope=today` summary total=3390（fixture）；`scope=all` 每项 total=8305。
- [x] 更新 `web/usage_test.go`。
  - 验收：`go test ./internal/sessions/web` 全绿。

## 前端

- [x] 汇总条新增“总消耗”，脚注改为“cache X · reasoning Y（已计入总消耗）”。
  - 验收：切换 today/7d/all，总消耗与 in/out 同步变化。
- [x] 会话表新增 cache、总消耗两列，cache 悬停显示 read/write，总消耗悬停展示五分量拆分。
  - 验收：空态 colspan=6；in/out 是 K 时 cache/总消耗列能解释 M 的来源。
- [x] 调整 `static/sessions/style.css` 列宽：title 42%、num 11.5%×4（in/out/cache/total）、when 12%。
  - 验收：1440px 下 6 列不换行。
- [x] `node --check static/sessions/app.js`。
  - 验收：语法检查通过。

## 验证

- [x] `go test ./internal/sessions/...` 全绿。
- [x] `go build -o bin/workbench .` 通过。
- [x] 真实库 API 对账（2026-11-07 16:5x，数字随时间增长）：
  - `scope=today` summary total 380,525,112
  - `scope=all` summary total 19,233,466,543
  - 今日最高会话 total 111,239,403
- [x] 文档：本目录 + `docs/sessions/README.md` 数据源/API/交互要求 + `docs/sessions/VISION.md` 迭代索引。
- [ ] 用户验收（待）。

## 命令

```bash
cd workbench
go test ./internal/sessions/...
go build -o bin/workbench .
node --check static/sessions/app.js
```
