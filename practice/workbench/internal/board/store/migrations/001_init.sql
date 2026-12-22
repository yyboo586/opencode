-- 时间统一存 UTC epoch 毫秒（bigint），库里不出现 timestamptz：
--   时区换算全部在 internal/clock 完成，DB 不承担任何日历语义。
--   created_at / updated_at / done_at 由 Go 写入，故意不设 DB 默认值——
--   一旦有 default now()，就有第二个时钟源，测试无法冻结，"UTC" 约束也会被静默绕过。
--
-- 本文件必须保持幂等（create ... if not exists）：老库第一次接上迁移机制时
-- schema_migration 表还不存在，001 会被重跑一遍。
create table if not exists task (
    id         bigserial primary key,
    title      text             not null,
    status     text             not null default 'todo'
                                check (status in ('todo', 'doing', 'done')),
    project    text             not null default '',
    sort_key   double precision not null default 0,
    created_at bigint           not null,
    updated_at bigint           not null,
    done_at    bigint
);

create index if not exists task_status_sort_idx on task (status, sort_key);
create index if not exists task_done_at_idx on task (done_at);

-- day 是"上海日历日"这个逻辑键，不是时间戳，因此保留 date 类型（psql 里可读）。
create table if not exists daily_log (
    day        date primary key,
    body       text   not null,
    updated_at bigint not null
);
