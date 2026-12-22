---
title: Go io 包练手项目
type: task
domain: Go
tags: [Go, io, CLI, 标准库, 练手项目, mycat]
summary: 用 Go 标准库复刻 Linux 工具，掌握 io / flag / os / bufio 等核心包。10 个递进任务（编号 0-9 连续，含 3 个补充练手 myfile/errchain/mywrap）。
---

# Go io 包练手项目

<!-- STATUS: 2026-07-08 | Task 1 mycat 任务 1.1/1.2/1.3 done（实现+测试通过） | 编号规则：Task 0-9 连续，子任务 n.m | 路线图按"四件套+三层"重组为 3 阶段（阶段 0 前导 + 阶段 1-3 主流程） -->

> 用 Go 标准库复刻 Linux 工具，掌握 io / flag / os / bufio 等核心包。
> 进度来源：`go test -v`。测试通过 = 完成。

## 三阶段路线（按四件套密度递进）

- **阶段 1 — Reader 密集**：建立"Reader 是契约"肌肉记忆。所有项目签名严格用 `io.Reader` / `io.Writer` 而非 `*os.File`。
- **阶段 2 — Writer 密集**：从"只读"过渡到"读写配合"。**Seeker 唯一训练点**在 `mylog -f` 实现（Seek 到 EOF + 轮询）。
- **阶段 3 — 特殊**：识别"非 io.Reader 场景"——`os.ReadDir` / `io/fs` 不走 io.Reader 接口契约，建立"何时不用 io.Reader"的判断力。

- **阶段 1 补充 — 包装器小练手 `mywrap`**：`io.LimitReader` / `io.MultiReader` / `io.TeeReader` 三个轻量包装器 demo，配合 §四 包装器模式章节。

> Seeker 仅 mylog 涉及一次，未单设项目。如需加强 Seeker 训练，再补 `myseek`。

## 任务路线图


| 阶段 | # | 项目 | 场景 | Reader | Writer | Seeker | 包装/构造 | 系统层 | 错误处理 | 状态 |
|------|---|------|------|:---:|:---:|:---:|:---:|:---:|:---:|------|
| 0 前导 | 0 | `myfile` | `*os.File` 接口发现 | 高 | 高 | **✓** | ✗ | os.File | ✗ | 待开始 |
| 1 Reader 密集 | 1 | [`mycat`](mycat/) | 拼接文件输出 | 高 | 低 | ✗ | bufio.Scanner（包装） | os.File | 部分 | 任务 1.1/1.2/1.3 done |
| | 2 | `errchain` | errors 链小练手 | ✗ | ✗ | ✗ | ✗ | ✗ | 深 | 待开始 |
| | 3 | `mywrap` | 包装器小练手 | 高 | 中 | ✗ | io.LimitReader/MultiReader/TeeReader（包装） | 内存 | ✗ | 待开始 |
| | 4 | `mywc` | 行/词/字符计数 | 高 | 低 | ✗ | bufio.Scanner（包装） | os.File | ✗ | 待开始 |
| | 5 | `mygrep` | 正则搜索 | 高 | 低 | ✗ | bufio.Scanner（包装） | os.File | ✗ | 待开始 |
| 2 Writer 密集 | 6 | `mypass` | 密码生成器 | ✗ | 高 | ✗ | ✗ | ✗（内存） | ✗ | 待开始 |
| | 7 | `mylog` | 实时日志 | 中 | 高 | **✓** | bufio.Scanner（包装） | os.File | ✗ | 待开始 |
| | 8 | `mypipe` | 流式管道 | 中 | 中 | ✗ | io.Pipe（构造） | io.Pipe | ✗ | 待开始 |
| 3 特殊 | 9 | `mytree` | 目录树 | ✗ | 低 | ✗ | ✗ | ReadDir | ✗ | 待开始 |

---

## Task 0: `myfile` — `*os.File` 接口发现

**场景**：通过反射 + 类型断言，系统地挖出 `*os.File` 实现了哪些 io 包接口，并跑通基础三件套、Seeker 跳转、ReaderFrom/WriterTo 等典型 demo。为后续所有"工具复刻"（mycat/mywc/...）打"接口肌肉"基础——**不依赖第三方库，纯 stdlib**。

**前置阅读**：[§三 3.1 满汉全席策略：`*os.File` 实现的接口](../01-IO学习.md#三-io-包的契约) —— 8 个接口清单。

**目录与代码**：`lab/myfile/`（含 `main.go` / `main_test.go` / `go.mod`）。**代码骨架不预先创建，由你手写**——保留"边写边理解接口实现"的学习价值。

### 任务 0.1 — `*os.File` 实现的 io 接口清单
- 目标：用反射遍历 `*os.File` 类型方法，判断并打印它实现了哪些 io 接口
- 重点：跑通 `reflect.TypeOf((*os.File)(nil)).Elem()` 后用 `Implements(iface)` 逐个比对
- 对照接口：`io.Reader` / `io.Writer` / `io.Closer` / `io.Seeker` / `io.ReaderAt` / `io.WriterAt` / `io.ReaderFrom` / `io.WriterTo`
- **输出**：打印 `*os.File implements: Reader, Writer, Closer, Seeker, ReaderAt, WriterAt, ReaderFrom, WriterTo`
- 来源：[§三 3.1 满汉全席清单](../01-IO学习.md#三-io-包的契约)

### 任务 0.2 — 基础三件套 Read / Write / Close
- 目标：实际跑通 Read / Write / Close
- 操作：打开文件 → Write("Hello World") → Close → 重新打开 → ReadAll → 比对内容
- **验收**：写入和读出字符串一致
- 关键点：`defer file.Close()` + `ReadAll`（见 [§六 io.EOF 与 sentinel error 处理](../01-IO学习.md#六-ioeof-与-sentinel-error-处理)）

### 任务 0.3 — Seeker 跳转 + ReadAt 随机读
- 目标：用 `Seek(offset, whence)` 跳到任意位置；用 `ReadAt(buf, off)` 在指定 offset 读
- 操作：写入"Hello World"（11 字节）→ `Seek(6, 0)` 跳到 "World" 起点 → `Read(buf, 5)` 读 5 字节 → 验证 = "World"
- 进阶：`ReadAt(buf, 0)` 不动文件指针读开头 5 字节——验证 ReadAt 不影响 f_pos
- 关键点：`whence=0/1/2` 含义（参考 [02-单元测试.md §一 4 件套 Seeker](../../11-Go/testing/02-单元测试.md)）

### 任务 0.4 — ReaderFrom（从其他 reader 读入）+ WriterTo（写到其他 writer）
- 目标：用 `strings.Reader` + `*os.File` 测 ReaderFrom；用 `*os.File` + `bytes.Buffer` 测 WriterTo
- 操作：开 `*os.File` 写模式 → 调 `file.ReadFrom(strings.NewReader("data"))` → Close → 重新打开 → 调 `file.WriteTo(&buf)` → 验证 buf 内容
- 关键点：ReaderFrom/WriterTo 是 `*os.File` 满汉全席的一部分——给"零拷贝 / 系统优化"留接口
- 对照：[§四 4.4 io.Copy 三路分发](../01-IO学习.md#四包装器模式) 中 `src.WriteTo(dst)` 的第一路 fast path

### 任务 0.5 — 通用接口发现工具（综合）
- 目标：写一个 generic 函数，传入任何 `io.Reader` 类型，返回它实现的 io 接口列表
- 签名：`ImplementedIOInterfaces(r interface{}) []string`
- 操作：用反射遍历 `io` 标准库导出的接口类型，逐个 `Implements` 判定
- **验收**：
  - 传入 `*os.File` → 返回 8 个接口
  - 传入 `*bytes.Buffer` → 返回 6+ 个接口（Reader + Writer + ReaderFrom + WriterTo + ReaderAt + WriterTo + Seeker 等）
  - 传入 `strings.Reader` → 返回 Reader + ReaderAt + WriterTo + Seeker
- 关键点：写完后用 Task 0.1/0.2/0.3/0.4 涉及的所有类型验证工具函数

**运行与测试**（建好目录后用）：
```bash
cd myfile/
go test -v                          # 跑全部 5 个子任务
go run .                            # 跑 main 看接口清单
go doc os.File                      # 对照 stdlib 文档
```

**完成标志**：
- 5 个子任务的测试全部通过
- 通用接口发现工具能正确识别 `*os.File` 的 8 个接口
- 回到 Task 1 mycat 任务 1.1-1.3，理解 mycat 用的 `*os.File` 是"满汉全席"中的哪几个

---

## Task 1: `mycat` — 拼接输出文件

**场景**：多文件拼接查看；管道输入转发。

### 任务 1.1 — 读单/多文件
- 目标：`mycat a.txt` / `mycat a.txt b.txt` 输出文件内容
- 操作顺序：解析参数 → 循环处理每个文件 → 打开 → 读 → 输出 → 关闭
- 对照：`cat a.txt` / `cat a.txt b.txt`

### 任务 1.2 — 行号 `-n`
- 目标：`mycat -n a.txt` / `mycat -n a.txt b.txt`
- 操作顺序：`flag` 解析 `-n` → 逐行读取（`bufio.Scanner`）→ 每行前拼行号 → 多文件行号累加
- 对照：`cat -n a.txt` / `cat -n a.txt b.txt`

### 任务 1.3 — 管道输入
- 目标：`cat x | mycat` / `echo x | mycat -n`
- 操作顺序：检测 stdin（`os.Stdin.Stat()`）→ 无文件参数时读 stdin → 可与 `-n` 组合
- 对照：`cat x | cat` / `cat x | cat -n`

> **卡住信号**：`errCases` 用 `errors.Is` 断言失败？不要死磕，先做 [Task 2 errchain](#task-2-errchain--errors-链小练手) 学 `errors.Is`/`As` 工作原理，完成后回这里修通（应用"共享变量 sentinel"模式）

**学习信号（2026-07-09）**

**信号 1：抄 stub 模式丢了"共享 sentinel"绑定组件**

> 过滤压缩后的核心内容。自包含：未来读者能独立还原问题。

- **问**：errCases 测试为什么失败（`errors.Is` 返回 false）？
- **写**：`main_test.go:61, 64` 两次独立 `errors.New("read error")` —— 一次喂 `errReader.err`，一次喂 `wantErr`
- **暴露**：从 `11-Go/testing/02-单元测试.md:344-352` 抄 stub 模式（errReader + `errors.Is` 断言）时，关注了"形"（两处 `errors.New`），丢了"神"——原档用单一变量共享同一指针，`==` 比对才成功；两次独立 new 出来的 `*errorString` 指针地址不同，`errors.Is` 走指针比较（步骤 1）失败
- **解决方向**：让 `errReader.err` 和断言 `wantErr` 引用同一 `error` 值（包级 `var`、表内局部 `var`、闭包均可），不必固定形式
- **尚未修复**：errCases 当前仍失败

来源：[Q-A-2026-07-09.md](../../../Q-A/Q-A-2026-07-09.md)

观察倾向（参考）：模式迁移类 bug 习惯关注主对象（stub 类型），忽略"绑定组件"（共享 sentinel）。下次标准库模式迁移练习可重点查"共享变量"绑定。

---

## Task 2: `errchain` — errors 链小练手

**场景**：5 个 errors.Is/As/Unwrap 小练手，配合 [11-Go/docs/task.md](../../11-Go/docs/task.md) errors 专题。

**前置任务**：完成 Task 1 mycat 任务 1.3（errCases 失败是问题驱动）。完成本任务后**立即回 Task 1 mycat 修通 errCases**——应用"共享变量 sentinel"模式。

**目录与代码**：`lab/errchain/`（含 `go.mod` + 5 个子任务的源文件）。**代码骨架不预先创建，由你手写**——保留"边写边理解错误链"的学习价值。

### 任务 2.1 — `%w` 与 `%v` 对照实验（难度 ★★）
- 目标：肉眼验证包装方式对 `errors.Is` 的影响
- 构造 A（`%w` 包装）和 B（`%v` 包装）两条链，对比 `errors.Is` 结果
- 来源：[11-Go/docs/task.md §三 任务一](../../11-Go/docs/task.md)
- **文件**：`01_pct_v.go` + `01_pct_v_test.go`

### 任务 2.2 — 多层 `%w` 与 `Is` 顺序（难度 ★★★）
- 目标：理解 `Unwrap` 链的遍历顺序
- 构造至少三层包装，验证最外层与最底层 sentinel 的 `errors.Is` 关系
- **可选进阶**：`errors.Unwrap` 手写循环 vs `errors.Is` 对照
- 来源：[11-Go/docs/task.md §三 任务二](../../11-Go/docs/task.md)
- **文件**：`02_multi_wrap.go` + `02_multi_wrap_test.go`

### 任务 2.3 — 自定义类型 + `errors.As`（难度 ★★★）
- 目标：从链中提取具体类型与字段
- 定义 `type QuotaError struct { Limit, Used int }`，实现 `Error() string`
- 底层返回 `&QuotaError{...}`，中间用 `%w` 包两层，调用方用 `errors.As` 取出
- **负例**：链中不存在 `*QuotaError` 时 `As` 返回 `false`
- 来源：[11-Go/docs/task.md §三 任务三](../../11-Go/docs/task.md)
- **文件**：`03_custom_as.go` + `03_custom_as_test.go`

### 任务 2.4 — 实现最小 `Unwrap` 自定义包装（难度 ★★★★）
- 目标：理解标准库如何沿链查找——不依赖魔法，而是 `Unwrap()` 约定
- 定义 `type wrap struct { msg string; err error }`，实现 `Error() string` 与 `Unwrap() error`
- 验证自定义 `wrap` 与 `%w` 行为等价
- 记录「何时自定义 `Is` 方法」（进阶阅读）
- 来源：[11-Go/docs/task.md §三 任务四](../../11-Go/docs/task.md)
- **文件**：`04_unwrap.go` + `04_unwrap_test.go`

### 任务 2.5 — 从「字符串判断」迁移到 `Is`/`As`（难度 ★★★★，选做）
- 目标：体会设计动机
- 写「坏味道」示例：`strings.Contains(err.Error(), "not found")`
- 重构为 `sentinel` + `Is` 或 `*NotFoundError` + `As`
- 对比可维护性 / 国际化 / 包装后的正确性
- 来源：[11-Go/docs/task.md §三 任务五](../../11-Go/docs/task.md)
- **文件**：`05_str_contains.go` + `05_str_contains_test.go`

**运行与测试**（建好目录后用）：
```bash
cd errchain/
go test -v                          # 跑全部 5 个
go test -v -run TestPctV            # 单独跑任务 2.1
go doc errors.Is
go doc errors.As
```

**完成标志**：
- 5 个任务的测试全部通过
- 回到 Task 1 mycat 修通 errCases（用共享变量模式），跑 `go test -v` 全绿

---

## Task 3: `mywrap` — 包装器小练手

**场景**：3 个轻量 io 包装器 demo，配合 [§四 包装器模式](../01-IO学习.md#四包装器模式) 章节。

### 任务 3.1 — `io.LimitReader`
- 目标：构造一个 `strings.Reader`，用 `io.LimitReader(r, 3)` 限制只能读 3 字节
- 操作顺序：构造 reader → 包 `LimitReader` → `ReadAll` → 验证只读 3 字节
- 用途：截断流、读取前 N 字节

### 任务 3.2 — `io.MultiReader`
- 目标：3 个 `strings.Reader` 串成 `MultiReader`，验证按顺序读完所有数据
- 操作顺序：构造多个 reader → `MultiReader` → `ReadAll` → 验证拼接结果
- 用途：合并多个数据源

### 任务 3.3 — `io.TeeReader`
- 目标：从 `strings.Reader` 读，验证数据同时写入 `bytes.Buffer`
- 操作顺序：构造 reader + buffer → `TeeReader` → `ReadAll` → 验证 buffer 内容 == reader 原内容
- 用途：读时旁路（如读取同时哈希）

**目录与代码**：`lab/mywrap/`（含 `main.go` / `main_test.go` / `go.mod`）。**代码骨架不预先创建，由你手写**——保留"边写边理解包装器模式"的学习价值。

**运行与测试**（建好目录后用）：
```bash
cd mywrap/
go test -v
go build -o mywrap .
```

---

## Task 4: `mywc` — 行/词/字符计数

**场景**：日志统计行/词/字符数。

### 任务 4.1 — 按行计数 `-l`
- 目标：`mywc -l file.txt` 等同 `wc -l`
- 操作顺序：按行扫描 → 累加 → 输出
- 对照：`wc -l file.txt`

### 任务 4.2 — 词数 + 字符数 + 多文件总计
- 目标：`mywc file.txt`（默认全部）/ `mywc a.txt b.txt`（带总计）
- 操作顺序：切换扫描模式 → 多文件循环 → 总计累加
- 对照：`wc file.txt` / `wc a.txt b.txt`

---

## Task 5: `mygrep` — 正则搜索

**场景**：日志里找 ERROR 行，带行号、忽略大小写。

### 任务 5.1 — 基础正则匹配
- 目标：`mygrep "error" app.log` 输出匹配行
- 操作顺序：编译模式 → 逐行扫描 → 匹配 → 输出
- 对照：`grep "error" app.log`

### 任务 5.2 — 参数 `-n` `-i` `-c`
- 目标：行号、忽略大小写、只输出匹配数
- 操作顺序：参数解析 → 按开关调整行为 → 计数累加
- 对照：`grep -n -i -c "error" app.log`

### 任务 5.3 — 彩色高亮 + 多文件前缀
- 目标：`mygrep --color "func" *.go`，多文件加文件名前缀
- 操作顺序：ANSI 转义码 → 只高亮匹配子串 → 文件路径前缀
- 对照：`grep --color "func" *.go`

---

---

## Task 6: `mypass` — 密码生成器

**场景**：生成强密码，指定长度/数字数/特殊字符数。

### 任务 6.1 — 基础随机字符串
- 目标：`mypass -l 16` 输出 16 位随机字符
- 操作顺序：字符表 → 随机取下标 → 拼接
- 验证：16 位，多次运行不同

### 任务 6.2 — 约束生成
- 目标：`mypass -l 16 -d 2 -s 1` 至少 2 数字 1 特殊字符
- 操作顺序：约束先分配 → 剩余随机 → 整体打乱
- 验证：约束满足，分布均匀

### 任务 6.3 — 批量 + 字符集过滤
- 目标：`mypass -n 5`（一次 5 个）/ `mypass --no-similar`（排除 `0/O/1/l`）
- 操作顺序：循环生成 → 字符集过滤 → 输出
- 验证：5 个互异密码

---

## Task 7: `mylog` — 实时日志监控

**场景**：`tail -f` 实时看日志，同时过滤 ERROR 行单独存。

### 任务 7.1 — 读现有文件
- 目标：`mylog app.log` 输出当前全部内容
- 操作顺序：打开 → 读 → 输出
- 对照：`cat app.log`

### 任务 7.2 — tail -f 持续读新增
- 目标：`mylog -f app.log`，别人 `echo >> app.log` 时实时显示
- 操作顺序：记录当前大小 → 轮询大小变化 → Seek 到新位置 → 读新增
- 验证：新增内容立刻显示

### 任务 7.3 — 双写（屏幕 + 文件）
- 目标：`mylog -f -o errors.log app.log`
- 操作顺序：构造多路写入 → 写一次到多处
- 验证：屏幕和文件都有内容

### 任务 7.4 — 过滤
- 目标：`mylog -f -e "ERROR" app.log`，只显示 ERROR 行
- 操作顺序：匹配判断 → 决定是否输出
- 验证：只看到 ERROR 行

---

## Task 8: `mypipe` — 流式文本处理管道

**场景**：多阶段处理串联（filter → count → sort → top），全在一个进程里。

### 任务 8.1 — 单 stage（filter）
- 目标：`mypipe -filter "ERROR" app.log` 输出 ERROR 行
- 操作顺序：读源 → 匹配 → 写目标
- 对照：`grep ERROR app.log`

### 任务 8.2 — 两个 stage 串联（filter → count）
- 目标：`mypipe -filter "ERROR" -count app.log` 输出行数
- 操作顺序：源 → stage1 → 中间通道 → stage2 → 输出
- 验证：输出一个数字

### 任务 8.3 — 多 stage + 多 goroutine
- 目标：`mypipe -filter "X" -sort -top 10 app.log`
- 操作顺序：每个 stage 一个 goroutine → 用通道连接 → 主线程等所有完成
- 验证：top 10 排序后的行

### 任务 8.4 — 流式验证
- 目标：1GB 文件测试，验证内存恒定
- 操作顺序：跑大文件 → 监控内存
- 验证：内存占用平稳

---

## Task 9: `mytree` — 目录树

**场景**：项目目录深，想一眼看清结构。

### 任务 9.1 — 单层列出
- 目标：`mytree /some/path` 列出该目录下所有条目
- 操作顺序：读目录 → 遍历条目 → 输出
- 对照：`ls /some/path`

### 任务 9.2 — 递归 + 树形绘制
- 目标：完整树形输出，带 `├──` `└──` 缩进
- 操作顺序：递归遍历 → 维护深度 → 判断"是否最后一个"决定符号
- 对照：`tree /some/path`

### 任务 9.3 — 深度限制 + 统计
- 目标：`mytree -L 2 path`，末尾输出 `X directories, Y files`
- 操作顺序：深度参数 → 递归终止条件 → 计数器
- 对照：`tree -L 2 /some/path`

---

## 当前项目：mycat

- 路径：[mycat/](mycat/)
- 进度：任务 1.1/1.2 完成（实现 + 测试通过），任务 1.3 进行中
- 涉及 API：`os.File`、`bufio.Scanner`、`io.Copy`、`io.Reader/Writer` 接口契约

**运行与测试**：
```bash
cd mycat/
go test -v
go build -o mycat .
echo "hello" | ./mycat
./mycat -n a.txt
```
