# 任务：001 请求快照 + 人话时间线

> 勾选规则：`- [x] N.M` 才会被跟踪；每条完成即勾。
> 验收数字来自真实会话 `ses_ea25434c4ffewGzCT94MTLOpYa`（2026-10-21 17:58 快照）。

## 1. 文档与原型（先行，已完成）

- [x] 1.1 `docs/VISION.md`：目标 / 判据 / 非目标 / 迭代索引
- [x] 1.2 `README.md` 追加"迭代与文档约定"，目录结构补 `docs/`
- [x] 1.3 `proposal.md` / `design.md` / `tasks.md`
- [x] 1.4 `prototype/index.html` + `data.js`：3 variants，底部切换条，真实数据快照
- [x] 1.5 用户选定：**形态 2（thread 默认 + step/report 聚焦），三视图一起做**；已回填 `design.md` §6/§9

## 2. 后端 store

- [x] 2.1 `allMessages(ctx, sessionID)`：不分页取全部会话消息；`Messages()` 契约不变
- [x] 2.2 `RequestHistory(ctx, id, messageID)`：目标消息之前的消息 + 字节 + 摘要 + 工具名；
      非 assistant / 跨会话 → `ErrNotFound`
- [x] 2.3 `Timeline(ctx, id)`：按 user 切轮，聚合 steps/tools/files/shell/context/answer/totals，
      **并输出 `steps` 轻量数组**（序号/轮次/ctx/输出/工具）
- [x] 2.4 单测（v1 + v2 各一套）：首条消息空历史、字节含 part、非 assistant → `ErrNotFound`、
      空轮 `steps=0`、edit 文件去重、shell 只取首行、answer 取最后一个 text、`steps` 与轮次对应

**验收**：`go test ./internal/store/...` 全绿；v1/v2 用例数对称。

## 3. 后端 web

- [x] 3.1 `GET /api/sessions/{id}/request/{messageID}`（200/404/500），附 `llm_log` 指针
- [x] 3.2 `GET /api/sessions/{id}/timeline`（未知会话空切片，不 500）
- [x] 3.3 `server_test.go`：字段齐全、404、跨会话 404、无日志时 `llm_log` 省略

**验收**：`go test ./internal/web/...` 全绿；现有端点测试零改动通过。

## 4. 前端（三视图）

- [x] 4.1 `thread`（默认）：调用条增加 `📤 本次请求` 与 `🔍 单步`；历史行点击跨页跳转
- [x] 4.2 顶部 `🧭 时间线` 面板：总览 + 轮次表格，点行跳到该轮
- [x] 4.3 `step`：左侧步骤索引（来自 `timeline.steps`）+ 右侧「发出去 | 收回来」；
      `回到对话` 回 thread 并定位
- [x] 4.4 `report`：轮次卡片 + 步骤链（懒展开），点步骤行进 step
- [x] 4.5 路由：`?view=report` / `?view=step&at=N`；切换视图保留锚点；与现有 `?o=` 共存
- [x] 4.6 样式从原型搬入 `style.css`（`.req-*` / `.tl-*` / `.dbg-*` / `.rep-*`），不改既有类名语义
- [x] 4.7 step 视图响应移到请求下方（垂直堆叠，请求占满剩余宽度）

**验收**：刷新详情页无控制台报错；三视图互切 10 次后锚点不丢；不点按钮时行为与改造前一致。

## 5. 真机验收

- [x] 5.1 `go test ./session-viewer/...` 全绿
- [x] 5.2 thread 时间线显示 **12 轮 / 89 步 / 150 次工具 / 峰值 257,987 / 账单 9,634,066 / $0.2435**
- [x] 5.3 第 6 轮（`厂商服务…`）的"本次请求"历史条数 = 该消息前一条的会话序号 + 1
- [x] 5.4 step 视图：左侧 89 行，点击 `#60` 右侧显示 60 条历史 + 系统提示 31.4KB
- [x] 5.5 report 视图：12 张卡片；展开第 0 轮显示 9 步；点步骤行进入 step 且 `at` 正确
- [x] 5.6 打开一个 v1 老会话，三视图同样可用
- [x] 5.7 现有 6 个端点回归（`server_test.go`）全绿
- [ ] 5.8 用户在真实浏览器验收三视图（headless 冒烟已过，人眼未看）

**任一数字对不上 → 不勾 5.2，先查 `conversationIndex` 与 `session.tokens_*` 口径。**
