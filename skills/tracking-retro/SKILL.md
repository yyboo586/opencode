---
name: 回溯组装 tracking
description: 从多个历史会话回溯组装 tracking 文档（发版复盘/过程记录/问题台账）：先列来源会话，再由只读子代理提取过程事实，主会话按日期/决策/踩坑组装，最后按 memory 规则写盘并同步索引。触发：记录tracking文档 / 回溯记录tracking / 从会话组装tracking / 整理tracking（回溯） / 把这段发版过程整理成tracking。注意：「直接写tracking」不走本 skill，按 memory 模板直接写。
---

# 回溯组装 tracking

> 适用：把多篇历史会话里的过程事实，组装成一篇 tracking 文档（发版复盘、故障过程、问题台账）。
> 不适用：当前会话即时沉淀（用 `session` skill 的 distill）、直接写当前结论（用 `memory` skill）、代码审核。
> 写盘规则以 `memory` skill 为准；读会话以 `session` skill 的 read 模式为准。
> 样例（Deployment 仓，若存在）：`.opencode/archive/tracking/边缘服务器-1.7.1发版.md`（note-v1；14 篇直接会话 + 3 篇间接素材）。

## 0. 模式判定

| 用户说法 | 模式 | 动作 |
|---|---|---|
| `记录tracking文档` | 回溯组装 | 本 skill：列会话 → 子代理提取 → 主会话组装 |
| `直接写tracking` | 直接写 | `memory` skill：按 task/note 模板写当前结论 |
| `整理这次会话` / `会话沉淀` | 当前会话 distill | `session` skill distill 模式 |
| 不明确 | 先问 | “直接写当前结论，还是从历史会话回溯组装？” |

- 用户说 `记录tracking文档` 但上下文明显只是记一条当前结论时，先问一句是否改走 `直接写tracking`；不要默认扫全库。
- 回溯组装成本高（子代理 + 多会话），范围不明确时先停在“列来源清单”，不要直接读全量会话。

## 1. 开工确认（写前）

先确认五件事，缺一项就停在只读：

| 项 | 说明 |
|---|---|
| 主题 | 发版 / 故障 / 现场 / 其他；一句话目标 |
| 目标文档 | 新建还是更新；路径在 `tracking/` 还是 `archive/tracking/` |
| 时间范围 | 从哪天到哪天；默认最近 7 天，不默认全库 |
| 来源会话 | 直接相关 / 间接素材；先列清单给用户确认 |
| 类型 | 仍在推进 → `task`（task-v2）；已完成复盘 → `note`（note-v1 时间线） |

- 已有文档先读一遍，建立“已记录”基线；不要重复它已有的事实。
- 不确认目标路径/类型/来源，不写盘。

## 2. 列来源会话

- 用 `session` skill 的脚本，不手写 SQL：
  - `python3 ~/.config/opencode/skills/session/scripts/session.py list <关键词> [--date YYYY-MM-DD]`
  - `summary <id>` / `turn <id> <轮次>` / `raw <id> <messageID>`（viewer 不可用时用 `list` / `raw` 的 SQLite 兜底）
- viewer 不可用且要批量读时：在 `/tmp/opencode/` 写只读 dump 脚本，只读 `opencode.db`，按 `session_id` 取 user/assistant 文本；不修改 DB，不 `SELECT *` 全表扫。
- 先按关键词、标题、日期筛；不要扫全库。
- 输出一张清单给用户确认：

| session id | 标题 | 日期 | 直接/间接 | 相关性 |
|---|---|---|---|---|

- 直接相关 = 主题就是这次发版/故障/现场；间接素材 = 只提供背景、对比、旁证。
- 用户不确认时，按高置信度先取直接相关，间接素材标“待确认”，不要静默扩大范围。

## 3. 子代理提取（只读）

- 来源多时，派 2–4 个 `general` 子代理，每个 4–6 篇；不要一个子代理读全部。
- 子代理只读：禁止改文件、禁止 git 写、禁止写 session DB。
- 先给基线：已有 tracking 文档 + 包内 `README.md` / `CONFIG.md` / `CHANGELOG.md`，用于标 `[已记录]` / `[新]`。
- 只取用户消息和助手文字；不取工具输出、命令流水、完整对话。
- 每条一行、带时间；只收过程类事实；排除包内文档已有事实；冲突按后时间覆盖前时间，保留改口。
- 每个子代理输出 ≤60 行；主会话不要把所有会话全文灌进上下文。

### 子代理 prompt 模板

```text
只读任务，禁止修改任何文件、禁止 git 写操作、禁止运行会写文件的命令。

背景：把 <主题> 的过程记录组装成 tracking；只收过程类事实，不重复包内 README/CONFIG/CHANGELOG。
数据源：<session ids>。用 session skill 的 read 模式；viewer 不可用时用只读 SQLite 脚本；只取用户消息和助手文字，不取工具输出。
先读 <已有 tracking 文档> + <包内 CHANGELOG> 建立“已记录”基线。

输出要求（严格遵守，总长 ≤60 行）：
- 按会话分节，每条一行：`MM-DD HH:MM 一句话事实`
- 只列：坑/误报/临时动作/被否方案/决策理由/验证结果/现场观察
- 排除：端口/IP/配置值/脚本实现步骤/镜像 tag（包内文档已有）
- 每条标 `[已记录]` 或 `[新]`
- 冲突按时间取后者，写成 `MM-DD HH:MM 结论（推翻 MM-DD HH:MM 旧说法）`
- 不贴原始对话/命令输出/凭据。
```

## 4. 主会话组装

完成/归档的复盘用 `note-v1`（时间线）；仍在推进用 `task-v2`（目标/验收/下一步）。建议结构：

```text
frontmatter（type/topic/date/updated/repo/summary/template）
目标 / 验收标准（task 才写）
版本口径与当前状态
过程记录（### YYYY-MM-DD — 主题）
决策台账（D1…；日期、采纳/否决、理由、失效条件）
板测踩坑与误报 / 临时动作与包外留档
交付内容与状态 / 排查路径 / 未闭环待办
与包内文档的对照（哪些事实在哪、本文不重复）
结果 / 遗留·下一步
来源（直接会话 / 间接素材 / 包内文档 / 发布物）
```

- 一份事实只写一处；包内文档已有的事实只放指针。
- 保留“改口”：后时间结论覆盖前时间，但把旧说法留在过程记录里。
- 不写原始对话、命令输出、密码/密钥/完整 DSN。
- 文档名描述现象，不描述根因。

## 5. 写盘与索引

按 `memory` skill §2/§3：

1. 读目标 `MEMORY.md` + `TOPICS.md`；跑 `~/.config/opencode/bin/memory-lint --search <topic>` 查重。
2. `tracking/` 内 basename 唯一；文件名能看出内容。
3. 写 frontmatter；`note-v1` 至少一条 `### YYYY-MM-DD`，按日期升序。
4. 更新 `MEMORY.md` / `TOPICS.md`；跑 `~/.config/opencode/bin/memory-lint --repo <记忆根>`。
5. 替换旧文档：`mv` 到 `/tmp` 或改名，更新正文链接；不 `rm`。
6. 已完成/归档：`mv` 到 `archive/tracking/`，同步归档索引。
7. 不自动 commit / push。

## 6. 质量门禁

- [ ] 来源清单列了直接/间接会话 ID？
- [ ] 每条过程事实有时间或来源？
- [ ] 包内 README/CONFIG/CHANGELOG 已有的事实没有重复？
- [ ] 改口没有被抹平，旧说法可追溯？
- [ ] 没有原始对话/命令流水/凭据？
- [ ] frontmatter、MEMORY/TOPICS、memory-lint 都过？
- [ ] 文档名描述现象，不描述根因？
- [ ] 目标路径/类型经用户确认？

## 7. 反例

- 用户说 `记录tracking文档`，直接套模板写当前上下文，不读会话。
- 扫全库、把所有会话都读一遍。
- 把原始会话/工具输出贴进文档。
- 把端口/IP/配置值/镜像 tag 从包内文档再抄一遍。
- 把矛盾说法抹平，只留最后结论。
- 没有来源清单就写盘。
- 写完不更新 MEMORY/TOPICS，不跑 lint。
- 自动归档/删除，不确认。
