-- 删除项目字段。
--
-- 背景：日报不带项目名，所以标题必须自解释；一旦标题自解释，项目名就必然出现在标题里，
-- 卡片上的 chip 就成了同一句话说两遍。而项目本身不参与日报、筛选、分组，只是一个
-- 纯装饰字段。详见 docs/design.md §10「被否方案」。
--
-- 删列前先把项目名并入标题（标题已包含项目名的不重复加），保证信息不丢。
-- 整个块幂等：列不存在就什么都不做，迁移重跑安全。
do $$
begin
    if exists (select 1 from information_schema.columns
               where table_name = 'task' and column_name = 'project') then
        update task
           set title = project || ' ' || title
         where project <> ''
           and parent_id is null
           and position(lower(project) in lower(title)) = 0;

        alter table task drop column project;
    end if;
end $$;
