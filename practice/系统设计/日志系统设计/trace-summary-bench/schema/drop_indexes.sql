-- 批量灌数前卸索引（行存 / 列存各一份）；灌完用 indexes_row.sql / indexes_column.sql 重建
-- 行存
ALTER TABLE r.rb_trace DROP CONSTRAINT rb_trace_pkey;
ALTER TABLE r.rb_trace DROP CONSTRAINT idx_span_id;
DROP INDEX r.idx_trace_id;
DROP INDEX r.idx_status_time;
-- 列存
ALTER TABLE c.rb_trace DROP CONSTRAINT rb_trace_pkey;
ALTER TABLE c.rb_trace DROP CONSTRAINT idx_span_id;
DROP INDEX c.idx_trace_id;
DROP INDEX c.idx_status_time;
