---
title: MBT 工作原理
type: note
topic: mbt-working-principle
date: 2026-12-28
updated: 2026-12-28
repo: workspace
related_repos: [rbEdgeServer]
summary: MBT（模型驱动测试）原理与单飞调度 spike 管线：TLA+ 模型 → TLC/Apalache → ITF → mbtgen → Go 测试回放
template: fact-todo-v1
tags: [mbt, tla-plus, testing]
---

# MBT 工作原理

> 真相源：`/mnt/d/platform/mbt/mbt/` 的 `README.md`、`MBT_开发方法.md`、`MBT_成品说明.md` 与源码；本文只解释工作原理与现行结论，细节/命令以仓库文档为准。
> 背景：`ses_d45d958bcffem930AOZEQ3Al01` 对 mbt 仓库用途与 MBT 语义的梳理；案例为 rbEdgeServer `visualdevice` 单飞调度（`codeup/yyb_chore@dfaced2`）。

## 事实

- **一句话**：MBT（Model-Based Testing，基于模型的测试）用模型生成测试路径，再把路径放到真实代码上回放；模型检验回答“模型自身是否满足不变量”，MBT 回放回答“实现是否与模型一致”，两者互补。
- **适合场景**：并发、时序、协议/回执这类交错多的核心逻辑；CRUD/UI/纯 I/O 编排不值得（单测更划算）。它是单测/集成测试/评审的补充，不替代它们。
- **六步管线**：

```mermaid
flowchart LR
  A["① 建模（TLA+）<br/>动作 ↔ 代码临界区"] --> B["② 模型检验（TLC）<br/>不变量是否成立"]
  A --> C["③ 路径生成（Apalache）<br/>example*/violation*"]
  C --> D["ITF 中间产物（强制）<br/>*.itf.json"]
  D --> E["④ ITF 处理层（mbtgen）<br/>校验/解码/抽取/去重/分类/选择/生成"]
  E --> F["⑤ 生成 Go 测试<br/>表驱动 + 闸门 adapter + 三层 oracle"]
  F --> G["⑥ 真实代码回放<br/>go test 判定 PASS/FAIL"]
```

- **① 建模（TLA+）**：把代码里的每个临界区写成一个原子动作（如 `Submit`/`Pick`/`PublishBegin`/`GwAck`/`AckTimeout`/`Close`），用状态变量描述队列、在飞、路由、生命周期、时钟等；跨临界区的无锁区间（如 `publishWithRetry` 的退避循环）必须显式建模成状态（案例用 `retryCmd`）。同时写不变量与覆盖目标；路径用结构化 `history` 记录，供后续抽取动作。
- **② 模型检验（TLC）**：穷举状态空间检查不变量/死锁；用 `VIEW coreVars` 把 `history` 排除出状态指纹，否则每条路径一个状态，状态空间会爆炸。案例 7 条不变量成立；`Inv_NoPublishAfterAck`（I9，ACK 收尾后不得再发布）违反，最短 6 步反例。
- **③ 路径生成（Apalache）→ ITF（强制中间产物）**：`simulate` 产广覆盖 `example*.itf.json`；`check --inv=Goal_*` 用故意可违反的覆盖目标逼出 `violation*.itf.json`。Apalache 0.62.1 适配点：`--features=no-rows`、类型注解写在 `VARIABLES/CONSTANTS` 块内变量正上方、不用 `\o` 字符串拼接和 `1..Len(x)` 动态区间。ITF 是 TLA+ 工具通用轨迹 JSON，解码要处理 `#map`/`#set`/`#bigint`/`#tup` 编码。
- **④ ITF 处理层（mbtgen，Go）**：ITF 与测试代码之间必须自建这层，七步：校验（`#meta.format`/vars/`states[i].history` 长度 == i）→ 解码 → 抽取（history → `{kind,a,b}` 动作序列；每步状态 → 期望快照）→ 去重（规范化 `kind|a|b;...` 路径键）→ 分类（如 ★publish-after-ack/外溢/reqId 冲突/busy/队列满/过期/发布失败/关闭/超时/未匹配）→ 选择（每类最短 N 条 + 动作种类覆盖 + 固定种子随机补样）→ 生成 `gen/paths.json` + 表驱动 Go 测试。
- **⑤ 生成测试与 adapter**：闸门式 publisher 让每次发布尝试阻塞在 gate，由测试逐次放行 `ok/fail/unknown`，精确复现“ACK 落在两次尝试之间”；动作映射到真实调用（Submit、包内回执入口、Close 等）；计时缩放（ackTimeout/pendingTTL/interval）。三层 oracle：弱（每步断言不变量）、业务断言（幽灵计数检测 I9）、强（同步点逐项比对模型期望状态，末尾比对结果分类）。被测系统会在某些动作后自主推进，所以有静默判定 + `aligned` 门控，避免误报。
- **⑥ 回放（go test）**：在真实代码快照上运行生成的 `TestMBTGenerated`；失败分两类：真实实现缺陷，或模型/适配器与实现的对齐问题，不能一律当代码 bug。
- **本次 spike 结论（2026-12-26，mbt/mbt）**：TLC `39,268,228` generated / `8,433,913` distinct / depth 26 / 45s；Apalache 264 个 ITF（201 example + 63 violation，11 个覆盖目标 9 个命中，QueueFullDev/QueueFullGW 不可达）；mbtgen 去重后 139 条用例；真实代码回放 109 PASS / 30 FAIL = 6 条真实缺陷（ACK 收尾后仍重试导致重复发布）+ 24 条共享 `requestId` 导致的模型/实现对齐问题。
- **与 rbEdgeServer 的关系与边界**：模型对应 `visualdevice` 单飞调度（同一网关下同一设备同一时刻最多一条命令在飞）；单网关抽象，不建模多网关、worker 回收重建、dispatcher 全局 `ackRoutes`、API 幂等表与 MQTT 细节；模型投影与实现不完全一一对应（如 `inflight[d]` 是 TLA+ 的按设备函数，不等于实现里的全局表）。
- **现状与入口（2026-12-28 核验）**：`/mnt/d/platform/mbt/mbt` 为 12-26 spike 归档（非 git 仓库）；`target/yyb_chore/` 当前为空，复现前需按 `scripts/prepare_target.sh` 重新抽取（默认指向 `/mnt/d/work/Project/RUIBO/rbEdgeServer/src/rbEdgeServer` 的 `codeup/yyb_chore` 分支）；`/mnt/d/platform/mbt/mbt2/model/` 是 12-28 新架构（CommandDispatcher + commandScheduler 单锁）的模型对齐稿，`MODEL.md` 声明仅完成建模，尚未跑 TLC/Apalache。

## 待办

- 暂无（本次只整理原理；后续若推进 `mbt2` 验证或修复/回归接入 CI，再另开任务/更新本页）。
