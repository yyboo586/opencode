---
type: reference
repo: platform
date: 2026-10-23
---

# 工具调用分析与专用工具建议（2026-10）

> 2026-11-04 归档到全局 docs/archive；现行规则见 `AGENTS.md`、`skills/tool-first`、`skills/tool-audit`。

> 数据源：本机 session-viewer API（`http://127.0.0.1:7788`），`top=1` 主会话 + `top=0` 子会话；只读聚合，不安装工具、不改配置。
> 样本：**767 个主会话 / 102,526 条消息 / 103,054 次工具调用**（2026-05-28 → 2026-10-23 16:13）；另有 **394 个子会话 / 14,718 次调用**，单列统计、不混入主会话分母。
> 口径：v1 `bash` 与 v2 `shell` 统一记为 shell；`docker exec` / `bash -c` 拆内层命令；`status=completed` 不等于成功，shell 另看 `metadata.exit`。
> 脱敏：命令中的密码、DSN、内网 IP、长 hex 已替换为 `***` / `<ip>` / `<hex>`；报告中不出现完整凭据。

## 1. 结论

### 1.1 一句话结论

**shell 占 50.3%，但 shell 占比与成本无相关（Spearman -0.069）；真正与上下文强相关的是工具输出字节（与 peak context 相关 0.894）。** 因此不建议把“降低 shell 占比”当目标，也不建议为此安装一批 CLI/MCP；优先改规则、命令模板和重复轮询，工具安装只做少量评估。

可替代性要分层看：

| 口径 | 次数 | 占 shell | 说明 |
|---|---:|---:|---|
| 直接可替代 | 3,236 | 6.2% | 单条 `grep`/`cat`/`sed -n`/`ls`/`find`，无管道/重定向 |
| 管道可替代 | 14,831 | 28.6% | `grep ... \| head`、`cat ... \| head` 等，原生工具可完成 |
| 部分可替代 | 9,695 | 18.7% | `grep -c/-l/-o`、`\| awk/sort/uniq`、`ls -la`、`find -exec` 等 |
| 不可替代 | 24,045 | 46.4% | git、构建、测试、docker、DB、脚本、服务、容器/远程 |

**宽松可替代合计 18,067 次（34.9%）**；其中约三分之二集中在 shell 检索，其余在读文件段和目录枚举。

### 1.2 Top 5 shell 过度使用场景

| # | 场景 | 次数 / 占 shell | 可替代性 | 证据 | 判断 |
|---:|---|---:|---|---|---|
| 1 | 用 shell `grep/rg` 做代码/文本检索 | 19,099 / 36.9% | 直接 628 + 管道 11,738 = 64.8%；部分 5,303；不可替代 1,430 | v2 3,410 次（38.8%），原生 grep 仅 463 次 → 88% 检索仍走 shell；`ses_fc785dbab...` 同一条 grep 重复 62 次；`ses_001abddf...` grep 链 27 次 | 最大机会，但要保留 `-c/-l/-o` 和 `\| awk/sort/uniq` 聚合 |
| 2 | 用 `sed -n` / `cat/head/tail` 读代码段 | 8,138 / 15.7% | `sed -n` 88.8%（2,096/2,361）；`cat/head/tail` 35.9%（2,077/5,777） | v2 `sed -n` 805 次、`cat/head/tail` 1,020 次；`ses_eae4b6f7...` 69 次区间读、691 次调用；`sed -n '443,470p' ...` 重复 12 次 | 直接换 `read` + `offset/limit`，比“全量读大文件”更值得做 |
| 3 | 用 `ls/find` 枚举目录 | 3,151 / 6.1% | `ls` 直接 877、部分 1,286；`find` 宽松 650/962（67.6%） | v2 494 次；`ls /mnt/d/platform/Deployment/中央服务器/` 5 次；`find ... -maxdepth 4 \| head -100` | 纯列举换 glob；`ls -la`/`du`/`-exec` 保留 |
| 4 | 重复轮询 / 固定命令反复重跑 | 1,427 次多余重复 / 241 会话 | 不属于“替换工具”，属于模板问题 | 211 次 mongo `findOne`、65 次 mongo `forever.find`、62 次同一 grep；`go build ./... \| head` 系列 175 次；v2 重复 top 11/9/6 | 用 `poll-until` / `build-test` 模板，单次循环、输出收敛 |
| 5 | 通过 `docker exec` 做 DB CLI 查询 | 2,030 / 3.9% | 0（容器内命令）；但可模板化 | `docker exec` 合计 5,199 次；mongo 211+65 次重复；gsql 13 次 | 不建议直接换 MCP；先做 `db-query` 模板，P2 再评估只读 DB MCP |

补充说明：

- **`webfetch` 57% 失败**（414/727），其中 305 次是 `docs.emqx.com/en/emqx/latest/...` 404。不是抓取能力问题，是死链；修链接比换工具有效。
- **`read` 全量大文件不是主要问题**：无 offset/limit 且 >30KB 只有 133 次（0.7%），>50KB 47 次。真正的问题是“用 shell 读代码段”，不是“read 读得太多”。
- **`edit` 失败 515 次（2.8%）**：oldString 不匹配 449、oldString 与 newString 相同 87、多匹配 31。属于行为问题，不是工具缺失。

### 1.3 Top 5 建议

| 优先级 | 建议 | 形态 | 目标 | 预计收益 | 成本 |
|---|---|---|---|---|---|
| P0 | **检索优先**：代码/文本搜索先用原生 `grep`，shell grep 只用于 `-c/-l/-o`、awk/sort 聚合、容器内检索 | AGENTS 规则 + `tool-first` skill | 宽松可替代的 12,366 次检索（v2 2,128 次） | 若一半迁移，减少约 6,000 次 shell（占 shell 11.6%）；v2 减少约 1,000 次（占 v2 shell 12%）；token 收益需 A/B 复测 | 0.5 人日规则 + 1 人日模板 |
| P0 | **精确读段**：用 `read` + `offset/limit` 代替 `sed -n`、`cat/head/tail` 读代码 | AGENTS 规则 | `sed -n` 2,096 次宽松可替代 + `cat/head/tail` 2,077 次 | 减少 2,000+ 次 shell；read 自带行号/offset，避免引号与截断问题 | 0.5 人日 |
| P1 | **枚举用 glob**：纯列目录/找文件名用 `glob`；`ls -la`/`du`/`find -exec` 保留 | AGENTS 规则 | `ls/find` 宽松可替代 1,527 次 | 减少约 1,500 次 shell；v2 约 215 次 | 0.5 人日 |
| P1 | **高频命令模板化**：`poll-until`、`build-test`、`db-query`、`git-review` | command / skill / 脚本 | 1,427 次重复 + 175 次 build 变体 + 211/65 次 DB 轮询 | 重复输出收敛；轮询从 N 次调用变 1 次循环；预计减少 30% 重复输出 | 2 人日 |
| P1 | **edit 前置 read**：编辑前先 read 目标片段；全量替换用 write；失败重试加更多上下文 | AGENTS 规则 | oldString 449 + identical 87 + multiple 31 | 预计减少 30–50% edit 失败（约 180–280 次） | 0.5 人日 |
| P2 | 修 305 个 EMQX 文档死链；评估只读 DB MCP | 文档 / MCP 评估 | webfetch 404；db 2,030 次 | 低风险、局部收益；DB MCP 需先解决凭据/网络/写权限 | 0.5 人日 + 评估 |

### 1.4 不建议安装 / 不建议替换

| 候选 | 证据 | 结论 |
|---|---|---|
| `jq` / `yq` | 12 次（0.02% of shell）；`jq` 已安装 | 不推荐；没有 YAML 处理需求 |
| `xh` / `httpie` | 972 次 curl，其中 391 次 localhost；需鉴权/管道 | 不推荐；curl 是正确工具 |
| `difftastic` | `git diff` 5,147 次中的 diff 1,062 次；无 diff 误读证据 | 可选 P3；先解决“review 时 diff 太长”，不是换 diff 引擎 |
| `lnav` | `docker logs` 303 次；输出 1.1MB，量不大 | 不推荐 |
| `procs` / `ss` | 进程/端口 30 次（0.06%） | 不推荐 |
| `hyperfine` | 0 次基准测试 | 不推荐 |
| `sd` | sed/awk/sort 394 次；`sed -n` 是读段不是替换 | 不推荐 |
| `fd` | `find` 962 次，但 glob 已覆盖 650 次 | 不推荐；原生 glob 足够 |
| filesystem MCP | 原生 read/write/edit/glob 已覆盖 | 不推荐 |
| git MCP | git CLI 5,147 次，无操作缺口 | 不推荐 |
| docker MCP | `docker exec` 5,199 次，CLI 正常 | 不推荐 |
| DB MCP | 2,030 次 DB CLI；211+65 次重复查询 | P2 评估只读、参数化、限行；不作为 P0 |

`rg` 与 `jq` 已安装（`/usr/bin/rg`、`/usr/bin/jq`）；`fd`、`yq`、`xh`、`difft`、`lnav`、`procs`、`hyperfine`、`sd` 未安装。**本报告不执行任何安装。**

## 2. 方法与样本

### 2.1 取数与范围

- 主会话：`/api/sessions?top=1`，767 个（排除当前分析会话）；消息 `/api/sessions/<id>/messages` 分页 200；耗时 46s。
- 子会话：`top=0` 总数减主会话，394 个；只做聚合，不做单会话深挖。
- 时间：2026-05-28 → 2026-10-23 16:13；月度分布：5 月 13 / 6 月 101 / 7 月 174 / 8 月 182 / 9 月 177 / 10 月 120。
- 任务类型按标题 + 首条用户消息关键词分类：问答 313、迁移 107、部署 84、排障 51、审核 51、文档 34、测试 30、开发 19（仅统计 ≥10 次调用的会话）。
- 未闭环：解析四份复盘的 `**未闭环**` 表，按 8 位前缀匹配到会话；命中 82 个（P0 15 / P1 33 / P2 34 / P3 16，可重叠），其中 P0∪P1 = 48 个。

### 2.2 口径

| 指标 | 定义 |
|---|---|
| 调用数 | 消息 `parts` 中 `type=tool` 的数量；`bash` 归一为 `shell` |
| v1 / v2 | v1 = 只有 `bash`；v2 = 只有 `shell`；两者都有 = mixed；都没有 = none |
| 执行耗时 | v2：`completed - ran`；v1：`completed - created`（含排队，报告中分代看） |
| 排队耗时 | v2：`ran - created`；本报告未单独聚合（p50/p95 为执行耗时）；v1 没有 `ran`，耗时含排队 |
| 输出字节 | `state.content` 文本 UTF-8 字节；为空时回退 `metadata.output` |
| 状态失败 | `state.status != completed`；shell 另看 `metadata.exit` |
| 硬失败 | shell exit ∈ {126,127,130,137,143}（命令不存在/权限/中断/超时） |
| 语义失败 | `grep` 无匹配、测试红等 exit=1，不计硬失败 |
| 直接可替代 | 单段、无管道/重定向/heredoc、非容器/远程，且 primary ∈ search/find/read/read_range/fsmeta |
| 管道可替代 | 多段但全部是 search/find/read/read_range/fsmeta/echo；典型 `grep ... \| head` |
| 部分可替代 | `grep -c/-l/-o`、`\| awk/sort/uniq/wc`、`ls -la`、`find -exec` 等，需保留 shell 或损失语义 |
| 重复 | 同一会话内规范化命令完全相同的多余次数（`sum(count-1)`） |
| 重试 | 同一命令失败后再次出现；轮询造成的重复不计入重试 |
| peak context | timeline `input + cache_read + cache_write` 的会话内峰值 |
| 成本 | 会话 `cost`；相关性用 Spearman，仅说明相关，不说明因果 |

### 2.3 20 会话试跑（为什么改用全量）

第一轮用 17 个随机 + 3 个最大会话试跑：20 会话 / 5,358 条消息 / 约 5,300 次调用，取数 0.5s。结果：

- shell 70.4%、edit 12.4%、read 9.9%；
- shell 分类 docker 38.5%、grep 23.3%、cat 6.2%；
- 严格“纯命令”可替代仅 6.6%。

**这个样本严重偏置**：一个 1,403 条消息的性能排查会话贡献 1,322 次 shell，把 docker 拉到 38.5%；全量 docker 只有 3.4%。同时“纯命令”判定过严，把 `grep ... | head`、`sed -n ...` 排除了。

结论：**20 会话只用于校验字段和分类器，不作为结论依据；正式报告用 767 全量聚合 + Top 30/P0-P1/每仓 2 个分层深挖。**

### 2.4 限制

- v1 占 574 个会话，v2 只有 122 个；历史行为会稀释当前问题，报告对 v2 单独给数。
- 子会话 394 个、14,718 次调用未混入主会话；若合并，shell 占比从 50.3% 降到约 48.5%。
- shell 分类是规则+分词启发式；`docker exec`、`bash -c` 已递归拆内层，但复杂引号/heredoc 仍可能误判。
- “可替代”是语法判断，不是语义判断；`grep -c/-l/-o`、awk 聚合、`find -exec` 已归入 partial/no。
- 未闭环标签来自四份复盘的表格，不是代码/任务的最终状态；只能说明“有未闭环记录”。
- 相关性不是因果：shell 占比与成本无相关，不代表“多写 shell 无害”；只说明不能拿占比当效率指标。

## 3. 工具画像总表

### 3.1 全局工具

| 工具 | 次数 | 占比 | 状态失败 | 硬失败 | p50 | p95 | 输出 | 截断率 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| shell | 51,807 | 50.3% | 63 | 122 | 24ms | 6,989ms | 53.4MB | 0.2% |
| read | 18,379 | 17.8% | 216 | 0 | 27ms | 124ms | 77.8MB | 34.8% |
| edit | 18,228 | 17.7% | 515 | 0 | 17ms | 288ms | 2.5MB | 0.0% |
| grep | 3,947 | 3.8% | 41 | 0 | 78ms | 498ms | 8.8MB | 7.1% |
| todowrite | 3,398 | 3.3% | 79 | 0 | 4ms | 9ms | 2.8MB | 0.0% |
| write | 3,102 | 3.0% | 16 | 0 | 21ms | 845ms | 0.8MB | 0.0% |
| question | 1,262 | 1.2% | 85 | 0 | 66s | 783s | 0.4MB | 0.0% |
| glob | 1,042 | 1.0% | 4 | 0 | 91ms | 1,020ms | 0.5MB | 1.2% |
| webfetch | 727 | 0.7% | 414 | 0 | 385ms | 5,783ms | 4.9MB | 4.1% |
| skill | 689 | 0.7% | 4 | 0 | 29ms | 64ms | 5.2MB | 0.0% |
| task | 361 | 0.4% | 26 | 0 | 221s | 957s | 3.2MB | 0.0% |
| subagent | 41 | 0.0% | 0 | 0 | 453s | 1,205s | 0.3MB | 0.0% |
| websearch | 25 | 0.0% | 1 | 0 | 1.6s | 44.7s | 0.3MB | 0.0% |
| execute | 23 | 0.0% | 1 | 0 | 944ms | 30.0s | 26KB | 0.0% |
| invalid | 23 | 0.0% | 0 | 0 | 4ms | 8ms | 33KB | 0.0% |

说明：

- `question` 的 66s p50 是等人，不是工具慢；`task`/`subagent` 是子代理执行，均不应计入工具效率。
- `read` 的 34.8% “截断”表示文件还有更多内容（带 limit/offset 的正常行为），不是输出被截断。
- `webfetch` 56.9% 失败，305 次是 EMQX 文档 404；见 §6。
- `shell` 的 122 次硬失败主要是容器内 `grep`/`gsql` 不存在（exit 127），不是 shell 本身的问题。

### 3.2 按仓

| 仓 | 会话 | 调用 | shell | shell 占比 | 检索占 shell | 直接可替代 | 宽松可替代 |
|---|---:|---:|---:|---:|---:|---:|---:|
| rbiotserver | 188 | 32,350 | 16,080 | 49.7% | 35.3% | 5.4% | 33.3% |
| Practice | 196 | 16,793 | 6,379 | 38.0% | 29.5% | 7.9% | 33.8% |
| rblogserver | 97 | 13,196 | 6,141 | 46.5% | 33.1% | 6.9% | 36.1% |
| Deployment | 100 | 11,047 | 5,195 | 47.0% | 39.0% | 6.5% | 34.6% |
| rbIotDataserver | 36 | 8,436 | 5,253 | **62.3%** | 37.6% | 6.0% | 37.0% |
| root | 33 | 6,103 | 3,767 | 61.7% | **51.1%** | 4.0% | 23.2% |
| rbEdgeServer | 55 | 5,457 | 3,166 | 58.0% | 29.2% | 5.2% | 29.2% |
| rbruleserver | 26 | 4,921 | 3,257 | **66.2%** | 46.4% | 6.4% | **45.9%** |
| Deployment2 | 33 | 4,494 | 2,422 | 53.9% | 45.6% | 10.2% | **51.9%** |
| rb-mqtt-server-page | 3 | 257 | 147 | 57.2% | 29.3% | 2.0% | 31.3% |

读法：

- `rbruleserver` / `rbIotDataserver` shell 占比最高（66.2% / 62.3%），但两者任务多为追踪接入/迁移，shell 有合理性；`Deployment2` 宽松可替代 51.9%，是规则收益最高的仓。
- `root` 检索占 shell 51.1%，但宽松可替代只有 23.2%——大量 shell 是 git/构建/docker/DB，不能只看检索占比。
- `Practice` shell 占比最低（38.0%），因为文档/知识库任务多，读文件多。

### 3.3 v1 / v2 分代

| 代 | 会话 | 调用 | shell | shell 中位占比 | 检索占 shell | 检索宽松可替代 | shell p50 / p95 |
|---|---:|---:|---:|---:|---:|---:|---:|
| v1（`bash`） | 574 | 84,932 | 43,024 | 41.9% | 36.5% | 65.3% | 16ms / 5.9s |
| v2（`shell`） | 122 | 17,390 | 8,783 | **52.7%** | 38.8% | 62.4% | 83ms / 17.0s |
| none | 71 | 732 | 0 | 0% | - | - | - |
| mixed | 0 | 0 | 0 | - | - | - | - |

v2 工具分布（17,390 次，下表列前 10 项）：

| 工具 | 次数 | 占比 |
|---|---:|---:|
| shell | 8,783 | 50.5% |
| edit | 4,675 | 26.9% |
| read | 2,398 | 13.8% |
| write | 534 | 3.1% |
| grep | 463 | 2.7% |
| question | 186 | 1.1% |
| glob | 111 | 0.6% |
| webfetch | 74 | 0.4% |
| skill | 73 | 0.4% |
| subagent | 41 | 0.2% |

v2 shell 分类（8,783 次）：

| 分类 | 次数 | 占 v2 shell | 宽松可替代 |
|---|---:|---:|---:|
| grep/rg | 3,410 | 38.8% | 2,128（62.4%） |
| cat/head/tail | 1,020 | 11.6% | 409（40.1%） |
| git | 846 | 9.6% | 0 |
| sed -n 区间 | 805 | 9.2% | 690（85.7%） |
| 脚本内联 | 504 | 5.7% | 0 |
| 测试 | 374 | 4.3% | 0 |
| docker | 337 | 3.8% | 0 |
| 数据库 CLI | 304 | 3.5% | 0 |
| ls/stat/du | 255 | 2.9% | 70（27.5%） |
| find/fd | 239 | 2.7% | 145（60.7%） |
| 构建 | 196 | 2.2% | 0 |
| curl/wget | 97 | 1.1% | 0 |

v2 可替代总量：direct 579（6.6%）、pipeline 2,863（32.6%）、partial 2,142（24.4%）、no 3,199（36.4%）；**宽松 3,442（39.2%）**。

关键对比：v2 原生 `grep` 只有 463 次，shell 检索 3,410 次 → **88.0% 的检索仍走 shell**。这排除了“工具缺失”，指向规则/提示词。

### 3.4 按 agent / 任务类型

| agent | 会话（≥10 调用） | shell 占比 | shell 中位占比 | 成本合计 |
|---|---:|---:|---:|---:|
| build | 519 | 50.4% | 42.5% | 339.4 |
| plan | 170 | 49.9% | 46.1% | 94.1 |

plan 与 build 的 shell 占比几乎相同；plan 略高，但不构成独立问题。

| 任务类型 | 会话 | 调用 | shell 占比 | 成本 | peak 中位 | 输出中位 |
|---|---:|---:|---:|---:|---:|---:|
| 问答 | 313 | 47,330 | 51.9% | 178.1 | 125K | 196KB |
| 迁移 | 107 | 18,449 | 50.7% | 92.1 | 158K | 200KB |
| 部署 | 84 | 9,957 | 49.0% | 39.6 | 159K | 187KB |
| 排障 | 51 | 6,202 | 50.5% | 21.0 | 115K | 181KB |
| 审核 | 51 | 7,237 | **38.8%** | 62.9 | 163K | 249KB |
| 文档 | 34 | 4,194 | 46.3% | 7.4 | 128K | 195KB |
| 测试 | 30 | 5,467 | 50.5% | 23.9 | 175K | 213KB |
| 开发 | 19 | 3,914 | **58.9%** | 8.7 | 198K | 287KB |

shell 使用不是某一类任务的特例；审核最低（38.8%），开发最高（58.9%）。这说明规则要全局生效，不宜只改某个仓的提示词。

### 3.5 读 / 编辑的异常

| 指标 | v1 | v2 | 合计 | 解读 |
|---|---:|---:|---:|---|
| read 调用 | 15,658 | 2,398 | 18,056 | v2 read 占比 13.8%，低于 v1 18.4% |
| read 带 offset/limit | 6,855 | 1,037 | 7,892 | 约 43.7% 是部分读 |
| 无 offset/limit 且 >30KB | 116 | 14 | 133* | 仅 0.7%，**不是主要问题** |
| >50KB | 39 | 6 | 45 | 低频 |
| edit 调用 | 13,553 | 4,675 | 18,228 | v2 edit 占比 26.9%，明显更高 |
| read（全局 18,379） | 15,658 | 2,398 | 18,056 | 另有 323 次来自 71 个无 shell 会话，未计入 v1/v2 两列 |
| edit 失败 | 395 | 120 | 515 | 2.8% |
| oldString 不匹配 | - | - | 449 | 2.5% of edit |
| oldString 与 newString 相同 | - | - | 87 | 0.5% |
| 多匹配 | - | - | 31 | 0.2% |

v2 edit 占比高、失败率也高，说明“edit 前置 read”在 v2 更值得做；但 515 次失败相对 18,228 次 edit 仍是小比例，不应夸大。

\* `>30KB` 合计 133 次含 3 次来自无 shell 会话；v1/v2 两列只覆盖有 shell 的会话。`read` 总调用 18,379 同理，差额 323 次来自 71 个无 shell 会话。

### 3.6 成本相关性

| 关系 | Spearman | 解读 |
|---|---:|---|
| 工具输出字节 ~ peak context | **0.894** | 输出体积是上下文主因 |
| shell 占比 ~ 成本 | -0.069 | 无相关；不能以“降 shell”为目标 |
| 调用数 ~ 成本 | 0.332 | 弱相关 |
| 输出字节 ~ 成本 | 0.278 | 弱相关 |
| 消息数 ~ 成本 | 0.350 | 弱相关 |

分位：

| 分位 | peak context | 单会话输出 | 成本 |
|---|---:|---:|---:|
| p50 | 143K | 206KB | 0.08 |
| p90 | 360K | 463KB | 1.27 |
| p99 | 618K | 690KB | 10.98 |

结论：**减少“重复输出/无谓输出”比“把 shell 换成原生工具”更能影响上下文**。但原生工具能减少引号/路径/截断类错误，二者不冲突；优先级应是“先规则与模板，再考虑工具”。

### 3.7 子会话（394 个，单列）

子会话（`top=0` 减主会话）不混入主会话分母，单独看画像：

| 指标 | 数值 |
|---|---:|
| 子会话 | 394 |
| 调用 | 14,718 |
| shell | 5,303（36.0%） |
| read | 6,784（46.1%） |
| grep | 1,538（10.4%） |
| glob | 819（5.6%） |
| edit | 59（0.4%） |
| write | 49（0.3%） |

子会话 shell 分类：search 1,813、git 1,456、read 408、read_range 377、fsmeta 316、script 294、find 181、textproc 145。

差异：子会话明显更“读/搜”，shell 只有 36.0%（主会话 50.3%），edit 只有 0.4%。因此：

- 主会话的“shell 50.3%”不能直接套到子代理；
- 子代理更适合用原生 read/grep/glob，规则应同时约束主/子会话；
- 若把子会话并入总量，shell 占比约 **48.5%**（57,110 / 117,772），不是 50.3%。

子会话调用数 top 5：`ses_f7f7c97d...` 249、`ses_f6b24e5a...` 155、`ses_054a8e91...` 145、`ses_09639dd7...` 134、`ses_ed13af06...` 125（多为 review/explore 子代理）。

## 4. shell 命令分类

### 4.1 分类总表

| 分类 | 次数 | 占 shell | exit≠0 | 输出 | direct | pipeline | partial | 不替代 | 建议 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| grep/rg | 19,099 | 36.9% | 815 | 19.8MB | 628 | 11,738 | 5,303 | 1,430 | 规则优先；保留 `-c/-l/-o`/awk |
| cat/head/tail | 5,777 | 11.2% | 159 | 7.4MB | 346 | 1,731 | 2,612 | 1,088 | 读代码段换 read；日志/tail -f 保留 |
| git | 5,147 | 9.9% | 130 | 8.9MB | 0 | 0 | 0 | 5,147 | 必须 shell |
| 测试 | 3,070 | 5.9% | 56 | 1.7MB | 0 | 0 | 0 | 3,070 | 必须 shell |
| 构建 | 2,540 | 4.9% | 130 | 0.8MB | 0 | 0 | 0 | 2,540 | 必须 shell |
| sed -n 区间 | 2,361 | 4.6% | 25 | 5.4MB | 1,362 | 734 | 255 | 10 | 换 read offset/limit |
| 脚本内联 | 2,322 | 4.5% | 192 | 2.8MB | 0 | 0 | 0 | 2,322 | 保留；常用片段模板化 |
| ls/stat/du | 2,189 | 4.2% | 145 | 1.0MB | 877 | 0 | 1,286 | 26 | 纯 ls 换 glob；`ls -la`/du 保留 |
| 数据库 CLI | 2,030 | 3.9% | 93 | 709KB | 0 | 0 | 0 | 2,030 | 保留；模板/MCP 评估 |
| docker | 1,777 | 3.4% | 108 | 1.1MB | 0 | 0 | 0 | 1,777 | 必须 shell |
| 其他 | 1,133 | 2.2% | 116 | 1.1MB | 0 | 0 | 0 | 1,133 | 逐项看 |
| curl/wget | 972 | 1.9% | 45 | 556KB | 0 | 0 | 0 | 972 | 保留；本地 API 调试 |
| find/fd | 962 | 1.9% | 32 | 977KB | 22 | 628 | 228 | 84 | 纯文件名换 glob |
| lint | 760 | 1.5% | 20 | 226KB | 0 | 0 | 0 | 760 | 必须 shell |
| 文件操作 | 465 | 0.9% | 25 | 179KB | 0 | 0 | 0 | 465 | 保留；批量操作用 shell |
| echo/printf | 425 | 0.8% | 27 | 439KB | 0 | 0 | 0 | 425 | 保留 |
| sed/awk/sort | 394 | 0.8% | 10 | 229KB | 0 | 0 | 0 | 394 | 聚合保留；替换另有 edit |
| 格式化 | 199 | 0.4% | 2 | 70KB | 0 | 0 | 0 | 199 | 保留 |
| 系统信息 | 42 | 0.1% | 0 | 3KB | 0 | 0 | 0 | 42 | 保留 |
| sed -i 改文件 | 31 | 0.1% | 1 | 3KB | 0 | 0 | 0 | 31 | 可用 edit 替代，但量小 |
| 进程/端口 | 30 | 0.1% | 0 | 5KB | 0 | 0 | 0 | 30 | 保留 |
| cd | 29 | 0.1% | 2 | 26KB | 0 | 0 | 0 | 29 | 多为空/组合命令，忽略 |
| sleep | 18 | 0.0% | 1 | 4KB | 0 | 0 | 0 | 18 | 轮询模板化 |
| 服务管理 | 12 | 0.0% | 1 | 9KB | 0 | 0 | 0 | 12 | 保留 |
| jq/yq | 12 | 0.0% | 0 | 22KB | 1 | 0 | 11 | 0 | 不推荐安装 |
| 校验和 | 8 | 0.0% | 1 | 2KB | 0 | 0 | 0 | 8 | 保留 |
| ssh/scp | 2 | 0.0% | 2 | 0KB | 0 | 0 | 0 | 2 | 保留 |
| 包管理 | 1 | 0.0% | 0 | 0KB | 0 | 0 | 0 | 1 | 保留 |

合计：direct 3,236、pipeline 14,831、partial 9,695、no 24,045；宽松 18,067（34.9%）。

### 4.2 检索参数画像

shell 检索 19,099 次，参数出现次数（一次调用可带多个参数）：

| 参数/形态 | 次数 | 占检索 | 含义 |
|---|---:|---:|---|
| `-r` / `-rn` 递归 | 11,291 | 59.1% | 原生 grep 也支持递归路径 |
| `-E` 扩展正则 | 4,294 | 22.5% | ripgrep 默认支持正则，但语法有差异 |
| `-c` 计数 | 3,655 | 19.1% | 原生 grep 不直接给计数 → partial |
| `-l` 只列文件 | 2,912 | 15.2% | 原生 grep 不直接给文件清单 → partial |
| `--include` | 2,866 | 15.0% | 原生 grep 有 include 参数 |
| `-i` 忽略大小写 | 2,092 | 11.0% | 原生 grep 支持 |
| `-o` 只输出匹配 | 1,434 | 7.5% | 原生 grep 不直接支持 → partial |
| `-A/-B/-C` 上下文 | 935 | 4.9% | 原生 grep 支持 context？需按当前工具版本确认 |
| 管道 `\| head` | 12,540 | 65.7% | 原生 grep 自带截断，head 可省 |
| 链式 `&&` / `;` | 14,023 | 73.4% | 多步检索/输出拼接，需保留 |
| 管道 `\| awk/sort/uniq` | 1,604 | 8.4% | 聚合，保留 shell |

**判断**：不能把 19,099 次全部算作“可替换”。`-c/-l/-o` 合计约 8,000 次（去重后约 5,303 次 partial），这些是聚合/计数需求；真正适合原生 grep 的是“递归 + 管道 head”的 11,738 次 pipeline + 628 次 direct。

### 4.3 高频命令（脱敏）

| 次数 | 命令 |
|---:|---|
| 211 | `docker exec mongo mongo --quiet --eval "db.getSiblingDB('rbiot').tsl.findOne({productid:'<uuid>', isactive:true}, {_id:…` |
| 65 | `docker exec mongo mongo -u test_user -p '***' --authenticationDatabase rbiot rbiot --quiet --eval 'db.forever.find({}, {device_name:1, device_number:…` |
| 62 | `grep -E '^[0-9]+\. .*\[field\]' /mnt/d/platform/rbiotserver/data/dual-compare/reports/report_20260825_183842.md \| grep -oP '\[field\] root\[[a-f0-9-]…` |
| 36 | `git diff --cached --stat \| awk '{print $1}' \| grep -oE '^[a-z/]+' \| sort \| uniq -c \| sort -rn \| head -15` |
| 33 | `go build ./... 2>&1 \| head -10` |
| 31 | `ls /mnt/d/platform/` |
| 29 | `go build ./... 2>&1 \| head -20` |
| 27 | `grep -rn "RENAME COLUMN\|CHANGE COLUMN" internal/data/executor/*.go 2>/dev/null \| head -5; echo "---"; grep -rn "5.7\|8.0" .opencode/memory/db-abstra…` |
| 25 | `git diff --cached --stat` |
| 23 | `go build ./... 2>&1 \| head -30` |
| 23 | `grep -c '<hex>' /mnt/d/platform/test-data/bypass-record/*.jsonl 2>/dev/null \| awk -F: '$2>0' \| head -3; echo "---done---"` |
| 23 | `grep -E '^[0-9]+\. .*\[field\]' /mnt/d/platform/rbiotserver/data/dual-compare/reports/report_20260825_183842.md \| grep 'LastDataMap' \| grep -oP 'root…` |
| 22 | `awk '/^## 归一化消除明细/{exit} /^[0-9]+\. .*\[field\]/{print}' /mnt/d/platform/rbiotserver/data/dual-compare/reports/report_20260825_183842.md \| grep -oP '…` |
| 21 | `go build ./... && echo "BUILD OK"` |
| 18 | `go build ./... 2>&1` |
| 18 | `grep -n "QueryRow\|Query(" /mnt/d/platform/Practice/06-数据库/benchmark/executor/upsert_integration_test.go \| head` |
| 17 | `openspec list --json` |
| 16 | `go build ./...` |
| 15 | `git diff --stat` |
| 14 | `grep -rn "web_search\|web_fetch\|browser" /home/yyboo/.config/opencode/skills/web-tools-guide/SKILL.md \| grep -v "opencli" \| grep -v "^3:" \| grep -v …` |
| 13 | `docker exec -u omm opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -d test_db_pg -c 'SELECT pg_current_xlog…` |
| 12 | `git status` |
| 12 | `sed -n '443,470p' internal/dataserver/data/repair_agg_data_test.go; echo "===507-530==="; sed -n '507,530p' internal/dataserver/data/repair_agg_data…` |
| 12 | `grep -rn "Query()\|QueryRow()" /mnt/d/platform/Practice/06-数据库/benchmark/rowstore/upsert_correctness_test.go \| head; echo "---upsert_correctness 中 Qu…` |
| 11 | `node -e " const { JSDOM } = require('/tmp/opencode/mermaid-verify/node_modules/jsdom'); ...` |

### 4.4 可替代性的边界

**可以直接替换**：

- `grep -rn "pattern" path \| head -20` → 原生 `grep`（pattern/path/include）；head 可由工具截断。
- `sed -n '140,170p' file` → `read(file, offset=140, limit=31)`。
- `cat file` / `head -50 file` / `tail -30 file` → `read`。
- `ls dir` / `find dir -name "*.go"` → `glob`。
- `jq` 读取单文件 → `read`（但 jq 是查询，12 次，忽略）。

**不能直接替换**：

- `grep -c`、`grep -l`、`grep -o`：计数/文件清单/只匹配片段，原生 grep 不直接给。
- `grep ... \| awk/sort/uniq/wc/cut/tr`：聚合，必须 shell。
- `find -exec`、`-mtime`、`-size`、`-delete`：glob 不覆盖。
- `ls -la`、`du`、`df`、`stat`：需要元数据，glob 不覆盖。
- `tail -f`、`docker logs -f`：流式日志，必须 shell。
- `sed -i`、`cat > file`、`tee`：写文件，应该用 `edit`/`write`，但只有 31 次 `sed -i`，量小。
- 容器内命令（`docker exec`）、远程命令（ssh）：原生工具访问不到容器/远端文件系统。
- 管道聚合、脚本内联、构建/测试/git/docker/DB/服务：保留 shell。

## 5. 任务级深挖

### 5.1 Top 30 shell 会话

按 shell 调用数排序；`严格替代` 是 direct/shell，`重复` 是同会话多余重复次数，`未闭环` 来自四份复盘。

| # | 会话 | 仓 | 任务 | 调用 | shell | 检索 | 严格替代 | 重复 | edit 失败 | 输出 | 未闭环 | 标题 |
|---:|---|---|---|---:|---:|---:|---:|---:|---:|---:|---|---|
| 1 | ses_f4c00c269ffe | root | 问答 | 1401 | 94.4% | 1075 | 0.0% | 8 | 0 | 355KB | P2 | 本地边缘服务器性能阻塞点探究 |
| 2 | ses_f4211d729ffe | rbEdgeServer | 开发 | 844 | 80.6% | 205 | 3.1% | 5 | 3 | 533KB | - | rbEdge 链路追踪接入 |
| 3 | ses_fbeba960effe | rbiotserver | 问答 | 651 | 79.6% | 247 | 5.4% | 4 | 1 | 604KB | - | replay-verify 使用 20260826_175445 … |
| 4 | ses_0063450e4ffe | rbiotserver | 问答 | 662 | 72.1% | 175 | 3.4% | 3 | 3 | 673KB | - | 分析工作区 pass 目录的用途与用法 |
| 5 | ses_fe81a8d56ffe | rbiotserver | 测试 | 643 | 69.4% | 142 | 4.3% | 3 | 2 | 687KB | - | Phase 2验证：MQTT重放与bypass方案对比 |
| 6 | ses_fb4ae409affe | rbIotDataserver | 问答 | 573 | 73.5% | 157 | 6.2% | 2 | 3 | 464KB | P1 | 仓库用途了解 |
| 7 | ses_f3cddacdeffe | rbruleserver | 问答 | 578 | 72.0% | 126 | 3.6% | 2 | 2 | 463KB | - | Verify change against spec artifa… |
| 8 | ses_fcebe2363ffe | rbiotserver | 迁移 | 634 | 64.7% | 132 | 4.9% | 15 | 0 | 689KB | - | rbiotserver Mongo→openGauss迁移问题 |
| 9 | ses_f2d60b960ffe | rbEdgeServer | 问答 | 426 | 94.4% | 27 | 1.0% | 7 | 1 | 213KB | - | 回退 go.mod Go版本到1.22 |
| 10 | ses_f9f5df589ffe | rbIotDataserver | 问答 | 561 | 70.2% | 87 | 5.1% | 80 | 3 | 569KB | - | Executor QueryBuilder Inner Join … |
| 11 | ses_f5c5d2119ffe | Deployment | 问答 | 516 | 75.8% | 153 | 3.6% | 0 | 2 | 437KB | - | 补全 arm 目录组织结构 |
| 12 | ses_fb91a5dc4ffe | rbiotserver | 排障 | 525 | 70.7% | 93 | 3.0% | 0 | 5 | 426KB | - | debug-tsl-specs-nondeterminism.md… |
| 13 | ses_f432640e7ffe | rbruleserver | 问答 | 411 | 89.1% | 164 | 6.8% | 0 | 0 | 402KB | P2 | SendDeviceData链路追踪分析与其它API推广方案 |
| 14 | ses_f9e79edd4ffe | rbIotDataserver | 排障 | 529 | 67.9% | 114 | 8.9% | 3 | 6 | 474KB | - | 阶段三流程阻塞排查 |
| 15 | ses_ee5e6cf8dffe | root | 问答 | 535 | 65.4% | 114 | 7.4% | 2 | 4 | 628KB | - | executor 各仓库 TDSQL 适配方案 |
| 16 | ses_fb3e6fcc6ffe | rbiotserver | 迁移 | 488 | 71.7% | 102 | 5.7% | 3 | 6 | 331KB | - | 检查仓库改动以跑通 ETL 流程 |
| 17 | ses_f759fbad8ffe | rblogserver | 测试 | 480 | 72.3% | 137 | 9.5% | 3 | 0 | 456KB | - | PostTrace API 驱动的测试进度控制 |
| 18 | ses_016c5af8effe | rbiotserver | 问答 | 570 | 60.0% | 161 | 5.8% | 6 | 3 | 611KB | - | OpenSpec explore mode overview |
| 19 | ses_fc785dbabffe | rbiotserver | 迁移 | 403 | 84.6% | 174 | 1.2% | 107 | 0 | 539KB | - | Mongo→openGauss 迁移接口返回值对比 |
| 20 | ses_001a6206fffe | rbiotserver | 问答 | 362 | 93.1% | 11 | 0.6% | 216 | 0 | 151KB | - | 本地生产 verify 对比分析 |
| 21 | ses_fcd8a3173ffe | rbiotserver | 迁移 | 469 | 70.8% | 173 | 9.0% | 12 | 2 | 627KB | - | Mongo→openGauss迁移验证重跑 |
| 22 | ses_fec2ca239ffe | rbiotserver | 问答 | 567 | 56.8% | 97 | 2.2% | 7 | 2 | 572KB | - | dual-compare 任务进度分析 |
| 23 | ses_faaaed0bbffe | rbIotDataserver | 问答 | 428 | 72.9% | 88 | 9.3% | 2 | 1 | 436KB | - | 数据模型与接口定义的pkg归属 |
| 24 | ses_fed1cfde1ffe | rbiotserver | 迁移 | 448 | 68.8% | 199 | 4.2% | 11 | 2 | 671KB | - | 字段映射速查是否包含于迁移方案分析 |
| 25 | ses_eae4b6f7fffe | Deployment2 | 问答 | 691 | 44.1% | 136 | 14.1% | 11 | 2 | 1154KB | - | Deployment2仓库逻辑分析与待处理事项 |
| 26 | ses_f3de80848ffe | rbEdgeServer | 问答 | 415 | 73.3% | 126 | 11.2% | 4 | 4 | 405KB | - | Implementing OpenSpec change tasks |
| 27 | ses_fc452510fffe | rbiotserver | 迁移 | 550 | 55.1% | 127 | 11.2% | 3 | 9 | 629KB | - | Mongo到openGauss迁移 |
| 28 | ses_ffbfbad4dffe | rbiotserver | 问答 | 435 | 69.4% | 106 | 3.6% | 3 | 1 | 672KB | - | Verify命令数据分析计划讨论 |
| 29 | ses_076cd040fffe | rbiotserver | 迁移 | 730 | 40.5% | 131 | 9.8% | 45 | 4 | 614KB | - | Trunch2a实施mongo转og |
| 30 | ses_f95b0ba7fffe | rblogserver | 问答 | 419 | 69.9% | 70 | 8.9% | 0 | 2 | 265KB | - | rblogserver与rbEdgeServer build.sh… |

读法：

- Top 30 里 21 个 shell 占比 >65%，但“严格可替代”普遍 <10%——这些大会话的 shell 主要是 docker/DB/构建/测试/容器内命令，**不能按“shell 多”直接判定浪费**。
- 真正异常的是重复：`ses_001a6206...` 216 次、`ses_fc785dbab...` 107 次、`ses_f9f5df589...` 80 次、`ses_076cd040...` 45 次。重复比占比更能说明问题。
- `ses_f4c00c...` 1,401 次调用、94.4% shell，是性能排查；shell 合理，但指标轮询应循环化。

### 5.2 P0/P1 相关会话（48 个）

P0 15 + P1 33，去重 48；来自四份复盘的“未闭环”表。`严格替代` 是 direct/shell，不能理解为“应该全部替换”。

| 优先级 | 会话 | 仓 | 任务 | 调用 | shell | 检索 | 严格替代 | 重复 | 输出 | 标题 |
|---|---|---|---|---:|---:|---:|---:|---:|---:|---|
| P0 | ses_ea239ebe2ffe | Practice | 部署 | 391 | 51.7% | 37 | 5.4% | 1 | 388KB | 成都银行dev部署：看懂AGENT与大模型交互 |
| P0 | ses_ed5e2b912ffe | Deployment | 部署 | 204 | 75.0% | 75 | 4.6% | 0 | 191KB | 中央服务器1.7.0-成都银行0.121板测第4轮重装验证 |
| P0 | ses_ed68fd8a8ffe | Deployment | 部署 | 201 | 59.2% | 49 | 14.3% | 0 | 237KB | 中央服务器1.7.0打包部署测试 |
| P0 | ses_f323ef970ffe | rbEdgeServer | 问答 | 229 | 43.7% | 36 | 6.0% | 2 | 349KB | Apply add-logevent-reporting opsx c… |
| P0 | ses_ed2657911ffe | Deployment | 部署 | 193 | 47.2% | 52 | 7.7% | 1 | 249KB | power meter安装脚本INSTALL_DIR未指定 |
| P0 | ses_ed02cfb0cffe | Deployment | 部署 | 112 | 75.0% | 30 | 6.0% | 0 | 207KB | rbIotData 新构建更新至中央服务器 1.7.0 |
| P0 | ses_ea25434c4ffe | Deployment2 | 部署 | 150 | 53.3% | 43 | 8.8% | 0 | 278KB | 成都银行dev部署问题与解决进展梳理 |
| P0 | ses_e9d580d9affe | Deployment2 | 问答 | 437 | 17.8% | 43 | 37.2% | 0 | 237KB | NACOS_LOGROTATE_CHECK_README 网点信息记录 |
| P0 | ses_eccbc223fffe | Deployment | 部署 | 124 | 60.5% | 23 | 2.7% | 0 | 175KB | 中央服务器1.7.0 SSO逻辑分析及本地模拟测试 |
| P0 | ses_ed1367fb4ffe | rbEdgeServer | 问答 | 156 | 43.6% | 12 | 2.9% | 0 | 229KB | rbEdge 引用 visualdevice tsl 方式调整 |
| P0 | ses_e9e8be441ffe | Deployment2 | 部署 | 125 | 53.6% | 36 | 9.0% | 0 | 125KB | 成都银行dev部署问题及未处理项分析 |
| P0 | ses_edabd8d1affe | Deployment | 部署 | 116 | 57.8% | 19 | 0.0% | 0 | 353KB | 中央服务器 1.7.0 手动部署与外置 Redis 配置 |
| P0 | ses_e9ccad6b9ffe | Deployment | 问答 | 159 | 38.4% | 33 | 6.6% | 0 | 220KB | SITE_RECORDS 目录作用 |
| P0 | ses_f3280b7c3ffe | rbEdgeServer | 问答 | 128 | 41.4% | 22 | 3.8% | 0 | 277KB | run-local.sh启动前播种nacos配置 |
| P0 | ses_eccffe742ffe | Deployment | 部署 | 98 | 44.9% | 22 | 6.8% | 0 | 193KB | 中央服务器 1.7.0 部署包的 TDSQL 适配进度 |
| P1 | ses_fb4ae409affe | rbIotDataserver | 问答 | 573 | 73.5% | 157 | 6.2% | 2 | 464KB | 仓库用途了解 |
| P1 | ses_f9a0d42ebffe | rbIotDataserver | 问答 | 392 | 74.7% | 185 | 4.4% | 2 | 337KB | local-run.md 配置章节字段说明优化 |
| P1 | ses_fe84bb15bffe | Practice | 问答 | 398 | 57.0% | 159 | 7.9% | 2 | 585KB | executor跨仓库无缝替换可行性 |
| P1 | ses_f99bd0dc3ffe | Practice | 迁移 | 441 | 48.1% | 50 | 6.6% | 8 | 514KB | openGauss autovacuum 写满磁盘致超时 |
| P1 | ses_f756cdb87ffe | rbIotDataserver | 排障 | 240 | 62.1% | 53 | 5.4% | 1 | 408KB | tracking 目录未处理问题排查 |
| P1 | ses_f33a21b69ffe | root | 审核 | 239 | 61.9% | 90 | 5.4% | 2 | 363KB | 三仓库链路追踪代码审核分析 |
| P1 | ses_f9eb49b14ffe | rbIotDataserver | 文档 | 205 | 70.2% | 63 | 11.1% | 0 | 279KB | MEMORY.md 文档改进 |
| P1 | ses_ed13de258ffe | rblogserver | 审核 | 348 | 38.5% | 26 | 3.7% | 1 | 504KB | 代码审核：超时503改504与rbstorage切换 |
| P1 | ses_ea8cb2b25ffe | Deployment2 | 问答 | 137 | 94.9% | 81 | 10.8% | 0 | 218KB | 检查三个仓库的日志轮转配置与磁盘占用风险 |
| P1 | ses_f42b1deabffe | rblogserver | 问答 | 201 | 62.2% | 43 | 4.8% | 0 | 250KB | autovacuum task timeout |
| P1 | ses_ee6b8b56affe | root | 迁移 | 229 | 53.3% | 37 | 7.4% | 0 | 456KB | 更新test-env至openGauss 7.0.0 LTS并运行ex… |
| P1 | ses_edc20d401ffe | Deployment | 部署 | 302 | 38.7% | 58 | 3.4% | 0 | 363KB | 1.7.0 Nacos 外置部署改造分析 |
| P1 | ses_048b4d8a0ffe | rbEdgeServer | 部署 | 242 | 46.3% | 48 | 2.7% | 0 | 375KB | 服务部署后性能排查方法 |
| P1 | ses_e99abd923ffe | Deployment | 排障 | 281 | 38.4% | 35 | 7.4% | 0 | 480KB | 排查 docs 中待处理的问题网点 |
| P1 | ses_ed0cb02b3ffe | rbiotserver | 审核 | 137 | 67.2% | 27 | 9.8% | 0 | 213KB | Git暂存区改动审核标准制定 |
| P1 | ses_ed09787ddffe | rbIotDataserver | 审核 | 150 | 60.0% | 11 | 3.3% | 0 | 238KB | 如何为大量暂存区修改制定代码审核标准 |
| P1 | ses_f194d322bffe | rblogserver | 问答 | 159 | 51.6% | 44 | 4.9% | 0 | 369KB | 解析 /query/log/trace/slowest 慢链路 |
| P1 | ses_f3ccf3d39ffe | rblogserver | 问答 | 135 | 51.9% | 27 | 4.3% | 0 | 171KB | deploy-prep.md 更新与移入 memory 目录 |
| P1 | ses_f2dee6e31ffe | root | 问答 | 61 | 96.7% | 23 | 16.9% | 0 | 137KB | 链路追踪 span 业务含义难以理解 |
| P1 | ses_ecbd0065fffe | root | 问答 | 113 | 44.2% | 24 | 6.0% | 0 | 417KB | 边缘服务器磁盘满：Deployment Practice仓库记录查询 |
| P1 | ses_eccfadd82ffe | Deployment | 部署 | 55 | 83.6% | 2 | 2.2% | 0 | 76KB | 部署包 Git 追踪与忽略规则写入 AGENTS.md |
| P1 | ses_f1a3a7a5affe | rblogserver | 问答 | 85 | 54.1% | 11 | 0.0% | 0 | 242KB | /query/log/trace/slowest 503 timeou… |
| P1 | ses_f3297fff5ffe | Practice | 测试 | 92 | 48.9% | 2 | 0.0% | 0 | 214KB | 门禁测试体系任务进度查询 |
| P1 | ses_ed68d33c0ffe | Practice | 迁移 | 72 | 52.8% | 22 | 2.6% | 0 | 135KB | 评估仓库 executor 迁移至 platform/Executor… |
| P1 | ses_ea8d4d38cffe | Deployment2 | 部署 | 56 | 51.8% | 21 | 10.3% | 0 | 150KB | 精简成都银行现场部署 tracking 文档，保留校验清单与现场补验清单 |
| P1 | ses_ea916e070ffe | Deployment2 | 部署 | 51 | 52.9% | 12 | 29.6% | 0 | 88KB | 中央服务器1.7.0容器--user适配与README遗漏 |
| P1 | ses_edc6c208dffe | rbiotserver | 部署 | 29 | 69.0% | 3 | 0.0% | 0 | 45KB | AnolisOS 镜像构建超时原因分析 |
| P1 | ses_f1533c319ffe | rblogserver | 文档 | 38 | 52.6% | 14 | 5.0% | 0 | 81KB | 删除已处理 analysis-trace-span 跟踪文档 |
| P1 | ses_fbf487c7cffe | Practice | 迁移 | 53 | 26.4% | 5 | 7.1% | 0 | 114KB | openGauss写入超时日志排查 |
| P1 | ses_f9a029e4fffe | Practice | 迁移 | 53 | 24.5% | 5 | 0.0% | 0 | 127KB | openGauss 写入超时与日志旋转排查 |
| P1 | ses_f2d64c174ffe | root | 排障 | 27 | 22.2% | 0 | 16.7% | 0 | 110KB | Trace接口resource_id为空及不一致问题 |
| P1 | ses_f38c7ab39ffe | rblogserver | 问答 | 23 | 26.1% | 4 | 0.0% | 0 | 141KB | ListSlowestTraces 接口扩展评估 |
| P1 | ses_f32974820ffe | rblogserver | 排障 | 21 | 0.0% | 0 | 0.0% | 0 | 108KB | 查询失败 trace 接口设计 |

P0/P1 画像与其余会话的差异（仅 ≥10 调用）：

| 组 | 会话 | shell 占比 | 检索占 shell | 输出中位 | peak 中位 |
|---|---:|---:|---:|---:|---:|
| 有未闭环记录（P0–P3） | 80 | 59.3% | 45.6% | 238KB | 181K |
| 其余 | 609 | 48.8% | 35.1% | 199KB | 136K |

这是相关性：P0/P1 任务更难，shell/检索/输出天然更多；不能倒推“shell 多导致未闭环”。

### 5.3 八个案例（步骤 → 工具 → 状态 → 耗时 → 结果）

#### 案例 1：重复轮询最多 — `ses_001a6206fffepJ3oDSPbvgd7xm`

- 仓/任务/agent：rbiotserver / 问答 / plan
- 调用 362；shell 337（93.1%）；重复 216；输出 151KB
- 标题：本地生产 verify 对比分析
- 重复：`docker exec mongo ... tsl.findOne({productid:...})` ×211；两条 gsql 各 ×2

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 1 | 0 | glob | completed | 260ms | 0KB | No files found |
| 2 | 0 | read | completed | 103ms | 12KB | `cmd/verify/README.md` |
| 4 | 0 | grep | completed | 227ms | 10KB | 命中 100 条（更多可用） |
| 7 | 0 | grep | completed | 563ms | 0KB | No files found |
| 22 | 0 | shell | completed | 916ms | 0KB | `ls cmd/migrator/; find ... *.dump` |
| 23 | 0 | shell | completed | 229ms | 0KB | `grep -rn "cf4022ee\|红外遥控" ...` exit=1 |
| 98 | 0 | shell | completed | 6ms | 0KB | mongo `tsl.findOne`（211 次之一） |

**结论**：211 次同一条 mongo 查询是轮询，不是检索；`docker exec` 本身必须保留 shell。应改成 `poll-until`（一次 shell 循环、只输出最终状态），而不是换 MCP。

#### 案例 2：shell 检索最多 — `ses_f4c00c269ffeBi0uQu6x3DcMXz`

- 仓/任务/agent：root / 问答 / build
- 调用 1,401；shell 1,322（94.4%）；检索 1,075；重复 8；输出 355KB
- 标题：本地边缘服务器性能阻塞点探究

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 1 | 0 | read | completed | 19ms | 3KB | 全局 README |
| 40 | 2 | shell | completed/1 | 910ms | 0KB | `go build && go vet && go test ... \| tail -5`，vet 失败 |
| 50 | 2 | shell | completed/1 | 655ms | 0KB | `go vet && go test`，测试失败 |
| 88 | 2 | shell | completed | 109ms | 19KB | `docker logs emqx \| tail -30 \| head -25` |
| 133 | 2 | shell | completed/1 | 1.0s | 0KB | `mosquitto_pub ... && docker exec emqx ... metrics` |
| 173 | 2 | shell | completed/1 | 3.3s | 0KB | metrics + gsql 组合，exit=1 |
| 187 | 2 | shell | completed/1 | 7.0s | 0KB | `emqx eval ... \| grep`，exit=1 |
| 226 | 2 | shell | completed | 995ms | 0KB | metrics grep，no output |

**结论**：性能排查的 shell 是合理的，严格可替代 0.0%（大量 docker/emqx/gsql）；问题是多步探测反复构造长命令、失败后继续拼。应把“发消息 → 查 metrics → 查 DB”封装成一次探测脚本，失败即停。

#### 案例 3：sed -n 区间读最多 — `ses_eae4b6f7fffeBj7NqE2XyHK4pq`

- 仓/任务/agent：Deployment2 / 问答 / build
- 调用 691；shell 305（44.1%）；检索 136；区间读 69；输出 1,154KB
- 标题：Deployment2仓库逻辑分析与待处理事项

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 3 | 0 | shell | error | 8.9s | 0KB | `git status ...; git branch; git log; du` 中断 |
| 7 | 1 | read | completed | 20ms | 32KB | `sh/common.sh`，1–551 行 |
| 8 | 1 | read | completed | 36ms | 37KB | `README.md`，1–260 行 |
| 51 | 5 | edit | error | 22ms | 0KB | `install.sh` oldString 不匹配 |
| 101 | 6 | shell | completed | 36.9s | 2KB | `grep -rnE '9021\|25100\|25500\|passvport\|PORT_FTP' .opencode \| head -40` |
| 143 | 8 | shell | completed | 9.0s | 50KB | 同类 grep，输出 50KB |
| 174 | 8 | shell | completed | 86.9s | 0KB | `docker run ...` |
| 186 | 10 | shell | completed | 120.0s | 0KB | `zipgrep ... images/v1.84.81.zip \| head -60`，超时/无输出 |
| 366 | 26 | edit | error | 26ms | 0KB | tracking 文档 oldString 不匹配 |

**结论**：`read` 已用 offset/limit（好），但 shell 仍承担 69 次区间读；`grep` 输出 50KB、`docker run`/`zipgrep` 120s 是输出与超时问题。应把“读配置/脚本段”统一到 read，长扫描加 `timeout` 和输出上限。

#### 案例 4：ls/find 枚举最多 — `ses_f5c5d2119ffeWIEC47IFVH8Xtw`

- 仓/任务/agent：Deployment / 问答 / build
- 调用 516；shell 391（75.8%）；检索 153；fsmeta+find 多；输出 437KB
- 标题：补全 arm 目录组织结构

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 1 | 0 | shell | completed | 139ms | 2KB | `find 中央服务器/1.5.1/arm -maxdepth 4 \| head -100` |
| 4 | 0 | read | completed | 35ms | 12KB | `design-中央服务器1.5.0-arm部署包.md` |
| 13 | 0 | question | completed | 770.9s | 0KB | 用户确认容器组件集 |
| 22 | 0 | shell | completed/1 | 67ms | 4KB | `find` 多目录，exit=1 |
| 36 | 3 | shell | completed/1 | 29ms | 3KB | `diff install_mongo.sh`，exit=1 |
| 48 | 3 | shell | completed | 264ms | 1KB | `unzip -l ... \| grep sql/nacos` |
| 53 | 3 | shell | completed/2 | 27ms | 0KB | `unzip ... && diff nacos config` |
| 131 | 4 | task | completed | 658.1s | 6KB | 子代理审核报告 |

**结论**：目录结构任务用 `find` 合理，但 `find | head` 可以由 glob 完成；`question` 770s 是等人，不是工具慢。`unzip/diff` 必须 shell。

#### 案例 5：edit 失败最多 — `ses_1544ecc4cffe2kdFTFoyomi4Kw`

- 仓/任务/agent：Practice / 问答 / build
- 调用 386；shell 36（9.3%）；edit 159；输出 298KB
- 标题：检查A1架构差异是否重复
- 失败：oldString 与 newString 相同 3 次、oldString 不匹配 2 次、多匹配/索引不匹配若干

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 1 | 0 | shell | completed | 8ms | 0KB | `ls .../openGauss/docs/` |
| 27 | 4 | shell | completed/127 | 5ms | 0KB | `wc -l ... && rg -n "^### " ...`，`rg` 不存在 |
| 51 | 9 | edit | error | 6ms | 0KB | `openGauss-分区.md` oldString == newString |
| 54 | 9 | edit | error | 5ms | 0KB | `INDEX.md` oldString == newString |
| 67 | 12 | edit | error | 6ms | 0KB | `openGauss-踩坑记录.md` oldString == newString |
| 71 | 12 | edit | error | 12ms | 0KB | `INDEX.md` oldString 不匹配 |
| 73 | 12 | edit | error | 15ms | 0KB | `INDEX.md` oldString 不匹配 |
| 92 | 14 | edit | error | 5ms | 0KB | `INDEX.md` oldString == newString |

**结论**：edit 失败集中在同一批文档的重复修改；应先 read 确认当前内容，批量替换用 write，避免“oldString 已是新值还再 edit”。`rg` 不存在（exit 127）说明该环境只有 grep/原生 grep，不是所有机器都有 rg。

#### 案例 6：输出字节最多 — `ses_ead852df3ffeynBQdTFf1qqpX6`

- 仓/任务/agent：Deployment2 / 部署 / plan
- 调用 312；shell 166（53.2%）；检索 75；输出 1,027KB
- 标题：根据tracking文档整理各服务部署问题及解决方案

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 1 | 0 | read | completed | 31ms | 6KB | memory-mechanism.md |
| 26 | 1 | shell | completed | 120.0s | 1KB | 循环遍历多个 design 文档 |
| 48 | 2 | shell | completed | 51.6s | 0KB | 同类循环 |
| 75 | 3 | question | completed | 55.3s | 0KB | 用户确认落地形式 |
| 95 | 5 | shell | completed | 4.1s | 50KB | `grep -rn "reconfigure" ... \| sed -n '1,120p'` |
| 226 | 8 | shell | completed/2 | 24ms | 0KB | `git grep -In -iE -e 'version...'` exit=2 |
| 227 | 8 | shell | completed | 551ms | 50KB | `git grep -nE 'v?[0-9]+\.[0-9]+\.[0-9]+' ...` |
| 229 | 8 | shell | completed | 70ms | 12KB | `git diff --cached ... \| sed -n '1,220p'` |

**结论**：单会话输出 1MB，主要由 50KB 级 grep/git grep 和 120s 循环造成。应给 grep 加 `-m`/`--include`/路径收窄，给循环加 `timeout` 和“只输出摘要”；这不是“换工具”，是输出预算。

#### 案例 7：go build 最多 — `ses_f2d60b960ffeTDDMyJhmAclRhV`

- 仓/任务/agent：rbEdgeServer / 问答 / build
- 调用 426；shell 402（94.4%）；构建多；重复 7；输出 213KB
- 标题：回退 go.mod Go版本到1.22

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 55 | 2 | shell | completed | 73ms | 1KB | `git diff go.mod` |
| 67 | 2 | shell | completed | 47.3s | 0KB | `go mod download all` + diff |
| 69 | 2 | shell | completed/1 | 250ms | 0KB | `go mod download` + diff，exit=1 |
| 71 | 2 | shell | completed | 120.1s | 0KB | `pkill -f "go run ."` + 恢复 go.mod |
| 75 | 2 | shell | completed/1 | 16ms | 0KB | `cp go.mod && grep toolchain`，exit=1 |
| 147 | 3 | shell | completed | 1.4s | 13KB | `git diff HEAD --stat; git log; git show HEAD:go.mod` |
| 343 | 3 | shell | completed/1 | 563ms | 0KB | `git stash push -m v1check go.mod go.sum` + test |
| 411 | 3 | read | completed | 262ms | 9KB | `run-local.md` |

**结论**：`go build/test` 是合理 shell；问题是重复构造长命令、`git stash` 与全局规则冲突、120s 无超时。应做 `build-test` 模板（固定顺序、失败只回尾部、`timeout`），并禁用/审批 `git stash`。

#### 案例 8：DB CLI 最多 — `ses_f9f5df589ffedfW248NXp8p6vt`

- 仓/任务/agent：rbIotDataserver / 问答 / build
- 调用 561；shell 394（70.2%）；检索 87；重复 80；输出 569KB
- 标题：Executor QueryBuilder Inner Join 封装分析
- 重复：mongo `forever.find` ×65；`sed -n '443,470p'` ×12；`openspec validate` ×4

| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |
|---:|---:|---|---|---:|---:|---|
| 6 | 0 | shell | completed/1 | 66ms | 0KB | `grep -nE "go-sql-driver\|pgx" go.mod; ...` exit=1 |
| 13 | 0 | question | completed | 114.6s | 0KB | 用户选 JOIN API 形状 |
| 33 | 1 | shell | completed/1 | 2.1s | 1KB | `go get ... && go build ...` exit=1 |
| 45 | 1 | shell | completed/1 | 217ms | 0KB | `go build ... && git diff` exit=1 |
| 69 | 1 | shell | completed/1 | 164ms | 0KB | `go mod graph \| grep ...` exit=1 |
| 130 | 1 | edit | error | 14ms | 0KB | `builder_test.go` oldString 不匹配 |
| 156 | 2 | shell | completed/1 | 44ms | 0KB | `sed -n '422,545p' builder_test.go \| grep -n "name:" \| head -8` |
| 177 | 4 | shell | completed/1 | 27ms | 4KB | `sed -n '228,266p' spec.md; ls ...` |

**结论**：DB 查询 65 次同一条 mongo；`go get/build` 反复失败；`sed -n` 读测试文件。应做 `db-query`（限行/只输出表格）和 `build-test`（失败只回尾部），并 read 测试文件段。

### 5.4 每仓代表任务（2 个/仓）

| 会话 | 仓 | 任务 | 调用 | shell | 工具序列（前 8） | 标题 |
|---|---|---|---:|---:|---|---|
| ses_f5851b12affe | Deployment | 问答 | 353 | 77.9% | shell×275 → read×30 → edit×25 → grep×11 → todowrite×11 → glob×1 | Nacos tuning全量挂载方案 |
| ses_e9885bcc0ffe | Deployment | 排障 | 99 | 20.2% | edit×58 → shell×20 → read×15 → question×4 → glob×1 → write×1 | icbc_sc_zigong_1 Nacos 卡死只读取证 |
| ses_ead596832ffe | Deployment2 | 文档 | 327 | 63.0% | shell×206 → edit×96 → read×17 → write×5 → grep×1 → skill×1 → question×1 | 成都银行 Redis 设计文档 tracking 能否删除 |
| ses_e9d929b25ffe | Deployment2 | 问答 | 222 | 35.1% | edit×91 → shell×78 → read×43 → write×9 → question×1 | NACOS_LOGROTATE_FIX.sh 执行结果分析 |
| ses_1544ecc4cffe | Practice | 问答 | 386 | 9.3% | edit×159 → read×89 → grep×74 → shell×36 → question×8 → write×6 → glob×6 → todowrite×6 | 检查A1架构差异是否重复 |
| ses_ea7a809b2ffe | Practice | 问答 | 225 | 83.6% | shell×188 → edit×15 → write×11 → read×10 → skill×1 | 会话上下文占用比例与 MEMORY.md 机制分析 |
| ses_f2ee66d22ffe | rb-mqtt-server-page | 问答 | 173 | 53.8% | shell×93 → read×45 → grep×22 → glob×7 → todowrite×3 → write×2 → skill×1 | 图片页面与仓库功能对照 |
| ses_f19f9bd19ffe | rb-mqtt-server-page | 问答 | 73 | 68.5% | shell×50 → read×8 → edit×8 → grep×3 → glob×1 → question×1 → write×1 → skill×1 | 移除/隐藏红框中的界面元素 |
| ses_131823b56ffe | rbEdgeServer | 测试 | 389 | 54.2% | shell×211 → read×74 → edit×58 → grep×28 → glob×8 → write×6 → todowrite×4 | ./start.sh 启动后手动集成测试步骤 |
| ses_f2da6ed3dffe | rbEdgeServer | 问答 | 134 | 59.0% | shell×79 → edit×28 → read×19 → grep×3 → todowrite×3 → skill×1 → write×1 | subscribeTopic1 函数重命名建议 |
| ses_f77082260ffe | rbIotDataserver | 问答 | 440 | 62.5% | shell×275 → edit×64 → read×56 → write×16 → grep×12 → todowrite×11 → skill×4 → glob×1 | RepairAggregateData API保留内部逻辑删除 |
| ses_f75211aaaffe | rbIotDataserver | 审核 | 206 | 62.6% | shell×129 → edit×32 → read×20 → write×9 → todowrite×7 → skill×4 → task×2 → question×2 | Mongo迁移openGauss代码审核（1c1f473后） |
| ses_0727e8707ffe | rbiotserver | 审核 | 658 | 29.9% | shell×197 → read×148 → edit×148 → todowrite×78 → grep×58 → task×15 → glob×5 → write×5 | 死代码/死参数评审讨论 |
| ses_ee1bef486ffe | rbiotserver | 排障 | 46 | 91.3% | shell×42 → read×3 → edit×1 | 排查暂存区 mgorus.go 改动来源 |
| ses_001abddf2ffe | rblogserver | 问答 | 521 | 45.1% | shell×235 → read×128 → edit×106 → grep×25 → todowrite×11 → question×5 → write×5 → glob×4 | 分析四个trace接口逻辑 |
| ses_ed2169fb5ffe | rblogserver | 问答 | 175 | 56.0% | shell×98 → edit×47 → read×16 → write×6 → grep×3 → skill×2 → subagent×2 → question×1 | c_log主键从id改为(id, date)的原因 |
| ses_f4d97c0d2ffe | rbruleserver | 问答 | 406 | 69.7% | shell×283 → read×48 → edit×40 → todowrite×13 → write×6 → grep×5 → glob×4 → question×3 | traceclient订阅MQTT trace消息可行性 |
| ses_f2d9622b2ffe | rbruleserver | 问答 | 87 | 49.4% | shell×43 → read×27 → edit×8 → skill×3 → glob×2 → question×2 → grep×1 → write×1 | 版本 1.1.0 CHANGELOG 更新处理 |
| ses_ee5120b54ffe | root | 问答 | 404 | 68.6% | shell×277 → edit×53 → read×49 → write×13 → grep×7 → websearch×2 → question×2 → skill×1 | Executor是否应独立Partition功能 |
| ses_e9979ca57ffe | root | 文档 | 142 | 66.2% | shell×94 → subagent×18 → edit×18 → write×5 → read×4 → question×2 → skill×1 | 分析各仓库最近50个会话及处理情况、待办文档和经验教训 |

**观察**：同一仓内差异很大（Deployment 一个是 77.9% shell 的 Nacos 排查，一个是 20.2% shell 的只读取证）；用“仓平均 shell 占比”做考核会误伤。深挖应看任务类型和重复/失败，而不是单看占比。

## 6. 反模式清单

每条都带证据会话、命令样例、数字影响和规则建议；“影响”只写可观测的调用/输出/失败，不写推测的 token 数。

### A1 用 shell grep 做代码检索

- **证据**：19,099 次（36.9% of shell）；v2 3,410 次（38.8%），原生 grep 只有 463 次 → 88.0% 检索仍走 shell；直接+管道可替代 12,366（64.8%）；`-c/-l/-o`/awk 导致 5,303 次 partial。
- **样例**：`grep -rn "..." path | head -20`；`ses_fc785dbab...` 同一条 `grep -E '^[0-9]+\. .*\[field\]'` 重复 62 次；`ses_001abddf...` 27 次多段 grep 链；`ses_f4c00c...` 1,075 次检索。
- **影响**：19.8MB 输出；815 次 exit≠0（大量是 grep 无匹配，属语义失败）；引号/路径/通配符错误反复出现。
- **规则建议**：代码/文本搜索先 `grep` 工具；shell 只用于 `-c/-l/-o`、`| awk/sort/uniq`、`docker exec`/ssh 内检索、超大仓库需要特殊参数。`grep -rn ... | head` 直接改成原生 grep。

### A2 用 sed -n / cat / head 读代码段

- **证据**：`sed -n` 2,361 次（4.6%），宽松可替代 2,096（88.8%）；`cat/head/tail` 5,777 次（11.2%），宽松可替代 2,077（35.9%）；v2 合计 1,825 次。
- **样例**：`sed -n '443,470p' internal/dataserver/data/repair_agg_data_test.go`（同一会话 12 次）；`sed -n '140,170p' ...`；`cat file | head`；`ses_eae4b6f7...` 69 次区间读。
- **影响**：12.8MB 输出；shell 引号/转义/截断问题；读日志时 `cat` 会把整文件灌进上下文。
- **规则建议**：代码/配置用 `read` + `offset/limit`；日志用 `tail -n`/`grep -m`；只有 `tail -f`、`sed -i`、需要 awk 处理时保留 shell。

### A3 用 ls/find 枚举目录

- **证据**：`ls/stat/du` 2,189 次（4.2%），直接 877、partial 1,286；`find` 962 次（1.9%），宽松 650（67.6%）；v2 494 次。
- **样例**：`ls /mnt/d/platform/Deployment/中央服务器/` 5 次；`ls /mnt/d/platform/` 4 次；`find ... -maxdepth 4 | head -100`。
- **影响**：纯列举有 1,527 次可由 glob 完成；`ls -la`/`du`/`find -exec` 仍需 shell。
- **规则建议**：找文件名用 `glob`；看权限/大小/时间/递归过滤用 `ls -la`/`find`/`du`。不要把“列目录”当 shell 默认动作。

### A4 重复轮询 / 固定命令反复重跑

- **证据**：1,427 次多余重复 / 241 会话（2.8% of shell）；top 211 次 mongo `findOne`、65 次 mongo `forever.find`、62 次同一 grep；v2 top 11/9/6；`go build ./... | head` 系列 175 次；`openspec list --json` 17 次。
- **样例**：`ses_001a6206...` 211 次同一条 mongo 查询；`ses_f9f5df589...` 65 次；`ses_0727e870...` 45 次重复；`ses_f2d60b...` 多次 `go build`/`go mod download`。
- **影响**：重复输出累积（案例 1 单会话 151KB、案例 8 569KB）；轮询期间每次调用都进上下文。
- **规则建议**：需要等待时用 `poll-until`（一次 shell 循环 + sleep + timeout + 只输出最终状态）；构建/测试用 `build-test` 模板；不要手工重复同一命令 N 次。

### A5 edit 前不 read，oldString 反复不匹配

- **证据**：edit 失败 515（2.8%）；oldString 不匹配 449、oldString == newString 87、多匹配 31；v2 120 次。
- **样例**：`ses_1544ecc4...` 同一批文档 3 次 identical、2 次 oldString 不匹配；`ses_ed13de258...` 6 次 oldString；`ses_edc20d401...` 7 次。
- **影响**：每次失败都要重新 read/重试；`ses_1544...` 386 次调用里 edit 159 次，失败集中。
- **规则建议**：edit 前先 `read` 目标片段；全量替换用 `write`；oldString 要带足够上下文；`oldString == newString` 时直接 no-op，不要调用工具。

### A6 构建/测试命令反复构造

- **证据**：`go build ./... | head` 33+29+23+21+18+16 次；`go test` 1,480 次、`go build` 1,117 次、`go vet` 289 次；175 个 build 变体。
- **样例**：`go build ./... 2>&1 | head -10`；`go build ./... && echo "BUILD OK"`；`GOTOOLCHAIN=local go build ./... | head -8; echo "EDGE BUILD: $?"`。
- **影响**：长命令反复拼、失败只回头部、看不到关键错误；`head -10` 经常截掉真正的编译错误。
- **规则建议**：`build-test` 命令模板：固定 `build → vet → test`，失败输出尾部 30 行 + exit code；单包测试参数化；不要每次重写。

### A7 DB CLI 通过 docker exec，重复查询

- **证据**：数据库 CLI 2,030 次（3.9%）；`docker exec` 合计 5,199 次；mongo 211+65 次重复；gsql 13 次；v2 db 304 次。
- **样例**：`docker exec mongo mongo --quiet --eval "db...findOne(...)"`；`docker exec opengauss bash -c "... gsql -c 'SELECT ...'"`。
- **影响**：命令长、引号多、凭据在命令行；211 次轮询把同一查询重复了 211 次。
- **规则建议**：`db-query` 模板（只读、限行、表格输出、凭据走环境变量、默认不打印密码）；轮询用 `poll-until`；P2 再评估只读 DB MCP，不作为 P0。

### A8 抓死链 / 过期文档

- **证据**：webfetch 727 次，414 失败（56.9%）；305 次是 `docs.emqx.com/en/emqx/latest/...` 404；10 次超时。
- **样例**：`ses_fc73e231...` 抓 `https://docs.emqx.com/en/emqx/latest/extension/exhook.html` 404；`ses_0063450e...` 抓 `.../5.2/exhook/exhook-http.html` 404。
- **影响**：失败后重试/换 URL，浪费调用；不是 webfetch 能力问题。
- **规则建议**：把仓库内 EMQX 文档链接改成有效版本（或指向本地 notes）；抓取前先 `websearch` 确认 URL；404 不重试。

### A9 工具 schema 错误（疑似 opencode 侧）

- **证据**：`todowrite` 76 次 `SchemaError(Expected array, got "[{…")`；`question` 28 次同类；`edit` 9 次 `Missing key oldString`；`write` 9 次中断。
- **样例**：`todowrite`、`question` 的参数被序列化成字符串而不是数组；`edit` 调用缺 `oldString`。
- **影响**：这些是工具调用失败，不是任务失败；会消耗重试。
- **规则建议**：这是工具 schema/序列化问题，优先反馈 opencode 上游或检查插件；不要用 AGENTS 规则硬绕。短期在提示词里要求“todowrite 传数组、question 传数组”只能缓解。

### A10 `git stash` 与全局规则冲突

- **证据**：`git stash` 约 178 次；`git diff` 1,062、`git show` 617、`git status` 416、`git log` 372；`git rm` 32（均为历史全量口径，未在最新快照单独复算）。
- **样例**：`ses_f2d60b960...` 第 343 步 `git stash push -m "v1check" go.mod go.sum` 后跑测试。
- **影响**：全局 AGENTS 明确禁止 `git stash`；这些调用可能是用户显式要求或旧会话，但需要确认，避免规则与行为长期冲突。
- **规则建议**：确认 `git stash` 是否允许；若不允许，在提示词/权限层拦截；需要临时干净树时用 `git worktree` 或复制目录。

### A11 输出预算（跨条目的共性问题）

- **证据**：read 输出 77.8MB、shell 53.4MB；单会话最高 1,027KB（案例 6）；peak context p90 360K、p99 618K；输出字节与 peak context 相关 0.894。
- **样例**：`grep -rn ...` 50KB；`git grep -nE ...` 50KB；`cat` 全文件；循环遍历多个 design 文档 120s。
- **影响**：上下文被工具输出占满，后续推理成本上升；与“shell 占比”无关。
- **规则建议**：搜索加 `-m`/`--include`/路径收窄；读文件用 offset/limit；日志用 `tail -n`；长输出只保留摘要/尾部；命令模板统一加输出上限。

## 7. 专用工具候选评估

### 7.1 CLI

| 候选 | 解决场景 | 证据 | 结论 | 安装/验证（未执行） |
|---|---|---|---|---|
| 原生 `grep` / `glob` / `read` | shell 检索、枚举、读段 | 18,067 次宽松可替代（34.9%） | **P0 规则**，不是安装 | 已内置；用 `grep`/`glob`/`read` 工具 |
| `rg` | 更快的 shell 检索 | 已安装；shell 中 `rg` 仅 371 次，grep 18,840 次 | 已覆盖，无需动作 | `rg --version` |
| `fd` | `find` 替代 | find 962 次，650 次宽松可替代；glob 已覆盖 | 不推荐 | `sudo apt-get install fd-find`；`fdfind --version` |
| `jq` / `yq` | JSON/YAML 查询 | jq/yq 12 次（0.02%）；jq 已装 | 不推荐 | `jq --version`；`yq --version` |
| `xh` / `httpie` | HTTP 调试 | curl 972 次，391 次 localhost；需鉴权/管道 | 不推荐 | `cargo install xh`；`xh --version` |
| `difftastic` | 结构化 diff | git diff 1,062 次；无 diff 误读证据 | P3 可选 | `cargo install difftastic`；`difft --version` |
| `lnav` | 日志浏览 | docker logs 303 次，输出 1.1MB | 不推荐 | `sudo apt-get install lnav`；`lnav -V` |
| `procs` / `ss` | 进程/端口 | 30 次（0.06%） | 不推荐 | `cargo install procs`；`ss -V` |
| `hyperfine` | 基准测试 | 0 次 | 不推荐 | `sudo apt-get install hyperfine`；`hyperfine --version` |
| `sd` | sed 替换 | sed/awk/sort 394 次；`sed -n` 是读段 | 不推荐 | `cargo install sd`；`sd --version` |

### 7.2 MCP

| 候选 | 场景 | 证据 | 结论 | 风险/验证 |
|---|---|---|---|---|
| DB MCP（Postgres/MySQL） | 参数化查询、限行、结构化输出 | db 2,030 次；211+65 次 mongo 重复；docker exec 5,199 次 | **P2 评估**，先模板后 MCP | 凭据、内网、写权限、结果集大小；只读账号 + `SELECT 1` + `EXPLAIN` + 行数上限 |
| filesystem MCP | 文件读写 | 原生 read/write/edit/glob 已覆盖 | 不推荐 | 冗余、权限放大 |
| git MCP | git 操作 | git 5,147 次，CLI 正常 | 不推荐 | 冗余；提交/推送权限风险 |
| docker MCP | 容器操作 | docker exec 5,199 次，CLI 正常 | 不推荐 | 冗余；容器权限风险 |

DB MCP 示例命令（仅评估，不执行）：

```bash
# 只读账号；不要把生产写账号给 MCP
npx -y @modelcontextprotocol/server-postgres \
  "postgresql://readonly:***@<host>:5432/<db>?sslmode=require"
```

验证：`SELECT 1`、`SELECT * FROM t LIMIT 5`、`EXPLAIN`、确认无 DDL/DML 权限、确认结果行数上限；MySQL 社区 MCP 包名不统一，选型时核对维护者与权限模型。

### 7.3 Plugin

| 候选 | 场景 | 证据 | 结论 | 验证/回滚 |
|---|---|---|---|---|
| `tool-guard`（warn-only） | 拦截“简单 shell grep/cat/sed/ls/find”，提示原生工具 | 18,067 次宽松可替代；但 shell 占比与成本无相关 | **P2 试验**，不做 P0 | 先在 20 个会话 shadow 模式记录命中，不阻断；误报率 <10% 再考虑 deny；删除插件即回滚 |

不建议现在做“强制 deny”插件：会把合法的 `grep -c`、`cat` 日志、容器内命令一起拦住，且当前数据不支持“shell 多导致成本高”。

### 7.4 Skill / command / 脚本

| 候选 | 场景 | 证据 | 优先级 | 形态 |
|---|---|---|---|---|
| `search-read` | 检索 + 精确读段的标准动作 | 12,366 次宽松检索 + 4,173 次读段 | **P0，已落地** | `~/.config/opencode/skills/tool-first/SKILL.md` |
| `poll-until` | 轮询 DB/日志/服务直到条件满足 | 1,427 次重复；211/65 次 DB 轮询 | **P0/P1** | `~/.config/opencode/scripts/poll-until.sh` + skill 说明 |
| `build-test` | go build/vet/test 固定顺序，失败只回尾部 | 175 个 build 变体；go test 1,480 | P1 | command 模板 |
| `db-query` | gsql/mongo 参数化、限行、脱敏 | db 2,030；211+65 次重复 | P1 | command 模板 / 脚本 |
| `git-review` | `git diff --stat` + 分段 diff + 变更摘要 | git diff 1,062；review 会话多 | P2 | command 模板 |

`search-read` 的核心不是“新工具”，而是把规则固化成可调用模板：

1. 先用 `grep` 找文件/行号（`include` 限定类型，`path` 限定目录）；
2. 再用 `read` 读命中行附近 30–80 行；
3. 需要计数/文件清单/只匹配片段时，才用 shell `grep -c/-l/-o`；
4. 需要 `awk/sort/uniq` 聚合时，保留 shell，并加输出上限。

### 7.5 形态选择

| 问题类型 | 首选形态 | 原因 |
|---|---|---|
| 工具有，但模型不用 | AGENTS 规则 / 提示词 | v2 原生 grep 463 vs shell 3,410，说明是行为问题 |
| 高频固定多步命令 | command / 脚本 | `build-test`、`db-query`、`poll-until` |
| 需要知识/流程 | skill | 解释何时用哪种工具、边界与反例 |
| 原生工具覆盖不了 | CLI | 目前只有 DB/容器/构建等必须 shell，未发现新 CLI 缺口 |
| 需要结构化数据/权限隔离 | MCP | DB 是唯一候选，P2；filesystem/git/docker 冗余 |
| 需要拦截/改写调用 | plugin | P2 warn-only；当前收益证据不足 |
| 交互式 shell 习惯 | alias | 对 agent 非交互 shell 无效，不考虑 |

### 7.6 决策矩阵（H/M/L）

| 场景 | 频次 | 痛感 | 已有覆盖 | 迁移成本 | 收益 | 优先级 |
|---|---|---|---|---|---|---|
| shell 检索 | H（19,099） | M（815 exit≠0，多为无匹配） | H（原生 grep） | L | H（12,366 次宽松可替代） | **P0** |
| sed/cat 读代码段 | H（8,138） | M（引号/截断/整文件） | H（read offset/limit） | L | H（4,173 次宽松可替代） | **P0** |
| ls/find 枚举 | M（3,151） | L | H（glob） | L | M（1,527 次） | P1 |
| 重复轮询 | M（1,427） | H（输出累积） | L（无模板） | M | H（案例 1/8） | P1 |
| edit 失败 | H（515） | M | H（edit 已有） | L | M（449 oldString） | P1 |
| DB CLI | M（2,030） | M（长命令/凭据） | L（仅 CLI） | M | M | P2 |
| webfetch 死链 | L（414 失败） | H（56.9%） | H（webfetch） | L | M（305 个 404） | P2 |
| 构建/测试 | H（5,610） | L | H（shell） | - | 低（必须 shell） | 不替换 |

### 7.7 明确不建议替换的 shell 场景

| 场景 | 次数 | 原因 |
|---|---:|---|
| git（diff/show/status/log/commit） | 5,147 | 需要仓库语义、索引、历史；原生工具不覆盖 |
| 构建/测试/lint | 2,540 + 3,070 + 760 | 需要真实退出码、环境变量、工具链 |
| docker / docker compose | 1,777 + 5,199 次 exec | 容器内文件系统/进程，宿主工具访问不到 |
| DB CLI（gsql/mysql/mongo） | 2,030 | 事务、权限、大数据量；MCP 仅 P2 |
| 服务启停/系统诊断 | 12 + 30 | systemctl/ss/ps 是正确工具 |
| 多步管道/聚合（grep \| awk/sort/uniq） | 1,604 | 原生工具不做聚合 |
| 脚本内联（python3/node heredoc） | 2,322 | 一次性数据处理，保留 shell |
| HTTP 本地 API 调试 | 972（391 localhost） | 鉴权、cookie、管道；webfetch 不适合 |
| 文件批量操作/打包 | 465 | tar/unzip/cp/mv/rsync |
| 容器内/远程命令 | 5,199 exec + 2 ssh | 宿主原生工具不可达 |

## 8. 落地计划

### 8.1 本周（P0）

1. **AGENTS 工具选择规则**（已落地全局 `~/.config/opencode/AGENTS.md`）：
   - 代码/文本搜索先 `grep`；`grep -rn ... | head` 不再走 shell。
   - 读代码/配置用 `read` + `offset/limit`；`sed -n`、`cat` 只用于日志/管道/特殊处理。
   - 找文件名用 `glob`；`ls -la`/`du`/`find -exec` 保留 shell。
   - 输出预算：搜索加 `-m`/`--include`/路径；长输出只留摘要/尾部。
   - edit 前先 read 目标片段；`oldString == newString` 直接 no-op。
2. **`search-read` 规则**：已落在 `tool-first` skill（决策表 + 正反例）；未单独做 command。
3. **`poll-until` 脚本**：`--interval`、`--timeout`、`--max-output`；只输出最终状态 + 最后 N 行；DB 查询走环境变量凭据。
4. **修 EMQX 死链**：305 次 404，优先换 `docs.emqx.com` 有效版本或本地 notes；webfetch 404 不重试。

### 8.2 两周内（P1）

5. **`build-test` command（已落地）**：`go build ./...` → `go vet` → `go test`；失败输出尾部 30 行 + exit code；支持单包/单测参数；DB 依赖只检查 test-env，不自动起库。
6. **`db-query` command（已落地）**：docker exec gsql/mongo 参数化；默认 `LIMIT 50`；只读；连接信息以 test-env 为准；输出表格。
7. **edit 纪律**：review 会话先 read 目标段；批量文档替换用 write；失败重试加 3 行上下文。
8. **DB MCP 评估**：只读账号、限行、无 DDL；先在 Practice/session-viewer 这类低风险库试，不上生产。

### 8.3 Backlog

9. `tool-guard` warn-only 插件：shadow 记录 2 周，误报率 <10% 再考虑 deny。
10. `difftastic`：只在 review 场景评估；先解决 diff 输出过长。
11. 不做：jq/yq、xh、lnav、procs、hyperfine、sd、filesystem/git/docker MCP。

### 8.4 度量与复跑

基线（本报告）：

- v2 shell 50.5%，v2 检索占 shell 38.8%，v2 检索宽松可替代 62.4%；
- 全量 edit oldString 449、identical 87；
- 重复多余 1,427；
- peak context p90 360K。

两周后目标（建议，不是承诺）：

- v2 shell ≤45%；v2 检索占 shell ≤30%；
- edit oldString 失败 ≤300（-33%）；
- 重复多余 ≤1,000（-30%）；
- peak context p90 ≤330K（-8%，需控制输出）。

复跑：

```bash
python3 /mnt/d/platform/.opencode/memory/tool-call-audit.py \
  --out /tmp/opencode/audit_after.json \
  --summary /tmp/opencode/audit_after.md
```

对比 `audit_after.json` 的 `global.signals` 与 `sessions[].gen == v2` 的 `cats/search`、`replace`、`edit_fail_kind`、`duplicate_extra`。

### 8.5 改动点

| 文件 | 改动 | 状态 |
|---|---|---|
| `~/.config/opencode/AGENTS.md` | 新增“工具选择”7 条（检索/读文件/枚举/输出/编辑/重复/例外） | 已落地 |
| `~/.config/opencode/skills/tool-first/SKILL.md` | 决策表 + 正反例 + 边界 + 复跑指标 | 已落地 |
| `~/.config/opencode/scripts/poll-until.sh` | 轮询脚本 | 已落地 |
| `~/.config/opencode/scripts/build-test.sh` + `commands/build-test.md` | 构建/测试模板 | 已落地 |
| `~/.config/opencode/commands/db-query.md` | DB 只读查询模板 | 已落地 |
| `~/.config/opencode/plugins/tool-guard.ts` | warn-only 试验 | 未做（P2） |
| 仓库内 EMQX 文档链接 | 修 305 个 404 | 未做（P2） |

本报告分析阶段为只读；2026-10-23 已按第 8 节落地全局 AGENTS + `tool-first` skill，详见 [工具选择规则落地说明](tool-selection-rules-2026-10.md)。

### 8.6 落地状态（2026-10-23）

| 项 | 状态 |
|---|---|
| 全局 `~/.config/opencode/AGENTS.md` → `### 工具选择（一般约定）` | 已改 |
| `~/.config/opencode/skills/tool-first/SKILL.md` | 已新增 |
| `search-read` 单独 command | 未做（规则已并入 skill） |
| `poll-until` / `build-test` / `db-query` | 已落地，见 [工具执行模板落地说明](tool-execution-templates-2026-10.md) |
| `tool-guard` plugin | 未做（P2） |
| CLI / MCP 安装 | 未做 |

## 9. 不确定项与误报边界

1. **20 会话试跑偏置**：docker 38.5% 是单会话造成；正式结论用 767 全量，Top 30 也只用于深挖，不外推。
2. **v1/v2 混合**：v1 574 个会话、v2 122 个；历史行为会稀释当前问题。当前建议主要针对 v2；v1 数据用于对比，不作为考核基线。
3. **子会话盲区**：394 个子会话、14,718 次调用未混入主会话；子会话 read 46.1%、shell 36.0%，与主会话画像不同。若合并，shell 占比约 48.5%，不是 50.3%。
4. **分类器启发式**：`docker exec`/`bash -c` 已递归拆内层，但复杂引号、heredoc、`xargs` 可能误判；`replaceability` 是语法判断，不是语义判断。
5. **`-c/-l/-o` 边界**：`grep -c` 计数、`-l` 文件清单、`-o` 只匹配片段，原生 grep 不直接给；本报告已归 partial，不纳入“可直接替换”。
6. **未闭环标签**：来自四份复盘的表格，不是代码/任务的最终状态；P0/P1 48 个是“有记录”的会话，不等同于“全部未闭环”。
7. **相关性不是因果**：shell 占比与成本 -0.069，输出字节与 peak context 0.894；后者也只是相关，不能证明“减少输出一定降成本”。
8. **成本口径**：会话 `cost` 是账单累计；peak context 是 `input + cache_read + cache_write` 的会话内峰值，不等于总 token。
9. **schema 错误**：`todowrite` 76 次、`question` 28 次疑似 opencode 侧序列化问题；不要用 AGENTS 规则硬绕，优先反馈上游。
10. **`git stash` 约 178 次**：与全局规则冲突，可能含用户显式要求或旧会话；需要确认后再决定是否拦截。
11. **数据漂移**：统计期间仍有新会话/消息写入；本报告是 2026-10-23 16:13 快照，复跑数字会有小幅变化（本次 767 / 103,054 / 51,807）。
12. **脱敏**：`-p` 只对 mongo/mysql/gsql/psql 命令脱敏，避免误伤 `mkdir -p`；DSN、密码、内网 IP、长 hex 已替换。手工扫描未发现明文凭据。

**什么会改变结论**：如果两周后 v2 shell 检索从 38.8% 降到 30% 以下，说明规则足够，不需要 plugin；如果仍 >35% 且 edit/重复不降，再考虑 warn-only 插件或更强约束。




## 附录 A：Top 100 会话（按调用数）

> 仅列调用数前 100；完整 767 行在 `audit.json` 的 `sessions` 中。`未闭环` 来自四份复盘的未闭环表，`-` 表示未命中。

| # | 会话 | 仓 | 任务 | 调用 | shell | 输出 | 未闭环 | 标题 |
|---:|---|---|---|---:|---:|---:|---|---|
| 1 | ses_f4c00c269ffe | root | 问答 | 1401 | 94.4% | 355KB | P2 | 本地边缘服务器性能阻塞点探究 |
| 2 | ses_f4211d729ffe | rbEdgeServer | 开发 | 844 | 80.6% | 533KB | - | rbEdge 链路追踪接入 |
| 3 | ses_076cd040fffe | rbiotserver | 迁移 | 730 | 40.5% | 613KB | - | Trunch2a实施mongo转og |
| 4 | ses_eae4b6f7fffe | Deployment2 | 问答 | 691 | 44.1% | 1153KB | - | Deployment2仓库逻辑分析与待处理事项 |
| 5 | ses_0063450e4ffe | rbiotserver | 问答 | 662 | 72.1% | 672KB | - | 分析工作区 pass 目录的用途与用法 |
| 6 | ses_0727e8707ffe | rbiotserver | 审核 | 658 | 29.9% | 703KB | - | 死代码/死参数评审讨论 |
| 7 | ses_fbeba960effe | rbiotserver | 问答 | 651 | 79.6% | 604KB | - | replay-verify 使用 20260826_175445 数据 |
| 8 | ses_fe81a8d56ffe | rbiotserver | 测试 | 643 | 69.4% | 687KB | - | Phase 2验证：MQTT重放与bypass方案对比 |
| 9 | ses_fcebe2363ffe | rbiotserver | 迁移 | 634 | 64.7% | 688KB | - | rbiotserver Mongo→openGauss迁移问题 |
| 10 | ses_f3cddacdeffe | rbruleserver | 问答 | 578 | 72.0% | 462KB | - | Verify change against spec artifacts |
| 11 | ses_fb4ae409affe | rbIotDataserver | 问答 | 573 | 73.5% | 464KB | P1 | 仓库用途了解 |
| 12 | ses_016c5af8effe | rbiotserver | 问答 | 570 | 60.0% | 610KB | - | OpenSpec explore mode overview |
| 13 | ses_fec2ca239ffe | rbiotserver | 问答 | 567 | 56.8% | 572KB | - | dual-compare 任务进度分析 |
| 14 | ses_f9f5df589ffe | rbIotDataserver | 问答 | 561 | 70.2% | 568KB | - | Executor QueryBuilder Inner Join 封装分析 |
| 15 | ses_fc452510fffe | rbiotserver | 迁移 | 550 | 55.1% | 628KB | - | Mongo到openGauss迁移 |
| 16 | ses_ee5e6cf8dffe | root | 问答 | 535 | 65.4% | 628KB | - | executor 各仓库 TDSQL 适配方案 |
| 17 | ses_053bd506cffe | rbiotserver | 迁移 | 530 | 34.5% | 578KB | - | Mongo 迁移 openGauss 顺序与 executor 接口分析 |
| 18 | ses_f9e79edd4ffe | rbIotDataserver | 排障 | 529 | 67.9% | 473KB | - | 阶段三流程阻塞排查 |
| 19 | ses_fb91a5dc4ffe | rbiotserver | 排障 | 525 | 70.7% | 425KB | - | debug-tsl-specs-nondeterminism.md 问题解析 |
| 20 | ses_001abddf2ffe | rblogserver | 问答 | 521 | 45.1% | 653KB | - | 分析四个trace接口逻辑 |
| 21 | ses_f5c5d2119ffe | Deployment | 问答 | 516 | 75.8% | 437KB | - | 补全 arm 目录组织结构 |
| 22 | ses_f815a20bbffe | rblogserver | 问答 | 502 | 55.0% | 510KB | - | Trace函数中UNIQUE约束改为UNIQUE KEY |
| 23 | ses_02548cb9cffe | rbiotserver | 迁移 | 490 | 39.0% | 720KB | - | Mongo→openGauss ETL迁移变更与阻塞点分析 |
| 24 | ses_fb3e6fcc6ffe | rbiotserver | 迁移 | 488 | 71.7% | 331KB | - | 检查仓库改动以跑通 ETL 流程 |
| 25 | ses_f759fbad8ffe | rblogserver | 测试 | 480 | 72.3% | 456KB | - | PostTrace API 驱动的测试进度控制 |
| 26 | ses_f95df5032ffe | rblogserver | 问答 | 472 | 33.3% | 540KB | - | .gitignore忽略后配置文件仍被追踪 |
| 27 | ses_fcd8a3173ffe | rbiotserver | 迁移 | 469 | 70.8% | 626KB | - | Mongo→openGauss迁移验证重跑 |
| 28 | ses_fed1cfde1ffe | rbiotserver | 迁移 | 448 | 68.8% | 670KB | - | 字段映射速查是否包含于迁移方案分析 |
| 29 | ses_f99bd0dc3ffe | Practice | 迁移 | 441 | 48.1% | 514KB | P1 | openGauss autovacuum 写满磁盘致超时 |
| 30 | ses_f77082260ffe | rbIotDataserver | 问答 | 440 | 62.5% | 370KB | - | RepairAggregateData API保留内部逻辑删除 |
| 31 | ses_e9d580d9affe | Deployment2 | 问答 | 437 | 17.8% | 236KB | P0 | NACOS_LOGROTATE_CHECK_README 网点信息记录 |
| 32 | ses_ffbfbad4dffe | rbiotserver | 问答 | 435 | 69.4% | 671KB | - | Verify命令数据分析计划讨论 |
| 33 | ses_faaaed0bbffe | rbIotDataserver | 问答 | 428 | 72.9% | 435KB | - | 数据模型与接口定义的pkg归属 |
| 34 | ses_f2d60b960ffe | rbEdgeServer | 问答 | 426 | 94.4% | 212KB | - | 回退 go.mod Go版本到1.22 |
| 35 | ses_07850adcaffe | rbiotserver | 审核 | 421 | 37.8% | 546KB | - | MongoDB迁移openGauss：stream_url代码审核 |
| 36 | ses_f95b0ba7fffe | rblogserver | 问答 | 419 | 69.9% | 264KB | - | rblogserver与rbEdgeServer build.sh逻辑对比 |
| 37 | ses_fa3e97877ffe | rbIotDataserver | 迁移 | 416 | 64.7% | 531KB | - | Mongo迁移Repo接口基线测试计划 |
| 38 | ses_f3de80848ffe | rbEdgeServer | 问答 | 415 | 73.3% | 404KB | - | Implementing OpenSpec change tasks |
| 39 | ses_f432640e7ffe | rbruleserver | 问答 | 411 | 89.1% | 402KB | P2 | SendDeviceData链路追踪分析与其它API推广方案 |
| 40 | ses_f4d97c0d2ffe | rbruleserver | 问答 | 406 | 69.7% | 327KB | - | traceclient订阅MQTT trace消息可行性 |
| 41 | ses_07ddac654ffe | rbiotserver | 问答 | 406 | 44.1% | 440KB | - | errors.Wrap vs fmt.Errorf 区别 |
| 42 | ses_ee5120b54ffe | root | 问答 | 404 | 68.6% | 506KB | - | Executor是否应独立Partition功能 |
| 43 | ses_081482019ffe | rbiotserver | 审核 | 404 | 33.7% | 411KB | - | Reviewing FindActiveByName Go code |
| 44 | ses_fc785dbabffe | rbiotserver | 迁移 | 403 | 84.6% | 538KB | - | Mongo→openGauss 迁移接口返回值对比 |
| 45 | ses_f7bfcee8fffe | rbIotDataserver | 迁移 | 402 | 70.9% | 497KB | P2 | Mongo到openGauss剩余Collection迁移分析 |
| 46 | ses_fe84bb15bffe | Practice | 问答 | 398 | 57.0% | 584KB | P1 | executor跨仓库无缝替换可行性 |
| 47 | ses_f760f318cffe | rbIotDataserver | 迁移 | 396 | 69.4% | 373KB | P2 | GetForeverDataCollection Mongo集合确认 |
| 48 | ses_f9a0d42ebffe | rbIotDataserver | 问答 | 392 | 74.7% | 336KB | P1 | local-run.md 配置章节字段说明优化 |
| 49 | ses_ea239ebe2ffe | Practice | 部署 | 391 | 51.7% | 387KB | P0 | 成都银行dev部署：看懂AGENT与大模型交互 |
| 50 | ses_131823b56ffe | rbEdgeServer | 测试 | 389 | 54.2% | 355KB | P2 | ./start.sh 启动后手动集成测试步骤 |
| 51 | ses_f71a7fb29ffe | rbiotserver | 问答 | 387 | 46.0% | 673KB | - | 大表清理周期分析：t_forever_data/t_log/t_mqtt_message |
| 52 | ses_1544ecc4cffe | Practice | 问答 | 386 | 9.3% | 297KB | - | 检查A1架构差异是否重复 |
| 53 | ses_ffb471dd8ffe | rbiotserver | 迁移 | 371 | 77.6% | 561KB | - | Mongo迁移openGauss验证程序审查 |
| 54 | ses_ffd0666dcffe | rbiotserver | 问答 | 366 | 59.0% | 549KB | - | bypass工作逻辑 |
| 55 | ses_09c5323b1ffe | rbiotserver | 迁移 | 366 | 38.0% | 378KB | - | 连接 MongoDB 的方法 |
| 56 | ses_f33c581b3ffe | rblogserver | 开发 | 365 | 68.5% | 311KB | - | rblogserver重构后test-env Nacos播种逻辑 |
| 57 | ses_f6c479960ffe | rblogserver | 文档 | 365 | 71.8% | 343KB | - | schema.go拆分与Repo级DDL索引方案 |
| 58 | ses_07cc3b52bffe | rbiotserver | 迁移 | 363 | 34.4% | 310KB | - | Mongo到openGauss迁移：streams/url/tree/fireware模 |
| 59 | ses_fc73e2310ffe | rbiotserver | 问答 | 362 | 2.5% | 151KB | - | MQTT message exhook处理逻辑 |
| 60 | ses_001a6206fffe | rbiotserver | 问答 | 362 | 93.1% | 150KB | - | 本地生产 verify 对比分析 |
| 61 | ses_f33ffb91effe | rblogserver | 迁移 | 361 | 55.4% | 301KB | P2 | run.yaml 配置模板迁移至 configs 方案 |
| 62 | ses_fc2dd2e94ffe | rbiotserver | 迁移 | 359 | 58.5% | 467KB | P2 | Mongo→openGauss 迁移 replay-verify 执行 |
| 63 | ses_016b9f452ffe | Practice | 测试 | 356 | 38.5% | 491KB | - | 完善benchmark executor实现 |
| 64 | ses_0a5e43848ffe | root | 问答 | 354 | 21.2% | 329KB | P3 | 近期活动概览 |
| 65 | ses_f5851b12affe | Deployment | 问答 | 353 | 77.9% | 301KB | - | Nacos tuning全量挂载方案 |
| 66 | ses_146b74722ffe | Practice | 问答 | 352 | 30.1% | 268KB | - | 查看所有数据库命令 |
| 67 | ses_03ad82147ffe | rbiotserver | 迁移 | 350 | 41.7% | 432KB | - | Mongo到openGauss迁移forever模块逻辑分析 |
| 68 | ses_ed13de258ffe | rblogserver | 审核 | 348 | 38.5% | 503KB | P1 | 代码审核：超时503改504与rbstorage切换 |
| 69 | ses_fa96bc004ffe | rbIotDataserver | 迁移 | 345 | 56.2% | 324KB | - | forever拆分后替换Mongo操作代码 |
| 70 | ses_053f37180ffe | rbiotserver | 问答 | 342 | 30.1% | 575KB | - | Implementing device-callers-migration change |
| 71 | ses_f707a34ecffe | rbiotserver | 文档 | 341 | 79.2% | 325KB | - | 更新 MEMORY.md 索引同步 tracking 删除 |
| 72 | ses_f76fb1328ffe | rblogserver | 问答 | 341 | 60.7% | 315KB | - | golangci-lint v1/v2 config mismatch |
| 73 | ses_f62473d7cffe | rbruleserver | 开发 | 340 | 73.5% | 427KB | - | 链路追踪接入设计方案 |
| 74 | ses_fa9a87672ffe | rbIotDataserver | 问答 | 338 | 75.4% | 344KB | - | foreverCollection DDL字段设计 |
| 75 | ses_ff2ab7f94ffe | rblogserver | 文档 | 337 | 35.6% | 666KB | - | 查找分页与日志设计文档位置 |
| 76 | ses_0a1b79c8bffe | Practice | 问答 | 336 | 31.8% | 394KB | - | 移除RDB章节断电安全性，仅讨论持久化原理 |
| 77 | ses_ffbbbccedffe | Practice | 迁移 | 335 | 48.1% | 451KB | - | openGauss 兼容模式文档梳理 |
| 78 | ses_f84f257dcffe | rblogserver | 问答 | 334 | 58.7% | 394KB | - | unify-span-batch-write job continuation |
| 79 | ses_02b670f2cffe | rbiotserver | 审核 | 329 | 46.8% | 509KB | - | Mongo→openGauss迁移代码审核方案 |
| 80 | ses_ead596832ffe | Deployment2 | 文档 | 327 | 63.0% | 646KB | - | 成都银行 Redis 设计文档 tracking 能否删除 |
| 81 | ses_ee04ee050ffe | Deployment | 部署 | 327 | 52.3% | 493KB | - | rbiot 为 PG 专属含义 中央服务器 1.7.0 |
| 82 | ses_fc99b8c59ffe | rbiotserver | 迁移 | 327 | 76.5% | 368KB | - | 迁移验证Round3：重放与emqx启动 |
| 83 | ses_fdc9684f4ffe | rbiotserver | 问答 | 326 | 70.2% | 696KB | - | Plan mode: read-only analysis |
| 84 | ses_01020ffe5ffe | rbiotserver | 问答 | 325 | 83.1% | 487KB | - | Openspec change artifact generation |
| 85 | ses_f856f8cf5ffe | rblogserver | 开发 | 321 | 56.4% | 623KB | - | Span合并与trace log批量写入改造 |
| 86 | ses_0bbaf40dbffe | Practice | 问答 | 321 | 24.3% | 406KB | - | Mycat学习任务继续 |
| 87 | ses_f38c900a7ffe | rbruleserver | 问答 | 319 | 73.0% | 413KB | - | Verify implementation against change artifac |
| 88 | ses_ead852df3ffe | Deployment2 | 部署 | 312 | 53.2% | 1027KB | - | 根据tracking文档整理各服务部署问题及解决方案 |
| 89 | ses_fde3548daffe | rbiotserver | 问答 | 311 | 29.3% | 545KB | - | bypass 转发 MQTT 消息逻辑 |
| 90 | ses_fe6cc407bffe | rbiotserver | 测试 | 310 | 71.0% | 463KB | - | Dual-compare 阶段一阶段二验证(08-17) |
| 91 | ses_f3e51385affe | rbEdgeServer | 问答 | 308 | 77.9% | 490KB | - | ruleDataMessageHandler 工作逻辑 |
| 92 | ses_eaddf8c69ffe | Deployment2 | 部署 | 307 | 71.7% | 764KB | - | ARM 服务部署变更整理 |
| 93 | ses_edc20d401ffe | Deployment | 部署 | 302 | 38.7% | 363KB | P1 | 1.7.0 Nacos 外置部署改造分析 |
| 94 | ses_f325066acffe | rbEdgeServer | 测试 | 297 | 52.5% | 474KB | - | 验证 span-error-status-gap 记录真实性 |
| 95 | ses_14f810952ffe | Practice | 问答 | 296 | 28.4% | 399KB | - | Greeting |
| 96 | ses_ee0db2b34ffe | Deployment | 部署 | 294 | 69.7% | 352KB | - | 中央服务器1.7.0构建rb服务镜像分析 |
| 97 | ses_fc3488289ffe | rbiotserver | 迁移 | 294 | 53.1% | 435KB | - | ETL重放后执行replay-verify校验 |
| 98 | ses_082b6d0a0ffe | rbiotserver | 审核 | 294 | 35.0% | 272KB | - | Mongo to OG persistence foundation task revi |
| 99 | ses_f9ef689f4ffe | Practice | 问答 | 291 | 33.7% | 243KB | - | 查看全局规则仓库 TDD skill |
| 100 | ses_f6121c617ffe | Deployment | 部署 | 286 | 33.2% | 405KB | - | ARM 中央服务器一键部署脚本梳理 |

## 附录 B：复现与校验

### B.1 复跑

```bash
python3 /mnt/d/platform/.opencode/memory/tool-call-audit.py \
  --out /tmp/opencode/audit.json \
  --summary /tmp/opencode/audit_summary.md
```

脚本只读 viewer API；`--no-child` 可跳过 394 个子会话，`--max 20` 可调试。

### B.2 产物

| 文件 | 内容 |
|---|---|
| `/tmp/opencode/audit.json` | 767 会话画像、工具/分类/错误/高频命令、深挖会话调用明细 |
| `/tmp/opencode/audit_summary.md` | 报告素材：总表、Top 30、P0/P1、8 个案例、子会话 |
| `.opencode/memory/tool-call-audit.py` | 聚合脚本（可复跑） |

### B.3 对账

- 总数：767 主会话 / 103,054 调用 / 51,807 shell；394 子会话 / 14,718 调用。
- 随机抽 10 个会话，将脚本 `calls` 与 viewer timeline `totals.tool_calls` 对比：10/10 一致（示例：`ses_fc77f835` 37=37、`ses_006417d4` 199=199、`ses_ee04ee05` 327=327）。
- `shell` 分类合计 = 51,807；`direct+pipeline+partial+no` = 51,807。
- 脱敏扫描：报告与素材中未发现明文测试密码、DSN 凭据或内网 IP；命令里的密码已替换为 `***`。

### B.4 口径备注

- `tool_errors` 1,465 与工具表“状态失败”逐项相加一致（shell 63、read 216、edit 515、grep 41、todowrite 79、write 16、question 85、glob 4、webfetch 414、skill 4、task 26、websearch 1、execute 1）。
- `exit_fails` 2,138 是 shell exit≠0（含 grep 无匹配、测试红）；`hard_fails` 122 才是 126/127/130/137/143。
- `output_bytes` 164.6MB 是主会话全部工具输出；`read` 77.8MB、`shell` 53.4MB，其余为 grep/write/skill/task 等。
- `read` 截断率 34.8% 表示“文件还有更多内容”，不是输出被截断；不要当失败率。
