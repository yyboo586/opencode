---
title: 本地启动服务（rblogserver）
type: howto
topic: rblogserver-run-local
status: 现行
date: 2026-10-12
updated: 2026-11-25
repo: rblogserver
summary: Nacos 硬依赖下的本地 Docker 启动与配置链
template: howto-v1
---

# 本地启动服务（rblogserver）

> 项目事实：本地把 rblogserver 跑起来需要什么、配置链怎么走、哪里会炸。
> 环境由 run-local skill 负责（db.sh up opengauss / nacos.sh / redis.sh）。
> 与姊妹仓差异：rbruleserver 不走 Nacos（本地文件配置）；rblogserver **Nacos 硬依赖，无本地模式**。
> 2026-11-25 起本地运行统一走 Docker（`scripts/run-local.sh`）：日志/缓存挂宿主 `$HOME/local/rblogserver`，仓库根不再产生运行目录。

## 前置依赖（启动顺序，任一缺失 fail-fast panic）

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| openGauss | 5432 | `rb_log` 库（c_log / rb_trace / rb_log_event 三表，EnsureSchema 幂等自建） | panic：DB Ping 失败 |
| Nacos | 8848 | 配置中心拉 `run.yaml`（group=log_server, dataID=run.yaml）+ 服务注册 | panic：config not exist |
| Redis | **宿主 6379**（run-local redis.sh 直映射 6379→6379） | Stream 消费（rb:trace:stream / rb:logevent:stream，消费者组 rb-log-server） | panic：XGroupCreateMkStream 失败 |

> 端口口径（2026-10-12 更正；2026-11-25 Docker 化后复核）：run-local redis 容器现行映射 **6379→6379**，本地连接参数在 `configs/platform-base.yaml`（`scripts/run-local.sh` 同步播种），redis 6379 与之匹配（旧口径 6380→6379 已被 run-local 现行脚本证伪）；仓库内 Makefile / `scripts/run-local.sh` / stream_client_test 已一致。
>
> 网络：容器固定 `--network host`，容器内 `127.0.0.1` 即宿主，播种值（Nacos/DB/Redis 全是 127.0.0.1）无需改。bridge + `host.docker.internal` 在本机实测不通（2026-11-25），勿改回。

## 配置链（两级）

1. 本地文件 `configs/config.yaml` — 只含 Nacos 地址/端口/namespace（默认 public 的 namespace ID 是空串，填 `nacosNamespace: ""`；只有自建 namespace 才填其 ID）；Docker 下只读挂载到 `/usr/local/rblogserver/configs/config.yaml`
2. Nacos `run.yaml` — 真正的运行配置（server 18008/19009、redis stream 参数、trace 任务、app_log；2026-10-30 起 DB/Redis 连接参数不再在此，改由 `DEFAULT_GROUP/cipher-aes-platform-base.yaml` 提供）

配置内容来源：**`scripts/run-local.sh` 启动前自播种**（2026-09-23 起：每次启动把 configs/run.yaml 发布到 Nacos，dataId=run.yaml group=log_server，文件即真源；2026-10-30 起同时把 configs/platform-base.yaml 发布到 DEFAULT_GROUP/cipher-aes-platform-base.yaml，本地连接参数即真源）；run-local nacos-seed.sh 组 3 已移除，不再持有 rblogserver 配置副本。数据库 `rb_log`/用户 `rb_app`（口令见 run-local）由 run-local openGauss init SQL 创建；沿用旧容器时先按 run-local 的初始口令 `ALTER USER rb_app IDENTIFIED BY '<run-local 口令>';` 对齐密码，再手工执行 owner 迁移（`ALTER DATABASE` + `REASSIGN OWNED`）。

**Nacos 开启鉴权时**：`configs/config.yaml` 需填 `credential`（标准 Base64 的 `username:password`）或回退 `username`/`password`；`scripts/run-local.sh` 播种用 `NACOS_USER` / `NACOS_PASSWORD` 环境变量（`NACOS_URL` 可覆盖地址，默认 `http://127.0.0.1:8848`）。当前工作区若 8848 开了鉴权且无默认账号，改用无鉴权实例并把 `configs/config.yaml` 的 `port` 指过去。

## 启动步骤（Docker，唯一入口）

1. 起依赖（run-local，按序）：`db.sh up opengauss` → `nacos.sh` → `redis.sh`
2. `bash scripts/run-local.sh`
   - 内置全链：探活 Nacos（不可达报错退出）→ 播种 `configs/run.yaml` + `configs/platform-base.yaml`（每次启动覆盖发布）→ 端口占用检查（18008/19009，占用即退出、不自动 kill）→ `go build` 到 `bin/rblogserver_<arch>` → `docker build -t rblogserver:local` → `docker run --rm --network host`
   - 容器内直接跑 `./rblogserver`（绕过生产镜像的 `start.sh` 监护循环，Ctrl+C 走 Kratos 优雅停机）；`--user $(id -u):$(id -g)` 避免宿主挂载目录出现 root 属主文件
   - 挂载：`$HOME/local/rblogserver/{logs,cache}`（`RBLOG_STATE_DIR` 可覆盖）、`configs/config.yaml` 只读、宿主 `/etc/localtime` 只读（与生产部署口径一致，日志用宿主时区）
   - 可调：`SKIP_BUILD=1` 跳过编译/镜像；`RBLOG_IMAGE` / `RBLOG_CONTAINER` 覆盖镜像/容器名
   - 停止：前台 Ctrl+C，或另开终端 `docker stop rblogserver-local`；`--rm` 保证退出即删容器
   - 自检配置在位：`curl -s "http://127.0.0.1:8848/nacos/v1/cs/configs?dataId=run.yaml&group=log_server&tenant="` 返回 200 + YAML

## 成功判据

- 容器前台输出：`[gRPC] server listening on: [::]:19009`、`[HTTP] server listening on: [::]:18008`
- 探活：`curl "http://127.0.0.1:18008/api/v1/rb-log-server/traces?traceId=x"` 返回 `{"traces":[],"total":"0",...}` HTTP 200（v1.2.7 起查询路径统一到 `/api/v1/rb-log-server`，旧 `/query/log/*` 返回 404）
- 应用日志：`$HOME/local/rblogserver/logs/app.log`（run.yaml app_log 段配置，容器内路径 `./logs/app.log`）

## 已知坑（实测踩过）

- **host 网络是前提**：Docker Desktop 需开启 host networking；容器内 `127.0.0.1` 不是容器自身而是 WSL 宿主。关掉该能力后 Nacos/DB/Redis 全部连不上（表现为 Nacos 探活或 DB Ping 失败）
- **容器名残留**：`--rm` 只保证正常退出自动删除；异常残留时脚本检测到 `rblogserver-local` 会报错，先 `docker stop rblogserver-local` 再重跑
- **配置目录由 CWD 决定**（v1.2.5 起无 `-conf` 参数，对齐 rbiotserver / rbIotDataserver / rbEdgeServer）：容器 `WORKDIR /usr/local/rblogserver`，只读挂载 `configs/config.yaml` 即可；不要在容器里改工作目录
- **首次构建拉基础镜像**：`registry.openanolis.cn/openanolis/anolisos:8.8`，耗时取决于网络；后续走本地缓存
- **namespace 是 ID 不是显示名**：默认 public namespace 的 ID 是空串，`nacosNamespace: ""`。`nacos-sdk-go v1.1.2` 在 NamespaceId 为空时不会发送 `tenant` 参数（`config_proxy.go:55-56`），所以空串就是读默认 public；只有自建 namespace 才填它的 ID。以现场 API 为准：`curl ".../cs/configs?dataId=run.yaml&group=log_server&tenant="` 能读到就用空串
- opengauss 容器重启后 healthy 需 1-3 分钟，期间 Nacos 起不来；rblogserver 等 `(healthy)` 再起
- rblogserver 的 span 双写入口：上游服务把 `[tracing] log_server_url` 指到 `http://127.0.0.1:18008`（rbruleserver 已如此配置）
- **run.yaml 别改成演示值**：configs/run.yaml 是测试环境配置（`scripts/run-local.sh` 启动前会用它覆盖 Nacos run.yaml）；**2026-09-23 起旧 `clean_interval=15` / `retention_ttl=1` 契约已解除**（CleanExpired 行级清理随 trace-logevent 三表日分区变更移除，见 archive/2026-09-23-trace-logevent-day-partition），现行保留配置为 `data.maxlife: 30`（三表统一保留天数，整分区 DROP）。演示要临时改 Nacos 可，但改文件会在下次启动时被重新覆盖
- **`scripts/run-local.sh` 自带播种**：启动前固定把 configs/run.yaml 发布到 127.0.0.1:8848（Nacos 不可达直接报错退出）；全新 Nacos 无需先播种，直接跑 `scripts/run-local.sh` 即可
