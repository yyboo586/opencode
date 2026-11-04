# 编码价值观（详细参考）

> 本文件是 `AGENTS.md` §3 的详细版：常驻规则见 `AGENTS.md`；这里保留完整规则、反例与代码示例，写代码/审核时按需加载。
> 2026-11-04 从 `AGENTS.md` 拆出，目的是降低每轮常驻上下文；规则本身不变。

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

## 配置单源

**定义**：一个值只有一个权威来源；其他位置都是派生或渲染结果，不允许手改。

- 配置项、版本号、超时常量、DDL、字符集/排序规则，各自只能有一个真相源。
- 派生配置由渲染生成，不把生成物再手改。
- 文档里写明"唯一真源在哪"；部署包里不能藏第二份默认值。
- 环境差异用显式变量或渲染表达，不靠"本地改一份"。
- 改配置走同一入口，改完校验渲染结果。

**反例**：Nacos 下发 `run.yaml` 与本地 `run-test` 各写一份，`TEST_DB` 代码根本不读；向导每次保存重新生成配置，把手补的 host/port 洗掉；版本号在 `build.sh`、README、CHANGELOG 各写一遍。

**自检**：同一个 key 全仓 grep，是否多处定义？部署包里是否有第二份默认配置？改一个值需要改几个地方（大于 1 就是双源）？

> 延伸：版本单源（build.sh 提取）、DDL 单源（代码为真相源，`initdb/` 是镜像）、超时单源（常量文件），都是同一条价值观。

## 启动 fail-fast

**定义**：关键依赖缺失、非法、结构不匹配时，启动必须失败；不允许带病运行、静默降级、读缓存兜底。

- 必填配置缺失或非法 → 返回 error，`main` 退出，错误里写清缺什么、怎么修。
- 不在启动路径做重活（大表 DDL、全量迁移）；DDL 与启动解耦，单步独立预算。
- 结构不匹配只读预检查 + fail-fast，不自动 ALTER；错误内联可执行的手工 SQL。
- 不允许"Nacos 不可用就读本地 cache/明文配置"的兜底。
- 健康检查要探真实依赖，固定返回 pong 不算。

**反例**：缺配置给默认值继续跑，问题延后到业务路径；启动链 5s 总预算 + 生产建索引，首启必 panic；结构不匹配自动迁移，失败中途留下半套表。

**自检**：删掉一个必填配置，服务是否起不来且报错可操作？启动日志能否看出连了哪个地址、哪个库、哪个 schema？启动路径有没有全表扫描、建索引、数据迁移？

```go
func buildApp(ctx context.Context) (*App, error) {
    cfg, err := loadConfig()
    if err != nil {
        return nil, fmt.Errorf("load config: %w", err)
    }
    if cfg.Server.HTTP.Timeout <= 0 {
        return nil, fmt.Errorf("server.http.timeout must be > 0, got %s", cfg.Server.HTTP.Timeout)
    }
    return newApp(cfg)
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

**定义**：契约（注释 / spec / API 文档）描述调用者可以依赖的行为，实现必须兑现；两者不一致就是缺陷，不允许"注释归注释、代码归代码"。

- 每方法注释自包含完整语义（入参/返回/no-op/哨兵值）。
- 契约是承诺，不是代码的逐行翻译；实现满足承诺即可，允许实现自由度。
- 契约与实现不一致时，先判定哪边符合真实意图，不允许默认以代码为准改注释，也不允许默认以注释为准改代码：
   - 纯文字/签名漂移（改名、示例过时）：直接修契约，注明依据。
   - 行为语义不一致（错误、边界、no-op、哨兵、幂等、权限）：先取证（spec / git 历史 / 调用方 / 测试），带证据和候选方案询问用户真实契约，再改代码或契约。
- 禁止把 bug 行为写成契约；无法确认时先询问用户，同意后才登记 tracking，不擅自二选一。

**自检**：注释里写的 no-op/哨兵/错误分支，代码是否真的这么做？代码里的特殊分支，契约是否写了？改了行为却没改契约，是否同一提交内补齐？删功能时是否 grep 了注释、spec、MEMORY 里的引用？
