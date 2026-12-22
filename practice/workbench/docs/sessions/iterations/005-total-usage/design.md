# 005 设计：会话用量总消耗

## 布局

汇总条新增“总消耗”，会话表新增 cache、总消耗两列：

```
[今日] [近7天] [全部]   今日总消耗 380.5M · 今日 in 2.6M · 今日 out 1.2M · 1483 次调用 · 10 会话
                        cache 376.4M · reasoning 0.3M（已计入总消耗）

会话                                 今日 in   今日 out   今日 cache   今日总消耗   最后活跃
ses_e4b7d1c5…                        255.2k    331.5k     110.7M       111.2M       16:31
```

- 总消耗放在 cache 之后，作为行的合计；in/out/cache 保留分项口径。
- 脚注由“reasoning 另计”改为“cache X · reasoning Y（已计入总消耗）”。
- 每行新增 cache、总消耗两列；cache 列悬停显示 read/write，总消耗列悬停显示五分量拆分。
- 表格由 4 列变 6 列：title 42%，num 11.5% × 4（in/out/cache/total），when 12%。

## 数据口径

| 项 | 口径 | 依据 |
|---|---|---|
| 总消耗 | input + cache_read + cache_write + output + reasoning | 用户拍板“含缓存” |
| 本期总消耗 | 范围内每条 assistant 消息 `data.tokens` 五分量求和 | 与 003 的 today/7d 归属一致 |
| 累计总消耗 | `session.tokens_input + tokens_cache_read + tokens_cache_write + tokens_output + tokens_reasoning` | opencode 维护的账单计数器 |
| reasoning | 已计入总消耗；不再写“另计”（2026-11-07 全库 866 个 reasoning>0 的 v2 会话复核，`tokens_output` 均≈Σoutput，不含 reasoning） | 005 变更 |
| cache | 含 read/write；仍不并入 input 列 | 005 变更 |
| 辅助请求 | 累计口径包含标题/摘要；本期口径不包含（<1%） | 与 003 一致 |

## API

`GET /api/sessions` 响应增量字段（不破坏旧字段）：

```json
{
  "summary": {
    "sessions": 10, "calls": 1483,
    "input": 2614359, "output": 1226807, "reasoning": 273622,
    "cache_read": 376410324, "cache_write": 0, "total": 380525112
  },
  "items": [{
    "usage": {
      "calls": 337, "input": 255204, "output": 331527, "reasoning": 0,
      "cache_read": 110652672, "cache_write": 0, "total": 111239403
    }
  }]
}
```

- `total` 由服务端计算，是唯一口径；前端不自行加总。
- `scope=all` 仍省略 `summary.calls`。
- 旧调用方忽略新字段即可。

## 决策表

| 日期 | 决策 | 选项 | 结论 |
|---|---|---|---|
| 2026-11-07 | 总消耗口径 | 不含缓存 / 含缓存 / 两个都显示 | 含缓存（input + cache read/write + output + reasoning） |
| 2026-11-07 | 展示位置 | 只汇总条 / 汇总条+每行 / 汇总条+行内提示 | 汇总条 + 每行一列 |
| 2026-11-07 | 行内 cache 可见性 | 只显示总消耗 / 增加 cache 列 | 增加 cache 列（避免 in/out 是 K、总消耗是 M 的视觉跳跃） |
| 2026-11-07 | 消耗排序 | 维持 in+out / 改用总消耗 | 改用总消耗 |

## 被否方案

- **只在汇总条加总消耗**：用户要看每个会话谁消耗最多，行内没有数字就得逐个点开。
- **不含缓存**：今日实测 cache read 370M，in+out+reasoning 只有 3.98M，差约 100 倍，不能代表真实处理量。
- **前端自行相加**：字段多了以后容易出现口径漂移；`total` 由 store 统一计算并随 JSON 下发。

## 变更记录

| 日期 | 触发 | 改动 |
|---|---|---|
| 2026-11-07 | 用户提出“真实总消耗” | 新建 005；`Usage`/`Summary` 增加 cache_read/cache_write/total；会话表增加总消耗列；排序改用 total |
| 2026-11-07 | 用户反馈“in/out 是 K、总消耗是 M” | 会话表增加 cache 列；总消耗列保留，cache 列悬停显示 read/write |
