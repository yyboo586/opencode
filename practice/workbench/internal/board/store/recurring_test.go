package store_test

import (
	"context"
	"testing"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
	"workbench/internal/board/testdb"
)

func boolp(v bool) *bool { return &v }

// 长期任务没有"完成"：最后一项勾上后父任务仍留在进行中，成果进已完成分组。
func TestUpdateSubtask_长期任务最后一项完成后父任务留在进行中(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Status: str(store.StatusDoing), Recurring: boolp(true)})
	a := testdb.MustSub(t, st, parent.ID, "处理 Nacos logrotate")
	b := testdb.MustSub(t, st, parent.ID, "清理磁盘")

	testdb.MustSetSub(t, st, a.ID, true)
	testdb.MustSetSub(t, st, b.ID, true)

	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if tasks[0].Status != store.StatusDoing {
		t.Errorf("父 status = %q; want doing（长期任务不自动完成）", tasks[0].Status)
	}
	if tasks[0].DoneAt != nil {
		t.Errorf("父 done_at = %v; want nil", tasks[0].DoneAt)
	}
	if !tasks[0].Recurring {
		t.Error("recurring = false; want true")
	}

	_, groups, err := st.ListBoard(ctx)
	if err != nil {
		t.Fatalf("ListBoard 返回错误: %v", err)
	}
	if len(groups) != 1 {
		t.Fatalf("分组数 = %d; want 1", len(groups))
	}
	if groups[0].Title != "日常运维" || len(groups[0].Subtasks) != 2 {
		t.Errorf("分组 = %+v; want 日常运维/2 项", groups[0])
	}
	if groups[0].DoneDay != "2026-10-23" {
		t.Errorf("分组 done_day = %q; want 2026-10-23", groups[0].DoneDay)
	}
}

// 长期任务取消勾选：子项回到父卡，父任务状态不变（它本来就在进行中）。
func TestUpdateSubtask_长期任务取消勾选父任务状态不变(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Status: str(store.StatusDoing), Recurring: boolp(true)})
	sub := testdb.MustSub(t, st, parent.ID, "唯一一件事")
	testdb.MustSetSub(t, st, sub.ID, true)

	testdb.MustSetSub(t, st, sub.ID, false)

	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if tasks[0].Status != store.StatusDoing || tasks[0].DoneAt != nil {
		t.Errorf("父 status/done_at = %q/%v; want doing/nil", tasks[0].Status, tasks[0].DoneAt)
	}
	_, groups, err := st.ListBoard(ctx)
	if err != nil {
		t.Fatalf("ListBoard 返回错误: %v", err)
	}
	if len(groups) != 0 {
		t.Errorf("分组数 = %d; want 0（子项已回到父卡）", len(groups))
	}
}

func TestListBoard_按父任务分组已完成子项(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()

	parentA := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parentA.ID, store.Patch{Recurring: boolp(true)})
	a1 := testdb.MustSub(t, st, parentA.ID, "A1")
	testdb.MustSub(t, st, parentA.ID, "A2")
	a3 := testdb.MustSub(t, st, parentA.ID, "A3")

	parentB := testdb.MustCreate(t, st, "成都银行 测试服务器部署")
	b1 := testdb.MustSub(t, st, parentB.ID, "B1")
	testdb.MustSub(t, st, parentB.ID, "B2")

	// 父任务 C 已完成，它的子项应留在自己的完成卡里，不生成分组。
	parentC := testdb.MustCreate(t, st, "已经收尾的事")
	c1 := testdb.MustSub(t, st, parentC.ID, "C1")

	testdb.MustSetSub(t, st, a1.ID, true)
	testdb.MustSetSub(t, st, a3.ID, true)
	testdb.MustSetSub(t, st, b1.ID, true)
	testdb.MustSetSub(t, st, c1.ID, true)

	tasks, groups, err := st.ListBoard(ctx)
	if err != nil {
		t.Fatalf("ListBoard 返回错误: %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("任务数 = %d; want 3", len(tasks))
	}
	if len(groups) != 2 {
		t.Fatalf("分组数 = %d; want 2（C 已完成不分组）", len(groups))
	}

	byTitle := make(map[string]store.DoneGroup, len(groups))
	for _, g := range groups {
		byTitle[g.Title] = g
	}
	a, ok := byTitle["日常运维"]
	if !ok {
		t.Fatal("缺少日常运维分组")
	}
	if len(a.Subtasks) != 2 || a.Subtasks[0].Title != "A3" || a.Subtasks[1].Title != "A1" {
		t.Errorf("日常运维分组子项 = %v; want [A3 A1]（完成时间倒序，同刻按 id 倒序）", subTitles(a.Subtasks))
	}
	if a.ParentID != parentA.ID || a.DoneDay != "2026-10-23" {
		t.Errorf("分组 parent_id/done_day = %d/%q; want %d/2026-10-23", a.ParentID, a.DoneDay, parentA.ID)
	}
	b, ok := byTitle["成都银行 测试服务器部署"]
	if !ok {
		t.Fatal("缺少成都银行分组")
	}
	if len(b.Subtasks) != 1 || b.Subtasks[0].Title != "B1" {
		t.Errorf("成都银行分组子项 = %v; want [B1]", subTitles(b.Subtasks))
	}
	if _, ok := byTitle["已经收尾的事"]; ok {
		t.Error("已完成父任务不应生成分组")
	}
}

func TestListBoard_没有已完成子项不生成分组(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "全是待办")
	testdb.MustSub(t, st, parent.ID, "还没做")

	_, groups, err := st.ListBoard(ctx)
	if err != nil {
		t.Fatalf("ListBoard 返回错误: %v", err)
	}
	if len(groups) != 0 {
		t.Errorf("分组数 = %d; want 0", len(groups))
	}
}

func TestUpdateTask_切换长期标记(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	task := testdb.MustCreate(t, st, "日常运维")

	on := testdb.MustUpdate(t, st, task.ID, store.Patch{Recurring: boolp(true)})
	if !on.Recurring {
		t.Error("recurring = false; want true")
	}
	off := testdb.MustUpdate(t, st, task.ID, store.Patch{Recurring: boolp(false)})
	if off.Recurring {
		t.Error("recurring = true; want false")
	}
}

// 子项勾选算父任务有进展：否则长期任务会一直"没动"，3 天后误报红色。
func TestUpdateSubtask_子项完成刷新父任务updated_at(t *testing.T) {
	c, now := mutableClock(today10AMMS)
	st := testdb.NewWith(t, c)
	parent := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Recurring: boolp(true)})
	sub := testdb.MustSub(t, st, parent.ID, "处理 Nacos logrotate")
	testdb.MustSub(t, st, parent.ID, "还没做")

	*now = today10AMMS + 3600*1000
	testdb.MustSetSub(t, st, sub.ID, true)

	tasks, err := st.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if tasks[0].UpdatedAt != *now {
		t.Errorf("父 updated_at = %d; want %d（子项完成算进展）", tasks[0].UpdatedAt, *now)
	}
}

func TestCreateSubtask_刷新父任务updated_at(t *testing.T) {
	c, now := mutableClock(today10AMMS)
	st := testdb.NewWith(t, c)
	parent := testdb.MustCreate(t, st, "日常运维")

	*now = today10AMMS + 60_000
	testdb.MustSub(t, st, parent.ID, "新冒出来一条")

	tasks, err := st.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if tasks[0].UpdatedAt != *now {
		t.Errorf("父 updated_at = %d; want %d（新增子项算进展）", tasks[0].UpdatedAt, *now)
	}
}

// 长期任务没有待办子项时，明天没有要做的事：不进"明日待处理"，
// 但今天完成的子项仍要进"今日工作内容"。
func TestDayReport_长期任务无待办子项不进明日待处理(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Recurring: boolp(true)})
	sub := testdb.MustSub(t, st, parent.ID, "处理 Nacos logrotate")
	testdb.MustSetSub(t, st, sub.ID, true)

	rep, err := st.DayReport(ctx, "", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if len(rep.Done) != 1 || rep.Done[0].Title != "日常运维" {
		t.Fatalf("今日完成 = %+v; want 单条日常运维", rep.Done)
	}
	if len(rep.Done[0].Subs) != 1 || rep.Done[0].Subs[0] != "处理 Nacos logrotate" {
		t.Errorf("今日完成子项 = %v; want [处理 Nacos logrotate]", rep.Done[0].Subs)
	}
	if len(rep.Pending) != 0 {
		t.Errorf("明日待处理 = %+v; want 空（没有待办子项）", rep.Pending)
	}

	const wantBody = `10/23 周五
【今日工作内容】
1. 日常运维
   1. 处理 Nacos logrotate

【明日待处理】`
	if rep.Body != wantBody {
		t.Errorf("body =\n%s\nwant\n%s", rep.Body, wantBody)
	}
}

// 长期任务还有待办子项时照常进"明日待处理"，但进度文案是"待办 N"，
// 不写历史累计的 (已完成/总数)。
func TestDayReport_长期任务有未完成子项进明日待处理(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "日常运维")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Recurring: boolp(true)})
	done := testdb.MustSub(t, st, parent.ID, "已完成的一条")
	pending := testdb.MustSub(t, st, parent.ID, "还没做的一条")
	testdb.MustSetSub(t, st, done.ID, true)

	rep, err := st.DayReport(ctx, "", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if len(rep.Pending) != 1 || rep.Pending[0].Title != "日常运维（待办 1）" {
		t.Fatalf("明日待处理 = %+v; want [日常运维（待办 1）]", rep.Pending)
	}
	if len(rep.Pending[0].Subs) != 1 || rep.Pending[0].Subs[0] != pending.Title {
		t.Errorf("明日待处理子项 = %v; want [%s]", rep.Pending[0].Subs, pending.Title)
	}
	if len(rep.Done) != 1 || len(rep.Done[0].Subs) != 1 || rep.Done[0].Subs[0] != done.Title {
		t.Errorf("今日完成 = %+v; want 父行 + 今日完成子项", rep.Done)
	}
}

func subTitles(subs []store.Subtask) []string {
	out := make([]string, len(subs))
	for i, sub := range subs {
		out[i] = sub.Title
	}
	return out
}
