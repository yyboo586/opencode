package main

import (
	"sync/atomic"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"lab/pb"
)

// BypassServerFixed 修复版：select 增加 stream.Context().Done() 分支。
// 客户端断开 → gRPC cancel stream context → 立即归零并退出循环。
type BypassServerFixed struct {
	pb.UnimplementedRbBypassDataServer
	connectCount int32
	msgChan      chan *pb.ForwardDeviceData
}

func NewBypassServerFixed() *BypassServerFixed {
	return &BypassServerFixed{msgChan: make(chan *pb.ForwardDeviceData, 10)}
}

func (b *BypassServerFixed) ForwardData(req *pb.ForwardDataRequest, stream pb.RbBypassData_ForwardDataServer) error {
	if atomic.LoadInt32(&b.connectCount) > 0 {
		return status.Errorf(codes.ResourceExhausted, "bypass 客户端已连接")
	}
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

func (b *BypassServerFixed) GetConnectCount() int32 {
	return atomic.LoadInt32(&b.connectCount)
}
