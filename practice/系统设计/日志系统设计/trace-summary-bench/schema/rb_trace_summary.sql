CREATE SCHEMA IF NOT EXISTS s;
CREATE TABLE s.rb_trace_summary (
  trace_id   VARCHAR(36) PRIMARY KEY,
  start_ns   BIGINT NOT NULL,
  end_ns     BIGINT NOT NULL,
  root_ts_ms BIGINT NULL,
  e2e_ns     BIGINT NOT NULL
);
CREATE INDEX idx_summary_root_ts ON s.rb_trace_summary (root_ts_ms);
CREATE INDEX idx_summary_end_ns ON s.rb_trace_summary (end_ns);
