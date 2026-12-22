-- 长期任务：子项全部完成后父任务不自动进入已完成，由用户手动收尾。
--
-- 只有父任务能标记；子项标记由 check 约束挡住。老任务默认 false，行为不变。
alter table task
    add column if not exists recurring boolean not null default false;

alter table task drop constraint if exists task_subtask_recurring_chk;
alter table task
    add constraint task_subtask_recurring_chk
        check (parent_id is null or recurring = false);
