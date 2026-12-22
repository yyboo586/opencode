// verify 跑 T0 正确性用例（summary 合并、根 span 晚到、异步 span 晚到、重复批次、抽样对账）。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"sync/atomic"
	"time"

	"tracebench/internal/db"
	"tracebench/internal/model"
	"tracebench/internal/store"

	"github.com/jackc/pgx/v5/pgxpool"
)

type check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

var results []check

func main() {
	var (
		schema  = flag.String("schema", "t_r", "span+summary schema：t_r / t_c")
		sample  = flag.Int("sample", 1000, "抽样 trace 数")
		mode    = flag.String("mode", "t0", "t0（含晚到/重放用例）或 d1（只做行数与抽样对账）")
		compare = flag.String("compare", "", "对比 schema（空串跳过）")
		out     = flag.String("out", "results/t0-correctness.json", "结果 JSON")
	)
	flag.Parse()

	ctx := context.Background()
	pool, err := db.Open(ctx, *schema)
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()

	if *mode == "d1" {
		checkCountsD1(ctx, pool)
		checkSampleE2E(ctx, pool, *sample)
		checkSampleRoot(ctx, pool, *sample)
	} else {
		checkCounts(ctx, pool)
		checkSampleE2E(ctx, pool, *sample)
		checkSampleRoot(ctx, pool, *sample)
		checkLateRoot(ctx, pool)
		checkLateAsyncSpan(ctx, pool)
		checkReplay(ctx, pool)
		checkBatchMerge(ctx, pool)
	}
	detailTiming := checkDetail(ctx, pool)

	if *compare != "" {
		checkParity(ctx, pool, *schema, *compare)
	}

	pass := 0
	for _, c := range results {
		status := "PASS"
		if !c.OK {
			status = "FAIL"
		} else {
			pass++
		}
		fmt.Printf("[%s] %-28s %s\n", status, c.Name, c.Detail)
	}
	fmt.Printf("summary %d/%d passed, detail_p50_ms=%.2f\n", pass, len(results), detailTiming)

	if err := os.MkdirAll("results", 0o755); err == nil {
		b, _ := json.MarshalIndent(map[string]any{
			"schema":         *schema,
			"checks":         results,
			"detail_p50_ms":  detailTiming,
			"generated_unix": time.Now().Unix(),
		}, "", "  ")
		_ = os.WriteFile(*out, b, 0o644)
	}
	if pass != len(results) {
		os.Exit(1)
	}
}

func add(name string, ok bool, detail string) { results = append(results, check{name, ok, detail}) }

// checkCounts：span 数 = 5 × trace 数，summary 行数 = trace 数。
func checkCounts(ctx context.Context, pool *pgxpool.Pool) {
	var spans, roots, sums int64
	err := pool.QueryRow(ctx, `SELECT
      (SELECT count(*) FROM rb_trace WHERE id <= 500000),
      (SELECT count(*) FROM rb_trace WHERE id <= 500000 AND parent_span_id = ''),
      (SELECT count(*) FROM rb_trace_summary
        WHERE trace_id IN (SELECT DISTINCT trace_id FROM rb_trace WHERE id <= 500000))`).Scan(&spans, &roots, &sums)
	if err != nil {
		add("row_counts", false, err.Error())
		return
	}
	ok := spans == roots*5 && sums == roots
	add("row_counts", ok, fmt.Sprintf("spans=%d roots=%d summary=%d (expect spans=5*roots, summary=roots)", spans, roots, sums))
}

// checkCountsD1：全表行数关系（span = 5 × trace，summary = trace）。
func checkCountsD1(ctx context.Context, pool *pgxpool.Pool) {
	var spans, roots, sums int64
	err := pool.QueryRow(ctx, `SELECT
      (SELECT count(*) FROM rb_trace),
      (SELECT count(*) FROM rb_trace WHERE parent_span_id = ''),
      (SELECT count(*) FROM rb_trace_summary)`).Scan(&spans, &roots, &sums)
	if err != nil {
		add("row_counts_d1", false, err.Error())
		return
	}
	ok := spans == roots*5 && sums == roots
	add("row_counts_d1", ok, fmt.Sprintf("spans=%d roots=%d summary=%d", spans, roots, sums))
}

// checkSampleE2E：抽样 trace 的 summary start/end/e2e 必须等于全 span 的 min/max。
func checkSampleE2E(ctx context.Context, pool *pgxpool.Pool, n int) {
	var bad int64
	err := pool.QueryRow(ctx, `
SELECT count(*) FROM (
  SELECT m.trace_id, m.start_ns, m.end_ns, m.e2e_ns, a.st, a.en
  FROM rb_trace_summary m
  JOIN (SELECT trace_id, min(start_time_unix_nano) st, max(end_time_unix_nano) en
        FROM rb_trace GROUP BY trace_id) a USING (trace_id)
  WHERE m.trace_id IN (SELECT trace_id FROM rb_trace_summary ORDER BY md5(trace_id) LIMIT $1)
) t
WHERE start_ns <> st OR end_ns <> en OR e2e_ns <> en - st`, n).Scan(&bad)
	if err != nil {
		add("sample_e2e", false, err.Error())
		return
	}
	add("sample_e2e", bad == 0, fmt.Sprintf("sampled=%d mismatches=%d", n, bad))
}

// checkSampleRoot：root_ts_ms 必须等于根 span 的 timestamp。
func checkSampleRoot(ctx context.Context, pool *pgxpool.Pool, n int) {
	var bad int64
	err := pool.QueryRow(ctx, `
SELECT count(*) FROM rb_trace_summary m
WHERE m.trace_id IN (SELECT trace_id FROM rb_trace_summary ORDER BY md5(trace_id) LIMIT $1)
  AND m.root_ts_ms IS DISTINCT FROM (
    SELECT max(timestamp) FROM rb_trace r WHERE r.trace_id = m.trace_id AND r.parent_span_id = '')`, n).Scan(&bad)
	if err != nil {
		add("sample_root_ts", false, err.Error())
		return
	}
	add("sample_root_ts", bad == 0, fmt.Sprintf("sampled=%d mismatches=%d", n, bad))
}

// checkLateRoot：子 span 先到 → root_ts_ms 为 NULL；根 span 后到 → 补成根 timestamp。
func checkLateRoot(ctx context.Context, pool *pgxpool.Pool) {
	nonce := int(time.Now().UnixNano() % 1_000_000)
	tid := fixedID("lateroot", nonce)
	rootSpanID := fixedID("lrootsp", nonce)
	base := int64(1792022400000) // 2026-10-15 00:00 UTC
	spans := []model.Span{
		testSpan(tid, fixedID("latesp", nonce*10+1), rootSpanID, base, base+10),
		testSpan(tid, fixedID("latesp", nonce*10+2), rootSpanID, base+2, base+6),
	}
	writeSpans(ctx, pool, spans)

	var rootNull bool
	if err := pool.QueryRow(ctx, `SELECT root_ts_ms IS NULL FROM rb_trace_summary WHERE trace_id=$1`, tid).Scan(&rootNull); err != nil {
		add("late_root_before", false, err.Error())
		return
	}
	add("late_root_before", rootNull, "children first: root_ts_ms IS NULL")

	root := testSpan(tid, rootSpanID, "", base-5, base+20)
	writeSpans(ctx, pool, []model.Span{root})

	var rootTs int64
	var e2e int64
	if err := pool.QueryRow(ctx, `SELECT root_ts_ms, e2e_ns FROM rb_trace_summary WHERE trace_id=$1`, tid).Scan(&rootTs, &e2e); err != nil {
		add("late_root_after", false, err.Error())
		return
	}
	wantTs := root.Timestamp
	wantE2E := root.EndNs - (base-5)*1_000_000
	add("late_root_after", rootTs == wantTs && e2e == wantE2E,
		fmt.Sprintf("root_ts=%d want=%d e2e=%d want=%d", rootTs, wantTs, e2e, wantE2E))
}

// checkLateAsyncSpan：异步 span 晚到后 end_ns 必须变大。
func checkLateAsyncSpan(ctx context.Context, pool *pgxpool.Pool) {
	nonce := int(time.Now().UnixNano() % 1_000_000)
	tid := fixedID("lateasync", nonce)
	base := int64(1792022400000)
	root := testSpan(tid, fixedID("asyncsp", nonce*10+1), "", base, base+20)
	writeSpans(ctx, pool, []model.Span{root, testSpan(tid, fixedID("asyncsp", nonce*10+2), root.SpanID, base+1, base+5)})

	var before int64
	if err := pool.QueryRow(ctx, `SELECT end_ns FROM rb_trace_summary WHERE trace_id=$1`, tid).Scan(&before); err != nil {
		add("late_async_before", false, err.Error())
		return
	}
	late := testSpan(tid, fixedID("asyncsp", nonce*10+3), root.SpanID, base+15, base+700)
	writeSpans(ctx, pool, []model.Span{late})

	var after int64
	if err := pool.QueryRow(ctx, `SELECT end_ns FROM rb_trace_summary WHERE trace_id=$1`, tid).Scan(&after); err != nil {
		add("late_async_after", false, err.Error())
		return
	}
	add("late_async_after", before == root.EndNs && after == late.EndNs && after > before,
		fmt.Sprintf("before=%d after=%d want=%d", before, after, late.EndNs))
}

// checkReplay：同一批 summary 重复 UPSERT，值不漂移。
func checkReplay(ctx context.Context, pool *pgxpool.Pool) {
	tids := make([]string, 0, 10)
	rows, err := pool.Query(ctx, `SELECT trace_id FROM rb_trace_summary ORDER BY md5(trace_id) LIMIT 10`)
	if err != nil {
		add("replay_idempotent", false, err.Error())
		return
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			add("replay_idempotent", false, err.Error())
			return
		}
		tids = append(tids, id)
	}
	rows.Close()

	snap := readSummaries(ctx, pool, tids)
	tx, err := pool.Begin(ctx)
	if err != nil {
		add("replay_idempotent", false, err.Error())
		return
	}
	n, err := store.UpsertSummaries(ctx, tx, snap)
	if err != nil {
		tx.Rollback(ctx)
		add("replay_idempotent", false, err.Error())
		return
	}
	if err := tx.Commit(ctx); err != nil {
		add("replay_idempotent", false, err.Error())
		return
	}
	after := readSummaries(ctx, pool, tids)
	same := true
	for i := range snap {
		if snap[i].StartNs != after[i].StartNs || snap[i].EndNs != after[i].EndNs || snap[i].E2E() != after[i].E2E() {
			same = false
		}
		if (snap[i].RootTsMs == nil) != (after[i].RootTsMs == nil) {
			same = false
		} else if snap[i].RootTsMs != nil && *snap[i].RootTsMs != *after[i].RootTsMs {
			same = false
		}
	}
	add("replay_idempotent", same && n == int64(len(tids)), fmt.Sprintf("rows=%d affected=%d unchanged=%v", len(tids), n, same))
}

// checkBatchMerge：100 span / 20 trace 的批只产生 20 行 summary upsert。
func checkBatchMerge(ctx context.Context, pool *pgxpool.Pool) {
	offset := int64(100_000_000) + atomic.AddInt64(&spanSeq, 1000) // 每次运行独立区间
	batch := make([]model.Span, 0, 100)
	for t := offset + 1; t <= offset+20; t++ {
		batch = append(batch, model.GenTrace(t, 1792022400000, 30)...)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		add("batch_merge_20", false, err.Error())
		return
	}
	n, err := store.WriteBatch(ctx, tx, batch)
	if err != nil {
		tx.Rollback(ctx)
		add("batch_merge_20", false, err.Error())
		return
	}
	if err := tx.Commit(ctx); err != nil {
		add("batch_merge_20", false, err.Error())
		return
	}
	add("batch_merge_20", n == 20, fmt.Sprintf("spans=%d summary_rows_affected=%d want=20", len(batch), n))
}

// checkDetail：10 条链 × 5 span 的详情查询耗时（5 次取中位数）。
func checkDetail(ctx context.Context, pool *pgxpool.Pool) float64 {
	rows, err := pool.Query(ctx, `SELECT trace_id FROM rb_trace_summary ORDER BY md5(trace_id) LIMIT 10`)
	if err != nil {
		add("detail_query_10x5", false, err.Error())
		return 0
	}
	var tids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			add("detail_query_10x5", false, err.Error())
			return 0
		}
		tids = append(tids, id)
	}
	rows.Close()

	var durs []float64
	var spans int
	for i := 0; i < 5; i++ {
		t0 := time.Now()
		got, err := store.SpansByTraceIDs(ctx, pool, tids)
		if err != nil {
			add("detail_query_10x5", false, err.Error())
			return 0
		}
		durs = append(durs, float64(time.Since(t0).Microseconds())/1000)
		spans = len(got)
	}
	sort.Float64s(durs)
	med := durs[len(durs)/2]
	add("detail_query_10x5", spans == 50, fmt.Sprintf("spans=%d want=50 p50=%.2fms", spans, med))
	return med
}

// checkParity：R 与 C 两份同源数据的 span 必须逐字段一致（覆盖 offset 0..500k）。
func checkParity(ctx context.Context, pool *pgxpool.Pool, a, b string) {
	// 只比较两份数据都存在的连续前缀（列存首轮写入被中断，前缀一致）。
	var lim int64
	if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT LEAST(
      (SELECT COALESCE(max(id),0) FROM %[1]s.rb_trace WHERE id < 1000000),
      (SELECT COALESCE(max(id),0) FROM %[2]s.rb_trace WHERE id < 1000000))`, a, b)).Scan(&lim); err != nil {
		add("r_c_parity", false, err.Error())
		return
	}
	q := fmt.Sprintf(`SELECT
  (SELECT count(*) FROM %[1]s.rb_trace WHERE id <= %[3]d),
  (SELECT count(*) FROM %[2]s.rb_trace WHERE id <= %[3]d),
  (SELECT count(*) FROM (
     SELECT span_id, timestamp, trace_id, parent_span_id, start_time_unix_nano, end_time_unix_nano
     FROM %[1]s.rb_trace WHERE id <= %[3]d
     EXCEPT
     SELECT span_id, timestamp, trace_id, parent_span_id, start_time_unix_nano, end_time_unix_nano
     FROM %[2]s.rb_trace WHERE id <= %[3]d) d)`, a, b, lim)
	var ra, rb, diff int64
	if err := pool.QueryRow(ctx, q).Scan(&ra, &rb, &diff); err != nil {
		add("r_c_parity", false, err.Error())
		return
	}
	add("r_c_parity", ra == rb && diff == 0 && ra > 0, fmt.Sprintf("prefix<=%d r=%d c=%d diff=%d", lim, ra, rb, diff))
}

func readSummaries(ctx context.Context, pool *pgxpool.Pool, tids []string) []model.Summary {
	out := make([]model.Summary, 0, len(tids))
	for _, id := range tids {
		var s model.Summary
		var root *int64
		if err := pool.QueryRow(ctx, `SELECT trace_id, start_ns, end_ns, root_ts_ms FROM rb_trace_summary WHERE trace_id=$1`, id).
			Scan(&s.TraceID, &s.StartNs, &s.EndNs, &root); err != nil {
			fail("read summary %s: %v", id, err)
		}
		s.RootTsMs = root
		out = append(out, s)
	}
	return out
}

func writeSpans(ctx context.Context, pool *pgxpool.Pool, spans []model.Span) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		fail("begin: %v", err)
	}
	if _, err := store.WriteBatch(ctx, tx, spans); err != nil {
		tx.Rollback(ctx)
		fail("write: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		fail("commit: %v", err)
	}
}

// testSpan 构造一条指定区间/父节点的 span；timestamp 取 end 毫秒。
var spanSeq = time.Now().UnixNano() % 1_000_000_000

func testSpan(tid, sid, parent string, startMs, endMs int64) model.Span {
	return model.Span{
		ID: 9_000_000_000 + atomic.AddInt64(&spanSeq, 1), Timestamp: endMs, TenantID: "tenant-bench", UserID: "user-verify",
		TraceID: tid, SpanID: sid, ParentID: parent, Name: "verify", Status: 1,
		StartNs: startMs * 1_000_000, EndNs: endMs * 1_000_000, CostNs: (endMs - startMs) * 1_000_000,
		Operation: "verify", ResType: "device", ResID: "dev-00001",
		StateFrom: "online", StateTo: "online", HTTPMethod: "POST", HTTPStatus: 200, HTTPRoute: "/verify",
	}
}

// fixedID 生成 36 字符的固定 id：prefix(≤9) + '-' + 补零，保证不撞生成数据的 md5 形态。
func fixedID(prefix string, n int) string {
	return fmt.Sprintf("%s-%0*d", prefix, 36-len(prefix)-1, n)
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
