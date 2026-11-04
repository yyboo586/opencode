# 工具调用审计机制（tool-audit）

> 2026-11-04 定稿。决策记录：D1=库 + CLI，D2=`~/.config/opencode/docs/tool-audit.md`，D3=先不动 `local-session`，D4=viewer 保留为兜底。
> 本文记录机制与设计；具体审计流程见 `~/.config/opencode/skills/tool-audit/SKILL.md`。
> 历史分析：`archive/tool-stats-analysis-2026-09.md`（2026-09 统计快照；现行机制以本文为准）。
> 历史分析：`archive/tool-call-analysis-2026-10.md`（2026-10 工具调用盘点；现行规则见 `AGENTS.md` / `tool-first`）。

## 1. 解决什么问题

历史会话里的工具调用存在三类问题：

1. **选错工具**：shell `grep` 代替原生 `grep`，`sed -n` 代替 `read`，`ls/find` 代替 `glob`。
2. **容易出错的用法**：`edit` 的 oldString 不匹配、`docker exec` 缺 `-i`、heredoc 卡在 `>`、DB 查询无 `LIMIT`、日志整文件 `cat`。
3. **重复与上下文膨胀**：同一命令反复执行、反复读同一文件、大输出直接灌入上下文。

`tool-audit` 的目标是：**周期性从 `opencode.db` 聚合这些模式，产出可审核的规则/模板提案，而不是每次手写一段长提示词。**

## 2. 分层

```text
消费层
  local-session（单会话：summary/turn/step/raw）
  tool-audit（跨会话：统计/失败模式/规则提案）
        │
        ▼
共享数据层
  lib/opencode_db.py   库：连接、布局探测、查询、JSON 归一化
  bin/opencode-db      CLI：sessions / messages / parts / tool-calls / self-check
        │
        ▼
存储层
  opencode.db（SQLite，只读）
  viewer API（可选，对照/兜底）
```

| 层 | 负责 | 不负责 |
|---|---|---|
| `opencode_db.py` | 连接、探测表布局、按 session 取数、归一化 `Session/Message/Part/ToolCall` | summary/turn/step、审计指标、规则提案 |
| `opencode-db` | 把库能力暴露成可组合命令，输出 JSON | 业务分析 |
| `local-session` | 单会话呈现 | 跨会话统计 |
| `tool-audit` | 聚合、失败分类、规则提案 | 解析原始 JSON |
| `tool-first` | 运行时选工具 | 读历史 |
| `AGENTS.md` §4 | 常驻短规则 | 存数据 |

## 3. 数据源与布局探测

默认直接读 `~/.local/share/opencode/opencode.db`（只读 URI + `PRAGMA query_only=ON`）。不依赖 viewer 启动、端口或登录。

当前 DB 是**混合布局**，不能按版本号硬编码：

| 数据 | 位置 | 说明 |
|---|---|---|
| 会话元数据 | `session_v2`（新）/ `session`（旧） | `session_v2` 是超集；`session` 中不在 `session_v2` 的会补进来 |
| 旧会话消息 | `message.data` | `data.role` / `time` / `agent` / `model` |
| 旧会话 part | `part.data` | `type=tool`，`tool`、`callID`、`state` |
| 新会话消息 | `session_message.data` | `type=user/assistant/synthetic`，`data.text` / `data.content` |
| 新会话 part | `session_message.data.content[]` | 近期会话把 reasoning/tool 内联在 content 数组里 |
| 未来 V2 part | `session_part` | 当前 0 行；启用后由适配分支接管 |

探测顺序（`detect_layout()`）：

1. `part` 有行 → parts 用 `part`；否则 `session_part`。
2. `message` 有行 → messages 用 `message`；否则 `session_message`。
3. `session_v2` 有行 → sessions 用 `session_v2`；否则 `session`。
4. 探测 `part.message_id` 是否能 join `session_message`，记录 `session_message_parts`。
5. 若 `part` / `session_part` 都没有该 session 的行，回退解析 `session_message.data.content[]`。

`opencode-db self-check` 会打印布局、表计数和样本；未知布局要 fail-fast，不能静默返回空。

## 4. 共享库 API

```python
from opencode_db import DB

with DB() as db:
    for s in db.iter_sessions(repo="rbiotserver", since=..., top=True):
        for call in db.iter_tool_calls(s.id):
            ...
```

| API | 返回 | 说明 |
|---|---|---|
| `iter_sessions(repo, directory, since, until, top, limit)` | `Session` | `repo` 按目录 basename；`since/until` 是 epoch ms；`top=True` 只主会话 |
| `iter_messages(session_id, limit)` | `Message` | 先 `message`，空则 `session_message` |
| `iter_parts(session_id, type, limit)` | `Part` | `part` → `session_part` → 内联 content |
| `iter_tool_calls(session_id, limit)` | `ToolCall` | `type=tool` 的投影，含归一化工具名 |
| `session(session_id)` | `Session` | 单会话元数据 |

`ToolCall` 字段：`tool`（原始）、`tool_norm`（`bash`→`shell`）、`status`、`input`、`output`、`metadata`、`time_start/end`、`duration_ms`、`output_bytes`、`exit_code`、`error_kind`。

`error_kind` 只做基础分类：`hard_exit` / `shell_nonzero` / `edit_interface` / `tool_error` / `web` / `environment` / `running`。更细的归因留给 `tool-audit`。

## 5. CLI

```bash
~/.config/opencode/bin/opencode-db self-check
~/.config/opencode/bin/opencode-db sessions --repo rbiotserver --since 2026-10-01 --limit 20
~/.config/opencode/bin/opencode-db sessions --top 0 --limit 10
~/.config/opencode/bin/opencode-db messages <session-id> --limit 20
~/.config/opencode/bin/opencode-db parts <session-id> --type tool --limit 20
~/.config/opencode/bin/opencode-db tool-calls <session-id> --tool shell --limit 50
~/.config/opencode/bin/opencode-db tool-calls <session-id> --json --limit 5
```

- `--json` 默认去掉 `raw`；需要原始 JSON 时加 `--raw`。
- `tool-calls` 的 `--tool` 按 `tool_norm` 过滤。
- 只读；不修改 DB、不写配置。

## 6. 审计维度

| 维度 | 看什么 | 产出 |
|---|---|---|
| 工具选择 | shell grep / sed -n / ls/find 的占比；可替代率 | 规则或模板 |
| 失败模式 | `edit` oldString 不匹配、shell 非零退出、`read` 找不到文件、`webfetch` 404、`docker exec`/heredoc 卡住、DB 权限/语法错误 | 前置检查、命令模板、禁用项 |
| 重复低效 | 同一命令重复、反复读同一文件、反复 build/test、长轮询 | `poll-until`、`build-test`、`db-query` 模板 |
| 上下文 | 单次输出字节、调用/会话、工具输出占可见文本、peak context、大 diff/日志/结果集 | 调用预算 + 输出预算 |
| 用户纠正 | “不对 / 重新 / 我说的是…” 的场景 | 补规则或改流程 |

## 7. 指标与基线

基线来自 `tool-first` skill 的 2026-10 统计；审计时对比 current / baseline / target：

| 指标 | 基线（2026-10） |
|---|---:|
| shell 占比 | 50.5% |
| v2 原生 grep | 463 次 |
| v2 shell 检索占 shell | 38.8% |
| 宽松可替代 | 34.9% |
| edit oldString 失败 | 449 次 |
| 重复多余 | 1,427 次 / 241 会话 |
| peak context p90 | 360K |

脚本/技能改动后，约定 2 周或 N 个会话复跑一次。

2026-11 上下文基线（50 个主会话，11-02 → 11-04；含机制迁移会话；快照 2026-11-04 17:20，重跑会因当前会话增长略高）：

| 指标 | 基线 | 目标（20 会话后） |
|---|---:|---:|
| 工具调用/会话 | 164（中位 113，p90 501，最大 608） | ≤120 |
| 工具输出占可见文本 | 86.6%（会话中位 90.2%） | ≤80% |
| 工具入参 | 4.0MB（edit 1.44 / write 0.95） | 下降 |
| edit 次数/会话 | 34（失败 36，2.1%） | ≤20 |
| 全量 read 占比 | 43.7%（385/882） | ≤30% |
| shell 搜索 vs 原生 grep | 约 2,160 vs 160 | shell 搜索占比下降 |
| 单次输出 ≥30KB | 26 次（0.3%） | 不上升 |
| cache read / 成本 | 14.7 亿 token / $9.69 | 下降 |

口径：

- **工具输出占可见文本** = `tool output bytes / (tool output + user text + assistant text)`；是累计字节，不是某一刻的 peak context。
- reasoning 是模型生成内容，单列统计，不计入“可见文本”分母。
- 工具入参（`edit` / `write` 的 old/new/content）单列，避免和工具输出混在一起。
- 含本次分析会话；冻结窗口时用 `--since/--until`。

复跑：

```bash
python3 ~/.config/opencode/skills/tool-audit/scripts/context_share.py --limit 50 --top 10
```

## 8. 提案与应用

`tool-audit` **只产出提案**，不自动改规则。提案格式：

| # | 层 | 现状 | 建议 | 证据 | 预期收益 | 成本 | 回滚 |
|---|---|---|---|---|---|---|---|
| 1 | `AGENTS.md` §4 | ... | ... | session id + 次数 + 命令样例 | ... | ... | ... |
| 2 | `tool-first` | ... | ... | ... | ... | ... | ... |
| 3 | 模板/脚本 | ... | ... | ... | ... | ... | ... |

- 层分流：常驻短规则进 `AGENTS.md` §4；决策表/正反例进 `tool-first`；固定动作进模板脚本。
- 证据阈值：≥20 次或 ≥3 个会话，或有明确失败模式；单会话不算证据。
- 用户明确批准后才改文件；不自动 commit。
- 附“不建议改”清单，避免规则抖动。

## 9. 失败处理与性能

| 问题 | 处理 |
|---|---|
| DB 不存在/不可读 | 明确报错；提示路径；不静默回退 |
| 未知布局 | `self-check` 打印计数与 join 结果，fail-fast |
| JSON 解析失败 | 计数并跳过，不让单条坏数据中断全量审计 |
| viewer 不可用 | DB 是默认路径；viewer 只作对照 |
| 7GB DB | 按 `session_id` 查询，走 `part_session_idx` / `session_part_session_message_idx`；禁止无过滤全表扫 |
| 大输出 | `tool-audit` 只保留 `output_bytes` 和首行摘要，不把全文留在内存 |

## 10. 落地顺序

1. 本文档 + `lib/opencode_db.py` + `bin/opencode-db`（已完成）。
2. `tool-audit` skill（已完成）。
3. 用小样本跑第一份审计，和 2026-10 viewer 报告对比口径。
4. 再收编 `local-session` 的 DB 路径（保留 viewer）。
5. `session_part` 真正有数据后，只加适配分支，消费者不动。

## 11. 与其他 skill 的关系

| 文档/工具 | 关系 |
|---|---|
| `tool-first` | 运行时选工具；本机制改它的规则 |
| `local-session` | 单会话取证；本机制可调用它下钻 |
| `tool-audit` | 跨会话审计 + 提案 |
| `tdd` / `code-review` | 不相关，各管各的 |

## 12. 已知限制

- `session_part` 当前为空；未来启用后需要补 V2 parts 适配分支。
- 新会话的 part 内联在 `session_message.data.content[]`，不是独立表；解析逻辑集中在 `_iter_inline_parts`。
- `Session.model` 是 JSON 字符串，消费者需要时自行解析。
- 全量审计的耗时取决于会话数；先顺序跑通，再考虑按 session 分片并发。
