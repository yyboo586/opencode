// serve 暴露两个接口，返回同一份 JSON，用于对比现状与 summary 方案：
//
//	GET /query/log/trace/slowest     现状：rb_trace 全 span GROUP BY
//	GET /query/log/trace/slowest-v2  summary：先选 Top-N 再取详情
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"

	"tracebench/internal/db"
	"tracebench/internal/store"

	"github.com/jackc/pgx/v5/pgxpool"
)

type spanJSON struct {
	SpanID    string `json:"span_id"`
	ParentID  string `json:"parent_span_id"`
	Name      string `json:"name"`
	StartNs   int64  `json:"start_ns"`
	EndNs     int64  `json:"end_ns"`
	CostNs    int64  `json:"cost_ns"`
	Status    int16  `json:"status"`
	ErrorCode string `json:"error_code"`
	Operation string `json:"operation"`
}

type traceJSON struct {
	TraceID   string     `json:"trace_id"`
	E2ENs     int64      `json:"e2e_ns"`
	StartNs   int64      `json:"start_ns"`
	EndNs     int64      `json:"end_ns"`
	SpanCount int        `json:"span_count"`
	Spans     []spanJSON `json:"spans"`
}

type resp struct {
	StartMs int64            `json:"start_ms"`
	EndMs   int64            `json:"end_ms"`
	Traces  []traceJSON      `json:"traces"`
	Timing  map[string]int64 `json:"timing_us"`
}

func main() {
	var (
		variant = flag.String("variant", "r", "span schema：r / c")
		addr    = flag.String("addr", ":18080", "监听地址")
		e2eIdx  = flag.Bool("e2e-index", false, "summary 是否有 e2e_ns 索引")
	)
	flag.Parse()

	ctx := context.Background()
	pool, err := db.Open(ctx, *variant)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "SET statement_timeout = '30min'"); err != nil {
		log.Fatalf("set timeout: %v", err)
	}

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	http.HandleFunc("/query/log/trace/slowest", handler(pool, false, *e2eIdx))
	http.HandleFunc("/query/log/trace/slowest-v2", handler(pool, true, *e2eIdx))
	log.Printf("variant=%s listen=%s", *variant, *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

// handler 两个接口共用：useSummary=false 走全 span 聚合，true 走 summary。
func handler(pool *pgxpool.Pool, useSummary, e2eIdx bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		startMs, endMs, limit, err := parseParams(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		began := time.Now()

		var coarse []store.TraceSum
		if useSummary {
			coarse, err = store.SlowestB(ctx, pool, startMs, endMs, limit, e2eIdx)
		} else {
			coarse, err = store.SlowestA(ctx, pool, startMs, endMs, limit)
		}
		if err != nil {
			http.Error(w, "coarse: "+err.Error(), http.StatusInternalServerError)
			return
		}
		coarseMs := time.Since(began)

		ids := make([]string, 0, len(coarse))
		for _, c := range coarse {
			ids = append(ids, c.TraceID)
		}
		d0 := time.Now()
		spans, err := store.SpansByTraceIDs(ctx, pool, ids)
		if err != nil {
			http.Error(w, "detail: "+err.Error(), http.StatusInternalServerError)
			return
		}
		detailMs := time.Since(d0)

		out := resp{
			StartMs: startMs,
			EndMs:   endMs,
			Traces:  assemble(coarse, spans),
			Timing: map[string]int64{
				"coarse": coarseMs.Microseconds(),
				"detail": detailMs.Microseconds(),
				"total":  time.Since(began).Microseconds(),
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}

// assemble 从全 span 重算摘要（与生产 assembleSlowestTraces 同语义）：
// 候选顺序来自粗排，摘要值一律以 span 为准。
func assemble(coarse []store.TraceSum, spans []store.SpanRow) []traceJSON {
	byTrace := make(map[string][]store.SpanRow, len(coarse))
	for _, s := range spans {
		byTrace[s.TraceID] = append(byTrace[s.TraceID], s)
	}
	out := make([]traceJSON, 0, len(coarse))
	for _, c := range coarse {
		ss := byTrace[c.TraceID]
		if len(ss) == 0 {
			continue
		}
		t := traceJSON{TraceID: c.TraceID, SpanCount: len(ss)}
		t.StartNs = ss[0].StartNs
		t.EndNs = ss[0].EndNs
		for _, s := range ss {
			if s.StartNs < t.StartNs {
				t.StartNs = s.StartNs
			}
			if s.EndNs > t.EndNs {
				t.EndNs = s.EndNs
			}
			t.Spans = append(t.Spans, spanJSON{
				SpanID: s.SpanID, ParentID: s.ParentID, Name: s.Name,
				StartNs: s.StartNs, EndNs: s.EndNs, CostNs: s.CostNs,
				Status: s.Status, ErrorCode: s.ErrorCode, Operation: s.Operation,
			})
		}
		sort.Slice(t.Spans, func(i, j int) bool {
			if t.Spans[i].StartNs != t.Spans[j].StartNs {
				return t.Spans[i].StartNs < t.Spans[j].StartNs
			}
			return t.Spans[i].SpanID < t.Spans[j].SpanID
		})
		t.E2ENs = t.EndNs - t.StartNs
		out = append(out, t)
	}
	return out
}

// parseParams 解析 windowDays/limit，允许 startMs/endMs 覆盖窗口。
func parseParams(r *http.Request) (int64, int64, int, error) {
	q := r.URL.Query()
	now := time.Now().UnixMilli()
	windowDays := 30
	if v := q.Get("windowDays"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 30 {
			return 0, 0, 0, fmt.Errorf("windowDays 必须是 1..30")
		}
		windowDays = n
	}
	limit := 10
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10 {
			return 0, 0, 0, fmt.Errorf("limit 必须是 1..10")
		}
		limit = n
	}
	startMs := now - int64(windowDays)*86_400_000
	endMs := now
	if v := q.Get("startMs"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("startMs 非法")
		}
		startMs = n
	}
	if v := q.Get("endMs"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("endMs 非法")
		}
		endMs = n
	}
	return startMs, endMs, limit, nil
}
