---
name: code-review
description: 代码审核流程与清单：范围界定、双审模式、reviewer-a/b 启动、差异裁决、证据分级、报告格式、修复交接。触发：代码审核 / 审核暂存区 / 审查 diff / 双审 / review / 看看这次改动。
---

# code-review — 双审流程

> 工程实践原则见 `engineering-practices` skill；本 skill 是流程、模板、清单、审核不变量的唯一真相源。
> 审核者人设与模型在 `~/.config/opencode/agents/reviewer-a.md` / `reviewer-b.md`，本 skill 只负责调度。

## 触发

- 用户说：审核代码 / 审核暂存区 / 审查 diff / 双审 / review / 看看这次改动
- 提交前、发版前、跨仓变更
- 只是问“这段代码什么意思”不走本 skill；本 skill 用于找问题、定级、裁决。

## 0. 前置

- 工程实践原则：先加载 `engineering-practices` skill；测试相关再加载 `tdd`。

1. **定范围**：单仓还是跨仓；审 `staged`、某个 commit、working tree，还是包含未跟踪文件。
2. **列清单**：`git status --porcelain`、`git diff --cached --stat`、`git diff --stat`；记录文件数和增删行。把 `git status --porcelain` 原文存到 `/tmp/opencode/review-<id>.status.before`，审核后对比。
3. **存 diff**：全量 diff 存 `/tmp/opencode/review-<id>.diff`，reviewer prompt 只给路径 + 文件清单，不贴全量 diff。
4. **读依据**：项目 `AGENTS.md`、`specs/constitution.md`、`openspec/specs`、`CHANGELOG`、相关 tracking。
5. **范围不清**：优先当前暂存区；无暂存看 working tree；仍不清则问用户，不猜。

## 1. 选模式

| 场景 | 模式 | 说明 |
|---|---|---|
| 单仓 / 单主题 | **同范围全量双审** | reviewer-a 与 reviewer-b 各自独立审同一范围，交叉验证 |
| 跨仓 / 大范围 | **按仓拆分** | A/B 各 1–2 仓；主 Agent 出覆盖矩阵；高风险仓追加同范围双审 |
| 发版前 / 高风险 | **关键仓同范围双审** | 不管范围大小，关键仓必须两人同范围 |

- 单次范围控制在 **1 个仓 / 1 个变更主题**；跨仓拆成多个审核任务。
- 高风险定义：DDL / 数据迁移 / 权限 / 凭据 / 发版 / 回滚 / 生产配置。

## 2. 启动审核者

- 并行调用 `reviewer-a` / `reviewer-b`；两者的 prompt 必须包含：范围、主题、重点、只读、独立性、输出格式。
- 禁止把 A 的结论写进 B 的 prompt，也不要把 A 的报告转给 B。
- 每个 reviewer prompt 控制在 ~10KB 以内；不贴全量 diff。

### reviewer prompt 模板

```text
审核范围：<repo / commit / staged / working tree；文件清单；diff 路径>
变更主题：<3–5 条>
审核重点：<从审核清单选 3–5 项>
工程实践：先加载 engineering-practices skill，按其中原则判断。
只读：禁止改文件、git 写、DDL/DML；只允许 SELECT 元数据。
独立性：不要读取任何其他审核者的报告。
输出：P0–P3，每条 file:line、问题、证据（命令/输出/代码引用）、影响、已证实/推测；
      先给总体结论（可提交 / 需修复 / 阻断），只指位置和方向，不贴完整补丁。
```

### 不可用兜底

- `reviewer-a` / `reviewer-b` 不可用时，用 `general` + 指定模型；报告注明“未使用专用 reviewer”。
- 模型不可用时不阻塞审核；退回同模型并注明。

## 3. 主 Agent 复核

主 Agent 不重复两位审核者的全量工作，只做五件事：

1. **范围界定**：文件清单、diff stat、变更主题。
2. **P0/P1 亲自复现**：命令、代码、元数据至少一种直接证据。
3. **证据定性**：把“已证实”与“推测/需现场验证”分开。
4. **差异裁决**：一致、A 独有、B 独有、冲突。
5. **工作区洁净检查**：审核后重跑 `git status --porcelain`，与 `status.before` 对比；有变化说明 reviewer 写入了工作区，按 P0 处理——先恢复/报告，不继续裁决、不 commit。

- P2/P3 可采信，但必须标来源（A / B / 一致）。
- 争议项一律实测（容器 / 真库 / 命令），不靠“语义基本一致”。
- 如果主 Agent 派发前已经做过一轮全量审核，明确说明，避免三份重复。

## 4. 差异裁决

| 列 | 内容 |
|---|---|
| 结论 | 一句话 |
| A | A 的发现 / 无 |
| B | B 的发现 / 无 |
| 主 Agent 裁决 | 采纳 / 驳回 / 待用户拍板 |
| 证据 | file:line + 命令/输出 |

- 不要只写“主结论一致”；一致项也要列出。
- 冲突项必须给证据裁决；裁决不了就抛给用户，不擅自二选一。
- 附两个 subagent session ID，方便用户下钻。

## 5. 报告格式

```text
## 结论
可提交 / 需修复 / 阻断（一句话）

## 范围与变更
- 仓库 / 提交 / 暂存区
- 文件数、+/- 行
- 变更主题（3–5 条）

## 双审差异
| 结论 | A | B | 主 Agent 裁决 | 证据 |
|---|---|---|---|---|

## 问题清单
### P0（阻断）
- file:line — 问题 — 证据 — 影响 — 来源（A/B/一致）
### P1 / P2 / P3

## 工作区变化
- 无 / 有（列出文件 + 处理结果）

## 需要用户拍板
- D1…：选项 + 建议

## 验证记录
- 命令 + 关键输出 + 时间/环境
```

- 结论先行；表格优先；不贴大段 diff。
- 每条 finding 必须带 `file:line` 和证据；没有证据的“感觉”不写进问题清单。

## 6. 修复交接

- 修复动作等用户拍板（P0/P1 是否修、怎么修）。
- 代修后的改动保持**未暂存**，逐条列改动清单（文件 + 行 + 目的）。
- 不得自动 `git add` / `git commit`；用户明确要求提交时走 `git-commit` skill。
- 修复后补验证：重跑受影响测试/构建，把命令和输出写进报告。
- 修复引入新问题时，至少主 Agent 复核 + 一个 reviewer 复检。

## 7. 审核清单

> 原则定义见 `engineering-practices` skill；本表只列审核检查点。

| 类别 | 检查点 |
|---|---|
| 正确性与边界 | nil/空值、越界、并发、资源泄漏、错误分支、幂等 |
| 注释与契约 | 注释/示例与代码一致；公开 API/spec/协议兑现；no-op/哨兵/错误语义；不把 bug 写成契约 |
| 错误处理 | err 是否返回/包装；是否吞错；是否用日志代替返回；哨兵用 `errors.Is` |
| 测试有效性 | 防恒真断言/假测试/只测子路径；是否覆盖生产参数形态；KnownBug 是否有 tracking |
| 配置/部署/迁移 | 单源、版本/镜像 tag、账号/owner、回滚路径、干净机器安装 |
| 安全 | 凭据不进日志/错误/镜像；权限最小化；破坏性操作审批 |
| 简单性 | 不必要封装、重复默认值、死分支、过度设计 |

- 测试相关加载 `tdd` skill；提交信息走 `git-commit` skill。

## 8. 反例

- 主 Agent 先全量审一遍，再派两个 reviewer → 三份工作，成本翻倍。
- reviewer prompt 30KB，覆盖 4 仓 + 3 个用户问题 → 步数和 token 失控。
- 最终只说“主结论一致”，不列差异 → 用户看不到分歧。
- reviewer 读彼此报告 → 独立性打折。
- 无证据的“语义基本一致” → 误判。
- 审完自动 `git add` → 用户无法复核。
- 把 P2/P3 当 P0 → 噪音淹没阻断项。
- 只审代码，不审部署包/未跟踪文件 → 漏 P0。

## 9. 与其他文档的关系

| 文档 | 职责 |
|---|---|
| `engineering-practices` skill | 工程实践原则（错误不吞 / 依赖注入 / 标准库优先 / 封装 / 契约） |
| `AGENTS.md` §3 | 触发加载 `engineering-practices` / `tdd` / 本 skill |
| `reviewer-a.md` / `reviewer-b.md` | 审核者人设 + 模型 + 权限 |
| 本 skill | 流程、模式、prompt、清单、报告格式、审核不变量 |
| `tdd` skill | 测试有效性判定 |
| `git-commit` skill | 提交信息与版本 |

## 速查

```text
定范围 → 选模式 → 派双审 → 主 Agent 复核/裁决 → 报告 → 修复交接
```

三张表不能省：**模式表**（选谁审）、**差异表**（A/B 分歧）、**问题清单**（P0–P3）。
