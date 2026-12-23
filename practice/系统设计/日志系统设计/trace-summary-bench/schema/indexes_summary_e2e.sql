CREATE INDEX idx_summary_e2e ON s.rb_trace_summary (e2e_ns DESC);
CREATE INDEX idx_summary_e2e2 ON s.rb_trace_summary (e2e_ns DESC, start_ns ASC);
