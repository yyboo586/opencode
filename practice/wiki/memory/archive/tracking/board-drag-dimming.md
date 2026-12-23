---
title: 看板卡片拖拽后永久半透明
type: task
topic: board-drag-dimming
status: 已完成
date: 2026-10-26
updated: 2026-11-04
repo: workbench
summary: 拖拽打断后浏览器不发 dragend，卡片停在 35% 半透明
template: task-v1
tags: [bug]
---

# 看板卡片拖拽后永久半透明

## 目标

修掉「点几下后某张卡变成半透明、F5 才恢复」的现象，并修掉同一轮暴露的「拖到列里松手却没有反应」。
正常拖拽、子项勾选、行内编辑的行为不变。

## 排查路径

1. **现象取色**（用户截图）：暗卡背景 `(23,28,36)`、标题最亮像素 `(88,93,101)`。
   按 `opacity:.35` 叠列底色 `#141920` 与卡底 `#1b212a` 反算，期望值 `(22.4,27.8,35.5)` / `(88.6,93.6,101.2)`，完全吻合。
   → 命中 `static/board/style.css` 的 `.card.dragging { opacity: .35 }`，不是数据问题。
2. **代码定位**：`dragging` 类只在 `renderCard` 的 `dragstart` 加，只在同元素的 `dragend` 摘；
   列表的 `drop` 只清占位符和全局变量，不碰卡片上的类。清理只有一个出口。
3. **浏览器实测**（headless Chrome 156 + CDP 派发真实鼠标事件）：正常拖拽、Esc 取消、
   拖拽中移除源节点、视口外松手、拖拽中按右键、拖拽中失焦——**都会**发 `dragend`。
   也就是说代码能扛住已知的取消路径；留下半透明的只会是"浏览器/系统压根没发 `dragend`"。
4. **同轮实测的第二个事实**：`dragstart` 的 `target` 恒为卡片本身（`draggable` 元素），
   子元素上的 `dragstart` 监听器收不到事件 → `renderSub` / `startEdit` 里的
   `preventDefault()` 是死代码，"从子项行拖"照样拖整张卡（实测会发出换列 PATCH）。
5. 事件顺序实测：真实拖拽中浏览器发 `pointercancel` 而不是 `pointerup`，且 `drop` 先于 `dragend`。
   → 在 `pointerup` 上做收尾不会抢跑 drop。
6. **第二次现场复现（2026-10-26，拖「成都银行」到「进行中」）**：库里任务仍在 `todo`、
   `updated_day` 没变 ⇒ 这一下 `PATCH` 根本没发出，是 **drop 没来**，不是写库失败。
   用同一条 CDP 手势复现（拖到空列松手），事件序列是
   `dragover` → `dragenter@placeholder` → `dragleave@list` → … → `dragend`，**没有 drop**。
   根因：`dragover` 里把 44px 的占位块插进目标列表，节点一挪，光标下的元素跟着变，
   浏览器认为当前落点已经失效。对照实验（同一手势、同一页面，只把占位块换成不改 DOM 的
   fixed 指示线）：原实现 drop 0 次，新实现 drop 1 次并写出 `PATCH {status:doing}`。
7. 另做了一次"只改 style、不插节点"的分组实验（3 种标记方式）确认：类名切换/纯 style
   都不影响 drop，只有"在列表里插入或移动节点"会让 drop 消失。

## 决策台账

### D1 拖拽收尾统一走 `endDrag()`，挂五个入口（2026-10-26，采纳）

依据：单一事件收尾必然有死角，且"卡住的半透明"只能靠下一次列表重建自愈，用户看到的是一直暗着。
入口：卡片 `dragend`、列 `drop`、`window` 的 `blur`、`document` 的 `pointerup`、每轮 `render()` 开头。
互相冗余，任一触发即恢复。

被否：

- 只在 `drop` 清 —— 拖拽没落到列表（被打断）时无效。
- 只在 `render` 清 —— 用户不点别的东西就一直暗着。
- 定时器巡检 —— 为一次事件补漏上轮询，代价不成比例。

失效条件：换成自研 pointer 拖拽（不用 HTML5 DnD）时，事件名要重挂。

### D2 "子项区不发起拖卡"改为按 mousedown 落点判断（2026-10-26，采纳）

依据：`dragstart` 的 target 是卡片，子元素监听器收不到；只能在 `mousedown` 记落点，
`dragstart` 时用 `closest('.subwrap, .sub-add, input, button')` 判断。

被否：给子元素加 `draggable=false` —— 父级 `draggable` 仍会接管拖拽，无效。

### D3 插入反馈改 fixed 指示线，drop 挂整列，排序键按松手坐标算（2026-10-26，采纳）

依据：见排查路径 6/7。拖拽过程中改列表 DOM 会让 Chrome 丢 drop 目标，用户看到的是
"拖了但什么都没发生"；指示线只改 style，落点计算改用松手坐标，drop 挂在整列 `.col` 上兜住
列头/空行/滚动条边缘。

被否：

- 保留占位块、只在 `drop` 里兜底排序键 —— drop 没发生就兜不住。
- 在 `dragend` 里补发移动 —— `dragend` 的 `dropEffect` 无法区分"丢 drop"和"Esc 取消"
  （实测两种情况都是 `none`），会把用户取消的拖拽也写进库。

失效条件：改成自研 pointer 拖拽后，"drop 目标被 DOM 变更打掉"这个前提不成立，规则可简化。

## 结果

改动文件：`workbench/static/board/app.js`、`workbench/static/board/style.css`
（前端无构建，改完重新编译二进制即可生效）。

- 新增 `endDrag()`：清所有 `.card.dragging` + 隐藏指示线 + 置空 `dragging`。
- `dragend` 直接挂 `endDrag`；`drop` 先 `endDrag()` 再按落点算键；`render()` 首行调 `endDrag()`。
- `dragstart` 增加两道闸：`e.defaultPrevented`（兜底）+ mousedown 落点。
- `dragover` / `drop` 从 `.list` 提到 `.col`。
- 插入反馈由"列表里的 44px 占位块"改为 `body` 上的 `position: fixed` 2px 指示线，
  拖拽中只改 `top/left/width`。
- `sortKeyAt(placeholder)` + `neighborKey()` 删除，换成 `keyAtPoint(list, y)`（按松手坐标取前后邻居）。
- 子元素原有 `preventDefault` 保留但降级为兜底，注释改为真相（主防线在落点判断）。

验证（真实 `app.js`/`style.css` + 桩数据，headless Chrome 156/CDP，脚本 `/tmp/dnd-test/verify-fix.mjs`）：

| # | 用例 | 修复后 | 对照：修复前 |
|---|---|---|---|
| A | 标题拖到「进行中」 | PASS，PATCH `{status:doing,sort_key:0}` | PASS（同） |
| B | 拖到空列后**立刻松手**（无抖动） | PASS，drop 正常、PATCH 发出 | FAIL，drop 丢失、零请求 |
| C | 从子项行拖 | PASS，不拖卡、无 PATCH | FAIL，拖走整卡 |
| D | 伪造卡死的 `.dragging` + `pointerup` | PASS，归零 | FAIL，仍是 1 |
| E | 伪造卡死的 `.dragging` + 窗口失焦 | PASS，归零 | FAIL，仍是 1 |
| F | 伪造卡死的 `.dragging` + 重渲染 | PASS，归零 | PASS（旧版本只能靠 F5 恢复） |
| G | 勾选子项复选框 | PASS，PATCH `/api/subtasks/100` | PASS（同） |

真机验证：重新编译 `bin/workbench` 并重启 7799，`GET /board/app.js` 的 md5 与仓库文件一致；
在真实看板（7 张卡，已完成列默认只显示当天）上伪造 `.dragging`，`pointerup` / `blur` 均清零，全程未发写请求。

测试脚本踩坑（避免下次重踩）：

- headless 里快速合成移动时 `dragover` 会被节流，长距离竖向拖拽可能一条 `dragover` 都不发，
  于是也没有 drop；同列重排、Esc 取消这两条在 headless 里验不了（Esc 键事件到不了页面），
  只能靠真人点。真实鼠标不受影响。
- 判定 drop 是否发生，看 `window.__patches`（桩 fetch 记录）比看 DOM 可靠。

## 遗留 / 下一步

- **待用户现场复验**：拖一次「成都银行」到「进行中」，应能看到卡片移动 + 一条蓝色指示线；
  若仍复现，记下当时动作并以 `Ctrl+Shift+R` 强制刷新一次再试（旧标签页会继续跑旧 JS）。
- "浏览器为什么不发 dragend"仍未 100% 复现；当前修法是"任何路径都自愈"，
  不是"消除那一次丢事件"。
- 拖拽进行中恰好遇到列表重建（后台请求返回）时，这次拖拽会被放弃、不写库。
  概率低，且比写入半截排序键干净；要保留需在 `render()` 里重建指示状态，暂不做。
