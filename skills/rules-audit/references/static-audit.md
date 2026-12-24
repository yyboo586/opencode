# 规则/文档静态体检（阶段 1）

> 归属：`rules-audit` 阶段 1；本文件是规则/文档静态体检细则的唯一真相源。
> 报告与基线规范见 [audit/README.md](audit/README.md)；skill 体检见 [skill-audit.md](skill-audit.md)。

## 1.1 范围、死链与预算红线

只扫以下路径（不在 9p 工作区根全树 find）：

- 全局：`~/.config/opencode/AGENTS.md`、`README.md`、`skills/*/SKILL.md`、`skills/*/references/**/*.md`、`adapters/agy/plugin/`（`skills/*/SKILL.md`、`skills/*/references/**/*.md`、`agents/*.md`）
- 外部托管外 skill：`~/.agents/skills/`（存在时扫描并告警）
- 工作区与项目：`~/.config/opencode/workspaces/{AGENTS,README}.md`、各仓 `AGENTS.md`/`CLAUDE.md`（含 `z_rb/*`）、仓内 `<repo>/.opencode/skills/*`（跳过生成类 `openspec-*`）
- 记忆库（不计入常驻规则 token，按 1.3 体检）：工作区记忆根 `MEMORY.md` + 活跃 `tracking/`（各记忆根各自维护；不再有 `memory/` 层）；相邻说明 `z_archive/README.md`、记忆根 `assets/*/README.md`
- 排除：`practice/.opencode/archive/`、记忆根 `archive/`、`z_archive/` 历史内容不报现行死链；记忆库 `archive/` 正文不审，只核索引/链接。

统一执行脚本完成死链 + 阶段 1/2 静态预算体检（替代手工估值）：

```bash
python3 ~/.config/opencode/skills/rules-audit/scripts/link_scan.py --budget [--json]
```

- 硬红线（发现即退出码 1）：死链、单规则文件 `>= 24,000B`、非排除 skill `description > 150 tok`。
- 软告警（退出码 0）：每仓三层叠加（全局+工作区+仓）相对 `20,000 tok` 预算（`>= 15k` WARN / `>= 18k` HIGH）、单篇 `SKILL.md > 4,000 tok`、复合技能链 `> 8,000 tok`、`~/.agents/skills/` 托管外 skill。
- 死链解析基准、ambiguous 过滤与历史否定行跳过规则由 `scripts/link_scan.py` 维护；扩展规则时直接改脚本，不现写临时脚本。

## 1.2 事实核对、双源与常驻决策

- **错误事实**：版本号、命令、端口、路径与 `package.json`/`go.mod`/脚本/README 交叉核对；不能确认标「未验证」。
- **重复/双源**：按「状态 / 位置 / 模板 / 授权 / 索引 / 工具」六类检查是否跨层以命令式重复写出；机制规则留 skill，`practice/.opencode/`/README 只留事实/示例/指针，仓 `AGENTS.md` 只留仓级差异。
- **决策矩阵**：`KEEP`（项目特有、跨任务、违反即事故，压缩措辞）/ `MOVE`（任务型、低频、细节多，迁 skill 并留 2–4 条不可协商硬规则）/ `CUT`（重复、过时、可从代码/README 取得；用 `mv` 至 `/tmp/opencode/` 前查余量，禁 `rm`）。仓级规则不迁工作区/全局；高频规则不迁 skill。

## 1.3 记忆库体检

按工作区文档 README「记忆层」列出的每个记忆根，先跑 `memory-lint`，再跑：

```bash
python3 ~/.config/opencode/skills/tracking-memory/scripts/doc_gov.py check \
  --repo <记忆根> [--repo <另一记忆根>] [--stale-days 60] [--json]
```

- 仅对脚本 high/medium 命中项与 `deploy-prep`/`run-local`/API/schema/版本类文档做定向深读核对，不每轮全量逐篇重审。
- 规则仓根 `practice/.opencode/` 随 `memory-lint --repo ~/.config/opencode/practice` 校验；其余记忆根改后跑 `memory-lint --repo <记忆根父目录>` 与 `doc_gov.py check`，遵守 `tracking-memory` 授权/索引同步。

## 1.4 阶段 1 输出、闸门与验证

- 输出：问题索引（编号 / 一句话 / 严重度 / 位置）→ 确认后再展开证据与方案；规则内容类改动给出 KEEP/MOVE/CUT 表、前后 token 及 P4 核对结论。
- 严重度：高 = 规则冲突/会误导行为；中 = 死链/过期事实/双源；低 = 措辞/重复/噪音/锚点候选。
- 验证：`link_scan.py --budget` 0 死链、0 硬违规（单规则 `<24,000B`、非排除 skill `description ≤150t`）；记忆库体检已跑（`memory-lint` + `doc_gov.py check`）。
- 写入报告阶段 1 后停下确认；确认后改，改后验证引用/脚本/相关测试并回报，再等「下一阶段」。
