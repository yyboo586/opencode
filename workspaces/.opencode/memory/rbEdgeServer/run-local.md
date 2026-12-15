---
type: reference
repo: rbEdgeServer
---

# rbEdgeServer 构建、测试与本地启动

本 skill 是 rbEdgeServer 的**项目领域知识**：构建、测试或本地启动时按此处流程执行。
原则性约束（文件组织、新包条件、OpenSpec 工作流）见 `AGENTS.md`，不在此重复。

## When to Activate

- 出服务镜像（构建 + lint + 跑测试 → .tar 镜像包）
- 单独跑测试（开发期改动验证）
- 编写或修改测试（尤其是 `storage/` 包及其 `executor/` 子包）
- 本地启动服务联调（Nacos 配置链 + endpoint/http mock 依赖）

## 服务构建

按顺序执行四步，前一步失败即停（不进镜像构建 / 不导出 tar）：

```bash
make lint        # 静态检查 (golangci-lint, 仅 storage 包)
make test        # 测试 (go test ./storage/..., 需 openGauss)
bash scripts/build.sh    # 交叉编译 + 打 docker 镜像
docker save rbedgeserver:v<version>_<arch> -o rbedgeserver_v<version>_<arch>.tar   # scripts/build.sh 成功后自动导出部署 tar 包
```

> scripts/build.sh 末尾会打印确切的 `docker save` 命令（含已提取的版本号 / 架构），直接执行该行即可，无需手填 version/arch。本地验证构建（amd64）可跳过此步。

**环境要求**
- Go 1.22.12（见 `go.mod`；2026-09-24 回退：v1.5.3 曾升 1.25.0，CI 用 GOTOOLCHAIN=local 的 go1.22.12 拒绝加载 `go 1.25.0` 模块，遂降回 1.22.12；唯一 >1.22 依赖 `x/sys` 降回 v0.30.0。注意 go.mod 不写显式 `toolchain` 行——与 `go` 行相同时 tidy 会自动删除）
- Docker
- 一个本地 replace 包在位（`../log`/rblog；tsl/visualdevice 已远端化：2026-09-24 模块路径迁移为 `codeup.aliyun.com/638574b811e7e265d480be8a/*`，2026-10-12 对齐 rbiotserver `faa8785` 删除本地目录 replace、pin codeup 伪版本——tsl@47c5cf0 / visualdevice@8761e7d，与此前本地 HEAD 相同 commit，内容零变化；首次构建需 codeup 网络可达）
- **docker daemon 代理踩坑（2026-10-12）**：`/etc/docker/daemon.json` 硬编码代理 `192.168.0.118:7890`，宿主用无线网 IP 会漂（当时实为 `.123`）→ 拉镜像报 `proxyconnect no route to host`。修法：改 IP 后 `sudo systemctl reload docker` 热加载（容器不停；`restart` 则 nacos/opengauss/redis/txsql 全 `restart=no` 不会自启，须手动 `docker start`）。另注意 anolis 拉取链 = `registry.openanolis.cn`（已 no-proxy 直连）+ **auth 域名 `dockerauth-cn-zhangjiakou.aliyuncs.com`（也须加入 no-proxy，否则代理死则拉取必炸；已直连验证 200）**

**`scripts/build.sh` 关键约定**
- **基础镜像平台自愈**（2026-10-12 加固）：`ensure_base_image` 在每段 `docker build` 前校验本地 `anolisos:8.8` 平台，与目标架构不符则显式 `docker pull --platform linux/$ARCH`。背景：经典 image store 同 tag 仅存单平台（后 pull 覆盖），而 BuildKit 对 FROM 缓存平台不符只告警（InvalidBaseImagePlatform）不重拉——复用错平台基础镜像，amd64 段 RUN 层 `exec format error`，arm64 段（binfmt 在位时）更隐蔽地产出用户态架构错误的镜像。**四仓 build.sh 已同步加固**（rblogserver/rbiotserver/rbIotDataserver，2026-10-12）；rbEdge v1.5.4 双架构实测通过
- **双架构一次性产出**（`ARCHS=(amd64 arm64)`，2026-09-24 起不再有单架构默认）：`bin/rbEdgeServer_amd64` + `bin/rbEdgeServer_arm64` + 两份 `.tar` 依次导出
- 版本号**自动提取**自 `rbEdgeServer.go`（main 的 `var Version`，单一事实源，避免双源漂移；启动时注入 `data.Version`）→ image tag 形如 `v<version>_<arch>`
- **提交惯例**：每个功能/修复 commit 须顺带升 `rbEdgeServer.go` 的 `var Version`（body 写 `chore(data): 版本号升至 x.y.z`）；曾漏升 tracing 提交（1.5.2 停留），后 amend 补 1.5.3。**2026-09-24 起本惯例暂停执行**（见 tracking/tracing-review-2026-09-24.md 决策节）
- 产物命名一律用下划线分隔（`rbEdgeServer_<arch>` / `v<version>_<arch>`）
- x86 host 上构建 arm64 镜像：只有 Dockerfile 出现 RUN 层时才注册 QEMU/binfmt（`dockerfile_has_run` 探测，2026-11-06 起）；当前 Dockerfile 无 RUN 层（yum 去掉、chmod 改 `COPY --chmod`），跨架构构建不需要 QEMU，无 privileged / 离线环境也能构建（Go 交叉编译本身也不需要 QEMU）
- `CGO_ENABLED=0` 静态链接，`-trimpath -ldflags "-s -w"`
- 本地包缺失 / 非 Go 仓库 / 版本号提取失败等前置检查会 `exit 1`

**产物**
- Go 二进制：`bin/rbEdgeServer_<arch>`（镜像/导出 tar 步骤 2026-09-24 起停用，见 scripts/build.sh 注释）
- Docker 镜像：`rbedgeserver:v<version>_<arch>`（例如 `v1.4.6_arm64`）
- 部署 tar 包（"镜像包"，构建后自动导出）：`rbedgeserver_v<version>_<arch>.tar`
- 部署机：`docker load -i rbedgeserver_v<version>_<arch>.tar`

## 执行测试

```bash
make test -v        # = go test -v ./storage/...
```

- 测试库：默认 DSN `...localhost:5432/test_db_pg`（对齐 run-local `init.opengauss.sql` 的 PG 兼容库；2026-09-21 修正——原默认 `test_db` 只由 integration-test 独立 compose 创建，run-local 容器没有该库，导致 `make test`/`scripts/build.sh` 必失败）。换库用 `TEST_DATABASE_DSN` 覆盖。
- `make test` 只覆盖 `./storage/...`。其他包（`visualdevice`/`license`/`exhook` 等）是历史代码：init 时硬读 `configs/config.yml`、绑 udp:123 等，未做测试治理；需要时单独 `go test ./xxx/...`，不纳入 `make test`。
- 2026-09-24 起：`logevent/` `tracing/` `data/`（tracing 配置）`localEmqxClient/`（tracing + rule_job）`worker/`（rulego_job）`rulego/client/` 等新代码带单测，均不纳入 `make test`，需单独 `go test ./xxx/...`；`.golangci.yml` 已升 v2 格式并收窄 storage 豁免，新代码保持全量 lint。

## 本地启动（Nacos 主线）

> 环境由 run-local skill 负责（`db.sh` / `nacos.sh` / `emqx.sh`）；Nacos 播种自 2026-09-23 起并入 `scripts/run-local.sh`（每次启动覆盖发布 `configs/run.yaml`，文件即真源），run-local `nacos-seed.sh` 组 4 随之移除。2026-11-02 起同时播种 `configs/platform-base.yaml` → `DEFAULT_GROUP/cipher-aes-platform-base.yaml`（DB 连接参数唯一来源，对齐 rblogserver）。
> `configs/run.yaml` 与生产种子 `Deployment/边缘服务器/<ver>/config/nacos/rbEdgeServer/run.yaml` **顶层字段集完全一致（仅值本地化）**，所以本地种子的维护不涉及生产配置字段/升级流程；生产种子仍由 Deployment 仓单独维护。
> endpoint/http 两个 mock 与 compose 一键形态已归档到 `/mnt/d/platform/z_archive/envs/local/`（2026-09-18 从 Deployment/local 迁出；compose 形态由其 `run.sh seed_edge` 从同一文件播种；该目录脚本仍按旧根路径编写，未验证可运行）。
> 运行时数据全部落 `$HOME/local/rbEdgeServer`（`RBEDGE_STATE_DIR` 可覆盖）：`licenses/ vd/ alerts/ tsls/ logs/` + `last-read-position.txt`；仓库根不再生成运行目录。容器名 `rbedgeserver-local`、镜像 `rbedgeserver:local`，`SKIP_BUILD=1` 可跳过编译/构建。

### 前置依赖

| 依赖 | 端口 | 用途 | 缺失后果 |
|---|---|---|---|
| openGauss | 5432 | 主库 `rb_edge`/统一账号 `rb_app`/口令见 run-local（表启动自建于 schema `edge`；本地 run-local 的 `rb_edge`/`rb_log` 均使用 `rb_app`，库/schema owner 迁移由运维手工处理） | 启动 fail-fast |
| Nacos | 8848 | 业务配置 `rbEdgeServer/run.yaml`（种子真源=仓 `configs/run.yaml`）+ 平台共享连接配置 `DEFAULT_GROUP/cipher-aes-platform-base.yaml`（种子真源=仓 `configs/platform-base.yaml`），`scripts/run-local.sh` 启动前覆盖发布 | 配置零值 → 下游 panic |
| EMQX | 1883 | 本地 + 远端 MQTT（本地播种均指向它） | 连接重试，消息链路不可用 |
| endpoint mock | 9096 | 替代 rbendpoint（gRPC） | `endpoint-port` 空/"0" → 启动 panic（`endPointClient/client.go:23`）；mock 未起 → 启动可过、转发报错重试 |
| http mock | 9999 | 替代 DU + 远端 IoT（device-serial/serverready/license/alert/query） | `device-serial-url` 请求失败 → 启动 panic（`data/config.go`） |
| rblogserver | 18008 | 日志上报（`/save/log`） | 非必需：失败重试日志噪音 |
| rbruleserver | 9527 | 规则引擎 gRPC | 非必需：健康检查重连日志噪音 |
| Redis | — | 本服务不依赖 | — |

### 启动步骤

1. 起环境（run-local）：`db.sh up opengauss` + `nacos.sh` + `emqx.sh`
2. 起 mock（run-local）：`mock.sh up`（endpoint:9096 + http:9999；源码在 skill `assets/mock/`）
3. 资产检查：`$HOME/local/rbEdgeServer/licenses/dev001`（缺则 `cd tools && RBEDGE_STATE_DIR=$HOME/local/rbEdgeServer go run gen_lic.go dev001`；license 工具/密钥在仓根 `tools/`+`configs/`）；`vd/ alerts/ tsls/` 由脚本首启自动建目录
4. 构建 + 启动：`bash scripts/run-local.sh`（探活 Nacos → 覆盖发布 `configs/run.yaml` + `configs/platform-base.yaml` → 端口预检 → 编译 `bin/rbEdgeServer_<arch>` → `docker build` → `docker run --rm --network host`）
5. EMQX exhook 注册（EMQX/edge 重启后需重做）：`bash scripts/run-local.sh exhook`（等价手动命令见下）

   ```bash
   printf 'exhook.servers = [{name="rbedgeserver-local", enable=true, url="http://172.17.0.1:9020", failed_action=deny, auto_reconnect=60s}]\n' > /tmp/exhook.hocon
   docker cp /tmp/exhook.hocon emqx:/tmp/exhook.hocon
   docker exec emqx emqx ctl conf load --merge /tmp/exhook.hocon
   ```

   验证：`docker exec emqx emqx ctl conf show exhook` 含 `rbedgeserver-local`，再发一条消息确认 edge 收到。**不要用 Dashboard API + 默认凭据判定**——凭据失效时返回 `BAD_API_KEY_OR_SECRET`，容易被误读成注册失败（2026-09-21 实际踩过）

6. 消息链路验证：

   ```bash
   mosquitto_pub -h 127.0.0.1 -p 1883 -i dev001 -t v1/gateway/dev001/data \
     -m '{"device":"dev001","attributes":{"temperature":25.5}}'
   ```

   判据：`edge.iot_message` 行数 +1（schema `edge`）；endpoint mock 打印 `type=FORWARD_DATA`；日志出现"转发消息成功"

   > 设备模拟：run-local `mock.sh up device-sim` 可持续上报（`-interval`，默认 5s）并订阅 `rpc`/`attributes` 打印收到的指令；`attributes` 下行需中心返回 visualdevice 类型（本地 http mock 返回空），演示用 `rpc` 路径。

### 成功判据（启动段）

- `RbEdgeServer WebServer started in 9092`
- `连接 local emqx 成功` + `连接 remote emqx 成功`
- `Started gRPC server on :9020, version ...`
- 无 panic；logserver/rule 未起时的重试噪音属预期

### 已知坑

- **本地 run-local 账号**：`rb_edge` / `rb_log` 均使用统一账号 `rb_app`（2026-11-02 起）；沿用旧容器时需由运维手工执行 `ALTER DATABASE <db> OWNER TO rb_app` + 在目标库内 `REASSIGN OWNED BY <旧账号> TO rb_app`。服务代码不处理 owner，启动期只做 `current_schema()`/权限检测并 fail-fast。
- **仓根启动约束（仅裸跑）**：`configs/config.yml` 按 `os.Getwd()` 读取（`config/config.go:27`）；Docker 运行已固定在 `/usr/local/edgeserver`，手工裸跑仍必须仓根
- **运行目录已外迁**：`licenses/vd/tsls/alerts/logs` 在 `$HOME/local/rbEdgeServer`；改 license/vd 后需重启容器（启动时灌内存），仓库根不应再出现这些目录
- **endpoint-port 不可置 0/空**：HEAD 上直接 panic（`client.go:23`），"跳过 endpoint"旧做法已失效——用 9096 mock 顶
- **FORWARD_DATA 条件**：`Message.From`（发布者 clientId）须等于 topic 中的 clientid，否则只落库/转发、不发 endpoint（`worker/forwardPhpJob.go:59`）；mosquitto_pub 需 `-i dev001`
- **任意 MQTT 客户端连接/断开都触发 FORWARD_ONLINE/OFFLINE**（exhook 事件），勿误判为设备事件
- **EMQX 容器内 127.0.0.1 是容器自身**：exhook URL 用宿主网关 `172.17.0.1`；exhook 是运行时配置，EMQX 重启丢失需重注册
- **DB 表在 schema `edge`**：默认 search_path 下 `\dt` 看不到
- **本地配置改 `configs/run.yaml`**：它是 Nacos 业务配置的唯一真源（已入库），`scripts/run-local.sh` 每次启动覆盖发布；直接改 Nacos 控制台会被下次启动覆盖。DB 连接参数改 `configs/platform-base.yaml`（同样每次覆盖发布），run.yaml 不再承载 `database` 节
- 本地"远端 EMQX"与本地 EMQX 是同一个 broker（测试环境单 broker）；生产为独立远端
- logserver 未起时每次日志上报打一行失败重试（噪音，非故障）
