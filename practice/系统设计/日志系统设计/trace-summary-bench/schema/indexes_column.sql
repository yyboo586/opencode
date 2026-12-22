-- 列存索引重建：列存只支持 LOCAL 索引；PK/UNIQUE 必须 ALTER TABLE ADD（psort 不支持唯一）
ALTER TABLE __S__.rb_trace ADD PRIMARY KEY (id, timestamp);
ALTER TABLE __S__.rb_trace ADD CONSTRAINT idx_span_id UNIQUE (span_id, timestamp);
CREATE INDEX idx_trace_id ON __S__.rb_trace (trace_id) LOCAL;
CREATE INDEX idx_status_time ON __S__.rb_trace (status, timestamp) LOCAL;
