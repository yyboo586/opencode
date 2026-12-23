# 开发工作流与 AI 协作规范

本文档归纳项目中与 AI 协作开发相关的概念和工作流，包括 AGENTS.md、OpenSpec、SDD、TDD 的定位与关系。

> OpenSpec 的详细使用手册见 [00-03-openspec-usage.md](00-03-openspec-usage.md)（安装 / 工作流 / artifact 写作 / config 编写）。

---

## 1. AGENTS.md — 持久化约定

### 1.1 是什么

AGENTS.md 是项目根目录下的规则文件，**每次对话自动加载到系统上下文**，是长期有效的约定。

| 属性 | 说明 |
|------|------|
| 生效方式 | 会话启动时自动加载（`alwaysApply: true`） |
| 类比 | 宪法——不因单个任务变更 |
| 存放位置 | 项目根目录 `AGENTS.md`（全大写） |
| 内容 | 用户画像、编码规范、触发规则、流程定义 |

### 1.2 不生效排查

如果创建了 AGENTS.md 但当前对话中规则未生效，原因通常是：

- **AGENTS.md 在本会话期间才创建**，opencode 只在**会话启动时**加载一次
- 文件处于 untracked（未提交 git）状态不影响，但需重启会话
- **解决方案**：退出当前会话重新打开，新会话自动加载

确认路径和文件名：`项目根目录/AGENTS.md`（全大写），并在 `opencode.json` 的 `instructions` 字段中声明

### 1.3 触发机制

AGENTS.md 中声明的规则有三种触发方式：

| 机制 | 示例 | 说明 |
|------|------|------|
| **斜杠命令** | `/grill-me`、`/opsx:apply` | 精确命令，不走 NLP（包括 Skill 和 Commands） |
| **语义规则** | "Q-A 维护"、"走 OpenSpec" | 提及相关语义时触发读取对应 docs 文件 |
| **alwaysApply** | 用户画像、反馈机制 | 每轮对话自动生效，无需触发 |

**补充说明：**

| 类型 | 目录结构 | 触发格式 |
|------|----------|----------|
| Skill | `.opencode/skills/*/SKILL.md` | `/name` |
| Command | `.opencode/command/*.md` | `/prefix:name` 或 `/name` |

两者都是"精确命令不走 NLP"，只是目录位置不同。

### 1.4 Skill 工作原理

Skill 是一种"使用说明书"，告诉 AI 如何正确使用某个工具或执行某个流程。

#### 文件结构

```
.opencode/skills/
└── {skill-name}/
    └── SKILL.md          # 必须是大写的 SKILL.md
```

#### frontmatter 字段

| 字段 | 必填 | 说明 |
|------|------|------|
| `name` | ✅ | Skill 名称，用于 `/name` 触发 |
| `description` | ✅ | 一行描述，出现在 Skill 列表中 |

示例：
```markdown
---
name: tdd
description: TDD workflow — red-green-refactor cycle for Go code.
---

# tdd — TDD 工作流
...正文内容...
```

#### 触发与加载流程

```
用户输入 /tdd
        ↓
opencode 匹配 skills 目录中的 name
        ↓
读取 SKILL.md 内容 → 注入到系统提示词
        ↓
AI 按 SKILL.md 中的规则执行
```

#### Skill vs Commands vs AGENTS.md

| 类型 | 触发方式 | 加载时机 | 用途 |
|------|----------|----------|------|
| **AGENTS.md** | 自动 | 每次会话启动 | 全局约定、用户画像 |
| **Skill** | `/name` | 触发时 | 工具使用指南、流程规范 |
| **Command** | `/name` | 触发时 | 可复用的操作模板 |

#### Skill 内容通常包含

- 触发方式（哪些语义会触发）
- 核心规则（AI 必须遵守的约束）
- 操作流程（Step by step）
- 前置条件（依赖的配置或工具）

---

## 2. SDD — 规范驱动开发

### 2.1 核心理念

**"先写规范再写代码。"**

SDD（Specification-Driven Development）是一种广义方法论，要求在编码前先明确"做什么、怎么做"，把思考结果写成文档，再按文档实现。


## 3. TDD — 测试驱动开发

### 3.1 核心理念

**"先写测试再写实现。"**

TDD（Test-Driven Development）是一种具体实践，循环为：红（写失败测试）→ 绿（写实现通过）→ 重构。

### 3.2 在本项目的使用

| 场景 | 做法 |
|------|------|
| 写一个独立函数/方法 | "用 TDD，先写测试" |
| 修复 bug | 先写复现 bug 的测试，再修代码 |
| 重构 | 先写防护性测试，锁定行为，再改实现 |

---

## 4. 四者定位

AGENTS.md / OpenSpec / SDD / TDD 的定位类比、五层规范体系与协作流程见 [00-03-openspec-usage.md](00-03-openspec-usage.md) 第七章（含 Executor 包六轮变更的真实验证复盘）。

---

## 5. Go 惯用实践

Go 的惯用做法是"接口在使用方定义，不在提供方定义"。

mock 和 stub 是不同的东西：

- **stub（手写）**：只提供预设返回值，无法验证"有没有被调用"、"被调了几次"。
- **mock（gomock）**：EXPECT() 自动验证调用次数、参数匹配、调用顺序。编排测试的核心是验证"repo 被正确调用了"，这是 stub 做不到的。
