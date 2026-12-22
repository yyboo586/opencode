# Google Skills 仓库：高质量 Agent Skill 写作范式

## 来源

- 仓库：https://github.com/google/skills（Google 官方，17.4k stars，Apache 2.0）
- 性质：Agent Skills for Google products and technologies——面向 Google 产品与技术（Google Cloud、Ads、Analytics 等）的 Agent Skill 集合
- 状态：活跃开发中（2026-08 时点 221 commits）
- 安装：`npx skills add google/skills`；或以 plugin 形式接入 Claude Code / Codex / Antigravity CLI

---

## 背景

Google 官方将"如何正确使用自家产品"的领域知识写成 Agent Skill 开放出来，供各 AI 助手（Claude Code、Codex 等）按需加载。仓库既是产品文档的 Agent 化转写，也是**大规模、多维护者的 skill 工程实践样本**——skill 写作质量直接决定 Agent 操作真实云资源的正确性与安全性，因此其结构设计具有很强的参考价值。

---

## 仓库结构

### 顶层布局

```
google/skills/
├── skills/                 # 全部 Agent Skill，按产品域分类
│   ├── cloud/              # Google Cloud（体量最大）
│   ├── ads/                # Google Ads / Mobile Ads SDK
│   ├── analytics/          # Google Analytics Admin/Data API
│   └── ...
├── plugins/                # 打包插件（Skill + MCP server），供各 agent harness 安装
└── .claude-plugin / .agents/plugins   # 各 agent 生态的 marketplace 入口
```

### 单个 Skill 目录

```
skills/cloud/cloud-run-basics/
├── SKILL.md                 # 必填：frontmatter + 正文指令
└── references/              # 按主题拆分的深度文档，按需加载
    ├── core-concepts.md     # 核心概念：资源模型、扩缩容行为
    ├── cli-usage.md         # 必备 gcloud 命令
    ├── client-library-usage.md
    ├── iam-security.md      # IAM、服务身份、网络控制
    ├── networking.md        # 成本优化、VPC、吞吐调优
    └── ...
```

---

## 写作范式要点

以下要点提炼自 `cloud-run-basics` 与 `gcloud` 两个代表性 SKILL.md。

### 一、frontmatter 是"触发开关"，写清 Use when / Don't use when

```yaml
---
name: cloud-run-basics
metadata:
  category: Serverless
description: >-
  Manages Cloud Run services, jobs, and worker pools. Use when you need to
  deploy applications responding to HTTP requests (services), run
  event-triggered or scheduled tasks (jobs)...
---
```

要点：

- description 明确 "Use when..."，告诉 Agent 何时该加载——与本地 [10-01-skill-concepts.md](10-01-skill-concepts.md) 的 description 编写原则一致（写"用户说什么时该加载"，而不是"这个 skill 做什么"）
- gcloud 版更进一步，补充 **"Don't use when..."**（如"写客户端库代码时别用"），主动排除误触发场景

### 二、把幻觉高发点写成强制规则（CAUTION 块）

gcloud skill 最典型：CLI 命令语法是 Agent 幻觉重灾区，因此开头用 `> [!CAUTION]` 立下不可协商的铁律：

- 执行/提出任何 gcloud 命令前，**必须**先 `gcloud help <leaf_command>` 验证语法（且不认父命令组的 help，必须到叶子命令级）
- 禁止用 web 搜索查语法，`gcloud help` 是唯一权威
- 禁止命令链、命令替换 `$(...)`、管道 `|`、重定向
- 所有执行命令必须带 `--quiet`（Agent 无 TTY，缺它会卡在交互确认上）
- 一律显式 `--project=`，不依赖配置默认值
- 危险操作（delete、IAM 修改、billing）进 denylist，禁止自主执行
- 附录"Quick Reference / Cheat Sheet"表格：任务 → 命令模板

> 核心思想：**识别 Agent 最容易犯错的点，写成不可协商的规则**，而不是泛泛的"注意安全"。

### 三、知识分层：SKILL.md 放决策骨架，细节进 references/

- SKILL.md 保持精简：概览 + 关键操作命令 + 失败排查，末尾用 "Reference Directory" 列出 references 文件及一句话说明
- 深度内容（IAM、网络、IaC、MCP 用法）按主题拆文件，按需加载，避免污染上下文
- 与渐进式披露（第二层 SKILL.md / 第三层 references）机制完全对齐

### 四、显式占位符命令模板 + 预答式说明

```bash
gcloud run deploy SERVICE_NAME --image IMAGE_URL --region us-central1 --quiet
```

每个占位符下面跟着 "Replace the following:"——直接回答 Agent 可能追问的问题（SERVICE_NAME 是什么、长度限制、省略会怎样、默认值多少）。把疑问预先消灭在文档里，减少 Agent 的探索性调用。

### 五、附带失败排查清单

cloud-run-basics 结尾的 "What to do if a deployment fails"：

1. IAM/Permission Error → 读 references/iam-security.md
2. Crash on Boot / Healthcheck failed → 立即用 `gcloud logging read` 拉日志找运行时错误
3. Native Dependency Error → 切 `--source .`（Buildpacks）方案

给 Agent 出错后明确的下一步路径，而不是让它重新盲目试错。

---

## 一句话核心

**高质量 Skill = 精确的触发语义 + 把幻觉高发点写成强制规则 + 决策骨架与深度知识分层。**
