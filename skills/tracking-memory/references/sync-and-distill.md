# sync-and-distill — 会话沉淀与回溯组装

> 合并原 tracking-retro 与原 session distill（两旧文件已退役）；是“跨天/跨会话回溯组装”与“会话沉淀（提案→勾选→写入）”的唯一流程源。
> 当前会话内正在推进的活跃文档增量更新，直接按 `../SKILL.md §4` 算法同步，无需走本文件。
> 只读会话读取由 `session` skill 负责；写盘授权/状态机/模板/防膨胀以 `../SKILL.md` 为准；索引与归档改名见 `index-sync.md` / `governance.md`。

## 0. 适用场景与范围

- **会话沉淀（单次讨论）**：从当前会话提取值得留存的 topic，先给候选表、用户勾选后再写入；默认只看当前会话（或用户指定的轮次/主题）。
- **回溯组装（跨天/跨会话）**：发版复盘、故障过程、问题台账、现场记录。
  - 默认范围：当天 `00:00–24:00`（本机时区）相关会话；**不默认扫全库**，不默认扩到近 7 天。
  - 指定天数 `N`：范围 = 今天 + 前 `N-1` 天。
  - 指定会话 ID（OpenCode `ses_...` / `agy` UUID）：只读指定会话，不按日期扩范围。
  - 当天无相关会话：列检索条件与结果后停下，问是否扩大天数或换关键词。

## 1. 开工确认（写前门禁）

只读列清单、缺一项就不写盘：

| 项 | 说明 |
|---|---|
| 主题与目标 | 一句话目标；发版 / 故障 / 现场 / 其他 |
| 目标文档 | 新建还是更新；路径在 `tracking/` 还是 `archive/tracking/` |
| 时间/来源范围 | 当前会话 / 当天 / 近 N 天 / 指定会话 ID（直接相关与间接素材分开） |
| 模板与类型 | 仍在推进任务 → `feature-v1`（`task`）；仓库主文档/长期事实 → `fact-todo-v1`（`note`）；复盘/时间线 → `note-v1`（`note`） |

- 已有文档先读一遍建立 `[已记录]` 基线，不重复已有事实。
- 新建 `feature-v1` 或重写 `## 需求分析` 前，先按 `../SKILL.md §4` 给 1 页「需求澄清单」并获确认。

## 2. 列来源会话（只读）

使用 `session` skill 脚本（不手写 SQL）：

- **OpenCode（`opencode.db`）**：
  - `python3 ~/.config/opencode/skills/session/scripts/session.py list <关键词> --date $(date +%F)`
  - 详情：`summary <id>` / `turn <id> <轮次>` / `raw <id> <messageID>`
- **`agy`（`transcript.jsonl`，兼容 `ses_...` 或 `--source opencode`）**：
  - `python3 ~/.config/opencode/adapters/agy/plugin/skills/session/scripts/agy_session.py list [关键词] --date $(date +%F)`
  - 区间：`list [关键词] --since <YYYY-MM-DD> --until <YYYY-MM-DD>`
  - 详情：`summary <cid>` / `turn <cid> <轮次>` / `raw <cid> <step_index>`

先输出确认表：`| session id | 标题 | 日期 | 直接/间接 | 相关性 |`。来源多时派 2–4 个只读子代理提取（每个 4–6 篇、输出 ≤60 行，只取用户消息与助手文字，每条 `MM-DD HH:MM 一句话事实`，标 `[已记录]`/`[新]`，冲突按时间取后者并保留改口）。

## 3. 分类、归属与查重

### 分类（无 `memory/` 层，统一落各自记忆根 `tracking/`）

| 类 | 判据 | 模板与去向 |
|---|---|---|
| `task` | 有交付物、验收标准、会结束 | `tracking/` + `feature-v1`（有 `status`） |
| `fact-todo` | 长期事实/机制/决策/仓库主文档 | `tracking/` + `fact-todo-v1`（无 `status`） |
| `note` | 时间线复盘/探索/初步分析 | `tracking/` + `note-v1`（无 `status`，支持双形态） |
| `skip` | 纯概念问答、命令流水、重复验证 | 不写（报告里最多提一句） |

### 归属与查重

- **主题属于谁就放谁那里**（不按会话所在仓）：部署/现场 → 部署根；服务仓代码/跨仓主题/参考/决策备查 → 工作区；判断不了先问。
- 写前必做：① 读目标根 `MEMORY.md`；② 跑 `~/.config/opencode/bin/memory-lint --search <topic>`；③ 命中 canonical 则追加/更新，不新建平行文档；④ 命中多篇先出合并计划等用户确认。

## 4. 候选提案与用户勾选（单次沉淀必走）

先输出提案表（≤7 条，不写文件），**不选 = 不写**：

```markdown
| # | topic | 类 | 归属 | 依据 | 聚合 | 动作 | 目标 | 标题 | 证据锚点 | 置信度 |
|---|---|---|---|---|---|---|---|---|---|---|
```

- **依据**：必须写目标根 `MEMORY.md` / `--search` 的命中或未命中；未读目标索引不得给高置信度。
- **置信度**：高/中/低；低置信度不写现行结论，标记待验证。

## 5. 组装与写盘

- 按用户选中项与 `../SKILL.md §4` 对应模板算法写盘；**一份事实只写一处**，包内 `README`/`docs`/`CHANGELOG` 已有细节只放指针。
- 保留时间线中的改口（`note-v1` 不抹平旧说法）；`feature-v1` 只留目标/决策/现状/未决。
- 过滤整屏原始对话、命令输出、密码/密钥/完整 DSN；截图归档至 `../assets/<主题>/` 并相对路径嵌入。
- 写前保留旧版对比副本时，改后可跑 `doc_gov.py diff-entities <before> <after>` 核对实体未误删（见 `governance.md`）。
- 同步 `MEMORY.md`，跑 `~/.config/opencode/bin/memory-lint --repo <根>`（规则仓根用 `--repo ~/.config/opencode/practice`），汇报写入/跳过/待验证与 lint 结果。不自动 commit / push。

## 6. 质量自检与常见反例

- [ ] 来源清单已列、范围未擅自扩到全库或近 7 天？
- [ ] 已读目标根 `MEMORY.md` 并跑 `--search` 查重？
- [ ] 未写 `memory/` 路径或 `knowledge`/`howto` 已退役模板？
- [ ] 未抄录包内 README/docs/CHANGELOG 已有细节？
- [ ] 改口可追溯、无凭据/原始日志、新建/重写 `feature-v1` 需求前已确认澄清单？
- [ ] 索引同步且 `memory-lint` 无新增 error？

**反例**：未要求就静默落盘；只说“分析一下”就写入全部候选；同一 topic 新建平行文档；把推断写成现行结论；不更新 `MEMORY.md` 不跑 lint；用裸 `mv`/`rm` 处置旧文档。
