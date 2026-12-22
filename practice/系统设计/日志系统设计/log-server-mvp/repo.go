// Package main — log-server-mvp：日志服务最小可用版本（版本化压测用）。
//
// 版本矩阵（同一份客户端 rblogclient 打所有版本）：
//
//	V1: -mode single  → 逐条 INSERT + 单 consumer（基线，~250/s）
//	V2: -mode batch   → 批量 UpsertBatch + 单 consumer（~1700/s）
//	V3: -mode batch -consumers N → 批量 + N consumer 并行（~4900/s @ N=4）
//
// 契约对齐 rblogserver：POST /save/log/v2，JSON camelCase，Stream 满 503，2xx 成功。
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"benchmark/executor"
)

// LogEvent 与 rblogclient.LogEvent 同构（HTTP JSON 契约，camelCase）。
type LogEvent struct {
	Id         int64          `json:"id,omitempty"`
	Timestamp  int64          `json:"timestamp,omitempty"`
	TenantId   string         `json:"tenantId,omitempty"`
	UserId     string         `json:"userId,omitempty"`
	TraceId    string         `json:"traceId,omitempty"`
	SpanId     string         `json:"spanId,omitempty"`
	Name       string         `json:"name,omitempty"`
	Level      int            `json:"level,omitempty"`
	Message    string         `json:"message,omitempty"`
	Content    map[string]any `json:"content,omitempty"`
	ResourceId string         `json:"resourceId,omitempty"`
}

// repo 抽象 DB 写入路径：V1 逐条 INSERT，V2/V3 批量 UpsertBatch。
type repo struct {
	exec *executor.Executor
	mode string // "single" | "batch"
}

// rb_log_event upsert 列（含冲突键 id）。openGauss 必须带 valueTypes（MERGE USING 推断不出列类型）。
var upsertColumns = []string{
	"id", "timestamp", "tenant_id", "user_id", "trace_id", "span_id",
	"name", "level", "message", "content", "resource_id",
}

var upsertValueTypes = []string{
	"BIGINT", "BIGINT", "VARCHAR(64)", "VARCHAR(64)", "VARCHAR(36)", "VARCHAR(36)",
	"VARCHAR(128)", "SMALLINT", "TEXT", "jsonb", "VARCHAR(128)",
}

// newRepo 创建 repo 并确保表存在（幂等建表，带 UNIQUE(id) 供批量 upsert 冲突分辨）。
func newRepo(driver, dsn string, mode string) (*repo, error) {
	exec, err := executor.NewFromDriver(driver, dsn, 50, 10, 30*time.Minute, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect db: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = exec.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS rb_log_event (
		id                BIGINT       NOT NULL,
		timestamp         BIGINT       NOT NULL,
		tenant_id         VARCHAR(64)  NOT NULL DEFAULT '',
		user_id           VARCHAR(64)  NOT NULL DEFAULT '',
		trace_id          VARCHAR(36)  NOT NULL DEFAULT '',
		span_id           VARCHAR(36)  NOT NULL DEFAULT '',
		name              VARCHAR(128) NOT NULL DEFAULT '',
		level             SMALLINT     NOT NULL DEFAULT 1,
		message           TEXT         NOT NULL,
		content           jsonb        NOT NULL,
		resource_id       VARCHAR(128) NOT NULL DEFAULT '',
		PRIMARY KEY (id, timestamp),
		CONSTRAINT uq_log_event_id UNIQUE (id)
	)`)
	if err != nil {
		exec.Close()
		return nil, fmt.Errorf("create table: %w", err)
	}
	return &repo{exec: exec, mode: mode}, nil
}

// insert 单条写入（V1 模式）。
func (r *repo) insert(ctx context.Context, e *LogEvent) error {
	content, _ := json.Marshal(e.Content)
	_, err := r.exec.ExecContext(ctx,
		`INSERT INTO rb_log_event (id, timestamp, tenant_id, user_id, trace_id, span_id, name, level, message, content, resource_id) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		e.Id, e.Timestamp, e.TenantId, e.UserId, e.TraceId, e.SpanId,
		e.Name, e.Level, e.Message, string(content), e.ResourceId,
	)
	if err != nil && r.exec.IsDuplicateKey(err) {
		return nil // 幂等跳过（重复 id）
	}
	return err
}

// upsertBatch 批量写入（V2/V3 模式）：单条 SQL 处理多行，COALESCE 幂等。
// 23505/40P01（跨 consumer 重复 id 并发/死锁）降级逐条，单行 MERGE 天然不死锁。
func (r *repo) upsertBatch(ctx context.Context, events []*LogEvent) error {
	rows := make([][]interface{}, 0, len(events))
	for _, e := range events {
		content, _ := json.Marshal(e.Content)
		rows = append(rows, []interface{}{
			e.Id, e.Timestamp, e.TenantId, e.UserId, e.TraceId, e.SpanId,
			e.Name, e.Level, e.Message, string(content), e.ResourceId,
		})
	}
	_, err := r.exec.UpsertBatch(ctx, "rb_log_event", upsertColumns, rows, "id", upsertValueTypes)
	if err != nil && (isDup(err) || isDeadlock(err)) {
		for _, e := range events {
			if perErr := r.upsertBatch(ctx, []*LogEvent{e}); perErr != nil && !isDup(perErr) && !isDeadlock(perErr) {
				return perErr
			}
		}
		return nil
	}
	return err
}

// write 按模式分发写入。
func (r *repo) write(ctx context.Context, events []*LogEvent) error {
	if r.mode == "single" {
		for _, e := range events {
			if err := r.insert(ctx, e); err != nil {
				return err
			}
		}
		return nil
	}
	return r.upsertBatch(ctx, events)
}

// close 关闭 DB 连接。
func (r *repo) close() { r.exec.Close() }

// count 返回 rb_log_event 行数（压测对账用）。
func (r *repo) count(ctx context.Context) (int64, error) {
	n, err := r.exec.QueryBuilder(ctx).From("rb_log_event").Count()
	return int64(n), err
}

// truncate 清空表（压测基线用）。
func (r *repo) truncate(ctx context.Context) error {
	_, err := r.exec.ExecContext(ctx, "TRUNCATE rb_log_event")
	return err
}

// isDup 判断唯一键冲突（openGauss 23505 / MySQL 1062）。
func isDup(err error) bool {
	return err != nil && (contains(err.Error(), "23505") || contains(err.Error(), "1062"))
}

// isDeadlock 判断死锁（openGauss 40P01 / MySQL 1213）。
func isDeadlock(err error) bool {
	return err != nil && (contains(err.Error(), "40P01") || contains(err.Error(), "deadlock") || contains(err.Error(), "1213"))
}

func contains(s, sub string) bool { return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0) }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

var _ = sql.ErrNoRows // 保持 database/sql 依赖（executor 返回类型）
