# 09-AI协作 / docs

AI 协作方法论、工具配置、概念讲解的一站式目录。

## 00 - 工具准备

- **00-01-Claude-Usage.md** — Claude CLI 安装、代理配置、模型选择与日常命令
- **00-02-OpenCode-Usage.md** — OpenCode 配置文件 opencode.json 的 provider/models 配置示例
- **00-03-openspec-usage.md** — OpenSpec 使用手册（唯一真相源）：CLI 安装与工作流、artifact 写作规范、config.yaml 机制与编写指南、与 AGENTS.md·SDD·TDD 定位（聚合自原 openspec.md / config-authoring-guide / 20-02 §4-6，2026-08-17）
- **00-04-OpenCode-permission-config.md** — 全局权限配置未生效的排查记录：v1 兼容 bash 写法、项目 ask 保留决策（2026-09-28）
- **00-05-OpenCode-v1-v2切换记录.md** — opencode v1.18.32 → v2 的选型、迁移、回滚与观察期记录（2026-09-23 起）

## 10 - 概念讲解

- **10-01-skill-concepts.md** — AI 协作 Skill 的定义、类型（工具调用 / 信息处理 / 规划决策）与工作原理 + 高质量写作范式（§5.5，本地示例为主）
- **10-02-mcp-server-lifecycle.md** — MCP Server 的生命周期与工具发现机制

## 20 - 方法论

- **20-02-ai-development-workflow.md** — AGENTS.md / OpenSpec / SDD / TDD 概览（OpenSpec 详细手册见 00-03）
- **20-03-ai-learning-method.md** — AI 协助学习方法：三条核心纪律（先测后学 / 可验证答案 / 挣扎留在材料里）+ 双模式流程（排查驱动日常 / 系统学习 Probe-Plan-Teach 裁剪版）+ 三来源对照。**2026-08-20 试点定稿**：Probe 6/6 D 实锤抓盲区（AI 代写文档≠掌握）+ 3 条试点修正；固化决策=暂缓不建 skill（理由见文档 §7）。**2026-11-05 变更**：新增 §0 执行约束（文档≠掌握 / 严格老师），并建全局 skill `ai-learning-method` 承担触发（方法正文仍以本文档为准）
- **ai-learning-method-pilots.md** — AI 学习方法三次试点记录（WAL / gRPC 流式断开感知 / 堆数据结构），方法定稿见 20-03
- **llm-learning-path.md** — 大模型应用开发学习路径与阶段笔记（配合 examples/llm-from-scratch 与 llm-toolcall）

## 99 - 文章笔记

- **99-01-Thoughtworks-验证才是新瓶颈.md** — Thoughtworks 2026 Engelberg 峰会纪要：Harness Engineering / 验证瓶颈 / 学徒制断代 / 治理 / Token 主权
- **99-02-google-skills-高质量Skill写作范式.md** — Google 官方 skills 仓库结构拆解：frontmatter 触发语义 / 防幻觉强制规则 / 知识分层 / 命令模板
- **99-03-skill治理与迭代-外部资源.md** — Skill/知识库治理与迭代外部资源整理：Hermes Curator 自动维护 / Google CI/CD 治理 / 趋势综述 / 与现状差距分析
- **99-04-eero-alvar-如何用AI学习.md** — Eero Alvar《How I Use AI to Learn Things》笔记：一对一教学（来源vs接口 / 工程化信任）/ 优化教学 / 心理资源优化分配 / Probe-Plan-Teach 流程 / 用系统学微分形式的 live demo

## examples

- [llm-toolcall/README.md](../examples/llm-toolcall/README.md) — LLM 工具调用客户端练习（手写客户端替代 jq 拼装）
- [llm-from-scratch/README.md](../examples/llm-from-scratch/README.md) — 从零重写 LLM 客户端四关