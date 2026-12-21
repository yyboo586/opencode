# rules-audit 评审报告与基线

> 归属：`rules-audit` skill。会话原始读取由 `session` skill 提供；本目录放阶段化评审报告、会话效率审计方法、报告与索引。
> 工具：`scripts/link_scan.py --budget`（死链与阶段 1/2 体积/frontmatter 红线）、`scripts/memory_scan.py`（记忆库确定性体检，只读）、`scripts/skill_scan.py`（双源 skill 使用机械全量扫描）、`scripts/session_audit.py`（双源会话效率与 `ctx`/`Δctx`/7 桶/compact 审计，只读；OpenCode 复用 `~/.config/opencode/lib/opencode_db.py`，`agy` 复用内部 `_agy_reader.py`）。
> 报告：一次评审一份文档（`YYYY-MM-DD-<type>.md`）；旧报告不再修改（仅允许在 CHANGELOG 注明口径更正），索引见 [CHANGELOG.md](CHANGELOG.md)。

## 报告类型与生命周期

- **阶段化全量评审**：默认类型 `full`，一次 `rules-audit` 触发新建一份 `YYYY-MM-DD-full.md`，包含阶段 0–4。
- **独立会话效率审计**：用户只要求「会话效率审计 / 基线 / 复测」时，沿用 `YYYY-MM-DD-baseline.md` / `YYYY-MM-DD-retest.md`；阶段化评审的阶段 3 可包含同口径效率段，不强制另开报告。
- **写入节奏**：评审进行中按阶段追加对应章节（阶段审核完先写报告再停下汇报）；阶段 4 完成后冻结整份报告。旧报告不改，口径更正只在 CHANGELOG 说明。
- **报告元数据**：触发时间、窗口（含端点）、范围、排除会话、git 状态（HEAD / 暂存 / 工作区）、基线来源。

### 阶段化报告结构

```markdown
# YYYY-MM-DD 全量评审

> 触发：...｜窗口：since → until｜范围：...｜排除：...｜git：...
> 基线：上一份报告链接 / 遗留项摘要

## 阶段 0 准备与基线
- 上一份报告遗留/待验证项：已解决 / 复发 / 新增
- 窗口、范围、排除会话、近期变更残留扫描结果

## 阶段 1 规则/文档静态体检
- 覆盖范围与计量（文件/行/字符/token）
- 记忆库体检：`memory-lint` / `memory_scan.py` 结果、深读范围与结论
- 发现索引：ID | 严重度 | 位置 | 证据 | 状态
- 用户决策、实际改动、改后验证

## 阶段 2 Skill 体检
- 覆盖的 skill 与排除项（见 `references/skill-audit.md` 排除名单）
- 问题索引：ID | 严重度 | skill/位置 | 证据 | 状态
- 迭代改法、验收判据、实际改动、改后验证

## 阶段 3 会话证据与效率审计
- 机械扫描窗口/会话数/skill 数；命令与排除会话
- 效率指标（同口径分层汇总）与趋势对比
- 覆盖台账：skill | 加载场次 | 机械覆盖 | 需深读 | 已深读 | 未深读及原因 | 发现
- 问题/迭代候选索引与证据（session_id + turn）
- 决策、实际改动、改后验证

## 阶段 4 复验与收口
- 各阶段改动文件清单（对齐 git diff）与验证结果
- 未做项 / 风险 / 需下轮验证项
- 下一轮基线摘要
```

## 基线规则

- **阶段 0 必读**：上一份报告 + `CHANGELOG.md`。把上一轮的「未做项 / 需下轮验证项」逐条标为 已解决 / 复发 / 新增。
- **窗口**：默认从上一份报告截止日 + 1 到当天；无历史报告或用户指定时按用户窗口（脚本默认近 14 天）。
- **指标基线**：只与同口径比较（主会话对主会话、全量对全量）；报告记录窗口天数、口径与排除会话。
- **Skill 基线**：沿用上轮覆盖台账与 skill 加载分档；上轮修改过的 skill 优先做改后效果验证。
- **下轮清单**：阶段 4 写清遗留与下轮优先验证项，下轮阶段 0 直接读取，不靠会话记忆。

## 会话效率审计（方法与口径）

**步数只是筛查信号，不是效率判定。** 长轮可能是复杂任务正常推进；短轮也可能反复失败/返工。本审计先用步数和不重复操作筛出候选，再用摩擦信号、任务类型与结果复核判断是否值得改规则；只有按 `rules-audit` 阶段 3.4 下钻（`session_id + turn + 步骤`）后才能得出根因结论。

### 数据源与范围

- **双源只读**：
  - OpenCode：`~/.local/share/opencode/opencode.db`（只读 SQLite）；
  - Antigravity CLI（`agy`）：`~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`（可用 `AGY_BRAIN_DIR` 覆盖，只读 JSONL）。
- 默认窗口：近 14 天（`--since` 默认 14 天前，`--until` 默认今天含全天）；可用 `--since` / `--until` 指定（含端点，本机时区）。
- 数据源选择：`--source {both,opencode,agy}`（默认 `both`）；`both` 下某一数据源不存在时温和跳过并注明，单源显式指定但缺失时退出码 2。
- 会话过滤：OpenCode 按 `time_updated`、 `agy` 按事件 ISO8601 `created_at`（或文件 mtime 兜底）筛选；**默认包含主会话与子 Agent 会话，报告分层展示**；`--exclude` 同时兼容 OpenCode `ses_...` 与 `agy` 会话 UUID。
- 复测对比主看同口径比率/结构；窗口天数、数据源、任务类型不同时不要直接比总数，也不要拿主会话基线和全量复测直接对比。

### 指标口径

#### 步数筛查（仅找候选）

- **长轮**：一个 user 消息后跟 ≥20 条 assistant 消息；按 assistant 消息数计步，不按工具调用数。20 步是人为筛查线，不是“低效线”。
- **长会话**：≥20 条 user 消息。
- **主导长轮**：最大单轮 ≥20 步，且该轮步数 ≥ 全会话步数的 50%。
- **单轮最大步数分桶**：`100+ / 50-99 / 20-49 / 10-19 / <10`（每会话只落一个桶）。

#### 摩擦信号（异常候选）

同一用户轮次内统计，阈值用于减少噪声；均为**信号**，不是单独定罪依据：

| 信号 | 判定 |
|---|---|
| 重复编辑 | 同一文件 `edit` / `write` / `patch` ≥5 次 |
| 重复读取 | 同一文件 `read` ≥5 次 |
| 重复命令 | 同一 shell 命令（空白归一后）≥3 次 |
| 工具错误 | 工具 `state.status` 为 `error` / `failed` ≥2 次 |
| 疑似用户纠正 | 非首轮用户消息命中明确纠正语境：`不对`（后接空白或标点）/`说错了`/`理解错了`/`你错了`/`错了`（后接空白或标点，排除“出错了”）/`不是这样`/`重来`/`重新做`/`撤销`/`发错`/`漏了`/`没解决`/`还是不行`/`改错`/`修错`；仍为启发式，需人工复核 |

- **高摩擦轮**：同轮 ≥2 项信号。
- **短轮高摩擦候选**：步数 <20 且 ≥2 项摩擦信号。
- **doc-write 子 Agent**：`parent_id` 非空且首轮/标题命中「只写文档 / 文档写入 / 只落字 / 不改脚本 / subagent spawned」等标记。它们的多文件、多章节写入通常会产生同文件 ≥5 次 edit，报告中单列类型，不计入“非 doc-write 短轮异常”（`short_high_friction_non_doc_turns`）；主 Agent/非 doc-write 子 Agent 的短轮异常才优先作为规则优化候选。
- **长轮无摩擦**：步数 ≥20 且 0 项信号——标记可能是正常复杂任务，不直接进优化候选。

#### 分层口径（主会话 / 子 Agent）

- `main`（主会话）：`parent_id` 为空；`subagent_doc_write`（doc-write 子 Agent）：`parent_id` 非空且命中 doc-write 标记；`subagent_other`（其他子 Agent）：其余子会话；报告同时给“全量”。
- 所有总量、比率、shell 与摩擦指标按这三层分别输出，并保留全量口径；`doc-write` 子 Agent 仍单列。
- 趋势对比只用同口径：主会话对主会话，或全量对全量；不要把主会话基线与含子 Agent 的全量复测混比。任务类型粗分当前按全量统计，仅作辅助。

#### 任务类型（自动粗分，供参考）

按会话标题/目录关键词粗分为：规则/skill/会话、文档/台账、发版/部署/升级、排障/验证、代码/审核、其他。只用于分组看差异，不替代人工判断；标题词可能误分类。

#### 上下文水位（`ctx`）与单步暴涨（`Δctx`）口径

`session_audit.py --mode full|ctx` 在同一遍扫描内输出双源上下文水位与增量归因（`--mode efficiency` 仅输出步数与摩擦章节）：

| 指标 | 口径 |
|---|---|
| `ctx` 公式 | `agy`：`PLANNER_RESPONSE` 步 `input_tokens + cache_read_tokens`；OpenCode：有效 assistant 消息 `input + cache.read + cache.write`（兼容 `message.raw.tokens` / `usage` / `step-finish`） |
| 缓存命中率 | `agy`：`cache_read / (input + cache_read)`；OpenCode：`cache.read / (input + cache.read + cache.write)`（按 `source × population` 加权） |
| 水位分布 | 按 `source × population`（`main` / `subagent` / `all`）输出 `ctx_first`、`ctx_peak`（中位/p90/最大）、`≥200k` 与 `≥300k` 会话数及占比、轮均/步均净增 |
| `compact` 次数 | OpenCode `compaction` part / `summary=true` 标记，或单步 `ctx` 骤降 `>40%` 且 `≥50k`；`agy` compaction 事件或同等骤降判定 |
| 同会话重复读 | 同会话内再次读取已读文件路径的次数 / 总读取次数 |
| `Δctx` 暴涨 | 统计正 `Δctx ≥5,000` 与 `≥10,000` 步数及吃掉的净增占比，并输出 Top-N 暴涨步（脱敏摘要） |
| 7 桶归因 | 按步内工具载荷字节占比分摊正 `Δctx`（无工具或非工具剩余归 `model_user_overhead`）；7 桶为 `rules_memory` / `skills_refs` / `code_docs` / `shell_ok` / `shell_err_sandbox` / `session_or_search` / `model_user_overhead`；**路径判定 `/skills/` 严格优先于 `/memory/`**（避免旧 `skills/memory/*` 误入 `rules_memory`） |

#### 质量/结果（人工复核）

脚本不判断任务是否完成/正确。优化规则前需按 `rules-audit` 阶段 3.4 读 `summary` → `turn` / `step`，核对：任务是否完成并验证、有没有用户返工、结果是否被接受。**先看质量/结果，再看摩擦和成本，最后才用步数排序。**

### 命令

```bash
# 阶段 1/2：死链 + 规则/skill 体积与 frontmatter 预算红线
python3 ~/.config/opencode/skills/rules-audit/scripts/link_scan.py --budget

# 阶段 3：双源 skill 使用机械全量扫描
python3 ~/.config/opencode/skills/rules-audit/scripts/skill_scan.py \
  --source both --since 2026-12-06 --until 2026-12-19 --exclude <SESSION_OR_UUID> --json

# 阶段 3：双源会话效率 + ctx/Δctx/7 桶/compact 审计
A=~/.config/opencode/skills/rules-audit/scripts/session_audit.py
python3 "$A" --source both --mode full --since 2026-12-06 --until 2026-12-19 --exclude <SESSION_OR_UUID> --top 12 --json
# 仅看 ctx 水位与 7 桶
python3 "$A" --source both --mode ctx --since 2026-12-06 --until 2026-12-19 --top 12
```

- `--json` 用于复测对比与归档；`--top` 控制在 Top 表和摩擦候选中显示的条数。
- 历史窗口重跑会随同日后续会话变化；报告必须记录执行时间、窗口与排除会话。

### 筛查参考线（2026-12 基线，仅看趋势）

| 指标 | 基线快照 | 参考线一 | 参考线二 | 说明 |
|---|---:|---:|---:|---|
| 有 ≥20 步长轮的会话占比 | 78.7% | <65% | <55% | 只反映长轮候选多少，不等于效率 |
| 长轮步数占比 | 57.8% | <50% | <45% | 同样只是步数结构 |
| `cd` 开头 shell 占比 | 56.1% | <40% | <30% | 规则遵从信号 |
| 单文件重复读/改最大值 | 47 次 | <30 | <20 | 需结合任务类型/是否无进展重复编辑 |
| 工具错误率 | 0.75% | ≤1.0% | ≤1.0% | 质量辅助信号 |

> 基线是 2026-12-05 当日快照，数据见 [2026-12-05-baseline.md](2026-12-05-baseline.md)。这些参考线只用于看整体趋势和找候选，**不用于判定单个任务效率，也不直接写“达标/未达标”结论**；2026-12-16 起加入摩擦信号与任务类型分层。

### 限制

- 步数不等于工作量：一次 20 步的深度排查可能比 50 步重复编辑更有价值；19 步的简单任务也可能很浪费，需看摩擦与结果。
- 长轮不一定是浪费：现场部署、批量验证可能天然需要多步。
- 任务类型会变化：需按类型分组看，报告需标注任务类型偏差。
- 工具错误只按 `state.status` 近似统计，未解析输出正文中的失败；`timeout` 是安全要求，不应当作低效指标去优化。
- 历史会话存在三种 parts 存储格式；统计已合并，旧数据口径仍可能与 v2 会话略有差异。
- 快照会随窗口内后续会话变化；旧基线报告（2026-12-05）的 141 会话是**主会话口径**（不含子 Agent 会话），而 2026-12-16 复测的 190 会话是**全量口径**（含子 Agent）。2026-12-16 同窗口重跑全量 147 会话 = 主会话 141 + 6 个子会话（其中 5 个创建于 11-21/11-23，1 个创建于 12-05 17:57），差异同时包含口径差异与快照时点差异，见 [2026-12-16-baseline-rerun.md](2026-12-16-baseline-rerun.md)。

### 报告流程

1. 按固定窗口运行 `session_audit.py`（含 `--json`），记录命令、窗口、排除会话、执行时间。
2. 阶段化全量评审：把效率指标写入阶段 3 报告；独立效率审计：新开 `YYYY-MM-DD-<baseline|retest>.md`。两者都须含分层汇总（主会话 / 子 Agent / 全量）+ 步数筛查（标注仅候选）+ 摩擦信号 + 任务类型分层 + 短轮高摩擦/高摩擦候选（doc-write 子 Agent 单列）；趋势对比只用同口径，不要用步数指标直接下“效率达标/未达标”结论。
3. 在 `CHANGELOG.md` 对应表追加一行摘要和链接；不修改旧报告。
4. 优化规则前按 `rules-audit` 阶段 3.4 下钻候选（先看结果/返工，再定根因：规则/skill、工具/脚本、任务性质）；只有根因在规则/skill 才改规则，并在下一份报告验证。
