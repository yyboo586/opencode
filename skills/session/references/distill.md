# 会话沉淀（distill 模式）

> 把一次会话拆成 topic，先给候选，再由用户选择写什么；默认不写。
> 规则源：`tracking-memory` skill（`~/.config/opencode/skills/tracking-memory/SKILL.md`，分层、模板、写入授权）；目录/记忆根事实见工作区文档 `README.md` 的「记忆层」。
> 本模式只负责“提取 → 提案 → 写入”流程；读原始会话用本 skill 的 read 模式（`references/read.md`），代码审核用 `code-review`。

## 1. 边界

**做：**

- 从当前会话提取值得留存的 topic；
- 判断是任务、主题笔记还是成熟主题；
- 判断归属仓库、目标路径、模板；
- 生成候选提案，等用户勾选；
- 只写选中项，并更新 `MEMORY.md`。

**不做：**

- 用户没要求时自动写文档；
- 未经选择就批量落盘；
- 自动合并/删除/归档既有文档；
- 自动提升 note 到 memory；
- 自动 commit / push；
- 把工具输出、命令流水、纯概念问答写成文档。

## 2. 加载顺序

开始前按需读：

1. 加载 `tracking-memory` skill（§2 文档规范、§3 写入授权）；
2. 工作区 `MEMORY.md`（按工作区文档 README 指定的索引分组 / 入口读取）；
3. 任务涉及仓库时：服务仓读工作区对应仓库分组；例外根读本仓 `MEMORY.md`；
4. 跨仓主题再读工作区 `MEMORY.md`；
5. 读原始会话用本 skill 的 read 模式（`references/read.md`）的脚本。

## 3. 触发与范围

触发词：

- 会话提取 / 会话分析 / 整理会话 / 从会话沉淀；
- 把这次讨论写进文档 / 记忆蒸馏；
- “这次会话有什么值得记的？”

范围：

- **v1 只处理当前会话**；用户未指定时默认整个当前会话。
- 用户可指定轮次/主题范围（如“只看第 3 轮之后”）。
- 历史会话检索暂不在 distill 模式自动展开；需要时先用 read 模式的 `list` 定位，再确认候选会话，不要直接扫全库。
- 范围不明确时先问，不读全量会话。

## 4. 提取与分类

逐个独立话题判断，不按消息条数切。

| 类 | 判断 | 去向 |
|---|---|---|
| `task` | 有交付物、验收标准、下一步；会结束 | `tracking/`（平铺，仓库看 `repo`），`feature-v1`（新任务） |
| `note` | 随笔、初步分析、想法/决策候选；方向未定 | `tracking/`（平铺，仓库看 `repo`），`note-v1`（时间线，无 status）；有明确结论就离开 note；仓库主文档用 `fact-todo-v1`（`## 事实` + `## 待办`） |
| `topic` | 已确认的事实/机制/决策；能写出稳定“现状” | 工作区：`tracking/` note-v1 / fact-todo-v1（参考/分析/决策备查）；memory 已退役的例外根（Deployment / Practice）：`tracking/` fact-todo-v1；仍保留 memory 的例外根：`memory/`（沿用本仓既有 knowledge/howto 结构） |
| `skip` | 纯概念解释、一次性问答、命令流水、重复验证 | 不写，最多在报告里列一句 |

补充规则：

- 同一个话题可以同时产生 `task` 和 `note`/`topic`：任务记“做什么”，主题记“为什么/是什么”。
- 任务完成后的长期结论先抽到 note/topic，再归档任务。
- 没有证据、只有推断的内容标“待验证”，不写成 `knowledge` 现行。
- 代码改动本身归 openspec change，不进 memory。

## 5. 归属与聚合

### 5.1 归属

**主题属于谁，就放谁那里**，不按会话所在仓库：

- 部署/现场 → 工作区文档 README 指定的部署根（含本仓 `memory/`/`tracking/`）；
- 某服务代码 / 跨仓主题 → 工作区 `tracking/`（task / note-v1；工作区无 `memory/`）；
- 单仓知识 → 仍保留 memory/ 的例外根本仓 `memory/`；memory 已退役的例外根（Deployment / Practice）用 `tracking/` 的 `fact-todo-v1`（工作区参考/决策备查统一 note 放 `tracking/`；服务 run-local runbook 归 `run-local` skill references）；
- 判断不了 → 标“待确认”，问用户。
- 提案前先读目标仓 `MEMORY.md`；没读目标仓索引，不能给高置信度。

提案里必须写“归属 + 依据”（文件路径/服务名/配置引用）。

### 5.2 查重与 canonical

写之前：

1. 读工作区 `MEMORY.md`（仓库入口）→ 目标仓 `MEMORY.md`；
2. 跑 `memory-lint --search <topic>`；
3. 打开命中文档，比较内容；
4. 命中 canonical：
   - 任务/笔记 → 追加 `## 阶段 YYYY-MM`，不新建；
   - 参考/决策 note → 追加时间线或更新正文，不新建；
   - 例外根成熟主题 → 更新“现状”/追加决策，不新建；
5. 命中多篇 → 出合并计划，用户确认后才动；
6. 无命中 → 新建。

一个 topic 只保留一个 canonical；章节级主题可写进 frontmatter `topic`/`tags` 或正文，供 `memory-lint --search` 命中。

## 6. 提案格式

先给表格，不写文件。最多 7 条；超过要求缩小范围。

```markdown
| # | topic | 类 | 归属 | 依据 | 聚合 | 动作 | 目标 | 标题 | 证据锚点 | 置信度 |
|---|---|---|---|---|---|---|---|---|---|---|
| 1 | nacos-config | 主题笔记 | `<deployment-root>` | config/nacos/ | 文档 | 新建 | tracking/nacos-config.md | Nacos 配置中心（草稿） | ses_xxx #12–#18 | 高 |
| 2 | 171-release | 任务 | `<deployment-root>` | 1.7.1 发布阻塞 | 文档 | 新建 | tracking/171-release.md | 1.7.1 发布阻塞项 | ses_xxx #5–#9 | 高 |
| 3 | nacos-auth | 成熟主题 | `<deployment-root>` | memory/nacos.md 已有鉴权章节 | 章节 | 追加 | `<deployment-root>/.opencode/memory/nacos.md#鉴权` | Nacos 鉴权 | ses_xxx #20 | 中 |
```

字段：

- **类**：任务 / 主题笔记 / 成熟主题；
- **归属**：主题归属仓库或 workspace；
- **依据**：为什么归这里；必须写目标仓 `MEMORY.md` / `--search` 的命中或未命中；没读目标仓索引不能给高置信度；
- **聚合**：文档 / 章节；
- **动作**：新建 / 追加 / 合并 / 提升 / 跳过；
- **目标**：相对记忆根的路径（章节级用 `#heading`）；
- **证据锚点**：session id + 轮次/消息序号，或验证命令；
- **置信度**：高 / 中 / 低；低置信度不写现行知识。

## 7. 用户选择

- 用户按编号选择；可多选，可说“全部”；
- **不选 = 不写**；不自动补写、不替用户默认勾选；
- 用户说“跳过”的条目记入报告的 skipped，不建文件；
- 选中项需要新增/修改多个文件时，逐项列出，用户确认后再写。

## 8. 写入

只写选中项。

### 8.1 新建

- 模板：`note-v1` / `feature-v1` / `fact-todo-v1`（骨架参考，章节不再强制；旧模板已归档，仅存量兼容）；
- 必填 frontmatter：`title/type/date/repo`；其余字段可选。
- 来源写正文：`## 来源`（feature-v1 / note-v1）或既有 knowledge/howto 文档的对应章节；
- note 默认模板 `note-v1`（时间线，不写 `status`）；feature-v1 任务写 `status`；仓库主文档用 `fact-todo-v1`（无 `status`、无时间线）；仍保留 memory 的例外根 knowledge/howto 默认 `status: 现行`。

### 8.2 追加/更新

- 先 read 目标文件，不凭记忆编辑；
- 任务追加 `## 阶段 YYYY-MM`；
- 成熟主题更新 `## 现状`，决策追加到 `## 决策台账`；
- 旧决策标“已被 Dn 取代”，不删除；
- 不覆盖既有正文，不把文件重写成摘要。

### 8.3 例外根提升 note → topic

工作区、Deployment 与 Practice 均不设 `memory/`：note（含参考/分析/决策备查，如“暂不实施”）持续在 `tracking/` 更新，放弃 / 被取代 → 归档。只有未来仍保留 memory 的例外根保留 `memory/` 与提升流程：

`note` 用于“还没有结论”的探索；例外根一旦有明确决定：决定做 → 转 `task`；决定不做 / 暂不做 → 转 `knowledge`；放弃 / 被取代 → 归档。

转 `knowledge` 只有用户确认且满足以下条件才做：

- 能写出稳定 `## 现状`；
- 关键决策有记录（包括“暂不实施”与触发条件）；
- 证据/来源可验证。

动作：按本仓既有 knowledge/howto 结构重写 → 改 `type: knowledge`/`howto`、`status: 现行` → 移到例外根本仓 `memory/` → 更新本仓 `MEMORY.md`；旧 note 归档或留指针。

## 9. 自检

写入前逐项检查：

- [ ] 授权：用户明确要求，或已勾选？
- [ ] 归属：主题归属仓库，不是会话仓库？
- [ ] 目标仓索引：已读目标仓 `MEMORY.md`？
- [ ] 查重：跑过 `--search`？
- [ ] 类型/位置：task/note 在 tracking；knowledge/howto 仅例外根 memory（工作区 / Deployment / Practice 无 memory）？
- [ ] 模板：骨架匹配（lint 不强制章节齐全）？
- [ ] 文件名：能看出内容，且 `tracking/` 内 basename 不重复？
- [ ] 证据：每条结论有锚点或验证命令？
- [ ] 现状 vs 历史：未验证的推断没有写进“现状”？
- [ ] 决策台账：选了什么/没选什么/为什么/失效条件？
- [ ] 索引：`MEMORY.md` 同步？
- [ ] lint：`memory-lint` 无新增 error？

## 10. 收尾

1. 更新 `MEMORY.md`（Memory / Tracking / 主题笔记分组）；
2. 跑 `memory-lint --repo <记忆根>`；
3. 报告：
   - 写了什么（路径 + 标题）；
   - 跳过什么（原因）；
   - 待验证/待拍板什么；
   - lint 结果。

不自动 commit。删除一律 `mv` 到 `/tmp`，不 `rm`。

## 11. 反例

- 用户没要求就新建 tracking；
- 用户只说“分析一下”，就把 5 条候选全部写入；
- 同一 topic 又新建一篇，而不是追加 canonical；
- 把设计讨论直接写成 `knowledge` 现行，没有验证；
- 把 note 自动提升到 memory；
- 写完后不更新 `MEMORY.md`；
- 为了套模板重写整篇旧文档，丢掉排查过程。
