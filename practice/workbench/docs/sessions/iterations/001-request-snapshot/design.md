# 设计：请求快照 + 人话时间线

- 迭代：001
- 日期：2026-10-22
- 状态：原型待选型（A 文档式 / B 调试器式 / C 报告式）
- 上游：`proposal.md`（为什么做）、`../../VISION.md`（总纲）

## 1. 要解决什么

一条 assistant 消息 = 一次 LLM 调用。用户看到的是"一句话进来、一段话出去"，
看不到中间 89 次往返里，模型每一步收到了什么、回了什么。本迭代补两层视图：

- **请求快照**：这一次请求的系统提示 + 历史消息清单 + 实际计费 tokens
- **人话时间线**：每个问题几步、用了哪些工具、改了哪些文件、结论是什么

## 2. 效果与原型

可点击原型：`prototype/index.html`（底部浮动条切换 A/B/C，方向键可切）

> 原型内嵌的 `prototype/data.js` 是 2026-10-21 17:58 的一次性快照（已脱敏：口令替换为 `********`、
> 内网地址替换为 `10.0.0.10`），仅供原型使用，不参与生产构建。

### 选定形态（2026-10-22）：一个主页 + 两个聚焦模式

三个 variant 不是三选一，而是**同一产品的三个视图**，共用数据层与渲染组件，不设平级 Tab：

| 原型标签 | 视图 | 进入方式 | 退出方式 |
|---|---|---|---|
| A 文档式 | `thread`（默认） | 打开会话就是 | — |
| B 调试器式 | `step` | 任意 assistant 调用条的 `🔍 单步` | `回到对话` → thread 并定位该消息 |
| C 报告式 | `report` | 顶部 `🧭 时间线` | 点步骤行 → step；或浏览器后退 |

路由沿用现有 `?o=` 分页参数，刷新/分享不丢：

```
#/session/<id>?o=2                    thread（默认，行为不变）
#/session/<id>?view=report           report
#/session/<id>?view=step&at=60       step，定位第 60 步
```

切换视图保留锚点：从第 60 步进 step，回 thread 仍定位到第 60 步那条消息。

**代价**：时间线接口要补 `steps` 数组（每步的序号/轮次/ctx/输出/工具），
否则 step 的左侧索引与 report 的步骤链要么另开接口、要么拉全量消息。补一次，两个视图共用。

### A · 文档式

```
  session-head  [🧭 时间线] [📊 context] [🧠 memory] [✏ rename] [🗑 delete]
  user   这个文档记录了什么问题？
  assistant  ⚡ in 128.9k · out 2.1k  [📤 本次请求] [📜 系统提示] [🔍 单步]
             ┌ 📤 本次请求（推定重建）─────────────────────────┐
             │ 实际计费 in 303 · cache 128,640 · out 2,097     │
             │ 历史 60 条 · 433KB        （点击行跳到该消息）  │
             │  #0 user     这个文档记录了…          177B      │
             │  #1 asst     thinking · glob×2        1.3KB     │
             │  …                                             │
             │ 系统提示 31.4KB [展开分段]                      │
             └─────────────────────────────────────────────────┘
             thinking
             shell · ls -la
```

特点：默认页，与现有聊天流形态一致；轮次汇总不在这里重复，点 `🧭 时间线` 进 report。

### B · 调试器式

```
┌ 步骤 260px ───┐┌ 发出去的请求（占满剩余宽度）──────────────────────┐
│ #59 T2 128.7k ││ 系统提示 31.4KB [展开]                           │
│ #60 T2 128.9k ││ 历史 60 条 / 433KB                               │
│ #61 T2 133.0k ││  #0 user …                                       │
│ …             ││  #1 asst …                                       │
└───────────────┘└──────────────────────────────────────────────────┘
                 ┌ 模型返回（在请求下方，同宽）──────────────────────┐
                 │ thinking: 先确认目录…                             │
                 │ tool: question                                   │
                 │ finish: tool-calls                               │
                 └──────────────────────────────────────────────────┘
```

特点：左侧步骤索引 + 右侧上下堆叠。请求是数据密集区，占满剩余宽度；返回通常很短，放下面。
2026-10-22 改：原左右两栏各占一半，返回经常空着，请求被挤到 ~430px。

### C · 报告式

```
┌ #0 这个文档记录了什么问题？  9 步 ────────────────┐
│ glob×2 shell×5 read×3 grep×5      ctx 23,937       │
│ 结论：①②未实施，③已修                              │
│  └ 展开：step0 发→收 / step1 发→收 / …              │
└────────────────────────────────────────────────────┘
┌ #1 FTP 21 改 9021  30 步 ─────────────────────────┐
```

特点：最适合"回顾一次长会话干了什么"。缺点：不适合日常看某一句话。

### 原型内的两个开关

把之前悬着的决策直接做成开关，看效果再定：

- 时间线：默认展开 / 默认折叠
- 系统提示：合并进"本次请求" / 保留独立按钮

## 3. 数据来源与性质

| 面板内容 | 来源 | 性质 |
|---|---|---|
| 实际计费 tokens / cache / cost | 消息 `data.tokens`（provider 上报） | **实录** |
| 系统提示全文与分段 | `system-prompt-logger` 插件 JSONL | **实录** |
| 历史消息清单 | `session_message` / `message` + `part` | **内容实录，形态推定** |
| 工具计数 / 改过的文件 / 命令 | 同上，纯本地聚合 | **实录，确定性** |
| 模型返回（思考/工具/文字） | 消息 `content` / `part` | **实录** |

不做 token 估算：中英混排下 char/4 误差大，只用 provider 上报值。
`history.bytes` 是存储字节近似（`LENGTH(CAST(data AS BLOB))`），只用于"谁占了地方"。

## 4. 接口契约

### 4.1 `GET /api/sessions/{id}/request/{messageID}`

取"这一次请求发出去的历史"与"这一次调用的实际计量"。

```json
{
  "index": 60,
  "history": {
    "count": 60,
    "bytes": 443708,
    "items": [
      { "index": 0, "id": "msg_...", "role": "user", "bytes": 177,
        "summary": "这个文档记录了什么问题？都解决了吗", "tools": [] },
      { "index": 1, "id": "msg_...", "role": "assistant", "bytes": 1360,
        "summary": "thinking · glob×2", "tools": ["glob"] }
    ]
  },
  "actual": {
    "input": 303, "cache_read": 128640, "cache_write": 0,
    "output": 2097, "reasoning": 1761, "cost": 0.0027, "finish": "tool-calls"
  },
  "cache_miss": false,
  "llm_log": { "index": 42, "bytes": 32193, "time": "2026-10-21T09:10:49.938Z" },
  "response": [
    { "type": "reasoning", "text": "先确认目录…" },
    { "type": "tool", "name": "shell", "state": { "input": { "command": "ls -la" } } }
  ]
}
```

- `index`：0 基会话序号，与 `context-stats` 的 `index` 同源（`conversationIndex`）
- `history`：严格早于目标消息的会话消息（v2 只含 `user/assistant/compaction`）
- `llm_log`：**指针不是正文**，复用现有 `pairLLMLogs` 就近配对；前端仍用
  `GET /api/llm-logs/{index}` 取分段。日志缺失时该字段省略，面板只显示历史
- `response`：目标消息的 parts 原样（思考/工具/文字），step 视图右栏直接用，
  不再拉分页消息
- `cache_miss`：`cache_read == 0 && input > 2000` 的经验提示，仅用于前端提醒
- 错误：未知消息 / 非 assistant / 跨会话 → `404`；存储失败 → `500`

### 4.2 `GET /api/sessions/{id}/timeline`

按用户消息切轮，确定性聚合，不调用模型。

```json
{
  "totals": {
    "turns": 12, "steps": 89, "tool_calls": 150,
    "peak_context": 257987, "billed_tokens": 9634066,
    "cost": 0.2435, "tool_output_bytes": 284238
  },
  "turns": [
    { "index": 0, "user_id": "msg_...", "text": "这个文档记录了什么问题？",
      "time_created": 1792572902294,
      "steps": 9, "tools": { "glob": 2, "shell": 5, "read": 3, "grep": 5 },
      "files": [], "shell": ["ls -la"],
      "end_index": 9, "context": 23937,
      "answer": "①②未实施，③已修", "answer_id": "msg_..." }
  ],
  "steps": [
    { "index": 60, "id": "msg_...", "turn": 2, "context": 128943, "output": 2097, "tools": ["question"] }
  ]
}
```

定义：

- `steps`：每条 assistant 消息一条轻量记录（序号 / 消息 ID / 轮次 / 结束时 ctx / 输出 tokens / 工具名），
  step 视图的左侧索引与 report 视图的步骤链共用；不含正文，避免把时间线接口做成全量导出
- `id`：assistant 消息 ID，step 视图按它取 `request` 快照
- `turn`：该步属于第几轮（0 基）
- `steps`：该轮 assistant 消息数
- `tools`：工具名 → 调用次数（按次数降序输出）
- `files`：`edit/write` 的 `filePath` 去重 + `patch` part 的文件
- `shell`：`command` 首行，最多 3 条，每条截 60 字
- `context`：该轮最后一条 assistant 的 `input + cache.read + cache.write`
- `answer`：该轮最后一条 `text` part 前 120 字；无则空串
- `billed_tokens`：`session.tokens_input + tokens_cache_read + tokens_cache_write`（账单口径，含 title 等辅助请求；
  逐轮相加会比它少 541，因为辅助请求不产生 assistant 消息）——它 ≠ 峰值，前者是"每轮重发量之和"
- `tool_output_bytes`：Σ 工具 `state.output` / `state.content` 的字节
- 未知会话 → 空切片 + 零值 totals，不报错（与 `context-stats` 一致）

## 5. 改动面

| 文件 | 改动 |
|---|---|
| `internal/store/store.go` | `allMessages`（不分页，复用 v1/v2 分支）、`RequestHistory`、`Timeline`（含 `steps`） |
| `internal/web/server.go` | 两个新路由 + 响应组装（`request` 附带 `llm_log` 指针） |
| `static/app.js` | 调用条扩展为"本次请求"、时间线面板、三视图（thread/step/report）+ 路由参数 |
| `static/style.css` | 新增 `.req-*` / `.tl-*` / `.dbg-*` / `.rep-*`（原型里定稿的样式原样搬入） |
| `internal/testdb/testdb.go` | 补一条多轮 + 工具 + patch 的 v2 seed |
| `internal/store/store_test.go` | RequestHistory / Timeline（含 steps）的 v1/v2 表驱动 |
| `internal/web/server_test.go` | 新端点 200 / 404 / 跨会话 |

不改：分页、三栏布局、现有 6 个端点行为、`logfile` 配对规则。

## 6. 决策记录

| 日期 | 类型 | 决策 | 依据 |
|---|---|---|---|
| 10-22 | 需求 | 总目标独立成 `VISION.md`，每次迭代一份文档 | 用户明确"整体需求目的"与"每次不一样"分层 |
| 10-22 | 需求 | 不建 skill，流程约定写进本文件所在 README | 用户拍板 |
| 10-22 | 设计 | 历史清单由服务端截取，前端只渲染 | 前端分页 50 条，长会话拼不全 |
| 10-22 | 设计 | 不做 token 估算 | 只用实测值，避免假数字 |
| 10-22 | 设计 | 系统提示复用 `/api/llm-logs` | 配对逻辑已有实现，重复会漂移 |
| 10-22 | 设计 | 原型用单文件 HTML 引真实 `style.css` | 保真、可 diff、不碰生产代码 |
| 10-22 | 需求 | 三视图同时支持，形态 = 主页 + 两个聚焦模式 | 用户拍板：不做平级 Tab，默认 thread 零成本 |
| 10-22 | 设计 | 三视图共用 `timeline.steps`，不另开步骤接口 | 一份轻量数组同时喂 step 索引与 report 步骤链 |
| 10-22 | 设计 | 路由用 `?view=&at=`，切换保留锚点 | 刷新/分享不丢位置，沿用现有 `?o=` 风格 |
| 10-22 | 设计 | step 视图请求/返回垂直堆叠（非左右两栏） | 返回通常很短却占一半，请求被挤到 ~430px；堆叠后请求 ~868px |

## 7. 被否方案

- **openspec 作容器**：Practice 只有一个小工具，引入会连带装 11 个 `openspec-*` skill 与命令；
  且 artifact 固定四类（proposal/specs/design/tasks），原型只能当附件。→ 自建同形目录，
  将来需要 CLI 校验时改名为 `openspec/changes/001-...` 即可零成本迁移。
- **截图 / 图片原型**：不可 diff、一周即过期。
- **前端自行拼历史**：分页 50 条，89 步的会话拼不全。
- **char/4 估算 token**：中英混排误差大，会误导判断。
- **直接改真页面看效果**：返工成本高，且未拍板就动生产代码违反迭代约定。
- **三个平级 Tab**：用户每次要先想"用哪个"，默认页也被迫改变；三个入口都要维护分页/定位状态。
  改为"主页 + 两个聚焦模式"，默认 thread 行为不变。

## 8. 风险与对策

| 风险 | 对策 |
|---|---|
| 推定重建被误当实录 | 面板标题固定写"推定重建"；同屏给出 provider 上报的实际 tokens 作校准 |
| 长会话全量扫描慢 | 单会话上限 2000 条消息；先实现，真机实测 >500ms 再加缓存 |
| v1/v2 双实现漂移 | 两套 schema 各自表驱动测试，seed 覆盖同构场景 |
| `index` 语义漂移导致跳转错位 | 统一复用 `conversationIndex`，不另建序号 |
| 原型与成品样式漂移 | 原型引真实 `style.css`，新样式定稿后原样搬入 |
| 三视图状态不同步（锚点丢失） | 视图状态只从 URL 读（`view`/`at`），不在内存另存一份 |

## 9. 变更记录

| 日期 | 触发 | 改动 |
|---|---|---|
| 10-22 | 用户拍板 | 首版：容器自建、流程写 README、原型形态 A（单文件 + 多 variant） |
| 10-22 | 用户拍板 | 改为三视图同时支持（形态 2：thread 默认 + step/report 聚焦）；`timeline` 增加 `steps`，`request` 增加 `llm_log` 指针；路由加 `view`/`at` |
| 10-22 | 实现反馈 | thread 不再内嵌时间线表格（与 report 重复），`🧭 时间线` 直接进 report；`steps` 增加 `id`、`request` 增加 `response`，避免 step 视图另拉分页消息 |
| 10-22 | 用户反馈 | step 视图左右两栏改成上下堆叠：请求占满剩余宽度，返回放到下方（不再默认折叠） |
