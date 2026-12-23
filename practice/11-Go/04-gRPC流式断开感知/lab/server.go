package main

import (
	"sync/atomic"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"lab/pb"
)

// BypassServer 复刻 rbiotserver/bypass/bypass_server.go 的缺陷模式：
// select 循环只监听业务 chan，不监听 stream.Context().Done()，
// connectCount 归零唯一路径是 stream.Send() 报错。
type BypassServer struct {
	pb.UnimplementedRbBypassDataServer
	connectCount int32
	msgChan      chan *pb.ForwardDeviceData
}

func NewBypassServer() *BypassServer {
	return &BypassServer{msgChan: make(chan *pb.ForwardDeviceData, 10)}
}

func (b *BypassServer) ForwardData(req *pb.ForwardDataRequest, stream pb.RbBypassData_ForwardDataServer) error {
	if atomic.LoadInt32(&b.connectCount) > 0 {
		return status.Errorf(codes.ResourceExhausted, "bypass 客户端已连接")
	}
	atomic.StoreInt32(&b.connectCount, 1)

	for msg := range b.msgChan {
		if nil == msg {
			continue
		}
		if err := stream.Send(msg); err != nil {
			atomic.StoreInt32(&b.connectCount, 0)
			return nil
		}
	}

	return nil
}

func (b *BypassServer) GetConnectCount() int32 {
	return atomic.LoadInt32(&b.connectCount)
}
