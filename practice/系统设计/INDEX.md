---
title: 系统设计目录索引
type: doc-index
tags: [索引, 系统设计, 日志系统, 架构设计]
summary: 系统设计目录索引：跨仓库系统设计文档（日志系统等）。
---

# 系统设计目录索引

> 用法：本目录存放跨仓库的系统级设计文档。按子系统分子目录，每个子系统一个子目录。

---

## 文档摘要表

### 日志系统设计/

| 文件 | 类型 | 摘要 |
|------|------|------|
| [日志系统设计.md](日志系统设计/日志系统设计.md) | reference | rblogserver 服务端日志设计：t_log 表（列/索引/生命周期）+ 查询接口契约（时间下界核心规则、分页模式选型、total 语义、深分页、level 索引、device_name 搜索）。 |
| [client-v2-内存直发落盘兜底.md](日志系统设计/client-v2-内存直发落盘兜底.md) | design | rblogserver 日志客户端上报链路设计 v2 终稿（B' 档）：硬性目标"调用方不能阻塞"、内存直发+失败/溢出落盘兜底、Unary 批量接口、服务端直写 DB + id 幂等 upsert、文件治理；含状态机演进存档（§八）+ v1 压测基线数据（§十，2026-09-07 回填）。前置基线档 v1 见下行。方案已定未实施。 |
| [client-v1-非阻塞最小直发.md](日志系统设计/client-v1-非阻塞最小直发.md) | design | rblogserver 日志客户端 v1（压测基线档）：复用现有单条接口零服务端改造，非阻塞 API + 小 channel 逐条直发 + 超载/失败丢弃原子计数；产出单条模式压测基线，回填 v2 设计决策。**压测完成（2026-09-07）**，基线数据见 v2 文档 §十。 |
| [rblogclient/](日志系统设计/rblogclient/README.md) | code | rblogclient v1 客户端代码**主维护地**（client.go/单测/bench 工具/run-bench.sh/压测数据）。2026-09-29 并入工作区最新版（日志级别 0..3 对齐服务端 + 压测数据补全）后工作区副本移除，压测脚本引用已改为相对本目录（`bin/bench` git 忽略，按需重建）。 |

---


### 分布式锁设计/

| 文件 | 类型 | 摘要 |
|------|------|------|
| [分布式锁设计.md](分布式锁设计.md) | design | 效率锁 vs 正确性锁：按最坏后果分层选锁；正确性锁的 fencing token/幂等/CAS/单写序列化；仲裁者对照与 workerId 抢号；含待深入清单。 |

## 关联文档（跨仓库）

| 主题 | 位置 |
|------|------|
| 服务端架构真相源（Trace/LogEvent 全链路） | `rblogserver/`（代码与 CHANGELOG）；工作区 `tracking/rblogserver.md` |
| span 因果依赖 / upsert 专题 | 工作区 `.opencode/archive/tracking/rbstorage/upsert-专题.md`（2026-10-24 迁出） |
| rblogserver upsert 落地追踪 | 已失效（原 `rblogserver/.opencode/tracking/upsert-落地.md` 不存在；upsert 已放弃，生产为 `UpsertLogEvents` 移植副本） |

## 维护规则

- 新增子系统设计 → 新建子目录 + 在本表追加行
- 状态变化（实施/闭环）→ 更新摘要表"摘要"列末尾状态词