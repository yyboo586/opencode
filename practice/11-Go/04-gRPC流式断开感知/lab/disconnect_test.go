package main

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	"lab/pb"
)

const bufSize = 1024 * 1024

func startServer(t *testing.T, srv pb.RbBypassDataServer) (lis *bufconn.Listener, close func()) {
	t.Helper()
	lis = bufconn.Listen(bufSize)
	gs := grpc.NewServer()
	pb.RegisterRbBypassDataServer(gs, srv)
	go func() {
		if err := gs.Serve(lis); err != nil {
			t.Errorf("grpc serve: %v", err)
		}
	}()
	return lis, func() {
		gs.Stop()
		lis.Close()
	}
}

func dial(t *testing.T, lis *bufconn.Listener) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.Dial("bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithInsecure())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return conn
}

// waitCount 轮询等待 connectCount 变为 want，超时返回 false。
func waitCount(t *testing.T, get func() int32, want int32) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if get() == want {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return get() == want
}

// 实验 C（基线）：客户端连接后不关闭，connectCount=1，消息正常转发。
func TestBaseline_ConnectedClient_CountOneAndMessageFlows(t *testing.T) {
	srv := NewBypassServer()
	lis, close := startServer(t, srv)
	defer close()

	conn := dial(t, lis)
	defer conn.Close()
	client := pb.NewRbBypassDataClient(conn)
	stream, err := client.ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "c"})
	if err != nil {
		t.Fatalf("ForwardData: %v", err)
	}

	if !waitCount(t, srv.GetConnectCount, 1) {
		t.Fatalf("连接建立后 connectCount 应为 1，实际 %d", srv.GetConnectCount())
	}

	srv.msgChan <- &pb.ForwardDeviceData{Datatype: 1, Data: "hello"}
	recvCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	recvDone := make(chan *pb.ForwardDeviceData, 1)
	go func() {
		rec, err := stream.Recv()
		if err != nil {
			t.Errorf("Recv: %v", err)
			return
		}
		recvDone <- rec
	}()
	select {
	case rec := <-recvDone:
		if rec.Data != "hello" {
			t.Fatalf("收到消息 data=%q，期望 hello", rec.Data)
		}
	case <-recvCtx.Done():
		t.Fatal("2s 内未收到转发消息")
	}
}

// 实验 A（复现缺陷）：客户端关闭后 connectCount 不归零，新连接被拒。
func TestReproduce_ClientDisconnect_CountStuckAndNewConnRejected(t *testing.T) {
	srv := NewBypassServer()
	lis, close := startServer(t, srv)
	defer close()

	connA := dial(t, lis)
	client := pb.NewRbBypassDataClient(connA)
	streamA, err := client.ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "a"})
	if err != nil {
		t.Fatalf("ForwardData: %v", err)
	}
	if !waitCount(t, srv.GetConnectCount, 1) {
		t.Fatalf("连接建立后 connectCount 应为 1，实际 %d", srv.GetConnectCount())
	}

	// 模拟客户端崩溃：直接关闭连接（bufconn 下立即触发服务端 ctx cancel）
	connA.Close()

	if !waitCount(t, srv.GetConnectCount, 0) {
		t.Fatalf("客户端断开后 connectCount 应归零，实际仍为 %d（缺陷复现）", srv.GetConnectCount())
	}

	// 新连接应能建立
	connB := dial(t, lis)
	defer connB.Close()
	streamB, err := pb.NewRbBypassDataClient(connB).ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "b"})
	if err != nil {
		t.Fatalf("新连接 ForwardData 被拒: %v", err)
	}
	_ = streamA
	_ = streamB
}

// 实验 B（修复验证）：修复版在客户端断开后 connectCount 归零，新连接可接入。
func TestFixed_ClientDisconnect_CountZeroAndNewConnAccepted(t *testing.T) {
	srv := NewBypassServerFixed()
	lis, close := startServer(t, srv)
	defer close()

	connA := dial(t, lis)
	client := pb.NewRbBypassDataClient(connA)
	streamA, err := client.ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "a"})
	if err != nil {
		t.Fatalf("ForwardData: %v", err)
	}
	if !waitCount(t, srv.GetConnectCount, 1) {
		t.Fatalf("连接建立后 connectCount 应为 1，实际 %d", srv.GetConnectCount())
	}

	connA.Close()

	if !waitCount(t, srv.GetConnectCount, 0) {
		t.Fatalf("客户端断开后 connectCount 应归零，实际仍为 %d", srv.GetConnectCount())
	}

	connB := dial(t, lis)
	defer connB.Close()
	streamB, err := pb.NewRbBypassDataClient(connB).ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "b"})
	if err != nil {
		t.Fatalf("新连接 ForwardData 被拒: %v", err)
	}
	_ = streamA
	_ = streamB
}
