---
type: reference
repo: platform
date: 2026-10-23
---

# 工具执行模板落地说明（2026-10）

> 2026-11-04 归档到全局 docs/archive；现行规则见 `AGENTS.md`、`skills/tool-first`、`skills/tool-audit`。

> 本文记录 `poll-until` / `build-test` / `db-query` 三个执行模板的设计、实施与验证过程。
> 上游依据：[工具调用分析与专用工具建议](tool-call-analysis-2026-10.md)；规则层见 [工具选择规则落地说明](tool-selection-rules-2026-10.md)。

## 1. 为什么做这三个

报告里最大的可操作项不是“缺工具”，而是“重复动作没有模板”：

| 证据 | 数字 |
|---|---:|
| 同会话重复命令 | 1,427 次多余 / 241 会话 |
| 单条 mongo 查询重复 | 211 次 |
| 另一条 mongo 查询重复 | 65 次 |
| 同一 grep 重复 | 62 次 |
| `go build ./... \| head` 系列 | 175 次变体 |
| DB CLI 调用 | 2,030 次（3.9%） |
| `docker exec` | 5,199 次 |

三个模板分别对应：

| 模板 | 解决的问题 | 形态 |
|---|---|---|
| `poll-until` | 等待状态时手工重跑 N 次，输出累积 | shell 脚本 |
| `build-test` | build/test 命令反复拼、`\| head` 截掉错误、DB 依赖不清 | slash command + 脚本 |
| `db-query` | DB 查询命令长、引号多、重复查询、凭据外泄 | slash command（只读） |

## 2. 设计决策

### 2.1 为什么 `poll-until` 是脚本，不是 command

- 它是确定性循环：间隔、总超时、条件匹配、最终输出截断，适合用 shell 实现。
- command 是提示词模板，让模型每次重新拼循环不可靠，也容易漏 `timeout`。
- 脚本不依赖模型解释，退出码明确（0/1/2/124/126/127）。

### 2.2 为什么 `build-test` / `db-query` 是 command + 脚本

- `build-test`：用户显式 `/build-test` 触发；背后调用固定脚本，避免模型重写 `go build`/`go test`。脚本负责检测 `Makefile`、执行、截尾、脱敏。
- `db-query`：用户显式 `/db-query` 触发；查询引擎/库/语句差异大，适合 command 做“选择 + 约束 + 输出格式”，不强行做一个万能 SQL 解析器。
- 两者都不做成 skill：skill 是模型按任务自动加载的“知识”，这两个是用户显式发起的“动作”。

### 2.3 与 `test-env` 的边界（关键）

本地数据库准备已经由 `test-env` skill 承担（`db.sh` / `mongo.sh` / `txsql.sh` / `status.sh` + `references/connection-info.md`）。本次明确：

| 责任 | 归属 |
|---|---|
| 起/停/初始化/健康检查 | `test-env` skill |
| 容器名、端口、用户、密码、库名、DSN | `test-env/references/connection-info.md` |
| 只读查询 | `db-query` command |
| build/test 执行 | `build-test` script/command |
| 通用等待/超时/输出收敛 | `poll-until` script |

因此：

- `db-query` **不自动起库**；容器未运行就停止并提示回到 `test-env`。
- `build-test --with-db` **只检查** `opengauss`/`txsql` 是否运行；未就绪 exit 3，不 `compose up`。
- `poll-until` 不关心 DB 生命周期；只重复执行调用方给的命令。
- 三者都不复制 `test-env` 的密码/端口/健康检查逻辑。

### 2.4 为什么 `db-query` 默认只读

- 本地测试库常被多个仓共用；误写会影响其他会话。
- 全局规则禁止未经同意的删除/破坏性操作。
- 写操作应走迁移脚本/明确变更流程，不应藏在“查询”命令里。
- 默认 `LIMIT 50`，避免把整表结果灌进上下文。

### 2.5 为什么 `build-test` 默认跳过 DB 测试

- 当前环境默认不保证 `opengauss`/`txsql` 在运行；直接跑 `make test` 会得到连接错误，误导为代码失败。
- 默认行为：构建必跑；`Makefile` 有 `test` 目标且 DB 未就绪时，明确输出 `TEST SKIPPED`，不假装通过。
- 需要测试时：先走 `test-env` 起库，再 `/build-test <repo> --with-db`。

## 3. 实施

### 3.1 `poll-until`

文件：`~/.config/opencode/scripts/poll-until.sh`

```bash
poll-until [options] -- <command> [args...]
```

选项：`--interval`（默认 10）、`--timeout`（默认 600）、`--expect`、`--fail-regex`、`--max-output`（默认 8192）、`--quiet`。

行为：

- 每轮输出写临时文件，最终只回显末尾 `max-output` 字节；
- `--expect` 命中即成功（不要求 exit 0）；
- 无 `--expect` 时 exit 0 即成功；
- 总超时 exit 124；命令不存在/不可执行 exit 126/127；
- `--fail-regex` 命中立即 exit 1。

示例：

```bash
poll-until --interval 5 --timeout 300 --expect 'status=done' -- \
  docker exec mongo mongo --quiet --eval 'db.job.findOne({_id:"x"})'
```

### 3.2 `build-test`

文件：

- `~/.config/opencode/scripts/build-test.sh`
- `~/.config/opencode/commands/build-test.md`

```bash
build-test [--repo PATH|NAME] [--build-only] [--no-build] [--with-db] \
           [--pkg PKG] [--run REGEX] [--timeout SEC]
```

行为：

- 有 `Makefile` 的 `build`/`test` 目标优先 `make`；否则 `go build ./...` / `go test ./... -count=1`；
- 失败只输出尾部 30 行，并对 DSN/密码做基本脱敏；
- 默认：构建必跑；`Makefile test` 存在且 `opengauss`/`txsql` 未运行 → 跳过测试并提示；
- `--with-db`：要求 DB 已运行，未就绪 exit 3，不自动起库；
- `--pkg` / `--run`：定向 `go test`，适合单包/单测。

### 3.3 `db-query`

文件：`~/.config/opencode/commands/db-query.md`

```text
/db-query <engine> <database> <query>
engine ∈ mysql | opengauss | tidb | mongo | txsql
```

行为：

- 先加载 `test-env` skill，读取 `references/connection-info.md`；
- 检查容器是否运行；未运行停止，提示回 `test-env`；
- 只读：拒绝 `insert/update/delete/drop/alter/truncate/create/grant/revoke/vacuum/reindex`；
- Mongo 只允许 `find/aggregate/count/distinct/explain`；
- 默认 `LIMIT 50`；输出表格/摘要，不打印密码；
- 记录已知差异：openGauss 绝对路径 + `LD_LIBRARY_PATH`；TXSQL 用宿主客户端；TiDB 用宿主 `mysql`；Mongo `authSource=rbiot`。

### 3.4 `test-env` 的配合改动

`~/.config/opencode/skills/test-env/SKILL.md` 新增“与外部命令的边界”：

- `db-query` / `build-test --with-db` 只读取连接信息与 `status.sh`；
- 不复制启动/初始化/健康检查；
- 环境未就绪时，外部命令提示回到 `test-env`，不自行 `compose up`。

## 4. 验证

### 4.1 `poll-until`

| 用例 | 结果 |
|---|---|
| `--expect done` + `echo done` | exit 0，1 次 |
| 无 expect + `exit 1` + timeout 3 | exit 124 |
| `--fail-regex boom` + `echo boom` | exit 1 |
| `--help` | exit 0 |
| `bash -n` | 通过 |

### 4.2 `build-test`

用 `/tmp/opencode/build-test-fixture`（Go 模块 + Makefile）验证：

| 用例 | 结果 |
|---|---|
| `--build-only` | exit 0，`[OK] build` |
| 默认（DB 未运行，Makefile 有 test） | exit 0，`TEST SKIPPED` |
| `--with-db`（DB 未运行） | exit 3，提示 test-env，不自动起库 |
| 故意写坏 Go 代码 + `--build-only` | exit 1，尾部 30 行含语法错误 |
| `bash -n` | 通过 |

### 4.3 `db-query`

- command 的 frontmatter、参数表、只读关键字、5 种引擎模板已静态检查；
- 当前本机没有运行中的 `mysql`/`opengauss`/`tidb`/`mongo`/`txsql` 容器，**未做端到端查询验证**；
- 验证前置：用 `test-env` 起库后，执行 `/db-query mysql test_db "select 1"`，再测 openGauss/TXSQL/Mongo 各一条；
- 未验证项已在 §6 标注，不能当“已实测”。

### 4.4 文档与索引

- `memory-lint -repo .`：0 new errors / 0 new warnings；
- 新文档 Markdown 表格检查：0 处列数错误；
- `MEMORY.md` 已新增索引；
- 未安装任何 CLI/MCP，未改 `opencode.jsonc`。

## 5. 使用方式

```bash
# 等 DB/任务状态
~/.config/opencode/scripts/poll-until.sh --interval 5 --timeout 300 \
  --expect 'status=done' -- <command>

# 构建 + 测试（当前目录）
~/.config/opencode/scripts/build-test.sh

# 指定仓 + 测试需要 DB（先 test-env 起库）
~/.config/opencode/scripts/build-test.sh --repo rbiotserver --with-db

# 只读查询（先 test-env 起库）
/db-query opengauss test_db_pg "select count(*) from t_log"
/db-query mongo rbiot 'db.forever.find({}).limit(5)'
```

## 6. 风险与回滚

| 风险 | 处理 |
|---|---|
| `poll-until` 的 `--expect` 正则写错，导致提前成功/超时 | 先用单次命令验证输出；正则加锚点；`--fail-regex` 兜底 |
| `build-test` 默认跳过测试被误读为“测试通过” | 输出 `TEST SKIPPED` + 缺哪个容器；需要测试用 `--with-db` |
| `db-query` 误执行写操作 | 默认只读 + 关键字拒绝；写操作走迁移流程；不做 `--write` |
| 连接信息漂移 | 只认 `test-env/references/connection-info.md`；不在命令里复制密码/端口 |
| 容器未启动 | 外部命令停止并提示 test-env，不自动 `compose up` |
| `db-query` 端到端未验证 | 起库后补 5 引擎冒烟；未验证前只当模板用 |

回滚：

- 删除 `~/.config/opencode/scripts/poll-until.sh`、`build-test.sh`；
- 删除 `~/.config/opencode/commands/build-test.md`、`db-query.md`；
- 回退 `test-env/SKILL.md` 的“与外部命令的边界”段；
- 不影响运行，只是回到手动命令。

## 7. 复跑与后续

两周后按报告 §8.4 复跑工具审计，重点看：

- 同会话重复多余是否从 1,427 降到 ≤1,000；
- v2 检索占 shell 是否从 38.8% 降到 ≤30%；
- edit oldString 失败是否从 449 降到 ≤300；
- peak context p90 是否从 360K 降到 ≤330K。

后续可选：

- `db-query` 五引擎端到端冒烟（需 test-env 起库）；
- `build-test` 支持 `MATRIX` 自定义 DB 组合；
- 若规则/模板仍不降指标，再评估 `tool-guard` warn-only plugin。
