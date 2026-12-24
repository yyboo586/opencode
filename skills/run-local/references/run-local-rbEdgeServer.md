---
title: rbEdgeServer 构建、测试与本地启动
type: howto
topic: rbEdgeServer-run-local
status: 现行
date: 2026-11-24
updated: 2026-12-23
repo: rbEdgeServer
summary: 构建/测试质量门、本地 Docker 启动、Nacos 播种与已知坑（v1.11.3）
template: howto-v1
---

# rbEdgeServer 构建、测试与本地启动

> 项目领域知识：构建、测试、本地启动按此流程执行。
> 文件组织、新包条件、OpenSpec 工作流等原则性约束见 `AGENTS.md`，不在此重复。

## 适用场景

- 出服务镜像（质量门 + 双架构编译 + 镜像 + 部署 tar）
- 单独跑测试 / 竞争检测 / lint
- 本地启动服务联调（Nacos 配置链 + endpoint/http mock）

## 构建

完整构建链已封装在 `scripts/build.sh`（依次执行 `make lint` → `make test` → `make test-race` → 双架构编译 → 逐架构镜像 → `docker save`）：

```bash
bash scripts/build.sh
# 本地仅验证 amd64：
ARCHS=amd64 bash scripts/build.sh
# 构建并直接入部署包 images/（arm64）：
DEPLOY_PKG=<部署包 arm 根目录> bash scripts/build.sh
```

**环境要求**：
- Go 1.22.12（`go.mod`）；注意 `go.mod` 不写显式 `toolchain` 行（与 `go` 行相同时 tidy 会自动删除）
- Docker + gcc（`make test-race` 需 cgo）
- 依赖全部走 codeup 远端模块：`rb_log_go v0.4.0`、`rbstorage v0.2.0`、`tsl v0.1.3`、`visualdevice v1.1.2`（`go.mod` 无本地 `replace`，首次构建需 codeup 网络可达）

**`scripts/build.sh` 关键约定**：
- 版本号自动提取自 `rbEdgeServer.go` 的 `var Version`（单一事实源，当前 `1.11.3`，不带 `v` 前缀）；提取失败即失败。
- 默认双架构 `ARCHS=(amd64 arm64)`，可用环境变量覆盖；每次 `docker build` 前 `ensure_base_image` 校验/拉取 `registry.openanolis.cn/openanolis/anolisos:8.8` 对应平台镜像。
- 产物命名统一不带 `v`：
  - 二进制：`bin/rbEdgeServer_<arch>`
  - 镜像：`rbedgeserver:<version>_<arch>`；arm64 另打部署包口径 tag `rbedgeserver:<version>`
  - 部署 tar：`bin/rbedgeserver_<version>_<arch>.tar`（arm64 含双 tag；部署机 `docker load -i ...`）
  - 可选 `DEPLOY_PKG` 时额外导出 `images/rbedgeserver_<version>.img`
- `CGO_ENABLED=0` 静态链接，`-trimpath -ldflags "-s -w"`；Dockerfile 无 RUN 层，跨架构构建不需要 QEMU（`dockerfile_has_run` 仅在重新出现 RUN 层时注册 binfmt）。

## 测试与检查

```bash
make test          # 全仓 ./... × 双后端矩阵（openGauss|pgx + txsql|mysql，fail-fast）
make test-race     # 全仓 ./... -race（约 1 分钟，需 cgo/gcc）
make lint          # golangci-lint run ./storage/...
```

- `make test` 默认 `MATRIX="openGauss|pgx txsql|mysql"`，每个后端各跑一遍全仓 `go test -count=1 ./...`；需要 openGauss（5432）和 TXSQL（3307）容器。
- 默认测试 DSN（`storage/helper_test.go`）：openGauss `test_user/Test@1234@localhost:5432/test_db_pg?search_path=edge`；TXSQL `test_user:Test@1234@tcp(127.0.0.1:3307)/test_db`。可用 `TEST_DB_DRIVER` / `TEST_DB_DSN` 或 `MATRIX="..."` 覆盖；连不上测试库直接失败（不静默跳过）。
- `make lint` 仅覆盖 `./storage/...`（其余包未治理，2026-12-09 实测全仓 509 issues）；其他包需要时自行 `golangci-lint run ./xxx/...`。

## 本地启动（Nacos 主线）

> 环境由 run-local skill 负责（`db.sh` / `nacos.sh` / `emqx.sh` / `mock.sh`）；`scripts/run-local.sh` 启动前覆盖发布 `configs/run.yaml`（group=`rbEdgeServer`）与 `configs/platform-base.yaml`（group=`DEFAULT_GROUP`, dataId=`cipher-aes-platform-base.yaml`），文件即真源。
> `configs/run.yaml` 与生产种子 `Deployment/边缘服务器/<ver>/config/nacos/rbEdgeServer/run.yaml` 顶层字段集一致（仅值本地化）；DB 连接参数唯一来源为 `configs/platform-base.yaml`（库名固定 `rb_edge`、schema `edge`）。
> 运行时数据全部落 `$HOME/local/rbEdgeServer`（`RBEDGE_STATE_DIR` 覆盖）：`licenses/ vd/ alerts/ tsls/ logs/` + `last-read-position.txt`；`licenses` 可用 `RBEDGE_LICENSE_DIR` 单独覆盖。容器名 `rbedgeserver-local`、镜像 `rbedgeserver:local`；`SKIP_BUILD=1` 跳过编译/构建。

### 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| openGauss | 5432 | 主库 `rb_edge`（统一账号 `rb_app`/口令见 run-local；表启动自建于 schema `edge`，服务启动链只建 schema 不自动建库） | 启动 fail-fast |
| Nacos | 8848 | `rbEdgeServer` 组 `run.yaml` + `DEFAULT_GROUP/cipher-aes-platform-base.yaml`（`scripts/run-local.sh` 启动前覆盖发布） | 配置缺失/非法 → 启动 panic |
| EMQX | 1883 | 本地 + 远端 MQTT（本地播种均指向它） | 连接重试，消息链路不可用 |
| endpoint mock | 9096 | 替代 rbendpoint（gRPC） | `endpoint-port` 空/"0" → 启动 panic；mock 未起 → 启动可过、转发报错重试 |
| http mock | 9999 | 替代 DU + 远端 IoT（device-serial/serverready/license/alert/query） | `device-serial-url` 请求失败 → 启动 panic |
| gateway-sim（mock.sh） | admin 19090 | 可选：模拟网关 ACK 回执（normal/drop/error/late/late-then-drop/single-pending） | 非必需：仅控制链路 ACK 联调/复现时启动 |
| rblogserver | 18008 | 日志上报（`/save/log`） | 非必需：失败重试日志噪音 |
| rbruleserver | 9527 | 规则引擎 gRPC | 非必需：健康检查重连噪音 |
| Redis | — | 本服务不依赖 | — |

### 启动步骤

1. 起环境（run-local）：`db.sh up opengauss` + `nacos.sh` + `emqx.sh`。
2. 起 mock（run-local）：`mock.sh up`（endpoint:9096 + http:9999；源码在 skill `assets/mock/`）。模拟网关 ACK 回执可选 `mock.sh up gateway-sim -- -gateway GW-SIM-01 -devices DEV-SIM-01,DEV-SIM-02`（admin :19090，需 EMQX，模式见 mock README）。
3. 引导配置与资产：
   - `configs/config.yml`（Nacos 地址/命名空间 `nacosNamespace`，public 留空 `""`；鉴权时填 `username`/`password`）
   - `configs/public.pem` 必须存在（缺则 `bash tools/generate_keys.sh`），运行时以 `LICENSE_PUBLIC_KEY_PATH` 挂载
   - 开发 license：`$HOME/local/rbEdgeServer/licenses/dev001`（缺则 `cd tools && RBEDGE_LICENSE_DIR=$HOME/local/rbEdgeServer/licenses go run gen_lic.go dev001`；`vd/ alerts/ tsls/` 由脚本首启自动建目录）
4. 构建 + 启动：`bash scripts/run-local.sh`（探活 Nacos → 覆盖发布 `configs/run.yaml` + `configs/platform-base.yaml` → 端口预检 9020/9092/6264 → 编译 `bin/rbEdgeServer_<arch>` → `docker build` → `docker run --rm --network host --user $(id -u):$(id -g)`）。
5. EMQX exhook 注册（EMQX/edge 重启后需重做）：`bash scripts/run-local.sh exhook`（等价手动命令：将 `exhook.servers = [{name="rbedgeserver-local", enable=true, url="http://<emqx网关>:9020", failed_action=deny, auto_reconnect=60s}]` 写入 hocon 后 `docker exec emqx emqx ctl conf load --merge ...`）。
   - 验证：`docker exec emqx emqx ctl conf show exhook` 含 `rbedgeserver-local`，再发消息确认 edge 收到。**不要用 Dashboard API + 默认凭据判定**——凭据失效时返回 `BAD_API_KEY_OR_SECRET`，容易误读成注册失败。
6. 消息链路验证：

   ```bash
   mosquitto_pub -h 127.0.0.1 -p 1883 -i dev001 -t v1/gateway/dev001/data \
     -m '{"device":"dev001","attributes":{"temperature":25.5}}'
   ```

   判据：`edge.iot_message` 行数 +1（schema `edge`）；endpoint mock 打印 `type=FORWARD_DATA`；日志出现"转发消息成功"。设备模拟可用 run-local `mock.sh up device-sim`（持续上报并订阅 `rpc`/`attributes`）；网关回执模拟用 `mock.sh up gateway-sim`。

### 成功判据（启动段）

- `RbEdgeServer WebServer started in 9092`
- `连接 local emqx 成功` + `连接 remote emqx 成功`
- `Started gRPC server on :9020, version ...`（当前版本 `1.11.3`）
- 无 panic；logserver/rule 未起时的重试噪音属预期

### 已知坑

- **引导配置/license 公钥必需**：`scripts/run-local.sh` 检查 `configs/config.yml` 与 `configs/public.pem`（`-v` 挂不存在的文件会在容器内建成目录，启动报错难定位）；缺 `licenses/dev001` 仅告警，需自行生成。
- **本地账号**：`rb_edge` / `rb_log` 统一使用 `rb_app`（2026-11-02 起）；沿用旧容器时需由运维手工 `ALTER DATABASE <db> OWNER TO rb_app` + `REASSIGN OWNED BY <旧账号> TO rb_app`。服务启动只做 schema/权限检测并 fail-fast。
- **仓根启动约束（仅裸跑）**：`configs/config.yml` 按 `os.Getwd()` 读取；Docker 运行固定在 `/usr/local/edgeserver`，手工裸跑仍必须仓根。
- **运行目录已外迁**：`licenses/vd/tsls/alerts/logs` 在 `$HOME/local/rbEdgeServer`；改 license/vd 后需重启容器（启动时灌内存），仓库根不应出现这些目录。
- **endpoint-port 不可置 0/空**：HEAD 上直接 panic；"跳过 endpoint"旧做法已失效，用 9096 mock 顶。`device-serial-url` 也需 http mock，否则启动 panic。
- **FORWARD_DATA 条件**：`Message.From`（发布者 clientId）须等于 topic 中的 clientid，否则只落库/转发不发 endpoint；`mosquitto_pub` 需 `-i dev001`。
- **任意 MQTT 客户端连接/断开都触发 FORWARD_ONLINE/OFFLINE**（exhook 事件），勿误判为设备事件。
- **EMQX 容器内 127.0.0.1 是容器自身**：exhook URL 用宿主网关；exhook 是运行时配置，EMQX 重启丢失需重注册。
- **DB 表在 schema `edge`**：默认 search_path 下 `\dt` 看不到。本地远端 EMQX 与本地 EMQX 是同一个 broker（测试环境单 broker）；生产为独立远端。
- **本地配置改 `configs/run.yaml` / `configs/platform-base.yaml`**：二者分别是 Nacos 业务配置与 DB 连接的唯一真源（已入库），`scripts/run-local.sh` 每次启动覆盖发布；直接改 Nacos 控制台会被下次启动覆盖。
- **docker daemon 代理踩坑**：`/etc/docker/daemon.json` 若配置代理，宿主无线网 IP 漂移会导致拉镜像 `proxyconnect no route to host`；改 IP 后 `sudo systemctl reload docker` 热加载（`restart` 不会自启 nacos/opengauss/redis/txsql），并确认 `registry.openanolis.cn` 与 auth 域名 `dockerauth-cn-zhangjiakou.aliyuncs.com` 在 no-proxy 中。
- logserver 未起时每次日志上报打一行失败重试（噪音，非故障）；Nacos 开鉴权时在 `configs/config.yml` 填 `username`/`password`，`nacosNamespace` 与本地播种需一致。
