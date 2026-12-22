package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TraceSum 是粗排结果。
type TraceSum struct {
	TraceID   string
	E2E       int64
	StartNs   int64
	EndNs     int64
	SpanCount int32
}

// SpanRow 是详情查询的一行（完整 22 列）。
type SpanRow struct {
	ID         int64
	Timestamp  int64
	TenantID   string
	UserID     string
	TraceID    string
	SpanID     string
	ParentID   string
	Name       string
	Status     int16
	StartNs    int64
	EndNs      int64
	CostNs     int64
	TimeoutMs  int64
	Operation  string
	ResType    string
	ResID      string
	StateFrom  string
	StateTo    string
	ErrorCode  string
	HTTPMethod string
	HTTPStatus int32
	HTTPRoute  string
}

const slowestASQL = `SELECT trace_id,
       max(end_time_unix_nano) - min(start_time_unix_nano) AS e2e_ns,
       min(start_time_unix_nano) AS start_ns,
       max(end_time_unix_nano) AS end_ns,
       count(*) AS span_count
FROM rb_trace
WHERE timestamp BETWEEN $1 AND $2
GROUP BY trace_id
HAVING SUM(CASE WHEN parent_span_id = '' THEN 1 ELSE 0 END) > 0
ORDER BY e2e_ns DESC, start_ns ASC
LIMIT $3`

const slowestBExprSQL = `SELECT trace_id, end_ns - start_ns AS e2e_ns, start_ns, end_ns
FROM rb_trace_summary
WHERE root_ts_ms IS NOT NULL AND root_ts_ms BETWEEN $1 AND $2
ORDER BY end_ns - start_ns DESC, start_ns ASC
LIMIT $3`

const slowestBColSQL = `SELECT trace_id, e2e_ns, start_ns, end_ns
FROM rb_trace_summary
WHERE root_ts_ms IS NOT NULL AND root_ts_ms BETWEEN $1 AND $2
ORDER BY e2e_ns DESC, start_ns ASC
LIMIT $3`

// SlowestA 是现状实现的粗排（全 span GROUP BY）。
func SlowestA(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, startMs, endMs int64, limit int) ([]TraceSum, error) {
	return scanSums(q.Query(ctx, slowestASQL, startMs, endMs, limit))
}

// SlowestB 用 summary 粗排。useCol=true 时按 e2e_ns 列排序（配合 e2e 索引）。
func SlowestB(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, startMs, endMs int64, limit int, useCol bool) ([]TraceSum, error) {
	sql := slowestBExprSQL
	if useCol {
		sql = slowestBColSQL
	}
	rows, err := q.Query(ctx, sql, startMs, endMs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraceSum
	for rows.Next() {
		var s TraceSum
		if err := rows.Scan(&s.TraceID, &s.E2E, &s.StartNs, &s.EndNs); err != nil {
			return nil, fmt.Errorf("scan summary: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanSums(rows pgx.Rows, err error) ([]TraceSum, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraceSum
	for rows.Next() {
		var s TraceSum
		if err := rows.Scan(&s.TraceID, &s.E2E, &s.StartNs, &s.EndNs, &s.SpanCount); err != nil {
			return nil, fmt.Errorf("scan summary: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SpansByTraceIDs 是详情查询（生产同款：IN 列表 + ORDER BY trace_id, start_time）。
func SpansByTraceIDs(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, traceIDs []string) ([]SpanRow, error) {
	if len(traceIDs) == 0 {
		return nil, nil
	}
	ph := make([]string, len(traceIDs))
	args := make([]any, len(traceIDs))
	for i, id := range traceIDs {
		ph[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	sql := `SELECT id, timestamp, tenant_id, user_id, trace_id, span_id, parent_span_id,
       name, status, start_time_unix_nano, end_time_unix_nano, cost_ns, timeout_ms,
       operation, resource_type, resource_id, state_before, state_after, error_code,
       http_request_method, http_response_status_code, http_route
FROM rb_trace
WHERE trace_id IN (` + strings.Join(ph, ",") + `)
ORDER BY trace_id, start_time_unix_nano`
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query spans: %w", err)
	}
	defer rows.Close()
	var out []SpanRow
	for rows.Next() {
		var s SpanRow
		if err := rows.Scan(&s.ID, &s.Timestamp, &s.TenantID, &s.UserID, &s.TraceID, &s.SpanID, &s.ParentID,
			&s.Name, &s.Status, &s.StartNs, &s.EndNs, &s.CostNs, &s.TimeoutMs,
			&s.Operation, &s.ResType, &s.ResID, &s.StateFrom, &s.StateTo, &s.ErrorCode,
			&s.HTTPMethod, &s.HTTPStatus, &s.HTTPRoute); err != nil {
			return nil, fmt.Errorf("scan span: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// TableSize 返回表（含分区与索引、TOAST）的总字节数。
func TableSize(ctx context.Context, pool *pgxpool.Pool, schema, table string) (int64, error) {
	const q = `SELECT COALESCE(sum(pg_total_relation_size(c.oid)), 0)
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1
  AND (c.relname = $2 OR c.oid IN (
        SELECT p.oid FROM pg_partition p
        WHERE p.parentid = (SELECT oid FROM pg_class WHERE relname = $2
                            AND relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = $1))
          AND p.parttype = 'p'))`
	var n int64
	if err := pool.QueryRow(ctx, q, schema, table).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
