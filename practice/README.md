# Practice 知识库

后端开发学习仓库：按技术领域归并的笔记、速查手册与专题实验。

> 本文件是**目录职责的唯一真相源**（人类导航）。
> AI 协作规则（检索流程、文档归位、更新义务）见 [AGENTS.md](AGENTS.md)。
> `practice/.opencode/` 自 2026-12-24 起为规则仓（全局配置仓）改动记忆根（`MEMORY.md` + `tracking/` + `archive/` + `assets/`，原全局 `docs/` 内容迁入），读写规则以全局 `tracking-memory` skill 为准；原 Practice 历史记忆文档仍暂存 [wiki/memory/MEMORY.md](wiki/memory/MEMORY.md)（记忆根已停用，待整理）。
> 位置：`~/.config/opencode/practice/`（随全局配置仓 Git；原 `/mnt/d/platform/Practice` 独立仓已迁入，不再保留第二份）。

---

## 学习路径与分层

> 编号不强制连续，按实际目录归类。

| 层级 | 目录 |
|------|------|
| 基础层 | `01-数据结构和算法` |
| 语言层 | `11-Go` |
| 工程化层 | `09-AI协作`、`wiki` |
| 中间件层 | `06-数据库`、`07-Redis`、`08-Docker` |
| 设计层 | `系统设计` |
| 工具 | `workbench` |

---

## 目录职责表

| 目录 | 职责 | 入口文档 |
|------|------|----------|
| `01-数据结构和算法` | CLRS 章节学习笔记与 lab（算法基础、分治、堆等） | 各章 `README.md` |
| `11-Go` | Go 语言与标准库专题（IO、接口底层、http.Client、gRPC 流式断开） | [INDEX.md](11-Go/INDEX.md) |
| `06-数据库` | 跨库方法论（迁移/测试/字符集/时区）+ MySQL/openGauss/TDSQL/TiDB | [docs/INDEX.md](06-数据库/docs/INDEX.md) |
| `09-AI协作` | AI 协作方法论、MCP、Skill、OpenSpec、LLM 客户端示例 | [docs/README.md](09-AI协作/docs/README.md) |
| `07-Redis` | 速查手册、持久化机制、内存淘汰、Stream、持久化实验 | [docs/INDEX.md](07-Redis/docs/INDEX.md) |
| `08-Docker` | Docker 全领域（基础/镜像/网络/存储/日志/引擎/安全/编排） | [README.md](08-Docker/README.md)（看板 [INDEX.md](08-Docker/INDEX.md)） |
| `系统设计` | 跨仓库系统设计（日志系统、分布式锁、唯一 ID） | [INDEX.md](系统设计/INDEX.md) |
| `wiki` | 工程化与网络速查手册（Git、分页、LAN/WAN、代理绕过） | [README.md](wiki/README.md) |
| `workbench` | 个人工作台：日报看板 + 会话浏览（单进程 7799） | [README.md](workbench/README.md) |
| `assets` | 图片等静态资产 | — |
| `bin` | 构建产物（Git 忽略） | — |
| `.opencode` | 规则仓（全局配置仓）改动记忆根：`MEMORY.md` + `tracking/` + `archive/` + `assets/`（2026-12-24 起，原全局 `docs/` 迁入；按全局 `tracking-memory` skill 维护） | [MEMORY.md](.opencode/MEMORY.md) |
| `wiki/memory` | 原 Practice 记忆文档暂存（MEMORY / tracking / archive），待整理；记忆根已停用 | [MEMORY.md](wiki/memory/MEMORY.md) |

> 根目录 `main.go` / `go.mod` 是学习沙盒，不是服务代码；`09-AI协作/examples/` 有独立 `go.mod`（`cd 09-AI协作/examples && go run ./llm-toolcall`）。

---

## 快速入口

| 想查什么 | 去哪 |
|----------|------|
| Go 语法/并发/底层机制 | [11-Go/INDEX.md](11-Go/INDEX.md) |
| MySQL 索引/MVCC/锁 | [06-数据库/MySQL/docs/INDEX.md](06-数据库/MySQL/docs/INDEX.md) |
| openGauss / TDSQL / TiDB | [openGauss/docs/README.md](06-数据库/openGauss/docs/README.md)、[TDSQL/docs/README.md](06-数据库/TDSQL/docs/README.md)、[TiDB/docs/INDEX.md](06-数据库/TiDB/docs/INDEX.md) |
| Redis 持久化/淘汰策略/Stream | [07-Redis/docs/INDEX.md](07-Redis/docs/INDEX.md) |
| Docker 命令/Compose/多阶段构建 | [08-Docker/README.md](08-Docker/README.md) |
| LAN/WAN 角色区分 | [wiki/计算机网络.md](wiki/计算机网络.md) |
| AI 协作工作流/Skill/MCP/OpenSpec | [09-AI协作/docs/README.md](09-AI协作/docs/README.md) |
| LLM 客户端示例 | [09-AI协作/examples/llm-toolcall/README.md](09-AI协作/examples/llm-toolcall/README.md)、[llm-from-scratch/README.md](09-AI协作/examples/llm-from-scratch/README.md) |
| 某天问过什么 | [wiki/memory/tracking/](wiki/memory/tracking/)（Q-A 按月 `Q-A-YYYY-MM.md`；原 `.opencode/` 文档暂存，待整理） |
| 工程化速查（Git/分页） | [wiki/README.md](wiki/README.md) |
| 日志系统/分布式锁/唯一 ID 设计 | [系统设计/INDEX.md](系统设计/INDEX.md) |

---

## 维护规则

1. **新增领域目录**：在本文件「目录职责表」追加一行，并建立领域入口（`INDEX.md` 或 `README.md`）。
2. **新增领域内文档**：更新对应领域入口即可，本表不重复细节。
3. **删除领域目录**：从「目录职责表」移除对应行。
4. **目录职责或分层变化**：同步更新本文件；影响 AI 检索流程时，同步 [AGENTS.md](AGENTS.md)。
5. **专题归领域**：不再设通用 `99-专项学习` 目录；新专题直接归入对应领域（语言类 → `11-Go`，跨库 → `06-数据库`，系统级 → `系统设计`）。
