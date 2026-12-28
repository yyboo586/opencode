# Skill 体检

> 归属：`rules-audit` 阶段 2（静态检查）与阶段 3（会话证据）。本文件是 skill 分类、排除名单、静态清单、量化信号、深读规则与派发方式的唯一真相源。
> 报告与基线规范见 [audit/README.md](audit/README.md)；机械扫描工具 `scripts/skill_scan.py`。

## 范围

全局 `skills/*`、`adapters/agy/plugin/skills/*`、`~/.agents/skills/*` 与仓内 `<repo>/.opencode/skills/*`（含 `z_rb/*`）；排除名单见下（当前 `archify`、`grill-me`、`web-tools-guide`）。

## 排除名单

- `archify`、`grill-me`、`web-tools-guide`：非用户自写/非用户维护，阶段 2 静态检查与阶段 3 会话证据都不审（同名项目副本同样跳过；规则文档中指向它们的路径仍属阶段 1 死链检查）。
- 仓内 `git-commit` 项目副本（当前仅 `rbiotserver/.opencode/skills/git-commit/` 为本仓特化例外）：不审（全局 `git-commit` 仍审）；`link_scan.py` 预算检查跳过该副本；`skill_scan.py` 仅按 skill 名称统计，无法区分全局/仓内副本。
- 只排除本名单列出的 skill；新增排除项需用户确认。

## 分类与审核深度

| 类型 | 例子 | 阶段 2 静态 | 阶段 3 会话证据 |
|---|---|---|---|
| 流程/清单型 | `code-review`、`rules-audit`、`session`、`tracking-memory`、`git-commit`、`run-local`、`subagent-orchestration` | 全量 | 加载过该 skill 的会话：低频全读；中高频机械全覆盖 + 必深读异常全读；核对流程、闸门、判据是否执行 |
| 原则/约束型 | `engineering-practices`、`tdd-workflow` | 全量 | 不做逐场语义精读；查可量化硬规则信号（如 timeout / heredoc / 分段停点 / 测试先行 / 重复修改）+ 必深读异常全读；必要时补少量正常样本并标注抽样 |
| 知识/操作手册型 | `field-ops`、`opengauss-ops` | 全量 | 加载过且出现工具错误/用户纠正/返工的会话全读；核对事实、命令与操作流程 |
| 教学/教练型 | `design-coach` | 全量 | 加载过且出现工具错误/用户纠正/返工的会话全读；核对事实、流程与边界 |
| 非自写/工具型 | `archify`、`grill-me`、`web-tools-guide` | 不审 | 不审 |

- 新 skill（如 `run-local`）按内容归类，不预设；未列出的 skill 默认按流程/清单型做静态检查，再按实际内容判断会话侧深度。

## 阶段 2：静态检查（所有未排除 skill，不读会话）

- **触发与描述**：`description` 触发词能覆盖实际用户说法，不过宽/过窄；正文与触发词一致。
- **流程可执行**：步骤、输入输出、停点/闸门、完成判据完整；没有“看情况”式空步骤。
- **单源**：机制/规则只在 skill（或它指定的 references）；`practice/.opencode/`、README、AGENTS 只留事实/示例/指针；无跨文件重复规范段。
- **引用与脚本一致**：references/ 路径存在（用 `scripts/link_scan.py`）；文档里的命令、参数、退出码与脚本实现一致；脚本有用法与错误处理。
- **不引外部仓库**：skill 与 references/scripts 不引用外部仓库的文档、脚本、代码；所需事实写入 skill 自身，或指向本仓 `go.mod` / 配置文件约定（机制/审计类 skill 可写通用路径规范或本 skill/全局仓路径，不固定业务仓文件路径）。
- **边界与重叠**：与其它 skill 的触发词/职责边界清晰；重叠判断读规则段落，不只看标题/触发词，同一规则换说法也算重叠。
- **体积与预算红线**：统一跑 `scripts/link_scan.py --budget` 实测（覆盖全局 `skills/`、`adapters/agy/plugin/skills/`、`~/.agents/skills/` 与非生成项目 `<repo>/.opencode/skills/`）：非排除 skill frontmatter `description > 150 tok` 为硬违规（退出码 1）；单篇 `SKILL.md > 4,000 tok` 或复合技能链 `> 8,000 tok` 记软告警，长清单/示例下沉 `references/`；`~/.agents/skills/` 存在托管外 skill 时告警登记。**注：`>4,000 tok` / `>8,000 tok` 仅作触发人工审视的线索；是否拆分只取决于内容职责与按需加载边界（`2,000t` 若混杂低频/不同时机内容仍应拆，核心原则本体即使超线也不为凑 token 硬拆）。**
- **工程化分层（反提示词堆积）**：按 skill 类型判断合理形态，不追求一刀切：
  - `SKILL.md` 只作**操作卡**（触发 + 闸门 + 命令/脚本入口 + 进入对应步骤前的**强制必读指针**），删掉与正文重复的尾部清单；
  - **流程/扫描型**（存在高频确定性检查，如扫文件/算预算/查 `go.mod replace`/编译预检）：确定性步骤优先下沉 `scripts/` 只读脚本，AI 只看脚本输出做语义判断；
  - **知识/操作手册型**（如运维手册）：按场景物理拆分到 `references/`，入口只留场景路由与不可协商红线，不强凑脚本；
  - **原则/短红线型**（如 `engineering-practices`、`field-ops`、`tdd-workflow`）：保持精炼单源即可，不硬拆跳转、不硬写脚本；
  - **下沉防漏读**：凡将细则移入 `references/`，入口对应步骤必须给出明确必读指针，并在瘦身后复核关键约束零丢失（P4）。
- **P4 分级防失真护栏**：生产运维类 Skill（如 `field-ops`、`opengauss-ops`、`run-local`）瘦身或迁移时，必须做「实体/红线自动差集核对（数值阈值 / 路径 / 命令 / 状态码 / 例外 / 禁止项）+ 逐条复核」；优先物理拆分下沉与去重去水，禁语义抽象吞约束。普通 Skill 做常规语义复核。
- **项目副本**：`<repo>/.opencode/skills/<skill>/SKILL.md`（含 `z_rb/*`）与全局比对，先 `diff --strip-trailing-cr` 排除 CRLF 噪音，再按内容判断：
  - SAME / DIFF（漂移 or 本仓特化，特化须在文件头写明差异）/ 无全局源；
  - 无全局源的跨项目副本（如 `anti-fake-test`）考虑提升为全局 skill 或说明各仓为何不同；
  - 生成类（`openspec-*`）不提升，只登记来源；
  - 已登记例外：工作区 `AGENTS.md` / `README.md` 明确写明“暂不修改 / 以全局为准”的差异不算待处理；报告仍列 DIFF +「已登记例外」，下轮不重复报问题（除非例外描述与现状不符）。
- **规则归属**：机制型 skill 的规则段与 `practice/.opencode/`、工作区 `README.md`、仓 `AGENTS.md` 对照；区分规则源 / 参数事实 / 仓级差异 / 教程 / 执行层。
- **输出**：每个 skill 一行覆盖结论（通过 / 问题索引）+ 迭代改法 + 验收判据，写入报告阶段 2；停下确认后修改，改后校验引用、脚本与相关测试。

## 阶段 3：会话证据与量化

### 机械全量（必须，覆盖窗口内全部会话）

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/skill_scan.py \
  --source both --since YYYY-MM-DD --until YYYY-MM-DD --exclude <SESSION_OR_UUID> --json
```

- 一次遍历窗口内 OpenCode（`opencode.db`）与 `agy`（`transcript.jsonl`）全部会话（`--source` 支持 `both` / `opencode` / `agy`；`--exclude` 兼容 OpenCode `ses_...` 与 `agy` 会话 UUID，可重复）。
- 识别口径：OpenCode 从 `skill` 工具调用入参识别；`agy` 从 `read_file` / `view_file` 读取 `.../skills/<name>/SKILL.md` 路径识别（对应工具响应报错计入 `skill_errors`）。
- 输出按数据源计数（`sources: {opencode, agy}`）及每个 skill：
  - 加载会话数、调用次数、主会话 / 子 Agent 分布；
  - 信号（全量记录）：高摩擦轮（同轮 ≥2 项摩擦信号）、疑似用户纠正、工具错误 ≥2、shell heredoc、skill 调用失败；
  - **必深读异常**：高摩擦轮、疑似用户纠正、skill 调用失败；`field-ops` 额外将 shell heredoc 视为必深读；工具错误 ≥2 / 非 field-ops 的 heredoc 作为辅助信号记录，可人工追加深读；
  - 体量档位（低频/中频/高频）、深读策略、需深读会话清单（`required_deep_sessions`）；
  - 0 样本全局自写 skill 清单（`zero_sample_skills`，自动与全局非排除 `skills/*` 全集做差集）。
- 确定性信号 100% 覆盖；语义质量仍需深读，不得写成“已全量深读”。
- 索引覆盖 OpenCode 显式 `skill` 工具加载与 `agy` `read_file`/`view_file` 读取 `SKILL.md`；系统提示词直接注入或仅读 `references/` 不在内，“该加载没加载”属于触发遗漏线索，报告单独标未覆盖风险 / 人工核查。
- 排除名单中的 skill（`archify`、`grill-me`、`web-tools-guide`）在结果中忽略。

### 体量分档与深读规则

| 档位 | 判定（窗口内加载会话数） | 深读策略 | 例子（2026-11-16~12-16 实测） |
|---|---|---|---|
| 低频 | ≤10 | **全部深读**，不抽查 | `rules-audit`（4）、`opengauss-ops`（1） |
| 中频 | 11–30 | 机械全量 + 所有必深读异常会话全读；必要时补正常样本并标注抽样 | `tdd-workflow`（21）、`code-review`（14）、`field-ops`（11） |
| 高频 | >30 | 机械全量 + 所有必深读异常会话全读；正常会话不逐场深读，报告显式写未深读数 | `tracking-memory`（原 memory，84）、`engineering-practices`（67）、`session`（45） |

- 0 样本 skill：阶段 2 静态照常；会话侧按下方「使用频率与活性审计」做定性（不再仅记 0 样本跳过）。
- `skill_scan.py` 输出的 `required_deep_sessions` 是默认清单；人工可追加，不能减少（减少须在报告说明理由）。
- 阈值默认 `--low-max 10`、`--mid-max 30`，需要调整时在报告中记录。

### 使用频率与活性审计

- **全集与趋势对照**：拿全局非排除自写 skill 全集对比 `skill_scan.py` 窗口加载场次（含 `zero_sample_skills`），并与上轮报告做同口径（`source × main/all`）频率趋势对比。
- **0 样本 / 持续极低频**（连续 ≥2 窗口为 0，或显著低于窗口内同类任务量）：不得只记“0 样本”草率跳过，必须给出三选一定性结论：
  1. **正当低频**：偶发高危运维/发版/排障手册（如 `opengauss-ops`）→ 标「正当低频，保留」；
  2. **触发失灵**：窗口内存在相关任务但 AI 未加载 → 修 `description` 触发词或在上游规则补明确触发钩子；
  3. **重叠 / 已废弃**：长期无需求或职责已被其他 skill 吸收 → 提议合并或归档退役，停止白占常驻 `description` token。
- **高频（>30 场）**：标为高杠杆优化对象，重点复核 `SKILL.md` 入口体积、同会话复读率与误触发率。

### 子 Agent 派发

- 默认按**会话切片**派发：每片 10–20 场会话，一个子 Agent 负责该片里出现的多个 skill，不按 skill 逐个派发重复读同一批会话。
- 低频 skill（如 `rules-audit`、`run-local`）可合并交给一个子 Agent 全量深读它的全部加载会话。
- 子 Agent 只读；按各 skill 类型清单输出：`skill / session_id + turn / 证据 / 问题 / 严重度`。
- 派发与监控遵守 `subagent-orchestration`（模型选择弹框、上下文预算、状态回报、失败兜底）。

### 覆盖台账与报告字段

阶段 3 报告必须写覆盖台账，每个 skill 一行：

| 字段 | 含义 |
|---|---|
| skill / 类型 | 名称与分类 |
| 加载场次 | 窗口内显式加载该 skill 的会话数（主/子分布） |
| 机械覆盖 | 全部会话已过 `skill_scan.py` |
| 需深读 | `required_deep_sessions` 数量（低频=全部加载会话；中高频=必深读异常会话） |
| 已深读 | 实际深读会话列表 / 数量 |
| 未深读及原因 | 如“高频正常会话未深读”“预算截断”“0 样本” |
| 发现 | 问题索引或“无” |

同时写：0 样本/极低频 skill 的活性定性（正当低频 / 触发失灵 / 重叠或废弃）、上一轮需验证 skill 的改后效果（有则写 before/after 证据）、本轮 skill 迭代改法与验收判据、下轮优先验证项。

### 会话驱动迭代与停点

1. **取信号**：AI 自主扫描时间窗（不要求用户手列异常会话），对候选读 `summary` → `turn`/`step`/`raw`。
2. **定根因**：每条候选落到 `session_id + turn + 原话/数字`，区分 **规则冲突/表述过宽、工具/依赖失效、缺命令/示例、任务本身复杂**；不用规则补丁掩盖工具 Bug。
3. **最小改法与验证**：只改一处唯一源并写可验证判据；改后复跑工具或在新会话做 before/after 对比，达标才收口。
4. **停点**：写入阶段 3 报告（机械台账 + 覆盖台账 + 效率与 ctx 指标 + 候选索引），停下确认后再进入阶段 4。
