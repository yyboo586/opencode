---
name: session
description: 会话读取与记忆沉淀（Antigravity CLI 适配版）：只读检索本机 agy 会话（transcript.jsonl）与 OpenCode 历史会话（opencode.db），输出列表/搜索/轮次摘要/单轮/接手摘要/原文；沉淀模式按 tracking-memory 规则生成候选、经用户勾选后再写。触发：读/看/查 session、上次会话、session 记录、接手会话、会话提取/分析/整理/沉淀、写进记忆。
---

# session — 会话读取与沉淀（`agy` 适配版）

> 沉淀写入规则以 `tracking-memory` skill 为准；沉淀流程复用 `~/.config/opencode/skills/session/references/distill.md`。
> 本 skill 在 `agy` 中默认读取 `~/.gemini/antigravity-cli/brain/<cid>/.system_generated/logs/transcript.jsonl`，同时支持透传读取 `~/.local/share/opencode/opencode.db`（OpenCode 历史会话）。

## 先判断模式

| 用户意图 | 模式 | 做法 |
|---|---|---|
| 看 / 读 / 查 / 摘要 / 单轮 / 原文 / 上次会话 / 按关键词找会话 | read | 用下方 `agy_session.py`（默认摘要，按需下钻） |
| 接手 / 继续上次会话 | read | 先 `context` 拿接手摘要，再看 `summary` |
| 提取 / 分析 / 整理 / 沉淀 / 写进记忆 | distill | 读 `~/.config/opencode/skills/session/references/distill.md` + `tracking-memory` skill |
| 历史会话沉淀 | read 定位 → distill | 先 read，再 distill |

- read 模式只读，不写记忆；默认摘要，不直接灌全文。
- distill 模式默认不写；必须用户勾选，并加载 `tracking-memory` skill；不自动 commit。
- 范围不明确时先问，不扫全量会话。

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
- 会话可能含真实凭据；脚本已做基础脱敏，回复中同样用 `***` 代替，不贴原文凭据。
