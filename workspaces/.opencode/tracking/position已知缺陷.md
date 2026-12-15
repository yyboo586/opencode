---
title: position 已知缺陷（覆写残留 / 同毫秒跳过）
type: task
topic: position-known-bug
status: 受阻
date: 2026-10-24
updated: 2026-10-24
repo: rbEdgeServer
summary: SavePosition 未 Truncate + 同毫秒分页跳过，暂不修
template: task-v1
blocker: 待原子写优化 / position 改用 id（当前不排期）
---

# position 已知缺陷（覆写残留 / 同毫秒跳过）

## 目标

记录 rbEdgeServer position 文件读写链路的两个已知缺陷，明确触发条件、影响与验收标准。缺陷不写成测试契约，测试只验证正确行为。

## 决策台账

### D1 缺陷登记而非测试固化（2026-10-24，采纳）

依据：

- 断言 bug 行为的测试通过，等于把缺陷合法化；修复缺陷时测试反而变红，形成反向阻力。
- 2026-10 会话复盘：KnownBug 测试不是闭环，缺陷必须可追踪。

被否：

- 保留 `*_KnownBug_*` 测试（把 bug 固化为契约）。
- `t.Skip`（tdd 明确禁止，仍属假测试）。

失效条件：

- 缺陷修复后，本条目转「已完成」并补正确行为的回归测试。

## 排查路径

| # | 缺陷 | 触发条件 | 影响 | 证据 |
|---|---|---|---|---|
| 1 | SavePosition 未 Truncate | 短值覆写长值（如 13 位毫秒时间戳 → 1 位） | 文件残留旧字节，ReadPosition 读到拼接值 717920000000 而非 0 | `storage/storage.go:361` 用 Seek + Fprint；复现：先写 1717920000000，再写 0，文件内容为 `0717920000000` |
| 2 | 同毫秒分页跳过 | 同一毫秒内记录 > 100 条 | 第一批取 100 条并推进 position；第二批 `WHERE created_at > position` 严格大于，剩余记录永久丢失 | `storage/storage.go` Read 的严格大于 + LIMIT 100；复现：同毫秒插入 150 条，第二次 Read 返回 0 条 |

历史锚点：

- 原 `TestSavePosition_KnownBug_覆写残留`、`TestRead_KnownBug_同毫秒LIMIT跳过`（2026-10-24 删除，复现场景见上表）。
- 归档 openspec `2026-06-18-influxdb-to-opengauss-migration/tasks.md:59,104` 曾引用 `需求分析.md` 风险1/附录 B.1.3；该文件已不存在。

## 结果

当前处置（2026-10-24）：

- 删除两个断言 bug 行为的测试，缺陷保留。
- 截止版本：无限制（不排期；触发条件出现时重新评估）。
- 验收标准：

| 缺陷 | 验收标准 |
|---|---|
| 覆写残留 | 短值覆写长值后文件无残留，ReadPosition 读回新值 |
| 同毫秒跳过 | position 改 id 后，同毫秒 >100 条记录不丢失 |

## 遗留 / 下一步

- 原子写（临时文件 + rename）修复覆写残留；修复后补 `TestSavePosition_覆写无残留`。
- position 改用 id 修复同毫秒跳过；修复后补同毫秒分页回归用例。
- 每次版本 review 时检查上述触发条件是否出现。
