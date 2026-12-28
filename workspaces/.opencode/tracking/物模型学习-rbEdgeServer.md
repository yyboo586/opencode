---
title: 物模型学习路线（rbEdgeServer）
type: note
topic: iot-thing-model-learning-rbedge
date: 2026-12-28
updated: 2026-12-28
repo: rbEdgeServer
summary: 结合 rbEdgeServer 学习 IoT 物模型（TSL）：三层模型、四站路线、阅读顺序、练习与进度
template: note-v1
tags: [iot, tsl, learning]
---

# 物模型学习路线（rbEdgeServer）

> 背景：以 rbEdgeServer 为样本学习 IoT 物模型（TSL），把“模型 / 影子 / 报文”三层分开，按一条上行、一条下行、事件与持久化逐步走通。
> 结论：先走“上行数据线”；第一站独立成 [上行数据线](物模型学习-rbEdgeServer-上行数据线.md)，其余站点进入时再拆独立 note，避免单文档膨胀。

## 现行事实

### 学习目标与边界

- 目标：能读懂 TSL，能解释一条设备上报 / 控制命令在 rbEdgeServer 里如何被解析、校验、存储、下发。
- 边界：本仓是 TSL 的消费者，不是生产者；不展开云端产品建模后台的操作。
- 版本基线（2026-12-28）：`rbEdgeServer` HEAD `3ff640d`（`yyb_chore`），`tsl v0.1.3`，`visualdevice v1.1.2`。
- 测试基线：当前工作区（含未提交改动）`go test ./visualdevice ./api` 通过（2.799s / 0.216s）。

### 三层模型（先分清再读代码）

| 层 | 是什么 | 代码 |
|---|---|---|
| TSL / 物模型 | 设备能力的数据字典（schema） | `Visualdevice.Tsl`（SDK `tsl`） |
| 设备影子 | 设备最新状态（instance） | `Visualdevice.LastData` / `LastDataMap` |
| 报文 | 设备真正收发的 JSON | 上行 `attributes` / 下行 `data` |

一句话：**TSL 是说明书，Visualdevice 是设备影子，LastData 是当前状态，报文是设备实际收发的 JSON。**

```mermaid
flowchart LR
  C[云端 iot-server<br/>产品 TSL] -->|/api/query/visualdevice| V[edge Visualdevice<br/>Tsl + LastData + Alert]
  D[设备 MQTT 上报<br/>attributes] -->|SetLastData| L[LastDataMap / LastData]
  V -.->|TSL 驱动类型转换| L
  V -->|BuildPropertyCommand / BuildServiceCommand| M[ControlMessage<br/>{device,id,data}]
  M -->|MQTT 下发| D
  D -->|回执| R[UpdateVisualDeviceResponse<br/>ACK / SSE / 回写 LastData]
  L -->|/api/device/lastdata| A[平台/规则引擎]
```

### 概念对照

| 概念 | 一句话 | 本仓落点 |
|---|---|---|
| 物模型 / TSL | 设备能力的数据字典 | `Visualdevice.Tsl` |
| 属性 property | 可读 / 可写的状态 | `Tsl.Properties` → `LastDataMap` |
| 事件 event | 设备主动上报的事件（info / alert / error） | `Tsl.Events` → `Alert` |
| 服务 service | 平台可调用的动作 | `Tsl.Services` → `BuildServiceCommand` |
| 设备影子 | 设备最新状态的缓存 | `Visualdevice.LastData` |
| 产品 | 一类设备的模板 | `Tsl.ProductId` |

带三个问题读：

1. 状态归谁管？云端管 TSL，边缘管影子，设备管真实状态。
2. 谁依赖谁？边缘依赖云端 TSL；命令构建依赖 TSL；设备报文依赖 identifier。
3. 什么会变？TSL 版本、设备固件报文、云端 API；这解释了 `UpdateTsl`、24h 刷新、`pruneLastDataMap` 为什么存在。

### 四站路线

| 站 | 主题 | 产出 | 状态 |
|---|---|---|---|
| 1 | 上行数据线 | fixture → `SetLastData` → `LastDataMap` / `LastData` | 进行中（详见独立 note） |
| 2 | 下行控制线 | TSL service / property → `ControlMessage` → MQTT → ACK / 回写 | 未开始 |
| 3 | 事件与报警 | `Tsl.Events` → `Alert` → `FORWARD_EVENT` | 未开始 |
| 4 | 持久化与 TSL 变更 | 设备创建 / 24h 刷新 / `vd` 落盘 / `UpdateTsl` | 未开始 |

站点 2–4 的详细练习在进入时拆独立 note；本文件只保留路线与指针。

### 每站阅读指针

| 站 | 读什么 | 重点 |
|---|---|---|
| 1 | `visualdevice/testdata/tsl_switch_3key.json`、`tsl_ac_wired.json`；SDK `gao_lastdata.go`、`setLastData.go`；repo `visualdevice/visualdevice.go` | 上报 JSON → 类型转换 → `LastDataMap`；`bool` 存 `int`、struct 按 index 累积 |
| 2 | SDK `command.go`；repo `api/command.go`、`visualdevice/dispatcher.go`、`device_response.go` | `BuildServiceCommand` / `BuildPropertyCommand`；同网关串行；回执不等于执行成功 |
| 3 | repo `updateDeviceAlertData.go`；SDK `data/deviceAlert.go`、`alert/alertData.go` | `Event.Type`、`OutputData`；alert 规则匹配与回调 |
| 4 | repo `visualdevice.go`、`vd_persist.go`；SDK `setLastData.go` 的 `UpdateTsl` | 启动加载、24h 刷新、每 5 次上报落盘、TSL 变更后的状态一致性 |

### 学习方法

- 先画图再读代码；每站先回答“问题清单”，再对照代码。
- 每站至少写一个可执行的证据：测试、`go test` 或一段最小程序。
- 测试就是物模型的可执行文档；写测试前加载 `tdd`。
- 不顺序读 `setLastData.go`（800+ 行）；从 `SetLastData` 入口跳到需要的类型分支。
- 同一份 TSL 可能来自 JSON（map）、Mongo（primitive.D）或数组，`DataType.Specs` 是 `interface{}`；先按 fixture 的 JSON 形态理解。
- 代码是真相源；文档只记学习路线、问题与结论，不复制易变实现细节。

### 时间安排（建议）

| 天 | 内容 | 时间 |
|---|---|---|
| 1 | 概念 + fixture + TSL 结构，产出属性表 | 1.5h |
| 2 | 上行 `SetLastData` + 一个测试 | 2h |
| 3 | 下行命令 + 时序图 | 2h |
| 4（可选） | 事件 / 报警 + 持久化 / TSL 变更挑刺 | 2h |

### 相关资产

- 第一站：[物模型学习·上行数据线](物模型学习-rbEdgeServer-上行数据线.md)
- 代码入口：`/mnt/d/platform/rbEdgeServer`
- SDK：`tsl@v0.1.3`、`visualdevice@v1.1.2`（Go module cache）

## 待办

- [ ] 第一站：按 [上行数据线](物模型学习-rbEdgeServer-上行数据线.md) 回答 4 个问题并对照验收点。
- [ ] 第一站完成后进入第二站（下行控制线），拆独立 note。
- [ ] 第三、四站按路线推进；每站完成后更新本文件“四站路线”状态与 `## 历史记录`。

## 历史记录

### 2026-12-28

- 创建本路线；确定“三层模型 + 四站路线”结构，第一站拆独立 note。
- 选定第一站“上行数据线”；给出 4 个问题、阅读指针与验收点。
- 核对基线：HEAD `3ff640d`，`tsl v0.1.3` / `visualdevice v1.1.2`；`go test ./visualdevice ./api` 通过。
