// bench 命令：阶梯压测工具（v1 基线档）。
//
// 用法：
//
//	go run ./cmd/bench -endpoint http://127.0.0.1:18008 -rate 115 -duration 60s -payload 512
//	go run ./cmd/bench -endpoint ... -rate 0 -clients 4 -workers 8 -duration 30s  # rate=0 开环全速
//
// -clients N：单进程内创建 N 个独立 client 实例（各含 -workers 个发送 worker），
// 每实例一个生产者 goroutine（-concurrency 控制每实例生产者数）。
// 所有实例共享进程内 id 计数器（rblogclient 包级 nextID）→ 跨实例零 id 碰撞，
// 对账干净（sent 与 DB 行数差 ≈ 0），无需多进程注入。
//
// 输出：结束摘要（目标/实发/成功/丢弃分类/实际速率）到 stdout；
// JSON 摘要追加到 -out 指定文件（供 run-bench.sh 收集）。
//
// 采样：每 -sample-interval（默认 1s）输出一行 CSV：时刻,累计目标,累计入队,累计发送,累计丢弃(溢出/失败)
// 到 -samples 文件（若指定），用于观察吞吐曲线与丢弃时点。
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	rblogclient "rblogclient"
)

type benchJSON struct {
	Level           string  `json:"level"`
	TargetEvents    int64   `json:"target_events"`
	Enqueued        int64   `json:"enqueued"`
	Sent            int64   `json:"sent"`
	DroppedOverflow int64   `json:"dropped_overflow"`
	DroppedFailed   int64   `json:"dropped_failed"`
	DroppedClosed   int64   `json:"dropped_closed"`
	DurationSec     float64 `json:"duration_sec"`
	RealRate        float64 `json:"real_rate_eps"`
	PayloadBytes    int     `json:"payload_bytes"`
	RatePerWorker   int     `json:"rate_per_worker"`
	Concurrency     int     `json:"concurrency"`
	Clients         int     `json:"clients"`
}

func main() {
	var (
		endpoint       = flag.String("endpoint", "http://127.0.0.1:18008", "rblogserver HTTP 基地址")
		rate           = flag.Int("rate", 115, "每 client 每 producer 目标速率（条/秒）；0=开环全速")
		concurrency    = flag.Int("concurrency", 1, "每 client 的生产者 goroutine 数（总生产者=clients*concurrency）")
		clients        = flag.Int("clients", 1, "独立 client 实例数（各含 -workers 发送 worker；共享进程内 id，跨实例零碰撞）")
		workers        = flag.Int("workers", 4, "每 client 发送 goroutine 数（吞吐 ≈ workers/RTT，0=客户端默认值）")
		duration       = flag.Duration("duration", 60*time.Second, "压测时长")
		payload        = flag.Int("payload", 512, "content JSON 大小（字节）")
		level          = flag.Int("level", 1, "日志级别 0..3")
		out            = flag.String("out", "", "JSON 摘要追加目标文件（空=只打印）")
		samples        = flag.String("samples", "", "CSV 采样文件（空=不采样）")
		sampleInterval = flag.Duration("sample-interval", time.Second, "采样间隔")
	)
	flag.Parse()

	totalProducers := *concurrency * *clients
	clientList := make([]*rblogclient.Client, 0, *clients)
	for i := 0; i < *clients; i++ {
		client, err := rblogclient.NewClient(rblogclient.Options{
			Endpoint:  *endpoint,
			QueueSize: 4096,
			Timeout:   2 * time.Second,
			Workers:   *workers,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "NewClient:", err)
			os.Exit(1)
		}
		clientList = append(clientList, client)
	}

	// stats 聚合（全部 client 实例）
	sumStats := func() rblogclient.Stats {
		var s rblogclient.Stats
		for _, c := range clientList {
			cs := c.Stats()
			s.Sent += cs.Sent
			s.DroppedOverflow += cs.DroppedOverflow
			s.DroppedFailed += cs.DroppedFailed
			s.DroppedClosed += cs.DroppedClosed
		}
		return s
	}

	var csvW *csv.Writer
	if *samples != "" {
		f, err := os.Create(*samples)
		if err != nil {
			fmt.Fprintln(os.Stderr, "open samples:", err)
			os.Exit(1)
		}
		defer f.Close()
		csvW = csv.NewWriter(f)
		csvW.Write([]string{"t_sec", "sent", "dropped_overflow", "dropped_failed"})
		defer csvW.Flush()
	}

	stop := make(chan struct{})
	if csvW != nil {
		go func() {
			start := time.Now()
			tick := time.NewTicker(*sampleInterval)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					s := sumStats()
					csvW.Write([]string{
						fmt.Sprintf("%.1f", time.Since(start).Seconds()),
						fmt.Sprint(s.Sent), fmt.Sprint(s.DroppedOverflow), fmt.Sprint(s.DroppedFailed),
					})
					csvW.Flush()
				}
			}
		}()
	}

	content := genContent(*payload)
	msg := "bench-message"
	var target atomic.Int64
	start := time.Now()
	doneCh := make(chan struct{}, totalProducers)
	var wg sync.WaitGroup
	for _, client := range clientList {
		for w := 0; w < *concurrency; w++ {
			wg.Add(1)
			go func(c *rblogclient.Client) {
				defer wg.Done()
				defer func() { doneCh <- struct{}{} }()
				if *rate <= 0 {
					for {
						select {
						case <-stop:
							return
						default:
						}
						c.LogEvent(&rblogclient.LogEvent{Level: *level, Message: msg, Content: content})
						target.Add(1)
					}
				}
				interval := time.Second / time.Duration(*rate)
				tick := time.NewTicker(interval)
				defer tick.Stop()
				for {
					select {
					case <-stop:
						return
					case <-tick.C:
						c.LogEvent(&rblogclient.LogEvent{Level: *level, Message: msg, Content: content})
						target.Add(1)
					}
				}
			}(client)
		}
	}

	<-time.After(*duration)
	close(stop)
	wg.Wait()
	for _, c := range clientList {
		c.Close()
	}

	elapsed := time.Since(start).Seconds()
	stats := sumStats()
	summary := benchJSON{
		Level:           fmt.Sprintf("rate=%d/clients=%d/conc=%d/payload=%d", *rate, *clients, *concurrency, *payload),
		TargetEvents:    target.Load(),
		Sent:            stats.Sent,
		DroppedOverflow: stats.DroppedOverflow,
		DroppedFailed:   stats.DroppedFailed,
		DroppedClosed:   stats.DroppedClosed,
		DurationSec:     elapsed,
		RealRate:        float64(stats.Sent) / elapsed,
		PayloadBytes:    *payload,
		RatePerWorker:   *rate,
		Concurrency:     totalProducers,
		Clients:         *clients,
	}
	// Enqueued = 目标注入条数（LogEvent 全部即时返回；入队与丢弃的差额由 Stats 区分）
	summary.Enqueued = target.Load() - stats.DroppedOverflow - stats.DroppedClosed

	outBytes, _ := json.MarshalIndent(summary, "", "  ")
	fmt.Println(string(outBytes))
	if *out != "" {
		f, err := os.OpenFile(*out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			f.Write(outBytes)
			f.WriteString("\n")
			f.Close()
		}
	}
}

// genContent 生成指定字节数的 content JSON（键 k0..kn，值定长字符串）。
func genContent(size int) map[string]any {
	if size <= 0 {
		return nil
	}
	m := make(map[string]any)
	val := make([]byte, 32)
	for i := range val {
		val[i] = 'x'
	}
	filled := 0
	for i := 0; filled < size; i++ {
		m[fmt.Sprintf("k%d", i)] = string(val)
		filled += 32 + 6 // 粗估：值 + 键 + 引号逗号
	}
	return m
}
