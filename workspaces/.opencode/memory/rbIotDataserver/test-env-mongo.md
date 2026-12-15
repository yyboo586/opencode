# 测试环境 Mongo 标准（rbIotDataserver）

> 项目事实：本仓库集成测试连哪个 Mongo、怎么配、为什么这么配。
> 本地启动全流程（含 openGauss/SQL 链）见 run-local.md；播种由 run-local skill 负责。

## 两条配置链（2026-08-31 起，本地测试默认走 Nacos 链）

**链 A：Nacos 链（当前生效，测试/服务共享）**
- `configs/configserver.yml`（ip:localhost, port:8848 非空）→ remoteConfigDb → Nacos `GetConfig(dataId, "iot_data_server")` → yaml → 全局单例 → mongo.Connect
- Nacos 2.4.3（run-local skill 部署，openGauss 后端 nacos_config 库）；**播种脚本是部署动作的一部分**：`bash ~/.config/opencode/skills/run-local/scripts/nacos-seed.sh`（幂等，--force 覆盖）
- 已播种 dataId（2026-09-02 更新）：`mongo`、`forward`、`database`（SQL 链，见下）、`mqtt_forward`（最小配置=合法 cron+空 sites，缺失时 mqttforward 启动 panic，故必播）；`aggregate` 未播且已随聚合 cron 删除订阅（2026-09-08，见 tracking/remove-aggregate-cron.md）
- **播种内容唯一事实源 = nacos-seed.sh 硬编码**（2026-08-31 拍板： configs/mongo.yml、forward.yml 已从仓内删除，git 历史可寻回）；Nacos 侧内容与删除前指纹逐字节一致（md5 593fdb81..）
- **容器对齐事实**：凭据 `admin / Test%4012345678 @ 127.0.0.1:27017` 直连 run-local 容器实测 AUTH_OK（root 用户在 admin 库，driver 解码 %40 后命中）——无需改容器
- **未播 dataId 的静默风险（实测锁定）**：GetConfig 404 时 err=nil、content=""（config.go 不查 GetConfig err）→ 单例零值 → 下游 `invalid host ":0"` panic 在 Connect 而非 Nacos 处

**链 B：localConfigDb 链（fallback）**
- 触发条件：`configs/configserver.yml`（或传入 NewDBPath 的任意文件）ip/port 任一为空 → localConfigDb → 读同目录 `mongo.yml`/`forward.yml`
- **configs/ 下 yml 已删（2026-08-31 拍板）**：fallback 分支触发时会 panic（ReadFile 失败）——即 fallback 通道已实质关闭，本地配置入口仅剩 configserver.yml（Nacos 地址）；需要 fallback 时手工建对应 yml 即等价

**SQL 链（2026-09-02 阶段二新增，同 configserver.yml 分流）**
- Nacos `dataId=database`（group 仍 iot_data_server）→ SqlConfig（host/port/user/password/databasename/maxopenconns/maxidleconns/connmaxlife，四要素必填缺失即 panic）
- run-local 指向 test_db_pg 影子表库（账号 `test_user`，口令见 run-local）；DSN 由 url.UserPassword 转义（无 Mongo %40 问题）

## 标准实例（run-local skill 部署）

- 容器 `mongo`，端口 **27017**，mongo:4.4，认证模式
- root：`admin / <run-local 口令>`（admin 库，roles: root）——mongo.yml 的 admin 即此用户（authSource=admin 默认，与"URI 无 authSource"约束自洽）
- 业务库 `rbiot`（集合按需自动创建）
- 部署：`bash ~/.config/opencode/skills/run-local/scripts/mongo.sh`
- Nacos：`bash ~/.config/opencode/skills/run-local/scripts/nacos.sh`（先 opengauss 后 nacos）+ `nacos-seed.sh`

## 本仓库测试配置链

- **配置内容唯一事实源 = nacos-seed.sh 硬编码段**（`admin / Test%4012345678 @ 127.0.0.1:27017`, db=rbiot）
- **%40 由来**：database.go:79 裸拼 URI，密码含 `@` 会报 `unescaped @ sign in user info`；mongo-driver 对 userinfo 做百分号解码，故配置写 `%40`（Go driver 实测解码后 AUTH_OK）
- **为何用 admin 不用 test_user**：URI 构造无 authSource 参数（默认 admin 库），rbiot 库用户连不上；config-only admin 可行

## 跑测入口

聚合 cron/airswitch 测试已随服务删除（2026-09-08，见 tracking/remove-aggregate-cron.md）；当前 Mongo 依赖测试：

```bash
go test ./internal/dataserver/aggregate/query/ -count=1   # 查询计算（依赖历史种子数据，见下"环境依赖型测试"）
go test ./internal/dataserver/data/ -count=1       # 仓储 + EnsureSchema（含 repair 用例，见下）
```

- 单例注意：`pkg.NewDBPath` 进程级单例，同包多测试函数共用先到者初始化
- 环境依赖型测试（见 tracking 缺陷 #7/#8）：`Test_repairAirswitchMoreDataXxx`（断言自相矛盾+TZ 依赖）、`Test_getAggregateDataList2`（**日期陈旧**：造数 2023-10 vs 查询 2024-04 且断言依赖 aggregate_data 有数——本机 Mongo 查 2024-04 窗口 0 行必 panic，遗留缺陷非链路问题）、`Test_repairAirswitchMoreDataXxx2`（依赖真实设备数据）
