// explain 采集慢链查询的 EXPLAIN (ANALYZE, BUFFERS) 计划形状与客户端耗时，
// 用于验证 trace-summary-bench/README.md §7.7 的索引扫描假设（E1/E2/E3）。
//
// 被测 SQL 与生产粗排完全同形（列排序、不做表达式换算）：
//
//	SELECT trace_id FROM s.rb_trace_summary
//	WHERE root_ts_ms BETWEEN $1 AND $2
//	ORDER BY e2e_ns DESC, start_ns ASC
//	LIMIT $3
//
// 用法：
//
//	./bin/explain -label A -windows 720h,240h,24h -limits 10
//	./bin/explain -label A-limit -windows 24h -limits 1,10,100,1000
//	./bin/explain -label B -windows 720h,24h,1h,1m -limits 10
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"tracebench/internal/db"
)

const querySQL = `SELECT trace_id FROM s.rb_trace_summary
WHERE root_ts_ms BETWEEN $1 AND $2
ORDER BY e2e_ns DESC, start_ns ASC
LIMIT $3`

// Row 是单个（窗口, limit）组合的采集结果。
type Row struct {
	Label            string   `json:"label"`
	Window           string   `json:"window"`
	StartMs          int64    `json:"start_ms"`
	EndMs            int64    `json:"end_ms"`
	Limit            int      `json:"limit"`
	MedianMs         float64  `json:"median_ms"`
	MinMs            float64  `json:"min_ms"`
	MaxMs            float64  `json:"max_ms"`
	ExplainRuntimeMs float64  `json:"explain_total_runtime_ms"`
	Plan             []string `json:"plan"`
	HasSort          bool     `json:"has_sort"`
	IndexesUsed      []string `json:"indexes_used"`
	RowsInWindow     int64    `json:"rows_in_window"`
	ReturnedRows     int64    `json:"returned_rows"`
	ExplainSkipped   bool     `json:"explain_skipped,omitempty"`
}

var runtimeRe = regexp.MustCompile(`Total runtime:\s*([0-9.]+)\s*ms`)

func main() {
	var (
		label   = flag.String("label", "A", "本轮命名的索引变体（只用于结果标注）")
		windows = flag.String("windows", "720h,240h,24h", "窗口时长列表（time.Duration 语法，逗号分隔）")
		limits  = flag.String("limits", "10", "LIMIT 列表，逗号分隔")
		reps    = flag.Int("reps", 3, "每项计时重复次数（取中位数）")
		warmup  = flag.Int("warmup", 1, "预热次数")
		base    = flag.Int64("end", 0, "窗口右端毫秒（0 = 取 max(root_ts_ms)）")
		out     = flag.String("out", "", "结果 JSON 路径（空 = 只打印）")
		noExp   = flag.Bool("no-explain", false, "跳过 EXPLAIN（只测耗时）")
		timeout = flag.Duration("statement-timeout", 10*time.Minute, "statement_timeout")
	)
	flag.Parse()

	ctx := context.Background()
	pool, err := db.Open(ctx, "")
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, fmt.Sprintf("SET statement_timeout = '%dms'", timeout.Milliseconds())); err != nil {
		fail("set statement_timeout: %v", err)
	}
	if _, err := pool.Exec(ctx, "ANALYZE s.rb_trace_summary"); err != nil {
		fmt.Fprintf(os.Stderr, "warn: analyze: %v\n", err)
	}

	endMs := *base
	if endMs == 0 {
		if err := pool.QueryRow(ctx, "SELECT max(root_ts_ms) FROM s.rb_trace_summary").Scan(&endMs); err != nil {
			fail("max(root_ts_ms): %v", err)
		}
		endMs++
	}

	winList, err := parseDurations(*windows)
	if err != nil {
		fail("windows: %v", err)
	}
	limitList, err := parseInts(*limits)
	if err != nil {
		fail("limits: %v", err)
	}

	var results []Row
	for _, w := range winList {
		startMs := endMs - w.Milliseconds()

		var rowsInWindow int64
		if err := pool.QueryRow(ctx,
			"SELECT count(*) FROM s.rb_trace_summary WHERE root_ts_ms BETWEEN $1 AND $2",
			startMs, endMs).Scan(&rowsInWindow); err != nil {
			fail("count window %s: %v", w, err)
		}

		for _, limit := range limitList {
			r := Row{
				Label:        *label,
				Window:       w.String(),
				StartMs:      startMs,
				EndMs:        endMs,
				Limit:        limit,
				RowsInWindow: rowsInWindow,
			}

			if !*noExp {
				plan, runtimeMs, err := explain(ctx, pool, startMs, endMs, limit)
				if err != nil {
					fmt.Fprintf(os.Stderr, "explain %s limit=%d: %v\n", r.Window, limit, err)
					r.ExplainSkipped = true
				} else {
					r.Plan = plan
					r.ExplainRuntimeMs = runtimeMs
					r.HasSort = planHasSort(plan)
					r.IndexesUsed = planIndexes(plan)
				}
			}

			times, returned, err := measure(ctx, pool, startMs, endMs, limit, *warmup, *reps)
			if err != nil {
				fmt.Fprintf(os.Stderr, "measure %s limit=%d: %v\n", r.Window, limit, err)
				continue
			}
			r.MedianMs, r.MinMs, r.MaxMs = medianMinMax(times)
			r.ReturnedRows = returned
			results = append(results, r)
			fmt.Printf("[%s] window=%-6s limit=%-5d median=%9.3fms  sort=%v  idx=%v  rows_in_window=%d\n",
				r.Label, r.Window, r.Limit, r.MedianMs, r.HasSort, r.IndexesUsed, r.RowsInWindow)
		}
	}

	printSummary(results)

	if *out != "" {
		buf, err := json.MarshalIndent(struct {
			GeneratedAt time.Time `json:"generated_at"`
			Label       string    `json:"label"`
			SQL         string    `json:"sql"`
			Results     []Row     `json:"results"`
		}{time.Now(), *label, querySQL, results}, "", "  ")
		if err != nil {
			fail("marshal: %v", err)
		}
		if err := os.WriteFile(*out, append(buf, '\n'), 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
		fmt.Printf("\nwrote %s\n", *out)
	}
}

// explain 返回计划文本与 Total runtime（毫秒）。
func explain(ctx context.Context, pool *pgxpool.Pool, startMs, endMs int64, limit int) ([]string, float64, error) {
	rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE ON, BUFFERS ON) "+querySQL, startMs, endMs, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var plan []string
	var runtimeMs float64
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, 0, err
		}
		plan = append(plan, line)
		if m := runtimeRe.FindStringSubmatch(line); m != nil {
			runtimeMs, _ = strconv.ParseFloat(m[1], 64)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return plan, runtimeMs, nil
}

// measure 跑 warmup+reps 次，返回耗时（毫秒）与最后一次返回行数。
func measure(ctx context.Context, pool *pgxpool.Pool, startMs, endMs int64, limit, warmup, reps int) ([]float64, int64, error) {
	run := func() (int64, time.Duration, error) {
		start := time.Now()
		rows, err := pool.Query(ctx, querySQL, startMs, endMs, limit)
		if err != nil {
			return 0, 0, err
		}
		defer rows.Close()
		var n int64
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return 0, 0, err
			}
			n++
		}
		if err := rows.Err(); err != nil {
			return 0, 0, err
		}
		return n, time.Since(start), nil
	}

	for i := 0; i < warmup; i++ {
		if _, _, err := run(); err != nil {
			return nil, 0, err
		}
	}

	times := make([]float64, 0, reps)
	var returned int64
	for i := 0; i < reps; i++ {
		n, d, err := run()
		if err != nil {
			return nil, 0, err
		}
		returned = n
		times = append(times, float64(d.Microseconds())/1000)
	}
	return times, returned, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func parseDurations(s string) ([]time.Duration, error) {
	parts := strings.Split(s, ",")
	out := make([]time.Duration, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		d, err := time.ParseDuration(p)
		if err != nil {
			return nil, fmt.Errorf("parse %q: %w", p, err)
		}
		if d <= 0 {
			return nil, fmt.Errorf("duration must be > 0: %q", p)
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty windows")
	}
	return out, nil
}

func parseInts(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil {
			return nil, fmt.Errorf("parse %q: %w", p, err)
		}
		if n <= 0 {
			return nil, fmt.Errorf("limit must be > 0: %q", p)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty limits")
	}
	return out, nil
}

func medianMinMax(v []float64) (median, min, max float64) {
	if len(v) == 0 {
		return 0, 0, 0
	}
	cp := append([]float64(nil), v...)
	sort.Float64s(cp)
	min, max = cp[0], cp[len(cp)-1]
	return cp[len(cp)/2], min, max
}

func planHasSort(plan []string) bool {
	for _, line := range plan {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "Sort ") || strings.HasPrefix(t, "Sort Key:") {
			return true
		}
	}
	return false
}

func planIndexes(plan []string) []string {
	seen := map[string]bool{}
	for _, line := range plan {
		if i := strings.Index(line, " using "); i >= 0 {
			rest := line[i+len(" using "):]
			name := strings.Fields(rest)[0]
			if name != "" && !seen[name] {
				seen[name] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func printSummary(results []Row) {
	fmt.Println()
	fmt.Printf("%-8s %-7s %-6s %12s %12s %10s %10s %6s\n",
		"label", "window", "limit", "median_ms", "explain_ms", "rows_win", "returned", "sort")
	for _, r := range results {
		fmt.Printf("%-8s %-7s %-6d %12.3f %12.3f %10d %10d %6v\n",
			r.Label, r.Window, r.Limit, r.MedianMs, r.ExplainRuntimeMs, r.RowsInWindow, r.ReturnedRows, r.HasSort)
	}
}
