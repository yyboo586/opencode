---
title: 记忆机制重构：DB 蒸馏 + 生成式索引
type: note
topic: memory-mechanism-db-distill
date: 2026-10-20
updated: 2026-11-04
repo: global
summary: 早期记忆 DB 蒸馏与生成式索引设计历史（已被现行 tracking-memory 与 session skill 取代）
template: fact-todo-v1
---

# 记忆机制重构：DB 蒸馏 + 生成式索引

> 2026-11-04 归档为设计历史：文档模型/归档策略已由 memory-mechanism v3 取代；待执行部分转为 session-distill skill（尚未创建）。

> 2026-10-20 设计定稿，**尚未实施**。本文是唯一实施依据；设计讨论过程不入库。
> **2026-10-24 更新**：文档模型 / 状态枚举 / 归档策略三节已由 `~/.config/opencode/memory-mechanism.md` v2 取代（tracking 只放进行中/受阻、终态移 `archive/tracking/`、模板 task-v1）。本文仅保留「DB 蒸馏 + 生成式索引」待执行部分。
> 与 `tracking/design-memory-lint-and-memory-panel.md`（校验层）互补，边界见 §3。

## 1. 问题（实测）

| 现象 | 数据 |
|---|---|
| 索引膨胀 | `MEMORY.md` 26.5KB / 80 行，最长行 3062 字符，约 **6.4k–9.5k tokens**，每会话必读 |
| 文档泛滥 | `tracking/` 274KB / 18 份；其中已闭环/已结案 11 份仍在 |
| 链接腐烂 | 22 个链接 **5 个失效**（文件已删、条目未删） |
| 格式漂移 | 11 份 frontmatter 用了 **3 套字段**；5 份无 frontmatter |
| 每轮注入 | `memory-sync.js` 每次模型请求注入 ~110 token；每次 edit/write 再提醒 ~80 token |

根因（四层，逐层叠加）：

1. 索引承担摘要职责——违反 `memory-mechanism.md` §19「只存路径 + 状态词」
2. 闭环不退出索引——§22/§28「不删除、保留原地」，机制上只涨不消
3. 记录依赖模型自觉，无确定性兜底
4. 记录按会话切片、不按主题 → 同主题散落多篇

## 2. 目标架构

```text
会话进行中
  ├─ 不写 tracking
  ├─ compaction 触发 → 插件落盘原始对话（确定性，不靠模型）
  └─ 阶段边界 → 模型更新结构化检查点（目标/状态/下一步）

按需（用户说"整理"并指定范围）
  └─ skill 读 opencode.db
       ├─ 范围解析：单会话 / 主题 / 时间 / 组合
       ├─ 候选会话确认（必选）
       ├─ 抽 user + assistant 文本 → 查重
       ├─ 提案产物（≤3）→ 用户勾选（必选）
       ├─ 草稿 → 双审 → 裁决修正
       └─ 落盘（强制锚点）→ 更新 .distilled.json

每次会话开始
  └─ 插件注入生成的索引（≤800 token，每会话一次）
```

**核心原则：DB 是源，文档是派生物。** 模型不再碰索引；蒸馏可重跑。

## 3. 与既有任务的关系

`tracking/design-memory-lint-and-memory-panel.md` 已落地 L1/L2：

| 层 | 归属 | 职责 |
|---|---|---|
| L1 `memory-lint`（Go CLI + pre-commit） | 既有任务 | 校验索引条目格式、长度、死链 |
| L2 `memory-guard.ts`（插件） | 既有任务 | MEMORY.md 写入前后比对 hash，新增错误回滚 |
| L3 生成式索引 + DB 蒸馏 | **本任务** | 决定「写不写、写什么、怎么组织」 |

**待决冲突**：索引改为生成后，guard 校验手写条目的路径将失效。实施时应让生成器复用 `memory-lint` 的规则实现，而非并存两套校验。

## 4. 关键决策

| 决策 | 结论 | 理由 |
|---|---|---|
| memory MCP | **放弃** | 被动存储，无法自动记录；新链路不需要 |
| Node 升级 24 | **不升** | 原为 MCP v2.0.0 要求，随 MCP 一起取消 |
| 索引 | 脚本生成，模型不写 | 长度/格式确定性可控 |
| 记录时机 | 会话中不写，按需蒸馏 | 避免碎片与每轮开销 |
| 数据源 | `opencode.db` | 全量、连续、可重跑 |
| 存量 18 份文档 | **不动**（不补 frontmatter、不合并） | 降低一次性风险；索引降级为「路径 + H1」 |
| 旧索引处置 | 存档后重写 | `.opencode/archive/MEMORY-2026-10-20.md` |
| 产物类型 | knowledge / task / howto | 按用途分；不加第 4 类 |
| 专题建模 | `topic` 字段 + task 内决策台账 | 不加类型，靠字段聚合 |
| 用户选择 | 范围 + 产物双重显式确认 | 防止自动倒文档 |
| 审稿 | 两个只读 subagent，不同镜头，主 agent 裁决 | 正交覆盖失真/缺失 |

## 5. 文档模型

frontmatter（新文档必填）：

```yaml
---
title: TDSQL 复合主键 1503
type: knowledge            # knowledge | task | howto
topic: tdsql               # 专题聚合键，同 topic 不重复建篇
status: 现行                # 见下表
date: 2026-10-20
repo: Practice
summary: 复合主键必须显式命名，否则建表报 1503   # ≤40 字
source_sessions: [ses_xxx, ses_yyy]
---
```

| 类型 | status 枚举 | 存放 | 适用 |
|---|---|---|---|
| `knowledge` | 现行 / 待验证 / 已过时 | `memory/` | 是什么、怎么工作 |
| `task` | 进行中 / 待实测 / 待决策 / 已修复 / 已闭环 / 已放弃 | `tracking/` | 做了什么、为什么、决策台账 |
| `howto` | 现行 / 待验证 / 已过时 | `memory/howto/` | 下次怎么做 |

### task 固定结构

```markdown
## 决策台账
### D1 采用方案 C（2026-09-23，采纳）
依据：双后端实测，DDL 转换开销比 A 低 40%
被否：
- 方案 A（不划算）：需改 4 个仓库，工期 3 天
  失效条件：统一母本后可重新评估
- 方案 B（不可行）：openGauss 不支持 IF NOT EXISTS 加索引
失效条件：MySQL 升到 8.0.13+ 后需重新验证

## 排查路径          ← 只留分叉点，≤5 条
- 假设 A → 排除：字段类型推断为 42P38
- 假设 B → 排除：连接串已禁用 SSL
- 假设 C → 命中：复合主键未命名

## 结果
## 遗留
```

### 保留阈值

| 对象 | 保留 | 丢弃 |
|---|---|---|
| 被否方案 | 投入过评估（数据/实验/权衡）、曾被采纳后替代、历史高频重提 | 一眼排除的猜想、违反硬约束的明显不可行项 |
| 否因 | 必填，且标类型：不可行 / 不划算 / 优先级 / 已替代 | 只写「未采用」 |
| 排障过程 | 分叉点（假设 → 否因/命中）、最小复现证据 | 操作流水、重复验证、工具原始输出 |
| 跨时间结论 | 每条带日期，冲突并列不覆盖 | 「已验证」这类丢时间的表述 |

**失效条件** 是最高价值字段：环境/版本变化后需要重新评估的触发点。

## 6. 蒸馏流水线（11 步）

```text
① 触发        自然语言（"整理一下"）
② 范围解析    单会话 / 主题 / 时间 / 组合 → 候选列表 → 用户确认（必经）
③ 分析        读 DB 抽文本 → 查 topic 查重
④ 提案        ≤3 条：类型 | 标题 | 目标 | 动作（新建/追加/合并）| 摘要
⑤ 选择        用户显式勾选（必经）；未选记 skipped，下次重新提案
⑥ 草稿        仅内存，不碰文件系统
⑦ 双审        并行两个只读 subagent，互不可见
               A 失真：哪些陈述源文不支持
               B 缺失：源文有、文档没有的关键信息
⑧ 裁决        双标必改；单标回源引用才能驳回；双无通过
⑨ 落盘        只写选中项；每条结论强制锚点（source_sessions 或验证命令）
⑩ 收尾        更新 .distilled.json → 重建索引
⑪ 交付        文档 + 审稿报告 + 可疑清单（≤5 条）
```

`.distilled.json` 三种结果：

| outcome | 下次行为 |
|---|---|
| `produced` | 不再提案 |
| `skipped` | 保持未处理，重新提案 |
| `none` | 不再提案，可手动重评 |

## 7. 范围解析

主题检索实测（`opencode.db` 6.8GB / 1125 会话 / Practice 250）：

| 检索层 | 数据量 | 耗时 | 命中（TDSQL 示例） |
|---|---|---|---|
| 标题 LIKE | 1125 行 | <10ms | 3 |
| 用户消息 LIKE | 7.5MB / 1.1 万条 | 0.25s | 49 |
| 助手文本 LIKE（限时间窗） | 2 万条 / 7 天 | 0.08s | 48（默认不用） |

**只查标题会漏 94%**。策略：

```text
变体扩展（模型生成 3-6 个：缩写/别名/错误码/表名）
→ L1 标题 + L2 用户消息
→ 排除 produced
→ 候选 >20 要求缩小范围
```

SQL 模板：

```sql
-- 标题
select id, title, time_created from session_v2
where directory like '<cwd>%' and title like ?;
-- 用户消息
select distinct session_id from session_message
where type='user' and json_extract(data,'$.text') like ?;
-- 抽取（排除 reasoning/tool）
select json_extract(j.value,'$.text') from session_message m,
  json_each(json_extract(m.data,'$.content')) j
where m.session_id=? and m.type='assistant'
  and json_extract(j.value,'$.type')='text';
```

## 8. 审稿

| 镜头 | 只回答 | 输出 |
|---|---|---|
| A 失真 | 哪些陈述源文不支持 | 行号 + 文档原句 + 源文原句 + 判定（矛盾/无依据/过度概括） |
| B 缺失 | 源文有、文档没有的关键信息 | 源文位置 + 缺失内容 + 影响 |

必查项（B）：决策台账存在 / 被否项含否因类型 / 失效条件 / 排查路径 ≤5 条。

裁决：**一票否决**，不做多数表决。单标时主 agent 必须回源并引用原句，禁止以「我认为没问题」驳回。

执行方式：`memory-reviewer` 子 agent（只读），两次并行，prompt 内联完整镜头，禁止读对方报告。

## 9. 交付物

```text
~/.config/opencode/
├── opencode.jsonc                    memory-reviewer 子 agent（edit/write deny）
├── skills/memory-distill/
│   ├── SKILL.md                      11 步流程 + 两个确认点
│   └── references/
│       ├── knowledge.md              机制/边界/验证方式/已排除的说法/时间标注
│       ├── task.md                   决策台账 + 分叉点 + 结果 + 遗留
│       ├── howto.md                  前置/步骤/验证/失败处理
│       ├── review-distortion.md      审稿 A
│       ├── review-omission.md        审稿 B（含 4 个必查项）
│       └── queries.md                SQL 模板
├── scripts/memory-index.mjs          扫 frontmatter → 生成索引（≤3KB）
└── plugins/
    ├── memory-sync.js                每会话注入一次 + 写入校验 + 未蒸馏计数
    └── memory-checkpoint.js          compaction hook 落盘原文

Practice/.opencode/
├── MEMORY.md                         生成（≤3KB，顶部打生成标记）
├── memory/howto/                     新建
├── archive/MEMORY-2026-10-20.md      旧索引存档
├── .distilled.json                   produced / skipped / none
└── .checkpoints/                     compaction 落盘（gitignore）
```

索引生成规则：

```text
有 frontmatter：终态 status 不进索引；其余按 date 倒序
无 frontmatter（存量）：只列「H1 标题 + 路径」于「历史文档」节
硬上限 3KB，超出按日期截断并标注
```

## 10. 分阶段实施

| 阶段 | 内容 | 验收 |
|---|---|---|
| P1 | 索引生成 + 注入 + checkpoint 落盘 | ① 索引 ≤3KB、旧索引存档 ② 每会话只注入一次 ③ 存量 18 份 diff 为空 ④ checkpoint 只含对话文本 |
| P2 | 蒸馏 skill（范围→提案→选择→落盘） | ⑤ 主题召回 3+49 ⑥ 候选未确认不读正文 ⑦ 提案阶段无文件变化 ⑧ 只选部分仅落选中项 ⑨ 「都不要」记 skipped ⑩ 二次蒸馏「无新增」 ⑪ 每条结论有锚点 ⑫ 跨时间带日期 |
| P3 | 双审 + 裁决 | ⑬ 两审输入相同、互不可见 ⑭ 单标裁决含源文引用 ⑮ 审稿报告随文档交付 |

P1 独立可用：每会话上下文从 ~1 万 token 降到几百。

## 11. 待决事项

- **archive 策略冲突**：既有任务定「只归档条目、文档留 tracking/ 避免断链」；本设计早期定「闭环文档移 archive/」。实施时二选一，建议沿用既有策略（生成索引可修链，但跨文档引用仍会断）。
- **guard 与生成索引边界**：索引生成后，`memory-guard` 的手写校验路径失效，需明确由生成器调用 lint 规则。
- **存量文档是否补 frontmatter**：当前决定不补；若后续要统一索引质量，需一次性补头（正文不动）。
- **主题蒸馏跨时间合并**：冲突结论并列 + 日期，但「何时应视为替代而非冲突」仍需人工判定。

## 12. 下一步

切 build agent，从 P1 开始：

```text
1. git diff .opencode/MEMORY.md（确认在途改动）
2. 存旧索引 → 跑生成器 → 对比前后体积（停，验收）
3. 改 memory-sync.js → 验证注入与校验
4. 加 memory-checkpoint.js → 制造一次 compaction 验证落盘
5. 写 skill 与检查表
6. 首次真实蒸馏（停，验收）
```
