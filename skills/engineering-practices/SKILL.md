---
name: engineering-practices
description: 代码与脚本工程实践原则：错误不吞、显式依赖注入、标准库优先、不做无谓封装、契约与实现一致。写/改/重构业务代码、运维部署脚本及代码审核前加载。
---

# engineering-practices — 工程实践原则

> 本 skill 是工程实践原则的唯一真相源；`AGENTS.md` §3 只负责触发，具体定义、反例、自检都在这里。
> 配置单源见工作区 `AGENTS.md` 的「工程约束」；启动 fail-fast / 数据库时间约定见各仓 `AGENTS.md`；测试走 `tdd`；审核流程走 `code-review`。

## 错误不吞

**定义**：错误是控制流的一部分，必须被看见、被传递、被判定；不允许静默、忽略、只打日志就继续。

- 每个 `err` 必须有去向：返回、包装，或明确记录并说明"为什么可以继续"。
- 包装用 `fmt.Errorf("...: %w", err)` 保留错误链；哨兵用 `%w` + `errors.Is`，不用 `errors.Cause` + `==`。
- 底层不 panic，逐层返回 error，由 `main` 统一处理。
- 禁止 `_ =` 忽略，除非是明确的 best-effort，并在注释里写清失败可接受的理由。
- `log.Error` 之后继续跑，等于吞错；日志不能替代返回。

**反例**：取到 err 却判断了别的变量，401/403 变成空配置，最后以误导性 panic 收场；加载失败只打日志不返回，空 map 被当成正常；`rows.Close()` 用 `_ =` 忽略。

**自检**：`grep -rn "_ =" --include=*.go`；逐个 `if err != nil` 分支看是返回、包装还是静默；依赖故障时错误信息能否直接告诉人"缺什么、怎么修"。

```go
// 反例: 吞错
cfg, err := loadConfig()
if err != nil {
    log.Errorf("load config: %v", err)
}
use(cfg) // cfg 可能是 nil

// 正例: 带上下文包装, 上层判定
cfg, err := loadConfig()
if err != nil {
    return nil, fmt.Errorf("load config: %w", err)
}
```

## 依赖注入

**定义**：依赖是显式参数，不是隐式全局；谁装配、谁使用，一眼能看出来。

- 禁止用全局变量传状态；DB、Redis、配置、时钟、logger 都走构造函数或结构体字段。
- `init()` 不做 IO、不连库、不读远程配置。
- 装配集中在 `main` / `buildApp`，业务层只接收依赖，不自己去找。
- 测试替身通过参数传入，不魔改包级变量。
- 接口由使用方定义，需要什么声明什么，不预造大接口。

**反例**：包级 `var db *sql.DB` 被测试直接赋值；`init()` 里连 Nacos，失败就 panic，测试无法构造；业务函数内部读全局配置，依赖被藏起来。

**自检**：`grep -rn "^var .*\*sql.DB\|^var .*Client" --include=*.go`；`grep -rn "func init()" --include=*.go`；这个函数能不能只靠入参在测试里跑起来？

```go
type Service struct {
    repo   Repository
    clock  Clock
    logger *slog.Logger
}

func NewService(repo Repository, clock Clock, logger *slog.Logger) *Service {
    return &Service{repo: repo, clock: clock, logger: logger}
}
```

## 标准库优先

**定义**：能用标准库解决就不引第三方；能不引依赖就不引。

- Web 服务优先 `net/http`；能不引框架就不引。
- 新增依赖前先证明标准库做不到，并检查它的 `go` 版本声明与维护状态。
- 不为了"功能全"引入大而全的库；不为了"统一"自造轮子。
- 依赖越少，升级、漏洞、构建链成本越低。

**反例**：为简单路由引入完整 Web 框架；为"以后可能换实现"引入抽象层 + 第三方库；`go mod tidy` 意外升级 Go 版本。

**自检**：这个依赖能否用几十行标准库替代？新增依赖的 `go.mod` 声明是否兼容当前 Go 版本？依赖是否真的被多处使用，还是只包了一层？

## 不做无谓封装

**定义**：抽象只为解决已经出现的问题，不为"未来可能"预支复杂度。

- 一层能解决不加两层；不做只转发的 wrapper。
- 接口由调用方定义，需要什么声明什么；不为测试导出生产符号。
- 一个接口只承担一个职责；职责混了就拆，不为"聚合"硬塞。
- 简单的函数 + 数据结构优于复杂接口/继承体系。
- 规则和文档同理：少而可执行，不堆 checklist。

**反例**：调查文档 539 行砍到 50 行、规则文件 489 行砍到 100 行；大范围机械替换一次性铺开被整体撤回；为"统一风格"整文件重写，把存量风格一起改掉。

**自检**：这个接口有几个实现，只有一个是否还需要接口？这个 wrapper 除了转发还做什么？这个抽象现在不用，未来多久会用（说不清就不建）？

```go
// 反例: 只转发的 wrapper
type UserRepoImpl struct{ db *sql.DB }
func (r *UserRepoImpl) Find(id int64) (*User, error) { return r.db.FindUser(id) }

// 正例: 需要抽象时, 由调用方定义小接口
type UserFinder interface {
    Find(ctx context.Context, id int64) (*User, error)
}
```

## 契约与实现必须一致

**定义**：代码是运行时行为的唯一真相源；契约（公开 API / spec / 协议）是调用者依赖的承诺。注释和契约都必须与实现一致。

- **注释 / 示例 / 内部说明**：以代码行为为准。代码正确 → 更新注释；注释表达的是预期行为而代码不符 → 按 bug 处理，不把注释改成 bug 的样子。
- **公开 API / spec / 协议**：以契约为准。代码必须兑现；要改契约，走变更流程并通知调用方，不能靠改代码静默改变承诺。
- **意图不明**：先取证（spec / git 历史 / 调用方 / 测试），再询问用户；禁止把 bug 行为写成契约。无法确认时先询问用户，同意后才登记 tracking，不擅自二选一。
- 每方法注释自包含完整语义（入参 / 返回 / no-op / 哨兵值）；契约是承诺，不是代码的逐行翻译，实现满足承诺即可。

**自检**：注释里的 no-op/哨兵/错误分支，代码是否真的这么做？代码里的特殊分支，契约是否写了？改了行为却没改注释 / 契约，是否同一提交内补齐？删功能时是否 grep 了注释、spec、MEMORY 里的引用？

## 编辑与检查节奏

- **同一文件 3 次阈值**：同一文件第 3 次 edit 前先停下来输出 ≤5 行变更清单（要改哪几段、验证什么），或改用一次 write/脚本；连续 read/edit 同一文件 3 次以上照此执行；≥10 次禁止继续增量 edit，改脚本一次写回；批量文档追加算一次变更。
- **批量改动/迁移**：单文件 edit ≤5 次，>10 个文件改用脚本；动手前先出清单 + diff 再执行（与上条的 3 次停顿阈值、≥10 次硬禁并行执行）。
- **重复检查合并**：同一目标连续 3 条以上检查命令（`grep` / `sed` / `ls` / `git diff` / `git status`）合并成一次调用或一个脚本，避免来回往返。
- **长文档先定结构**：改大型 README / 规则文档前先列章节和事实清单，再一次写回；不要边改边反复全文重读。

## 编译产物落 bin/

- 可执行产物（二进制、镜像 tar 等）输出到所属仓库/模块的 `bin/`，不散落在仓库根或源码目录。
- 对应 `.gitignore` 忽略 `bin/`（沿用 `[Bb]in/`）；新建仓库首次产出前补。
- 存量不追溯；项目级 AGENTS / 构建脚本另有约定的从其约定。

## 脚本执行时间

**定义**：**落盘脚本**（`sh/*.sh`、补丁脚本、kit 脚本）必须在开头输出 START（`date`），结尾输出 END（`date`）与耗时秒数；失败退出也要输出（优先 `trap ... EXIT`），且不改变脚本退出码。可单独执行的 `sh/*.sh` 必须输出 START/END/耗时；仅由父脚本统一计时的检查子脚本可在脚本头显式注明豁免（如 `pre_check.sh` 由 `install.sh` 统一计时）。

```bash
START_TS=$(date '+%F %T'); START_EPOCH=$(date +%s); echo "START=$START_TS"
# ... 主逻辑 ...
END_TS=$(date '+%F %T'); echo "END=$END_TS ELAPSED=$((END_EPOCH-START_EPOCH))s"
```

- 临时命令块（给用户粘贴的一次性块）只在长操作（备份 / 切换 / 验收 / 观察）加起止时间；短只读块不加。

**自检**：脚本开头/结尾是否输出 START/END 与耗时？失败路径（`exit`/错误）是否也输出且不改变退出码？临时块是否只在长操作加时间？补丁/部署脚本交付前除 `bash -n` 外，须执行至少一次 `set -u` 路径实跑（`--check` 或本地 mock）防运行期未绑定变量错误，并跑 `grep -qE 'START=|ELAPSED=' <script>`（未豁免脚本查漏计时）。

## 与其他 skill 的关系

| 内容 | 单一源 |
|---|---|
| 测试规范 | `tdd` skill |
| 审核流程 / 清单 / 不变量 | `code-review` skill |
| 配置单源 | 工作区 `AGENTS.md` 的「工程约束」 |
| 启动 fail-fast / 数据库时间 | 各仓 `AGENTS.md` |
