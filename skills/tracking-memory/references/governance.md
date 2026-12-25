# governance — 文档治理、延迟体检与原子归档

> 工具路径：`~/.config/opencode/skills/tracking-memory/scripts/doc_gov.py`（纯 Python 3 标准库，零外部依赖）。
> 原则：检查只读；写盘动作（`archive` / `mv`）**默认 `--dry-run`**，经用户确认后才传 `--apply`；严禁 `rm`、不自动 commit/push。

## 1. 四大子命令速查

```bash
G=~/.config/opencode/skills/tracking-memory/scripts/doc_gov.py

# 1) 全量只读体检（可传多个记忆根父目录或 .opencode 目录本身）
python3 "$G" check --repo ~/.config/opencode/workspaces --repo /mnt/d/platform/Deployment --repo ~/.config/opencode/practice [--stale-days 60] [--blocked-days 14] [--show-low] [--json]

# 2) 半自动原子归档（默认 dry-run，加 --apply 写盘）
python3 "$G" archive <doc_path> [--status 已完成|已放弃|已被取代] [--superseded-by <path>] [--apply] [--json]

# 3) 跨目录/改名原子移动 + 全量反链同步（默认 dry-run，加 --apply 写盘）
python3 "$G" mv <old_path> <new_path> [--apply] [--json]

# 4) 改写前后实体保真核对（日期/版本/IP端口/路径/配置键）
python3 "$G" diff-entities <before_file> <after_file> [--json]
```

## 2. `check` 探针清单与退出码

- **退出码**：`0` = 无 high/medium；`1` = 存在 high/medium；`2` = 参数/IO 错。
- **继承原 `memory_scan.py` 检查**：`index_duplicate` / `index_dead_link` / `orphan_doc` / `missing_frontmatter` / `missing_field`（`title/type/date/repo`）/ `missing_updated` / `missing_template` / `index_date_mismatch` / `index_status_mismatch` / `stale_doc`（超 `--stale-days`）/ `anchor_missing`（low 候选）。
- **4 项新探针**：
  1. **全量断链 (`broken_link`)**：扫 `tracking/**/*.md` 与 `archive/tracking/**/*.md` 正文 Markdown 链接（跳过代码块、URL、明确历史否定行；抓出 `../memory/`、`../../memory/`、`Practice/` 等已退役路径）。归档区未解析的 `Practice/` 旧知识库反引号路径报 `low`（不改历史正文），活跃区与其他退役前缀仍报 `medium`。
  2. **已归档旧包引用 (`archived_version_ref`)**：活跃 `tracking/` 正文（跳过历史/归档/禁用说明行）引用 `doc-gov.json` `archived_paths` 时报 medium。
  3. **上游 Git 变更漂移 (`upstream_drift`)**：从活跃 `tracking/` 提取真实存在的仓库文件引用 + frontmatter `sources:`，按 git 仓库分组每仓仅跑 1 次 `git log --since=<earliest_updated>`；最后提交日期晚于文档 `updated` 时报 medium。`archive/` **不跑**漂移检查。
  4. **半更新与可归档候选**：
     - `archive_count_mismatch`：`MEMORY.md` 归档篇数文案与 `archive/MEMORY-ARCHIVE.md` 实际条目数不符；
     - `stale_todo_ref`：`fact-todo-v1` 主台账 `## 待办` 仍链接 `archive/tracking/` 文档；
     - `unlinked_active_task`（severity `medium`）：活跃 `feature-v1` task 同根存在匹配的主责 `fact-todo-v1` 主台账（按 `repo` 或 `related_repos` 首位匹配），但未被任一同根主台账 `## 待办` 链接；
     - `orphan_asset`（severity `medium`）：`<memory-root>/assets/<目录>/` 未被本根任何 `tracking/` 或 `archive/tracking/` 文档正文引用；
     - `archive_candidate`（severity `info`）：`feature-v1` `- [ ]` 为 0 且 `- [x]` >= 1；`受阻` 超 `--blocked-days`（默认 14）天；标题/主来源指向 `archived_paths`；主台账 `## 待办` 指向已归档专题。

## 3. 可选配置文件：`<memory-root>/doc-gov.json`

```json
{
  "archive_by_repo": false,
  "archived_paths": [
    "物联网服务器/1.7.0-ChengDu-Bank",
    "边缘服务器/1.7.2a"
  ],
  "extra_ref_globs": [
    "AGENTS.md",
    "build/**/README.md"
  ]
}
```

- `archive_by_repo`：归档时是否按 `archive/tracking/<repo>/` 建子目录（未配时：已有子目录或为工作区根则按仓分目录，否则平铺）。
- `archived_paths`：已归档/禁用旧包路径前缀，供 `archived_version_ref` 与 `archive_candidate` 使用。
- `extra_ref_globs`：相对 `<repo_root>` 的额外反链扫描 glob（`archive` / `mv` 会自动同步改写其中的 Markdown 链接）。

## 4. 延迟体检与可归档候选勾选流程

1. 触发时机：发版/大迁改收口（轻提醒）、用户主动要求体检，或 `rules-audit` 阶段 1。
2. 先跑 `doc_gov.py check` 拿到分层结果（high / medium / info / low）。
3. 将 `archive_candidate` 与 `high/medium` 按「编号 / 一句话 / 严重度 / 位置」呈索引表，请用户勾选；**不擅自批量改盘或归档**。
4. 勾选后逐项执行：归档走 §5，半更新/断链按真相源修复并复跑 `check` + `memory-lint`。

## 5. 原子归档 / 迁改确认流程

`doc_gov.py archive` 原子执行 6 步：改 frontmatter（`updated` 今日；`task` 改终态并清 `blocker`，`受阻` 未传 `--status` 会拦，`已被取代` 必写 `superseded_by`；`note` 不加 `status`）→ `os.path.relpath` 重算正文非 URL 非绝对相对链接（保留 `#anchor`）→ 移动文件 → 更新 `MEMORY.md`（移除活跃条目、校准 `归档 N 篇`）→ 追加 `archive/MEMORY-ARCHIVE.md` → 扫描并同步全量反链（本根 + 另一记忆根 + `AGENTS.md` + `extra_ref_globs`）并调用 `memory-lint`。

`doc_gov.py mv` 同理处理改名/跨目录移动，并同步 `MEMORY.md` 与 `MEMORY-ARCHIVE.md`。

规则仓记忆根（`~/.config/opencode/practice/.opencode/`，随 `--repo ~/.config/opencode/practice` 定位）同样支持 `archive` / `mv`，照常调用 `memory-lint --repo ~/.config/opencode/practice` 校验。

历史非标准文档（缺 frontmatter 或旧 type）归档时默认归一化 frontmatter 后迁入 `archive/tracking/`，不在 `archive/` 根下双轨存放。

**执行门禁**：先跑不带 `--apply` 的 dry-run，向用户展示目标路径、正文链接改动数与受影响反链清单（文件+行号）；确认后再加 `--apply` 落盘。

## 6. `diff-entities` 保真核对流程

重写/瘦身/压缩长文档（尤其是 `fact-todo-v1`、`feature-v1` 或规则文档）时：

1. 改前将原文件复制到 `/tmp/opencode/<name>.before.md`；
2. 改后跑 `python3 "$G" diff-entities /tmp/opencode/<name>.before.md <after_file>`；
3. 逐条核对被删除的日期、版本号、IP/端口、脚本路径与反引号配置键——确系过时才允许删，误删立即补回。
