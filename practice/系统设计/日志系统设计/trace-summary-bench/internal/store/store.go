// Package store 封装 rb_trace 写入与 summary UPSERT。
package store

import (
	"context"
	"fmt"
	"strings"

	"tracebench/internal/model"

	"github.com/jackc/pgx/v5"
)

// SpanCols 是 rb_trace 的插入列（与生产 traceInsertColumns 一致）。
var SpanCols = []string{
	"id", "timestamp", "tenant_id", "user_id", "trace_id", "span_id", "parent_span_id",
	"name", "status", "start_time_unix_nano", "end_time_unix_nano", "cost_ns",
	"timeout_ms", "operation", "resource_type", "resource_id", "state_before", "state_after",
	"error_code", "http_request_method", "http_response_status_code", "http_route",
}

// InsertSpans 用单条多行 INSERT 写入 span（语句级原子）。
func InsertSpans(ctx context.Context, tx pgx.Tx, spans []model.Span) error {
	if len(spans) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("INSERT INTO rb_trace (")
	b.WriteString(strings.Join(SpanCols, ", "))
	b.WriteString(") VALUES ")
	args := make([]any, 0, len(spans)*len(SpanCols))
	for i, s := range spans {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('(')
		for j := range SpanCols {
			if j > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "$%d", len(args)+1)
			args = append(args, spanValue(s, j))
		}
		b.WriteByte(')')
	}
	_, err := tx.Exec(ctx, b.String(), args...)
	if err != nil {
		return fmt.Errorf("insert spans: %w", err)
	}
	return nil
}

func spanValue(s model.Span, i int) any {
	switch i {
	case 0:
		return s.ID
	case 1:
		return s.Timestamp
	case 2:
		return s.TenantID
	case 3:
		return s.UserID
	case 4:
		return s.TraceID
	case 5:
		return s.SpanID
	case 6:
		return s.ParentID
	case 7:
		return s.Name
	case 8:
		return s.Status
	case 9:
		return s.StartNs
	case 10:
		return s.EndNs
	case 11:
		return s.CostNs
	case 12:
		return s.TimeoutMs
	case 13:
		return s.Operation
	case 14:
		return s.ResType
	case 15:
		return s.ResID
	case 16:
		return s.StateFrom
	case 17:
		return s.StateTo
	case 18:
		return s.ErrorCode
	case 19:
		return s.HTTPMethod
	case 20:
		return s.HTTPStatus
	default:
		return s.HTTPRoute
	}
}

// 一条 trace 只 upsert 一次：start/end 取 min/max，root_ts_ms 本批没有根 span 时为 NULL。
// e2e_ns 必须用合并后的 start/end 重算（SET 子句都基于旧行求值，不能引用新 start/end）。
const upsertSummarySQL = `INSERT INTO rb_trace_summary
  (trace_id, start_ns, end_ns, root_ts_ms, e2e_ns) VALUES %s
ON CONFLICT (trace_id) DO UPDATE SET
  start_ns = LEAST(rb_trace_summary.start_ns, EXCLUDED.start_ns),
  end_ns   = GREATEST(rb_trace_summary.end_ns, EXCLUDED.end_ns),
  e2e_ns   = GREATEST(rb_trace_summary.end_ns, EXCLUDED.end_ns)
             - LEAST(rb_trace_summary.start_ns, EXCLUDED.start_ns),
  root_ts_ms = LEAST(
    COALESCE(rb_trace_summary.root_ts_ms, EXCLUDED.root_ts_ms),
    COALESCE(EXCLUDED.root_ts_ms, rb_trace_summary.root_ts_ms)
  )`

// UpsertSummaries 写入 summary，返回受影响行数（= 本批 trace 数，冲突更新也计 1）。
func UpsertSummaries(ctx context.Context, tx pgx.Tx, sums []model.Summary) (int64, error) {
	if len(sums) == 0 {
		return 0, nil
	}
	var b strings.Builder
	args := make([]any, 0, len(sums)*5)
	placeholders := make([]string, 0, len(sums))
	for _, s := range sums {
		base := len(args)
		ph := make([]string, 0, 5)
		for j, t := range []string{"varchar", "bigint", "bigint", "bigint", "bigint"} {
			ph = append(ph, fmt.Sprintf("$%d::%s", base+j+1, t))
		}
		placeholders = append(placeholders, "("+strings.Join(ph, ",")+")")
		args = append(args, s.TraceID, s.StartNs, s.EndNs, s.RootTsMs, s.E2E())
	}
	b.WriteString(fmt.Sprintf(upsertSummarySQL, strings.Join(placeholders, ",")))
	tag, err := tx.Exec(ctx, b.String(), args...)
	if err != nil {
		return 0, fmt.Errorf("upsert summary: %w", err)
	}
	return tag.RowsAffected(), nil
}

// WriteBatch 在同一事务里写 span + summary（生产写入路径的等价形态）。
// 返回本批产生的 summary 行数。
func WriteBatch(ctx context.Context, tx pgx.Tx, spans []model.Span) (int64, error) {
	if err := InsertSpans(ctx, tx, spans); err != nil {
		return 0, err
	}
	return UpsertSummaries(ctx, tx, model.Merge(spans))
}
