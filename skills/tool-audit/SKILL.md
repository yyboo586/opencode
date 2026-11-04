---
name: tool-audit
description: 工具调用审计与规则更新：直接读 opencode.db，统计工具选择、失败、重复、上下文膨胀与用户纠正，产出 AGENTS.md / tool-first 的规则提案。触发：分析工具使用 / 工具调用审计 / 工具选型复盘 / 更新工具规则 / 最近工具用得怎么样。
---

# tool-audit — 工具调用审计与规则更新

> 本 skill 只做「周期审计 + 规则提案」；当前这一步该用哪个工具，见 `tool-first`。
> 数据层是 `~/.config/opencode/lib/opencode_db.py` + `~/.config/opencode/bin/opencode-db`，机制说明见 `~/.config/opencode/docs/tool-audit.md`。
> **只产出提案；用户审核通过后才改 AGENTS.md / tool-first，不自动 commit。**

## 何时用

- 每月一次；或规则改动后 2 周；或用户问“最近工具用得怎么样”。
- 出现症状：上下文爆、edit 失败多、同命令重复、shell 检索多、docker/heredoc/DB 命令反复出错。

不适用：

- 只想看某个会话发生了什么 → 用 `local-session`。
- 正在写代码，要决定这一步用什么工具 → 用 `tool-first`。

## 0. 前置

```bash
~/.config/opencode/bin/opencode-db self-check
```

确认：

- `layout` 与表计数合理（当前：`parts=part`，`session_part=0`，新会话 part 内联在 `session_message.data.content[]`）。
- `sessions` / `tool-calls` 样本能读出来。
- 若 `self-check` 报未知布局，先修数据层，不要继续审计。

确定样本：

- 范围：全部 / 某个 repo / 某日期之后；主会话还是含子会话。
- 代际：v1 / v2 / 混合。
- 只读：不改 DB、不装工具、不改配置。

## 1. 采集

全量或按 repo：

```bash
~/.config/opencode/bin/opencode-db sessions --since 2026-10-01 --top 1 --json > /tmp/opencode/sessions.json
~/.config/opencode/bin/opencode-db tool-calls <session-id> --json > /tmp/opencode/calls.json
```

聚合类分析直接 import 库，避免 CLI 逐个 session 起进程：

```python
from opencode_db import DB

with DB() as db:
    for s in db.iter_sessions(repo="rbiotserver", since=...):
        for call in db.iter_tool_calls(s.id):
            ...
```

- 35 万 part 用生成器流式处理，不要一次性 `list()`。
- 大输出只保留 `output_bytes` + 首行摘要；不要把 `output` 全文留在内存。
- 解析失败看 `db.parse_errors`，不要把坏数据当结论。

## 2. 对比指标

两套基线：2026-10 工具选择统计 + 2026-11 上下文占比。

### 2026-10 基线

| 指标 | 基线 | 看什么 |
|---|---:|---|
| shell 占比 | 50.5% | 是否继续上升 |
| v2 原生 grep | 463 次 | 原生工具是否真被用起来 |
| v2 shell 检索占 shell | 38.8% | 最大可替代项 |
| 宽松可替代 | 34.9% | 直接/管道可替代 |
| edit oldString 失败 | 449 次 | 接口失败 |
| 重复多余 | 1,427 次 / 241 会话 | 模板缺失 |
| peak context p90 | 360K | 输出预算 |

### 2026-11 上下文基线（50 主会话，快照 2026-11-04）

| 指标 | 基线 | 看什么 |
|---|---:|---|
| 工具调用/会话 | 164（中位 113，p90 501） | 调用次数是否下降 |
| 工具输出占可见文本 | 86.6% | 上下文是否仍被工具主导 |
| 工具入参 | 4.0MB（edit 1.44 / write 0.95） | 编辑参数是否膨胀 |
| edit 次数/会话 | 34 | 编辑粒度 |
| 全量 read 占比 | 43.7% | 读取纪律 |
| shell 搜索 vs 原生 grep | 约 2,160 vs 160 | 原生工具是否真被用起来 |
| cache read / 成本 | 14.7 亿 / $9.69 | 回合成本 |

上下文占比口径与脚本见 `docs/tool-audit.md` §7；复跑：

```bash
python3 ~/.config/opencode/skills/tool-audit/scripts/context_share.py --limit 50 --top 10
```

按任务类型分层（迁移 / 部署 / 排障 / 审核 / 问答），避免平均值掩盖差异。

## 3. 失败分类

| 类别 | 例子 | 典型改法 |
|---|---|---|
| 硬失败 | shell exit 126/127/130/137/143 | 前置检查、命令模板 |
| 语义失败 | grep 无匹配、测试红 | 先确认路径/过滤条件 |
| 接口失败 | edit oldString 不匹配、read 文件不存在、webfetch 404 | 先 read/先探测；加更多上下文 |
| 环境失败 | permission denied、docker exec 卡住、heredoc 卡在 `>`、DB 连不上 | 环境前置检查、禁用 heredoc、`docker exec -i` 规则 |
| 用户纠正 | “不对 / 重新 / 我说的是…” | 识别理解偏差，补规则或改流程 |

每个类别统计：次数、涉及会话数、Top 命令、根因、可复现证据。

## 4. 归因

候选原因：

- 规则缺失（AGENTS.md / tool-first 没写）。
- 规则没加载（skill 触发不到）。
- 模板缺失（重复命令、轮询、DB 查询）。
- 工具不可用（版本/路径/权限）。
- 任务本身需要（git、构建、测试、docker、DB 不可替代）。

判定门槛：

- ≥20 次，或 ≥3 个会话，或有明确失败模式；单会话不算证据。
- 先排除“数据/环境问题”，再改规则。
- 不要为一次性场景改全局规则。

## 5. 提案

每条提案固定字段：

| # | 层 | 现状 | 建议 | 证据 | 预期收益 | 成本 | 回滚 |
|---|---|---|---|---|---|---|---|

层分流：

- **AGENTS.md §4**：常驻短规则，只写“该用什么/不该用什么”。
- **tool-first**：决策表、正反例、边界。
- **模板/脚本**：`poll-until`、`build-test`、`db-query` 等固定动作。

附「不建议改」清单：证据不足、收益低、会误伤合法 shell 的项，明确写“不改”。

## 6. 应用

- 先给用户看提案；等明确批准。
- 只改被批准的条目；不顺手改别的规则。
- 不自动 `git add` / `git commit`。
- 约定复跑时间点：2 周后或 N 个会话后；复跑同一指标。

## 7. 报告格式

```text
## 样本
范围 / 会话数 / 时间 / v1-v2 分布

## 指标对比
current vs baseline vs target

## Top 3 偏差
每条：现象、次数、会话数、Top 命令、根因

## 失败模式
按硬失败/接口/环境/用户纠正分类

## 规则提案
表格：层 / 现状 / 建议 / 证据 / 收益 / 成本 / 回滚

## 不建议改
...

## 复跑计划
时间点 + 指标
```

## 8. 反例

- 只看 shell 占比，不看输出字节（现有数据：shell 占比与成本无相关）。
- 为一次性场景改全局规则。
- 没有证据的“感觉”。
- 直接安装工具 / MCP 而不先改规则和模板。
- 自动改 AGENTS.md 不确认。
- 把 `parse_errors` 的坏数据当结论。

## 9. 与其他 skill 的关系

| 工具 | 职责 |
|---|---|
| `tool-first` | 运行时选工具；本 skill 改它的规则 |
| `local-session` | 单会话取证；本 skill 可调用它下钻 |
| `opencode_db.py` / `opencode-db` | 共享数据层，本 skill 的唯一数据入口 |
| `code-review` | 代码审核；与本 skill 无关 |
