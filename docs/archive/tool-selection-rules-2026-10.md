---
type: reference
repo: platform
date: 2026-10-23
---

# 工具选择规则落地说明（2026-10）

> 2026-11-04 归档到全局 docs/archive；现行规则见 `AGENTS.md`、`skills/tool-first`、`skills/tool-audit`。

> 本文记录“为什么改全局 AGENTS、为什么另写 skill、为什么不做 plugin/CLI/MCP”，以及改动后的验证与回滚方式。
> 数据依据：[工具调用分析与专用工具建议](tool-call-analysis-2026-10.md)（767 主会话 / 103,054 次调用 / 2026-10-23 快照）。

## 1. 结论

本次采用 **“全局 AGENTS 短规则 + `tool-first` skill 详细说明 + 执行模板”** 三层落地：

| 层 | 文件 | 作用 |
|---|---|---|
| 常驻规则 | `~/.config/opencode/AGENTS.md` → `### 工具选择（一般约定）` | 每次会话都生效，约束“这一步该用什么工具、输出多大” |
| 按需说明 | `~/.config/opencode/skills/tool-first/SKILL.md` | 命中搜索/读文件/列目录/编辑/重复命令时加载，提供决策表、正反例、边界 |
| 执行模板 | `poll-until` / `build-test` / `db-query` | P1 固定动作，见 [工具执行模板落地说明](tool-execution-templates-2026-10.md) |
| 未做 | plugin / CLI / MCP | 不是当前最优先；见 §4 |

**不采用“只写 skill、不改 AGENTS”**：skill 正文按任务触发加载，不能保证在每次 shell grep 之前都被读到；而本次要修的是“每一步都可能发生”的工具选择行为。

## 2. 数据依据

| 观察 | 数字 | 说明 |
|---|---:|---|
| shell 占比 | 50.3%（51,807 / 103,054） | 不是“越低越好”；shell 与成本无相关（Spearman -0.069） |
| 工具输出 ~ peak context | 0.894 | 真正该控制的是输出体积 |
| v2 原生 grep | 463 次 | 工具有，但用得少 |
| v2 shell 检索 | 3,410 次（占 v2 shell 38.8%） | 88.0% 检索仍走 shell |
| 宽松可替代 | 18,067 次（34.9%） | 直接 6.2% + 管道 28.6% |
| 不可替代 | 24,045 次（46.4%） | git/构建/测试/docker/DB/脚本/服务/容器 |
| 重复多余 | 1,427 次 / 241 会话 | 211 次同一条 mongo 查询、65 次同一条 mongo 查询、62 次同一 grep |
| edit oldString 失败 | 449 次 | 另有 identical 87、多匹配 31 |
| `read` 全量大文件 | 133 次（0.7%） | **不是主要问题**；主要问题是 shell 读代码段 |

结论：

1. 工具有覆盖，问题是“规则没要求用” → 优先改规则，不是装工具。
2. shell 不能一刀切禁止：46.4% 的 shell 是 git/构建/测试/docker/DB/脚本/容器，必须保留。
3. 只改 skill 覆盖不了碎片化调用；只改 AGENTS 又缺少例子和边界 → 两层一起做。

## 3. 为什么是全局 AGENTS

- 767 个会话的 cwd 大多在子仓（`/mnt/d/platform/rbiotserver`、`.../Deployment` 等），不是工作区根；放在 `/mnt/d/platform/AGENTS.md` 不一定能被所有子仓会话读到。
- 全局 `~/.config/opencode/AGENTS.md` 是唯一能覆盖 9 个仓 + 主/子会话的位置；否则要在每个仓复制一份，易漂移。
- 规则本身跨仓通用（检索/读文件/枚举/编辑/输出预算），不依赖某个仓的技术栈。
- 用“一般约定”而不是“强约定”：保留 `grep -c/-l/-o`、awk 聚合、容器/远程、日志流等例外，避免把合法 shell 误伤。

## 4. 备选方案与取舍

| 方案 | 优点 | 问题 | 结论 |
|---|---|---|---|
| 只改全局 AGENTS | 常驻、改动小 | 只有 7 条短规则，缺少正反例/边界 | 作为第一层，保留 |
| 只写 skill | 不占 AGENTS 常驻 token | 触发不稳定；简单会话/子代理容易漏；无法保证每次 grep 前加载 | 不采用 |
| 全局 AGENTS + skill | 常驻短规则 + 按需细节 | 需要维护两处一致性 | **采用** |
| 项目级 AGENTS | 影响面小 | 子仓 cwd 多，覆盖不全；9 仓复制成本高 | 不作为主方案 |
| `tool-guard` plugin（deny） | 强制 | 误报高；会拦合法 `grep -c`/日志/容器命令；当前数据不支持“shell 多=浪费” | 暂不做，P2 warn-only |
| 安装 `fd/yq/xh/difftastic/lnav/...` | 可能更快 | 频次低：jq/yq 12 次、process 30 次、hyperfine 0 次；已有原生工具覆盖 | 不安装 |
| DB MCP | 结构化查询 | 凭据/内网/写权限风险；db 仅 3.9%；先做模板 | P2 评估 |

## 5. 实际改动

### 5.1 全局 AGENTS

位置：`~/.config/opencode/AGENTS.md` → `## 3. 协作规则` → 新增 `### 工具选择（一般约定）`。

内容为 7 条：检索、读文件、枚举、输出预算、编辑、重复命令、保留 shell。只写规则和例外，不写具体仓名/路径/长命令。

### 5.2 新增 skill

位置：`~/.config/opencode/skills/tool-first/SKILL.md`。

内容：何时用、决策表、五条规则、正例/反例、重复命令、与其它 skill 的边界、复跑指标。description 覆盖“搜索/查找/读文件/列目录/改文件/重复执行/工具选择/输出太大”。

### 5.3 未做与已另落地

没有做：

- 没有安装任何 CLI/MCP；
- 没有改 `opencode.jsonc`；
- 没有做 plugin 拦截；
- 没有改项目级 AGENTS。

已另落地（P1）：

- `poll-until` / `build-test` / `db-query` 见 [工具执行模板落地说明](tool-execution-templates-2026-10.md)；其中 `db-query` 只读、`build-test --with-db` 只检查 test-env 状态，均不自动起库。

## 6. 验证

两周后复跑：

```bash
python3 /mnt/d/platform/.opencode/memory/tool-call-audit.py \
  --out /tmp/opencode/audit_after.json \
  --summary /tmp/opencode/audit_after.md
```

对照：

| 指标 | 基线 | 目标 |
|---|---:|---:|
| v2 shell 占比 | 50.5% | ≤45% |
| v2 检索占 shell | 38.8% | ≤30% |
| edit oldString 失败 | 449 | ≤300 |
| 同会话重复多余 | 1,427 | ≤1,000 |
| peak context p90 | 360K | ≤330K |

判断：

- 如果 v2 检索降到 30% 以下，说明 AGENTS 足够，不需要 plugin；
- 如果仍 >35% 且 edit/重复不降，再考虑 `tool-guard` warn-only 或更强约束；
- 如果 shell 下降但上下文没降，重点转到“输出预算”，不是继续压 shell 占比。

## 7. 风险与回滚

| 风险 | 处理 |
|---|---|
| 规则误伤合法 shell（`grep -c`、日志、容器） | AGENTS 最后一条明确“保留 shell”；skill 有例外表 |
| skill 不触发 | AGENTS 短规则仍常驻；description 覆盖高频触发词 |
| 规则与项目级约定冲突 | 项目级优先；全局只写通用行为 |
| 规则膨胀/上下文成本 | 7 条约 200–300 tokens；详细内容放 skill，随时可删 |
| 行为没变化 | 复跑指标；不达标再考虑 plugin，不先装工具 |

回滚：

- 删除 `~/.config/opencode/AGENTS.md` 的 `### 工具选择（一般约定）` 段；
- 删除 `~/.config/opencode/skills/tool-first/` 目录（移到 `/tmp/` 归档，不直接 `rm`）；
- 两处都不影响运行，只是回到改动前行为。

## 8. 维护约定

- 工具选择规则只在 AGENTS 维护一份短版；详细例子在 skill 维护，避免两处复制。
- 报告 `docs/archive/tool-call-analysis-2026-10.md` 是数据依据；规则改动后若指标变化，先更新报告，再同步本说明。
- `poll-until`/`build-test`/`db-query` 已落地，路径与验证见 [工具执行模板落地说明](tool-execution-templates-2026-10.md)；后续调整同步该文，不在本文重复。
