---
title: archify 产物索引与组织约定
type: knowledge
topic: archify-artifacts
status: 现行
date: 2026-11-04
updated: 2026-11-24
repo: workspace
summary: 图表产物位置、清单与维护约定
template: knowledge-v2
---

# archify 产物索引与组织约定

工作区级图表产物（archify skill 生成）的位置、清单与维护规则。**细节不在此重复**，路径为唯一真相源。

## 结论

archify 产物统一归档在工作区 `z_archive/artifacts/`，按服务/主题分目录；具体清单、SHA 与再生成命令以各目录 `README.md` 为准。

## 关键事实

### 位置

| 内容 | 路径 |
|------|------|
| 归档区（产物 + 约定） | `z_archive/artifacts/`，按服务 / 主题分目录 |
| 当前产物（rulego 慢链） | `z_archive/artifacts/rbEdgeServer/rulego-send-slow-chain/`，清单/SHA/再生成见其 `README.md` |

### 与全局 skill 的关系

- 生成工具：全局 `archify` skill（`~/.config/opencode/skills/archify/`），流程 `validate → deliver → visual-check`，showcase 要求 9/9、0 errors、0 warnings。
- 本目录只存**产物与索引**，skill 本体不复制、不修改。

## 边界与坑

- 产物移动：整目录移动（spec 与 html 同级，`meta.output` 为相对路径）。
- 改 spec 必重跑 validate + deliver，主题 README 同步更新 SHA 回执。
- `evidence/` 侧车字节不改写（历史路径记录在 README 说明）。
- 新图归档：`z_archive/artifacts/<服务>/<主题>/`，服务目录按需创建。
- 跨仓库/工作区级分析（如设备消息流转）归根 `.opencode/`，单仓库细节归各仓库 `.opencode/`。

## 验证与来源

- 2026-11-04 整理迁移；2026-11-24 `artifacts/` 并入 `z_archive/artifacts/`，本文按新路径更新；旧 `overview/`、`rblogserver/` 条目已不在当前归档，删除。
- 历史 `visual-check.json` 内记录的是生成时绝对路径，不追改；再生成时以主题 README 的命令为准。
- 产物清单/SHA/再生成命令以 `z_archive/artifacts/` 内文档为准，本文不复制。
