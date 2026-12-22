// bench 直接调 SQL 计时：接口 A（全 span 聚合）vs 接口 B（summary），
// 多窗口（默认 10/20/30 天）、多次取中位数，并输出磁盘占用与 Top-10 差异。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"tracebench/internal/db"
	"tracebench/internal/store"
)

type row struct {
	WindowDays int     `json:"window_days"`
	StartMs    int64   `json:"start_ms"`
	EndMs      int64   `json:"end_ms"`
	ACoarseMs  float64 `json:"a_coarse_ms"`
	BCoarseMs  float64 `json:"b_coarse_ms"`
	DetailMs   float64 `json:"detail_ms"`
	ATotalMs   float64 `json:"a_total_ms"`
	BTotalMs   float64 `json:"b_total_ms"`
	Top10Same  bool    `json:"top10_same"`
	Note       string  `json:"note,omitempty"`
}

func main() {
	var (
		variant  = flag.String("variant", "r", "span schema：r / c")
		windows  = flag.String("windows", "10,20,30", "窗口天数列表")
		limit    = flag.Int("limit", 10, "Top-N")
		reps     = flag.Int("reps", 3, "每项重复次数（取中位数）")
		warmup   = flag.Int("warmup", 1, "预热次数")
		e2eIndex = flag.Bool("e2e-index", false, "summary 是否有 e2e_ns 索引（走列排序）")
		base     = flag.Int64("end", 0, "窗口右端毫秒（0 = 取 rb_trace 的 max(timestamp)）")
		quick    = flag.Bool("quick", false, "大档位用：不做 warmup、只跑 1 次")
		workMem  = flag.String("work-mem", "", "本次会话的 work_mem（如 1GB），空=服务端默认")
		out      = flag.String("out", "", "结果 JSON 路径")
	)
	flag.Parse()

	ctx := context.Background()
	pool, err := db.Open(ctx, *variant)
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()

	// 查询上限 30 分钟（模型实验不套线上 3s）。
	if _, err := pool.Exec(ctx, "SET statement_timeout = '30min'"); err != nil {
		fail("set timeout: %v", err)
	}
	if *workMem != "" {
		if _, err := pool.Exec(ctx, "SET work_mem = '"+*workMem+"'"); err != nil {
			fail("set work_mem: %v", err)
		}
	}
	endMs := *base
	if endMs == 0 {
		if err := pool.QueryRow(ctx, "SELECT max(timestamp) FROM rb_trace").Scan(&endMs); err != nil {
			fail("auto end: %v", err)
		}
	}
	if *quick {
		*reps, *warmup = 1, 0
	}

	var rowsOut []row
	for _, w := range parseInts(*windows) {
		startMs := endMs - int64(w)*86_400_000
		r := row{WindowDays: w, StartMs: startMs, EndMs: endMs}

		aSums, aMs, aErr := timeIt(*reps, *warmup, func() ([]store.TraceSum, error) {
			return store.SlowestA(ctx, pool, startMs, endMs, *limit)
		})
		r.ACoarseMs = aMs
		if aErr != nil {
			r.ACoarseMs = -1
			r.Note = "A failed/timeout(30m): " + aErr.Error()
		}

		bSums, bMs, bErr := timeIt(*reps, *warmup, func() ([]store.TraceSum, error) {
			return store.SlowestB(ctx, pool, startMs, endMs, *limit, *e2eIndex)
		})
		r.BCoarseMs = bMs
		if bErr != nil {
			r.BCoarseMs = -1
			r.Note = "B failed: " + bErr.Error()
		}

		ids := make([]string, 0, len(bSums))
		for _, s := range bSums {
			ids = append(ids, s.TraceID)
		}
		_, dMs, _ := timeIt(*reps, *warmup, func() ([]store.SpanRow, error) {
			return store.SpansByTraceIDs(ctx, pool, ids)
		})
		r.DetailMs = dMs
		if aErr == nil {
			r.ATotalMs = aMs + dMs
		}
		if bErr == nil {
			r.BTotalMs = bMs + dMs
		}
		r.Top10Same = sameTop(aSums, bSums)
		if !r.Top10Same {
			r.Note = "top10 differs (window on span timestamp vs root_ts_ms)"
		}
		rowsOut = append(rowsOut, r)
		fmt.Printf("window=%2dd A_coarse=%9.1fms B_coarse=%9.1fms detail=%6.2fms A_total=%9.1fms B_total=%6.1fms top10_same=%v %s\n",
			w, aMs, bMs, dMs, r.ATotalMs, r.BTotalMs, r.Top10Same, r.Note)
	}

	sizes := map[string]int64{}
	for _, t := range []struct{ schema, table string }{
		{*variant, "rb_trace"}, {"s", "rb_trace_summary"},
	} {
		n, err := store.TableSize(ctx, pool, t.schema, t.table)
		if err != nil {
			fmt.Printf("size %s.%s: %v\n", t.schema, t.table, err)
			continue
		}
		sizes[t.schema+"."+t.table] = n
		fmt.Printf("size %s.%s = %.1f MB\n", t.schema, t.table, float64(n)/1024/1024)
	}

	if *out != "" {
		b, _ := json.MarshalIndent(map[string]any{
			"variant":  *variant,
			"limit":    *limit,
			"rows":     rowsOut,
			"sizes":    sizes,
			"work_mem": *workMem,
			"end_ms":   endMs,
			"ts":       time.Now().Format(time.RFC3339),
		}, "", "  ")
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
	}
}

// timeIt 跑 warmup + reps 次，返回最后一次结果与中位耗时（毫秒）。
// timeIt 跑 warmup + reps 次，返回最后一次结果与中位耗时（毫秒）。
// 出错（含 30 分钟 statement_timeout）时返回 0 耗时和错误，由调用方记录后继续。
func timeIt[T any](reps, warmup int, fn func() (T, error)) (T, float64, error) {
	var last T
	start := time.Now()
	for i := 0; i < warmup; i++ {
		if _, err := fn(); err != nil {
			return last, float64(time.Since(start).Microseconds()) / 1000, err
		}
	}
	durs := make([]float64, 0, reps)
	for i := 0; i < reps; i++ {
		t0 := time.Now()
		v, err := fn()
		if err != nil {
			return last, float64(time.Since(t0).Microseconds()) / 1000, err
		}
		durs = append(durs, float64(time.Since(t0).Microseconds())/1000)
		last = v
	}
	sort.Float64s(durs)
	return last, durs[len(durs)/2], nil
}

func sameTop(a, b []store.TraceSum) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].TraceID != b[i].TraceID || a[i].E2E != b[i].E2E {
			return false
		}
	}
	return true
}

func parseInts(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			fail("bad window %q", p)
		}
		out = append(out, v)
	}
	return out
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
