package main

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// consumer 消费循环：从 Stream 读批 → 解析 → repo 写入 → 整批 ACK。
// 单/多 consumer 由 main 决定实例数；每个实例独立 goroutine + 独立 consumerName。
type consumer struct {
	sc   *streamClient
	repo *repo
	mode string // "single" | "batch"
	log  *log.Logger
}

// run 阻塞消费直到 ctx 取消。
func (c *consumer) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		msgs, err := c.sc.readBatch(ctx)
		if err != nil {
			c.log.Printf("read batch: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if len(msgs) == 0 {
			continue
		}
		if err := c.process(ctx, msgs); err != nil {
			c.log.Printf("process failed, will retry: count=%d err=%v", len(msgs), err)
			time.Sleep(2 * time.Second)
			continue
		}
		for _, m := range msgs {
			if ackErr := c.sc.ackDel(ctx, m.ID); ackErr != nil {
				c.log.Printf("ackdel: %v msg=%s", ackErr, m.ID)
			}
		}
	}
}

// process 解析并写入。坏消息跳过（ACK 语义）；批内按 id 去重（MERGE 源内重复 id 会 23505）。
func (c *consumer) process(ctx context.Context, msgs []redis.XMessage) error {
	events := make([]*LogEvent, 0, len(msgs))
	seen := make(map[int64]struct{}, len(msgs))
	for _, m := range msgs {
		dataStr, ok := m.Values["data"].(string)
		if !ok || dataStr == "" {
			continue // ACK invalid
		}
		var e LogEvent
		if err := json.Unmarshal([]byte(dataStr), &e); err != nil {
			continue // ACK unparseable
		}
		if e.Id <= 0 {
			continue
		}
		if _, dup := seen[e.Id]; dup {
			continue // ACK duplicate-in-batch
		}
		seen[e.Id] = struct{}{}
		events = append(events, &e)
	}
	if len(events) == 0 {
		return nil
	}
	return c.repo.write(ctx, events)
}

// startConsumers 启动 N 个 consumer goroutine（N 个独立 consumerName 实例）。
func startConsumers(ctx context.Context, addr, password, stream, group string, n int, readCount int64, blockMs time.Duration, maxLen int64, r *repo, mode string, logger *log.Logger) ([]*streamClient, error) {
	clients := make([]*streamClient, 0, n)
	for i := 0; i < n; i++ {
		name := "consumer-1"
		if i > 0 {
			name = "consumer-" + itoa(i+1)
		}
		sc, err := newStreamClient(addr, password, stream, group, name, readCount, blockMs, maxLen)
		if err != nil {
			for _, prev := range clients {
				prev.close()
			}
			return nil, err
		}
		clients = append(clients, sc)
		c := &consumer{sc: sc, repo: r, mode: mode, log: logger}
		go c.run(ctx)
	}
	return clients, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

var _ = sync.Once{} // 保持 sync 依赖（未来扩展）
