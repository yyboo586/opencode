// log-server-mvp：日志服务最小可用版本（版本化压测用）。
//
// 用法：
//
//	-log-server-mvp -mode single -addr :18008 -dsn "postgres://..." -redis 127.0.0.1:6379
//	-log-server-mvp -mode batch -consumers 4 ...
//
// 版本矩阵（同一份客户端 rblogclient 打所有版本）：
//
//	V1: -mode single            → 逐条 INSERT + 单 consumer（基线）
//	V2: -mode batch             → 批量 UpsertBatch + 单 consumer
//	V3: -mode batch -consumers N → 批量 + N consumer 并行
//
// 契约对齐 rblogserver：POST /save/log/v2，JSON camelCase，Stream 满 503，2xx 成功。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	var (
		addr       = flag.String("addr", ":18008", "HTTP 监听地址")
		dsn        = flag.String("dsn", "postgres://test_user:Test@1234@127.0.0.1:5432/test_db_pg", "DB DSN（pgx 或 mysql）")
		driver     = flag.String("driver", "pgx", "DB 驱动：pgx | mysql")
		redisAddr  = flag.String("redis", "127.0.0.1:6379", "Redis 地址")
		redisPass  = flag.String("redis-pass", "Test@1234", "Redis 密码")
		stream     = flag.String("stream", "rb:logevent:stream", "Redis Stream 名")
		group      = flag.String("group", "rb-log-server", "consumer group 名")
		mode       = flag.String("mode", "batch", "写入模式：single（逐条 INSERT）| batch（批量 UpsertBatch）")
		consumers  = flag.Int("consumers", 1, "consumer goroutine 数（>1 时 consumerName 自动 consumer-1..N）")
		readCount  = flag.Int64("read-count", 10, "单次 XReadGroup 读取条数")
		blockMs    = flag.Int64("block-ms", 5000, "XReadGroup 阻塞毫秒")
		maxLen     = flag.Int64("stream-max-len", 500000, "Stream 最大长度（满则 503）")
		truncate   = flag.Bool("truncate", false, "启动时清空 rb_log_event（压测基线用）")
	)
	flag.Parse()

	logger := log.New(os.Stdout, "", log.LstdFlags)

	// DB
	r, err := newRepo(*driver, *dsn, *mode)
	if err != nil {
		logger.Fatalf("init repo: %v", err)
	}
	defer r.close()
	if *truncate {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := r.truncate(ctx); err != nil {
			logger.Printf("truncate: %v", err)
		}
		cancel()
	}

	// Redis + consumers
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clients, err := startConsumers(ctx, *redisAddr, *redisPass, *stream, *group,
		*consumers, *readCount, time.Duration(*blockMs)*time.Millisecond, *maxLen, r, *mode, logger)
	if err != nil {
		logger.Fatalf("start consumers: %v", err)
	}
	defer func() {
		for _, c := range clients {
			c.close()
		}
	}()

	// 写入端（clients[0] 承担 XADD）
	writer := clients[0]

	// HTTP
	mux := http.NewServeMux()
	mux.HandleFunc("/save/log/v2", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		var e LogEvent
		if err := json.Unmarshal(body, &e); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if e.Id <= 0 || e.Timestamp <= 0 || strings.TrimSpace(e.Message) == "" {
			http.Error(w, "required field missing", http.StatusBadRequest)
			return
		}
		if err := writer.xadd(req.Context(), &e); err != nil {
			if err == errStreamFull {
				http.Error(w, "stream is full", http.StatusServiceUnavailable)
				return
			}
			logger.Printf("xadd: %v", err)
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{}"))
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{Addr: *addr, Handler: mux}
	go func() {
		logger.Printf("listening on %s (mode=%s consumers=%d)", *addr, *mode, *consumers)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatalf("http: %v", err)
		}
	}()

	// 优雅退出
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	logger.Printf("shutting down")
	cancel()
	shutdownCtx, sc := context.WithTimeout(context.Background(), 5*time.Second)
	defer sc()
	_ = srv.Shutdown(shutdownCtx)
}

var _ = fmt.Sprintf // 保持 fmt 依赖
