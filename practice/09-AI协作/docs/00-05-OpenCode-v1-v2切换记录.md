---
type: analysis
repo: Practice
tags: [opencode, v1-vs-v2, 版本选型, 预研, 迁移, 稳定性, release-channel]
date: 2026-09-23
status: 已切换 v2（2026-09-28 v2.0.18 → 2026-10-20 v2.0.32，观察期；回滚与排障线索见 §切换实施记录；全局插件已双兼容改造，见 §插件双兼容改造；session-viewer 二期适配见 §session-viewer v2 适配二期）
---

# Q: opencode 该从 v1.18.32 切到 v2 吗？（功能 vs 稳定性）

> 2026-11-04 从 `Practice/.opencode/tracking` 迁入；原文为 2026-09-23 的 v1/v2 选型与切换记录。

## 背景

- 本地安装：`opencode` **1.18.32**，路径 `~/.opencode/bin/opencode`，由 v1 curl 安装脚本装入（默认目录 `$HOME/.opencode/bin`）；非 npm 全局安装（`npm ls -g` 无 opencode）。
- 触发：听说 opencode v2 有不少改进，评估是否切换（功能 / 稳定性 / 迁移成本）。

## 结论（TL;DR）

- **维持 v1.18.32，暂不切换。** v2 功能确实更强，但版本非常新（2.0.0 距调研日仅 ~12 天），且是带明确 breaking change 的一代。
- **v1 仍是官方"稳定/推荐"通道**：npm `opencode-ai` 的 `latest` = 1.18.32；GitHub `releases/latest` = v1.18.32；且 v2 发布后 v1 仍在继续发版。
- 想尝鲜只在"可回滚"前提下试（见 §决策）。

## 两条发布通道（2026-09-23 实测）

| 维度 | v1（当前所在） | v2 |
|------|---------------|----|
| npm 包 | `opencode-ai` | `@opencode/cli`（换了包名） |
| npm `latest` | 1.18.32（2026-09-21） | 2.0.14（2026-09-22） |
| GitHub releases/latest | v1.18.32 | **无 release 对象**（只有 tag v2.0.x；`releases/tags/v2.0.0` → 404） |
| curl 安装 | `https://opencode.ai/install` | `https://opencode.ai/v2/install` |
| brew | `anomalyco/tap/opencode` | `anomalyco/tap/opencode-v2` |
| 其他渠道 | Scoop/Choco/pacman(opencode)/mise/nix | Docker `ghcr.io/anomalyco/opencode:2.0.0`；Arch `paru -S opencode-beta` |
| 文档 | opencode.ai/docs | opencode.ai/v2/docs |

**节奏信号**：

- v2：2.0.0（09-11）→ 2.0.14（09-22），**11 天 15 个正式版本**（平均每天 1~2 个补丁）；另数百个 `0.0.0-dev-*` / `0.0.0-beta-*` 快照。npm dist-tags：`latest=2.0.14`、`beta=0.0.0-beta-19507`（09-12 旧快照）、`dev=0.0.0-dev-20033`。→ 仍在快速收敛期。
- v1：1.18.31（09-14）、1.18.32（09-21），**v2 发布后仍在发版** → 未停维。

## 功能差异（v2 是一次大重写）

- **新架构**：Effect 重写核心；System Context（`AGENTS.md`/skills 作为可动态更新的上下文源，会话中途可更新）；**持久化 session 事件流**（durable events + replay）；每用户常驻**共享后台 server**（客户端连同一 server）。
- **新交互**：`opencode pair`（网页端）、`opencode mini`（极简 TUI）、会话 tabs、**背景 subagent**、类型化的有序 `permissions`、`opencode run`（自动化）、`opencode debug paths`、`opencode uninstall`。
- **新 API**：新插件 API；新 server API + 客户端（`@opencode/client`）。
- **配置**：CLI 设置从分层的 `tui.json(c)` 合并为单一全局 `~/.config/opencode/cli.json`（首次启动自动迁移）。

## 稳定性 / 迁移风险

- **不能并存**：v1/v2 都叫 `opencode` 命令；**v2 curl 安装会覆盖 v1 二进制**；包管理器装的 v1 需先卸载。
- **三大 intentional breaking changes**（官方 migrate-v1）：① 插件 API ② server API 与客户端 ③ 终端客户端配置文件。
- **声明"意图兼容"的部分**：配置位置相同；V1 配置格式仍支持；agents/commands/skills/MCP/`AGENTS.md` 继续可用；原生 v2 配置格式为**可选**。
- **具体坑**：
  - V1 插件在 v2 **完全不执行**，需按新插件 API 重写；
  - `CLAUDE.md` 回退不再识别（仅 `AGENTS.md`）；
  - `lsp` 配置被接受但**不运行**；
  - 部分 v1 字段被忽略并告警：`logLevel`、顶层 `subagent_depth`、`compaction.tail_turns`、`compaction.prune`、若干 provider/model/experimental 字段。
- **官方措辞信号**：迁移指南要求"用于日常前先验证，并保留 v1 环境"→ 尚非"装完即忘"的稳定态。
- **生态信号**：Arch 包名直接叫 `opencode-beta`；v2 距 2.0.0 仅 ~12 天。

## 决策（2026-09-23）

> **已被推翻（2026-09-28）**：用户主动拍板切换 v2 并完成实施，见 §切换实施记录。本节判据与可回滚路径在实施中被沿用（备份→装 v2→验证），保留作决策沿革。

- **维持 v1.18.32**。本仓库依赖 `.opencode/` 项目定义（agents/commands/skills/MCP）与 `opencode.json`，v1 无痛；不值得为赶新特性承担 breaking change + 高频补丁风险。
- **切换判据（满足任一再考虑切）**：
  1. 明确需要 v2 独有能力（背景 subagent / 持久会话事件流 / `opencode pair` / 新权限模型）；
  2. 不依赖 V1 插件、也不依赖调 v1 server API 的集成；
  3. v2 版本节奏转缓（如连续数日无 `x.y.z` 补丁）或官方文档去掉"先验证再日常"的表述。
- **若切换，走可回滚路径**：
  - 零成本试用：`npx @opencode/cli@latest`（不落盘）；
  - 正式安装：先 `cp ~/.opencode/bin/opencode ~/.opencode/bin/opencode-1.18.32.bak`，再跑 v2 安装；回滚即把备份拷回；
  - 想并存：`OPENCODE_INSTALL_DIR=$HOME/.opencode-v2/bin` 装到独立目录并重命名二进制，靠 PATH 顺序切换。

## 切换实施记录（2026-09-28，WSL Ubuntu）

### 决策变更

- 用户主动决定切换 v2（v2 正式版发布后跟进），推翻 09-23 "维持 v1" 结论；非 §决策 判据 1~3 触发。
- 实施走 §决策 预案的可回滚路径，全程无破坏性操作（mv 备份，未 rm）。

### 实施步骤与实测结果

| 步骤 | 命令/动作 | 实测结果 |
|------|----------|---------|
| 1. 备份 v1 | `mv ~/.opencode/bin/opencode ~/.opencode/bin/opencode-v1` | 备份在位（185MB，v1.18.32） |
| 2. 装 v2 | `curl -fsSL https://opencode.ai/v2/install \| bash` | 原地写入同一路径 `~/.opencode/bin/opencode`，**PATH 零改动** |
| 3. 验证 | `opencode --version` | **v2.0.18**（2.0.18 > 09-23 时 latest 2.0.14，仍在高频补丁期：5 天 +4 patch） |

- 环境：WSL Ubuntu = Linux (glibc) 通道；v2 不支持 Windows 原生包管理器，WSL 不受影响。
- 遗留物：`~/.opencode/bin/opencode2`（47 字节包装脚本，`exec 同目录 opencode`，早期并存实验残留，无害，回滚时注意别混淆）。
- 配置：`~/.config/opencode/opencode.jsonc` 原样沿用（v1/v2 位置相同）；**尚未见 `cli.json`**（tui.json→cli.json 合并在首次 v2 启动时自动发生，留意首次启动）。

### 观察期 watch 清单（出问题按此排查）

1. ~~**插件失效（最高优先）**~~ **已处理（2026-09-28，见 §插件双兼容改造）**：原判"4 个插件"是 v2 扫描口径（含伪插件目录 kdco-primitives）；v1 实际只扫顶层 `plugins/*.{ts,js}`，即 memory-sync.js / notify.ts（+ 当时 npm 的 system-prompt-logger，现已本地化）。四条均已处置。
2. **`lsp` 配置被接受但不运行**：依赖 LSP 上下文的功能表现异常先查这里。
3. **`CLAUDE.md` 回退不再识别**：仅认 `AGENTS.md`；本仓库及全局均已用 AGENTS.md，理论无影响。
4. **v1 字段忽略告警**：`logLevel`、顶层 `subagent_depth`、`compaction.tail_turns`、`compaction.prune` 等——启动日志出现忽略告警属预期，非故障。
5. **回滚约束**：v1/v2 共用 `~/.config/opencode`，观察期内勿把配置改写成 v2 原生独有形态，否则 v1 回去后会不兼容。

### 插件双兼容改造（2026-09-28）

**方案**：官方 "Support V1" 双形态——单文件 default 同时提供 `setup(ctx)`（v2）与 `server(input)`（v1，≥1.18.29 支持对象入口）；两套实现各写各的，hook 不自动翻译。用户拍板采用。（否决：① v2-only 重写、回滚靠 git 恢复旧文件；② v1/v2 各放一份文件，两版会各自报另一份的加载告警。）

**逐条处置**：

| 条目 | 处置 | v2 侧实现 |
|------|------|-----------|
| `kdco-primitives/index.ts` | 改名 `index.ts.disabled` | 无人引用的 barrel；v1 目录扫描本不含子目录，v2 会把它当插件 → 改名后两版均不加载 |
| `memory-sync.js` | 双实现 | `ctx.session.hook("context")` 注入 `event.system` + `ctx.tool.hook("execute.after")` 追加 `event.result.content` |
| `notify.ts` | 双实现 | 抽 `createNotifyRuntime(deps.getSession)`；`ctx.event.subscribe`（事件名归一 `session.execution.failed`→`session.error`）+ `ctx.tool.hook("execute.before")`；setup 返回 abort+清理 |
| `opencode-system-prompt-logger` | 本地 fork `plugins/system-prompt-logger.ts`（双实现），`opencode.jsonc` 摘除 npm 项 | 注册 context/compaction/generate/title 四个请求 hook，写 JSONL |

**v2 JSONL 落点**：`~/.local/share/opencode/log/system-prompt/YYYY-MM-DD.jsonl`，行字段 `{time, session_id, provider_id, model_id, kind, message}`（对齐 session-viewer `logfile.Record`）。**遗留：session-viewer 需加 JSONL 解析分支**。

**关键坑**（回滚/续做参考）：

- 文件型插件 v1 对象分支强制要求 `id`；default 对象含 `id` 但不含 `server()` 会让 v1 直接抛错。
- v1 目录扫描 glob 是 `{plugin,plugins}/*.{ts,js}`（**仅顶层文件**）；v2 额外扫描子目录 `index.ts`。fork 必须放顶层文件（这就是"4 个插件"口径误差的来源）。
- 记忆提醒注入对 v1 是"模型可见、插件日志未必可见"：v1 hook 按插件顺序串行，prompt-logger 的记录可能是注入前快照——验证要用"模型确认"，不能只看日志。

**验证证据（2026-09-28）**：

- v2：`GET /api/plugin`（location=/home/yyboo）三个本地插件均 `active`；日志无 `failed to load plugin`；JSONL 实测落条且 `message` 含 `[记忆协同]`（端到端：注入 + 记录）。
- v1（1.18.32 备份二进制）：`opencode run` 冒烟无插件加载错误；prompt-logger 记录落盘（含 title 辅助请求）；模型回答确认系统提示含 `[记忆协同]`。
- 备份：`/tmp/opencode/plugins-backup-20260928/`（改造前 plugins 全量 + opencode.jsonc + git diff 快照）。

### session-viewer v2 适配（2026-09-28）

**已完成（日志侧）**：`internal/logfile` 双源解析——v1 logfmt（`*.log`）+ v2 JSONL（`system-prompt/YYYY-MM-DD.jsonl`）；JSONL `kind` 映射 `context→main`、`title→title`、`compaction/generate` 原样（仅 main 参与配对）；跨来源合并后按时间**稳定排序**（原为按文件名序）。对外契约（`Records`/`Prompt`/全局 index）不变。测试：logfile 4 个新用例 + web 端到端配对用例（fixture DB + JSONL sink）。

**关键发现（DB 侧，当日适配）**：v2 起新会话只写 `session_v2`/`session_message`（旧 `session`/`message`/`part` 停写；v1 二进制仍写旧表）。viewer 原先只读旧表 → v2 原生会话不可见。**用户拍板方案 A（全量可见），store 已改双代读取**：
- 会话：`session_v2` ∪ 旧表未迁移行（字段同形直接 UNION；迁移会话以 v2 行为准）；
- 消息/部件/用户输入/上下文聚合：按会话所在代分发（v2 → `session_message`，role=type、seq 为序、部件内嵌 `$.content`、工具输出在 `state.content`；旧 → message/part 现状路径）；
- 迁移会话以 `session_message` 为权威（旧表副本忽略，防重复）；改名/删除双表同改（只删一处会残留）。
- 测试：store 新增 6 组 v2 用例（可见性/消息部件/用户输入/上下文聚合/改名删除/迁移会话去重+双表清除）。
- **真机验证**：v2 会话可见（196 消息）、25 条 assistant 配上 JSONL `llm_log`、提示词分段还原 21310B、context 曲线 191 点。

README 已同步：§数据源事实（v2 日志源 + DB v2 双代读取）、§8 配对/数据源、API 表 index 说明、目录树。

### session-viewer v2 适配二期：UI 层 + 2.0.x 漂移（2026-10-20，v2.0.32）

**背景**：一期（9-28）只覆盖 DB/日志读取的 API 层，前端没跟；验证也是 API 级（数字对即认为通过），浏览器从未渲染过 v2 会话。本次实机核查发现 viewer 对 v2 会话基本不可用，且 2.0.x 漂移引入列表 500。

**实测问题与修复**（全部有测试钉住，`go test ./...` 绿）：

| 问题 | 根因 | 修复 |
|------|------|------|
| 列表/详情 500（`converting NULL to string`） | `session_v2.title` 可为 NULL（2.0.24 起 title 生成失败，实测 2 行） | sessionUnion 可空列全 COALESCE（title/directory/agent/model/cost/tokens——夹具还顺带暴露 cost/tokens NULL 同样炸扫描） |
| v2 消息全部显示 `?` + 用户消息 `(no renderable content)` | v2 `data` 无 role（在 type 列）、用户正文在 `$.text` 无 parts | `Message` 增顶层 `role`（v1 取 `$.role`，v2 取 type）；前端读 `m.role`，用户消息回退渲染 `data.text` + `data.files` chip |
| 工具名 `tool`、输出空 | v2 part 是 `{name, state.content[]}`，前端读 v1 的 `{tool, state.output}`；迁移会话 part 已被转成 v2 形态 → 994 个历史会话同病 | 前端 `name ?? tool`；`toolOutput()` 兼容 output 串与 content 数组（text parts 拼接，无 text 落 JSON） |
| 曲线点跳错页 | v2 ContextStats 的 `index` 是 assistant 序号非会话序号（482 消息会话漂移 1~35） | 抽 `conversationIndex()`：v1 全 message、v2 user/assistant/compaction 建 id→序号映射，tokens/top_parts/compactions 共用 |
| compaction 标记丢失 | v2 compaction 是顶层 `session_message` 行，统计只扫 `$.content` | v2 增查 `type='compaction'` 行进 Compactions；消息流渲染 role=compaction 分隔条（summary 可折叠）；v1 part 渲染琥珀标记行（2026-10-20 拍板：compaction 从"不渲染"改为标记，README §4 已改） |
| subagent 会话刷屏 | 1120 会话 376 个带 parent_id | `top=1` 仅主会话（UI 默认勾选"仅主会话"） |

**拍板记录（2026-10-20）**：synthetic（system-reminder）/system（AGENTS.md 变更通知）行**隐藏**（不进消息流、不进序号/计数）；compaction 曲线+消息流都做标记、摘要可折叠；P0+P1+P2 全做。

**防复发**：store `Open`/`OpenFromDB` 启动探测 6 张依赖表（session/message/part/todo/session_v2/session_message），缺失即报"storage schema drift——opencode 升级改了存储结构？"，替代逐请求 SQL 报错；夹具表补 `parent_id` 列；新增 8 组回归测试（NULL title / TopOnly / v1 role / v2 role+compaction 行 / user-inputs 序号含 compaction / context 序号回归钉 / API role 契约）。

**真机验证（v2.0.32，7.2GB 活库）**：列表 200；top 过滤 1124→748；NULL title 详情 200；v2/迁移会话 role+user text 正常；482 消息会话曲线首点 index=1（与 SQL 对照一致）；迁移会话 compaction index=33 与消息流第 34 条精确对齐（跳转数学闭环）；list/context/messages 全部 <100ms。

**教训**：「适配完成」必须以浏览器渲染验证为准，API 数字对 ≠ UI 对；前端无测试框架，靠 README 需求档案 + 真机 checklist 兜底。

### 回滚路径

```bash
mv ~/.opencode/bin/opencode ~/.opencode/bin/opencode-v2
mv ~/.opencode/bin/opencode-v1 ~/.opencode/bin/opencode
opencode --version   # 应回到 1.18.32
```

## 待办 / 下次复核

- [x] **观察期验证（切换后首次使用重点）**：models / credentials 加载、agents / commands / skills / MCP 是否正常，以及 v1 插件静默失效范围（见 watch 清单 1）。→ 插件部分 2026-09-28 完成双兼容改造并双向冒烟（§插件双兼容改造）；其余项待续。
- [x] 评估全局 4 个 v1 插件（kdco-primitives / memory-sync / notify）按 v2 新插件 API 重写的成本与必要性 → 已处置：双兼容改造（含 system-prompt-logger 本地 fork）。
- [x] session-viewer 适配 v2 JSONL 日志源 → 已实现（2026-09-28，见 §session-viewer v2 适配）。
- [x] session-viewer 的 DB 侧 v2 适配（方案 A，2026-09-28 用户拍板并实现）：store 双代读取，v2 原生会话可见（见 §session-viewer v2 适配）。
- [ ] 定期复查 `@opencode/cli` 补丁节奏，转缓（连续数日无 x.y.z）可视为收敛信号。
- [ ] 迁移参考：官方 `migrate-v1` 含逐字段对照（`share` / `permissions` / `agents` / `commands` / `skills` / `mcp` / `compaction` / `providers` / `models`）。

## 来源

- OpenCode 主文档（v1，顶部含 v2 公告）：https://opencode.ai/docs
- OpenCode v2 文档：https://opencode.ai/v2/docs
- Migrate from V1（官方迁移指南）：https://opencode.ai/v2/docs/migrate-v1
- v2 CLI 文档：https://opencode.ai/v2/docs/cli
- GitHub releases（v1.18.32 为 latest）：https://github.com/anomalyco/opencode/releases
- GitHub tags（v2.0.14 等）：https://github.com/anomalyco/opencode/tags
- CONTEXT.md（V2 架构语义，dev 分支）：https://github.com/anomalyco/opencode/blob/dev/CONTEXT.md
- npm registry：`opencode-ai` / `@opencode/cli`（dist-tags 与发布时间）
