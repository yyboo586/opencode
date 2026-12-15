# index-sync — 索引同步（MEMORY / TOPICS / MEMORY-ARCHIVE）

> 触发：新增 / 移动 / 归档 / 删除 / 合并记忆文档，或修改 topic / canonical。
> 原则：文件动作与索引改动在同一次操作内完成；分步改会被 `memory-guard` 拦。
> 规则源：`SKILL.md` §2 索引、§3 写入授权；本文件只写操作顺序和检查清单。

## 1. 动作 → 索引矩阵

| 动作 | 文件 | MEMORY.md | TOPICS.md | MEMORY-ARCHIVE.md | 工作区 Tracking |
|---|---|---|---|---|---|
| 新建 task | `tracking/` 新文件 | + Tracking 条目 | 仅当它承担某 topic 的 canonical | — | 例外根要加 |
| 新建 topic note | `tracking/` 新文件 | + Tracking 条目 | + canonical（tracking 路径） | — | 例外根要加 |
| note 提升 | `tracking/` → `memory/` | - Tracking，+ Memory | canonical 改为 memory 路径 | — | 例外根要改 |
| 任务归档 | `tracking/` → `archive/tracking/` | - Tracking | canonical 存在则改 archive 路径；被取代则删或留指针 | + 条目 | 例外根要改 |
| 删除 | → `/tmp`（用户确认） | - 条目 | - 条目 | - 条目 | 例外根要改 |
| 合并 | 旧文 → 新文 | 改条目 | canonical 改为新文 | 旧条目留指针或归档 | 视情况 |
| 重命名 | 同目录改名 | 改链接 | 改 canonical | 改链接 | 视情况 |

- `MEMORY.md` 是位置索引；`TOPICS.md` 是主题索引。不要把所有新文档都塞进 TOPICS。
- `MEMORY-ARCHIVE.md` 只收终态文档；活跃文档不进。
- 工作区 `## Tracking` 是全量活跃清单；例外根（Deployment / Practice）的条目必须同步标题、状态、日期。

## 2. 原子顺序

1. **读**：目标根 `MEMORY.md` + `TOPICS.md`；跑 `memory-lint --repo <root>` 记基线。
2. **备**：把文件移动 / 改名和索引改动写成同一批操作（一次脚本或一次原子编辑）。
3. **执行**：先移文件还是先改索引都可以，但必须在同一批里完成；不要先删索引再移文件。
4. **校验**：跑受影响根的 `memory-lint`；移动 / 删除 / 批量改要跑工作区文档 README 列出的全部记忆根。目标 0 个新增 error。
5. **收口**：guard 拦截时修整批重试，不拆步；报告改了哪些文件、lint 结果。

## 3. 跨根

- 工作区根：`memory-lint --repo <workspace>`；覆盖工作区 tracking/archive + 服务仓 memory + 跨仓 memory。
- 例外根：`memory-lint --repo <deployment-root>`、`--repo <practice-root>` 分别跑；覆盖本仓 tracking/archive/memory。
- 例外根的活跃条目同时出现在本仓 `MEMORY.md` 和工作区 `MEMORY.md` 的 `## Tracking`；状态以本仓为准，工作区只镜像标题 / 状态 / 日期。
- 只改工作区文档：跑工作区 lint；只改例外根文档：跑该根 + 工作区（因为 Tracking 清单要同步）。

## 4. 特殊场景

- **TOPICS 章节锚点**：canonical 写 `path#heading`；锚点用 GitHub slug；lint 会校验文件和标题是否存在。
- **`--write-index`**：只重建 `MEMORY.md` 和 `MEMORY-ARCHIVE.md`，不重建 `TOPICS.md`；工作区索引分组手工维护，不要直接跑。
- **memory-guard**：只回滚 `MEMORY.md` / `TOPICS.md` 和直接写入目标，不撤销 shell 的 `mv` / `rm`；所以文件移动必须和索引改动同批。
- **并发会话**：写前重读索引；发现别人刚改过，先合并再写，不要覆盖。
- **删除**：只有「内容 100% 被覆盖 + 无引用 + 用户确认」才允许；用 `mv` 到 `/tmp`，禁止 `rm`。

## 5. 检查清单

- [ ] 已读目标根 `MEMORY.md` + `TOPICS.md`
- [ ] 已跑 lint 基线
- [ ] 文件动作与索引改动同批完成
- [ ] 例外根已同步工作区 `## Tracking`
- [ ] 受影响根 lint 0 new errors
- [ ] 报告改动文件 + lint 结果

## 6. 规则码 → skill 条款

| lint 规则码 | 对应条款 |
|---|---|
| `topics_missing` / `topics_missing_file` / `topics_missing_heading` / `topics_duplicate` / `topics_unregistered_doc` / `topics_invalid_row` | §2 TOPICS |
| `dead_link` / `absolute_link` / `link_escape` / `duplicate_link` | §2 索引、§4 工具 |
| `duplicate_filename` / `vague_filename` / `filename_too_short` / `filename_mismatch` | §2 frontmatter |
| `status_location_mismatch` / `index_status_mismatch` / `closed_in_tracking` / `active_in_archive` | §2 状态与位置 |
| `topic_duplicate_active` | §2 topic |
| `note_status_forbidden` / `timeline_missing_entry` / `timeline_order` | §2 模板 |

完整规则码见 `Practice/workbench/internal/sessions/memory/`；条款以本 skill §2 为准。
