---
name: session
description: 只读查看本机 agy 与 OpenCode 历史会话（列表、搜索、摘要、单轮、原文或接手会话）。沉淀或写入记忆请走 tracking-memory。触发：读/查 session、上次会话、接手会话。
---

# session — 会话只读查看（`agy` 适配版）

> 本 skill 只负责读取/解析会话（纯只读），不写记忆。
> 会话沉淀/回溯写记忆统一走 `tracking-memory` skill（`~/.config/opencode/skills/tracking-memory/references/sync-and-distill.md`）。
> 本 skill 在 `agy` 中默认读取 `~/.gemini/antigravity-cli/brain/<cid>/.system_generated/logs/transcript.jsonl`，同时支持透传读取 `~/.local/share/opencode/opencode.db`（OpenCode 历史会话）。

## 派发与防失真工作逻辑

- **子 Agent 派发边界（防主会话爆 ctx，免弹框）**：
  - 仅 `list`（找会话 ID）可主会话直跑；
  - 凡读取会话内容（`summary` / `context` / `turn` / `search` / `raw`、接手、复盘、沉淀），**一律派只读子 Agent 执行**，主会话只收结构化摘要 + `session_id + turn/step` 锚点；
  - **固定默认模型（免弹框）**：`Gemini Helium (High)`，`TypeName="self"` + 严格只读禁令（因 `research` 沙箱无法访问工作区外 `brain/` 与 `opencode.db`；用户显式指定模型时覆盖）。
- **三档防失真深度**：
  1. 找会话 / 摸脉络：`list` / `search` / `summary`；
  2. 接手继续做：`context`（含改过文件与全脉络）+ 核对最近 1–2 轮 `turn`；
  3. 复盘 / 取证 / 写记忆：**禁止仅凭 `summary`/`context` 落字**，必下钻相关 `turn` 核对工具实证、报错与后续用户是否改口/纠偏；见截断提示（`已截断，原长 N 字`）且涉关键结论必下钻 `raw --full`，禁凭前半截脑补。

## 模式与入口

| 用户意图 | 做法 |
|---|---|
| 看 / 读 / 查 / 摘要 / 单轮 / 原文 / 上次会话 / 按关键词找会话 | 用下方 `agy_session.py`（默认摘要，按需下钻） |
| 接手 / 继续上次会话 | 先 `context` 拿接手摘要，再看 `summary` |
| 沉淀 / 整理 / 回溯写进记忆 | **转交 `tracking-memory` skill**（读 `~/.config/opencode/skills/tracking-memory/references/sync-and-distill.md`） |

- 范围不明确时先问，不扫全量会话；不写记忆，不自动 commit。

## 命令（双源只读）

```bash
S=~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py
```

```bash
# 读取 agy 会话（默认数据源）
python3 "$S" list [关键词] [--date YYYY-MM-DD] [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--limit 10]
python3 "$S" search <关键词> [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--limit 10]
python3 "$S" summary <conversation-id>
python3 "$S" turn <conversation-id> <轮次> [--full]
python3 "$S" context <conversation-id> [--recent 3]
python3 "$S" raw <conversation-id> <step_index> [--full]

# 透传读取 OpenCode 历史会话（ses_... 自动识别，或显式 --source opencode）
python3 "$S" --source opencode list [关键词] [--date YYYY-MM-DD]
python3 "$S" summary ses_xxxxxxxx
```

- `summary` 输出每轮用户输入摘要、工具调用次数、模型名、以及最后一笔 `PLANNER_RESPONSE` 的 `ctx`（`input_tokens + cache_read_tokens`）。
- 遇到 `truncated_fields` 且确实需要完整字段时，再传 `--full` 读取对应的 `transcript_full.jsonl` 单行，不要整文件读取。
- 链接对话使用 `[<label>](conversation://<conversation-id>)`。
- 会话可能含真实凭据；回复中同样用 `***` 代替，不贴原文凭据。
