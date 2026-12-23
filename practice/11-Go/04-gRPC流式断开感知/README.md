---
type: knowledge
repo: global
tags: [Go, gRPC, stream, context, 断开感知, bufconn, connectCount]
date: 2026-08-21
---

# gRPC 流式 RPC 断开感知机制辨析

> 研究样本：rbiotserver `bypass/bypass_server.go` 的 connectCount 不归零缺陷。
> 实验代码：本目录 `lab/`（`go test ./...` 运行，三个实验见 §三）。

## 一、研究样本：bypass server 缺陷

rbiotserver 的 bypass 服务把设备消息通过 gRPC server-stream 推送给旁路客户端（pass / bypass-record）。服务端 `ForwardData` 用 `connectCount` 保证单客户端：

```go
// bypass/bypass_server.go:44-107（缺陷版，lab/server.go 为最小复刻）
for {
    select {
    case msg := <-BypassMsgChan:      // 只有业务 chan
        ...
        err = stream.Send(...)
        if nil != err {               // ← 唯一归零点
            atomic.StoreInt32(&b.connectCount, 0)
            return nil
        }
    }
}
```

**缺陷**：select 循环只监听业务 chan，不监听 `stream.Context().Done()`。客户端断开后 gRPC 会 cancel stream context，但循环感知不到；归零唯一路径是 `stream.Send()` 报错，而 Send 只在收到消息时执行——客户端崩溃后若流量停，`connectCount` 永不归零，新连接被 `ForwardData` 入口直接拒绝（`connectCount > 0` 即拒）。

## 二、核心机制：stream.Context() 何时 Done

gRPC 流式 RPC 中，服务端 handler 拿到的 `stream.Context()` 在以下时机被 cancel：

| 触发 | 机制 | 延迟 |
|---|---|---|
| 客户端主动取消 ctx / 关闭连接 | 客户端发 RST_STREAM 或关闭 TCP → 服务端 transport 感知 → cancel | 毫秒级（有 FIN/RST 时） |
| 客户端进程被杀（无 FIN） | TCP 重传超时（RTO 指数退避）→ 服务端 transport 感知 | 15s ~ 2min |
| 网络中断 / 断电 | 同上，或等 TCP keepalive | 15s ~ 2min / 默认 2h |
| 服务端 handler 返回 | 自身 return 后 ctx 自动 cancel | 立即 |

**关键点**：`stream.Context().Done()` 是 gRPC 官方提供的断开感知通道，服务端 handler 必须主动 select 它。不监听 = 对客户端断开完全失明。

**为什么 Send() 不立即失败**：TCP 断开检测依赖内核。进程被杀（无 FIN）时，服务端要等 TCP 重传超时（15s~2min）才在 Send 时报错；优雅退出（有 FIN）时，服务端没有 Recv 操作，**永远感知不到**——FIN 只影响读方向，服务端只写不读，写方向要等对端 RST 或 keepalive。

## 三、实验（lab/，grpc v1.38.0 与生产一致）

bufconn 内存 gRPC：客户端 Close 立即触发服务端 ctx cancel，精确复现「ctx 已 Done 但服务端不感知」的核心缺陷（真实 TCP 下进程被杀只是让 ctx cancel 来得更晚，同一缺陷）。

```bash
cd lab && go test ./... -v
```

| 实验 | 测试 | 结果 |
|---|---|---|
| C 基线 | 连接建立后 count=1，消息正常转发 | PASS（装置有效） |
| A 复现 | 客户端关闭 → 轮询 2s count 归零 | **FAIL：count 仍为 1（缺陷复现）** |
| B 修复 | 修复版（select 加 ctx.Done 分支）同场景 | PASS：归零 + 新连接可接入 |
| D 竞态 | 20 并发连接：缺陷版 check-then-act（加宽窗口）vs CAS 版 | PASS×2：缺陷版 20/20 通过检查（竞态实锤）；CAS 版恰好 1 赢家 |

修复版核心（lab/server_fixed.go）：

```go
for {
    select {
    case <-stream.Context().Done():   // 客户端断开 → 立即归零
        atomic.StoreInt32(&b.connectCount, 0)
        return nil
    case msg := <-b.msgChan:
        ...
    }
}
```

- 缺陷版 `server.go` / 修复版 `server_fixed.go` 对照
- bufconn 内存 gRPC，零外部依赖

## 四、结论与修复建议

1. **根因**：select 循环未监听 `stream.Context().Done()`，断开感知完全依赖 Send 报错（不可靠）。
2. **修复**：select 加 `case <-stream.Context().Done()` 分支，断开即归零退出。覆盖进程被杀 / 优雅退出 / 客户端取消。
3. **残余盲区**：网络中断 / 断电（无 FIN 无 RST）场景，ctx cancel 要等 TCP keepalive（默认 2h）。如需覆盖，服务端加 `grpc.KeepaliveParams` + `EnforcementPolicy`（分钟级感知），或客户端加 keepalive 参数。
4. **级联风险**（生产环境）：客户端崩溃后若流量不停，`BypassMsgChan`（cap 10）会满 → `BypassDataJob.Do()` 阻塞 → worker 卡死 → JobCacheQueue 满 → exhook 回调阻塞 → EMQX 受影响。修复 ctx.Done 后此风险自然消失（断开即退出循环，chan 不再被消费但也不再投递——exhook 侧有 `GetConnectCount() > 0` 前置判断）。

## 五、生产代码位置

- 缺陷：`rbiotserver/bypass/bypass_server.go:44-107`（归零点 :62/:82/:102）
- 入口拒绝：`bypass_server.go:30-37`
- 投递前置判断：`exhook/exhook_gao.go:138/163/457/531/578`
- 级联阻塞点：`worker/job/bypass_data_job.go:33`
- 实测记录：`rbiotserver/.opencode/tracking/debug-bypass-connectcount.md`（已复现）

## 六、学习记录（2026-08-21，gRPC 从零，AI 协助学习方法模式 2）

> 方法：`09-AI协作/docs/20-03-ai-learning-method.md` 模式 2（Probe → Plan → Teach → 后测），锚点 = 本专题 bypass bug，第二次试点。

### Probe 盲区地图

6 分支宽扫 + 1 题二分：RPC 基本概念 / protobuf / HTTP/2 / stream-TCP 关系 / context 传播答对（可能是再认本 README，Teach 阶段换角度题验证）；**调用模式分支在底部（连续两题 D）**——自报"知道有四种模式但无法区分"。

### Teach 六步要点

1. **RPC 本质 + protoc 分工**：.proto 是唯一真相源；protoc 生成客户端桩（NewStream + SendMsg + CloseSend）、服务端接口（RbBypassDataServer）、路由脚手架（ServiceDesc + Register + Handler）；业务实现自己写
2. **HTTP/2 多路复用**：帧 + stream ID + 多路复用；**协议 = 字节流的解读规则**——多路复用是分帧规则凭空创造的，底层 TCP 没变；stream 由第一个 HEADERS 帧生出；gRPC 状态码在 trailer
3. **"流式"三义**：① 通用语义（数据随时间展开，来一条处理一条，如 io.Reader）② gRPC 流式调用（一次调用多条消息）③ HTTP/2 stream（帧级通道，一问一答也是 stream）；消息 ≠ 碎片（Recv 永远拿到完整消息）
4. **四种调用模式**：stream 关键字修饰哪个方向，哪个方向就是多条消息序列；谁带 stream 谁写循环；`Recv` 到 `io.EOF` = 对方发送方向已关闭（CloseSend）
5. **server-stream 形态 + 并发模型**：每 stream 一个 goroutine；stream 参数创建时即绑定特定 HTTP/2 流（Send 不需要"区分目的地"）；bypass 消息来自全局 chan → 多 handler 会抢消息 → connectCount 强制单客户端的根因；流死 ≠ 连接死；Recv 错误语义（io.EOF = 正常结束 / 其他 = 异常死亡）
6. **context 生命周期**：断开感知是 transport 层的职责（阻塞读循环，FIN/RST/RST_STREAM 是内核/HTTP2 事件，毫秒级）；ctx.Done 是 transport 通知 handler 的唯一渠道；**信号到了没人听 = bypass bug 的本质**；覆盖边界 = 一切能到达 transport 的事件，"包根本不来"（网络中断/断电）靠 keepalive

### 概念纠正（学习中实际发生的误区）

| 误区 | 纠正 |
|---|---|
| "HTTP/1.1 撑不住"含糊 | 多路复用 = 撑不住（pipelining 存在但残废）；服务端流式 = 不支持（协议形态没有） |
| ctx 超时 = 发 FIN | ctx 超时/cancel = RST_STREAM（只杀一个流，连接活着）；FIN = 关连接（所有流死）；HTTP/1.1 无流粒度，取消只能杀整条连接 |
| Send 失败后再等 TCP 重传 | 顺序反了：TCP 重传超时在先，Send 报错在后（Send 报错是 TCP 放弃的结果） |
| "服务端持有消息挑选收件人" | 服务端不挑选：消息在各自 handler 内通过绑定的 stream 发出；bypass 消息来自全局 chan，被哪个 handler 抢走就发给谁 |

### 后测

复述覆盖 bug 五环节（两处精确化：count=1 是 handler 自己的代码写的 / Send 归零路径的两种失效模式）+ 换角度题 2/2（断电+无流量 = 永不归零；断电+有流量 = RTO 后归零但级联已发生）。

### 学习者独立发现：第二缺陷（check-then-act 并发竞态）

用第 5 步并发模型（每 stream 一个 goroutine）推出：`bypass_server.go:30-42` 的 check-then-act 非原子——Load(:30) 与 Store(:42) 之间隔着 token 检查(:38)，并发 handler 可全部通过检查 → 多消费者抢全局 chan、消息被劈分；任一方断开 Store 0 后第三方可再入，状态失控。修复：`atomic.CompareAndSwapInt32(&b.connectCount, 0, 1)` 原子抢占；与 ctx.Done 修复交互无覆盖风险（归零永远是旧 handler 返回前的最后一次写）。实验 D 验证：缺陷版（加宽窗口模拟 token 检查耗时）20/20 并发连接全部通过检查；CAS 版恰好 1 赢家（`race_test.go`）。
