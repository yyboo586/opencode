---
type: analysis
repo: global
tags: [opencode, 工具统计, 插件, 可观测性, 工具链, v2]
date: 2026-09-28
status: 已归档（历史分析，2026-11-04；现行机制见 docs/tool-audit.md）
---

# Agent 工具链盘点：使用次数统计 + 缺口 + 统计插件

> 2026-11-04 归档为历史分析：结论已并入 docs/tool-audit.md 与 plugins/tool-stats/；本文保留 2026-09 统计快照。

## 结论（统计口径 2026-05-28 ~ 09-28，1002 会话 / 99,480 次工具调用）

- 分布：shell+bash 47%、read 23%、edit 14%、grep 5%、todowrite 4%、write 3%、glob 2%，其余 <2%。
- bash 命令词 top：grep、head、echo、git、docker、ls、go、cd、tail、sed、python3……（rg/gsql/golangci-lint 等已有）。
- 缺口判定：sqlite3 未装（已补，免 sudo 安装到 `~/.local/bin` 3.45.1）；jq 系统自带 1.7.1
  （此前"未安装"判断有误——0 次使用是 Agent 习惯用 python3 处理 JSON，非缺失）。

## 决策与实施

| 事项 | 决策 | 现状 |
|---|---|---|
| sqlite3 | 安装 | 已装 3.45.1（`~/.local/bin/sqlite3`；免 sudo：`apt-get download` + `dpkg -x`） |
| jq | 无需安装 | 1.7.1 已有 |
| tool-stats 插件 | 完整版：v2 `tool.hook(execute.before/after)` + v1 兼容；JSONL 按月落盘（`~/.local/share/opencode/tool-stats/`） | 已写、服务自动加载、真实验证（3 次调用 = 3 行、无重复） |
| 报表 | jq 聚合（月/日：次数、失败、均耗时、命令词、慢调用） | `report.sh` 已验证 |
| 历史复算 | 解析 opencode.db（插件上线前数据） | `stats-history.py` |
| 产物归属 | 全局仓库 `~/.config/opencode/`（用户拍板） | 插件+脚本+文档于 `plugins/tool-stats/`；全局 README 目录表已同步 |

## 关键认知（复用）

- 统计链路：tool hook → JSONL → jq 报表；比事后全表扫描 DB 低成本；插件按 location 触发，无多实例重复。
- v2 工具名是 `shell`（v1 为 `bash`）；跨新旧数据统计按名归一（`stats-history.py` 与插件均已处理）。
- 归属约定：全局可观测性工具进 `~/.config/opencode/`（随 Git）；运行数据进 `~/.local/share/opencode/`。

## 追加（2026-09-28）：编辑器类型检查修复

- 症状：VS Code 报 `ts(2307) 找不到模块"node:path"`（`system-prompt-logger.ts` 等插件文件）。
- 根因：全局仓库缺 TS 类型依赖与配置——无 `@types/node`、无 `tsconfig.json`。
- 修复：devDependencies 增 `@types/node@^22`、`@types/bun`；新增 `tsconfig.json`（`types: node+bun`，`include: plugins/**/*.ts`）；
  顺带两处存量标注（`with-timeout.ts` 的 `Timer` → `ReturnType<typeof setTimeout>`；`notify/backend.ts` 的 `exitCode: number`）。
- 验证：`npx tsc --noEmit` 0 错误；插件全部正常加载（含热重载）。
