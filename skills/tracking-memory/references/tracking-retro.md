# 回溯组装 tracking

> 本流程用于**跨天/跨会话历史回溯组装或复盘**（默认只查当天相关会话，用户可指定最近 N 天或具体会话 ID）。
> 当前会话内正在推进的活跃文档增量更新，直接按 `tracking-memory` skill §2 三模板专属更新算法同步，无需重跑本回溯流程。
> 适用：发版复盘、故障过程、问题台账、现场记录。
> 不适用：当前会话的纯摘要/提炼（用 `session` skill 的 distill）、代码审核。
> 写盘规则以 `tracking-memory` skill 为准；读会话以 `session` skill 的 read 模式为准。
> 样例（部署域，若存在）：`<deployment-root>/.opencode/archive/tracking/<file>.md`（note-v1）。

## 0. 触发与范围

- **触发**：用户说“记录/整理/写一篇 tracking”“把这段过程整理成 tracking”“回溯记录”等，统一按本流程。
- **默认范围**：当天 `00:00–24:00`（本机时区）的相关会话；不要默认扫全库，也不要默认扩到最近 7 天。
- **指定天数**：用户说“最近三天”“回溯 3 天”等，按 `N` 天处理，范围为今天 + 前 `N-1` 天（`N=3` 即今天、昨天、前天）。
- **指定会话**：用户给出具体 session id（OpenCode 通常形如 `ses_...`，`agy` 为 UUID 如 `a794f39f-...`，用户也可能写 `sess-xx`）时，只读这些会话；不要按日期扩大范围。
- **同时指定天数与会话**：以显式会话为准；除非用户明确说“会话 + 最近 N 天都看”。
- **当天没有相关会话**：列出检索条件和结果后停下，问用户是否扩大天数/换关键词；禁止静默扫全库。
- **范围不清且成本高**：先停在“列来源清单”，不要先读全量会话。

## 1. 开工确认（写前）

先确认五件事，缺一项就停在只读：

| 项 | 说明 |
|---|---|
| 主题 | 发版 / 故障 / 现场 / 其他；一句话目标 |
| 目标文档 | 新建还是更新；路径在 `tracking/` 还是 `archive/tracking/` |
| 时间范围 | 默认当天；用户指定 `N` 天或具体 session id 时按指定值 |
| 来源会话 | 先列清单给用户确认；直接相关 / 间接素材分开 |
| 类型 | 仍在推进 → `task`（`feature-v1`；单仓主文档用 `fact-todo-v1` note）；已完成复盘 → `note`（`note-v1` 时间线） |

- 已有文档先读一遍，建立“已记录”基线；不要重复它已有的事实。
- 新建 `feature-v1` 或重写 `## 需求分析` 前，先按 `../SKILL.md §2` 给用户 1 页「需求澄清单」并经确认后再写盘。
- 不确认目标路径/类型/来源，不写盘。

## 2. 列来源会话

- 用 `session` skill 的脚本，不手写 SQL：
  - OpenCode（`opencode.db`）：
    - 当天：`python3 ~/.config/opencode/skills/session/scripts/session.py list <关键词> --date $(date +%F)`
    - 最近 `N` 天：对今天到前 `N-1` 天逐天执行 `list --date`；或只读 SQLite 按 `time_updated` 过滤同一区间
    - 具体会话：`summary <session-id>` / `turn <session-id> <轮次>` / `raw <session-id> <messageID>`；ID 不存在时直接问用户，不猜
  - `agy`（默认读 `~/.gemini/antigravity-cli/brain/*/transcript.jsonl`；传 `ses_...` 或 `--source opencode` 透传读 `opencode.db`）：
    - 当天：`python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py list [关键词] --date $(date +%F)`
    - 最近 `N` 天：`python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py list [关键词] --since <YYYY-MM-DD> --until <YYYY-MM-DD>`
    - 具体会话：`summary <cid>` / `turn <cid> <轮次>` / `raw <cid> <step_index>`；ID 不存在时直接问用户，不猜
- viewer 不可用且要批量读时：在 `/tmp/opencode/` 写只读 dump 脚本，按数据源只读 `opencode.db`（按 `session_id` 取 user/assistant 文本，不修改 DB，不 `SELECT *` 全表扫）或 `transcript.jsonl`。
- 先按关键词、标题、日期筛；不要扫全库。
- 输出一张清单给用户确认：

| session id | 标题 | 日期 | 直接/间接 | 相关性 |
|---|---|---|---|---|

- 直接相关 = 主题就是这次发版/故障/现场；间接素材 = 只提供背景、对比、旁证。
- 用户不确认时，按高置信度先取直接相关，间接素材标“待确认”，不要静默扩大范围。

## 3. 子代理提取（只读）

- 来源多时，派 2–4 个只读提取子代理（OpenCode 用 `general`；`agy` 用 `research` 纯只读，或 `self` + 只读 prompt），每个 4–6 篇；不要一个子代理读全部。
- 子代理只读：禁止改文件、禁止 git 写、禁止写 session DB。
- 先给基线：已有 tracking 文档 + 包内 `README.md` / `CONFIG.md` / `CHANGELOG.md`，用于标 `[已记录]` / `[新]`。
- 只取用户消息和助手文字；不取工具输出、命令流水、完整对话。
- 每条一行、带时间；只收过程类事实；排除包内文档已有事实；冲突按后时间覆盖前时间，保留改口。
- 每个子代理输出 ≤60 行；主会话不要把所有会话全文灌进上下文。

### 子代理 prompt 模板

```text
只读任务，禁止修改任何文件、禁止 git 写操作、禁止运行会写文件的命令。

背景：把 <主题> 的过程记录组装成 tracking；只收过程类事实，不重复包内 README/CONFIG/CHANGELOG。
数据源：<session ids / conversationIds>。用 session skill 的 read 模式；viewer 不可用时用兜底只读脚本按数据源只读 SQLite（`opencode.db`）或 `transcript.jsonl`；只取用户消息和助手文字，不取工具输出。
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

完成/归档的复盘用 `note-v1`（时间线）；仍在推进的任务用 `feature-v1`（需求分析 / 方案与实施 / 结果与边界 / 相关资产）；单仓主文档用 `fact-todo-v1`（`## 事实` + `## 待办`）。**仓库主文档聚合**：单仓待办默认追加到该仓唯一活跃主文档（如 `rbEdgeServer.md` / `rbiotserver.md` / `rbIotDataserver.md`；无则新建 `<repo>.md`），每个待办写 `###` 子章节并维护待办表；同仓已有主文档不新建平行文档。涉及多个仓库的待办可单独建 `feature-v1` 文档（`repo: workspace`，`related_repos` 列涉及仓库），或用户明确指定独立主题。

**内容边界**：task 台账只留当前状态、未解决待办、关键决策与验证证据；不写部署进度、命令流水、已解决旧问题清单。过程细节留在会话或 `note-v1` 时间线；已解决事项按授权移出/归档或删章节（删章节需用户确认）。

建议结构：

```text
frontmatter（title/type/topic/date/updated/repo/summary/template）
需求分析（0 一页摘要 / 1 现象与影响 / 2 证据与范围 / 3 机制与约束 / 4 需求目标 R<n> / 5 验收标准 / 6 待确认问题；只写 why/what）
方案与实施（最终采用 / 决策台账 D1…：日期、采纳/否决、理由、失效条件）
结果与边界（实施现状 / 边界与遗留）
相关资产（相关文档 / 相关会话 / 相关证据）
```

- 一份事实只写一处；包内文档已有的事实只放指针。
- `note-v1` 保留时间线与“改口”（旧说法留在时间线）；`feature-v1` 只留当前状态与决策台账，不堆过程流水；单仓主文档用 `fact-todo-v1`（`## 事实` + `## 待办`）。
- 不写原始对话、命令输出、密码/密钥/完整 DSN。
- 文档名描述现象，不描述根因。

## 5. 写盘与索引

按 `tracking-memory` skill §2/§3：

1. 读目标 `MEMORY.md`；跑 `~/.config/opencode/bin/memory-lint --search <topic>` 查重。
2. 单仓 task 先在 `tracking/` 找该仓活跃台账并追加（不新建平行文档）；跨仓独立文档说明涉及仓库；`tracking/` 内 basename 唯一，文件名能看出内容。
3. 写 frontmatter；`note-v1` 至少一条 `### YYYY-MM-DD`，按日期升序。
4. 更新 `MEMORY.md`；跑 `~/.config/opencode/bin/memory-lint --repo <记忆根>`。
5. 替换旧文档：`mv` 到 `/tmp` 或改名，更新正文链接；不 `rm`。
6. 已完成/归档：按 `tracking-memory` skill §2「状态机与状态流转」执行——验收通过后改 `status`（如有）并 `mv` 到 `archive/tracking/<repo>/`；活跃索引移除条目并追加 `archive/MEMORY-ARCHIVE.md`；独立需求/专题文档同步删除主台账 `<repo>.md` 对应待办行/摘要章节/活跃指针；清理其它链接并跑 `memory-lint`。
7. 不自动 commit / push。

## 6. 质量门禁

- [ ] 来源清单列了直接/间接会话 ID？
- [ ] 默认只查当天；指定天数/会话时范围正确？
- [ ] 每条过程事实有时间或来源？
- [ ] 包内 README/CONFIG/CHANGELOG 已有的事实没有重复？细节已改为指针？
- [ ] 改口没有被抹平，旧说法可追溯？
- [ ] 没有原始对话/命令流水/逐文件 diff/历史建议/凭据？
- [ ] 活跃 `feature-v1` / `fact-todo-v1` ≤350 行（防冗余提醒线，禁为凑行挤压语义；`note-v1` 不套此限）？没有多余的多层标题（`fact-todo-v1` 用加粗标签）？
- [ ] 新建 `feature-v1` 或重写 `## 需求分析` 前，是否先按 `../SKILL.md §2` 给用户 1 页「需求澄清单」并经确认？
- [ ] `需求分析` 是否只写 why/what（无具体实现与调优参数）、核心语义口径与范围边界已收敛、`R<n>` 与验收表互引、证据缺口/待确认显式？
- [ ] 更新优先替换/合并旧结论，不是净增过程记录？
- [ ] 现场/运行态结论是否附证据（截图/命令/哈希/日志片段）？
- [ ] 图片是否已复制到 `.opencode/assets/<主题>/` 并用相对路径嵌入？
- [ ] 是否避免微信临时路径、绝对路径或外链作为唯一证据？
- [ ] frontmatter、MEMORY、memory-lint 都过？
- [ ] 文档名描述现象，不描述根因？
- [ ] 目标路径/类型经用户确认？
- [ ] 同仓已有活跃主文档时已追加子章节，而不是新建平行文档（跨仓待办才独立 `feature-v1` 文档）？
- [ ] 活跃 `feature-v1` / 主文档只保留目标/未解决项/决策/证据，没有部署进度、命令流水或已解决旧问题清单？

## 7. 反例

- 未指定范围就扫全库、把所有会话都读一遍。
- 默认扩到最近 7 天或更久，而不是当天。
- 用户给了具体 session id 还按日期扩大范围。
- 不读会话，直接套模板写当前上下文。
- 把原始会话/工具输出贴进文档。
- 把端口/IP/配置值/镜像 tag 从包内文档再抄一遍。
- 把矛盾说法抹平，只留最后结论。
- 没有来源清单就写盘。
- 写完不更新 MEMORY，不跑 lint。
- 自动归档/删除，不确认。
- 同仓库待办拆成多篇平行 tracking（应聚合到仓库台账，待办作为子章节；仅跨仓待办可独立成文）。
- 把命令流水、部署进度、已解决旧问题清单灌进活跃 task 台账。
- 把包内 README/docs 已有细节抄进 `feature-v1` / `fact-todo-v1`，或堆积无关冗余流水导致文档膨胀（超过 350 行提醒线时先核查是否有可压缩重复块或已闭环旧项）。
- 在 `fact-todo-v1` 里继续用 `### 结论 / ### 关键事实 / ####` 多层标题，而不是扁平加粗标签。
