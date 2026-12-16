---
title: rbIotDataserver 事实与待办
type: note
topic: rbiotdataserver-todo
date: 2026-09-10
updated: 2026-12-16
repo: rbIotDataserver
summary: rbIotDataserver 现行事实摘要与待办台账
template: fact-todo-v1
---


# rbIotDataserver 事实与待办

> 用途：仓库统一台账——`## 事实` 沉淀现行事实、机制与参考；`## 待办` 收敛需求、讨论与待办。


## 事实

- 1.4.10 → 1.5.5 已完成存储迁移（Mongo→openGauss）、聚合服务下线与聚合查询切 powermeter API 透传；Mongo 已全量退役。
- 部署前置：先启动 rbiotserver 并等 `:8008` 就绪，再启动 rbiotdataserver；Nacos `powermeter` 为必配。详细证据见 `## 待办` T1 背景/改动概览。


## 待办


| 编号 | 事项 | 状态 | 记录日期 | 说明 |
|---|---|---|---|---|
| T1 | 1.5.x 生产部署准备（1.4.10 → 1.5.x） | 进行中 | 2026-09-10 | 存储迁移 Mongo→openGauss + 聚合服务下线；按部署准备清单执行，含 4 项遗留待办 |


### T1 1.5.x 生产部署准备（1.4.10 → 1.5.x）

#### 背景

自 `1c1f473`（1.4.10）之后 6 个 commit 完成存储迁移（Mongo→openGauss）+ 聚合服务下线 + 聚合查询切透传。部署到新环境前需按本清单准备，防止遗漏。

#### 改动概览（1c1f473..HEAD）

| 提交 | 内容 |
|------|------|
| 4611227 | rberror 全仓错误构造收敛 WrapOp/WrapOpMsg（纯重构） |
| 7216530 | forever/forward 收口 Repo 接口（阶段一） |
| e84bc14 | forever/forward 存储实现 Mongo→openGauss（阶段二） |
| 8bd799c | log 模块迁移 openGauss：t_log 共享表 + StorageHook + uuid v7（阶段四） |
| f92f742 | 聚合 cron 服务下线收口 + 发布链补齐（1.5.1） |
| 96c8f62 | 聚合查询切电量计量 API 透传 + repair 空壳下线（1.5.2） |

#### 部署准备清单

##### 1. openGauss 数据库

- **建库**：`rb_iot` 必须 `DBCOMPATIBILITY 'PG'`（Oracle 兼容模式空串视为 NULL，炸 NOT NULL 列写入）
- **建表**：t_forever / t_forward / t_log / t_forever_data 均由启动 EnsureSchema 自建（幂等 IF NOT EXISTS），**不再依赖手工 init.sql**（init.sql 仅作蓝本）
- **GRANT（4 项，部署侧手工）**：
  1. `t_device` GRANT SELECT（两列 device_name/product_owner，JOIN 依赖）
  2. `t_forever` 建表进 rb_iot（若 rbiotserver 域未建；uk_t_forever_device_name 与 uk_t_device_name 构成 join 键双索引）
  3. `t_log` GRANT INSERT（表归 rbiotserver 域，dataserver 只写）
  4. `t_forever_data` GRANT INSERT/SELECT + CREATE（建索引；S3 实测 no-op 路径 test_user 放行，生产权限须核实）

##### 2. Nacos 配置（group=iot_data_server）

| dataId | 内容 | 状态 |
|--------|------|------|
| `powermeter` | 电量计量 API 转发 url（完整端点，为空启动 panic） | 新增必配 |
| `forward` / `mqtt_forward` | 既有配置 | 不变 |

- 本地回退：`configs/powermeter.yml`（Nacos 不可达时）

###### 踩坑实录（2026-09-10 生产启动 panic）

- **现象**：生产容器启动即 panic `powermeter forward url is empty!`（powermeter.go:79，InitPowerMeterConfig fail-fast），日志特征：Nacos 三次 `[404] config data not exist`（dataId=powermeter, group=iot_data_server）→ `[client.GetConfig] config not found` → panic
- **根因**：生产 Nacos 未播种 powermeter dataId（部署清单"新增必配"项遗漏）
- **关键行为**：**Nacos 可达但 dataId 不存在（404）时不会回退本地 powermeter.yml**——本地回退仅在 configserver.yml 的 ip/port 置空（Nacos 不可达）时生效。播种前启动必炸，属预期 fail-fast，非缺陷
- **处置**：Nacos 播种 dataId=powermeter / group=iot_data_server / type=yaml，字段 `url`（完整端点，如 `https://172.172.0.100:9530/power-meter/query/aggregate/noaudit/result`）；播种后重启即过


###### 踩坑实录（2026-09-10 生产启动 panic：EnsureSchema 超时）

- **现象**：powermeter 播种后重启，panic `EnsureForeverDataSchema 失败: ensure schema t_forever_data: timeout: context deadline exceeded`（rbIotDataserver.go:65）
- **根因**：`ensureSchemaCtx`（ensure_schema.go:12）给一次 EnsureSchema 调用**整体 5s 预算**（3 条 DDL 共享）。前三个 repo（t_forever/t_forward/t_log）通过，t_forever_data 超时——**生产表数据量大，CREATE INDEX 全表扫描超 5s**（复合索引 idx_t_forever_data_number_created 是 dataserver 侧独有，rbiotserver 侧 DDL 无此索引，若表内已有大量行则首次建索引必慢；并发写与 CREATE INDEX 的 SHARE 锁互斥会加剧阻塞）
- **处置（部署侧，无需改代码）**：停写后，用 gsql 手工执行 t_forever_data 三条 DDL（表 + 双索引，见 init.sql/forever_data_schema.go 蓝本），执行完重启服务——EnsureSchema 走 IF NOT EXISTS no-op 路径秒过
- **代码侧加固（未做，待拍板）**：`ensureSchemaTimeout` 5s 按测试小表设计，对生产大表 DDL 太紧；可提至 30s（需重新编译部署）
- **部署顺序补充**：大表首次建索引时，先手工执行 `t_forever_data` DDL（表 + 双索引），再启动服务，避免撞 5s EnsureSchema 超时

###### Nacos 播种内容模板（group=iot_data_server，type=yaml）

**dataId=`powermeter`**（电量计量 API 转发端点，url 为空启动 panic）：
```yaml
url: "https://172.172.0.100:9530/power-meter/query/aggregate/noaudit/result"
```

- 播种后重启服务即可，无需改代码
- 本地开发模式（Nacos 不可达）改 `configs/powermeter.yml`

##### 3. 行为变化（部署前知悉）

- QueryDeviceAggregateData 数据源切换：聚合查询已切 powermeter API（不再查本地聚合数据，数值会不同）；rtype=0 不再默认按 1；未登记设备可查；认证暂不携带（JWT/mTLS 未实现）
- RepairAggregateData 已下线：恒返回空成功响应
- Mongo 已全量退役；当前 1.5.5 不再需要 Mongo

##### 4. 部署顺序红线

1. 先启动 rbiotserver，等 `:8008` 就绪（日维护建当天 `t_log` / `t_forever_data` 分区）
2. 再启动 rbiotdataserver；启动只读检查当天分区，缺失 fail-fast

#### 遗留待办

- cmd/verify 工具退役（嵌套模块仍保留 mongo-driver）
- 缺陷 #22 空名单转发不生效：登记不修（对齐 #16 先例）
- 跨仓发现（rbiotserver ForwardDataJob Type=-1 无守卫 / heartdata nil 断言 panic）：待拍板
- **pytest 仓适配（跨仓）**：rbIotDataServer-pytest 的 QueryDeviceAggregateData 用例随聚合查询切透传已必红——需 pytest 仓加 powermeter 配置指向测试后端或改造用例（单独跟进）


## 相关 tracking 文档

- [rbIotServer 服务待办与问题台账](rbiotserver.md)

## 来源

- 原 `tracking/rbIotDataserver-1.5.x-生产部署准备.md`（2026-09-10，改名为 `tracking/rbIotDataserver.md` 并作为 T1 待办事项）