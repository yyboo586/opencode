# 记忆协同机制（跨会话持久记忆）v2

> 2026-10-24 重构。旧版「终态文档留 tracking/ 原地」「status 自由文本」两条废止。
> 本文件是记忆机制的唯一真相源；目录与工作区事实见 `README.md`。
> 写入/读取前按需加载本文件（全局 `AGENTS.md` §1）。

## 1. 四层记忆

| 层 | 位置 | 内容 | 生命周期 |
|---|---|---|---|
| 索引 | `<root>/.opencode/MEMORY.md` | Memory 节（长期事实）+ Tracking 节（进行中/受阻）+ 归档摘要一行 | 派生，可重新生成 |
| 记忆 | `<root>/.opencode/memory/` | 是什么 / 怎么工作 / 怎么做（knowledge、howto） | 只过时，不闭环 |
| 任务 | `<root>/.opencode/tracking/` | **只放进行中 / 受阻**的 task | 有生命周期 |
| 归档 | `<root>/.opencode/archive/` | `MEMORY-ARCHIVE.md` + `tracking/`（终态 task 文档本体） | 只追加，不删除 |

- `root` 是项目根或工作区根；层级路由见 §8。
- 目录语义：`tracking/` = 正在追踪。终态文档**物理移出**，不是只改字段。

## 2. 状态模型

| type | 允许 status | 物理位置 |
|---|---|---|
| `task` | 未开始 / 进行中 / 受阻 / 已完成 / 已放弃 / 已被取代 | 前三个在 `tracking/`，后三个在 `archive/tracking/` |
| `knowledge` | 现行 / 已过时 / 已被取代 | `memory/` |
| `howto` | 现行 / 已过时 / 已被取代 | `memory/` |

```text
未开始 → 进行中
未开始 → 受阻
未开始 → 已放弃
进行中 ⇄ 受阻
进行中/受阻 → 已完成    验收通过才允许；实现完但没验证只能记「受阻 + blocker」
进行中/受阻 → 已放弃    用户明确拍板
未开始/进行中/受阻 → 已被取代  必须写 superseded_by
```

- 进入终态必须在**同一次操作**内完成：改 status → `mv` 到 `archive/tracking/` → 索引条目移入 `MEMORY-ARCHIVE.md`。
- 终态文档不压缩过程记录；归档就是冷存储。只有新闭环的文档按「决策 + 现状」写。
- 「待决策 / 待实测 / 待板测 / 等现场」不是状态，是 `受阻` 的原因，写进 `blocker`。

## 3. frontmatter

```yaml
---
title: 四仓 DDL 声明风格统一
type: task
topic: ddl-schema
status: 进行中
date: 2026-10-10
updated: 2026-10-24
repo: rbiotserver
summary: 三仓 DDL 写法统一，openGauss 走转换层   # ≤40 字
template: task-v1
tags: [feature]                                   # 可选：feature / bug / 其他
blocker: 待用户拍板方案 A/B                      # 仅 受阻
superseded_by: tracking/xxx.md                  # 仅 已被取代
---
```

- 必填：`title / type / topic / status / date / updated / repo / summary`；`template` 在 2026-10-25 及以后创建的文档必填。
- `repo`：单仓写字符串；跨仓需求写内联数组，如 `repo: [Deployment, rblogserver, rbiotserver]`。
- `tags`：可选分类标签（`feature` / `bug` / 其他），不参与状态机。
- 丢弃旧字段：`name / description / metadata / node_type`（信息已映射到 `title / summary / type`）。
- `topic` 允许中文，小写 ASCII，禁空格/斜杠/下划线。
- 文件名不再带类型前缀（`design- / analysis- / debug- / review- / qa- / ops- / runbook- / knowledge- / session- / fix-`）；`deploy- / test- / ddl- / trace- / cache- / log- / upsert-` 视为主题词，保留。
- **v2 判定**：frontmatter 含 `topic` 或 `template`，或 `date >= 2026-10-25`。未判定的存量文档继续走旧规则，直到迁移。

## 4. 模板

位置：`~/.config/opencode/templates/memory/`。

| 模板 | 必备章节 |
|---|---|
| `task-v1` | 目标 / 决策台账 / 排查路径 / 结果 / 遗留·下一步 |
| `knowledge-v1` | 结论 / 机制与边界 / 验证方式 / 已排除的说法 / 时间与来源 |
| `knowledge-v2` | 结论 / 关键事实 / 边界与坑 / 验证与来源 |
| `howto-v1` | 适用场景 / 前置条件 / 步骤 / 验证 / 失败处理 |

- 新文档从模板生成并声明 `template:`；lint 按声明版本校验章节。
- `knowledge-v1` 适合结论型知识（有决策/被否方案）；`knowledge-v2` 适合参考型知识（API/清单/规则速查）。
- 改模板升版本（`task-v2` / `knowledge-v2`），只对新文档生效，存量不追溯。
- **反馈机制**：`memory-lint --stats` 输出类型/状态分布、章节缺失 TOP、长度、topic 分布；session-viewer 的记忆事件提供读取频次。每新增 20 篇或每月 review 一次，决定「改模板 / 合并文档 / 上提下沉」。

## 5. 写入时机

只在这些事件写，不做操作流水：

| 触发 | 写入内容 |
|---|---|
| 方案拍板 | 决策台账追加 Dn：采纳 + 依据 + 被否及原因 + 失效条件 |
| 根因确认 | 排查路径命中分支 + 最小证据 |
| 验证出结果 | 结果段 + 证据锚点（命令 / commit / 日志行） |
| 状态变化 | frontmatter + 索引同步 |
| 会话结束 / compaction 前 | 检查点：当前状态 + 下一步 + 未验证项 |

不写：读了文件、跑了命令、中间失败但未排除假设、重复验证、命令输出原文。

## 6. 索引规则

```markdown
## Memory — 长期事实
- [标题](memory/xxx.md) — 现行

## Tracking — 正在追踪
- [标题](tracking/xxx.md) — 未开始（2026-10-24）

> 归档 36 篇：tdsql 7 · deploy-edge 12 · …（检索：memory-lint --search <关键词>）
```

- 条目一行 ≤160 字符，只允许「标题 + 路径 + 状态词」，禁止摘要。
- 状态词必须与文档 frontmatter 一致（lint error）。
- Tracking 节只放 进行中/受阻；终态进 `archive/MEMORY-ARCHIVE.md`（`- [标题](tracking/xxx.md) — 已完成 YYYY-MM-DD`，路径相对 `archive/`）。
- 索引可用 `memory-lint --write-index` 从 frontmatter 重建；手写时必须符合格式。

## 7. topic 规则

- 同一记忆根内，同一 topic 同时只能有 **1 篇 进行中/受阻** 的 task；违反是 lint error。
- 新建文档前先 `memory-lint --search <topic>` 查重；命中就追加 `## 阶段 YYYY-MM`，不新建文件。
- 旧篇进终态后，新篇用 `superseded_by` 单向指向旧篇。
- 跨仓同主题放工作区级一篇，各仓只留执行细节。

## 8. 层级路由

判定一句话：**这条知识换一个仓库还成立吗？成立 → 工作区，不成立 → 项目。**

| 层 | 路径 | 放什么 |
|---|---|---|
| 全局 | `~/.config/opencode/` | 机制、技能、插件、模板（不是项目记忆） |
| 工作区 | `/mnt/d/platform/.opencode/` | 跨仓事实 + 跨仓任务 |
| 项目 | `<repo>/.opencode/` | 单仓事实 + 单仓任务 |

- 检索顺序：项目 → 工作区；不读其它项目的记忆。
- 上提：同一事实在第 2 个仓库再次出现时上提，原处删除。
- 下沉：只对一个仓库成立就移回项目层。
- **Practice 是存储策略不是例外**：`storage=git`（记忆层随 Git 归档），其余仓库默认本地。

## 9. 硬约束

单一实现：`Practice/workbench/cmd/memory-lint` → 安装到 `~/.config/opencode/bin/memory-lint`。

- L1 校验：`memory-lint --repo <root>`，规则见 §3/§6/§7 与 `internal/memory`。默认 baseline 模式：历史欠账不拦，新增错误拦。`--strict` 忽略 baseline。
- L2 写入门：`plugins/memory-guard.ts` 比对记忆文档写入前后 hash，新增 error 回滚并返回违规列表。
- 先开再清理：历史欠账写 `.opencode/memory-lint-baseline.json`；清理后 `--write-baseline` 收缩。
- 子命令：`--search` 检索、`--stats` 统计、`--write-index` 重建索引、`--write-baseline` 收缩基线。

## 10. 归档与删除

- 终态文档**移入 `archive/tracking/`，不删除**。决策依据、被否方案、实测证据只在文档里，删了不可重建。
- 删除唯一场景：内容 100% 被另一篇覆盖且无任何引用 → 用户确认后 `mv` 到 `/tmp`（禁止 `rm`）。
- 被取代的文档不删，标 `superseded_by`。

## 11. 检索

- 会话开始读 `MEMORY.md`；索引末尾的归档摘要提示历史存在。
- 需要查历史时：`memory-lint --repo <root> --search <关键词>`，匹配 topic / 标题 / 文件名 / 正文，active 优先。
- 归档文档照样过 lint，格式不会腐烂。

## 12. 与 openspec / README 边界

- 排查/根因/决策（无代码改动或未定案）→ `tracking/`；有代码改动的修复/特性 → openspec change 流程。
- 完成后 `status` 引用 openspec archive 作证据；openspec 记「改了什么」，tracking 记「为什么」。
- **openspec 零引用**：openspec 文档禁止引用 `.opencode/` 任何路径；tasks 禁止包含记忆维护动作。
- 引用方向单向：tracking 可引用 openspec，反向禁止。
- README 只放静态事实；禁止引用 `.opencode/` 路径。运行时机制只放 `memory/`。

## 13. Git 透明

- 记忆层默认由 `.opencode/.gitignore` 排除：`MEMORY.md`、`archive/`、`tracking/`、`memory/`、`memory-lint-baseline.json`。
- Practice 例外：记忆层随 Git 归档（2026-08-18 起），迁移改动需用户 review 后自行提交。

## 14. 迁移状态

- 2026-10-24：机制 v2 生效；rblogserver 为首个迁移仓库。
- 其余仓库的存量文档在迁移前按 v1 规则校验（见 §3 的 v2 判定）。
- 迁移步骤：映射表 → 人工裁决（终态真假 / 无 frontmatter / type 归类）→ 补 frontmatter + 改名 + 搬迁 → 重写链接 → `--write-index` → `--strict` 0 error。
