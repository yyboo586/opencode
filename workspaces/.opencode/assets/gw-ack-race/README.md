# gw-ack-race

## 用途

模拟 `rbEdgeServer` 下行控制命令在网关侧的“单 pending requestId”行为，验证：

- 同设备两条命令间隔 300ms 时，第一条回执是否会被第二条覆盖；
- 两条**不同命令**时，B 是否会拿到 A 的响应内容；
- 网关在 interval 内返回是否安全；
- 加大间隔、网关按队列匹配、边缘去重三种缓解方案的效果。

模型按 2026-12-07 网关日志行为抽象，不是网关源码。

## 文件清单

- `main.go`：离散事件模拟；
- `go.mod`：模块声明，无第三方依赖。

## 关联文档

- [边缘控制回执异常：同设备 ACK 覆盖](../../tracking/rbEdgeServer.md)
- 重点看「证据链」里的“Go 模拟”一节。

## 安装与启动

```bash
cd ~/.config/opencode/workspaces/.opencode/assets/gw-ack-race

# 两种不同命令：A=开（powerstate_3=1），B=关（powerstate_3=0）
# 不被覆盖：网关 250ms 返回，A/B 各自收到自己的响应
timeout 60 go run . -case safe

# 被覆盖：网关 383ms 返回，A 的响应被贴成 B，B 用 A 的响应收尾
timeout 60 go run . -case overwrite

# 相同命令：对应 12/07 网关日志里的实际样本
timeout 60 go run . -case same

# 两种都跑，并把事件日志存到文件
timeout 60 go run . -case both | tee /tmp/opencode/gw-ack-race-both.log
```

`-case` 可选：`safe` / `overwrite` / `same` / `both` / `all`。默认 `both`。

输出里重点看：

- `DEV resp physical=A/B data=...`：设备实际返回的响应内容；
- `GW ack id=...`：网关给这条响应贴的请求编号；
- `EDGE resolve ... data=...`：边缘最终拿到的响应内容。

`overwrite` 场景会看到：

```text
DEV resp physical=A data=...msg:on  -> GW ack id=B
EDGE resolve B data=...msg:on          ← B 拿到了 A 的响应
EDGE duplicate B ignored data=...msg:off
EDGE timeout A
```

说明：真实网关的 ack 只有 `device/id/status/msg`，如果两条命令都成功，`status/msg` 可能都是 0/空；模型用 `msg=on/off` 只是让差异可见。关键问题始终是 `id` 被贴错，不是响应内容一定不同。

## 模型假设

- 同网关命令串行，发布间隔 `interval`（默认 300ms）；
- 网关只保留一个 pending requestId，第二条命令覆盖第一条；
- 设备/BLE mesh 对每个帧都回响应，网关用当前 pending 拼回执；
- 边缘 5s 超时，1s/3s 退避，最多 3 次（含首次）；
- 虚拟时钟；同一毫秒的事件顺序由事件序号决定。

## 限制

- 不是网关源码，不能替代固件分析；
- 不同设备的真正并发、响应乱序、网络抖动未建模；
- 只用于验证边界和方案，不用于生产决策。
