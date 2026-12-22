# 设计：移除左侧用户输入索引面板

- 迭代：002
- 日期：2026-10-22
- 状态：已验收（2026-10-22）
- 上游：`proposal.md`

## 1. 布局变化

```
现在（thread）
| 8px | USER INPUTS 面板 260–340px | 间隙 24–56px | 正文（左移、吃满剩余） | 16px |

改后（thread / step / report）
| 10% | 正文 80% | 10% |

列表页保持不变：| 居中 max-width 1280 | 16px |
```

实现：详情页给 `<main id="app">` 加 `detail` 类，
`main.detail { width: 80%; margin: 0 auto; }`；列表页渲染时移除该类。
不再有 `idx-open / idx-closed` 状态类。

## 2. 删除清单

| 文件 | 删除 |
|---|---|
| `static/app.js` | `IDX_KEY`、`fullTextCache`、`idxOpen`、`hideInputPopup`、`userInputPopup`、`showInputPopup`、`renderIndexPanel`、`syncIdxState`；`renderThreadView` 的 `/user-inputs` 请求与面板挂载；各视图的 idx 状态类操作（改为 `detail` 类） |
| `static/style.css` | `--idx-left/-w/-gap/-tab-w/-bg`、`main.idx-open/.idx-closed`、`.idx`、`.idx-tab`、`.idx-body`、`.idx-head`、`.idx-list`、`.idx-item`、`.idx-pop`；新增 `main.detail { max-width: none; }` |
| `internal/store/store.go` | `UserInput` 类型、`UserInputs`、`userInputsV2`、`fillSnippets`、`UserInputText` |
| `internal/web/server.go` | 两个路由注册、`handleUserInputs`、`handleUserInputText`、`New` 注释中的路由名 |
| 测试 | `TestUserInputs_*` ×3、`TestUserInputText_*` ×2、`TestV2_UserInputs_IndexCountsCompactionRows`、`TestAPI_UserInputs`、`TestAPI_UserInputText`；`TestV2_AssistantTimes_UserInputs_Text` 收窄为 `TestV2_AssistantTimes`（只留配对用的 AssistantTimes 断言） |

## 3. 保留项（不受影响）

- `?o=N` 分页 + `data-mid` + `flash` 的跳转机制：`📊 context` / `🧠 memory` 面板的
  "点击跳到消息"继续使用，只是不再有左侧索引入口
- 消息列表、分页条、三视图、请求快照接口
- `Messages()` 返回的 compaction 占位行为（由 `TestV2_ContextStats_ConversationIndexAndCompaction` 继续钉住）

## 4. 决策记录

| 日期 | 类型 | 决策 | 依据 |
|---|---|---|---|
| 10-22 | 需求 | 移除面板，不再提供替代导航 | 用户拍板 |
| 10-22 | 设计 | UI + 接口 + store 全清 | 用户选 B；项目规则"最小化、无冗余" |
| 10-22 | 设计 | 详情页正文 80% 居中（左右各 10%），列表页仍居中 1280 | 用户拍板"吃满"后实机观感差，改为留白 10% |
| 10-22 | 设计 | 新开 002，不改 001 | 001 是请求快照，本需求与它无因果关系 |

## 5. 被否方案

- **只删 UI 保留接口**：留 2 个端点 + 5 个 store 方法 + 7 个测试的死代码，违反"无冗余"。
- **保留面板改成抽屉/浮层**：仍是重复入口，且新增交互成本；用户要求移除。
- **全局吃满（含列表页）**：会话列表是 9 列表格，铺满 2560px 后 title 列宽 55% 会拉得很散，
  directory/model 反而更难扫；默认保持 1280 居中。
- **详情页吃满（16px 边距）**：已实现后用户实机反馈"视觉效果不好"，推翻；改为左右各留 10%。
- **用顶部目录树替代**：没有需求支撑，属于自造功能。

## 6. 风险与对策

| 风险 | 对策 |
|---|---|
| 删 `UserInputText` 后发现别处还在用 | 先 grep 全仓，再删；`go build` 兜底 |
| `syncIdxState` 删除后 `#app` 残留 idx 类 | 三视图渲染入口统一 `classList.remove("idx-open","idx-closed")` 一次，再按视图加 `detail` |
| 删除测试造成覆盖缺口 | compaction 序号语义仍由 ContextStats 用例覆盖；`AssistantTimes` 断言保留 |
| 正文过宽长行难读 | 左右各留 10%（正文 80%）+ 16px 内边距；工具块 `pre` 已有 `overflow:auto` |

## 7. 变更记录

| 日期 | 触发 | 改动 |
|---|---|---|
| 10-22 | 用户拍板 | 首版：全清（UI + API + store + tests），详情页吃满，列表页居中 |
| 10-22 | 实机反馈 | 吃满观感不好 → 详情页改为 `width: 80%; margin: 0 auto`（左右各 10%） |
| 10-22 | 用户验收 | 验收通过：左侧面板已消失，正文 80% 居中 |
