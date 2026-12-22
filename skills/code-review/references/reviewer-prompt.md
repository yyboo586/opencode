# reviewer prompt 模板与派发约束

> 主 Agent 派发 `reviewer-a` / `reviewer-b` 前必读；本文件是 reviewer prompt 模板的唯一真相源。模型选择/会话/ctx 预算/监控/兜底机制见 `subagent-orchestration` skill；分类规则见 `references/change-types.md`；最终报告口径见 `references/report.md`。

## 1. 派发约束

- 每个 prompt 必须包含：审核范围、变更主题、变更画像、审核重点、分类复核、只读、独立性、输出格式、上下文预算/状态回报。
- 审核重点从 `references/review-checklist.md` 选 3–5 项，并覆盖变更画像中的每个类型。
- 禁止把 A 的结论写进 B 的 prompt，也不要把 A 的报告转给 B（盲审）。
- 每个 reviewer prompt 控制在 ~10KB 以内；只给 diff 路径 + 文件清单，不贴全量 diff。
- 主 Agent 派发前按对应平台版 `subagent-orchestration` 把具体 ctx 查询命令填入 prompt（reviewer 不依赖自动加载该 skill）。
- 模型预检、弹框选 A/B 两个不同模型、显式传 `model`、任务状态文件、复用/轮换、超时与不可用兜底全部按 `subagent-orchestration` skill。

## 2. prompt 模板

```text
审核范围：<repo / commit / staged / working tree；文件清单；diff 路径>
变更主题：<3–5 条>
变更画像：<file/hunk | E/I/B/T/F | 置信度 | 依据 | 应用规则>
审核重点：<从审核清单选 3–5 项，并覆盖画像中的每个类型>
工程实践：先加载 engineering-practices skill，按其中原则判断。
只读：禁止改文件、git 写、DDL/DML；只允许 SELECT 元数据。
独立性：不要读取任何其他审核者的报告。
分类复核：独立复核每个 hunk 的标签；不同意时单列“分类分歧”，并说明按哪套规则审。
上下文预算：开始、每批文件后、最终报告前运行主 Agent 按 `subagent-orchestration`（对应平台版）填入的具体 ctx 查询命令，读取最后一行 ctx。
             （`agy` 的 `conversationId` 由主 Agent/环境提供，或由主 Agent 在外侧按 `subagent-orchestration` 监测）。
             ≥300K 停止开新文件并输出 handoff；≥400K 只完成当前原子编辑/校验后返回 handoff；≥500K 立即停止，只返回 handoff。
             handoff 合同按 `subagent-orchestration`（对应平台版）：必须含 old_session/key_turns、已审/未审文件、发现+证据、未决、工作区状态、ctx；只写指针，不贴原文、不压缩。
状态回报：每批文件后一行 `ctx=...；已审=...；剩余=...`；最终报告含 model / ctx_start / ctx_end / 状态 / 已审 / 未审。
输出：P0–P3，每条 file:line、问题、证据（命令/输出/代码引用）、影响、已证实/推测、来源规则（E/I/B/T/F 或 工程约束）；
      逐 hunk 标注 E/I/B/T/F；先给总体结论（可提交 / 需修复 / 阻断），只指位置和方向，不贴完整补丁。
```

## 3. 内部分类复核表（prompt 可附）

```text
变更画像：
| 范围 | 类型 | 置信度 | 依据 | 应用规则 |
|---|---|---|---|---|

分类复核：请独立复核每个 hunk 的标签；不同意时单列“分类分歧”，并说明按哪套规则审。
逐 hunk 输出：E/I/B/T/F；每条 finding 写来源规则（E/I/B/T/F 或 工程约束）。
```

> 该表仅供内部选规则/分类复核；最终报告按 `references/report.md` 通俗版输出。
