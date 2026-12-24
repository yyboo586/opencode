---
title: 文档治理审计与分批改进
type: task
topic: doc-governance-phase1
status: 进行中
date: 2026-12-24
updated: 2026-12-24
repo: workspace
summary: 一期文档治理审计问题清单、P0 执行结果与 P1/P2 分批改进待办
template: feature-v1
---

# 文档治理审计问题清单与后续改进需求方案

> **日期**：2026-12-24
> **状态**：一期统一机制（`tracking-memory` 单入口收口 + `doc_gov.py` 4 子命令 + 3 模板 4 算法）已落地（未 `git commit`）；本文件为**一期工具首次全量体检与 `link_scan` 审核暴露的问题清单 + 后续分批改进需求方案**。**P0（I1 + 重设计后的 I3 + 机制文档一致性项）已完成**；**P1 于 2026-12-24 执行**（I2 精简解阻完成、I4 完成、I5 D1–D5 完成，D6/D7 经确认暂不归档保留 2 条 `upstream_drift`）；**P2 于 2026-12-24 执行**（I6 归档相对路径 21 处已修、I7 方案 A 完成，I8 待拍板）。
> **主会话**：`728f0b12-caa3-44db-969d-d41b7bcdac27` ｜ **覆盖范围**：工作区记忆根（`~/.config/opencode/workspaces/.opencode/`）、部署域记忆根（`Deployment/.opencode/`）、规则仓记忆根（`~/.config/opencode/practice/.opencode/`）及全局规则与 skill 静态链接。
> **历史取证基线**：近半个月（2026-12-09 ～ 2026-12-24）38 份文档治理相关会话分析（子 Agent `e7ef5728-6a02-4b25-8418-9dd32910df91`）与 2026-12-24 首次 `doc_gov.py check` / `link_scan.py --budget` 实测输出。

---

## 一、一页摘要（需求口径）

- **问题（不含方案词）**：一期统一文档治理机制落地后，首次全量扫描即在双记忆根与规则层检出 71 处 `medium`、2 处可归档候选及 5 处存量静态死链，表现为“索引与正文半更新、活跃文档断链与旧包引用残留、上游代码提交后文档未跟进、归档区大量相对路径错位导致历史截图不可见、历史审计报告触发规则死链告警”。
- **硬约束**：
  - 简单能工作优先，不引入后台常驻、不恢复自动回滚、不再造第二索引；
  - 所有文档归档/删除/改写保持**人工确认拍板**（先索引/预览，后执行）；
  - 归档冷存储**不改历史事实正文**（只允许修断掉的相对路径或调整扫描口径）；
  - 禁止 `rm`（删除一律 `mv` 至 `/tmp/opencode/`），禁止自动 `git commit` / `git push`。
- **核心语义口径**：
  - **真失真**：活跃文档中的计数、日期、路径、版本或现状与当前真实代码/部署包/文件系统不一致；
  - **噪音命中**：历史对照句或冷归档旧路径被规则误标为“现行问题”，需靠标注历史语义或微调探针消除，而非篡改历史正文；
  - **半更新**：改了正文或归档了文档，但 `MEMORY.md`、主台账 `## 待办` 或外部反链漏同步。
- **目标**：分三批清零活跃区半更新与断链（R1–R2）、校准活跃文档真实性与归档停滞任务（R3–R4）、理顺归档区与历史报告的长期扫描口径（R5），让后续 `doc_gov.py check` 与 `link_scan.py --budget` 成为高信噪比、可直接指导行动的常规体检入口。
- **本次必做与停手线（阻断项，做到即收口）**：完成 **P0（I1 + I3 + 机制文档一致性项）**——活跃区 0 半更新、0 活跃断链、0 现行规则死链，且 `memory-lint` 与 `link_scan.py --budget` 全绿。原 P0 的 I2 按 R3 移至 P1。
- **明确不做**：不改动 `memory-lint` Go 代码、`memory-guard.ts` 与 `site-records`；不重写历史归档正文内容；不一次性全量重写 8 篇工作区文档（按篇核对）；不自动 commit。
- **可做可不做（停放区，不拦收口）**：归档区 25 处历史旧知识库反引号路径处理方式；`doc_gov.py` 增量便利参数（如 `--rule` 过滤）与为少数跨包文档挂接 `sources:`。
- **验收指标**：P0 闭环后，双记忆根 `archive_count_mismatch=0`、`index_date_mismatch=0`、`stale_todo_ref=0`、活跃区 `broken_link=0`、`link_scan.py --budget` `dead=0`、`memory-lint` `0 errors`；`practice/.opencode/` 规则仓根 `doc_gov.py check` 无 finding、`memory-lint` 三根 0 errors、`test_doc_gov.py` 全绿。

---

## 二、审核与体检发现的问题全览（已验证事实）

### 2.1 总体指标快照（2026-12-24 实测）

| 检查工具 | 扫描对象 | 规模 | 结果汇总 |
|---|---|---|---|
| `doc_gov.py check` | 工作区记忆根 + Deployment 记忆根 | 活跃 47 篇（工作区 20 + 部署 27）、归档 50 篇（工作区 30 + 部署 20） | `high=0`、`medium=71`、`info=2`、`low=206`（退出码 1） |
| `memory-lint` | 工作区 + Deployment 双根 | 同上 | 均 `0 errors (0 new), 0 warnings (0 new)`（退出码 0） |
| `link_scan.py --budget` | 全局规则、工作区规则、各仓 AGENTS、skills、docs | 122 文件 / 1636 候选 | `5 dead`（均为存量历史引用）；预算硬红线 `over_24kb=0 / stack_warn=0 / desc_over_limit=0` |

```mermaid
flowchart TD
    A["2026-12-24 首次全量体检<br/>medium=71 · info=2 · link_scan dead=5"] --> B["P0 活跃区半更新与硬断链<br/>(6 处 + 2 候选 + 5 存量死链)"]
    A --> C["P1 活跃文档真实性校准<br/>(9 处旧包引用 + 8 篇上游漂移)"]
    A --> D["P2 归档区历史断链<br/>(扫描 47 处：20 相对层级 + 2 旧目标 + 25 旧路径；另漏扫 1 处已修)"]

    B --> B1["A类: 半更新 4 处<br/>归档计数 17≠20 / 3 条索引日期落后"]
    B --> B2["B类: 活跃断链 2 处 + 归档候选 2 处<br/>缺一层 ../ / 主台账指归档 / 受阻 50d"]
    B --> B3["F类: link_scan 5 处存量死链<br/>历史审计报告 4 处 + AGENTS 1 处"]

    C --> C1["C类: Deployment 7 篇 9 处旧包路径<br/>1.7.1 / 1.7.2a / 1.7.0-CDB"]
    C --> C2["D类: 工作区 8 篇上游 Git 漂移<br/>代码提交晚于文档 updated"]

    D --> D1["E1: Deployment 4 篇归档 21 处层级偏移<br/>影响 15+ 张历史现场截图"]
    D --> D2["E2: 工作区 2 篇归档 2 处旧目标缺失"]
    D --> D3["E3: 双根 4 篇归档 25 处历史路径前缀"]
```

---

### 2.2 分类问题清单（全部可复核）

#### A 类｜索引半更新（4 处，medium，零争议速修）

| # | 规则码 | 位置 | 现状事实 | 影响 |
|---|---|---|---|---|
| A1 | `archive_count_mismatch` | `Deployment/.opencode/MEMORY.md:51` | 末尾写 `归档 17 篇`，实际 `archive/MEMORY-ARCHIVE.md` 已有 **20 篇** | 12-24 手工归档 3 篇后漏改计数 |
| A2 | `index_date_mismatch` | `Deployment/.opencode/MEMORY.md:26` | `Deployment/.opencode/tracking/config-credential-distribution.md` 索引仍写 `2026-12-17`，正文 `updated` 已为 `2026-12-24` | 索引陈旧，无法反映最新同步时间 |
| A3 | `index_date_mismatch` | `Deployment/.opencode/MEMORY.md:29` | `Deployment/.opencode/tracking/infopublic.md` 索引 `2026-12-17` vs 正文 `2026-12-24` | 同上 |
| A4 | `index_date_mismatch` | `Deployment/.opencode/MEMORY.md:35` | `Deployment/.opencode/tracking/rbIotServer.md` 索引 `2026-12-17` vs 正文 `2026-12-24` | 同上 |

#### B 类｜活跃区断链、主台账残留与长期受阻任务（4 处，medium/info）

| # | 规则码 | 位置 | 现状事实 | 建议处理 |
|---|---|---|---|---|
| B1 | `broken_link` | `Deployment/.opencode/tracking/2026-12-19-边缘1.7.2b-rbEdge-vd恢复缺陷修复与补丁.md:18, 70` | 2 处 Markdown 链接写成单层父目录指向 `SITE_RECORDS/SITE_INFOS/patches/rbedge-vd-restore-20261219/README.md`，实际位于 `.opencode/tracking/`，少写一层父目录导致链接失效 | 补全为两层父目录相对路径（`../../SITE_RECORDS/...`） |
| B2 | `stale_todo_ref` + `archive_candidate` | `workspaces/.opencode/tracking/rbEdgeServer.md:323` | 主台账 `## 待办` 仍挂着指向已归档文档 `rbEdgeServer_0.77观察与pending分析.md` 的条目 | 确认该待办已闭环后删除该行指针 |
| B3 | `archive_candidate` | `workspaces/.opencode/tracking/日志与链路治理.md` | `feature-v1` 任务 `status: 受阻`，`updated: 2026-11-04`（已停滞 **50 天**） | 人工拍板：放弃归档、拆出仍在做的小项、或明确解阻条件后更新 |

#### C 类｜活跃文档引用已归档/禁用旧包路径（9 处，medium，分布于 7 篇 Deployment 文档）

| # | 文档 | 行号 | 命中已归档旧包 | 待核对性质 |
|---|---|---|---|---|
| C1 | `Deployment/.opencode/tracking/2026-12-07-边缘服务器右侧网口未插线仍显示已连接.md` | 57, 78 | `边缘服务器/1.7.1` | 核对是历史现场背景还是仍把 1.7.1 当现行基线 |
| C2 | `Deployment/.opencode/tracking/php-管理控制台.md` | 72 | `边缘服务器/1.7.2a` | 1.7.2a 已归档，核对是否应改指 `1.7.2b` 或标历史 |
| C3 | `Deployment/.opencode/tracking/rbDockerUpgrade.md` | 77 | `边缘服务器/1.7.1` | 核对来源指针是否应升至 `1.7.2b` |
| C4 | `Deployment/.opencode/tracking/rbIotServer.md` | 75 | `物联网服务器/1.7.0-ChengDu-Bank` | 核对是否为历史对照（若是则补明“历史/已归档”） |
| C5 | `Deployment/.opencode/tracking/物联网服务器1.7.0通用版发版.md` | 112, 114 | `边缘服务器/1.7.2a`、`边缘服务器/1.7.1` | 核对对照项是否为参考先例或需对齐 `1.7.2b` |
| C6 | `Deployment/.opencode/tracking/磁盘治理-日志容量.md` | 70 | `边缘服务器/1.7.1` | 核对是否应升至 `1.7.2b` 来源 |
| C7 | `Deployment/.opencode/tracking/部署包共性问题记录.md` | 49 | `边缘服务器/1.7.1` | 核对是否属历史对照，补明历史语义或升基线 |

#### D 类｜上游 Git 变更触发的疑似漂移（8 篇，medium，全部在工作区记忆根）

| # | 文档 | 上游近期变动文件与提交日期（晚于文档 `updated`） | 初步研判（待复核） |
|---|---|---|---|
| D1 | `workspaces/.opencode/tracking/log-output-edge-rule.md` | `rbEdgeServer` 多个客户端与入口 Go 文件（2026-12-23） | 核对近期 ACK 改造是否改变日志输出去向 |
| D2 | `workspaces/.opencode/tracking/rb_log_go.md` | `rbEdgeServer.go`（2026-12-23） | 核对是否误关联上游入口文件，或需更新 `updated` |
| D3 | `workspaces/.opencode/tracking/rb_trace链路分析.md` | `rblogserver` `rblogserver/internal/biz/trace.go`（12-24）、`rbEdgeServer`（12-23） | 高概率真实漂移（近期刚调整 ACK trace span 与属性） |
| D4 | `workspaces/.opencode/tracking/rbiotserver.md` | `visualdevice` 与 `data/` 相关 Go 文件（12-22 ～ 12-23） | 核对主台账现行事实/待办是否需同步 |
| D5 | `workspaces/.opencode/tracking/rblogserver.md` | `rb_log.proto`、`rblogserver/internal/biz/trace.go`（12-24） | 高概率真实漂移（proto 与 trace 刚有提交） |
| D6 | `workspaces/.opencode/tracking/rblog模块设计缺陷分析.md` | `rbEdgeServer/visualdevice/visualdevice.go`（12-23） | 核对是否已闭环可走 `doc_gov.py archive` 归档 |
| D7 | `workspaces/.opencode/tracking/rulego-send-ruleserver-慢链取证.md` | `rbEdgeServer`（12-23） | 944 行历史一次性取证（11-24），强烈建议评估直接归档 |
| D8 | `workspaces/.opencode/tracking/日志与链路治理.md` | `rblogserver` `AGENTS.md`、`run.yaml`、`spec.md`（12-24） | 与 B3 联动：先定任务去留，不浪费时间同步死任务 |

#### E 类｜归档冷存储历史断链（首次扫描 47 处 + 漏扫 1 处，medium；I6 修 21 处、I7 修 E2 2 处并将 E3 25 处降 low）

按故障类型拆为 3 组，避免混为一谈：

1. **E1｜Deployment 归档文档相对路径少写一层（21 处，集中在 4 篇；I6 已修复）**
   - `2026-11-16-物联网服务器1.7.1-生产部署问题记录.md`：**14 处**（11 张历史现场截图仍写单层 `../assets/...`，3 处仍写 `../../物联网服务器/...`，实际归档深了一层应为 `../../assets/...` 与 `../../../物联网服务器/...`）；
   - `2026-11-09-物联网服务器1.7.1-漏洞扫描问题记录.md`：**3 处**（2 处截图 + 1 处归档互链层级偏移）；
   - `2026-12-16-边缘1.7.2-ccp25不适用中央空调.md`：**3 处**（第 17 行 2 处少写一层 `../`；第 16 行 `SITE_RECORDS` 链接 1 处少写一层，因同行含“移除”触发历史语义过滤未进扫描）；
   - `2026-11-20-边缘服务器npc与DU改systemd.md`：**1 处**（第 15 行指向已归档的 `边缘服务器-1.7.1发版.md` 仍写 `../../tracking/...`）。
   - **修复价值高**：纯机械加深一层路径，不改历史事实，可立即恢复 15+ 张历史现场证据截图。
2. **E2｜工作区 `archive/tracking/log/` 断链（2 处；I7 已修复）**
   - `cache-pipeline-redesign.md:13`、`log-uplink-v2-文件队列.md:13` 指向已不存在的旧目标 `日志上行管线.md`，已核实其迁移为工作区记忆根的 rb_log_go.md（tracking/rb_log_go.md）并修复链接与 `superseded_by`。
3. **E3｜历史归档残留已迁走的旧知识库前缀（25 处；I7 已按方案 A 降为 low）**
   - 2026-12-23 知识库由工作区根迁入 `~/.config/opencode/practice/` 后，4 篇历史归档（`rbstorage/upsert-专题.md` 21 处、`rbstorage/upsert-契约与方案A.md` 2 处、`edge消息链路压测.md` 1 处、`Deployment` `1.7.x-CDB-Troubleshooting.md` 1 处）仍残留旧工作区相对路径前缀。
   - **口径（已拍板方案 A）**：不碰历史归档正文；`doc_gov.py` 对归档区未解析的 `Practice/` 旧知识库反引号路径降级为 `low`（活跃区仍 `medium`，归档区其他退役前缀仍 `medium`）。

#### F 类｜规则与文档 `link_scan` 存量死链（5 处）

| # | 文件 | 数量 | 原因 |
|---|---|---|---|
| F1 | `~/.config/opencode/workspaces/AGENTS.md:20` | 1 | 写了相对简写“wiki/memory/”（实际全路径在 `~/.config/opencode/practice/wiki/memory/`），`link_scan.py` 无法从 `workspaces/` 基准解析 |
| F2 | `practice/.opencode/archive/2026-12-19-context-consumption-audit.md`（原 `docs/`） | 4 | 历史冻结诊断报告中引用了 3 处已迁走的旧路径与 1 处已退役的旧文件名；当前 `link_scan.py` 仅排除记忆根 `archive/` 与 `rules-audit/references/audit/20*.md`，未排除按日期冻结报告 |

---

## 三、需求目标与验收标准（R1–R5）

| 需求 | 级别 | 目标与期望状态 | 验证方式 |
|---|---|---|---|
| **R1 活跃区半更新与断链清零** | **阻断** | A 类 4 处半更新、B1 2 处活跃断链、B2 主台账归档残留全部修复；双记忆根活跃文档 0 索引错位、0 活跃断链 | `doc_gov.py check` 对应规则 0 命中；`memory-lint` 双根 0 error |
| **R2 规则层静态扫描清零** | **阻断** | F1 路径改准；F2 确立规则仓历史冻结报告的扫描边界（移入 `practice/.opencode/archive/` 或由 `link_scan.py` 按日期前缀跳过历史快照） | `link_scan.py --budget` 输出 `0 dead`、退出码 `0` |
| **R3 停滞任务与活跃旧包引用收敛** | 非阻断（P1） | B3（50 天受阻任务）拍板收口；C 类 9 处逐一区分“升基线”或“显式标历史” | `doc_gov.py check` `archived_version_ref=0`、`archive_candidate` 清单仅剩有意保留项 |
| **R4 上游 Git 漂移复核与可归档收口** | 非阻断（P1） | D 类 8 篇工作区文档逐篇定性：过时一次性取证走 `doc_gov.py archive` 归档，活跃主台账与专题对齐最新代码事实 | `doc_gov.py check` `upstream_drift` 清零或仅剩已知待办 |
| **R5 归档区历史断链修复与工具微调** | 非阻断（P2） | E1 21 处归档路径偏移修通（截图恢复可见；I6 已完成）；E2/E3 确定统一口径（方案 A；I7 已完成）；`doc_gov.py` 保持高信噪比 | `doc_gov.py check` `broken_link` 清零或按约定收敛；单测全绿 |

---

## 四、后续分批改进方案（含优先级与停手线）

### 批次 P0｜零争议高收益速修（已完成 2026-12-24；I2 移至 P1）

- [x] **I1｜修复双记忆根活跃区半更新与断链**
  - **涉及文件**：`Deployment/.opencode/MEMORY.md`、`Deployment/.opencode/tracking/2026-12-19-边缘1.7.2b-rbEdge-vd恢复缺陷修复与补丁.md`、`workspaces/.opencode/tracking/rbEdgeServer.md`
  - **做法**：① `Deployment/.opencode/MEMORY.md` 归档计数 `17` → `20`，3 条索引日期对齐 `2026-12-24`；② 补丁追踪文档 2 处链接补全为两层父目录 `../../SITE_RECORDS/...` 并同步 `updated` 与索引日期 `2026-12-24`；③ 把 `rbEdgeServer.md:323` 的 pending 证据句从 T7（`## 待办` 内）移至同文档 `## 相关 tracking 文档`，保留证据并消除 `stale_todo_ref` 误报。
  - **验证**：`doc_gov.py check` 双记忆根 `archive_count_mismatch=0`、`index_date_mismatch=0`、`stale_todo_ref=0`、活跃 `broken_link=0`。

- [x] **I2｜拍板 50 天受阻任务去留（按 R3 移至 P1；2026-12-24 已完成：精简解阻）**
  - **涉及文件**：`workspaces/.opencode/tracking/日志与链路治理.md`
  - **做法**：快速读现行未决项，二选一：① 长期搁置则用 `doc_gov.py archive <doc> --status 已放弃` 预览确认后原子归档；② 仍要推进则精简范围并更新 `updated` 与明确 `blocker`。
  - **结果**：用户选择精简解阻——仅保留阶段一 D1-1～D1-4；D1-5 复核关闭；阶段二/三共 12 项列「暂缓项」并保留正文备查；`updated`→2026-12-24、`blocker` 明确为阶段一 4 项待拍板。
  - **风险**：低（需用户拍板）。

- [x] **I3｜规则仓 `practice/.opencode/` 记忆根落地 + `link_scan` 5 处存量死链清零（按 2026-12-24 讨论重设计）**
  - **涉及文件**：`practice/.opencode/MEMORY.md`、`practice/.opencode/archive/MEMORY-ARCHIVE.md`、`practice/.opencode/archive/2026-12-19-context-consumption-audit.md`、`practice/.opencode/archive/README.md`、`workspaces/AGENTS.md`（L20）、`skills/tracking-memory/scripts/doc_gov.py`（+ `test_doc_gov.py`）、`README.md`、`workspaces/README.md`、`skills/tracking-memory/SKILL.md` 及 references、`templates/tracking/feature-v1.md`、`skills/rules-audit/references/static-audit.md`
  - **做法**：① `practice/.opencode/` 作为规则仓（全局配置仓）记忆根，新增 `MEMORY.md`、`tracking/`、`archive/tracking/`、`archive/MEMORY-ARCHIVE.md`，`assets/` 沿用；`doc_gov.py` 把 `practice/.opencode/` 纳入跨根反链范围并支持根内相对 `GLOBAL_ROOT` 锚点，`memory-lint --repo ~/.config/opencode/practice` 同时校验；② 已冻结的 `2026-12-19-context-consumption-audit.md` 移入 `practice/.opencode/archive/`，资源链接改 `../assets/...`，`practice/.opencode/archive/README.md` 登记并修正旧记忆 skill 路径；F2 死链由 `practice/.opencode/archive/` 豁免自动消除，不加 `link_scan.py` 日期规则；③ `workspaces/AGENTS.md:20` 改为全路径 `~/.config/opencode/practice/wiki/memory/`；④ 修正 `tracking-memory` 相关残留章节引用/防膨胀规则指向/“立即触发 archive”措辞，补回状态机核心不变量；同步全局 README 与工作区 README 记忆根/工具说明。
  - **验证**：`link_scan.py --budget` `scanned 121 files ... 0 dead`、`rc=0`；`test_doc_gov.py` 7/7 OK；`practice/.opencode/` 根 `doc_gov.py check` 无 finding；`memory-lint` 三记忆根 `0 errors`。

- **P0 收口说明**：`2026-12-19` 报告已归档；本文件已移入 `practice/.opencode/tracking/` 作为规则仓记忆根的活跃任务文档，P1/P2 完成后按 `doc_gov.py archive` 收口。P0 完成后 `doc_gov.py check` 仍保留 C 类 9 处旧包引用、D 类 8 篇上游漂移、E 类归档历史断链（首次扫描 47 处；E3 实为 25 处，见 E 类）（均为既有 P1/P2 清单项），不属于 P0 验收范围。

### 批次 P1｜活跃文档真实性校准（按域分 2 小批，逐批确认）

- [x] **I4｜清理 Deployment 7 篇活跃文档的 9 处旧包引用（C1–C7；2026-12-24 已完成）**
  - **做法**：先逐条读取对应行上下文给出「升基线 vs 补历史标注」提案表，确认后批量修改并跑 `doc_gov.py check` 验证 `archived_version_ref=0`。
  - **结果**：C1/C4/C5/C7 补历史/归档标注；C2 升 1.7.2b `v1.109.81.zip` 并修 L59 客户端版本 26.1.7；C3 更新 1.7.2b/1.7.0 通用版 DU 1.2.13 指针；C6 更新三活跃包 logback 指针；`archived_version_ref=0`。
  - **附带收益**：顺手给 `部署包共性问题记录.md`、`nacos.md` 等跨多包综合文档按需补 1 行 frontmatter `sources:`（指向各活跃包 `CHANGELOG.md`），让后续发版自动触发漂移提醒。

- [ ] **I5｜复核工作区 8 篇上游漂移文档（D1–D8；D1–D5、D8 已完成，D6/D7 暂不归档）**
  - **做法**：先按性质分两拨——① 一次性历史取证/已闭环分析（`rulego-send-ruleserver-慢链取证.md` 944 行、`rblog模块设计缺陷分析.md`）：优先核实后走 `doc_gov.py archive` 归档，同步减少记忆体量；② 活跃主台账与现行机制（`rb_trace链路分析.md`、`rblogserver.md`、`rbiotserver.md`、`log-output-edge-rule.md`、`rb_log_go.md`）：只对照近期 commit 增量校准失真段落，不整篇重写。
  - **结果**：D1 计数/日志级别更新；D2/D5 复核记录与锚点修正；D3 span 表/锚点更新（含暂存区 ACK 改造标注）；D4 copylocks 锚点与数量修正；D8 由 I2 完成。D6/D7 经用户确认**暂不归档**，保留 active 与 2 条 `upstream_drift`（dry-run 已预览，后续可再拍板）。

### 批次 P2｜归档区断链清理与工具体验微调（停放区，不拦收口）

- [x] **I6｜机械修复 Deployment 4 篇归档文档的 21 处相对路径层级偏移（E1；2026-12-24 已完成）**
  - **做法**：仅修相对链接层级（单层 `../assets/` 改双层 `../../assets/`，双层包路径改三层），不动历史结论；修复后用 `doc_gov.py check` 校验 0 残留，恢复历史现场截图直览。
  - **结果**：4 篇 21 处已修（扫描可见 20 处 + `2026-12-16` 第 16 行 `SITE_RECORDS` 漏扫 1 处）；4 篇内 28 个 Markdown 链接实测 `missing=0`；`doc_gov.py check` 三根 `medium` 49→29（`broken_link` 47→27）。

- [x] **I7｜确定 E2（2 处）与 E3（25 处归档旧知识库路径）治理口径（方案 A；2026-12-24 已完成）**
  - **可选方案**：① **方案 A（推荐，省心不碰冷归档）**：只修 E2 2 处明确断链，在 `doc_gov.py` 中对冷归档区的旧知识库反引号路径降级为 `low`（活跃区仍保持 `medium` 严查）；② **方案 B（彻底对齐路径）**：用脚本把 4 篇归档中的 25 处旧前缀统一替换为 `~/.config/opencode/practice/...` 并验证目标存在。
  - **结果**：采用方案 A。E2 两篇归档链接改指工作区记忆根的 rb_log_go.md（tracking/rb_log_go.md）并同步 `superseded_by`；`doc_gov.py` 归档区未解析的 Practice 旧知识库反引号路径 `medium`→`low`（活跃区与其他退役前缀仍 `medium`）；补单测 1 条，`test_doc_gov.py` 8/8 OK；三根 `doc_gov.py check` `medium` 29→2、`low` 209→234（仅剩 D6/D7 `upstream_drift`）。

- [ ] **I8｜`doc_gov.py` 观察期小增强（按需，不做过度设计）**
  - **候选**：① `check` 增加 `--rule <name>` 与按记忆根分组汇总，输出更清爽；② 若后续出现新的高频误报路径模式，沉淀进 `doc-gov.json` 的 `ignore_rules` / `archived_paths`，不硬编码业务路径进全局脚本。

---

## 五、日常运转节奏（防问题复发）

1. **平时写/改文档**：仍走 `tracking-memory` 三模板算法与轻提醒，**不在日常编码时强制打断同步**；
2. **归档/改名**：一律走 `doc_gov.py archive` / `mv`（默认 `--dry-run` 预览，确认后 `--apply`），靠工具自动重算 `../` 与改齐双索引/反链，从根源杜绝 E1、A1 类人为漏改；
3. **发版或目录大迁改收口时**：按 AI 末尾 1 行轻提醒跑一次 `doc_gov.py check --repo ~/.config/opencode/workspaces --repo /mnt/d/platform/Deployment --repo ~/.config/opencode/practice`，勾选处理当批增量问题，把“几周攒一次大清扫”拆成“每次收口 3 分钟增量维护”。

---

## 六、待确认与下一步

**P0、P1、P2-I6/I7 已执行（2026-12-24）**：I2 精简解阻完成；I4 C 类 9 处清零；I5 D1–D5 复核/修正完成，D6/D7 经确认暂不归档；I6 E1 21 处归档相对路径修复完成；I7 方案 A 完成（E2 2 处修复，E3 25 处降 `low`）。计数修正：E1 实际 21 处（扫描可见 20 + 漏扫 1），E3 实际 25 处（原记 24）。当前 `doc_gov.py check` `high=0 medium=2 low=234 info=0`（`medium` 仅剩 D6/D7 `upstream_drift=2`，`broken_link` 已清零/降级）、`practice` 根无 finding，`memory-lint` 三根 `0 errors`，`test_doc_gov.py` 8/8 OK。下一步待拍板：

1. **P2 剩余**：I8（`doc_gov.py` 观察期小增强，按需）；
2. **D6/D7**：暂保持 active，2 条 `upstream_drift` 保留；后续若归档可再走 `doc_gov.py archive` dry-run → apply。

本轮未自动 commit；请指定下一批或单个条目后再按最小范围落地。
