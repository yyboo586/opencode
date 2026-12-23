-- D1 数据集对账（只读）：summary 是否等于全 span 聚合、行数是否符合预期
-- 用法：gsql -d trace_bench -p 5432 -f schema/check_d1.sql（或 stdin 管道）

-- 1) 行数
SELECT 'r_spans' k, count(*) v FROM r.rb_trace
UNION ALL SELECT 'r_traces', count(*) FROM r.rb_trace WHERE parent_span_id = ''
UNION ALL SELECT 'c_spans', count(*) FROM c.rb_trace
UNION ALL SELECT 'summary', count(*) FROM s.rb_trace_summary;

-- 2) 抽样 1000 条：summary 的 start/end/e2e 必须等于全 span 的 min/max
WITH sam AS (SELECT trace_id FROM s.rb_trace_summary ORDER BY md5(trace_id) LIMIT 1000),
agg AS (
  SELECT t.trace_id, min(t.start_time_unix_nano) st, max(t.end_time_unix_nano) en
  FROM r.rb_trace t JOIN sam ON sam.trace_id = t.trace_id
  GROUP BY t.trace_id)
SELECT count(*) AS e2e_mismatch
FROM sam JOIN s.rb_trace_summary m USING (trace_id) JOIN agg a USING (trace_id)
WHERE m.start_ns <> a.st OR m.end_ns <> a.en OR m.e2e_ns <> a.en - a.st;

-- 3) root_ts_ms 必须等于根 span 的 timestamp
WITH sam AS (SELECT trace_id FROM s.rb_trace_summary ORDER BY md5(trace_id) LIMIT 1000)
SELECT count(*) AS root_mismatch
FROM sam JOIN s.rb_trace_summary m USING (trace_id)
WHERE m.root_ts_ms IS DISTINCT FROM (
  SELECT max(timestamp) FROM r.rb_trace x
  WHERE x.trace_id = m.trace_id AND x.parent_span_id = '');

-- 4) R/C 同源数据抽样一致（按 id 取 1000 条）
SELECT count(*) AS rc_mismatch FROM (
  SELECT id, trace_id, span_id, start_time_unix_nano, end_time_unix_nano
  FROM r.rb_trace WHERE id % 15000 = 0 AND id <= 15000000
  EXCEPT
  SELECT id, trace_id, span_id, start_time_unix_nano, end_time_unix_nano
  FROM c.rb_trace WHERE id % 15000 = 0 AND id <= 15000000) d;
