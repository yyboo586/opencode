# index-sync — 索引同步（MEMORY / MEMORY-ARCHIVE）

> 触发：新增 / 移动 / 归档 / 删除 / 合并记忆文档，或修改 topic / 标题 / 状态。
> 原则：文件动作与索引改动在同一次操作内完成；**归档/改名/跨目录移动优先使用 `doc_gov.py archive / mv`**（默认 `--dry-run`，确认后 `--apply` 自动完成正文重算、索引校准与全量反链同步，见 `governance.md`）；分步手工改会被 `memory-guard` 报错提示。
> 规则源：`SKILL.md` §4–§6；本文件只写操作顺序和检查清单。

## 1. 动作 → 索引矩阵

| 动作 | 文件 | MEMORY.md（所在根） | MEMORY-ARCHIVE.md | 说明 |
|---|---|---|---|---|
| 新建 task | `tracking/` 新文件 | + Tracking 条目 | — | 例外根只改本仓 MEMORY，工作区不复制；若同根存在归属/主责 `fact-todo-v1` 主台账，同批在其 `## 待办` 挂 1 行指针并同步主台账 `updated` 与索引日期 |
| 新建 note | `tracking/` 新文件 | + Tracking 条目 | — | 例外根只改本仓 MEMORY，工作区不复制 |
| 任务归档 | `tracking/` → `archive/tracking/` | - Tracking | + 条目 | 例外根只改本仓 MEMORY，工作区不复制；独立需求/专题文档同批删除主台账 `<repo>.md` 对应待办行/摘要章节/指针并清理其它链接 |
| 删除 | → `/tmp`（用户确认） | - 条目 | - 条目 | 例外根只改本仓 MEMORY，工作区不复制 |
| 合并 | 旧文 → 新文 | 改条目 | 旧条目留指针或归档 | 同根处理 |
| 重命名 | 同目录改名 | 改链接 | 改链接 | 同根处理；`mv` 与索引链接同批；`memory-guard` 不撤销 shell `mv`，报错按 lint 提示修索引后重跑 |

- `MEMORY.md` 是位置索引：按位置列文档，不复制摘要。
- `MEMORY-ARCHIVE.md` 只收终态文档；活跃文档不进。
- 工作区 `MEMORY.md` 只列本根 `tracking/` 条目；例外根（Deployment）`MEMORY.md` 只列本仓 `tracking/` 条目；各根均无 `memory/` 层。例外根条目只在本仓 `MEMORY.md` 维护，工作区 `MEMORY.md` 只在 `## 仓库记忆入口` 放链接，不复制详情。

## 2. 原子顺序

1. **读**：目标根 `MEMORY.md`；跑 `memory-lint --repo <root>` 记基线。
2. **备**：把文件移动 / 改名和索引改动写成同一批操作（一次脚本或一次原子编辑）。
3. **执行**：先移文件还是先改索引都可以，但必须在同一批里完成；不要先删索引再移文件。
4. **校验**：跑受影响根的 `memory-lint`；移动 / 删除 / 批量改要跑工作区文档 README 列出的全部记忆根。目标 0 个新增 error。
5. **收口**：guard 返回违规列表时按提示修正并重跑 lint；报告改了哪些文件、lint 结果。

## 3. 跨根

- 工作区根：`memory-lint --repo <workspace>`；覆盖工作区 tracking/archive。
- 例外根：`memory-lint --repo <deployment-root>`、`--repo <practice-root>` 分别跑；覆盖本仓 tracking/archive。
- 例外根（以工作区文档 README「记忆层」为准）的活跃条目只在本仓 `MEMORY.md` 维护；工作区 `MEMORY.md` 只保留 `## 仓库记忆入口` 链接（绝对路径，受 `external-roots.json` 白名单约束），不镜像标题 / 状态 / 日期。
- 只改工作区文档：跑工作区 lint；只改例外根文档：跑该根 lint（工作区未镜像，无需为条目同步跑工作区；若改了工作区入口链接再跑工作区 lint）。

## 4. 特殊场景

- **索引人工维护**：`MEMORY.md` / `MEMORY-ARCHIVE.md` 按本节手工同步，`memory-lint` 不提供自动重建命令。
- **memory-guard**：只校验并返回违规列表，不自动回滚文件，也不撤销 shell 的 `mv` / `rm`；所以文件移动仍应与索引改动同批，出错后按提示手动修正。
- **并发会话**：写前重读索引；发现别人刚改过，先合并再写，不要覆盖。
- **删除**：已建独立文档只有「内容 100% 被覆盖 + 无引用 + 用户确认」才允许；用 `mv` 到 `/tmp`，禁止 `rm`。**简单 TODO 完成**仅从主台账 `## 待办` 汇总表与 `### T<n>` 小节删除（不建文档、不归档、不改 `MEMORY.md`/归档索引）；复杂 TODO 独立文档按「任务归档」行处理。

## 5. 检查清单

- [ ] 已读目标根 `MEMORY.md`
- [ ] 已跑 lint 基线
- [ ] 文件动作与索引改动同批完成
- [ ] 新建独立 `feature-v1` task 已同步在同根主责 `fact-todo-v1` 主台账 `## 待办` 挂 1 行指针（如命中）
- [ ] 索引条目日期与 frontmatter `updated`（无则 `date`）一致
- [ ] 工作区未复制例外根详情；`## 仓库记忆入口` 链接有效
- [ ] 受影响根 lint 0 new errors
- [ ] 报告改动文件 + lint 结果

## 6. 规则码 → skill 条款

| lint 规则码 | 对应条款 |
|---|---|
| `dead_link` / `absolute_link` / `link_escape` / `duplicate_link` | `SKILL.md` §5（详见 `doc-spec.md`「索引与索引维护」） |
| `entry_no_link` / `sub_bullet` / `entry_too_long` / `entry_long` / `orphan_doc` | `SKILL.md` §5（详见 `doc-spec.md`「索引与索引维护」） |
| `duplicate_filename` / `vague_filename` / `filename_too_short` / `filename_mismatch` | `SKILL.md` §5（详见 `doc-spec.md`「frontmatter 与模板」） |
| `bad_frontmatter` / `doc_frontmatter` / `missing_date` / `missing_status` / `archive_not_closed` / `status_location_mismatch` / `index_status_mismatch` / `closed_in_tracking` / `active_in_archive` / `repo_case_mismatch` | `SKILL.md` §5（详见 `doc-spec.md`「状态机与状态流转」） |
| `topic_duplicate_active` | `SKILL.md` §5（详见 `doc-spec.md`「topic」） |
| `note_status_forbidden` / `timeline_missing_entry` / `timeline_order` | `SKILL.md` §5（详见 `doc-spec.md`「frontmatter 与模板」） |
| `bad_status_enum` / `bad_type` / `memory_too_large` / `memory_too_many_lines` | 执行层补充校验（状态/类型枚举与文档大小） |

完整规则码见工作区文档 README「记忆层」→「工具与例外」；条款以本 skill §5 为准（展开见 `doc-spec.md`）。
