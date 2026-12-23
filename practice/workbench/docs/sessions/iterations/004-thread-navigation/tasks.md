# 任务：会话详情页长会话导航

- 迭代：004
- 状态：已实现（2026-11-05，待用户验收）
- 原型地址：`http://127.0.0.1:7800/docs/sessions/iterations/004-thread-navigation/prototype/`（workbench 目录起 `python3 -m http.server 7800`）

## 1. 原型（先做）

- [x] 1.1 生成长/短两套假会话数据：长 16 页 / 12 轮，短 2 页 / 3 轮
- [x] 1.2 底部固定条：首/尾、prev/next、页码输入、轮次下拉、键盘提示
- [x] 1.3 翻页回顶；轮次跳转跨页 + flash；跳转消息 `scroll-margin-top`
- [x] 1.4 右侧导轨：页码刻度、当前页 thumb、轮次标记、悬停提示、点击跳页
- [x] 1.5 原型开关：长/短会话、导轨开/关
- [x] 1.6 用户实机验收原型（2026-11-05 用户确认实施）

## 2. 生产实现

- [x] 2.1 `app.js` 增加 `timelineCache` / 后台加载，失败静默降级
- [x] 2.2 `app.js` 增加 thread 固定底栏，替换 thread 内联分页条
- [x] 2.3 `app.js` 增加右侧导轨 render + 点击跳页
- [x] 2.4 `app.js` 增加键盘 `[ ]` / `Shift` 首尾，输入框内忽略
- [x] 2.5 `app.js` 翻页回顶、跳转 `scrollToMid` 防 header 遮挡
- [x] 2.6 `style.css` 增加 `.thread-nav`、`.rail`、`main.detail` 底部留白、移动端规则
- [x] 2.7 不改后端；确认 `/messages` `total`、`/timeline` `turns` 足够
- [x] 2.8 更新 `docs/sessions/README.md` 交互要求与 `VISION.md` 迭代索引

## 3. 验收（数字写死）

- [x] 3.1 长会话 761 条消息 = 16 页；底栏滚动时始终可见
- [x] 3.2 第 1 页底部 next → 第 2 页 `scrollY=0`
- [x] 3.3 页码输入 10 → 第 10 页；URL `?o=450`
- [x] 3.4 `[` / `]` 翻页；输入框/下拉框内不触发
- [x] 3.5 首页/末页按钮边界置灰
- [x] 3.6 轮次 `#5` 跳转跨页并 flash 对应 user 消息
- [x] 3.7 导轨点击跳页；悬停页码/轮次；<1200px 隐藏
- [x] 3.8 `/timeline` 失败 → 轮次下拉隐藏，其余可用
- [x] 3.9 短会话 1 页时翻页控件禁用，不出现空导轨
- [x] 3.10 列表页、step/report、context/memory 跳转无回归

## 4. 原型自测记录（2026-11-05）

用 headless Chromium + CDP 实测原型：

- [x] 长会话 761 条消息 = 16 页；首屏 50 条；导轨 16 刻度 / 12 个轮次标记
- [x] 滚到底部再点 next → 第 2 页、首条 `#50`、`scrollY=0`
- [x] 页码输入 10 → 第 10 页、首条 `#450`、`scrollY=0`
- [x] 轮次 `#5` → 第 6 页、`scrollY≈185`、flash `#250`
- [x] `[` → 上一页；输入框内不触发
- [x] 导轨 50% 点击 → 第 9 页、首条 `#400`；轨道 5% → 第 1 页
- [x] 导轨开关：关 `display:none`，开 `display:flex`；1100px 视口自动隐藏
- [x] 1920px：导轨在正文右侧留白（rail left 1727 / content right 1714），无横向滚动
- [x] 底栏不遮最后一条：最后消息底部 945.5 < 底栏顶部 1024.5

## 5. 生产自测记录（2026-11-05）

用 `/tmp/opencode/workbench-004` + headless Chromium CDP 实测真实库：

- [x] `ses_076cd040…`（767 条 / 16 页）：首屏 50 条、导轨 16 刻度；页底 next → 第 2 页首条 `#50`、`scrollY=0`
- [x] `ses_f4c00c26…`（1404 条 / 29 页）：页面输入 10 → 第 10 页首条 `#450`、`scrollY=0`、URL `?o=450`
- [x] 轮次下拉选 `#9` → 第 28 页、首条 `#1350`、flash `#1392`
- [x] 导轨 50% 点击（第 10 页起）→ 第 15 页首条 `#700`
- [x] `[` → 第 14 页；`Shift+]` → 第 29 页首条 `#1400`
- [x] 报告视图保留锚点：`?o=1350&view=report`，返回对话仍是第 28 页
- [x] 单步视图返回：`#450` → 第 10 页 `?o=450`，flash `#450`
- [x] context 面板点击最后一个点 → 第 29 页 `?o=1400`，flash `#1402`
- [x] `/timeline` 被阻断：轮次下拉 0 项且隐藏、导轨 0 个轮次标记、17 页页码刻度仍在，next 正常到第 2 页
- [x] 单页会话 `ses_f2ede4e4…`：4 个翻页按钮全部 disabled，导轨 `display:none`
- [x] 1100px 视口：导轨 `display:none`，底栏宽度 1076
- [x] `go test ./internal/sessions/...` 全绿；`go build` 通过
