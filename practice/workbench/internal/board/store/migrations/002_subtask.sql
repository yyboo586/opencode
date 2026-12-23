-- 两层任务：父任务 parent_id 为空，子任务 parent_id 指向父任务。
--
-- 幂等写法是刻意的：即便 schema_migration 记录丢失、本文件被重跑，
-- 也不会卡在 "column already exists" 上导致服务起不来。
alter table task
    add column if not exists parent_id bigint references task(id) on delete cascade;

create index if not exists task_parent_idx on task (parent_id, sort_key);

-- 子任务只有"未完成/完成"两种状态，不允许 doing。
-- 这是数据库层的不变式，API 层也用 done 布尔值把它挡在前面。
alter table task drop constraint if exists task_subtask_status_chk;
alter table task
    add constraint task_subtask_status_chk
        check (parent_id is null or status <> 'doing');
