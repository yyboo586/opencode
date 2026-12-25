---
title: wiki 目录索引
type: doc-index
tags: [索引, 速查, 工程化, Git, 计算机网络, LAN, WAN, 代理, NO_PROXY, FlClash, 打包, tar, WSL]
summary: wiki 目录的速查手册索引表 + 文件类型/领域分布说明。
---

# wiki 目录索引

> 用法：wiki 下是各类速查手册，编码/排障时按需查阅。

---

## 文档摘要表

| 文件 | 类型 | 领域 | 标签 | 摘要 |
|------|------|------|------|------|
| [Git速查.md](Git速查.md) | reference | Git | Git, reset, config, CRLF, LF, gitattributes, editorconfig, redoc, OpenAPI, clone, SSH, 代理, FlClash | Git 常用操作命令速查：重置提交、配置管理、换行符规范化（CRLF/LF）、API 文档构建（redoc-cli）、clone 慢（SSH 不走代理）排查。 |
| [分页设计模式.md](分页设计模式.md) | reference | 工程化 | 分页, keyset, 游标, OFFSET, totalPage, 契约设计 | 分页接口通用设计：交互→契约映射、页码 vs 游标、结果集稳定承诺、锚点两态、选型决策树、边界问题清单。 |
| [计算机网络.md](计算机网络.md) | reference | 计算机网络 | LAN, WAN, NAT, DHCP, RFC1918, 网关角色, 工业网关 | LAN/WAN 口物理与逻辑差异、DHCP/NAT 角色、家用路由器与工业网关的端口角色。 |
| [代理绕过配置.md](代理绕过配置.md) | reference | 网络 | 代理, NO_PROXY, FlClash, WSL, Ollama, OpenCode, 直连 | 可直连流量绕过代理的两种做法：WSL 侧 `~/.bashrc` 的 NO_PROXY、Windows 侧 FlClash 覆写规则；含判断、验证、回退与选型。 |
| [2026-12-04-整库打包WSL慢改用GitBash.md](2026-12-04-整库打包WSL慢改用GitBash.md) | reference | 工程化 | 打包, tar, WSL, Git Bash, 9p, 跨机拷贝 | 42G 整库在 WSL 走 9p 慢；改用 Windows 侧 tar 全量单文件打包，方案已定但未执行。 |
| [wsl-c-drive-cleanup.md](wsl-c-drive-cleanup.md) | reference | 工程化 | WSL, WSL2, vhdx, Docker, 磁盘清理, compact, sparse | WSL 磁盘清理、vhdx 稀疏化/compact（含 #42179 回退）、发行版迁移与旧发行版删除操作手册。 |

---

## 使用场景

| 场景 | 什么 |
|------|--------|
