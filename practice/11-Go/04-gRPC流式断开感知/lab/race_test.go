package main

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	"lab/pb"
)

const raceClients = 20

// dialE 是 goroutine 安全版的 dial（goroutine 内禁用 t.Fatal）。
func dialE(lis *bufconn.Listener) (*grpc.ClientConn, error) {
	return grpc.Dial("bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithInsecure())
}

// concurrentConnect 用 start 闸门让 raceClients 个 ForwardData 调用同时发出，
// 连接保持打开（由调用方清理），返回各连接。
func concurrentConnect(t *testing.T, lis *bufconn.Listener) []*grpc.ClientConn {
	t.Helper()
	conns := make([]*grpc.ClientConn, raceClients)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < raceClients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			conn, err := dialE(lis)
			if err != nil {
				t.Errorf("dial: %v", err)
				return
			}
			conns[i] = conn
			// 输家客户端的错误可能在 ForwardData 或首次 Recv 才暴露，此处不判定
			_, _ = pb.NewRbBypassDataClient(conn).ForwardData(context.Background(), &pb.ForwardDataRequest{Data: "race"})
		}(i)
	}
	close(start)
	wg.Wait()
	return conns
}

func closeConns(conns []*grpc.ClientConn) {
	for _, c := range conns {
		if c != nil {
			c.Close()
		}
	}
}

// 实验 D-1（缺陷版）：check-then-act 加宽窗口下，并发连接全部通过检查——竞态实锤。
func TestD_Race_BuggyVersion_MultipleHandlersPassCheck(t *testing.T) {
	srv := NewBypassServerRace()
	lis, closeSrv := startServer(t, srv)
	defer closeSrv()

	conns := concurrentConnect(t, lis)
	defer closeConns(conns)

	waitCount(t, func() int32 { return atomic.LoadInt32(&srv.accepted) }, raceClients)

	got := atomic.LoadInt32(&srv.accepted)
	if got <= 1 {
		t.Fatalf("缺陷版：期望多个 handler 通过检查（竞态），实际 %d/%d", got, raceClients)
	}
	t.Logf("缺陷版：%d/%d 个 handler 通过检查——check-then-act 竞态实锤", got, raceClients)
}

// 实验 D-2（CAS 版）：并发连接恰好 1 个赢家。
func TestD_Race_CASVersion_ExactlyOneWinner(t *testing.T) {
	srv := NewBypassServerRaceFixed()
	lis, closeSrv := startServer(t, srv)
	defer closeSrv()

	conns := concurrentConnect(t, lis)
	defer closeConns(conns)

	waitCount(t, func() int32 { return atomic.LoadInt32(&srv.accepted) }, 1)

	if got := atomic.LoadInt32(&srv.accepted); got != 1 {
		t.Fatalf("CAS 版：期望恰好 1 个赢家，实际 %d/%d", got, raceClients)
	}
	if got := srv.GetConnectCount(); got != 1 {
		t.Fatalf("CAS 版：connectCount = %d，期望 1", got)
	}
}
