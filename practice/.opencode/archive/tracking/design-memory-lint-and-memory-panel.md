---
title: 记忆索引硬约束 + session-viewer 记忆健康面板
type: note
topic: memory-lint-and-panel
date: 2026-10-20
updated: 2026-11-04
repo: global
summary: 早期 memory-lint / memory-guard 与记忆健康面板设计历史（L1/L2 已落地，归档策略已演进）
template: fact-todo-v1
---

# 记忆索引硬约束 + session-viewer 记忆健康面板

> 2026-11-04 归档到全局 docs：L1/L2 已落地；archive 策略等部分决策已由 memory-mechanism v3 取代。

> 2026-10-20。把 `.opencode/MEMORY.md` 从“靠 AI 自觉”改为确定性校验：L1 确定性 lint（可选提交门），L2 写入守卫；并给 session-viewer 增加记忆健康面板。
> **2026-10-24 更新**：archive 策略已改为「终态文档移入 `archive/tracking/`」（原「文档留 tracking/」废止）；lint 已扩展到 v2 frontmatter / 状态位置 / topic 唯一 / 模板章节。详见 `memory-mechanism.md` v2。

## 决策

- **L1**：`workbench/cmd/memory-lint` 单一 Go 实现，默认 baseline 模式（历史欠账不拦，新增错误拦）；**Practice pre-commit 已移除（2026-10-20，用户拍板）**，改为手动跑。
- **L2**：全局插件 `~/.config/opencode/plugins/memory-guard.ts`，按 MEMORY.md 文件 hash 比对覆盖 edit/write/shell/execute 间接写；新增错误回滚。
- **archive**：`.opencode/archive/MEMORY-ARCHIVE.md` 只归档闭环**条目**；文档留在 `tracking/`，避免断链。
- **先开再清理**：首次运行写 `.opencode/memory-lint-baseline.json`，现有 37 errors / 19 warnings 进基线；用户手工清理后重跑 `--write-baseline` 收缩基线。
- **面板**：详情页独立 `🧠 memory` 按钮；数据来自 `GET /api/sessions/{id}/memory-stats`，展示索引健康、读写事件、上下文效率摘要。

## 落地

- `workbench/internal/sessions/memory`：解析 MEMORY.md + archive、链接/状态/长度/孤儿/重复检查、baseline。
- `workbench/cmd/memory-lint`：CLI；`--repo/--json/--strict/--warnings-as-errors/--write-baseline`。
- `workbench/internal/sessions/store`：`SessionWorktree`（project.worktree 优先，目录漂移回退）、`MemoryEvents`（v1/v2 双代）。
- `workbench/internal/sessions/web`：`memory-stats` 端点。
- `workbench/static/sessions`：`renderMemoryPanel` + 徽章/事件/lint 列表。
- ~~`.githooks/pre-commit` + `git config core.hooksPath .githooks`（Practice）~~ — 已移除（2026-10-20），原文件归档 `/tmp/opencode/practice-githooks-memory-lint-20261020/`；`core.hooksPath` 已 unset。
- 全局 `memory-mechanism.md` / `README.md` 增补 archive 与硬约束说明。

## 验证

- `go test ./internal/sessions/... ./internal/webui/...` 全绿；`go vet ./...` 通过；`node --check static/app.js` 通过。
- `memory-lint --write-baseline`：Practice 36 errors / 19 warnings；Deployment2 30 errors / 33 warnings（均 new=0，先开后清理）。
- guard 烟测（临时仓库）：合法编辑放行；Tracking 写闭环条目被回滚并返回拒绝原因。
- 真机 `GET /api/sessions/{id}/memory-stats`：Practice 当前会话 found=true、entries=24、read_count=2；`session-viewer` 编译通过。
- 注意：guard 插件在当前 opencode 进程已生效（日志有 baseline 记录）；首次写 MEMORY.md 前需确保 `~/.config/opencode/bin/memory-lint` 存在。

## 待办

- 用户清理：Practice / Deployment2 的闭环条目移 archive、修死链、超长条目压到 300 字符内；清理后 `memory-lint --write-baseline` 收缩基线。
- 重启 opencode 使 `memory-guard` 插件生效（当前会话未加载）。
- 可选：Deployment2 等仓首次写入时自动生成 baseline；按需补 archive 文件。
