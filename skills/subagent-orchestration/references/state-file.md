# 任务状态文件

> 主 Agent 维护子 Agent 状态前必读；本文件是任务状态文件 JSON schema 与字段规则的唯一真相源。handoff 合同见 `references/handoff.md`；派发/Profile 规则见 `references/dispatch-profiles.md`。
> 平台字段对应：`slots.<slot>.session` 在 OpenCode 填 `sessionID`（如 `ses_...`），在 `agy` 填 `conversationId`；其余字段一致。

路径：`/tmp/opencode/subagent-<task-id>.json`（主 Agent 维护；不写仓库/记忆）。

```json
{
  "task": "review-20261215-code-review-skill",
  "profile": "review",
  "ctx_model": 1000000,
  "ctx_soft": 300000,
  "ctx_hard": 400000,
  "ctx_emergency": 500000,
  "hard_override": null,
  "slots": {
    "A": {"model": "<review-default-A>", "session": "ses_...", "ctx": 12000, "status": "running", "rotations": 0, "handoff": null},
    "B": {"model": "<review-default-B>", "session": "ses_...", "ctx": 8000, "status": "running", "rotations": 0, "handoff": null}
  }
}
```

- `status`: `running` / `done` / `context-checkpoint` / `model-unavailable` / `abandoned` / `blocked`。
- `ctx_model` 全局按 1000K；`ctx_soft` / `ctx_hard` / `ctx_emergency` 固定 300K / 400K / 500K。
- `hard_override`：默认 `null`；单个原子步骤确需 >400K 时由主 Agent 记录上限 700000 和理由，仍须在 600K 前 handoff。
- `handoff`：最近一次 handoff 文件路径；`context-checkpoint` 不是失败，任务由新 session 继续。
- 每次收到子 Agent 结果或轮换/兜底后更新；主 Agent 在报告里引用它。
- `doc-write` 只有一个 slot（`W`）；模型选择记在 `model`，session 复用记在 `session`。
