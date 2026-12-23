# 005 会话用量总消耗

> 用户需求（2026-11-07）。本轮**跳过原型审批**：用户在对话里明确“实施”，口径/位置/排序已在问答中拍板，变更记录见 `design.md`。

## 用户原话

1. “目前 workbench 每天统计的会话 输入 输出 是不是不包含推理？”
2. “‘真实总消耗’，得自己加 input + output + reasoning；这个能做吗”
3. 后续选择：口径含缓存（input + cache read/write + output + reasoning）；展示在汇总条 + 每行一列；“按消耗”排序改用总消耗。
4. 追加（2026-11-07）：“加一个cache列呗” → 会话表增加 cache 列，总消耗列保留，避免 in/out 是 K 而总消耗是 M 的视觉跳跃。

## 目标

- 汇总条和每行都有一个“总消耗”，一眼回答本期一共处理了多少 token，不再需要手工把 in/out/reasoning/cache 相加。
- 口径可解释：总消耗 = input + cache read + cache write + output + reasoning；现有 in/out 列保持原口径不变。
- “按消耗”排序与总消耗一致，避免“数字大但排后面”。

## 非目标

- 不改 in/out 的既有口径（input 不含 cache，output 不含 reasoning）。
- 不做成本（美元）重算、不做模型维度/趋势图。
- 不改变 today/7d 的消息归属规则和 all 的会话累计规则。
- 不做数据库迁移或回填。

## 验收

- `scope=today` 的 summary.total = input + cache_read + cache_write + output + reasoning，与逐消息 SQL 求和一致。
- 每行 `usage.total` 等于该行五个分量之和；tooltip 展示完整拆分。
- `sort=usage` 按 `usage.total` 降序；缓存主导的会话能排在前面。
- v1-only 会话 cache 为 0，total 退化为 input+output+reasoning；迁移会话不双计。
- `go test ./internal/sessions/...` 全绿；`node --check static/sessions/app.js` 通过。
