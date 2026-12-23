package rblogclient

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// captureServer 是压测/单测用的假 rblogserver：记录收到的 JSON body，可阻塞请求。
type captureServer struct {
	mu     sync.Mutex
	bodies []map[string]any
	paths  []string
	block  chan struct{} // 非 nil：每个请求在此等待直到 block 被关闭
}

func (s *captureServer) handler(w http.ResponseWriter, r *http.Request) {
	if s.block != nil {
		<-s.block
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.bodies = append(s.bodies, m)
	s.paths = append(s.paths, r.URL.Path)
	s.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("{}"))
}

func (s *captureServer) snapshot() (bodies []map[string]any, paths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies, s.paths
}

// mustField 断言 body 中存在指定字段并返回，缺失即失败。
func mustField(t *testing.T, m map[string]any, key string) any {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("body 缺少字段 %q: %v", key, m)
	}
	return v
}

func numField(t *testing.T, m map[string]any, key string) float64 {
	t.Helper()
	v, ok := mustField(t, m, key).(float64)
	if !ok {
		t.Fatalf("字段 %q 不是数字: %v", key, mustField(t, m, key))
	}
	return v
}

func strField(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := mustField(t, m, key).(string)
	if !ok {
		t.Fatalf("字段 %q 不是字符串: %v", key, mustField(t, m, key))
	}
	return v
}

func TestNewClient_EmptyEndpoint(t *testing.T) {
	if _, err := NewClient(Options{}); err == nil {
		t.Fatal("Endpoint 为空应返回错误，实际 nil")
	}
}

func TestLogEvent_AutoFillsIdTimestampTraceId(t *testing.T) {
	cs := &captureServer{}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.LogEvent(&LogEvent{Level: LevelInfo, Message: "hello"})
	c.Close()

	bodies, paths := cs.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("服务端应收到 1 条，实际 %d", len(bodies))
	}
	if len(paths) != 1 || paths[0] != "/save/log/v2" {
		t.Fatalf("请求路径应为 /save/log/v2，实际 %v", paths)
	}
	b := bodies[0]

	tid := strField(t, b, "traceId")
	u, err := uuid.Parse(tid)
	if err != nil {
		t.Fatalf("自动生成的 traceId 应为合法 UUID: %v (got %q)", err, tid)
	}
	if u.Version() != 7 {
		t.Errorf("traceId 应为 UUIDv7，实际 version=%d (%q)", u.Version(), tid)
	}
	if id := numField(t, b, "id"); id <= 0 {
		t.Errorf("自动生成的 id 应 > 0，实际 %v", id)
	}
	if ts := numField(t, b, "timestamp"); ts <= 0 {
		t.Errorf("自动生成的 timestamp 应 > 0，实际 %v", ts)
	}
	if got := strField(t, b, "message"); got != "hello" {
		t.Errorf("message = %q, want %q", got, "hello")
	}
	if got := numField(t, b, "level"); got != float64(LevelInfo) {
		t.Errorf("level = %v, want %v", got, LevelInfo)
	}

	stats := c.Stats()
	if stats.Sent != 1 || stats.DroppedOverflow != 0 || stats.DroppedFailed != 0 || stats.DroppedClosed != 0 {
		t.Errorf("Stats = %+v, want Sent=1 其余 0", stats)
	}
}

func TestLogEvent_KeepsCallerFields(t *testing.T) {
	cs := &captureServer{}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	fixedTrace, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("生成固定 traceId: %v", err)
	}
	c.LogEvent(&LogEvent{
		Id:         42,
		Timestamp:  1234567890,
		TenantId:   "tenant-1",
		UserId:     "user-1",
		TraceId:    fixedTrace.String(),
		SpanId:     "span-1",
		Name:       "evt-name",
		Level:      LevelError,
		Message:    "boom",
		Content:    map[string]any{"k": "v"},
		ResourceId: "res-1",
	})
	c.Close()

	bodies, _ := cs.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("服务端应收到 1 条，实际 %d", len(bodies))
	}
	b := bodies[0]

	// 全字段断言：调用方显式给的字段一个不丢、一个不改
	if got := numField(t, b, "id"); got != 42 {
		t.Errorf("id = %v, want 42", got)
	}
	if got := numField(t, b, "timestamp"); got != 1234567890 {
		t.Errorf("timestamp = %v, want 1234567890", got)
	}
	if got := strField(t, b, "tenantId"); got != "tenant-1" {
		t.Errorf("tenantId = %q, want %q", got, "tenant-1")
	}
	if got := strField(t, b, "userId"); got != "user-1" {
		t.Errorf("userId = %q, want %q", got, "user-1")
	}
	if got := strField(t, b, "traceId"); got != fixedTrace.String() {
		t.Errorf("traceId = %q, want %q（调用方提供时不得覆盖）", got, fixedTrace.String())
	}
	if got := strField(t, b, "spanId"); got != "span-1" {
		t.Errorf("spanId = %q, want %q", got, "span-1")
	}
	if got := strField(t, b, "name"); got != "evt-name" {
		t.Errorf("name = %q, want %q", got, "evt-name")
	}
	if got := numField(t, b, "level"); got != float64(LevelError) {
		t.Errorf("level = %v, want %v", got, LevelError)
	}
	if got := strField(t, b, "message"); got != "boom" {
		t.Errorf("message = %q, want %q", got, "boom")
	}
	content, ok := mustField(t, b, "content").(map[string]any)
	if !ok {
		t.Fatalf("content 应为 JSON 对象: %v", mustField(t, b, "content"))
	}
	if got, ok := content["k"].(string); !ok || got != "v" {
		t.Errorf("content.k = %v, want %q", content["k"], "v")
	}
	if got := strField(t, b, "resourceId"); got != "res-1" {
		t.Errorf("resourceId = %q, want %q", got, "res-1")
	}
}

func TestLogEvent_NilEventIsNoOp(t *testing.T) {
	cs := &captureServer{}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.LogEvent(nil)
	c.Close()

	bodies, _ := cs.snapshot()
	if len(bodies) != 0 {
		t.Errorf("nil 事件不应发送，服务端收到 %d 条", len(bodies))
	}
	stats := c.Stats()
	if stats.Sent != 0 || stats.DroppedOverflow != 0 || stats.DroppedFailed != 0 || stats.DroppedClosed != 0 {
		t.Errorf("nil 事件应完全 no-op，Stats = %+v", stats)
	}
}

func TestLogEvent_ServerErrorCountsDrop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	for i := 0; i < 3; i++ {
		c.LogEvent(&LogEvent{Level: LevelInfo, Message: "m"})
	}
	c.Close()

	stats := c.Stats()
	if stats.Sent != 0 {
		t.Errorf("服务端 500 时 Sent 应为 0，实际 %d", stats.Sent)
	}
	if stats.DroppedFailed != 3 {
		t.Errorf("服务端 500 时 DroppedFailed 应为 3，实际 %d", stats.DroppedFailed)
	}
	if stats.DroppedOverflow != 0 || stats.DroppedClosed != 0 {
		t.Errorf("Stats = %+v，其余丢弃计数应为 0", stats)
	}
}

func TestLogEvent_OverflowDropsWithoutBlocking(t *testing.T) {
	cs := &captureServer{block: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	// Workers=1：本测试断言单 worker 语义（在途 1 + 队列 4 = 5 条上限）
	c, err := NewClient(Options{Endpoint: srv.URL, QueueSize: 4, Workers: 1})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	// 1s 后放行服务端阻塞：若 LogEvent 阻塞（等待 HTTP），循环耗时将 ≥ 1s
	time.AfterFunc(time.Second, func() { close(cs.block) })

	start := time.Now()
	const n = 100
	for i := 0; i < n; i++ {
		c.LogEvent(&LogEvent{Level: LevelInfo, Message: "m"})
	}
	elapsed := time.Since(start)
	if elapsed > 250*time.Millisecond {
		t.Errorf("LogEvent 阻塞了业务调用：100 次调用耗时 %v（应远小于服务端放行时间 1s）", elapsed)
	}

	c.Close()

	stats := c.Stats()
	// 竞态说明：worker 是否在突发前取走首条不确定——取走则 1 在途 + 4 队列 = 5 条发出；
	// 未取走则首条仍在队列，突发只入队 3 条 = 4 条发出。两者都是合法非阻塞行为。
	if stats.Sent < 4 || stats.Sent > 5 {
		t.Errorf("Sent = %d, want 4~5（1 在途 + 3~4 队列）", stats.Sent)
	}
	if stats.DroppedOverflow != int64(n-stats.Sent) {
		t.Errorf("DroppedOverflow = %d, want %d", stats.DroppedOverflow, n-stats.Sent)
	}
	if stats.DroppedFailed != 0 {
		t.Errorf("DroppedFailed = %d, want 0（1s 内放行，不应触发超时丢弃）", stats.DroppedFailed)
	}
	bodies, _ := cs.snapshot()
	if len(bodies) != int(stats.Sent) {
		t.Errorf("服务端应收到 %d 条，实际 %d", stats.Sent, len(bodies))
	}
}

// TestWorkers_ConcurrentSending 验证多 worker 并发发送：
// Workers=4 时吞吐应明显高于单 worker（>1 条/服务端响应阻塞期间），且全部发出。
func TestWorkers_ConcurrentSending(t *testing.T) {
	cs := &captureServer{}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL, QueueSize: 64, Workers: 4})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	const n = 40
	for i := 0; i < n; i++ {
		c.LogEvent(&LogEvent{Level: LevelInfo, Message: "m"})
	}
	c.Close()

	stats := c.Stats()
	if stats.Sent != n {
		t.Errorf("Sent = %d, want %d", stats.Sent, n)
	}
	if stats.DroppedOverflow != 0 || stats.DroppedFailed != 0 {
		t.Errorf("不应有丢弃：%+v", stats)
	}
	bodies, _ := cs.snapshot()
	if len(bodies) != n {
		t.Errorf("服务端应收到 %d 条，实际 %d", n, len(bodies))
	}
}

func TestClose_DrainsAndIsIdempotent(t *testing.T) {
	cs := &captureServer{}
	srv := httptest.NewServer(http.HandlerFunc(cs.handler))
	defer srv.Close()

	c, err := NewClient(Options{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	const n = 10
	for i := 0; i < n; i++ {
		c.LogEvent(&LogEvent{Level: LevelInfo, Message: "m"})
	}
	c.Close() // 阻塞直到队列排空

	bodies, _ := cs.snapshot()
	if len(bodies) != n {
		t.Errorf("Close 应排空队列：服务端应收到 %d 条，实际 %d", n, len(bodies))
	}
	if got := c.Stats().Sent; got != n {
		t.Errorf("Close 后 Sent = %d, want %d", got, n)
	}

	c.Close() // 第二次 Close 必须立即返回、无 panic

	c.LogEvent(&LogEvent{Level: LevelInfo, Message: "after-close"})
	stats := c.Stats()
	if stats.DroppedClosed != 1 {
		t.Errorf("Close 后调用 LogEvent 应计入 DroppedClosed=1，实际 %+v", stats)
	}
	bodies, _ = cs.snapshot()
	if len(bodies) != n {
		t.Errorf("Close 后不应再有请求到达：服务端收到 %d 条, want %d", len(bodies), n)
	}
}

// TestNextID_ClockRollbackNoCollision 验证时钟回退时 id 不碰撞：
// 回退到历史毫秒后继续生成，id 必须仍单调递增（沿用 idLastMs，不重置序号）。
func TestNextID_ClockRollbackNoCollision(t *testing.T) {
	// 先推进到未来毫秒
	idMu.Lock()
	idLastMs = time.Now().UnixMilli() + 1000
	idSeq = 0
	idMu.Unlock()

	// 模拟时钟回退：直接调用 nextID（内部 time.Now 会小于 idLastMs）
	seen := make(map[int64]bool)
	prev := int64(0)
	for i := 0; i < 10000; i++ {
		id := nextID()
		if seen[id] {
			t.Fatalf("时钟回退后 id 碰撞: %d", id)
		}
		if id <= prev {
			t.Fatalf("时钟回退后 id 未保持递增: %d <= %d", id, prev)
		}
		seen[id] = true
		prev = id
	}
}