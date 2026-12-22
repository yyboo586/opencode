// gen 服务端生成数据：rb_trace（R 或 C schema）+ summary 回填。
//
// 生成规则与 internal/model 一致（按天顺序）：
//
//	day  = (t-1)/perDay，slot = (t-1)%perDay
//	start = base + day*86400000 + slot*(86400000/perDay)
//
// 每 trace 5 span，timestamp = span end 毫秒，根 span 覆盖整条链，
// t%5==0 的第 5 个 span 为异步晚到 span。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"tracebench/internal/db"
)

// 每行实测字节数（含索引），用于磁盘预估。
const (
	bytesPerSpanRow = 491
	bytesPerSpanCol = 201
)

func main() {
	var (
		schema   = flag.String("schema", "r", "目标 schema：r(行存) / c(列存)")
		traces   = flag.Int64("traces", 3_000_000, "trace 总数")
		from     = flag.Int64("from", 1, "起始 trace 序号")
		days     = flag.Int("days", 30, "天数")
		base     = flag.Int64("base", 0, "起始日 00:00 UTC 毫秒（0 = 今天往前 days 天）")
		perDay   = flag.Int64("per-day", 0, "每天 trace 数（0 = traces/days）")
		chunk    = flag.Int64("chunk", 250_000, "每批 trace 数")
		summary  = flag.Bool("summary", false, "生成完 span 后回填 summary")
		sumSch   = flag.String("summary-schema", "s", "summary 所在 schema")
		analyze  = flag.Bool("analyze", true, "结束后 ANALYZE")
		estimate = flag.Bool("estimate", false, "只打印行数与磁盘预估，不写库")
	)
	flag.Parse()

	pd := *perDay
	if pd <= 0 {
		// 向上取整：保证 perDay*days >= traces，最后一条 trace 不会溢出到第 days+1 天。
		pd = (*traces + int64(*days) - 1) / int64(*days)
		if pd <= 0 {
			pd = 1
		}
	}
	baseMs := *base
	if baseMs == 0 {
		baseMs = defaultBase(*days)
	}
	spacing := int64(86_400_000) / pd
	if spacing <= 0 {
		spacing = 1
	}

	if *estimate {
		rows := (*traces - *from + 1) * 5
		per := int64(bytesPerSpanRow)
		if *schema == "c" {
			per = bytesPerSpanCol
		}
		fmt.Printf("traces=%d spans=%d days=%d per_day=%d spacing_ms=%d\n",
			*traces-*from+1, rows, *days, pd, spacing)
		fmt.Printf("base_ms=%d (%s UTC)\n", baseMs, time.UnixMilli(baseMs).UTC().Format("2006-01-02 15:04:05"))
		fmt.Printf("estimated disk=%.1f GB (%.0f B/span)\n", float64(rows*per)/1e9, float64(per))
		return
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, "")
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()

	// 按天切批：每条 INSERT 只落一个分区，公式里不再有除法（openGauss 的 / 是浮点）。
	for lo := *from; lo <= *traces; {
		dayIdx := (lo - 1) / pd
		dayFirst := dayIdx*pd + 1
		hi := lo + *chunk - 1
		if hi > *traces {
			hi = *traces
		}
		if last := dayFirst + pd - 1; hi > last {
			hi = last
		}
		t0 := time.Now()
		if _, err := pool.Exec(ctx, spanInsertSQL(*schema, lo, hi, dayIdx, dayFirst, baseMs, spacing)); err != nil {
			fail("insert traces %d..%d: %v", lo, hi, err)
		}
		rows := (hi - lo + 1) * 5
		el := time.Since(t0)
		fmt.Printf("span day=%d %d..%d rows=%d took=%s rate=%.0f rows/s\n",
			dayIdx, lo, hi, rows, el.Round(time.Millisecond), float64(rows)/el.Seconds())
		lo = hi + 1
	}

	if *summary {
		t0 := time.Now()
		for d := 0; d < *days; d++ {
			dayStart := baseMs + int64(d)*86_400_000
			dayEnd := dayStart + 86_400_000
			ct, err := pool.Exec(ctx, summaryBackfillSQL(*schema, *sumSch, dayStart, dayEnd))
			if err != nil {
				fail("summary day %d: %v", d, err)
			}
			fmt.Printf("summary day %d rows=%d\n", d, ct.RowsAffected())
		}
		fmt.Printf("summary backfill total=%s\n", time.Since(t0).Round(time.Millisecond))
	}

	if *analyze {
		t0 := time.Now()
		for _, stmt := range []string{
			"ANALYZE " + *schema + ".rb_trace",
			"ANALYZE " + *sumSch + ".rb_trace_summary",
		} {
			if _, err := pool.Exec(ctx, stmt); err != nil {
				fail("analyze: %v", err)
			}
		}
		fmt.Printf("analyze took=%s\n", time.Since(t0).Round(time.Millisecond))
	}
}

// spanInsertSQL 生成 [lo,hi] 区间的 span 多行插入（服务端计算，不过客户端网络）。
func spanInsertSQL(schema string, lo, hi, dayIdx, dayFirst, base, spacing int64) string {
	return fmt.Sprintf(`
INSERT INTO %[1]s.rb_trace (id, timestamp, tenant_id, user_id, trace_id, span_id, parent_span_id,
  name, status, start_time_unix_nano, end_time_unix_nano, cost_ns, timeout_ms,
  operation, resource_type, resource_id, state_before, state_after, error_code,
  http_request_method, http_response_status_code, http_route)
WITH g AS (
  SELECT t, i, s_ns, dur, s_ns + dur AS root_end, h
  FROM (
    SELECT t, i,
           (%[4]d::bigint * 86400000 + %[6]d + (t - %[5]d) * %[7]d) * 1000000::bigint AS s_ns,
           1000000::bigint + ((t * 2654435761) %% 1000000) * ((t * 2654435761) %% 1000000) / 1000 AS dur,
           md5(t::text) AS h
    FROM generate_series(%[2]d::bigint, %[3]d::bigint) AS t
    CROSS JOIN generate_series(0, 4) AS i
  ) x
)
SELECT
  (t - 1) * 5 + i + 1,
  div(CASE WHEN i = 0 THEN root_end
        WHEN i = 4 AND t %% 5 = 0 THEN root_end + dur / 5
        ELSE s_ns + dur * (10 + 10 * i) / 100 + dur / 10 END, 1000000)::bigint,
  'tenant-bench',
  'user-' || lpad((t %% 200)::text, 3, '0'),
  substr(h,1,8) || '-' || substr(h,9,4) || '-4' || substr(h,14,3) || '-8' || substr(h,18,3) || '-' || substr(h,21,12),
  substr(md5(((t - 1) * 5 + i + 1)::text),1,8) || '-' || substr(md5(((t - 1) * 5 + i + 1)::text),9,4)
    || '-4' || substr(md5(((t - 1) * 5 + i + 1)::text),14,3)
    || '-8' || substr(md5(((t - 1) * 5 + i + 1)::text),18,3)
    || '-' || substr(md5(((t - 1) * 5 + i + 1)::text),21,12),
  CASE WHEN i = 0 THEN '' ELSE substr(md5((t)::text),1,8) || '-' || substr(md5((t)::text),9,4)
    || '-4' || substr(md5((t)::text),14,3) || '-8' || substr(md5((t)::text),18,3)
    || '-' || substr(md5((t)::text),21,12) END,
  CASE WHEN i = 0 THEN 'root' ELSE 'child' END,
  (1 + t %% 3)::smallint,
  CASE WHEN i = 0 THEN s_ns ELSE s_ns + dur * (10 + 10 * i) / 100 END,
  CASE WHEN i = 0 THEN root_end
       WHEN i = 4 AND t %% 5 = 0 THEN root_end + dur / 5
       ELSE s_ns + dur * (10 + 10 * i) / 100 + dur / 10 END,
  CASE WHEN i = 0 THEN dur
       WHEN i = 4 AND t %% 5 = 0 THEN dur * 6 / 5
       ELSE dur / 10 END,
  0,
  'op-' || lpad((t %% 20)::text, 2, '0'),
  'device',
  'dev-' || lpad((t %% 5000)::text, 5, '0'),
  'online', 'online', '',
  'POST', 200, '/api/v1/bench'
FROM g`, schema, lo, hi, dayIdx, dayFirst, base, spacing)
}

// summaryBackfillSQL 按天从 span 回填 summary（真实聚合，不是合成行）。
func summaryBackfillSQL(schema, sumSchema string, dayStart, dayEnd int64) string {
	return fmt.Sprintf(`
INSERT INTO %[2]s.rb_trace_summary (trace_id, start_ns, end_ns, root_ts_ms, e2e_ns)
SELECT trace_id,
       min(start_time_unix_nano),
       max(end_time_unix_nano),
       max(CASE WHEN parent_span_id = '' THEN timestamp END),
       max(end_time_unix_nano) - min(start_time_unix_nano)
FROM %[1]s.rb_trace
WHERE timestamp >= %[3]d AND timestamp < %[4]d
GROUP BY trace_id
ON CONFLICT (trace_id) DO UPDATE SET
  start_ns = LEAST(rb_trace_summary.start_ns, EXCLUDED.start_ns),
  end_ns   = GREATEST(rb_trace_summary.end_ns, EXCLUDED.end_ns),
  root_ts_ms = COALESCE(rb_trace_summary.root_ts_ms, EXCLUDED.root_ts_ms),
  e2e_ns   = GREATEST(rb_trace_summary.end_ns, EXCLUDED.end_ns)
             - LEAST(rb_trace_summary.start_ns, EXCLUDED.start_ns)`, schema, sumSchema, dayStart, dayEnd)
}

func defaultBase(days int) int64 {
	now := time.Now().UTC()
	base := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -days)
	return base.UnixMilli()
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
