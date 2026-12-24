# 会话上下文水位（ctx）消耗过快诊断报告与优化建议

> **日期**：2026-12-19
> **状态**：O2 / O3 / O4 / O5 / O6 / O7 / O10 / O11 已实施验收（O1/O8/O9 为操作纪律与可选待办）；尚未 `git commit`（本文诊断部分为只读取证记录）
> **分析口径**：D1=A（`agy` + OpenCode 横向对比）｜ D2=A（`agy` 全量 + OpenCode 近 14 天 `2026-12-06 ~ 2026-12-19`）｜ D3=B（聚焦**单会话上下文窗口水位 `ctx` 爬坡速度**）
> **主会话**：`a794f39f-3e9b-4a18-bbc3-67d65ed1180c` ｜ **原始数据产物**：[ctx-audit-s2.json](../assets/ctx-audit-s2.json)、[ctx-audit-s3.json](../assets/ctx-audit-s3.json)、[subagent-ctx-audit-20261219.json](../assets/subagent-ctx-audit-20261219.json)、[ctx-audit-s2.py](../assets/ctx-audit-s2.py)、[ctx-audit-s3.py](../assets/ctx-audit-s3.py)

---

## 一、任务背景与确认口径

### 1.1 问题缘起
用户反馈日常会话上下文消耗很快，希望通过实测数据查清根因：究竟是**规则写得不好**，还是**平台/工具机制出了问题**，并先制定计划、通过子 Agent 完成取证分析，输出文档供审核后再决定是否实施优化。

### 1.2 确认范围与模型核实
1. **分析数据源（D1=A）**：以当前正在使用的 Antigravity CLI（`agy`）会话为主，同时抽取本机 OpenCode 历史会话做横向对照，区分“既有规则体系的长期问题”与“迁移到 `agy` 后的平台机制差异”。
2. **时间窗口（D2=A）**：`agy` 启用至今全量（排除本轮审计主/子会话）；OpenCode 近 14 天（`2026-12-06 ~ 2026-12-19`）。
3. **主观测维度（D3=B）**：聚焦**单会话上下文窗口水位（`ctx`）为何涨得快**（冷启动基线 + 每步净增量 `Δctx` 归因），以缓存命中率、累计输出 token 为辅证。
4. **子 Agent 模型兼容性核实（已验证）**：
   - OpenCode 侧 `~/.config/opencode/skills/subagent-orchestration/references/models.md` 定义的模型池（`ollama-cloud` / `opencode-go` / `zhipuai-coding-plan` 下的 DeepSeek V4.1 Flash、GLM 5.3 Flash）在 `agy` 中**不可直接调用**；
   - `agy` 仅支持 Antigravity 平台枚举模型（`inherit`、`flash_lite`、`flash`、`pro` 及 `Gemini Neon / Carbon / Helium / Hydrogen / Orchestrator` 各推理档位），本地 `opencode-compat` 插件里的 `skills/subagent-orchestration/SKILL.md` 已作对应适配；
   - 经用户弹框选定，三路子 Agent 统一使用 **`Gemini Neon (High)`** 执行。

---

## 二、分析过程与方法

### 2.1 四桶归因模型
以相邻 `PLANNER_RESPONSE`（OpenCode 为相邻有效 assistant 消息）之间的正向上下文净增量 `Δctx = curr.ctx - prev.ctx` 为核心度量，将单会话水位爬坡切分为互不重叠的四层：

```mermaid
flowchart TD
    Root["单会话上下文水位 (ctx) 增长"] --> A["桶A: 静态常驻底座<br/>(step 0 冷启动基线)"]
    Root --> B["桶B: 规则驱动的必做开销<br/>(规则与 Skill 设计)"]
    Root --> C["桶C: 工具载荷与交互模式<br/>(规则 × 机制交叉)"]
    Root --> D["桶D: 平台与模型机制<br/>(机制侧)"]

    A --> A1["平台内置系统提示词 + 工具 Schema + 内置 skills"]
    A --> A2["全局 / 工作区 / 仓库常驻 Rules"]
    A --> A3["用户 Skills 常驻 description 索引"]

    B --> B1["每场开局强制读 MEMORY.md"]
    B --> B2["进仓手读 AGENTS.md (核查重复注入)"]
    B --> B3["按需加载胖 SKILL.md 与复合 references 链"]

    C --> C1["单步大载荷 (整读大文件/长日志/无截断 rg·diff)"]
    C --> C2["同会话重复读同一文件"]
    C --> C3["单会话跨题不切窗 / 重活未卸载子 Agent"]

    D --> D1["模型长回复 / 思考 / 大 edit 参数永久滚入 ctx"]
    D --> D2["默认高阈值下几乎 0 compact (只增不降)"]
    D --> D3["插件热重载触发 KV Cache 失效 + 规则 24KB 截断"]
```

### 2.2 子 Agent 并发分工与执行记录
本次主 Agent 保持低水位仅负责编排、交叉核验与汇总，重度静态盘点与全量日志扫描全部派发给 3 路并行子 Agent（均严禁修改仓库/配置，遵守 `300K 软 / 400K 硬 / 500K 紧急` 预算）：

| Slot | 角色 | 类型 | 模型 | 会话 ID | 负责内容 | `ctx_end` | rotations | status |
|---|---|---|---|---|---|---:|---:|---|
| **S1** | Static Context Auditor | `research`（纯只读） | `Gemini Neon (High)` | `865ca7bb-506b-4ee1-a56c-e12adb3d0316` | 全局/工作区/16 仓 `AGENTS.md`、13 个用户 + 21 个内置 Skill 索引与正文、`MEMORY.md`、插件/hooks/MCP 静态精算与机制冲突排查 | 198.2k | 0 | `done` |
| **S2** | AGY Session Context Analyst | `self`（只读分析） | `Gemini Neon (High)` | `d6e7e848-d935-4abb-8538-f0088fb08e81` | 编写 [`assets/ctx-audit-s2.py`](../assets/ctx-audit-s2.py) 单次只读扫描 `~/.gemini/antigravity-cli/brain/*/transcript.jsonl`（全量排除本轮 4 场），完成 7 桶 `Δctx` 分摊、专项损耗与逐轮爬坡下钻 | 168.1k | 0 | `done` |
| **S3** | OpenCode Session Context Analyst | `self`（只读分析） | `Gemini Neon (High)` | `74738894-5be4-491f-9965-b90173f464c4` | 编写 [`assets/ctx-audit-s3.py`](../assets/ctx-audit-s3.py) 只读（`mode=ro`）扫描 `~/.local/share/opencode/opencode.db` 近 14 天 239 场会话，核实 token 公式并输出同口径 7 桶归因与 Top 5 下钻 | 137.9k | 0 | `done` |

### 2.3 主 Agent 交叉复核与口径校正
三路返回后，主 Agent 对 [`assets/ctx-audit-s2.json`](../assets/ctx-audit-s2.json) 与 [`assets/ctx-audit-s3.json`](../assets/ctx-audit-s3.json) 做了直接复核并修正两处口径误差：
1. **真实 Tokenizer 校准静态估算**：S1 按 `CJK×1 + 非CJK/3.5` 估算用户自定义常驻占 21.8k 的 ~47.2%（10.3k）；结合 S2 捕获的 4 场 `agy` 冷启动阶梯对照会话实测，真实 Gemini tokenizer 下自定义常驻净增为 **+8,498 tok（39.0%）**，裸 `agy` 底座真实为 **13,285 tok（61.0%）**，其中工作区规则（实测 +2,882 vs 估算 2,971）与仓级规则（实测 +1,286 vs 估算 1,371）误差仅 3%–6%。
2. **修正旧路径 `skills/memory/*` 归桶**：S2 原始脚本因 `/memory/` 子串优先匹配规则，将 `56ad2883` 读取的旧 `skills/memory/SKILL.md`、`tracking-retro.md` 等（合计 **11,820t / 2.66%**）归入 `rules_memory`；最终报告已按修正口径移回 `skills_refs`（修正后 `skills_refs = 25.28%`、`rules_memory = 7.52%`）。
3. **OpenCode Token 公式验证**：S3 实测核验全部 18,005 条有效 assistant 消息，确认严格公式为 `ctx = input + cache.read + cache.write`（`gpt-6-luna` 首步 `cache.write=23,067` 而 `input=3`，其余 10 个模型 `cache.write` 恒为 0）。

---

## 三、核心结论

### 3.1 总定性：不是单一原因，而是三层叠加

> **定量归因拆分**：**平台与工具载荷机制（~55–65%，最大主因） × 使用方式放大（~20–25%） × 规则/技能体积偏胖与双端冲突（~15–20%）**。

**最关键的反直觉发现**：
1. **并不是切到 `agy` 才开始涨得快**：OpenCode 近 14 天 146 场主会话峰值中位数其实已高达 **303.4k**（**74.0% 超过 200k，50.7% 超过 300k**，最高 720.6k），只是 OpenCode 侧 1000K 大窗 + **98.28%** 缓存命中 + 几乎 0 压缩（239 场仅 1 次）长期掩盖了痛感。
2. **切到 `agy` 后体感立刻放大的原因**：同等自定义规则下，`agy` 起跑线（**21.8k**）比 12-14 瘦身后的 OpenCode（**14.5k**）天然高出 **+7.2k（+50%）**，叠加 `agy` 两场多轮工作会话单步载荷偏大（最高单步 **+33.6k**）和模型长输出几乎 1:1 滚入 `ctx`，6–7 轮即全部冲破 200k（207.2k / 272.1k）。

### 3.2 排除的 3 个误区（实证排雷）
- **沙箱报错不是主因**：`agy` 样本中沙箱报错仅占总净增 **0.36%**（1,594t，全部命令失败仅 0.92%）；OpenCode 仅 **0.27%**。
- **KV Cache 失效不是主因**：OpenCode 缓存命中率 **98.28%**，`agy` 为 **94.39%**（实测空闲 40 分钟仍命中 98.2%）；仅在 `56ad2883` S172 热重载插件改系统提示词时出现 1 次 251k 缓存清零。
- **Hooks（`memory-guard` / `safety-redline`）不消耗 ctx**：正常路径零注入；但 `memory-guard` 匹配全部 `run_command`（含只读命令），每轮在 `/mnt/d` 9p 上同步遍历 3 个记忆根，带来的是**响应延迟**而非 token 膨胀。

---

## 四、关键量化证据

### 4.1 冷启动起跑线实测拆账（真实 Gemini Tokenizer 阶梯对照）

| 阶段 / 组成层 | 实测会话 / 来源 | 真实 `input_tokens` | 较上一层净增 | 占 21.8k 比例 | 证据等级 |
|---|---|---:|---:|---:|---|
| **裸 `agy` 平台底座** | `56ad2883`（装插件前：系统提示词 + 工具 Schema + 17 个内置 skill 索引约 2.1k + 已移除的 ~/.agents/skills/find-skills 约 0.1k） | **13,285** | 基线 | **61.0%** | 【已验证】 |
| **+ 全局 `AGENTS.md` + 12 自定义 skill 索引** | `b90fc1e3` / `4e43370b`（17,750B 规则 + `skills.json` + 插件 skills） | **18,901**（~18,934） | **+5,616** | **+25.8%** | 【已验证】 |
| **+ 工作区 `workspaces/AGENTS.md`** | `c4eb5dfa` / 当前主会话（10,150B `GEMINI.md`） | **21,783**（~21,775） | **+2,882** | **+13.2%** | 【已验证】 |
| **↳ 工作区根自定义常驻小计** | **全局规则 + 工作区规则 + 12 自定义 skill 索引** | **21,783** | **+8,498** | **39.0%** | 【已验证】 |
| **+ 进仓叠加 `<repo>/AGENTS.md`（示例）** | `ce414706`（在 `rbEdgeServer/` 启动，4,609B） | **23,069** | **+1,286** | 较裸底座 **+74%** | 【已验证】 |
| **+ 进 `Deployment/` 叠加（高危）** | `Deployment/AGENTS.md`（25,381B，超 24KB 硬上限被截断 18 行） | **~29.0k（截断后）** | **~+7.0k** | 逼近 `20k` 规则总预算 | 【已验证+推算】 |

> **OpenCode 对照**：12-14 规则瘦身前主会话冷启动中位数 **19.8k**（`deepseek-v4.1-flash:1017`），12-14 瘦身后降至 **14.5k**（`deepseek-v4.1-flash:1214`）；全 14 天中位数 **19.1k**。

### 4.2 `agy` vs OpenCode 核心水位指标横评

> 样本边界：`agy` 启用仅 1 天，排除本轮 4 场审计会话后有效样本 **6 场**（2 场多轮工作会话 + 4 场单步探针，0 子 Agent）；OpenCode 近 14 天有效主会话 **146 场**（+ 92 场子 Agent，合计 239 场）。

| 指标 | OpenCode 主会话 (`N=146`) | OpenCode 子 Agent (`N=92`) | `agy` 多轮主会话 (`N=2`) | 说明 |
|---|---:|---:|---:|---|
| 冷启动 `ctx_first`（中位数） | **19.1k**（12-14 后 **14.5k**） | 20.9k | **21.8k**（装插件后） | `agy` 起跑线高 ~+7.2k |
| 峰值水位 `ctx_peak`（中位数 / 最大） | **303.4k** / 720.6k | 118.3k / 868.1k | **239.6k** / 272.1k | 两端均极快破 200k |
| `≥ 200k` / `≥ 300k` 会话占比 | **74.0%** / **50.7%** | 17.4% / 7.6% | **100%** (2/2) / 0% | 高水位已成常态 |
| 轮均净增（语料 / 会话中位） | **18.6k** / **19.6k** | 54.2k / 63.7k | **30.9k ~ 37.0k** | `agy` 2 场单轮更重 |
| 步均净增（语料 / 会话中位） | **3.09k** / **3.31k** | 3.33k / 3.40k | **3.37k ~ 5.39k** | 两端单步增幅均偏高 |
| Compact 触发次数 | **1 次**（0.4% 会话） | 0 次 | **0 次** | 几乎无中段自动压缩 |
| 单步暴涨 `≥5k` / `≥10k` 占比 | 17.7%（吃 **53.8%** 净增）/ 5.1% | — | **23.8%** / **11.9%** | 少数重步主导总水位 |
| 缓存命中率（全步加权） | **98.28%** | 96.82% | **94.39%** | 缓存机制健康 |
| 同会话同文件重复读占比 | **33.40%**（吃 3.97% 净增） | — | **2.06%**（纯重叠）/ 6.02%（分页） | OpenCode 重复读严重 |

### 4.3 7 桶 `Δctx` 净增量归因对照（主会话）

| 归因桶 | OpenCode 主会话 (`Σ=44.2M`) | `agy` 全量修正口径 (`Σ=444k`) | `agy` 业务开发 (`ddbf757d`) | `agy` 规则迁移 (`56ad2883`) |
|---|---:|---:|---:|---:|
| `model_user_overhead`（输出/思考/用户输入/edit·write 参数） | **53.20%** | **31.06%** | 24.89% | **35.48%** |
| `shell_ok`（正常命令输出，`rg`/`cat`/`git diff` 等） | **21.41%** | 5.41% | 6.57% | 4.58% |
| `code_docs`（读业务代码/网点台账/普通文档） | **13.45%** | **17.73%** | **36.83%** | 4.04% |
| `skills_refs`（加载 `SKILL.md` 及 `references`） | 4.75% | **25.28%** | 11.48% | **35.18%** |
| `session_or_search`（读会话日志/搜索大输出） | 4.92% | **12.07%** | **17.18%** | 8.41% |
| `rules_memory`（运行中读 `AGENTS`/`MEMORY`/`tracking`） | 1.99%\* | 7.52% | 1.89% | 11.56% |
| `shell_err_sandbox`（命令报错与沙箱拦截） | 0.27% | 0.92%（沙箱仅 0.36%） | 1.16% | 0.75% |

> \*OpenCode 部分读 `tracking/*.md` / `MEMORY.md` 走 `shell`（`cat`/`sed`），计入外溢后规则与记忆实际驱动约 ~10%。

### 4.4 静态规则、Skill 索引与复合技能链体积清单（S1 精算）
1. **常驻规则回涨**：
   - `~/.config/opencode/AGENTS.md`：206 行 / 17,750 B / 估算 **5,226 tok**（较 12-16 的 4,550 tok 回涨 **+676 tok**；「决策与推进 + 信息不足决策基线」单一板块占 52 行 / ~29%）。
   - `~/.config/opencode/workspaces/AGENTS.md`：111 行 / 10,150 B / 估算 **2,971 tok**（较 12-16 回涨 **+181 tok**）。
2. **Skill 常驻索引超标 2.3–2.6 倍**：
   - `rules-audit` 经验估值按 60 tok/个计，但实测 13 个用户/插件 skill 索引均值已达 **137.4 tok（含路径行 155.7 tok）**，前 5 名吃掉 58.3% 索引空间：
     - `run-local`（274.7 tok，堆砌 30+ 触发词）
     - `rules-audit`（264.1 tok，长功能+20 触发词）
     - `archify`（188.9 tok，外部长英文描述）
     - `tracking-memory`（166.6 tok）
     - `opengauss-ops`（145.9 tok）
   - 已移除的 ~/.agents/skills/find-skills（105.1 tok，原不在配置仓管辖内但被 `agy` 自动加载）。
3. **典型复合技能链一次入场费**：
   - 双审 `code-review` 链（`code-review` 4.4k + `change-types.md` 4.2k + `engineering-practices` 2.4k + `subagent-orchestration` 1.4k + `tdd` 4.1k）：**~16.5k**
   - 写/更新 `tracking` 链（`tracking-memory` 8.3k + `tracking-retro.md` 3.5k + `index-sync.md` 1.7k + `session` 0.9k）：**~14.4k**
   - `Deployment` 现场记录单文件：`Deployment/.opencode/skills/site-records/SKILL.md`（469L / 47,872B）：单篇即 **14.0k**
   - 本地起服务 `run-local` 链（`run-local` 5.4k + `run-local-<repo>.md` ~4.5k + `connection-info.md` ~3.8k）：**~13.7k**
   - 常规改代码 + 测试（`engineering-practices` 2.4k + `tdd` 4.1k）：**~6.5k**

### 4.5 典型高水位会话实证摘录
- **`agy` `56ad2883`（7 轮 48 步，13.3k → 272.1k）**：Turn 0 主会话并发读 43 个文件（含 13 份完整 `SKILL.md`）+ 8 次 web search，**1 轮直冲 142.6k（+129.3k）**；Turn 1 S69 仅因上步 27KB 长方案回复（`output_tokens=19,481`）一步净增 **+19,674**；Turn 3 S124 同范围重读 6 份已读配置（+8.6k）；Turn 4 S172 插件热重载清零 251k 缓存并重注入 ~8.8k。
- **`agy` `ddbf757d`（6 轮 55 步，21.7k → 207.2k）**：前 3 轮概念问答已滚到 **50k**，未切会话直接进入 Go+JS 改造；Turn 3 S74 未设 `EndLine` 整读 45KB 自身 `transcript.jsonl`（单文件 **+15.2k**，该步 **+33.6k**），随后分页整读 `store.go`（21.0k）与 `app.js`（17.8k）；Turn 4 S105 两次大块 `edit_file` 单步 **+12.6k**。
- **OpenCode `Deployment` 现场会话**：主会话 Top 15 最大单步暴涨中 **14 条**发生在 `Deployment` T0/S1~S3，单步并发吞入 38KB 总台账（`NACOS_243_MYSQL_UPGRADE_SITES.md`）+ 47.9KB `Deployment/.opencode/skills/site-records/SKILL.md` + 30–42KB 单网点文档，**第 1 步即从 ~22k 炸至 60k–88k（+34k ~ +59k）**。
- **OpenCode 长会话 Top 5**：`ses_d823b2864f`（720.6k，19 轮 185 步）、`ses_d837c8d07f`（679.2k，41 轮 174 步）、`ses_da6a224fdf`（665.4k，18 轮 243 步）、`ses_d7951d62ef`（637.7k，无截断 `rg` 单步 +33.8k / +32.2k）、`ses_d7c9c5a73f`（4 轮 98 步冲至 429.6k，轮均 +101.3k）。

---

## 五、六大核心病灶清单

| 编号 | 归属 | 严重度 | 病灶描述与定位 |
|---|---|---|---|
| **P1** | 平台机制 | **高** | **模型长输出/隐藏推理 + 大块 `edit`/`write` 入参 1:1 永久滚入 `ctx`，且 200k–500k 区间 0 压缩**（OpenCode 占 53.2%、`agy` 占 31.1% 且 `output_tokens` 达总净增的 37.1%）。 |
| **P2** | 工具载荷 × 规则 | **高** | **无裁剪大载荷单步核爆**：OpenCode `Deployment` T0/S1 单步 +35k~59k、`rg`/`cat`/`git diff` 单步 +20k~34k；`agy` 无 `EndLine` 整读 45KB 日志（+15.2k）与批量通读大文件。 |
| **P3** | 使用方式 | **高** | **单会话跨主题串联不切窗 + 重度调研留在主会话**（反例对照：本次审计把 3 路扫读下放子 Agent，三路各消化 138k–198k，主会话保持低水位）。 |
| **P4** | 规则 Bug（实锤） | **高** | **`Deployment/AGENTS.md`（25,381B）超过 `agy` 24,000B 单文件上限，L173–L190（18 行）被静默截断**；叠加全局+工作区达 15.6k tok 逼近 `20,000 tok` 总预算降级线；`adapters/agy/install.sh` 未校验仓级规则大小。 |
| **P5** | 规则设计 × 双端冲突 | **中** | ① `workspaces/AGENTS.md:20` 要求每场无条件开局先读 `MEMORY.md`；② `AGENTS.md:20` & `workspaces/AGENTS.md:11` 要求进仓手读 `<repo>/AGENTS.md`，在 `agy` 仓内启动时与自动加载存在双份注入风险；③ Top 5 Skill `description` 过长 + 胖 Skill 正文链（6.5k–16.5k）；④ `Deployment`/`Practice` `MEMORY.md` 与 `code-review`/`tracking-retro` 残留 OpenCode 旧路径/命令；⑤ `agy` 看不到各仓 `.opencode/skills/`。 |
| **P6** | 记忆与重复读 | **中** | OpenCode 主会话 **33.4%** `read` 为同会话重复读（1.75M tok，以 `Deployment/SITE_RECORDS` 台账为最）；工作区及 `Practice` 多篇活跃 `tracking/*.md` 达 300–1,018 行（如 `Practice/.opencode/tracking/Q-A-2026-06.md` 12.7k tok）。 |

---

## 六、分级优化建议（待审核）

> 以下 11 项按 **“压低单会话 ctx 水位收益 × 实施安全度”** 分档，供审核后点名实施；未勾选前不改动任何文件。

### P0｜高 ROI 必改项（预计单会话峰值可降 30%–50%）

- [ ] **O1｜建立“轻主会话 + 切窗/子 Agent 分流”操作纪律**（使用方式 × 规则）
  - **做法**：① 概念问答/调研与代码实施分会话（避免背着 50k 问答包袱开始开发）；② 跨多文件调研、批量读 `SKILL`/大源码、日志扫描一律下放 `research` / `self` 子 Agent，主会话只消费结构化结论与行号指针；③ 跨越任务阶段或水位达到 120k–150k 时主动执行 `/compact`，不等到 500k。
  - **预期收益**：单会话水位直降 40%–60%。 **风险**：零。

- [x] **O2｜修复 `Deployment/AGENTS.md` 截断 Bug + 拆分 `site-records` 与台账查询方式**（规则 Bug + 工具载荷）
  - **涉及文件**：`Deployment/AGENTS.md`、`~/.config/opencode/adapters/agy/install.sh`、`Deployment/.opencode/skills/site-records/SKILL.md`
  - **做法**：① 将 `Deployment/AGENTS.md` 从 25.4KB 瘦身至 `<20KB`（消除 L173–L190 静默截断，并为 20k 总规则预算留安全余量）；② 扩展 `install.sh` 的 24KB 校验覆盖核心仓 `AGENTS.md`；③ 将 47.9KB（14k tok）的 `site-records/SKILL.md` 拆为核心短流程（~3–4k）+ 按需 `references/`；④ 明确查询 38KB 总台账改用 `rg`/按网点名切片，禁止整表全量 `read_file`。
  - **预期收益**：修复已实锤的截断故障，消除 `Deployment` T0/S1 **+35k~59k 开场核爆**。 **风险**：低。
  - **实施复核备注（2026-12-19，主 Agent 逐行红线审核+脚本复验）**：`Deployment/AGENTS.md` 25,381B → **19,145B**（<20KB）；`Deployment/.opencode/skills/site-records/SKILL.md` 47,872B → 核心 **14,929B**（`description` 71.7t）+ 3 份 `references/` 合计 **39,393B**（-8.5KB 无膨胀），修复 L139 死链并新增总台账切片约束；`install.sh` 9 仓 `AGENTS.md` 全通过（0 warnings）；`link_scan.py` 74 文件 **0 dead**；`Deployment` `memory-lint` 0 错。

- [x] **O3｜在全局 `AGENTS.md`「工具选型」增加 3 条防爆载荷硬约束**（工具载荷 × 重复读）
  - **涉及文件**：`~/.config/opencode/AGENTS.md`（§4 工具选型）
  - **做法**：① 禁止不带 `EndLine` 读取日志/JSONL/大文件（>300 行先 `git grep` 定位，只读目标行段）；② `rg` / `git diff` / `cat` 输出强制带 `--stat` / `head -n` 裁剪，单步输出软上限从 30KB 收紧至 8–10KB（超限写 `/tmp/opencode/` 后分页看）；③ 明确“同会话已读且未改动的源文件，禁止整文件重读”。
  - **预期收益**：砍掉一半以上 `≥10k` 单步暴涨，大幅压低 33.4% 同会话重复读。 **风险**：极低。
  - **实施复核备注（2026-12-19）**：`~/.config/opencode/AGENTS.md` 已落地 3 条硬约束，总字节 `13,497B`（< 13.5KB / 24KB 上限）。

### P1｜高性价比规则瘦身与双端冲突清理（冷启动再降 2k–3.5k + 按需加载砍半）

- [x] **O4｜取消无条件开局必读 `MEMORY.md` + 消除 `agy` 进仓双份规则注入**
  - **涉及文件**：`~/.config/opencode/AGENTS.md`（L20）、`~/.config/opencode/workspaces/AGENTS.md`（L11, L20）
  - **做法**：① 开局读 `MEMORY.md` 改为按需触发（涉及跨仓/历史排障/记忆读写时先读，纯概念问答或单点编码可跳过）；② 进仓读 `<repo>/AGENTS.md` 改为“先确认 `<user_rules>` 是否已由当前端自动加载，未加载时再显式 `read_file`”。
  - **预期收益**：每场省开局 1–2 步与 **+1k ~ 7.4k** 重复加载。 **风险**：极低。

- [x] **O5｜压缩 Top 5 超长 Skill `description` + 拆分胖 Skill 主体**
  - **涉及文件**：`skills/{run-local,rules-audit,tracking-memory,opengauss-ops}/SKILL.md`、`skills/tdd/SKILL.md`（已移除 ~/.agents/skills/find-skills）
  - **做法**：① 将 Top 5 skill 的 frontmatter `description` 精简至每条 ≤80 tok（去掉 20–30 个近义触发词堆砌）；② 拆薄高频胖 Skill 主体，将低频模板/组件详情/多语言细则下沉 `references/`（目标：`tracking-memory` 8.3k→~3k、`run-local` 5.4k→~1.5k 路由表、`tdd` 4.1k→~2k）。
  - **预期收益**：常驻索引降 **~700–1,000 tok**；高频任务技能链入场费从 **6.5k–16.5k 降至 2k–5k**。 **风险**：低。

- [x] **O6｜压缩全局 `AGENTS.md` 冗余表述**
  - **涉及文件**：`~/.config/opencode/AGENTS.md`
  - **做法**：重点精简占全局规则 ~29%（52 行）的「决策与推进 + 信息不足时的决策基线」同类重复句式，将全局 `AGENTS.md` 从 17.7KB 压至 11–13KB，保留全部不可协商硬规则。
  - **预期收益**：冷启动再降 **~1.5k–2k**，为仓级规则腾出 `20k` 预算余量。 **风险**：中（需逐条核对防丢失硬约束）。
  - **实施复核备注（O4/O5/O6，2026-12-19 主 Agent 复验）**：全局 `AGENTS.md` 17,751B（5,227t）→ **13,202B（3,862t，-1,365t）**；4 个自维护 skill 的 `description` 均压至 ≤80t（`rules-audit` 65.4t、`run-local` 60.0t、`tracking-memory` 58.0t、`opengauss-ops` 57.7t，合计省 594t；跳过第三方上游 `archify`；已移除 ~/.agents/skills/find-skills）；3 组拆分已完成单源去重（`tracking-memory` 8,897t → 主体 2,481t + ref 4,543t = 7,024t；`run-local` 5,558t → 主体 1,581t + ref 2,357t = 3,938t；`tdd` 4,240t → 主体 2,448t + ref 1,907t = 4,355t）；12 个目标文件 `link_scan.py` **0 dead**。

- [x] **O7｜清理双端适配残留 + 优化 `memory-guard` 9p 延迟**
  - **涉及文件**：`Deployment/.opencode/MEMORY.md`、`Practice/.opencode/MEMORY.md`、`skills/code-review/SKILL.md`、`skills/tracking-memory/references/tracking-retro.md`、`adapters/agy/plugin/hooks/memory_guard.py`（及 `hooks.json`）
  - **做法**：① 将两处已移除的旧路径 skills/memory/SKILL.md 引用修正为 `skills/tracking-memory/SKILL.md`；② 给 `code-review`/`tracking-retro` 补齐 `agy` 等价入口，消除跨端报错重试；③ 让 `memory-guard` 跳过纯只读 `run_command`（或仅在写入工具触发），消除每轮 `/mnt/d` 9p `os.walk` 延迟。
  - **预期收益**：消除迁移报错步 + 显著改善 `agy` 每轮命令体感延迟。 **风险**：极低。
  - **实施复核备注（2026-12-19）**：5 处目标文件 + `test_hooks.py` 已落地；`test_hooks.py` 10/10 OK、三仓 `memory-lint` 全 0 错、`link_scan.py` 目标文件 0 死链。

### P2｜长期卫生治理与可选沉淀

- [ ] **O8｜拆分/归档超长活跃 `tracking/*.md`**
  - **涉及范围**：工作区 `rulego-send-ruleserver-慢链取证.md`（944L）、`日志与链路治理.md`（586L）、`rbiotserver.md`（560L）等及 `Practice/.opencode/tracking/Q-A-2026-06.md`（1,018L / 12.7k tok）。
  - **预期收益**：避免单次读记忆文档吃掉 5k–13k。

- [ ] **O9｜按任务复杂度匹配模型思考档位**
  - **做法**：日常问答、静态检索优先切 `Medium`/`High` 或派 `flash` 子 Agent，复杂架构/疑难排障再开 `XHigh`（避免隐藏思考与超长输出 1:1 滚入下轮 `ctx`）。

- [x] **O10｜沉淀双源 `ctx` 审计脚本进 `rules-audit`（可选）**
  - **做法**：将本次 [`assets/ctx-audit-s2.py`](../assets/ctx-audit-s2.py) 与 [`assets/ctx-audit-s3.py`](../assets/ctx-audit-s3.py) 合并为支持 `agy + OpenCode` 的统一只读 `ctx` 审计脚本，纳入 `skills/rules-audit/scripts/`，便于落地 O2–O7 一周后做同口径 before/after 复测。
  - **实施复核备注（2026-12-19，按 P2 单源收敛）**：已与 O11 合并沉淀进 `skills/rules-audit/scripts/session_audit.py`（`--source both|opencode|agy` + `--mode full|efficiency|ctx`，底层共享 `_agy_reader.py`），不再保留重叠独立脚本；实测 2026-12-18~19 双源 31 场会话通过（7 桶、Δctx 暴涨 Top-N、compact、缓存命中均对齐校准口径）。

### 审计体系自身升级（建议与 O10 合并推进，防问题复发）

- [x] **O11｜升级 `rules-audit` Skill（补齐 `agy` 双源 + ctx / Δctx 维度 + 平台硬上限检查 + 自身瘦身）**
  - **涉及文件**：`skills/rules-audit/SKILL.md`、`skills/rules-audit/references/skill-audit.md`、`skills/rules-audit/references/audit/README.md`、`skills/rules-audit/scripts/{session_audit.py,skill_scan.py,link_scan.py}`
  - **缺口与改法**：
    1. **【P0】阶段 3 脚本补齐 `agy` 数据源与 skill 识别**：`session_audit.py`（L8–24）与 `skill_scan.py`（L4, L92–97）目前写死只读 `opencode.db` 且仅识别 OpenCode `skill` 工具调用（`SKILL.md:30,130` 与 `skill-audit.md:45` 仍写 `$OPENCODE_SESSION_ID`）；升级为同时支持 `~/.gemini/antigravity-cli/brain/*/transcript.jsonl`，并兼容通过 `read_file(".../SKILL.md")` 识别 `agy` 侧 skill 加载。
    2. **【P0】阶段 3 补齐上下文水位（`ctx`）与单步暴涨（`Δctx`）指标**：`skills/rules-audit/references/audit/README.md`（L65–103）目前只审步数与摩擦，漏掉“短轮、0 错、非重复但单步暴涨 +35k~59k”的核爆场景；将 `ctx_first`、`ctx_peak`、`Δctx ≥ 5k/10k` 暴涨榜、7 桶 `Δctx` 归因、compact 次数并入阶段 3 效率口径（与 O10 协同）。
    3. **【P0】阶段 1/2 补齐 `agy` 平台硬约束与适配层扫描**：阶段 1 增加单规则文件 `< 24,000B` 硬检与三层叠加逼近 `20,000 tok` 预算告警；`link_scan.py`（L98–115）与阶段 1/2 范围纳入 `adapters/agy/plugin/` 与 `~/.agents/skills/`（防再漏检 `Deployment/AGENTS.md` 截断或托管外 skill 注入）。
    4. **【P1】修正 Skill 索引估算口径并增设体积红线**：将 `SKILL.md:45,86` 与 `skill-audit.md:31` 沿用的“索引约 60 token/个”改为实测 frontmatter `description` token 并设红线（建议单条 `≤ 80 tok`）；对单篇 `SKILL.md`（含无全局源的项目独有 skill，如 `site-records` 14k tok）与复合技能加载链增加体积告警线（如单篇 `> 4k tok`、复合链 `> 8k tok`）。
    5. **【P1】`rules-audit` 自身瘦身**：将其 frontmatter `description` 从 264.1 tok 压至 `≤ 80 tok`（呼应 O5），并把 `SKILL.md` 与 `skill-audit.md` / `skills/rules-audit/references/audit/README.md` 重复的命令参数和深读细则单源下沉到 `references/`，压低自身启动加载成本（当前主流程+参考链 >15k）。
  - **保留不变**：阶段 0–4 分段停点闸门、机械全量 + 低频全读/异常深读机制、规则单源检查与 CHANGELOG 追踪基线。
  - **预期收益**：彻底消除 12-16 审计中暴露的 5 处盲区，让后续规则维护可自动拦住截断、膨胀与双端失配。 **风险**：低。
  - **实施复核备注（2026-12-19）**：`rules-audit/SKILL.md` 精简至 147L（原 219L，description 65.4t ≤ 80t），开篇固化 P1–P5 顶层原则、冲突仲裁顺序、新规则准入流与 P4 分级防失真护栏；`link_scan.py` 扩展覆盖 `adapters/agy/plugin/`、`~/.agents/skills/` 与 `references/**/*.md` 并新增 `--budget` 静态体积红线；`skill_scan.py` 与 `session_audit.py` 均完成双源升级并经真实样本实测通过。

---

## 七、审核与下一步

审阅本文档后，直接回复决定实施的编号（例如：`先实施 O2 + O3 + O4 + O7` 或逐项讨论），我将按你选定的范围先出精确改动清单与「将执行 / 不执行 / 可选」确认项，批准后再逐一落地。
