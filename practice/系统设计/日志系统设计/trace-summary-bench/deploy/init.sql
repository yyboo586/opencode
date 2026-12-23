-- trace-summary-bench 初始化：只建实验库，不建表（表由 schema/ 脚本建）
-- 兼容模式 PG 与现网 rb_log 一致（datcompatibility=PG，空串不是 NULL）
CREATE DATABASE trace_bench WITH ENCODING = 'UTF8' DBCOMPATIBILITY = 'PG';
