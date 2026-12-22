package main

import (
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"lab/pb"
)

// 实验 D：并发连接竞态演示。
//
// 生产 bypass_server.go:30-42 的 check-then-act 非原子：
// Load(:30) 与 Store(:42) 之间隔着 token 检查(:38)，
// 并发到达的多个 handler 可能全部通过检查、全部置位，
// 导致多个消费者抢同一个全局 chan、消息被随机劈分。
//
// 本文件两个实现唯一的实验变量是入口检查：
//   - BypassServerRace：缺陷版 check-then-act，sleep 加宽窗口（模拟生产 token 检查耗时），竞态稳定可观察
//   - BypassServerRaceFixed：CAS 版，CompareAndSwapInt32 把检查与置位合成一步原子操作
//
// 两者的 select 循环都带 ctx.Done 分支（与实验 B 修复一致），
// 保证测试中客户端关闭后 handler 能退出，不干扰竞态观察。

type BypassServerRace struct {
	pb.UnimplementedRbBypassDataServer
	connectCount int32
	accepted     int32 // 通过入口检查的 handler 数（可观察量）
	msgChan      chan *pb.ForwardDeviceData
}

func NewBypassServerRace() *BypassServerRace {
	return &BypassServerRace{msgChan: make(chan *pb.ForwardDeviceData, 10)}
}

func (b *BypassServerRace) ForwardData(req *pb.ForwardDataRequest, stream pb.RbBypassData_ForwardDataServer) error {
	if atomic.LoadInt32(&b.connectCount) > 0 {
		return status.Errorf(codes.ResourceExhausted, "bypass 客户端已连接")
	}
	time.Sleep(10 * time.Millisecond) // 加宽窗口：生产此处是 token 检查（bypass_server.go:38）
	atomic.AddInt32(&b.accepted, 1)
	atomic.StoreInt32(&b.connectCount, 1)

	for {
		select {
		case <-stream.Context().Done():
			atomic.StoreInt32(&b.connectCount, 0)
			return nil
		case msg := <-b.msgChan:
			if nil == msg {
				continue
			}
			if err := stream.Send(msg); err != nil {
				atomic.StoreInt32(&b.connectCount, 0)
				return nil
			}
		}
	}
}

type BypassServerRaceFixed struct {
	pb.UnimplementedRbBypassDataServer
	connectCount int32
	accepted     int32
	msgChan      chan *pb.ForwardDeviceData
}

func NewBypassServerRaceFixed() *BypassServerRaceFixed {
	return &BypassServerRaceFixed{msgChan: make(chan *pb.ForwardDeviceData, 10)}
}

func (b *BypassServerRaceFixed) ForwardData(req *pb.ForwardDataRequest, stream pb.RbBypassData_ForwardDataServer) error {
	if !atomic.CompareAndSwapInt32(&b.connectCount, 0, 1) {
		return status.Errorf(codes.ResourceExhausted, "bypass 客户端已连接")
	}
	atomic.AddInt32(&b.accepted, 1)

	for {
		select {
		case <-stream.Context().Done():
			atomic.StoreInt32(&b.connectCount, 0)
			return nil
		case msg := <-b.msgChan:
			if nil == msg {
				continue
			}
			if err := stream.Send(msg); err != nil {
				atomic.StoreInt32(&b.connectCount, 0)
				return nil
			}
		}
	}
}

func (b *BypassServerRaceFixed) GetConnectCount() int32 {
	return atomic.LoadInt32(&b.connectCount)
}
