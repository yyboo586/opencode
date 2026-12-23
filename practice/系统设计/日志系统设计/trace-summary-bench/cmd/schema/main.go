// schema 按日期生成并（可选）执行建表/索引 DDL。
//
// 行存/列存分区数、分区边界全部由 -base/-days 推导，不再硬编码日期。
// 批量灌数建议：-part tables → 灌数 → -part indexes（增量维护索引比排序建索引慢 3 倍）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"tracebench/internal/db"
)

var traceCols = `  id                       BIGINT       NOT NULL,
  timestamp                BIGINT       NOT NULL,
  tenant_id                VARCHAR(64)  NOT NULL DEFAULT '',
  user_id                  VARCHAR(64)  NOT NULL DEFAULT '',
  trace_id                 VARCHAR(36)  NOT NULL,
  span_id                  VARCHAR(36)  NOT NULL,
  parent_span_id           VARCHAR(36)  NOT NULL DEFAULT '',
  name                     VARCHAR(128) NOT NULL DEFAULT '',
  status                   SMALLINT     NOT NULL DEFAULT 0,
  start_time_unix_nano     BIGINT       NOT NULL DEFAULT 0,
  end_time_unix_nano       BIGINT       NOT NULL DEFAULT 0,
  cost_ns                  BIGINT       NOT NULL DEFAULT 0,
  timeout_ms               BIGINT       NOT NULL DEFAULT 0,
  operation                VARCHAR(64)  NOT NULL DEFAULT '',
  resource_type            VARCHAR(64)  NOT NULL DEFAULT '',
  resource_id              VARCHAR(128) NOT NULL DEFAULT '',
  state_before             VARCHAR(64)  NOT NULL DEFAULT '',
  state_after              VARCHAR(64)  NOT NULL DEFAULT '',
  error_code               VARCHAR(64)  NOT NULL DEFAULT '',
  http_request_method      VARCHAR(16)  NOT NULL DEFAULT '',
  http_response_status_code INTEGER     NOT NULL DEFAULT 0,
  http_route               VARCHAR(255) NOT NULL DEFAULT ''`

func main() {
	var (
		variant = flag.String("variant", "r", "r(行存) / c(列存) / summary")
		schema  = flag.String("schema", "", "schema 名（默认 r/c/s）")
		base    = flag.Int64("base", 0, "起始日 00:00 UTC 毫秒（0 = 今天往前 days 天）")
		days    = flag.Int("days", 30, "分区天数")
		part    = flag.String("part", "all", "tables / indexes / all")
		apply   = flag.Bool("apply", false, "连库执行（否则只打印到 stdout）")
		emit    = flag.String("emit", "", "把 DDL 写到文件（不连库）")
	)
	flag.Parse()

	baseMs := *base
	if baseMs == 0 {
		now := time.Now().UTC()
		baseMs = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -*days).UnixMilli()
	}
	sch := *schema
	if sch == "" {
		switch *variant {
		case "r":
			sch = "r"
		case "c":
			sch = "c"
		case "summary":
			sch = "s"
		default:
			fail("未知 variant %q", *variant)
		}
	}

	var stmts []string
	switch *part {
	case "tables":
		stmts = tableDDL(*variant, sch, baseMs, *days)
	case "indexes":
		stmts = indexDDL(*variant, sch)
	case "e2e":
		stmts = e2eDDL(sch)
	case "all":
		stmts = append(tableDDL(*variant, sch, baseMs, *days), indexDDL(*variant, sch)...)
	default:
		fail("未知 part %q", *part)
	}

	text := strings.Join(stmts, ";\n") + ";\n"
	if *emit != "" {
		if err := os.WriteFile(*emit, []byte(text), 0o644); err != nil {
			fail("emit: %v", err)
		}
		fmt.Printf("written %s (%d statements)\n", *emit, len(stmts))
		return
	}
	if !*apply {
		fmt.Print(text)
		return
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, "")
	if err != nil {
		fail("open: %v", err)
	}
	defer pool.Close()
	for i, s := range stmts {
		if _, err := pool.Exec(ctx, s); err != nil {
			fail("stmt %d: %v\n%s", i+1, err, s)
		}
	}
	fmt.Printf("applied %d statements to schema %s\n", len(stmts), sch)
}

func tableDDL(variant, schema string, baseMs int64, days int) []string {
	switch variant {
	case "summary":
		return []string{
			"CREATE SCHEMA IF NOT EXISTS " + schema,
			`CREATE TABLE ` + schema + `.rb_trace_summary (
  trace_id   VARCHAR(36) PRIMARY KEY,
  start_ns   BIGINT NOT NULL,
  end_ns     BIGINT NOT NULL,
  root_ts_ms BIGINT NULL,
  e2e_ns     BIGINT NOT NULL
)`,
		}
	case "r", "c":
		opt := ""
		if variant == "c" {
			opt = " WITH (ORIENTATION = COLUMN)"
		}
		return []string{
			"CREATE SCHEMA IF NOT EXISTS " + schema,
			"CREATE TABLE " + schema + `.rb_trace (
` + traceCols + `
)` + opt + ` PARTITION BY RANGE (timestamp) (
` + partitionList(baseMs, days) + `
)`,
		}
	}
	fail("未知 variant %q", variant)
	return nil
}

func indexDDL(variant, schema string) []string {
	switch variant {
	case "summary":
		return []string{
			"CREATE INDEX idx_summary_root_ts ON " + schema + ".rb_trace_summary (root_ts_ms)",
			"CREATE INDEX idx_summary_end_ns ON " + schema + ".rb_trace_summary (end_ns)",
		}
	case "r":
		return []string{
			"ALTER TABLE " + schema + ".rb_trace ADD PRIMARY KEY (id, timestamp)",
			"ALTER TABLE " + schema + ".rb_trace ADD CONSTRAINT idx_span_id UNIQUE (span_id, timestamp)",
			"CREATE INDEX idx_trace_id ON " + schema + ".rb_trace (trace_id)",
			"CREATE INDEX idx_status_time ON " + schema + ".rb_trace (status, timestamp)",
		}
	case "c":
		return []string{
			"ALTER TABLE " + schema + ".rb_trace ADD PRIMARY KEY (id, timestamp)",
			"ALTER TABLE " + schema + ".rb_trace ADD CONSTRAINT idx_span_id UNIQUE (span_id, timestamp)",
			"CREATE INDEX idx_trace_id ON " + schema + ".rb_trace (trace_id) LOCAL",
			"CREATE INDEX idx_status_time ON " + schema + ".rb_trace (status, timestamp) LOCAL",
		}
	}
	fail("未知 variant %q", variant)
	return nil
}

// e2eDDL 是 summary 的 e2e 索引（单列仅用于对比，复合是生产形态）。
func e2eDDL(schema string) []string {
	return []string{
		"CREATE INDEX idx_summary_e2e ON " + schema + ".rb_trace_summary (e2e_ns DESC)",
		"CREATE INDEX idx_summary_e2e2 ON " + schema + ".rb_trace_summary (e2e_ns DESC, start_ns ASC)",
	}
}

// partitionList 生成 days 个日分区 + 1 个 MAXVALUE 兜底分区。
func partitionList(baseMs int64, days int) string {
	var b strings.Builder
	for d := 0; d < days; d++ {
		day := time.UnixMilli(baseMs).UTC().AddDate(0, 0, d)
		next := day.AddDate(0, 0, 1)
		fmt.Fprintf(&b, "    PARTITION rb_trace_p_%s VALUES LESS THAN (%d),\n", day.Format("20060102"), next.UnixMilli())
	}
	b.WriteString("    PARTITION rb_trace_p_max VALUES LESS THAN (MAXVALUE)")
	return b.String()
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}
