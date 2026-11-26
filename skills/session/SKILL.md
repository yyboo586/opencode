---
name: session
description: 会话读取与记忆沉淀：读本机 opencode 会话（摘要/单轮/单步/原文），或把当前会话按 topic 拆成 task/note/topic 候选；读取只读，沉淀需用户勾选后才写。触发：读/看/查 session、上次会话、session 记录、会话提取/分析/整理/沉淀、写进记忆。
---

# session — 会话读取与沉淀

> 读原始会话看 `references/read.md`；沉淀成记忆看 `references/distill.md`。
> 沉淀写入规则以 `memory` skill 为准；本 skill 只负责读取与流程。

## 先判断模式

| 用户意图 | 模式 | 读取 |
|---|---|---|
| 看 / 读 / 查 / 摘要 / 单轮 / 原文 / 上次会话 | read | `~/.config/opencode/skills/session/references/read.md` |
| 提取 / 分析 / 整理 / 沉淀 / 写进记忆 | distill | `~/.config/opencode/skills/session/references/distill.md` + `memory` skill |
| 历史会话沉淀 | read 定位 → distill | 先 read，再 distill |

- read 模式只读，不写记忆；默认摘要，按需下钻。
- distill 模式默认不写；必须用户勾选，并加载 `memory` skill；不自动 commit。
- “分析 / 整理”不明确时先问：只读总结 → read；要写进记忆 → distill。
- 范围不明确时先问，不读全量会话。

## 数据源与安全

- 读取：viewer API / SQLite，脚本 `~/.config/opencode/skills/session/scripts/session.py`；只读、默认摘要、凭据脱敏。
- 沉淀：只写用户选中的条目；索引、模板、lint 以 `memory` skill 为准。
- 会话可能含真实凭据；回复里用 `***` 代替，不贴全文。
