---
name: session
description: 读取本机 OpenCode 会话记录（看列表、摘要、单轮、原文或接手上次会话），也可把讨论整理成记忆候选，经用户勾选后才写入。触发：读/查 session、上次会话、接手会话、会话复盘整理、沉淀进记忆。
---

# session — 会话读取与沉淀

> 读原始会话看 `references/read.md`；沉淀成记忆看 `references/distill.md`。
> 沉淀写入规则以 `tracking-memory` skill 为准；本 skill 只负责读取/解析会话，不做效率分析。
> 会话效率审计（长轮/重复/工具错误）与规则/skill 体检见 `rules-audit` skill（`~/.config/opencode/skills/rules-audit/references/audit/`）。

## 先判断模式

| 用户意图 | 模式 | 读取 |
|---|---|---|
| 看 / 读 / 查 / 摘要 / 单轮 / 原文 / 上次会话 / 按关键词找会话 | read | `~/.config/opencode/skills/session/references/read.md` |
| 接手 / 继续上次会话 | read | 先 `context` 拿接手摘要，再看 `summary` |
| 提取 / 分析 / 整理 / 沉淀 / 写进记忆 | distill | `~/.config/opencode/skills/session/references/distill.md` + `tracking-memory` skill |
| 历史会话沉淀 | read 定位 → distill | 先 read，再 distill |

- read 模式只读，不写记忆；默认摘要，按需下钻。
- distill 模式默认不写；必须用户勾选，并加载 `tracking-memory` skill；不自动 commit。
- “分析 / 整理”不明确时先问：只读总结 → read；要写进记忆 → distill。
- 范围不明确时先问，不读全量会话。

## 数据源与安全

- 读取：默认 SQLite（`~/.local/share/opencode/opencode.db`），脚本 `~/.config/opencode/skills/session/scripts/session.py`；只读、默认摘要、凭据脱敏。
- viewer / workbench 不是前置条件；需要请求快照时再用 workbench `7799`，不要为读摘要启动 `7788`。
- 常用命令：`list` / `search` / `summary` / `turn` / `step` / `context`（接手摘要） / `raw`。
- `context` 只做接手索引；关键结论回到 `summary` / `turn` / `step` 核对（边界见 `references/read.md`「context 的边界」）。
- 沉淀：只写用户选中的条目；索引、模板、lint 以 `tracking-memory` skill 为准。
- 会话可能含真实凭据；回复里用 `***` 代替，不贴全文。
