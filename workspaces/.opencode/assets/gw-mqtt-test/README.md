# gw-mqtt-test

直连边缘 EMQX，向网关主题发送控制命令，模拟“**覆盖 / 非覆盖**”两种同设备命令场景。

它**不经过** rbEdgeServer 的 dispatcher，也不修改服务端代码，只用于验证网关侧的回执归属行为。

## 安全默认

- 不加 `-confirm` 时**只打印计划，不连接、不发送**。
- 建议一次只测一个模式，每条命令只发 2 条，不循环、不压测。
- 默认目标是卫生间灯的设备 ID `C14482010373`、属性 `powerstate_3`；测试值 A=1、B=0，结束时通常是关灯。
  - 网关 payload 里的 `device` 用设备 ID `C14482010373`；`C14482010373/卫生间开关` 是 VD 显示名，网关不认这个带别名的名字。
- 不要把真实密码、日志、MQTT 凭据提交到仓库。

## 编译 / 运行

```bash
cd ~/.config/opencode/workspaces/.opencode/assets/gw-mqtt-test

# 先 dry-run，确认 topic、设备、属性
timeout 20 go run . -mode overwrite -interval 0

# 真正发送（示例：加密密码）
timeout 60 go run . -confirm \
  -mode overwrite -interval 0 \
  -broker 192.168.0.77:1883 \
  -gateway CE18ADB08289 \
  -device 'C14482010373/卫生间开关' \
  -property powerstate_3 \
  -username-enc '<配置里的 local-emqx-username>' \
  -password-enc '<配置里的 local-emqx-password>'
```

也可以直接给明文：

```bash
timeout 60 go run . -confirm -mode overwrite -interval 0 \
  -username '<明文>' -password '<明文>'
```

或使用环境变量：

```bash
export GW_MQTT_USERNAME='<明文>'
export GW_MQTT_PASSWORD='<明文>'
timeout 60 go run . -confirm -mode overwrite -interval 0
```

## 密码解密

边缘配置里的 `local-emqx-username` / `local-emqx-password` 是：

```text
base64(DES-CBC(PKCS5(明文)))
```

本工具用与 `rbEdgeServer/utils/des.go` 相同的 key/iv 解密：

- `-username-enc` / `-password-enc` 传配置原值；
- 程序不会打印解密后的值，只打印 `(set)`；
- 如果传了 `-username` / `-password` 明文，优先用明文。

## 确认网关 topic

下行 topic：

```text
v1/gateway/<gateway>/attributes
```

回执 topic：

```text
v1/gateway/<gateway>/attributes/response
```

`<gateway>` 默认 `CE18ADB08289`。如果不对，先在 edge 机器上确认：

```bash
timeout 10 docker exec emqx emqx ctl clients list | grep -i 'CE18ADB08289'
```

也可以用 `-pub-topic` / `-sub-topic` 直接覆盖完整 topic。

## 模式

### overwrite：模拟覆盖

```bash
timeout 60 go run . -confirm -mode overwrite -interval 0 ...
```

- 发 A（`powerstate_3=1`），紧接着发 B（`powerstate_3=0`）；
- `-interval 300ms` 可以模拟现场 300ms 网关间隔；
- 期望：A 无回执，B 收到 2 次回执 → `OVERWRITE_REPRODUCED`；
- 如果 A 无回执、B 只收到 1 次 → `FIRST_ACK_LOST`：网关可能在 BLE 帧发出前把 A 的目标状态合并成 B，只发最后一帧；
- 如果 A/B 各自 1 次 → `NO_OVERWRITE`，说明这次时序没覆盖。

> 2026-12-07 实测：`-interval 0` 时网关日志只有 B 的 `uart_send_data`（关灯帧），A 的 `set powerstate_3=1` 没有发帧；B 只收到 1 次回执。  
> 要复现 12/07 现场“B 收到两次回执”，用 `-interval 300ms`。

### 复现“A 的响应贴给 B”

关键窗口：**A 的 BLE 帧已发出，但 A 的响应还没回来，B 到达**。

- A 帧发出：约 1–104ms；
- A 响应：约 156–383ms；
- 所以 `-interval 150ms` 比 300ms 更容易命中“B 在 A 响应前到达”；
- 同 payload 也可以复现，例如 `-value-a 1 -value-b 1`。

```bash
timeout 60 go run . -confirm -mode overwrite -interval 150ms \
  -value-a 1 -value-b 1 ...
```

判读：

| A acks | B acks | 含义 |
|---:|---:|---|
| 0 | 2 | **复现成功：A 的响应被贴给 B** |
| 0 | 1 | 合帧：A 帧没发，或只有一个响应 |
| 1 | 1 | B 到得太晚，A 已经回执；把 interval 调小再试 |
| 1 | 2 | 异常，需要结合网关日志 |

### safe：模拟非覆盖

```bash
timeout 60 go run . -confirm -mode safe ...
```

- 发 A，等 A 的回执（最多 `-ack-wait`，默认 3s）；
- 收到 A 回执后再发 B；
- 期望：A、B 各自 1 次 → `SAFE_CONFIRMED`；
- 如果 A 在超时内没有回执，出于安全**不发送 B**，输出 `SAFE_ABORTED`。

### both：两个场景都跑

```bash
timeout 120 go run . -confirm -mode both ...
```

会发 4 条命令（overwrite 2 条 + safe 2 条），建议只在测试设备上使用。

### cross：不同设备并发

同一网关下选两台不同设备，各发 1 条：

```bash
timeout 60 go run . -confirm -mode cross -interval 0 \
  -device C14482010373 -property powerstate_3 -value-a 0 \
  -device-b A957200103E1 -property-b powerstate -value-b 1 \
  -gateway CE18ADB08289 ...
```

- 期望：A、B 各自 1 次回执 → `CROSS_BOTH_ACKED`；
- 如果一台有一台没有 → `CROSS_ACK_MISMATCH`；
- 如果某台多次 → `CROSS_DUPLICATE_ACK`；
- 回执计数只能证明“两台设备的 requestId 都正确返回”，不能证明物理总线并行；物理帧是否并行要看网关日志的 `uart_send_data` 时间差。

> 2026-12-07 实测（C14482010373 + A957200103E1）：
> - MQTT 两条 `pub` 间隔 6ms，都被接收；
> - `uart_send_data` 两帧间隔约 **125ms**（A 10:15:54.122，B 10:15:54.247）；
> - A、B 各自一次 ack，id 正确；
> - 结论：不同设备能并发接收/排队，ack 能正确路由，但物理帧仍串行发。

## 输出与退出码

```text
--- summary ---
A id=... acks=0
B id=... acks=2
  ... ack id=... status=0 msg=""
verdict: OVERWRITE_REPRODUCED（A 无回执，B 收到多次）
```

退出码：

| 码 | 含义 |
|---:|---|
| 0 | overwrite 复现成功 / safe 确认成功 |
| 1 | 连接、订阅、发布等执行错误 |
| 2 | overwrite 未复现（A/B 各自 1 次）或结果不符合预期 |
| 3 | safe 未确认 / safe 因 A 无回执中止 |

## 注意

- 这是**网关测试**，不是 edge 单飞修复测试；它绕过了 edge 的 dispatcher 和 ack tracker。
- edge 收到没有登记过的 requestId，可能打印 `respChan ... 未找到` 噪音，正常。
- 不要在生产高峰、有人使用的卫生间、或窗帘/门锁/电机类设备上做覆盖测试。
- 本工具只发 `powerstate_3` 灯控命令，默认值是开/关；如换成其他设备/属性，先确认安全。
