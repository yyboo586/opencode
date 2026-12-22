---
type: analysis
repo: Practice
tags: [opencode, 权限, permission, permissions, v2, 配置, 排查]
date: 2026-09-28
status: 已修复（2026-09-28：全局改 v1 兼容 bash 写法；项目 ask 按决策保留）
---

# Q: 为什么全局权限配置没生效，一次会话多次申请权限？

> 2026-11-04 从 `Practice/.opencode/tracking` 迁入；原文为 2026-09-28 的权限配置排查记录。

## 结论（TL;DR）

- **「全局 deny 没生效」= 写法非法**：`"git push"`、`"git stash"`、`"rm"` 平铺在 `permission` 顶层不是合法权限键（v1/v2 均无效）；
  合法写法是放进 `bash` 对象（如 `"bash": {"git push *": "deny"}`）。
- **「反复弹窗」= 项目级配置覆盖全局**：`rbiotserver`、`rb-mqtt-server-page` 的 `.opencode/opencode.json` 里 `"bash": {"git *": "ask"}` 合法有效，
  且 `.opencode` 配置优先级最高、规则最后匹配者赢 → 覆盖全局 `*: allow`（v1 日志实证：9/24 的 33 次 ask 全部来自该规则）。
- **v2 换代是放大器**：错误写法被静默迁移成永不失配的死规则（`opencode debug config` 实测）；合法 v1 写法正确迁移保留（`bash`→`shell`、`write`→`edit`）。
  v2 无公开 changelog（GitHub v2.0.x 只有空 tag；官网 changelog 仅 v1 线），变化以官方文档为准。

## 关键证据（2026-09-28 排查）

- v1 日志统计：4125 次权限评估 = 4091 allow + 33 ask + **0 deny**；33 次 ask 全为 `bash → "git *" → ask`，时间 2026-09-24，cwd 均为 rbiotserver。
- `opencode debug config` 实测：非法键迁移为 `{action:"git push", resource:"*"}` 死规则；`.opencode` 的合法写法迁移为 `{action:"shell", resource:"git *", effect:"ask"}` 并保留生效。

## 决策与实施（2026-09-28）

| 事项 | 决策 | 依据 |
|---|---|---|
| 全局 `~/.config/opencode/opencode.jsonc` | **保持 v1 兼容写法**：新增 `bash` 对象（`git stash`/`git stash *`/`git push`/`git push *`/`rm`/`rm *` 六条 deny，`*: allow` 包底）；已实施并用 debug config 验证 | 用户拍板；被否方案：v2 原生 `permissions` 重写（暂不迁移） |
| 项目 `.opencode` 的 `"git *": "ask"` | **保留现状**（接受 git 命令逐个询问） | 用户拍板 |
| `experimental.policies` 全局 hard-deny | **不加** | 用户拍板：普通规则够用 |

- 写法说明：v1 下 `git push *` 不覆盖无参数 `git push`（v2 会自动覆盖），故无参与带参各写一条，两类版本下全覆盖。
- 遗留（未询问用户）：`Practice/opencode.json` 的 `"git": {"push": "deny"}` 同款非法写法（从未生效），如需可改 `"bash": {"git push": "deny", "git push *": "deny"}`。

## 文档依据（官方）

| 文档 | 要点 |
|---|---|
| https://opencode.ai/v2/docs/permissions | `permissions` 数组（action/resource/effect）；`bash`→`shell`、`task`→`subagent`、`write`/`patch`→`edit`；最后匹配者赢；默认 base policy；agent 规则最后追加 |
| https://opencode.ai/v2/docs/migrate-v1 | `permission`→`permissions` 对照；承诺兼容既有 v1 配置（实测合法写法确实兼容） |
| https://opencode.ai/docs/permissions（v1） | 命令模式必须写在 `permission.bash` 对象内；顶层平铺命令从不是合法键 |
| https://opencode.ai/changelog | 仅 v1 线（截至 v1.18.33）；v2 无公开 changelog |
