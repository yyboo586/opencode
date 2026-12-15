---
title: rbiotserver 生产部署准备清单
type: howto
topic: rbiotserver-deploy-prep
status: 现行
date: 2026-09-11
updated: 2026-11-04
repo: rbiotserver
summary: 2.7.0→2.8.1 部署/升级检查清单
---

# 生产部署准备清单（3934ab7 起，2.7.0 → 2.8.1）

> 2026-11-24 随本仓 memory/ 迁回工作区 `memory/rbiotserver/`。

> 对齐 rbIotDataserver/tracking/deploy-prep.md。面向全新环境部署与旧环境（2.6.0 Mongo）升级（生产存量升级已完成）。
> **生产现状（2026-09-11）**：生产已升级 2.8.1，三表已分区化（t_forever_data 295 分区含回灌 375 万行/87s）；本文档为部署/升级参考手册（新环境全量 + 旧环境升级增量）。
> **etl 融合升级（2026-09-11）**：建表 + forever_data 历史分区预备融合进 etl 主流程，一条命令跑完；`upgrade/schema/init.sql` 已移除（漂移源，详见遗留待办）。

## 背景

自 `3934ab7`（2.7.0，Mongo→openGauss 迁移完成）起 5 个 commit 完成错误处理收敛 + uuid V7 + 三表日分区化 + 部署链建设，版本号推进至 2.8.1（test1 分支）。部署到新环境或升级存量环境前按本清单准备，防止遗漏。

## 改动概览（3934ab7..HEAD，含 3934ab7）

| 提交 | 日期 | 版本 | 内容 |
|------|------|------|------|
| 3934ab7 | 2026-08-28 | 2.7.0 | **Mongo→openGauss 迁移完成**：repository 14 模块迁 pgx + `storage/executor` 封装（双方言 SQL）+ 存储契约；devices/tsl/prd/api/user/license/worker/visual/log 等全业务适配；35 个 openspec change 归档（427 文件 +46919 行） |
| 8219062 | 2026-08-29 | 2.7.0 | rberror 全仓错误构造收敛 WrapOp/WrapOpMsg 单行形态（576 处替换，净 -2238 行）；顺带修 powermeter:209 必现 panic |
| 9faefc9 | 2026-08-29 | 2.8.0 | errorhandler 9 包统一至 utils 双函数（HandleRbErrorHTTP/HandleRbError，errors.As 对齐宪法）；版本号 2.7.0→2.8.0 |
| b0e2cee | 2026-09-03 | 2.8.0 | uuid 依赖 RichardKnop/uuid→google/uuid 升级 V4→V7（33 文件 61 处）；ID 仍 36 字符，varchar(64) 与存量 V4 兼容 |
| 1b28ac4 | 2026-09-11 | 2.8.1 | **三表日分区化**（t_log/t_mqtt_message/t_forever_data）替代行级 TTL 清理；移除 DeleteByCreatedAtLte 与 3 个 TTL goroutine；build.sh 双架构镜像链 + install.sh/start.sh 部署脚本 + Makefile 质量门；新增 forever_data_migrate 回灌工具（gitignored） |

纯重构提交（8219062/9faefc9/b0e2cee）无部署面影响；部署相关变化集中在 3934ab7（建表/ETL）与 1b28ac4（分区/BREAKING/部署脚本）。

## 部署准备清单

### 1. openGauss 数据库

- **建表**：14 张表由服务启动 EnsureSchema 自建（幂等 IF NOT EXISTS，DDL 权威在 `storage/repository/*.go`）；etl 主流程同逻辑 ensureAllTables（一条命令含建表），无手抄蓝本
- **建库/建用户/授权核心 SQL**（生产参数 APP_USER=rb_app / APP_DB=rb_iot，gsql 执行；2026-11-02 起平台统一账号 rb_app，不再按服务拆分）：

```sql
CREATE USER rb_app WITH LOGIN PASSWORD '你的密码';
CREATE DATABASE rb_iot OWNER rb_app DBCOMPATIBILITY = 'PG';  -- PG 兼容模式必须（Oracle 模式空串视为 NULL，炸 NOT NULL 列 ETL）
GRANT ALL ON SCHEMA public TO rb_app;
GRANT ALL ON ALL TABLES IN SCHEMA public TO rb_app;
GRANT ALL ON ALL SEQUENCES IN SCHEMA public TO rb_app;       -- SEQUENCE UPDATE 权限：migrator setval 需要
```

- 以上语句 `upgrade/migrate.sh` 已封装（幂等可重跑，gitignored 不入库，部署机单独拷贝），优先跑脚本；手工执行用上面 SQL
- **连接池**：database dataId **无池键**（词表见 §3）；executor 硬编码默认 MaxOpenConns=50 / MaxIdleConns=10 / ConnMaxLifetime=30min（executor.go:110-112），不可经 Nacos 调整

### 2. 数据迁移（etl 工具，仅 x86；gitignored 不入库，构建机单独拷贝）

etl 已融合建表与分区预备，**一条命令**完成「14 表 EnsureSchema → forever_data 历史分区预备 → 12 模块迁移 → 逐模块行数核对 + 分区落位核对 → forever setval」：

```bash
cd cmd/etl && ARCH=amd64 ./build.sh                  # 构建机：产物 bin/etl_linux_amd64（CGO_ENABLED=0 静态，宿主机直接跑）
# migrator_config.yml 现场手写（无 .example 模板；mongo 5 字段 + opengauss 6 字段，见 cmd/etl/README.md）
./bin/etl_linux_amd64 migrator_config.yml            # 部署机：一条命令内含逐模块行数 + 分区落位核对（幂等可重跑）

cd ../etl-verify && mkdir -p bin && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o bin/etl-verify_linux_amd64 .   # 构建机：内容级校验工具
./bin/etl-verify_linux_amd64 -count -content ../etl/migrator_config.yml # 部署机：行数 + 内容双维度
```

- **前置红线**：跑前必须停 dataserver 写 Mongo（B2），否则迁移期间 dataserver 仍写 Mongo 导致不一致；**log/mqtt_message 不迁**（31 天瞬态，从空开始）
- **forever_data 历史分区预备**（内置，见 cmd/etl/README.md）：Mongo 聚合分析存量 min/max(date) → 最早日早于今天则 DROP 重建（内联最早历史日分区）→ 升序 ADD 到今天（**无数据空隙日也逐日补齐**，分区名连续）→ 重跑走幂等补缺口分支；迁移后分区落位核对（tableoid 行归属，逐分区校验，全量吸进单分区即 fail-fast）——保证保留期 DROP 语义对历史数据生效
- **initdb 子命令保留**：`./etl initdb migrator_config.yml` 仅建 14 空表（与主流程同逻辑 ensureAllTables），单独建表场景用
- **配置**：工具独立连接（不依赖 config/database 包），`migrator_config.yml` 现场手写（**无 .example 模板**；格式 = mongo 5 字段 + opengauss 6 字段，见 cmd/etl/README.md）；etl-verify 复用同格式配置（复制一份即可）
- **校验**：etl 内置逐模块行数核对 + forever_data 分区落位核对（主命令自动）；内容级用 `cmd/etl-verify -count -content` 直连 migrator_config.yml（**run-verify.sh 仅本地容器形态，生产不适用**）
- **交付**：`bin/etl_linux_amd64`、`bin/etl-verify_linux_amd64` 与 `migrator_config.yml` 均 gitignored，构建机编译后拷部署机（cmd/ 工具不入库，见遗留待办）

### 3. Nacos 配置（group=iot_server）

> 背景：2.5.6 起 Nacos 已有 10 个 dataId（device_acl / device_api / emqx / grpc / https / server / session / system_topic / visual_device / worker），2.6.0 → 2.8.1 词表零变化（三 tag 源码核对）；存储项旧版名为 `mongodb`。旧环境升级**只需新增 `database`**；全新环境 11 个走 nacos-seed.sh 组 2 全量模板一次播种。

| dataId | 新增内容 | 缺失/错误后果 |
|--------|----------|---------------|
| `database` | host/port/user/password/databasename（openGauss 四要素）；**maxdatalife**（保留天数，**≤30 启动 panic**，沿用旧 `mongodb` 值）；**maxforeverydatalife**（≤0 时 t_forever_data 跳过清理但预建照常）；**无池键**（池硬编码 50/10/30min，勿照抄 dataserver 词表） | 四要素缺失 MustInitExecutorFromConfig panic；maxdatalife≤30 启动 panic；误用 dataserver 词表（含 maxopenconns 等）不报错但值不生效 |
| 其余 10 个 | 既有，升级不动 | 404 静默零值 → 下游 panic（逐项后果见 run-local.md） |

- 旧 `mongodb` dataId 保留：2.8.1 不再读取，作回滚依赖；验收后再决定清理
- **Nacos 行为红线**（dataserver 踩坑同源）：configserver.yml ip/port 非空时，Nacos 可达但 dataId 不存在（404）**不会回退本地 configs/*.yml**——本地回退仅在 ip/port 置空时生效；先播种 `database` 再换 2.8.1 二进制，否则启动 panic
- 全新环境 11 dataId 一次播种核对齐全再启动（内容模板：run-local skill `nacos-seed.sh` 组 2）

### 4. EMQX 链路（服务能起 ≠ 消息链路通）

- **exhook 注册**：EMQX exhook.servers 需含 `{name=rbiotserver, url=http://<rbiotserver_ip>:9000, failed_action=deny, auto_reconnect=60s}`；**EMQX 重启注册丢失需重做**；rbiotserver 侧 exhook gRPC 监听 :9000
- **t_mqtt_user 必须有 system_user 行**：rbiotserver 自身 mqttclient 硬编码 `system_user` 口令（见 `client.go:83-84`，本文不记明文）；exhook OnClientAuthenticate 校验 `md5(password+salt)`，空表则设备接入认证全拒。插入示例（password = md5(明文+salt)）：
  ```sql
  INSERT INTO t_mqtt_user (username, password, salt) VALUES
    ('system_user', 'de967f81a9769c32e36446095d2d5329', 'UZnG8Y2x');
  ```
- **双实例并存红线**：clientid（`mqtt_message_return`）与回环 topic（`mqtt/message/return/rb`）**硬编码**于 mqttclient/client.go:83/125，不是 Nacos `emqx` 字段——Mongo 版与 SQL 版并存连同一 EMQX 时因 clientid 相同会互踢，切换期间同一 EMQX 只能有一版在连

## 部署顺序（全新环境）

1. `bash migrate.sh`（建库建用户授权，幂等）
2. Nacos 播种（新环境 11 dataId，含 maxdatalife>30；旧环境升级仅新增 database，见 §3）
3. ETL 迁移（`./etl migrator_config.yml` 一条命令：建表 + 分区预备 + 迁移 + 内置校验；内容级另跑 etl-verify，见 §2；先停 dataserver 写方）
4. build.sh 产镜像 → install.sh 部署（或 docker load + docker cp 热更新）
5. EMQX exhook 注册 + t_mqtt_user system_user 插行
6. 验证（见验证清单）

## 构建与部署链（2.8.1 新增，与其他仓库工作流对齐）

| 环节 | 脚本 | 要点 |
|------|------|------|
| 构建 | `build.sh` | make lint + test 质量门（范围 Makefile GATE_PKGS 15 包）→ 双架构交叉编译（CGO_ENABLED=0 静态）→ 逐架构镜像 + docker save tar；版本号单一事实源 api/version.go |
| 部署 | `install.sh` | 部署机 load tar → 写 configserver.yml（Nacos 引导，宿主机挂载覆盖镜像内置开发值）→ docker run（参数与生产 inspect 对齐：rbnetwork/172.172.0.20/8008/30009，--ulimit core=-1）→ 轮询 /server/ver 验证；容器已存在幂等跳过 |
| 运行 | `start.sh` | core dump（GOTRACEBACK=crash）+ 10s 监护循环；**热更新**：docker exec kill 进程 + docker cp 新二进制，循环自动拉起，容器不重启不丢运行时状态 |
| 自包含升级包 | `upgrade/build_upgrade.sh`（gitignored） | 存量升级工具链，**不再维护**（init.sql 已移除，见遗留待办） |

## 验证清单

- `/server/ver` 返回 `2.8.1`（Dockerfile HEALTHCHECK 同端点）
- 分区数参考：`t_log`/`t_mqtt_message` 约 38 个（31~33 保留 + 7 预建）；`t_forever_data` 约 728 个（生产含回灌 295 个为存量起点，随时间递增）；etl 迁移完成的表应分区名**连续无空缺**（存量 minDay ~ 今天逐日齐备，SQL 校验式见 etl 日志）
- ETL 校验：逐模块行数核对全绿 + forever_data 分区落位核对全绿（etl 内置）；内容级另跑 etl-verify（-count -content）
- 日维护日志：无预建/清理失败记录；启动链 panic 缺失即预建成功
- 数据库侧：`pg_partition` 分区数稳定、无 DROP 相关异常
- EMQX：exhook 注册在位（重启 EMQX 后核对）、设备消息链路通（消息落 t_mqtt_message、回环 topic 正常）
- dataserver gRPC :9090 连通（设备数据落库依赖）

## 遗留待办

- **`upgrade/schema/init.sql` 已移除（2026-09-11，mv /tmp 避免漂移）**：原存三处漂移（uk_t_device_iot_username 未随 repo 降级为普通索引 / 三张大表缺分区 DDL / t_log 缺 device_name 列与 pattern_ops 索引）——手抄蓝本与 repo DDL 权威必然漂移，建表 DDL 唯一权威为 `storage/repository/*.go`（EnsureSchema / etl ensureAllTables 同源执行）；`upgrade/build_upgrade.sh` 若再启用需从 repo DDL 重新提取
- **etl 列定义手抄点**：`cmd/etl/partition_prep.go` foreverDataPartitionDDL 列/PK/索引手抄自 repo（重建路径唯一手抄点，注释已标注权威源），漂移由 etl-verify 内容级对比兜底
- **cmd/ 工具与 upgrade/ 均不入库**（.gitignore：cmd/etl、cmd/etl-verify、cmd/replay、cmd/replay-verify、cmd/forever_data_migrate、upgrade/）——部署机使用需单独拷贝，跨机器不可从 git 恢复
- **Makefile gate 排除包**（既有失败，不修不改）：api/device、dataserver、devices/systest、worker/deviceStatus、rulego/visual（详见 Makefile 注释）；全仓 vet 尚有 6 处历史债务（api/device 2 / visual 3 / exhook 1）
- **既有问题登记**：tsl/pkg（docs/ fixture 缺失）与 worker/deviceStatus（deviceRepoHolder 未注入）测试失败为既有问题（uuid V7 迁移时复确）