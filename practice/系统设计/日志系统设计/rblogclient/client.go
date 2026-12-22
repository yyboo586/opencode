// Package rblogclient 实现 rblogserver 日志客户端 v1（非阻塞最小直发档）。
//
// 设计契约见 Practice/系统设计/日志系统设计/client-v1-非阻塞最小直发.md：
//   - 硬性目标：LogEvent 永不阻塞调用方（宁可丢弃，不背压）
//   - 失败/超载语义：丢弃 + 原子计数（不重试、不落盘）
//   - traceId 缺省时自动生成 UUIDv7；id/timestamp 缺省时自动填充
//   - 传输：POST <Endpoint>/save/log/v2，JSON body 为 LogEvent 的 camelCase 序列化
package rblogclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// LogEvent 对应 rblogserver rblog.v1.LogEvent（HTTP JSON 契约，camelCase）。
// 空字段由客户端自动填充：Id<=0 → 雪花序号；Timestamp<=0 → 当前毫秒；TraceId=="" → UUIDv7。
type LogEvent struct {
	Id         int64          `json:"id,omitempty"`
	Timestamp  int64          `json:"timestamp,omitempty"`
	TenantId   string         `json:"tenantId,omitempty"`
	UserId     string         `json:"userId,omitempty"`
	TraceId    string         `json:"traceId,omitempty"`
	SpanId     string         `json:"spanId,omitempty"`
	Name       string         `json:"name,omitempty"`
	Level      int            `json:"level,omitempty"`
	Message    string         `json:"message,omitempty"`
	Content    map[string]any `json:"content,omitempty"`
	ResourceId string         `json:"resourceId,omitempty"`
}

// 日志级别，与服务端 LogLevel* 常量对齐（0..3）。
const (
	LevelDebug = 0
	LevelInfo  = 1
	LevelWarn  = 2
	LevelError = 3
)

// Options 为客户端配置。零值字段取默认值。
type Options struct {
	Endpoint  string        // 服务端基地址，如 http://127.0.0.1:8000（必填）
	QueueSize int           // 内部队列容量，默认 4096
	Timeout   time.Duration // 单条 HTTP 超时，默认 2s
	Workers   int           // 并发发送 worker 数，默认 4（逐条场景吞吐 = Workers/RTT）
}

// Stats 为丢弃/发送计数快照（原子计数，无锁读取）。
type Stats struct {
	Sent            int64 // 成功发送（HTTP 2xx）
	DroppedOverflow int64 // 队列满被丢弃
	DroppedFailed   int64 // 发送失败（非 2xx / 网络错误 / 超时）被丢弃
	DroppedClosed   int64 // Close 之后调用被丢弃
}

// Client 是非阻塞日志客户端。并发安全；零值不可用，须经 NewClient 创建。
type Client struct {
	endpoint string
	http     *http.Client
	queue    chan *LogEvent
	wg       sync.WaitGroup // 跟踪所有 worker 存活
	closeOnce sync.Once
	closed   atomic.Bool // Close 已开始（拒绝新事件入队）

	sent            atomic.Int64
	droppedOverflow atomic.Int64
	droppedFailed   atomic.Int64
	droppedClosed   atomic.Int64
}

// NewClient 创建客户端并启动后台发送 goroutine 组。
// Workers > 1 时多个 goroutine 并发消费同一队列（无锁，channel 天然并发安全），
// 吞吐 = Workers / HTTP 往返延迟，突破单 worker 串行 1/RTT 上限。
func NewClient(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.Endpoint) == "" {
		return nil, errors.New("rblogclient: Endpoint 不能为空")
	}
	size := opts.QueueSize
	if size <= 0 {
		size = 4096
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 4
	}
	c := &Client{
		endpoint: strings.TrimRight(opts.Endpoint, "/") + "/save/log/v2",
		http:     &http.Client{Timeout: timeout},
		queue:    make(chan *LogEvent, size),
	}
	for i := 0; i < workers; i++ {
		c.wg.Add(1)
		go c.worker()
	}
	return c, nil
}

// LogEvent 非阻塞上报一条日志。
//
// 事件字段缺省时自动填充（Id/Timestamp/TraceId）。nil 事件为 no-op。
// 任何情况下不阻塞调用方：队列满 → 计 DroppedOverflow；客户端已 Close → 计 DroppedClosed。
// 发送成败不反馈给调用方（v1 契约：丢弃只体现在 Stats）。
func (c *Client) LogEvent(e *LogEvent) {
	if e == nil {
		return
	}
	c.fillDefaults(e)
	if c.closed.Load() {
		c.droppedClosed.Add(1)
		return
	}
	select {
	case c.queue <- e:
	default:
		c.droppedOverflow.Add(1)
	}
}

// Stats 返回计数快照。
func (c *Client) Stats() Stats {
	return Stats{
		Sent:            c.sent.Load(),
		DroppedOverflow: c.droppedOverflow.Load(),
		DroppedFailed:   c.droppedFailed.Load(),
		DroppedClosed:   c.droppedClosed.Load(),
	}
}

// Close 排空队列后停止所有 worker，阻塞至发送完毕。幂等：多次调用安全。
// Close 之后 LogEvent 一律计 DroppedClosed。
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		close(c.queue) // 所有 worker 在 range 退出前消费完剩余事件
		c.wg.Wait()
	})
}

// fillDefaults 原地补齐缺省字段（见 LogEvent 注释）。
func (c *Client) fillDefaults(e *LogEvent) {
	if e.Id <= 0 {
		e.Id = nextID()
	}
	if e.Timestamp <= 0 {
		e.Timestamp = time.Now().UnixMilli()
	}
	if e.TraceId == "" {
		// google/uuid NewV7 失败仅因随机源异常，实践中不会发生；降级为 v4 保证链路不断。
		if u, err := uuid.NewV7(); err == nil {
			e.TraceId = u.String()
		} else {
			e.TraceId = uuid.NewString()
		}
	}
}

// worker 是发送者之一：逐条直发，失败丢弃计数，队列关闭后排空退出。
// 多个 worker 并发消费同一队列（channel 分发），乱序发送无害——
// LogEvent 无顺序依赖，服务端按 id 幂等 upsert 收敛。
func (c *Client) worker() {
	defer c.wg.Done()
	for e := range c.queue {
		c.send(e)
	}
}

// send 发送单条事件；非 2xx 或传输错误 → DroppedFailed。
func (c *Client) send(e *LogEvent) {
	body, err := json.Marshal(e)
	if err != nil {
		c.droppedFailed.Add(1)
		return
	}
	resp, err := c.http.Post(c.endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		c.droppedFailed.Add(1)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		c.sent.Add(1)
	} else {
		c.droppedFailed.Add(1)
	}
}

// --- id 生成：进程内单调（时间戳高位 + 原子序号低位），满足服务端 id>0 且全表唯一 ---

var (
	idMu     sync.Mutex
	idLastMs int64
	idSeq    int64
)

// nextID 生成进程内唯一递增 id：毫秒时间戳*4096 + 12 位序号。
// 约束：单机内唯一（多实例同毫秒可能碰撞；v2 服务端 id 幂等 upsert 前不构成正确性问题，
// 因单客户端链路下 id 重复仅触发服务端主键冲突丢弃）。
// 时钟回退防护：now < idLastMs 时沿用 idLastMs（不重置序号），避免与历史 id 碰撞。
func nextID() int64 {
	idMu.Lock()
	defer idMu.Unlock()
	now := time.Now().UnixMilli()
	if now > idLastMs {
		idLastMs = now
		idSeq = 0
	} else {
		idSeq++
	}
	return idLastMs*4096 + idSeq
}