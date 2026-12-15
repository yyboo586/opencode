---
title: rbruleserver 生产部署准备清单
type: howto
topic: rbruleserver-deploy-prep
status: 现行
date: 2026-09-20
updated: 2026-11-04
repo: rbruleserver
summary: 1.0.5→1.1.0 部署/回滚检查清单
---

# 生产部署准备清单（fe393f9 起，1.0.5 → 1.1.0）

> 2026-11-24 随本仓 memory/ 迁回工作区 `memory/rbruleserver/`。

> 对齐 rbiotserver/.opencode/tracking/deploy-prep.md 格式。面向全新环境部署与旧环境（1.0.5 及以前）升级。
> **现状（2026-09-21 更新）**：自 `fe393f9`（1.0.5）后仅一个版本增量 1.1.0，全部改动在暂存区未提交（openspec change `add-opentelemetry-tracing` 于 09-21 撤回归档回到 active——追加 span 降噪 tasks 5.1-5.5 待实施；原归档目录 `archive/2026-09-20-add-opentelemetry-tracing/` 已移回 `changes/`；4.2 已移除，commit 由用户手动执行）；build.sh 构建产物基于工作区，提交前构建含未提交改动（design 已接受此模式）。
> **回滚策略**：`[tracing] enable=false` 时行为与 1.0.5 完全一致（注意：2026-09-20 起镜像内置已按测试环境改为 enable=true + log_server_url=117.175.150.62:18008，回滚需显式改回 false）；唯一不可开关的行为变化是日志重构（rulego_err.log 弃用），回退该点 = 回退版本。

## 背景

自 `fe393f9`（1.0.5，"执行器"组件 LastActuatorData 死区复位）起的工作区改动构成 1.1.0：设备数据链路（gRPC 入口 → 规则链 → MQTT 控制出口）接入 OpenTelemetry 分布式追踪——链路此前一旦静默分流（设备未注册等）或出错无任何痕迹可查，线上排障完全依赖日志。span 双写 Jaeger（OTLP，本地排障）与 rblogserver（HTTP，线上唯一 trace 后端），出口注入 W3C traceparent 供下游续链。同批交付日志系统重构（logrus 单实例 + log_level）与构建部署链（build.sh + Dockerfile，与 rblogserver 工作流对齐）。

## 改动概览（fe393f9..工作区，58 文件 +4757 行，一个虚拟版本 1.1.0）

| 领域 | 内容 | 部署面影响 |
|------|------|-----------|
| 链路追踪 | `internal/tracing` 新 7 文件（aspect/entry/tracker/drop/logserver_exporter/tracer）；gRPC 入口 otelgrpc StatsHandler（v0.63.0）；actuator 出口 `publicMessage` JS 包装转发 $ctx，创建 mqtt.publish PRODUCER span 并注入 traceparent；3 条异常分流路径（nil_payload / marshal_failed / user_not_found）MarkDrop；未注册设备完全静默（无日志，SERVER span 经 `rb.silent` 标记 + 导出层过滤） | `[tracing]` 配置节、rblogserver/Jaeger 依赖 |
| 日志重构 | stdlib log 双 logger → logrus 单实例；新增 `log_level`；错误与普通日志统一落 `log_file`；第三方库（paho.mqtt）日志重定向同文件；启动顺序改为 logger.Init → InitTracer → 引擎/gRPC | **BREAKING**：`rulego_err.log` 弃用，采集规则需改 |
| 出站契约 | `EmqRuleMessageData` 新增 `traceparent` JSON 字段（omitempty）；`trace_id` 业务语义保留不动 | 旧 rbIotServer encoding/json 忽略未知字段，向前兼容 |
| 构建部署链 | build.sh（vet + make test 质量门 → CGO_ENABLED=0 交叉编译 → docker build → docker save .img）+ Dockerfile（anolisos:8.8 纯打包）+ bin/image 资产 + start.sh 监护循环 | 全新构建/热更新工作流（首次引入） |
| 内部重构 | gRPC 回调签名带 ctx、logger API 收敛为 Debug/Info/Warn/Error 系列、修复 dao/run_log.go 与 service/engine.go 既有 Printf 格式串错误 | 无 |

依赖变化：go.mod 新增 `github.com/sirupsen/logrus v1.9.3`、`go.opentelemetry.io/contrib/.../otelgrpc v0.63.0`（indirect→direct）。CGO_ENABLED=0 静态二进制，**部署机零新系统依赖**，仅构建机需网络拉模块。

## 部署准备清单

### 1. 配置文件 config.conf（新增 `[tracing]` 节 + `log_level`）

| 配置项 | 语义 | 缺失/误配后果 |
|--------|------|---------------|
| `[tracing] enable` | 总开关。otelgrpc StatsHandler 挂载在启动期判定，切面/出口 UDF 运行期查 Enabled()——**改开关需重启进程** | 缺失按 false（零影响，旧 config.conf 直接可跑） |
| `otlp_endpoint` | OTLP/HTTP 接收地址（Jaeger），如 `http://jaeger:4318/v1/traces` | **空 = 不挂 OTLP 通道**（零请求零报错，仅上报 log_server_url）；线上无 Jaeger 留空即可，与 rblogserver 通道互不影响 |
| `service_name` | Jaeger 中区分服务，`rbruleserver` | — |
| `sample_ratio` | 采样比，以整条 trace 为单位（ParentBased + TraceIDRatioBased），保证链路不半截采样 | `<=0` 视为误配兜底 1.0；非热项，调整需重启 |
| `log_server_url` | rblogserver 基地址（span 落 rb_trace 表）；**enable=true 时必填** | 空则追踪初始化报错（启动 Fatal）；enable=false 时无影响 |
| `log_level`（顶层） | trace/debug/info/warn/error/fatal/panic | 缺失/非法回退 info，不中止启动 |

- **端口面无新增监听**：9393（HTTP API + 编辑器）/ 9527（gRPC 设备数据）/ 6060（pprof，镜像配置 6162）均不变；追踪只新增**出站**连接（4318 Jaeger、18008 rblogserver）
- **镜像内置配置 bin/image/config.conf 漂移点**（2026-09-20 按用户决策改为测试环境值）：enable=true、log_server_url=http://117.175.150.62:18008（测试环境中央服务器 rblogserver）、otlp_endpoint 注释为空；其余 emq 172.172.0.12:1883、pprof 6162、mcp enable=false 为既有生产值设计，且**未含 log_level 键**（默认 info 生效）——需要调整级别时部署侧手工补

### 2. 依赖服务（rblogserver / Jaeger）

- **rblogserver（线上唯一 trace 后端）**：LogServerSpanExporter 同步 POST `{log_server_url}/save/log/trace` 落 rb_trace 表，要求 rblogserver 侧支持 trace 校验（id>0、status∈{1,2}、时间戳/耗时合法，`resource_id` 取 span 的 device.id）；status 映射 OTel Unset/Ok→1、Error→2
- **可靠性语义**（2026-09-20 更正，与 otel sdk v1.38.0 BSP 实现对齐）：4xx 校验拒绝丢弃该 span 并打印原因（防毒批）；网络/5xx → BSP **清空该批不重试**（重试责任在 exporter，`batch_span_processor.go` 源码注释），即 rblogserver 不可用超过一个导出周期（5s）期间产生的批次会丢；OTLP/Jaeger 通道因 otlptracehttp 内置 retry 不受影响；唯一可靠"不丢"= exporter 自建缓冲（未实施，见 logserver批量写入提案.md）；长期不可用仅丢 rblogserver 侧，Jaeger 侧不受影响
- **Jaeger（仅本地/内网排障）**：OTLP/HTTP :4318，如 `docker run -d -p 16686:16686 -p 4318:4318 jaegertracing/all-in-one`；线上无 Jaeger 时排障能力降级为日志
- EMQX/EMQ 出站配置（`[emq_server]`）与 1.0.5 一致，不动

### 3. 日志（BREAKING）

- 错误日志落点 `rulego_err.log` → `log_file`（rulego.log，带 level=error）；**依赖旧文件的采集规则必须改**
- 滚动策略不变：50MB / 7 备份 / 保留 7 天 / gzip；`log_file` 为空退回 stdout（docker logs 可查）
- stdlib log 输出（paho.mqtt 内部日志）重定向进同一文件，不散落 stderr

### 4. 构建与部署链（1.1.0 新增，与 rblogserver 工作流对齐）

| 环节 | 脚本/资产 | 要点 |
|------|----------|------|
| 构建 | `build.sh` | 版本单一事实源 rbruleserver.go const（当前 1.1.0），sed 提取失败即失败（不注入 ldflags）；go vet + make test 质量门；**一次构建双架构**（`ARCHS=(amd64 arm64)`，对齐 rblogserver，CGO_ENABLED=0 静态编译，x86 构建机自动注册 QEMU binfmt 兜底）；产物 `bin/rbruleserver_{amd64,arm64}` + `bin/rbruleserver_v1.1.0_{amd64,arm64}.tar`（镜像 tag `rbruleserver:v1.1.0_<arch>`，docker save） |
| 镜像 | `Dockerfile` | openanolis/anolisos:8.8（信创 Anolis）纯打包不编译；`ARG TARGETARCH` 按架构选二进制 + COPY bin/image/{editor,config.conf,start.sh}；EXPOSE 9393 9527；WORKDIR `/usr/local/rbruleserver` 与 1.0.4 一致（运维脚本无需改）；CMD ./start.sh |
| 运行 | `bin/image/start.sh` | 10s 进程监护循环（勿改 exec）；stdout 直通 docker logs |
| 热更新 | 与 rblogserver 一致 | ① `docker exec <c> pkill rbruleserver` ② `docker cp bin/rbruleserver_<arch> <c>:/usr/local/rbruleserver/rbruleserver`；容器不重启、不丢运行时状态、不触发 EMQX 重连抖动 |

- **bin/ 与 bin/image/ 均为 gitignored 本地资产，构建机必须齐备**：editor/（可视化编辑器，取自 x86 厂商镜像 arch 无关）、config.conf（生产值）、start.sh；跨机器不可从 git 恢复
- `.gitignore` 新增 `cmd/`：仓库不含 cmd 工具；traceclient（本地 E2E 演示客户端，二进制 20MB 亦未跟踪）仅为本地验证，不入部署包

### 5. 下游契约（rbIotServer）

- 出站 payload 新增 `traceparent` 字段（W3C 格式 00-<trace_id>-<span_id>-<flags>，指向本次发布对应的 mqtt.publish span）；追踪关闭时字段不输出
- rbIotServer 旧版 encoding/json 忽略未知字段，**本服务可先行升级**；其侧续链改造另开会话，不在 1.1.0
- 已知限制：子链 TellFlow 独立 trace、HTTP/MCP 入口未埋点、旧组件直发 MQTT 无 traceparent、span events（rb.drop）仅 Jaeger 可见（rb_trace 模型无 events 列，rblogserver 侧呈现为孤立 SERVER span）

## 部署顺序（全新环境）

1. 准备 config.conf：以 bin/image/config.conf 为基，确认 `log_server_url` 指向生产 rblogserver；需要追踪时置 enable=true 并核对 otlp_endpoint / sample_ratio
2. 确认 rblogserver 可达（log_server_url 端口连通、rb_trace 表存在）；本地/内网排障另备 Jaeger :4318
3. 构建机 `./build.sh`（arm64）→ 产物 .img + 二进制
4. 部署机 `docker load` + `docker run`（参数与 1.0.4 inspect 对齐，WORKDIR/端口不变）；存量机器直接走热更新
5. 验证（见下）

## 部署顺序（存量 1.0.5 升级）

1. config.conf 可**原样沿用**（无 [tracing] 节 = 追踪关闭，零影响）；启用追踪再补节
2. 换镜像（或热更新二进制）；同步调整日志采集规则（rulego_err.log → rulego.log）
3. 验证

## 验证清单

- 启动日志：开启时 `tracing enabled, endpoint=..., logserver=...`，关闭时 `tracing disabled`
- span 树：gRPC 入口发设备数据（本地可用 traceclient `-trace -device DEMO001` 复现），rb_trace 表出现 SERVER → 链（rulechain.id/device.id）→ 节点 → mqtt.publish 序列，同一 trace_id；Jaeger（本地）同 trace_id 五级嵌套
- 静默分流：未注册设备 → 完全静默，无日志、Jaeger/rb_trace 无新记录（SERVER span 被导出层过滤）；nil payload 等异常分流 → SERVER span 带 `rb.drop` 事件 + 对应日志（**落 rulego.log，不再是 rulego_err.log**）；`rulego_err.log` 不再新增内容
- 回滚面：enable=false 时出站 payload 无 `traceparent` 字段、rb_trace 无新数据、进程行为与 1.0.5 一致
- 版本：build.sh 输出 1.1.0；:9393 编辑器可打开；CHANGELOG [1.1.0] 节

## 遗留待办

- **全部改动在暂存区未提交**（4.2 已移除，commit 由用户手动执行）——部署产物版本以 rbruleserver.go const 为准
- openspec `add-opentelemetry-tracing` spec 待对齐（2026-09-20）：`specs/tracing/spec.md:54` 的"双写"表述需补 otlp_endpoint 可空 / log_server_url 必填 的语义（与原 BSP 重试表述修订合并处理）
- 采样率调优非热项：LogServerExporter 同步逐条 POST 批量小，线上大流量先下调 `sample_ratio`（重启生效）；rblogserver Trace 模型补 attributes/events 列已记录待办
- 镜像内置 config.conf 缺 `log_level` 键（默认 info 生效）；与仓库 config/config.conf 的其余漂移（emq 地址/pprof 端口/mcp 开关）为既有生产值设计
- 同名 UDF 多 actuator 节点 Init 互相覆盖为既有缺陷，本次不修不扩大（design 风险节）
- certs/、traceclient 二进制、NvGJ27Zb-lxP.json 为未跟踪本地文件，与部署面无关、不入部署包

## 2026-09-22 服务器部署与验证记录（进行中）

用户将链路追踪批次部署到中央测试服务器（该环境有真实设备流量：A5572F000370 / A55721000344 上报 → 执行器 C14482010373 下发），服务器侧核对进行中。

### 已实锤（rb_trace 50 行 + rb_log_event 30 行 + 两项核对 SQL 实测）

- **部署目标与版本确认**：用户确认测试目标 = **edge 直连的 rule**（带 edge 父链那台）→ 下述数据即部署目标产出；「规则链 xxx 正常走通」为 1.2.0 专属 → 部署版本 ≥ 链走通上报批次，生效确认
- **新版在产数据**：rule 侧 span `resource_id` 全层级覆盖（SERVER/链/节点/出口=设备名）
- span 树结构正确（同 trace_id 父先子后：SendDeviceData(SERVER) → rulechain.execute → rulechain.node），窗口内无 HealthCheck 噪声
- 链走通上报互斥逻辑正常（每链恰好一条，无重复上报）
- **logevent ↔ rb_trace join 抽验通过**：链走通 INFO 全部命中 `rulechain.execute *`（status=1、resource_id 正确）；actuator 成功部分命中节点 span（node_13 6ms 落库）、部分孤儿（<5ms 被阈值滤）——设计预期，trace_id 为可靠 join 键
- **快节点落库疑点消除**：node_4 42µs / node_9 28µs 落库——链走通 INFO 已证明运行的是含白名单的新代码（过滤仅丢 relation=True/Success 的快节点），落库即 relation 非 True/Success/缺失（条件分支/直终）→ 恒留属设计行为；可选复核日志 `relation=`

### 待核

- **中止样本未覆盖**：真实流量全走通，status=2 + error_code=terminated at ... + level=3 logevent 尚无服务器侧实锤（本地 E2E 已验证；等条件不满足且无下游的链自然出现）
- （可选）启动日志（tracing enabled / log event reporting enabled）与 rulego.log `relation=` 字段复核

### 判读备忘

- `mqtt.publish v1/rbruleserver/data` span 带 resource_id=设备名（actuator 出口注入正常）；actuator/节点 span 可能因 5ms 阈值不落库（logevent join 孤儿语义属预期）
  - **更正（2026-09-23）**：孤儿语义已消灭——actuator 5 处上报锚点改锚 `mqtt.publish` span（恒落库），`rb_log_event.span_id` 与 `rb_trace` join 不再有悬空（上文 119 行"部分孤儿"为修复前现象）；决策与被否方案见 `logevent上报.md` 锚点修复节。残留边界：被滤节点的子 span parent_span_id 仍指向已滤父（树洞，与 logevent 无关）
- edge 侧 span（emqx.exhook / rulego.send ruleserver / ruledata.consume / mqtt.publish return）resource_id 为空属 edge 代码范围，非本服务问题
