---
title: 物模型学习·上行数据线（rbEdgeServer）
type: note
topic: iot-thing-model-learning-uplink
date: 2026-12-28
updated: 2026-12-28
repo: rbEdgeServer
summary: 第一站：设备上报 → SetLastData → LastDataMap/LastData；4 个问题、阅读指针与验收点
template: note-v1
tags: [iot, tsl, learning]
---

# 物模型学习·上行数据线（rbEdgeServer）

> 背景：物模型学习第一站，沿一条设备上报走通 TSL 驱动的类型转换与设备影子更新。
> 所属路线：[物模型学习路线（rbEdgeServer）](物模型学习-rbEdgeServer.md)。
> 结论：待用户回答 4 个问题后补结论。

## 现行事实

### 场景

设备第一次上报（`LastDataMap` 为空），使用 `visualdevice/testdata/tsl_switch_3key.json`：

```json
{
  "device": "TEST_SW3",
  "device_type": "switch3",
  "attributes": {
    "powerstate_1": 1,
    "powerstate_2": 0
  }
}
```

TSL：`powerstate_1/2/3` 三个属性，均为 `bool`、`rw`。

### 问题清单

1. `SetLastData` 之后，`LastDataMap` 里有哪些 key？每个 value 的 Go 类型是什么？`powerstate_3` 会出现吗？
2. 此时 `LastData` 字符串长什么样？`device_type` 还在吗？为什么？
3. 如果把 `powerstate_1` 改成 JSON 的 `true`（不是 `1`），`SetLastData` 会成功吗？`powerstate_2` 还会写入吗？整体返回什么？
4. 如果把 `powerstate_1` 上报成 `1.5`，会被接受吗？这暴露了哪类校验缺口？

### 阅读指针

| 文件 | 看什么 |
|---|---|
| `visualdevice/testdata/tsl_switch_3key.json` | 三个 bool 属性的 TSL 定义 |
| SDK `visualdevice@v1.1.2/data/gao_lastdata.go` | 上报报文结构 `{device, device_type, attributes}` |
| SDK `visualdevice@v1.1.2/data/setLastData.go` | `SetLastData`（795）、`bool` 分支（42）、`toFloat64`（747） |
| `visualdevice/visualdevice.go` | `UpdateVisualDeviceData`（28）：锁内顺序、TSL 无效时删 cache、落盘频率 |

不要先看 `command_echo_test.go` 的断言；答完再对照。

### 验收点

- 能说出 `LastDataMap` 的 value 是 `int`，不是 `bool` 或 `float64`；
- 能解释 `LastData` 里 `device_type` 为什么会被保留；
- 能解释“单个属性失败不中断其他属性”，以及 `true` 为什么失败；
- 能指出 `1.5` 被截断说明缺少整数 / 范围校验；
- 能说出 `UpdateVisualDeviceData` 锁内做了哪几件事，以及 vd 文件是不是每条上报都落盘。

### 结论（待补）

- 用户回答后在此写“标准答案 + 代码证据 + 发现的缺口”。

## 待办

- [ ] 回答 4 个问题（只读，不改文件）。
- [ ] 对照验收点，确认 `LastDataMap` / `LastData` 预期。
- [ ] 需要时写一个表驱动测试（先加载 `tdd`）验证类型转换；测试放 `/tmp` 或经确认后入仓。

## 历史记录

### 2026-12-28

- 创建第一站；给出场景、4 个问题、阅读指针与验收点。
- 当前状态：等待用户回答；尚未改代码。
