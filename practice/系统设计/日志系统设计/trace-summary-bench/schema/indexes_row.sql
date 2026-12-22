-- 行存索引重建（批量灌数后执行；与 schema/rb_trace_row.sql 建表内联索引一致）
ALTER TABLE __S__.rb_trace ADD PRIMARY KEY (id, timestamp);
ALTER TABLE __S__.rb_trace ADD CONSTRAINT idx_span_id UNIQUE (span_id, timestamp);
CREATE INDEX idx_trace_id ON __S__.rb_trace (trace_id);
CREATE INDEX idx_status_time ON __S__.rb_trace (status, timestamp);
