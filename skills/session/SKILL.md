---
name: session
description: 只读查看本机 OpenCode 会话记录（列表、搜索、摘要、单轮、原文或接手上次会话）。沉淀或写入记忆请走 tracking-memory。触发：读/查 session、上次会话、接手会话。
---

# session — 会话只读查看

> 本 skill 只负责读取/解析会话（纯只读），不写记忆、不做效率分析。
> 读原始会话细则见 `references/read.md`；会话沉淀/回溯写记忆统一走 `tracking-memory` skill（`~/.config/opencode/skills/tracking-memory/references/sync-and-distill.md`）。
> 会话效率审计与规则/skill 体检见 `rules-audit` skill（`~/.config/opencode/skills/rules-audit/references/audit/`）。

## 派发与防失真工作逻辑

- **子 Agent 派发边界（防主会话爆 ctx，免弹框）**：
  - 仅 `list`（找会话 ID）可主会话直跑；
  - 凡读取会话内容（`summary` / `context` / `turn` / `search` / `raw`、接手、复盘、沉淀），**一律派只读 `explore` 子 Agent 执行**，主会话只收结构化摘要 + `session_id + turn/msg#` 锚点；
  - **固定默认模型（免弹框）**：`ollama-cloud/deepseek-v4.1-flash:1214#max`（思考强度最大；备用 `opencode-go/deepseek-v4.1-flash#max`；用户显式指定模型时覆盖）。
- **三档防失真深度**：
  1. 找会话 / 摸脉络：`list` / `search` / `summary`；
  2. 接手继续做：`context` + 核对最近 1–2 轮 `turn`；
  3. 复盘 / 取证 / 写记忆：**禁止仅凭 `summary`/`context` 落字**，必下钻相关 `turn`/`step` 核对工具实证、报错与后续用户是否改口/纠偏；见截断提示且涉关键结论必下钻，禁凭前半截脑补。

## 模式与入口

| 用户意图 | 做法 |
|---|---|
| 看 / 读 / 查 / 摘要 / 单轮 / 原文 / 上次会话 / 按关键词找会话 | read 模式：读 `references/read.md` 并调用 `scripts/session.py`（默认摘要，按需下钻） |
| 接手 / 继续上次会话 | 先 `context` 拿接手摘要，再看 `summary` |
| 沉淀 / 整理 / 回溯写进记忆 | **转交 `tracking-memory` skill**（读 `~/.config/opencode/skills/tracking-memory/references/sync-and-distill.md`） |

- 范围不明确时先问，不读全量会话；不写记忆，不自动 commit。

## 数据源与安全

- 读取：默认 SQLite（`~/.local/share/opencode/opencode.db`），脚本 `~/.config/opencode/skills/session/scripts/session.py`；只读、默认摘要、凭据脱敏。
- viewer / workbench 不是前置条件；需要请求快照时再用 workbench `7799`，不要为读摘要启动 `7788`。
- 常用命令：`list` / `search` / `summary` / `turn` / `step` / `context` / `raw`。
- `context` 只做接手索引；关键结论回到 `summary` / `turn` / `step` 核对（见 `references/read.md`）。
- 会话可能含真实凭据；回复里用 `***` 代替，不贴全文。
