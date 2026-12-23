package store_test

import (
	"context"
	"errors"
	"testing"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
	"workbench/internal/board/testdb"
)

// 2026-10-23 是周五；以下时间都是上海当地时刻对应的 UTC 毫秒。
const (
	todayStartMS  = int64(1792684800000) // 2026-10-23T00:00+08:00
	today10AMMS   = int64(1792720800000) // 2026-10-23T10:00+08:00
	yesterday10MS = int64(1792634400000) // 2026-10-22T10:00+08:00
)

func str(v string) *string   { return &v }
func f64(v float64) *float64 { return &v }

// mutableClock 让用例在同一个 Store 上推进时间。
func mutableClock(start int64) (*clock.Clock, *int64) {
	now := start
	return clock.NewFunc(func() int64 { return now }), &now
}

func TestCreateTask_进入待办顶部(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	ctx := context.Background()

	first, err := st.CreateTask(ctx, "  整理 DDL 文档  ")
	if err != nil {
		t.Fatalf("CreateTask 返回错误: %v", err)
	}
	if first.Status != store.StatusTodo {
		t.Errorf("status = %q; want %q", first.Status, store.StatusTodo)
	}
	if first.Title != "整理 DDL 文档" {
		t.Errorf("title = %q; want 去掉首尾空格", first.Title)
	}
	if first.CreatedAt != now || first.UpdatedAt != now {
		t.Errorf("created_at/updated_at = %d/%d; want %d", first.CreatedAt, first.UpdatedAt, now)
	}
	if first.CreatedDay != "2026-10-23" {
		t.Errorf("created_day = %q; want 2026-10-23", first.CreatedDay)
	}
	if first.DoneAt != nil {
		t.Errorf("done_at = %v; want nil", *first.DoneAt)
	}
	if first.SortKey != -1 {
		t.Errorf("首个任务 sort_key = %v; want -1", first.SortKey)
	}

	second, err := st.CreateTask(ctx, "第二件")
	if err != nil {
		t.Fatalf("CreateTask 返回错误: %v", err)
	}
	if second.SortKey != -2 {
		t.Errorf("第二个任务 sort_key = %v; want -2（排在第一个上面）", second.SortKey)
	}
}

func TestCreateTask_拒绝空标题(t *testing.T) {
	st := testdb.New(t)
	for _, title := range []string{"", "   ", "\t\n"} {
		t.Run(title, func(t *testing.T) {
			if _, err := st.CreateTask(context.Background(), title); !errors.Is(err, store.ErrEmptyTitle) {
				t.Errorf("err = %v; want ErrEmptyTitle", err)
			}
		})
	}
}

func TestUpdateTask_进入已完成写入完成时间(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	task := testdb.MustCreate(t, st, "处理 Nacos logrotate")
	now = today10AMMS + 3600*1000 // 推进一小时

	done := testdb.MustUpdate(t, st, task.ID, store.Patch{Status: str(store.StatusDone)})
	if done.Status != store.StatusDone {
		t.Errorf("status = %q; want done", done.Status)
	}
	if done.DoneAt == nil || *done.DoneAt != now {
		t.Errorf("done_at = %v; want %d", done.DoneAt, now)
	}
	if done.UpdatedAt != now {
		t.Errorf("updated_at = %d; want %d", done.UpdatedAt, now)
	}
	if done.DoneDay != "2026-10-23" {
		t.Errorf("done_day = %q; want 2026-10-23", done.DoneDay)
	}
}

// 这是这类应用最常见的数据脏点：拖回进行中后 done_at 没清，
// 任务会永远挂在"今天完成"里，第二天日报重复出现。
func TestUpdateTask_撤出已完成清空完成时间(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	task := testdb.MustCreate(t, st, "误标完成的任务")
	testdb.MustUpdate(t, st, task.ID, store.Patch{Status: str(store.StatusDone)})
	now += 1000

	back := testdb.MustUpdate(t, st, task.ID, store.Patch{Status: str(store.StatusDoing)})
	if back.Status != store.StatusDoing {
		t.Errorf("status = %q; want doing", back.Status)
	}
	if back.DoneAt != nil {
		t.Errorf("done_at = %d; want nil（撤出已完成必须清空）", *back.DoneAt)
	}
	if back.DoneDay != "" {
		t.Errorf("done_day = %q; want 空", back.DoneDay)
	}
}

func TestUpdateTask_重复设完成保留原完成时间(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	task := testdb.MustCreate(t, st, "已经做完的事")
	first := testdb.MustUpdate(t, st, task.ID, store.Patch{Status: str(store.StatusDone)})
	firstDoneAt := *first.DoneAt

	now += 7200 * 1000
	again := testdb.MustUpdate(t, st, task.ID, store.Patch{Status: str(store.StatusDone)})
	if again.DoneAt == nil || *again.DoneAt != firstDoneAt {
		t.Errorf("done_at = %v; want 保持 %d", again.DoneAt, firstDoneAt)
	}
	if again.UpdatedAt != now {
		t.Errorf("updated_at = %d; want %d", again.UpdatedAt, now)
	}
}

func TestUpdateTask_拒绝非法输入(t *testing.T) {
	st := testdb.New(t)
	ctx := context.Background()
	task := testdb.MustCreate(t, st, "样例")

	t.Run("空标题", func(t *testing.T) {
		if _, err := st.UpdateTask(ctx, task.ID, store.Patch{Title: str("  ")}); !errors.Is(err, store.ErrEmptyTitle) {
			t.Errorf("err = %v; want ErrEmptyTitle", err)
		}
	})
	t.Run("非法状态", func(t *testing.T) {
		if _, err := st.UpdateTask(ctx, task.ID, store.Patch{Status: str("archived")}); !errors.Is(err, store.ErrBadStatus) {
			t.Errorf("err = %v; want ErrBadStatus", err)
		}
	})
	t.Run("任务不存在", func(t *testing.T) {
		if _, err := st.UpdateTask(ctx, 999999, store.Patch{Title: str("x")}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("err = %v; want ErrNotFound", err)
		}
	})
	// 上一条失败时不能留下副作用。
	if got, err := st.ListTasks(ctx); err != nil || len(got) != 1 || got[0].Status != store.StatusTodo {
		t.Errorf("非法更新后数据被改动: tasks=%v err=%v", got, err)
	}
}

func TestUpdateTask_空补丁不写库(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	task := testdb.MustCreate(t, st, "不该被刷新")

	now += 60_000
	same, err := st.UpdateTask(context.Background(), task.ID, store.Patch{})
	if err != nil {
		t.Fatalf("UpdateTask 返回错误: %v", err)
	}
	if same.UpdatedAt != task.UpdatedAt {
		t.Errorf("updated_at = %d; want 保持 %d（空补丁不应写库）", same.UpdatedAt, task.UpdatedAt)
	}
}

func TestListTasks_按列排序(t *testing.T) {
	now := today10AMMS
	st := testdb.NewWith(t, clock.NewFunc(func() int64 { return now }))
	ctx := context.Background()

	todoFirst := testdb.MustCreate(t, st, "待办-先建")
	todoSecond := testdb.MustCreate(t, st, "待办-后建")
	doing := testdb.MustCreate(t, st, "进行中")
	doneFirst := testdb.MustCreate(t, st, "完成-早")
	doneSecond := testdb.MustCreate(t, st, "完成-晚")

	testdb.MustUpdate(t, st, doing.ID, store.Patch{Status: str(store.StatusDoing)})

	now += 1000
	testdb.MustUpdate(t, st, doneFirst.ID, store.Patch{Status: str(store.StatusDone)})
	now += 1000
	testdb.MustUpdate(t, st, doneSecond.ID, store.Patch{Status: str(store.StatusDone)})

	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	got := make([]string, len(tasks))
	for i, task := range tasks {
		got[i] = task.Title
	}
	// 待办按 sort_key 升序：后建的插在顶部；然后进行中；最后已完成按完成时间倒序。
	want := []string{todoSecond.Title, todoFirst.Title, doing.Title, doneSecond.Title, doneFirst.Title}
	if len(got) != len(want) {
		t.Fatalf("条数 = %d; want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %q; want %q（整体顺序 %v）", i, got[i], want[i], got)
		}
	}
}

func TestDeleteTask_删除后不可见(t *testing.T) {
	st := testdb.New(t)
	ctx := context.Background()
	task := testdb.MustCreate(t, st, "删掉我")

	if err := st.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("DeleteTask 返回错误: %v", err)
	}
	if err := st.DeleteTask(ctx, task.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("重复删除 err = %v; want ErrNotFound", err)
	}
	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if len(tasks) != 0 {
		t.Errorf("删除后仍有 %d 条任务", len(tasks))
	}
}

func TestDayReport_只统计当天完成(t *testing.T) {
	c, now := mutableClock(yesterday10MS)
	st := testdb.NewWith(t, c)
	ctx := context.Background()

	yesterday := testdb.MustCreate(t, st, "昨天做完的")
	testdb.MustUpdate(t, st, yesterday.ID, store.Patch{Status: str(store.StatusDone)})

	*now = today10AMMS
	today := testdb.MustCreate(t, st, "今天做完的")
	testdb.MustUpdate(t, st, today.ID, store.Patch{Status: str(store.StatusDone)})
	testdb.MustCreate(t, st, "还欠着的")

	rep, err := st.DayReport(ctx, "2026-10-23", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if rep.Header != "10/23 周五" {
		t.Errorf("header = %q; want 10/23 周五", rep.Header)
	}
	if len(rep.Done) != 1 || rep.Done[0].Title != "今天做完的" {
		t.Errorf("done = %v; want [今天做完的]（昨天的不能出现）", rep.Done)
	}
	if len(rep.Pending) != 1 || rep.Pending[0].Title != "还欠着的" {
		t.Errorf("pending = %v; want [还欠着的]", rep.Pending)
	}

	wantBody := "10/23 周五\n【今日工作内容】\n1. 今天做完的\n\n【明日待处理】\n1. 还欠着的"
	if rep.Body != wantBody {
		t.Errorf("body =\n%s\nwant\n%s", rep.Body, wantBody)
	}
	if rep.Saved {
		t.Error("未保存过的日报 Saved 应为 false")
	}
}

func TestDayReport_进行中排在待办之前(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()

	testdb.MustCreate(t, st, "待办A")
	testdb.MustCreate(t, st, "待办B")
	doing := testdb.MustCreate(t, st, "进行中C")
	testdb.MustUpdate(t, st, doing.ID, store.Patch{Status: str(store.StatusDoing)})

	rep, err := st.DayReport(ctx, "", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	// 进行中永远排在待办前；待办内部按 sort_key（后建的在上）。
	want := []string{"进行中C", "待办B", "待办A"}
	if len(rep.Pending) != len(want) {
		t.Fatalf("pending = %v; want %v", rep.Pending, want)
	}
	for i := range want {
		if rep.Pending[i].Title != want[i] {
			t.Errorf("pending[%d] = %q; want %q", i, rep.Pending[i].Title, want[i])
		}
	}
	if rep.Day != "2026-10-23" {
		t.Errorf("day = %q; want 今天", rep.Day)
	}
}

func TestDayReport_已保存的正文优先(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	testdb.MustCreate(t, st, "自动生成里的事")

	const manual = "10/23 周五\n【今日工作内容】\n1. 手工写的一条\n【明日待处理】\n1. 手工写的待办"
	if err := st.SaveDaily(ctx, "2026-10-23", manual); err != nil {
		t.Fatalf("SaveDaily 返回错误: %v", err)
	}

	saved, err := st.DayReport(ctx, "2026-10-23", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if !saved.Saved {
		t.Error("Saved = false; want true")
	}
	if saved.Body != manual {
		t.Errorf("body = %q; want 保存版", saved.Body)
	}

	fresh, err := st.DayReport(ctx, "2026-10-23", true)
	if err != nil {
		t.Fatalf("DayReport(fresh) 返回错误: %v", err)
	}
	if fresh.Saved {
		t.Error("fresh 重新生成时 Saved 应为 false")
	}
	if fresh.Body == manual {
		t.Error("fresh = true 仍返回保存版")
	}
	if len(fresh.Pending) != 1 || fresh.Pending[0].Title != "自动生成里的事" {
		t.Errorf("pending = %v; want [自动生成里的事]", fresh.Pending)
	}
}

func TestSaveDaily_拒绝非法日期(t *testing.T) {
	st := testdb.New(t)
	if err := st.SaveDaily(context.Background(), "2026-13-99", "x"); err == nil {
		t.Error("非法日期未返回错误")
	}
}

func TestSaveDaily_同一天覆盖(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()

	for _, body := range []string{"第一版", "第二版"} {
		if err := st.SaveDaily(ctx, "2026-10-23", body); err != nil {
			t.Fatalf("SaveDaily 返回错误: %v", err)
		}
	}
	body, found, err := st.GetDaily(ctx, "2026-10-23")
	if err != nil {
		t.Fatalf("GetDaily 返回错误: %v", err)
	}
	if !found {
		t.Fatal("found = false; want true")
	}
	if body != "第二版" {
		t.Errorf("body = %q; want 第二版", body)
	}
}
