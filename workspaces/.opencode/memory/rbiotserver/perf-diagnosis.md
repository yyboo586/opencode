---
title: rbiotserver 性能分析 Q&A
type: knowledge
topic: rbiotserver-perf-diagnosis
status: 现行
date: 2026-08-31
updated: 2026-11-04
repo: rbiotserver
summary: pprof 采证、慢因归因与 mock 复盘的 Q&A
---

# Q1: "服务慢"的 pprof 采证+解读工作流怎么跑一次到位？

> 2026-11-24 随本仓 memory/ 迁回工作区 `memory/rbiotserver/`。

## 现场

- replay 双 server 重放 230 万条需 2~3h（~250 条/s），要定位 4ms/条 花在哪
- 一次采证脚本跑单文件 59484 条 → both 实测 412 条/s；三轮复测 412→709→924（根因与对账本体见 `debug-replay-slow-diagnosis.md`）

## A: 采证清单（七件套，脚本 `cmd/replay/collect-evidence.sh` 一键并行采集）

| 证据 | 命令/来源 | 回答的问题 |
|---|---|---|
| goroutine debug=2 快照 ×3（间隔 10s） | `curl :7460/debug/pprof/goroutine?debug=2` | 这一瞬间谁在等什么、等了多久；双快照差分找"长期阻塞者" |
| CPU profile 30s | `curl :7460/debug/pprof/profile?seconds=30` → `go tool pprof -top -cum <binary> cpu30.pb.gz` | 时间在算什么（logrus 17%、grpc 重连风暴 25% 全靠它现形） |
| run.log 字节速率 | 每 10s `wc -c` 落 CSV | 日志是否洪流（基线 8.3MB/10s，修完 0.3MB/10s） |
| docker stats ×3 | `--no-stream` | 容器侧谁是 CPU 大户（openGauss 348-418%） |
| pg_stat_activity | gsql `GROUP BY state / left(query,60)` | DB 在跑什么（INSERT t_log 并发 38 vs 业务 11） |
| 空载基线 dump | 重放前抓一份 | 负载新增了什么（空载 100 worker 全 idle @worker.go:48） |
| timeline.txt | 各证据 epoch 时刻 | 与 logbytes 第一列对齐时间线 |

## 解读手法（真实数字）

1. **状态直方图**：`grep '^goroutine ' f | awk -F'[][]' '{print $2}' | awk '{print $1}' | sort | uniq -c` → sqlonly 负载下 1332 协程里 `chan receive` 1140 个
2. **数量异常即证据**：`chan receive @ dispatcher.go:60` 积压 1140 → worker 池 100/100 满负荷（dispatch 每 job 派一个 wrapper 协程等空闲 worker）
3. **忙 worker 分类**：按 `Worker.Start.func1` 栈块提取状态+应用帧链 → 77% 等 DB（pgx/sql）、13-20 个堵 `logrus.Mutex.Lock`；idle 的在 `worker.go:48`、忙的在 `worker.go:51`——用行号区分忙/闲
4. **生产者侧看 RPC 而非队列**：快照抓不到 `chan send` ≠ 没背压（队列 200 缓冲 ≈ 0.08s 消息量，抓样概率低）→ 用 wrapper 积压 + 独立探针延迟分布补证

## 实操坑（4 个，全踩过）

- **debug=1 vs debug=2 格式不同**：`100 @ 0x... / # 0x.. func file:line` 是 debug=1 **分组格式**（无状态词）；`goroutine 25 [IO wait]:` 顶格 + tab 缩进帧才是 debug=2。按 debug=2 写的 `grep '^goroutine '` 统计命令在 debug=1 上只能命中 1 行表头
- **openGauss 无 PG9.5+ 列**：`wait_event_type`/`waiting_event_type` 列不存在（报 ERROR），用 `state/waiting/query/xact_start`；`pg_backend_pid()` 可用
- **drvfs 上 `dd bs=1` 卡死**：从 4GB run.log 中段按行号读会超时，用 `tail -c N | grep` 切片
- **mock/计数器日志看 tail 会误读**：tail -3 落在空闲窗口全 0，实际 `grep "powermeter=[1-9]"` 找到 72k/窗口——判承载要找非零窗口

## 边界

- 适用 Go 服务 + 默认已开 pprof（本项目 rbiotserver.go:44 `:7460` 硬编码）；**双实例同主机 :7460 互斥**（先启动者独占，后启动者静默失败）——脚本按序启动 SQL→Mongo 并用栈路径做归属校验（grep `/mnt/d/platform/rbiotserver2/`）
- block/mutex profile 默认未开（索引页 Count=0 是"没开探针"不是"没阻塞"）；本方案零插桩，靠多快照+独立探针补

关联：Q2（归因修正用到这些证据的解读）、`debug-replay-slow-diagnosis.md`（根因本体）

---

# Q2: "worker 空闲了速率却没涨"——归因被连续证伪的实录与教训

## 现场

- 第一轮结论"日志同步落库是限速主因"（证据充分：100 worker 满负荷、77% 等 DB、38 并发 INSERT t_log）→ 上 R1a mock
- mock 只生效 2/3（powermeter TLS 配置改动未重启 server）时 sqlonly 复测 **881/s ≈ 改前 929/s，没涨** → 当时若只看这一个数字会误判"根因错了"
- 三 mock 全生效 + 重启后：both 924/s，但新 dump 显示 **worker 池基本空闲**（100 idle、wrapper 积压 0）——限速因子已经不在 worker 侧

## A: 三层修正（每层都有实测）

1. **"881 没涨"的真因 = powermeter mock 未生效**（`加载 CA 证书 失败: sql-run//mnt/d/...ca.crt` 双重路径拼接 bug，见 Q3），不是根因判断错——先排障再看数
2. **串行压测上限 ≈1122/s（probe-latency 实测）**：mock 全生效后 RPC p50=0.37ms **不变**——证明 worker 池饱和从来不是 RPC 延迟的成因
3. **RPC 延迟分解**（CPU profile -list + probe 对账）：0.37ms = grpc 传输框架 CPU 0.11 + 业务 handler CPU 0.06 + 内核唤醒/调度延迟 ~0.2 —— **业务逻辑只占 16%**
   → 结论修正：日志落库洪流拖垮的是"重放规模变大后的持续消费能力"（Round 3 全量 2~3h 的真实瓶颈），而单文件短测里 RPC 延迟大头在 gRPC 往返本身；两者别混谈

## 教训（可迁移）

- **优化后必须复测，且"没涨"先怀疑生效链**（配置改了没重启 = 本项目 powermeter TLS 教训，同类还会再犯）
- **归因链上每一跳都要有独立测量**，单看一个代理指标（worker 忙 = 慢因）会把"相关"当"因果"
- **串行压测下服务端内部并发被 RPC 往返串行化掩盖**——测"服务逻辑快慢"要看 CPU 占比（-list 函数级），测"吞吐上限"才看队列/worker 状态，两个问题两套证据

关联：Q1（证据手法）、Q4（"不够快"的目标错位讨论就卡在这组数字上）

---

# Q3: 测试环境三个外部 gRPC 依赖（rulego/powermeter/dataserver）怎么补 mock？

## 现场

- 三服务未部署 → 每消息 ~3.5 条失败 error 日志（`发送电量计量数据失败`101984 / `转发 DataServer 消息出错`74496 / `发送 rulego 数据失败`30077 条/轮）
- 交付：`cmd/replay/mockdeps/main.go` + `cmd/replay/run-mock.sh`（一个进程监听 :9527/:9528/:9090）

## A: 关键设计决策

1. **成功判定先看客户端代码，别猜协议**：逐客户端读源码确认——三处调用点成功与否**只看 `err == nil`**（rulego `rule_server_client.go:265`、forward `forward_data_job.go:156`、powermeter 同构；`resp.Code` 无人检查）→ mock 统一返回零值响应即可，HealthCheck 返回 `Status:"OK"` 防重连
2. **powermeter 是 mTLS**（客户端加载 CA+client 证书，ServerName 留空靠 SAN）：mock server 用**自签 mock CA 单独签 server 证书，SAN=IP:127.0.0.1**（注释里写明"服务侧 SAN 只有 ip 没有 dns"）；`ClientAuth: tls.NoClientCert`——忽略客户端证书（mock 不需要鉴权），**不动仓库原有 ca.key 链**
3. **两个路径坑，都是真踩的**：
   - **绝对路径不行**：客户端拼 `execDir + "/" + cacertfile`（`power_meter_server_client.go:192`）→ 配绝对路径 `/mnt/...` 拼出 `sql-run//mnt/...` 报 no such file；**必须写相对运行目录的路径** `../../rbiotserver/cmd/replay/mockdeps/cert/ca.crt`
   - **配置改完必须重启 server**：grpc.yml 启动期读入，运行期不生效；未重启复测得 881/s≈改前，差点误判"mock 无效根因错了"（见 Q2）
4. 脚本幂等：证书只在缺失时生成；改 grpc.yml 前备份 `*.bak-mockdeps`、已指向 mock CA 则跳过；回滚 = 恢复备份 + `pkill -x mockdeps`

## 验证手法

- 握手层：`openssl s_client -connect 127.0.0.1:9528 -CAfile mock/ca.crt -cert 客户端cert -key 客户端key` → `Verify return code: 0`
- 业务层：mock 进程每 60s 打计数（rulego=21450 powermeter=72110 dataserver=54638/窗口）——**TLS 证书问题 openssl 能验通但 grpc 层 ServerName 校验可能仍挂，业务计数才是终判**；grep 非零窗口，别 tail（Q1 坑）
- 效果：失败日志清零、日志量 8.3→0.3 MB/10s、速率 412→924/s

关联：Q2（生效链教训）、`debug-replay-slow-diagnosis.md`（根因链全貌）

---

# Q4: 双目标任务（学习 pprof + 排查慢因）中途转向的协作复盘

## 现场

- 开场诉求是"学 pprof"，按 Practice 模式 1（前测→讲解→实测→后测→沉淀）推进：前测被用户砍（"我都不会"=零基础起点）；Lesson 1 索引页三问交卷时用户贴了完整输出但三问未答；Lesson 2 练习里用户直接"看不懂"（且 AI 给的统计命令本身有 bug：格式假设错，见 Q1 坑 1——AI 自己先踩坑再让学生跑）
- 用户两次重定方向：①"换个方式吧，你来设计采证、分析、提优化建议"（学习降级为顺带）②"整理脚本，我手动执行，你来分析"（分工定型：**人管跑，AI 管设计+解读**）
- 交付后用户说"还是不够快"——AI 理解为"目标数字没达标"，用户实际想"优化 rbiotserver 逻辑"；AI 回了一张 RPC 分解表（业务逻辑仅占 0.06/0.37ms）+ 三选一目标问题，用户未答，转入本记录整理

## A: 结论与可迁移做法

1. **"学习"和"干活"混在一个目标里时，用户会中途投票换主目标**——开场就该显式确认：学会（可接受慢）还是解决（可接受看不懂过程）。本次用户两次选择都指向后者
2. **用户要的分工是"AI 出可复跑的脚本、人手动执行、AI 分析"**——手动执行的价值不在采证本身，在于**人保留了现场控制权**（环境重启/证书改动等侵入动作由人按下），AI 别把这个控制权抢走
3. **"不够快"三个字不是需求**：是现象。先量化"快"的定义（目标条/s?目标总时长?改代码还是改用法?），再动手——最后那张 RPC 分解表（0.06ms 业务 vs 0.37ms 往返）本质是在替用户重新定义问题，下次应放在**第一轮**而不是第三轮
4. AI 出教学命令前自己先跑一遍——本次 Lesson 2 命令按错格式写，用户"看不懂"有一半是命令 bug 造成的

关联：Q1（被踩的格式坑）、`debug-replay-slow-diagnosis.md`（主线产出）；方法本体在 Practice 仓库 `09-AI协作/docs/20-03-ai-learning-method.md`（本次会话未走完整流程，Practice 侧未立试点记录）

## 边界

- 本条是协作方式复盘，不代表"教学式学习"失败——模式 1 的 Probe 环节被用户主动跳过（零基础），后续 Lesson 2 卡点在命令 bug + 节奏，不是方法错
