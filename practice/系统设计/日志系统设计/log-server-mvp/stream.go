package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// streamClient 封装 Redis Stream：XADD（背压 503）+ XReadGroup + XACK/XDEL。
// 多 consumer 并行时每个实例独立 consumerName（consumer-1..N），组内自动负载均衡。
type streamClient struct {
	client        *redis.Client
	stream        string
	consumerGroup string
	consumerName  string
	readCount     int64
	blockMs       time.Duration
	streamMaxLen  int64
}

// xaddLua 原子执行 XLEN 检查 + XADD（避免 TOCTOU：检查时未满但 XADD 时已满）。
var xaddLua = redis.NewScript(`
	local len = redis.call("XLEN", KEYS[1])
	if tonumber(len) >= tonumber(ARGV[1]) then
		return redis.error_reply("STREAM_FULL")
	end
	local args = {KEYS[1], "*"}
	for i = 2, #ARGV do
		table.insert(args, ARGV[i])
	end
	return redis.call("XADD", unpack(args))
`)

// ackdelLua 原子执行 XACK + XDEL（消费即删，避免 XACK 后崩溃残留）。
var ackdelLua = redis.NewScript(`
	redis.call("XACK", KEYS[1], ARGV[1], ARGV[2])
	redis.call("XDEL", KEYS[1], ARGV[2])
	return 1
`)

// newStreamClient 创建 StreamClient 并确保 consumer group 存在。
func newStreamClient(addr, password, stream, group, consumerName string, readCount int64, blockMs time.Duration, maxLen int64) (*streamClient, error) {
	c := &streamClient{
		client: redis.NewClient(&redis.Options{
			Addr:                  addr,
			Password:              password,
			DialTimeout:           1 * time.Second,
			ReadTimeout:           2 * time.Second,
			WriteTimeout:          1 * time.Second,
			ContextTimeoutEnabled: true,
		}),
		stream:        stream,
		consumerGroup: group,
		consumerName:  consumerName,
		readCount:     readCount,
		blockMs:       blockMs,
		streamMaxLen:  maxLen,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := c.client.XGroupCreateMkStream(ctx, stream, group, "0").Result()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		c.client.Close()
		return nil, fmt.Errorf("ensure group: %w", err)
	}
	return c, nil
}

// xadd 写入一条日志；Stream 满返回 ErrStreamFull（HTTP 503）。
func (c *streamClient) xadd(ctx context.Context, e *LogEvent) error {
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	_, err = xaddLua.Run(ctx, c.client, []string{c.stream}, c.streamMaxLen, "data", string(data)).Result()
	if err != nil {
		if strings.Contains(err.Error(), "STREAM_FULL") {
			return errStreamFull
		}
		return err
	}
	return nil
}

// readBatch 读取一批新消息（阻塞等待）。
func (c *streamClient) readBatch(ctx context.Context) ([]redis.XMessage, error) {
	result, err := c.client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    c.consumerGroup,
		Consumer: c.consumerName,
		Streams:  []string{c.stream, ">"},
		Count:    c.readCount,
		Block:    c.blockMs,
	}).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, err
	}
	if len(result) > 0 {
		return result[0].Messages, nil
	}
	return nil, nil
}

// ackDel 原子确认并删除一条消息。
func (c *streamClient) ackDel(ctx context.Context, msgID string) error {
	_, err := ackdelLua.Run(ctx, c.client, []string{c.stream}, c.consumerGroup, msgID).Result()
	return err
}

// close 关闭 Redis 连接。
func (c *streamClient) close() { c.client.Close() }

// errStreamFull 表示 Stream 已达上限（HTTP 503 语义）。
var errStreamFull = errors.New("STREAM_FULL")
