# Skill / 知识库治理与迭代：外部资源整理

> 主题：AI Agent Skill 与知识库的**沉淀、治理、迭代**——如何防止 skill 库腐烂、如何规模化维护、如何持续评估。
> 整理日期：2026-08-15；补录 2026-08-19（会话分析 / 自进化方向）。所有资源均经实际抓取验证（标注 ✅ 的为深度验证，其余为搜索结果待扩展）。

---

## 一、深度验证资源（✅ 已抓取原文）

### 1. Hermes Curator: An Autonomous Skill-Maintenance Agent（最相关）

- **来源**：https://hermes-tutorials.dev/blog/autonomous-curator/（Nous Research 的 Hermes Agent 官方教程，2026-05-26）
- **主题**：7 天周期自动运行的 skill 维护 agent

**核心机制**：

```
Gateway cron ticker (7-day default)
  └─ auxiliary.curator process
       ├─ Scans ~/.hermes/skills/ (excluding bundled/hub skills)
       ├─ Grades each skill: usage stats, content quality, freshness
       ├─ Classifies: keep / consolidate / prune
       ├─ If consolidate → merges related skills, updates references
       ├─ If prune → archives dead skills (never deletes)
       └─ Writes report to logs/curator/run.json + REPORT.md
```

**合并逻辑（consolidation）**：
1. **内容重叠评分**——比较 skill 正文结构相似度（步骤/命令/坑点）
2. **使用量检查**——两个低使用量同域 skill 直接合并；高使用量重叠 skill 只给建议不自动合并
3. **引用路径统一**——合并后统一 references 路径，旧路径用 `absorbed_into` 元数据转发
4. **版本号提升**——合并后 skill 升 `version: 2.0.0`

**护栏（guardrails）**：
- pinned skills 拒绝删除（`skill_manage(action='delete')` 被拒）
- hub 安装的 skill 永不修改
- 归档进 `~/.hermes/trash/` 而非 `/dev/null`——可 `mv` 恢复
- 每次运行必写报告（即使无操作），留审计轨迹

**与你的现状对照**：你的 §9 错题本 + update-profile Step 9 + skill 提取机制已覆盖大部分功能（评分/合并/归档），**缺"使用统计驱动"**——Hermes 按 30 天使用次数排序（most-used / least-used），你的机制没有使用量数据。

### 2. Google Cloud Blog: How we build, test, and scale Google Agent Skills（治理标杆）

- **来源**：https://cloud.google.com/blog/topics/developers-practitioners/behind-the-scenes-how-we-build-test-and-scale-google-agent-skills/（2026-08-04，Google 官方）
- **主题**：Google 官方 skill 仓库的规模化质量治理

**核心机制**：

| 机制 | 内容 |
|------|------|
| **标准化布局** | 每个 skill 遵循统一仓库布局（frontmatter/目录/命名）|
| **CI/CD 自动检查** | Linters（frontmatter 元数据/行数/目录布局/命名规范）+ Link Checkers（测每个 URL 防 404 和幻觉链接）+ AI 辅助结构检查 |
| **提交时评估** | 作者必须提供评估 prompt 套件 + 评分 rubric；新 skill 先内部评估再发布 |
| **每周质量检查** | 定时评估任务跑全库，抓回归 |
| **2x2 评估矩阵** | 对比"有 skill vs 无 skill"的 Accuracy（响应质量/任务完成率）和 Efficiency（token 消耗/耗时），多框架多次运行取统计显著 |
| **所有权规则** | repo maintainers 管仓库健康/CI/架构标准；skill owners 管长期维护（API 变了 owner 更新，评估发现退化 owner 修）|

**关键教训**："**Skills are products, not snippets**"——skill 是活产品不是一次性文档，必须有明确 owner。

**与你的现状对照**：你缺**评估套件**（on-submit + weekly evals）和**所有权规则**（谁负责维护哪个 skill）。你的 skill 目前是"写了就完"，没有"评估它是否真的提升 accuracy/efficiency"的机制。

### 3. Turing Post FOD#152: Why Skill Curation Is the Next Bottleneck（趋势综述）

- **来源**：https://www.turingpost.com/p/ai-agent-skills-why-skill-curation-is-the-next-bottleneck（2026-05-11）
- **主题**：skill curation 是下一个瓶颈

**核心观点**：
- skill 是"比 agent 小、比 prompt 持久"的可复用程序
- 四单元对比：Prompt（临时指令，会话后消失）/ Skill（可复用程序，**需 curation/versioning/retrieval**）/ Agent（多步执行，无稳定程序会乱即兴）/ Workflow（操作序列，无记忆会脆）
- 引用论文：SkillOS（skill curation 本身）、From Context to Skills（上下文→可复用行为）、From Skill Text to Skill Structure（skill 结构化表示）
- 趋势判断：**"operational memory"（操作记忆）是新兴层**——系统能存储/评估/版本化/检索/改进程序
- 深层含义：智能过剩时代，**curated procedural knowledge 成为竞争资源**

### 4. ClawVox: 9 Lessons from a 1,484-Skill Library（规模教训）

- **来源**：https://clawvox.com/blog/ai-agent-skills-library（2026-05-30）
- **主题**：1484 个 skill 的规模教训

**最相关的 4 条**：
1. **Bundles 防 skill sprawl**——装 1484 个全激活 = 混沌引擎；用 curated bundles（按角色/目标分组）做解药
2. **Verification 内建**——"如果 skill 不包含验证，它不是 skill，是建议"；最贵的失败模式是"自信的进展 + 薄弱的证据"
3. **权限治理**——更多 skill = 更多工具访问（shell/写仓库/浏览器/部署），permissioning 不能事后补
4. **模型会轮换，harness 和 skill 会持久**——投资能穿越模型更替的部分

---

## 二、会话分析 / 自进化资源（✅ 已抓取原文，2026-08-19 补录）

> 主题：从本地 AI 会话日志提取价值信息（错误模式 / 工具统计 / 用户偏好），驱动规则文档 / 配置自改进。独立成章，避免与一（skill 治理）混淆。

### 1. session-analytics: 会话日志驱动的每周自优化循环（最相关）

- **来源**：https://github.com/shihchengwei-lab/session-analytics（2026-08，Agent Skill，MIT）
- **主题**：分析工具自身本地会话日志（Claude Code / Codex 等），产出周报 + 有证据的配置改进提案

**五阶段管线**：Route（定模式/窗口）→ Build（extract 脚本压缩原始日志 → 一行一会话）→ Analyze（小脚本算数）→ Report（模板周报）→ Apply（仅 weekly review，改配置）。

**周报骨架**：

```
Window: <日期> · N 会话，M 个有质量评估
Outcomes: <成果分布，无评估如实说明>
Top frictions: <top 2-3 摩擦类型+计数>
Volume: <打开会话跨度（非活跃时间）· token · 最活跃项目>
Notable: <最有教学意义的失败/停滞会话>
Suggestions: <1-3 条，每条附证据>
```

**应用层机制**：
- **管理规则块**：AGENTS.md 内 fenced 块，硬上限 10 条（首装 3 条），每条带 since/confirmed 日期 + 证据括号；整块重推导：keep / rewrite（摩擦复发→改措辞或换机制，**不叠加第二条**）/ merge / retire（目标摩擦 2 个连续评审周无复发即毕业；间隔多周后缺席是缺失数据非无摩擦）
- **模型变更重查**：仅旧模型确认的规则不自动保留——跨模型证据贬值，新模型不体现的摩擦提前退休
- **harness 修复优先**：摩擦能用钩子/env/权限机械强制的，给 config diff 而非规则行；机制落地即退役它替代的文字规则
- **adopt-before-build 阶梯**：装现成 → 配置 → 提取片段 → 模仿写小版 → 自建（只在提案是"构建"时爬）
- **机械写入门禁**：validate_rules_block.py 字节级校验 marker 边界与条数上限，失败拒显 diff；可选 PreToolUse 钩子写时再验（fail-open，钩子崩不锁配置）
- **技能卫生双向**：热路径（高频调用）去摩擦，从未调用者标记停用候选；守护项：新装 skill（无证据不判）、环境类插件（状态栏/hook/MCP 不按调用计）、节奏类 skill（零调用=循环停摆→重搭触发而非退役）
- **诚实边界**：样本薄自曝（<10 会话先说）、覆盖范围必声明、"too thin to advise"是合理结论；outcome/friction 是模型判断非 ground truth

### 2. introspect: 会话日志解析命令库（Claude Code）

- **来源**：https://agentskill.sh/@neversight/introspect（agentskill.sh，2026-08）
- **主题**：从 Claude Code 会话日志提取 thinking / 工具统计 / 错误模式 / 调试轨迹

**核心**：JSONL 会话结构拆解 + jq 命令库：
- 入口类型分布 / 会话时长 / summary 速览
- thinking 块提取（推理轨迹）、tool_use 频率统计、tool_result 错误聚类（去数字后 uniq -c）
- 子代理分析（agent-*.jsonl）、跨会话搜索（会话内文件引用 grep）
- token 粗估（chars/4）、编辑文件追踪（Edit/Write tool 输入）
- 隐私注意（会话含敏感数据，导出前审凭据/路径）

**边界**：只报告不改配置（无应用层）；仅 Claude Code 格式。

### 3. pydantic-deep /improve — 7 类结构化洞察提取（Python 框架）

- **来源**：https://oss.vstorm.co/blog/self-improving-ai-agents/（2026-04，Vstorm OSS，后续有 50 会话实测博客）
- **主题**：分析近 N 天会话，按 7 类类型提取洞察，自动更新 SOUL.md / AGENTS.md / MEMORY.md

**7 类 insight（核心资产）**：

| 类型 | 内容 | 示例 |
|------|------|------|
| AgentLearning | 试错学到的项目事实 | "tests 在 tests/ 目录；make test 非 pytest；置信度 0.95（4 会话观察）" |
| Failure | 错什么 + 根因 + 修复 | "编辑 /src/main.py 实际 /app/main.py；根因假设了标准布局；修复=先查目录树" |
| Pattern | 重复工作流 + 频率 | "read → edit → test → commit；频率 12" |
| UserFact | 用户偏好与环境 | — |
| Preference | 代码风格/沟通/工具选择 | — |
| Context | 项目事实（技术栈/架构/约定） | "monorepo 用 workspace 依赖" |
| Decision | 应持久的关键决策 | — |

每类带证据字段与置信度；各类型有目标落点文件（SOUL/AGENTS/MEMORY）。

**关键声明**："不是微调不是 RAG"——结构化提取写回上下文文件；会话级独立（每次从零开始）是问题本源（周一改 config/ 路径、周二再犯、周三复发的例子）。

### 4. AgentsView — 本地会话索引与统计（20+ 工具含 OpenCode）

- **来源**：https://github.com/kenn-io/agentsview（5.1k★，MIT，Go，单二进制）
- **主题**：本地 SQLite 会话搜索 / 统计 / 成本追踪（Claude Code、Codex、**OpenCode（~/.local/share/opencode/）**、Cursor 等 20+）

**核心能力**：session list / usage daily（LiteLLM 定价，成本 + 缓存感知）/ stats（窗口分析，`--include-git-outcomes` 抓 commit/LOC/文件数；schema_version 版本化）/ FTS5 全文搜索 / 语义搜索（可选 embedding）/ Recent Edits feed / PostgreSQL 推送（团队看板）。本地优先、loopback 绑定、遥测可关。

**定位**：数据层工具（索引/统计），决策层在其外——session-analytics 的 generic.md 建议：若已有 AgentsView，优先用其 stats 输出构建 stage-2 数据集。

### 5. session-retrospective — 单会话回顾（博客式）

- **来源**：https://github.com/accidentalrebel/claude-skill-session-retrospective（12★，MIT）
- **主题**：当前会话 → 教训总结，适合贴博客/留档

**输出**：TL;DR / 初始目标 / 历程（挑战与解决）/ 错误与教训 / 值得记住的技术 / 要点。get-session.sh 取当前会话 JSONL，解析消息/工具/纠正 → 生成 markdown 到控制台（不写文件）。

**边界**：单会话、无持续状态、无应用层——与 q-a 类定位重复，参考其输出格式。

---

## 三、搜索结果（未深度验证，供扩展）

| 资源 | 主题 | 链接 |
|------|------|------|
| SkillOps 论文 | LLM Agent Skill 库自维护 | arxiv.org/html/2605.13716 |
| SkillOS 论文 | skill curation 本身 | arxiv.org/abs/2605.06614 |
| From Context to Skills | 上下文→可复用行为 | arxiv.org/abs/2604.27660 |
| From Skill Text to Skill Structure | skill 结构化表示 | arxiv.org/abs/2604.24026 |
| Alignbase: AI Agent Skills Governance | skill 治理 | alignbase.ai/blogs/ai-agent-skills-governance |
| Alignbase: AI Agent Knowledge Base | 知识库构建 | alignbase.ai/blogs/ai-agent-knowledge-base |
| skill.re: Knowledge Governance, Metrics and Continuous Maintenance | 知识治理指标与持续维护 | skill.re/learn/support/knowledge-governance-metrics-and-continuous-maintenance |
| Microsoft: Governing AI agents at scale | 大规模 agent 治理 | microsoft.com/insidetrack/blog/governing-ai-agents-at-scale-lessons-from-our-journey-at-microsoft |
| CURATION.md（开源） | skill 库 curation 手册 | github.com/rmagenot-droid/ai-agent-skills/blob/main/CURATION.md |
| Skill Curation as Operating System | 长期 agent 的操作系统 | bemiagent.com/agents/skillos-skill-curation-operating-system |
| Sista AI: AI employees for knowledge base maintenance | 知识库维护自动化 | blog.sista.ai/2026/03/ai-employees-for-knowledge-base-maintenance.html |
| Agent Knowledge: Maintenance automation | 知识维护自动化 | limecloud.github.io/agentknowledge/en/authoring/maintenance-automation |
| bpract: Building an AI Knowledge Base | 知识库构建教程 | agents.bpract.com/blog/building-knowledge-base |

**会话分析方向（2026-08-19 补录）**：

| 资源 | 主题 | 链接 |
|------|------|------|
| Claude Code 官方 /checkup（/doctor 别名） | 配置健康审计：规则裁剪、未用 skill/MCP 标记 | Claude Code 内置命令 v2.1.186+ |
| agentskill.sh 生态 | skill 市场（session-analyzer 等） | agentskill.sh |
| peterskoett/self-improving-agent | 跨平台学习框架 | deepwiki.com/peterskoett/self-improving-agent |
| Tesseract reflection 系统 | 结构化反思周期实现 | docs.bswen.com/blog/2026-03-13-ai-agent-reflection-system |
| eliteai session-analyzer | 事后验证 SKILL.md 遵从度 | eliteai.tools/agent-skills/session-analyzer |
| Session Logs and HANDOFF.md | 会话日志与交接机制 | deepwiki.com/rjmurillo/ai-agents/4.6-session-logs-and-handoff.md |

---

## 四、视频资源

- **Turing Post YouTube**（@RealTuringPost）——"Agentic Memory"系列有相关视频，但专门讲 skill 治理的视频较少
- 该主题目前以**博客 + 论文**为主，视频生态尚未成熟

---

## 五、与你的现状的差距分析

你的现有机制（§9 错题本 + update-profile Step 9 + skill 提取 + opengauss-ops 来源标注）已覆盖：

| 能力 | 你的机制 | 外部参考 |
|------|---------|---------|
| 错误沉淀 | ✅ mistakes.md + positive-rules.md | — |
| 规则提取 | ✅ skill → positive-rules（§9 第三来源）| — |
| 合并/归档 | ✅ update-profile Step 9（归并重组/压缩）| Hermes Curator |
| 来源标注 | ✅ `(from <skill-name>)` | Hermes `absorbed_into` |

**缺口**（可能是你"遇到困难"的突破口）：

| 缺口 | 外部参考 | 建议 |
|------|---------|------|
| **使用统计驱动** | Hermes Curator（30 天使用次数排序）| 记录 skill 触发频率，least-used 进归档候选 |
| **评估套件** | Google（on-submit + weekly evals，2x2 矩阵）| 为关键 skill 写评估 prompt + 期望，定期跑 |
| **所有权规则** | Google（skill owners 管长期维护）| 每个 skill 明确 owner（人或 AI 流程）|
| **防 sprawl** | ClawVox（bundles）| skill 数量增长时按域分组，避免全激活 |
| **验证内建** | ClawVox（"没有验证的 skill 只是建议"）| 新 skill 必须含验证步骤 |

---

## 六、一句话核心

**Skill 治理 = 使用统计驱动 + 评估套件 + 明确所有权 + 防 sprawl + 验证内建**——Google 的 CI/CD 治理和 Hermes 的自动 curator 是两条可借鉴的成熟路径。
