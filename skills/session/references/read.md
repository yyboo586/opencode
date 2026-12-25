# 读取本机 opencode 会话（read 模式）

## 核心原则

**默认摘要，全文按需下钻。** 一个 80+ 步的会话全文可能上百万字节，90% 是工具输出噪声。
先给轮次摘要，用户点名某一轮/某一步再读细节。

**SQLite 是默认数据源，不依赖 viewer。** `session.py` 直接只读
`~/.local/share/opencode/opencode.db`；viewer / workbench 只负责人类浏览，
不是读会话的前置条件。

## 数据源

- 默认：`~/.local/share/opencode/opencode.db`（只读）
- 环境变量：`OPENCODE_DB` 可覆盖 DB 路径
- 可选：workbench `http://127.0.0.1:7799` 是人类 UI；当前 `session.py`
  不调用它。需要请求快照/系统提示分段时另议，不要为读摘要去启动 7788。

## 命令

```bash
S=~/.config/opencode/skills/session/scripts/session.py
```

```bash
python3 "$S" list [关键词] [--date 2026-10-21] [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--limit 10]
python3 "$S" search <关键词> [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--role user|assistant] [--limit 10]
python3 "$S" summary <session-id>
python3 "$S" turn <session-id> <轮次> [--full]
python3 "$S" step <session-id> <消息序号|msg_id> [--full] [--system]
python3 "$S" context <session-id> [--max-bytes 12000] [--recent 3]
python3 "$S" raw <session-id> <消息序号|msg_id> [--full]
```

- `list` 日期过滤按更新时间：`--date` 单日，`--since` / `--until` 区间（含端点），可与关键词、`--limit` 组合。
- `search` 按关键词检索消息正文与工具命令/路径（只读、摘要截断），输出会话 id / 时间 / 角色 / 轮次 / 消息序号；需要按内容找会话时优先用它，不要直接 `sqlite3` 或 `rg` 查 `opencode.db`。
- `summary` 的 `#` 是轮次（0 基），`起始消息` 同时给出 `messageID` 和消息序号。
- `turn` 的 `<轮次>` 来自 `summary` 的 `#`。
- `step` 的 `<消息序号>` 来自 `summary` 的 `起始消息 (#N)` 或 `turn` 里的 `#N`；
  也接受 `msg_...`。
- `context` 是接手摘要：最后结论 + 用户请求 + 改过文件 + 工具统计 + 最近 N 轮。
- `--full` 关闭文字/工具输出截断；`--system` 仅为兼容保留，SQLite 模式
  没有请求快照，会明确提示。
- `raw` 默认截断工具输出；用户没要全文就不要加 `--full`。
- 会话效率审计/长轮分析不属于本 skill：见 `~/.config/opencode/skills/rules-audit/SKILL.md` 与 `~/.config/opencode/skills/rules-audit/references/audit/`。

## 读取层级

| 层 | 命令 | 内容 | 典型体积 |
|---|---|---|---|
| L0 | `list` | 标题 / id / 时间 / 消息数 | 1–10 行 |
| L1 | `summary` | 总览 + 每轮：问题/步数/工具/结论/ctx | 1–3KB |
| L2 | `turn` | 该轮用户原话 + AI 文字 + 工具名/首行 | 2–10KB |
| L3 | `step` | tokens + parts（文字/思考/工具） | 3–15KB |
| L4 | `raw` | 单条消息原文 | 按需 |
| 接手 | `context` | 最后结论 + 用户请求 + 改过文件 | 默认 ≤12KB |

## context 的边界

- `context` 是接手摘要，不是分析报告；不要用它替代 `summary`。
- `context` 只当索引入口：要引用关键结论时，先用 `summary` 找到轮次，
  再 `turn` / `step` / `raw` 核对。
- `summary` 有每轮 `messageID`；`context` 只有 session id 和轮次号，
  不能单独作为证据锚点。
- `context` 与原始消息冲突时，以 `raw` / `step` 为准。
- **防失真底线**：复盘、取证或写入记忆时，禁止仅凭 `summary` / `context` 落字，必须下钻相关 `turn` 核对工具实际结果、错误退出码与后续轮次用户是否改口/纠偏；遇到 `已截断` 提示且涉及关键结论/报错/数值时必须下钻查看，不得凭前半截脑补。
- **子 Agent 派发**：仅 `list` 可主会话直跑；凡读会话内容一律派只读 `explore` 子 Agent（固定默认 `ollama-cloud/deepseek-v4.1-flash:1214#max`，备用 `opencode-go/deepseek-v4.1-flash#max`，免弹框；用户显式指定时覆盖）。

## 输出约定

- 直接转述脚本结果，**不要原样 dump JSON**。
- 引用数字时保留口径：tokens / 字节 / 次。
- 摘要里必须保留 `messageID` 和 `#序号`，否则无法下钻。
- 工具输出默认截断；用户没要全文就不要加 `--full`。
- 会话可能含真实凭据（密码、内网 IP）。**不要在回复里复述**，用 `***` 代替。
- SQLite 模式没有“发出去的请求”快照；`step` 只给实际 tokens 和 parts，
  不要声称看到了系统提示全文。

## 失败处理

- 脚本报 `找不到 opencode.db`：确认 `OPENCODE_DB` 或默认路径，不要猜。
- 找不到会话：换关键词或 `--date`；仍找不到就列最近 10 条让用户选。
- 消息序号不存在：先 `summary` 确认范围，不要猜。
- 大会话（上千条消息）`summary` 仍应是亚秒级；如果明显变慢，先看是否
  误用了 `turn --full` / `step --full`。
- `viewer 7788` 不可用与读会话无关，不要启动它；需要富快照时用 workbench 7799。

## 禁止

- 不要 `SELECT *` 全表扫 3GB 的库；脚本已按会话过滤。
- 不要默认读全文/全轮；先摘要。
- 不要把整个会话贴进回复；只贴用户问的那一段。
- 不要修改 `opencode.db`（脚本以只读模式打开）。
- 不要为了绕过脚本手写 SQL/schema 查询；先检查脚本是否缺命令，缺了再补。
