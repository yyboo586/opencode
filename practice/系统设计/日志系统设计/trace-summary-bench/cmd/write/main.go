// write 走真实写入路径（span 多行 INSERT + summary UPSERT 同事务），
// 用于 T0 造数、正确性用例和写入吞吐测试。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"tracebench/internal/db"
	"tracebench/internal/model"
	"tracebench/internal/store"
)

type result struct {
	Schema          string  `json:"schema"`
	Batch           int     `json:"batch_spans"`
	Spans           int64   `json:"spans"`
	Traces          int64   `json:"traces"`
	Days            int     `json:"days"`
	PerDay          int64   `json:"per_day"`
	ElapsedMs       int64   `json:"elapsed_ms"`
	SpansPerSec     float64 `json:"spans_per_sec"`
	TracesPerSec    float64 `json:"traces_per_sec"`
	SummaryRows     int64   `json:"summary_rows_affected"`
	SummaryPerBatch int64   `json:"summary_rows_per_batch"`
	Offset          int64   `json:"offset"`
}

func main() {
	var (
		schema = flag.String("schema", "t_r", "目标 span schema：t_r / t_c")
		spans  = flag.Int64("spans", 500_000, "写入 span 总数（5 的倍数）")
		batch  = flag.Int("batch", 100, "每批 span 数")
		offset = flag.Int64("offset", 0, "trace 序号偏移（避免多次运行撞 id）")
		base   = flag.Int64("base", 0, "起始日 00:00 UTC 毫秒（0 = 由 -days 推导为今天往前 days 天）")
		days   = flag.Int("days", 30, "天数")
		perDay = flag.Int64("per-day", 0, "每天 trace 数（0 = traces/days）")
		out    = flag.String("out", "", "结果 JSON 路径")
	)
	flag.Parse()

	if *batch%5 != 0 {
		fail("batch 必须是 5 的倍数（每 trace 5 span）")
	}
	if *spans%int64(*batch) != 0 {
		fail("spans 必须是 batch 的整数倍")
	}
	totalTraces := *spans / 5
	pd := *perDay
	if pd <= 0 {
		pd = (totalTraces + int64(*days) - 1) / int64(*days)
		if pd <= 0 {
			pd = 1
		}
	}
	baseMs := *base
	if baseMs == 0 {
		baseMs = defaultBase(*days)
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, *schema)
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()

	batches := *spans / int64(*batch)
	perBatchTraces := int64(*batch / 5)

	var (
		sumRows int64
		maxRows int64
		minRows int64 = 1 << 62
	)
	t0 := time.Now()
	for b := int64(0); b < batches; b++ {
		first := *offset + b*perBatchTraces + 1
		batchSpans := make([]model.Span, 0, *batch)
		for t := first; t < first+perBatchTraces; t++ {
			batchSpans = append(batchSpans, model.GenTraceAt(t, t-*offset, baseMs, pd)...)
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			fail("begin: %v", err)
		}
		n, err := store.WriteBatch(ctx, tx, batchSpans)
		if err != nil {
			tx.Rollback(ctx)
			fail("write batch %d: %v", b, err)
		}
		if err := tx.Commit(ctx); err != nil {
			fail("commit batch %d: %v", b, err)
		}
		sumRows += n
		if n > maxRows {
			maxRows = n
		}
		if n < minRows {
			minRows = n
		}
		if (b+1)%200 == 0 {
			el := time.Since(t0)
			done := (b + 1) * int64(*batch)
			fmt.Printf("progress %d/%d spans rate=%.0f/s elapsed=%s\n",
				done, *spans, float64(done)/el.Seconds(), el.Round(time.Second))
		}
	}
	el := time.Since(t0)

	r := result{
		Schema: *schema, Batch: *batch, Spans: *spans, Traces: totalTraces,
		Days: *days, PerDay: pd, ElapsedMs: el.Milliseconds(),
		SpansPerSec: float64(*spans) / el.Seconds(), TracesPerSec: float64(totalTraces) / el.Seconds(),
		SummaryRows: sumRows, SummaryPerBatch: perBatchTraces, Offset: *offset,
	}
	fmt.Printf("schema=%s batch=%d spans=%d traces=%d elapsed=%s spans/s=%.0f traces/s=%.0f\n",
		*schema, *batch, *spans, totalTraces, el.Round(time.Millisecond), r.SpansPerSec, r.TracesPerSec)
	fmt.Printf("summary rows_affected total=%d per_batch_min=%d per_batch_max=%d (expect %d)\n",
		sumRows, minRows, maxRows, perBatchTraces)

	if *out != "" {
		b, _ := json.MarshalIndent(r, "", "  ")
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			fail("write %s: %v", *out, err)
		}
	}
}

// defaultBase 返回 UTC 当天 00:00 往前 days 天的毫秒值。
func defaultBase(days int) int64 {
	now := time.Now().UTC()
	base := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -days)
	return base.UnixMilli()
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
