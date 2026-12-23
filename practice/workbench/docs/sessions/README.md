# 会话浏览 — opencode 会话浏览器

> 本文件是**需求档案**：所有用户拍板的界面/交互/样式要求都记录在此，改代码前先读它。新增要求（对话中确认的）同步追加，不覆盖旧条目。

## 是什么 / 怎么运行

- 工作台的一个模块：Go 单二进制 + 嵌入式静态页（无前端构建步骤，纯 ES module），读取本地 opencode 数据库 `~/.local/share/opencode/opencode.db`（SQLite，WAL，opencode 运行中也能安全读写）。
- 运行：在 `workbench/` 目录执行 `WORKBENCH_PASS=dev go run .`，浏览器开 `http://127.0.0.1:7799/sessions/`（先登录）。
- 参数：`-db <路径>`、`-log <日志目录>`（传文件路径则取其父目录）；`-addr` 属于整个工作台。
- 构建：`go build -o bin/workbench .`
- 记忆索引校验：`go build -o bin/memory-lint ./cmd/memory-lint`；安装到 `~/.config/opencode/bin/memory-lint` 供 `memory-guard` 插件和手动检查使用（Practice 不启用 pre-commit）
- 测试：`go test ./internal/sessions/...`（全量 `go test ./...` 还需要看板侧的本地 PG 或 `WORKBENCH_TEST_DSN`）

## 迭代与文档约定（2026-10-22 拍板）

- **总纲**：`docs/sessions/VISION.md`，只写目标/判据/非目标，不写方案。
- **每次迭代一份文档**：`docs/sessions/iterations/<NNN>-<slug>/`
  - `proposal.md` 用户原话、本次目标、**非目标**
  - `design.md` 数据来源（实录/推定）、接口契约、决策表、**被否方案**、变更记录
  - `tasks.md` 可勾选，每条带验收标准（数字写死，跑不出来不算完成）
  - `prototype/index.html` 可点击原型，引 `../../../../../static/sessions/style.css`，不复制样式
- **顺序**：**先原型，用户看过并拍板后才动生产代码**。
- **变更**：跨迭代开新编号目录，旧的不动；迭代内变更在 `design.md` 的 `## 变更记录`
  追加行（日期 / 触发原因 / 改动），不覆盖原文。
- **收尾**：本文件"需求档案"追加一行（拍板要求 + 日期 + 迭代编号）。

## 数据源事实（设计依据，2026-09-07 核实）

- 本地 opencode 用 **SQLite**（不是 PostgreSQL）：`~/.local/share/opencode/opencode.db`，约 5GB，WAL，opencode 运行中被活跃写入。
- 表结构：`session`（约 894 行，title/directory/agent/model(JSON)/cost/tokens_*/time_*）；`message`（约 69K 行，data JSON 含 role，索引 `message_session_time_created_id_idx`）；`part`（约 272K 行，type 分布 tool 73K / step-start 60K / step-finish 60K / text 37K / reasoning 29K / patch 9.4K / file 448 / compaction 18）。
- **directory 全为仓库根**（2026-09-18 核实，16 个 distinct）：无从子目录启动的会话，basename 即仓库名；存在同仓库不同挂载前缀（`/mnt/d/platform/rbiotserver` 386 会话 vs `/home/yyboo/platform/rbiotserver` 2 会话），按 basename 分组正好合并；全局/杂项目录（`/mnt/d/platform`、`/home/yyboo`、`/tmp/opencode`）各成一组。
- `patch` part 只存 `{hash, files[]}`，**无 diff 正文** → 渲染为变更文件列表而非彩色 diff。
- 每条 assistant 消息的 `data.tokens` = `{total, input, output, reasoning, cache{read,write}}`。**`input` 不含缓存前缀**（Anthropic 约定，cache.read/write 单列）：**真实上下文 = input + cache.read + cache.write**，单看 input 会出现"上下文负增长"的缓存未命中假象（实测 minimax 会话 turn258 input=959 而 cache.read=191439）；zai 等不报缓存的 provider 该和退化为 input。`session.tokens_input` 是全部轮次**账单累计**（每轮重发历史，1.8M ≫ 峰值 201k），≠ 当前上下文。`part.type` 不在列里，在 JSON 内（`json_extract(data,'$.type')`）；tool part 的正文在 `state.{input,output,metadata,title}`，edit 的 diff 藏在 `state.metadata`（单条可到 98KB，是存储大头）。compaction part（全库约 18 个）标记上下文被压缩的位置。
- **按日/按会话用量（2026-10-27 核实，003）**：`session.tokens_*` 是**会话累计账单**，不能按日拆；要“今天/近7天每个会话消耗多少”，必须按 assistant 消息 `time_created` 归入上海日历日，再对 `data.tokens` 求和。`tokens.output` **不含 reasoning**（DeepSeek 实测 output=196 / reasoning=615；2026-11-07 全库 866 个 reasoning>0 的 v2 会话复核，`tokens_output` 均≈Σoutput 而非 Σ(output+reasoning)）；cache read/write 一律不计入 input。**总消耗（2026-11-07，005）= input + cache read/write + output + reasoning**，主界面汇总条和每行都显示该口径；in/out 列仍保持“input 不含 cache、output 不含 reasoning”的原口径。标题生成/摘要等辅助请求只进 `session.tokens_*`、不落 assistant 消息，本期统计实测差 <1%。v1-only 会话读 `message`（`session_id NOT IN session_v2`），迁移会话只读 v2，避免双计。
- **记忆健康数据源（2026-10-20）**：MEMORY.md 从 `project.worktree` 解析（`session.directory` 可能是改名前的旧路径，如 `Deployment2/Deployment2`），找不到时返回 `found:false` 而非 500；`memory-stats` 的 read/write 事件按工具名 + path/filePath/command 提取，v1/v2 双代兼容；`shell` 只识别简单读命令，跳过 heredoc/解释器片段，避免把脚本里的路径当成读取。
- 单 session 最多 761 条 message；`part_message_id_id_idx` 支持按 message 批量取 part。
- **日志**（`~/.local/share/opencode/log/` 目录：滚动归档 `YYYY-MM-DDTHHMMSS.log`（每次启动 rotate，归档不可变）+ 当前活跃 `opencode.log`（~159MB）；6 月时间戳文件是旧格式残留、无插件记录）：system-prompt-logger 插件每轮 LLM 请求写一条完整系统提示。**v1.18.30 的 app.log 不带 `service=` 标签**（README 示例是老格式），grep 插件名搜不到，只能按 `sessionID=ses_`（无点）特征匹配；插件缓存实际落 `~/.cache/opencode/packages/`（非文档说的 node_modules）。真实 session ID 含**大写**，shell 正则用 `[A-Za-z0-9]`，用 `[a-z0-9]` 会截断成半截 ID。title generator 等辅助请求也带 `sessionID=`（无点）写入，按提示内容特征（"You are a title generator" 开头）分 Kind 排除配对。
- **日志 v2 源（2026-09-28 实测）**：v1 插件 API 在 v2 不执行，prompt-logger 已本地双兼容改造——v2 侧写 JSONL `~/.local/share/opencode/log/system-prompt/YYYY-MM-DD.jsonl`（行 `{time,session_id,provider_id,model_id,kind,message}`，按日一文件；v2 无 `app.log` 等价 API）。logfile 包双源解析：JSONL 的 `kind` 映射 `context→main`、`title→title`、`compaction/generate` 保留原值（仅 main 参与配对）；两源记录合并后按时间**稳定排序**（旧行为仅按文件名序）。
- **DB v2（2026-09-28 发现，同日适配）**：v2 起新会话只写 `session_v2` / `session_message`（消息在 `data` JSON：user 带 `text`，assistant 带 `content` 部件数组 + `tokens`；role 即 `type` 列，另有 agent-switched/idle/model-switched 等非消息行）。旧表保留：迁移副本（994 会话两表并存，`session_message` 为权威）+ 升级后 v1 二进制写入的会话（仅旧表，当日 4 行冒烟会话即证）。store 已改为**双代读取**：会话 = v2 表 ∪ 旧表未迁移行（字段同形直接 UNION）；消息/部件/用户输入/上下文聚合按会话所在代分发（v2 → session_message + `$.content`，旧 → message/part）；迁移会话以 session_message 为权威（旧表副本忽略）；改名/删除双表同改（迁移会话两表并存，只删一处会残留）。旧版 v1 行为不回归（既有测试全绿）。
- **DB v2.0.x 漂移（2026-10-20 实测适配，opencode v2.0.32）**：v2 内部 schema 在 2.0.x 内持续漂移，当日修复四类。① `session_v2.title` 可为 NULL（title 生成失败，2.0.24 起，实测 2 行）→ 列表/详情 500，sessionUnion 全部可空列 COALESCE；② `session_message` 新增 `type=compaction` 顶层行（`{status,reason,summary}`，目前仅迁移 v1 会话 14 行）→ 计入会话序列，compaction 标记恢复；`synthetic`（system-reminder 注入）/`system`（AGENTS.md 变更通知）行**维持隐藏**（2026-10-20 拍板）；③ v2 tool part 形态 `{name, state.content[]}`（非 v1 的 `{tool, state.output}`），迁移时 part 已转成 v2 形态 → 前端双代兼容，工具名/输出两代都读；④ v2 会话带 `parent_id`（subagent 子会话，1120 中 376 个）→ 列表 `top=1` 仅主会话（UI 默认勾选）。另：`data.tokens` 位置不变；user `data.files` 为 `{mime,source{uri},name,data(base64)}` 数组（前端只渲染 name chip）。store 启动时探测 6 张依赖表，缺失即报"schema 漂移"错误（opencode 升级后先看这里）。

## 设计决策与取舍（2026-09-07 定案）

- 采纳：Go + embed 静态页（纯 Go 驱动 `modernc.org/sqlite`，本机无 sqlite3 CLI，避免 CGO）；JSON API + 原生 ES module 前端（无构建步骤）；MVP 只做浏览 + 阅读（列表过滤 + 线程渲染 + todos），刷新即查询不做轮询。
- 否决：Python 脚本（用户要练 Go）；独立仓库（用户要求放 Practice 根下新目录）；服务端模板渲染（折叠/截断交互繁琐）；FTS 全文搜索与统计图（YAGNI，后续再说）。

## API（只读 + 两个写操作）

| 端点 | 说明 |
|---|---|
| `GET /api/meta` | 过滤选项：distinct directory + 仓库名（basename 分组、同仓库多路径合并计数）+ 月份（YYYY-MM，按 time_updated）+ 各自计数 |
| `GET /api/sessions?dir=&repo=&month=&q=&top=&scope=&sort=&limit=&offset=` | 会话列表 + 用量汇总。`scope=all`（默认，保持旧行为）/`today`/`7d`；`today/7d` 按 assistant 消息 `time_created` 切片，`all` 用 `session.tokens_*` 累计；`sort=usage`（本期 total 降序，total = input + cache read/write + output + reasoning）/`recent`（time_updated 降序，默认）；响应 `items/total` 外新增 `summary`（过滤后全集的 sessions/calls/input/output/reasoning/cache_read/cache_write/total；`all` 省略 calls）与每项 `usage`（calls/input/output/reasoning/cache_read/cache_write/total）和 `period`；`month` 仅 `all` 生效；`top=1` 隐藏 subagent 并从汇总剔除；非法 scope/sort → 400 |
| `GET /api/sessions/{id}` | 会话详情 + todos |
| `GET /api/sessions/{id}/messages?limit=&offset=` | 消息（时间升序）+ 顶层 `role` 字段（v1 取 `$.role`，v2 取 type 列——前端按它区分气泡，勿再读 data.role）+ 各自 parts 原样 JSON；assistant 消息带 `llm_log`（按时间贪心配对的该次 LLM 请求日志记录，推定非实录；user 消息/未配对/日志不可用时不带该字段）。v2 会话含 role=compaction 的压缩行（data 内 summary 可折叠展示） |
| `GET /api/sessions/{id}/context-stats` | 上下文构成聚合：tokens 曲线（每条 assistant 消息的 data.tokens，index=会话消息序号可跳转）+ types（part 类型字节）+ tools（按工具 input/output/metadata 字节）+ top_parts（最大 10 个 part）+ compactions 事件（v1 取 part，v2 取顶层 compaction 行）；字节 = `LENGTH(CAST(... AS BLOB))` 存储近似 |
| `GET /api/sessions/{id}/request/{messageID}` | 单次调用的请求快照：`history`（目标之前的消息 + 字节 + 摘要 + 工具名）+ `actual`（provider 上报的 input/cache/output/cost/finish）+ `response`（目标消息 parts）+ `cache_miss`；`llm_log` 仅为配对指针（日志缺失时省略）；非 assistant / 跨会话 → 404 |
| `GET /api/sessions/{id}/timeline` | 人话时间线：`totals`（轮数/步数/工具数/峰值/账单/cost/工具输出字节）+ `turns`（按 user 切轮的工具/文件/命令/结论/ctx）+ `steps`（每步序号/id/轮次/ctx/输出/工具）；未知会话返回空切片不 500 |
| `GET /api/sessions/{id}/memory-stats` | 记忆健康：MEMORY.md 解析（条目/分节/大小）+ 本会话 read/write 事件 + 文档覆盖率 + 确定性 lint 结果 + 上下文效率摘要（prompt/峰值/cache/工具输出/推理）。MEMORY.md 缺失返回 `found:false`，不 500；目录漂移时按 `project.worktree` 回退 |
| `GET /api/llm-logs/{index}?session=` | 单条系统提示按注入标记分类为 segments：[{label, bytes, text}]（label：基础提示/环境信息/指令（全局\|项目）:路径/技能列表/系统提示；拼接 text 还原全文）；index = 跨来源合并序（**时间为主键**、等时按来源文件名稳定排序；v1 logfmt 与 v2 JSONL 同序）；index 是当次响应的快照位置，追加型单调写入下稳定，若出现迟到的更早时间记录会整体位移；跨 session / 越界 → 404 |
| `PATCH /api/sessions/{id}` | 重命名，body `{"title":"..."}`，仅改 title |
| `DELETE /api/sessions/{id}` | 单事务级联删 part→message→todo→session |

## 交互要求（用户拍板，勿擅自改）

1. **详情页分页**：默认从第一页显示（会话开头），点 next 向后翻。分页条**右下对齐**。
2. **列表过滤**：标题搜索 + **仓库名下拉** + **月份下拉**（YYYY-MM，按 time_updated 归属）+ **仅主会话勾选**（2026-10-20 拍板：隐藏 subagent 子会话，默认勾选，API `top=1`）。**不要 model / agent 过滤**（已删除，勿恢复）。2026-09-18 拍板：directory 下拉升级为**仓库名下拉**（basename 分组、同仓库多路径合并计数），列表 directory 列仍显示完整路径；API 保留 `dir` 参数与 `repos` facet。
3. **列表 title 列最宽**（55%）；directory / model 列 ellipsis 截断（140px，悬停 title 属性看全值）。
4. **详情页区分"对话"与"AI 行为"**（2026-09-07 用户方案 A）：
   - 用户消息与 AI 文字回复**同宽**（对话层），用户消息底色 `#16202b` 区分；
   - 消息角色取 API 顶层 `role`（2026-10-20 起，v2 无 data.role）；v2 用户消息正文/附件在 `data.text` / `data.files`（附件渲染 name chip），头部模型名兼容 `data.modelID`（v1）与 `data.model.id`（v2）；
   - AI 行为（thinking / tool / patch）缩进 + 左侧引导线（行为层，`.behave`）；
   - thinking 折叠（summary "thinking"）；
   - 工具调用折叠：状态 + 工具名 + title 作摘要，body 为 pretty JSON 的 input / output，输出 64KB 截断 + "show all" 按钮；工具名读 `name ?? tool`、输出读 `state.output ?? state.content`（2026-10-20 起双代兼容）；
   - patch 渲染为变更文件 chip（数据只存 hash + files，**无 diff 正文**，不要尝试做 diff 视图）；
   - step-start / step-finish 不渲染；**compaction 渲染为标记**（2026-10-20 拍板改：原"不渲染"作废）——v1 part（无摘要正文）渲染为琥珀色标记行，v2 顶层 compaction 行渲染为独立分隔条、摘要 `<details>` 可折叠；曲线琥珀虚线标记同步（两代都有）。
5. **删除 / 重命名入口**：详情页头部 `✏ rename`（prompt 输入）+ `🗑 delete`（confirm 确认，成功后跳回列表）。删除**永久性**，无回收站。
6. ~~**详情页用户输入索引面板**~~（2026-09-12 拍板；**2026-10-22 移除**，见 `docs/sessions/iterations/002-remove-input-index/`）：
   - **已移除（2026-10-22）**：左侧面板占宽、与 001 的请求快照/报告视图重复；UI + `/user-inputs` 接口 + store 方法 + 测试一并删除，详情页正文改为左右各留 10%（80% 宽）。以下为历史要求，**勿再实现**。
   - 列出**全会话** role=user 消息摘要（snippet 两行截断，悬停看全文），非仅当前页；
   - **悬停全文预览**（2026-09-12 追加拍板）：鼠标悬浮条目 120ms 后弹出预览层，显示完整输入，`max-width 560px / max-height 70vh` 内部滚动；全文按需懒加载（`user-inputs/{messageID}`），前端 `fullTextCache` 缓存，同一会话内二次悬浮不再请求；未超 200 字符的条目直接用 snippet 不发请求；弹层在条目右侧、视口内自动收边，可移入弹层滚动查看（移开 250ms 后关闭）；
   - 点击条目：跳到该消息所在页（hash `?o=N`）+ 页内 scrollIntoView 定位 + 短暂高亮（flash）；
   - 跨页定位依据 user-inputs 的 `index`（全会话消息序号，与 messages 同排序键）：`page = floor(index / PAGE)`，页内按消息 `data-mid` 属性匹配；
   - 形态：可折叠面板（默认展开，折成 ☰ 小按钮，状态存 localStorage `idx-open`）；窄屏 (<1200px) 自动折叠；条目字号 14px（2026-09-12 反馈：原 240px/12px 偏窄小）；
   - **三栏比例布局**（2026-09-12 拍板：正文不居中、吃满剩余宽度）：`| 8px | 面板 | 间隙 | 正文（吃满） | 16px |`，全部尺寸收进 CSS 变量随视口伸缩（单一真相源）：
     - 面板 `--idx-w: clamp(260px, 16.7vw, 340px)`（1920≈321 / 2560=340 / 1366=260）
     - 间隙 `--idx-gap: clamp(24px, 2vw, 56px)`（1920≈38 / 2560≈51）
     - 展开/收起由 `#app` 的 `idx-open / idx-closed` 状态类切换 `margin-left`（收起时按 ☰ 按钮宽 28px 计算，不留大洞）；无 JS 测量、无固定坐标，任意设备按比例适配；
     - 列表页不居中改动（无状态类，居中 1280）；
   - 当前页包含的条目高亮（按 offset 判断，无 IntersectionObserver）；
   - 面板 fetch 与消息 fetch 并行，不阻塞首屏；列表页不渲染面板。
7. **详情页上下文构成面板**（2026-09-15 拍板：先端点验证再做前端，两步走）：
   - 入口：详情页 actions 里 `📊 context` 按钮，**懒加载**（点击才 fetch `context-stats`，再点收起，重开重新 fetch，符合"刷新即查询"）；
   - 面板在主栏顶部（会话头下方），内容自上而下：摘要行（最后轮 input+cache=当前上下文 / 峰值 / 轮数 / 存储字节 / compaction 次数）→ 上下文增长曲线 → 类型占比条+图例 → largest parts → 工具表；
   - 曲线：每条 assistant 消息的**真实上下文 = input + cache.read + cache.write**（input 不含缓存，单看有未命中假象；2026-09-15 修正），**每点可点击跳到对应消息**（同页 flash / 跨页 `?o=N`，复用会话序号跳转，依据 index=全会话消息序号）；compaction 轮为琥珀色虚线标记；
   - 字节构成（types/tools/top_parts）是**存储字节近似**，UI 不得标称"上下文字节"；精确上下文大小以曲线（input+cache）为准（session.tokens_input 是账单累计≠当前上下文）；
   - 跳转目标含 assistant 消息 → `data-mid` 现在渲染在**全部**消息上（原来只有 user 消息有）；
   - 前端纯 SVG（`createElementNS` + viewBox 600×120 `preserveAspectRatio=none`），无图表库。
8. **详情页记忆健康面板**（2026-10-20 拍板：独立 `🧠 memory` 按钮，不并入 `📊 context`）：
   - 懒加载 `GET /api/sessions/{id}/memory-stats`，再点收起；重开重新 fetch；
   - 顶部摘要：MEMORY.md 路径/大小/条目数、读取次数/字节、文档覆盖 `linked/total`；
   - 徽章：read-ahead、write-back、errors/warnings、死链、孤儿、Tracking 已闭环；
   - 事件列表：`#消息序号 · read/write · scope · path · bytes`，点击跳到对应消息；
   - lint 列表：错误红/警告琥珀，最多 30 条，显示 code/path:line/message；
   - 上下文摘要：当前/峰值、cache 命中率、存储字节、工具输出、推理、MEMORY 读/存储占比；
   - 规则真相源是 `internal/sessions/memory`（与 `cmd/memory-lint` 同一实现），前端不自行判定。

9. **详情页消息流内联"调用条"**（2026-09-16 拍板：合并 prompt 与调用详情，方案 A——独立 📜 prompts 面板**已删除**，勿恢复）：
   - 每条 assistant 消息头部一条 `⚡ 调用条`：in = input+cache（真实上下文口径，同 📊 context 面板）· out，tokens 缺失的 provider 只显示提示词入口；
   - 服务端把该次调用与日志记录按**时间贪心配对**（每条 assistant 消息 = 一次 LLM 调用，实测 assistant 数 = step 数；日志时间 ≤ 消息时间的最近一条，一条日志至多配一次；辅助请求排除配对——v1 按提示内容特征识别 title，v2 按 JSONL `kind` 识别 title/compaction/generate），messages 响应里 assistant 消息带 `llm_log`；
   - 配对是**推定非实录**（日志无 messageID），按钮悬停注明"按时间就近关联"；
   - 点击 `📜 系统提示 <bytes>` 懒加载该条详情（按标记分类的分段手风琴，见上），再点收起，消息内联展开；
   - 日志不可用（目录缺失/无记录）→ 只降级为无入口，不报错；
   - 数据源（双源合并）：① v1 logfmt——日志目录 `*.log`（滚动归档 + `opencode.log`）中带 `sessionID=ses_`（**无点**）属性行，插件每轮 LLM 请求写一条完整系统提示，opencode 自身日志用 `session.id=`（带点）天然区分；② v2 JSONL——`system-prompt/YYYY-MM-DD.jsonl`（见"数据源事实"）。两源记录合并后按时间稳定排序、全局 index 连续；增量解析：归档/旧 JSONL 解析一次，活跃文件只读新增尾部，文件变小即 rotate/截断重置；opencode.log 单文件 ~159MB，首次全量解析后走缓存；
   - `-log` flag 指向日志目录（传文件路径则自动取其父目录），默认 `~/.local/share/opencode/log`；
   - **详情分类**（2026-09-15 拍板保留）：点开后按注入标记切成**手风琴分段**——基础提示（provider 模板，首个标记前的头部）/ 环境信息（`Here is some useful information…<env>`）/ 指令（每个 `Instructions from: <path>` 一段，路径含 `~/.config/opencode/` 标"全局"否则"项目"）/ 技能列表（`<available_skills>`）/ 无标记整条归"系统提示"；分段无缝拼接还原全文（logfile.Segments 纯函数，有单测）。实测该会话 33.9KB 底座构成：基础 8.6K + 环境 0.3K + 全局 AGENTS 4.9K + 项目 AGENTS 2.7K + memory-mechanism 6.2K + **技能列表 11.2K（最大头）**。

10. **详情页三视图（2026-10-22 拍板：一个主页 + 两个聚焦模式，不设平级 Tab）**：
    - `thread`（默认）：现有对话页 + 顶部 `🧭 时间线` 按钮（进 report）；每条 assistant 的调用条增加 `📤 本次请求` 与 `🔍 单步`
    - `step`：左侧步骤索引 + 右侧「请求在上、返回在下」垂直堆叠（2026-10-22 改：原左右两栏把请求挤到 ~430px），从任意一步进入，「回到对话」回 thread 并定位
    - `report`：轮次卡片 + 步骤链，点卡片展开，点步骤行进 step
    - 路由沿用 `?o=`：`?view=report`、`?view=step&at=<index>`；切换视图保留锚点，刷新/分享不丢
    - 默认行为不变：不点按钮就是 thread，现有分页、三栏、按钮不受影响

11. **用量优先的主界面（2026-10-27 拍板，003）**：
    - 单列表 + 时间切换 `[今日][近7天][全部]`，默认 `今日`；切换同时控制汇总和每行数字，列头随范围变（今日/近7天/累计）。
    - 每行：标题（+ `● 运行中` / `sub` 标记）、副行 `仓库 · 模型 · 调用次数`（sub 再带 `↳ 父会话标题`）、本期 in/out/cache/total、最后活跃；**不显示** directory/agent/msgs/cost（详情页仍有 cost/msgs）。
    - 汇总条：本期总消耗、input/output、调用次数（`全部` 省略）、会话数、`cache ... · reasoning ...（已计入总消耗）` 脚注；跟随 repo/q/top/month 过滤（过滤后全集，不是当前页）。
    - 排序默认 `按消耗`（本期 total 降序，total = input + cache read/write + output + reasoning），可切 `按最近`（time_updated 降序）。
    - subagent **独立成行、默认显示**（2026-10-27 改；原“仅主会话默认勾选”作废）；勾“仅主会话”后从列表和汇总同时隐藏。
    - 今日/近7天只列有 assistant 调用的会话；月份下拉只在 `全部` 出现，period scope 不发送/忽略 month。
    - 运行中标记 = `time_updated > time_idle` 且 10 分钟内有更新；静态判断，不轮询。
    - 口径：input 不含 cache，output 不含 reasoning；总消耗 = input + cache read/write + output + reasoning（2026-11-07，005）；今日/近7天按消息 `time_created` 归属，`全部` 用 `session.tokens_*` 累计；标题/摘要辅助请求 <1% 不计入本期。

12. **详情页长会话导航（2026-11-05 拍板，004）**：
    - 只在 `thread` 视图出现：固定底部翻页条 + 右侧导轨；step/report/list 不显示。
    - 50 条消息/页不变，`?o=` 路由不变；新增首/尾页、页码输入跳转、`[` / `]` 翻页、`Shift+[` / `Shift+]` 首/尾。
    - 翻页后回到新页顶部；跳转消息用 `scroll-margin-top` 避免被 sticky header 遮挡。
    - 轮次下拉来自 `/timeline.turns`，选中跳到该轮 `index` 对应的 user 消息；跨页自动切页 + flash。
    - 右侧导轨放在详情页右侧 10% 留白内：页码刻度 + 当前页 thumb + 轮次起点标记；悬停显示页码/轮次摘要，点击跳页；`<1200px` 隐藏。
    - `/timeline` 后台加载、按会话缓存（最多 8 个）；失败时只隐藏轮次下拉和轮次标记，页码翻页/导轨仍可用。
    - 窄屏 `<900px`：首/尾、轮次下拉、键盘提示隐藏；页码和前后翻页保留。
    - 本次同时修正两个旧分页偏移问题：请求快照历史行跳转用 `page*PAGE`；单步视图“回到对话”用 `floor(index/PAGE)*PAGE` 作为消息 offset。

13. **会话用量总消耗（2026-11-07 拍板，005）**：
    - 汇总条 + 每行新增 cache、总消耗；in/out 列保持原口径（input 不含 cache、output 不含 reasoning）。
    - `total = input + cache_read + cache_write + output + reasoning`，由服务端计算并随 `/api/sessions` 下发；前端不自行加总。
    - “按消耗”排序改用总消耗，缓存主导的会话按真实处理量排序。
    - `scope=today/7d` 按 assistant 消息五分量求和；`scope=all` 用 `session.tokens_*` 累计（含标题/摘要辅助请求）。

## 配色规范（2026-09-07 用户确认：行为区层次配色）

| 元素 | 值 |
|---|---|
| 背景 / 面板 / 文字 | `#111418` / `#1a1f26` / `#d6dbe1` |
| 次要文字 | `#7b838c` |
| 行为区引导线 | `rgba(77,163,255,.45)`（半透明 accent 蓝） |
| thinking 文字 + 折叠条 | `#8b98ad`（灰蓝，弱化） |
| 工具状态 | completed `#7ec699` 绿 / running `#e0b04a` 琥珀 / failed·error `#e5735f` 红 / 其他默认灰 |
| 用户消息底色 | `#16202b` |
| 危险按钮（删除） | `#e5735f` 文字 + `#5a3a35` 边框 |
| 索引面板当前条目 | `--user-bg` 底 + `--accent` 左边线；flash 高亮 `--accent` outline |

### 三区身份色（2026-09-12 追加，替换上表"行为区引导线""用户消息底色"两项及 flash 高亮）

语义：用户=蓝（人输入），AI=紫（机器），索引面板=下沉灰（导航 chrome 不抢戏）。三色收敛为 CSS 变量，可单独调。

| 元素 | 值 |
|---|---|
| 用户消息 | 底色 `#172b40` + 左边条/角色标签 `#4da3ff`（蓝） |
| AI 消息 | 底色 `#1d1b29` + 左边条/角色标签 `#a78bfa`（紫） |
| AI 行为引导线 | `rgba(167,139,250,.45)`（紫，替换旧半透明蓝） |
| 索引面板 | 底色 `#0b0e13`（比页面 `#111418` 更深的下沉灰） |
| 索引条目 hover / 当前 | hover `rgba(77,163,255,.08)`；当前条目 `--user-bg` 底 + `#4da3ff` 左边线 |
| 跳转 flash 高亮 | 按消息身份色 outline：用户蓝 / AI 紫 |
| 不变项 | 工具状态色、thinking 灰蓝、chip、危险按钮、列表页配色 |

## 安全与数据约束

- DB 以 `mode=rw` 打开（**不建库**：路径不存在直接报错；`mode=rw` 不是 `ro`，有写能力），`busy_timeout(5000)` 与运行中 opencode 共存。
- 只绑 `127.0.0.1`；前端动态内容一律 `textContent`，禁 `innerHTML`。
- 表格总宽 = 容器宽（`width:100%`，**零和分配**）：给某列大百分比会挤压其他列，调宽度先想清楚让谁让位。

## 目录结构

```
workbench/
├── main.go                     # 工作台参数（-addr/-pass/-dsn/-db/-log）、embed static、路由装配
├── internal/webui/             # 全局单口令认证 + ETag 静态托管
├── cmd/memory-lint/            # 记忆索引确定性校验 CLI（pre-commit / memory-guard / 面板共用）
├── docs/sessions/              # 产品总纲 + 每次迭代的 proposal/design/tasks/原型
│   ├── VISION.md
│   ├── README.md               # 本文件（需求档案）
│   └── iterations/<NNN>-<slug>/
├── internal/sessions/memory/   # MEMORY.md + archive 解析、链接/状态/长度/孤儿/重复 lint、baseline
├── internal/sessions/store/    # 全部 SQL（v1/v2 双代读取：session_v2/session_message + 旧表）
├── internal/sessions/logfile/  # opencode 日志解析（v1 logfmt + v2 JSONL 双源 / 增量缓存 / 全局 index）
├── internal/sessions/web/      # JSON API（PATCH/DELETE、context-stats、llm-logs、messages 配对）
├── internal/sessions/testdb/   # 测试 fixture（schema 子集 + 种子数据）
└── static/sessions/            # index.html / app.js / style.css（embed）
```

## 已知踩坑（改代码前先看）

- modernc.org/sqlite 不能把 TEXT 列直接 `Scan` 进 `json.RawMessage` → 经 `sql.NullString` 中转。
- 起服前先 `fuser -k 7799/tcp`：僵尸旧二进制占端口时新实例 bind 失败，curl 却打到旧进程（路由 405 / 数据旧），日志见 "address already in use"。
- `pgrep -f <bin名>` 会自匹配当前 shell 命令行，判进程用 `ss -tlnp`。
