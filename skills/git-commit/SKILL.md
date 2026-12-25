---
name: git-commit
description: 只根据暂存区改动生成中文 Conventional Commits 提交信息，忽略未暂存修改；日常提交不带版本号、不改版本文件，禁止自动 push。触发：提交代码、写 commit、生成提交信息。
---

# git-commit — 中文 Conventional Commits 提交信息生成

## 安全规则（强制）

1. **禁止 `git push`**——本 skill 只做本地提交，不推送远程
2. **必须用户确认**——展示候选 message 后等待 `y/e/r/n`，不自动 commit
3. **禁止不可逆操作**——`git reset --hard` / `git clean -fd` / `git push --force` 等

## 触发条件

用户表达以下意图时激活：
- "提交代码" / "commit" / "写 commit" / "生成 commit 信息"
- "提交一下" / "帮我提交" / "看看改了什么，帮我提交"

## 工作流

### Step 1：检查环境

```bash
git rev-parse --is-inside-work-tree   # 确认在 Git 仓库内
```

非 0 退出码：终止，提示"当前目录不是 Git 仓库"。

### Step 2：检查暂存区

```bash
git diff --cached --quiet; echo $?    # 0 = 无暂存，非 0 = 有暂存
```

- 有暂存：继续 Step 3
- 无暂存：提示用户 `git add <files>` 或 `git add .`，等用户确认后再继续
- **暂存区与工作区不一致检查（强制）**：
  ```bash
  comm -12 <(git diff --name-only | sort) <(git diff --cached --name-only | sort)
  ```
  输出非空 → 说明同一文件暂存区与工作区内容不同（暂存的是旧版）；提交前必须列出这些文件并让用户选择：A=只提交当前暂存区（不读、不并入未暂存改动） / B=先列出拟 `git add` 的文件，经用户确认后再 add 提交。未点名不执行 `git add`。

### Step 3：读取变更（只看暂存区）

```bash
git diff --cached --stat              # 变更概览（人类可读）
git diff --cached                     # 仅小暂存区（≤500 行且 ≤12KB）整段读取
```

- **只看暂存区**：所有变更读取均基于 `git diff --cached`，绝不读取或考虑未暂存的变更（unstaged changes）。
- **大暂存区防爆预算**：先跑 `git diff --cached --stat`（必要时加 `--numstat`）；当总改动 >500 行或 >12KB 时，禁止一次性 dump 全量 `git diff --cached`，改为按目录/领域分段查看、排除 lock 文件与大批量表格，或导出至 `/tmp/opencode/` 后切片阅读。

### Step 3.5：版本（不在 commit 阶段处理）

- 日常 commit 不升版本、不改版本文件、subject 不带版本号（如 `（vX.Y.Z）`）。
- 版本由 `git-release` 在发布点确定：`release: v<version> 版本锚点（CHANGELOG + version 对齐）`。
- 只有版本锚点提交改版本号；普通 commit 发现版本行变更时，提示用户这属于 release 提交，不在普通 commit 里处理。

### Step 4：生成候选 message

#### Step 4.1：判断 commit 结构

一次 commit 能不能用一行说清？

- **能** → 单一改动：只写 subject，不写 body
- **不能**（多文件/多领域）→ 混合 commit：subject 概括目标 + body 列 facets

混合 commit 的 subject 写"改了什么 / 为什么要改"，不罗列具体文件或改动项——那是 body 的事。

#### Step 4.2：subject 格式

```
type(scope): 中文描述
```

- `type` 必选，scope 可选
- 中文描述不超过 50 字，简洁准确
- 不写版本号（口径见 Step 3.5）
- **单一改动**：描述 = 改动本身
- **混合 commit**：描述 = 概括目标（改了什么 / 为什么改），不罗列具体文件
- 多个 type 选最主要的

#### Step 4.3：body 格式（仅混合 commit 需要）

混合 commit 必须接 body，否则 subject 信息密度过低：

```
- type(scope): facet 描述
- type(scope): facet 描述
- ...
```

- 每个 facet 必须带 type 前缀；facet 描述同样不超过 50 字
- body 与 subject 之间空一行
- **不写重复 subject 的铺陈**——body 直奔 facets。仅当 facets 之间的关联不够自明时（如跨多个无关目录、历史包袱说明），才在 bullets 前加 1 句衔接背景
- **type 枚举、scope 推断、facet 判定与反例**：开始生成前必读 `references/message-format.md`

### Step 5：展示 + 确认

展示格式（具体示例见 `references/examples.md`）：

```
本次变更：
  <git diff --cached --stat 摘要>

候选 commit message:
  <subject>
  <body（仅混合 commit）>

确认？[y/e/r/n] (y=yes, e=edit, r=retry, n=abort):
```

- `y`：执行 `git commit -m "候选 message"`
- `e`：用户编辑后再次确认
- `r`：重新生成（基于调整提示）
- `n`：取消，不执行

### Step 6（可选）：amend 模式

若用户说"修改上次 commit" / "amend"：

1. 先展示上次 commit message
2. 生成新 message
3. 等用户确认 → `git commit --amend -m "新 message"`

## 注意事项

- diff 过大（> 1000 行）时，关注核心变更逻辑，忽略 lock 文件、生成代码
- 跨多个无关领域时建议拆 commit
- 用户在 commit 信息中要求"撤回"或"reset"——拒绝并提示手工操作
