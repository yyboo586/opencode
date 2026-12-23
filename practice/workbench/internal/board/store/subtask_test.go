package store_test

import (
	"context"
	"errors"
	"testing"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
	"workbench/internal/board/testdb"
)

func TestCreateSubtask_追加到末尾(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "成都银行 测试服务器部署")

	first := testdb.MustSub(t, st, parent.ID, "服务支持 Nacos 开启鉴权")
	second := testdb.MustSub(t, st, parent.ID, "整理 DDL 文档")

	if first.Done || second.Done {
		t.Error("新建子项应为未完成")
	}
	if first.ParentID != parent.ID || second.ParentID != parent.ID {
		t.Errorf("parent_id = %d/%d; want %d", first.ParentID, second.ParentID, parent.ID)
	}
	if second.SortKey <= first.SortKey {
		t.Errorf("第二个子项 sort_key = %v; want 大于 %v（追加到末尾）", second.SortKey, first.SortKey)
	}
	if first.CreatedAt != today10AMMS {
		t.Errorf("created_at = %d; want %d", first.CreatedAt, today10AMMS)
	}

	got, err := st.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if len(got) != 1 || len(got[0].Subtasks) != 2 {
		t.Fatalf("父任务子项数 = %d; want 2", len(got[0].Subtasks))
	}
	if got[0].Subtasks[0].Title != first.Title || got[0].Subtasks[1].Title != second.Title {
		t.Errorf("子项顺序 = [%q %q]; want [%q %q]",
			got[0].Subtasks[0].Title, got[0].Subtasks[1].Title, first.Title, second.Title)
	}
}

// 给已完成的任务加活，说明这件事又没完，父卡必须回到进行中。
func TestCreateSubtask_父已完成则回到进行中(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "已经收尾的事")
	testdb.MustUpdate(t, st, parent.ID, store.Patch{Status: str(store.StatusDone)})

	testdb.MustSub(t, st, parent.ID, "又冒出来一条")

	got, err := st.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if got[0].Status != store.StatusDoing {
		t.Errorf("status = %q; want doing（加子项后父任务回到进行中）", got[0].Status)
	}
	if got[0].DoneAt != nil {
		t.Errorf("done_at = %d; want nil", *got[0].DoneAt)
	}
}

func TestCreateSubtask_拒绝非法输入(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "父任务")
	ctx := context.Background()

	t.Run("空标题", func(t *testing.T) {
		if _, err := st.CreateSubtask(ctx, parent.ID, "   "); !errors.Is(err, store.ErrEmptyTitle) {
			t.Errorf("err = %v; want ErrEmptyTitle", err)
		}
	})
	t.Run("父任务不存在", func(t *testing.T) {
		if _, err := st.CreateSubtask(ctx, 999999, "x"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("err = %v; want ErrNotFound", err)
		}
	})
}

func TestUpdateSubtask_全部完成时父任务自动完成(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "两件事的容器")
	a := testdb.MustSub(t, st, parent.ID, "第一件")
	b := testdb.MustSub(t, st, parent.ID, "第二件")

	testdb.MustSetSub(t, st, a.ID, true)
	mid := testdb.MustUpdate(t, st, parent.ID, store.Patch{SortKey: f64(1)})
	if mid.Status != store.StatusTodo {
		t.Errorf("只完成一半时父 status = %q; want todo", mid.Status)
	}

	done := testdb.MustSetSub(t, st, b.ID, true)
	if !done.Done || done.DoneAt == nil || *done.DoneAt != today10AMMS {
		t.Errorf("子项 done/done_at = %v/%v; want true/%d", done.Done, done.DoneAt, today10AMMS)
	}

	after, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if after[0].Status != store.StatusDone {
		t.Errorf("父 status = %q; want done（最后一项勾上触发）", after[0].Status)
	}
	if after[0].DoneAt == nil || *after[0].DoneAt != today10AMMS {
		t.Errorf("父 done_at = %v; want %d", after[0].DoneAt, today10AMMS)
	}
}

func TestUpdateSubtask_取消勾选把父任务退回进行中(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "又发现没做完")
	sub := testdb.MustSub(t, st, parent.ID, "唯一一件事")
	testdb.MustSetSub(t, st, sub.ID, true)

	testdb.MustSetSub(t, st, sub.ID, false)

	got, err := st.ListTasks(context.Background())
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if got[0].Status != store.StatusDoing {
		t.Errorf("父 status = %q; want doing", got[0].Status)
	}
	if got[0].DoneAt != nil {
		t.Errorf("父 done_at = %v; want nil", *got[0].DoneAt)
	}
}

// 规则只在"状态发生变化"的那一刻生效，不是持续求值：
// 手工把父任务拖回进行中之后，不能因为子项已全完成又被推回去。
func TestUpdateSubtask_父任务手工拖回后不会被自动推回(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "还要收尾")
	sub := testdb.MustSub(t, st, parent.ID, "唯一一件事")
	testdb.MustSetSub(t, st, sub.ID, true)

	back := testdb.MustUpdate(t, st, parent.ID, store.Patch{Status: str(store.StatusDoing)})
	if back.Status != store.StatusDoing || back.DoneAt != nil {
		t.Fatalf("拖回后 status/done_at = %q/%v; want doing/nil", back.Status, back.DoneAt)
	}

	// 再读一次，确认没有任何东西把它推回已完成。
	again, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if again[0].Status != store.StatusDoing {
		t.Errorf("status = %q; want doing（不能持续求值）", again[0].Status)
	}

	// 取消勾选再勾上 = 新的一次事件，此时才应重新自动完成。
	testdb.MustSetSub(t, st, sub.ID, false)
	testdb.MustSetSub(t, st, sub.ID, true)
	final, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if final[0].Status != store.StatusDone {
		t.Errorf("status = %q; want done（重新触发了全部完成事件）", final[0].Status)
	}
}

func TestUpdateSubtask_改标题(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "父")
	sub := testdb.MustSub(t, st, parent.ID, "旧标题")

	got, err := st.UpdateSubtask(context.Background(), sub.ID,
		store.SubtaskPatch{Title: str("  新标题  ")})
	if err != nil {
		t.Fatalf("UpdateSubtask 返回错误: %v", err)
	}
	if got.Title != "新标题" {
		t.Errorf("title = %q; want 新标题", got.Title)
	}
	if got.Done {
		t.Error("改标题不应改变完成态")
	}
}

func TestUpdateSubtask_非法输入(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	parent := testdb.MustCreate(t, st, "父")
	sub := testdb.MustSub(t, st, parent.ID, "子")
	ctx := context.Background()

	t.Run("空标题", func(t *testing.T) {
		if _, err := st.UpdateSubtask(ctx, sub.ID, store.SubtaskPatch{Title: str(" ")}); !errors.Is(err, store.ErrEmptyTitle) {
			t.Errorf("err = %v; want ErrEmptyTitle", err)
		}
	})
	t.Run("不存在", func(t *testing.T) {
		done := true
		if _, err := st.UpdateSubtask(ctx, 999999, store.SubtaskPatch{Done: &done}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("err = %v; want ErrNotFound", err)
		}
	})
}

func TestDeleteSubtask(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "父")
	sub := testdb.MustSub(t, st, parent.ID, "子")

	if err := st.DeleteSubtask(ctx, sub.ID); err != nil {
		t.Fatalf("DeleteSubtask 返回错误: %v", err)
	}
	if err := st.DeleteSubtask(ctx, sub.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("重复删除 err = %v; want ErrNotFound", err)
	}

	got, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if len(got) != 1 || got[0].SubtaskTotal != 0 {
		t.Errorf("父任务子项数 = %d; want 0", got[0].SubtaskTotal)
	}
	if got[0].Status != store.StatusTodo {
		t.Errorf("父 status = %q; want todo（删除子项不触发状态变化）", got[0].Status)
	}
}

func TestDeleteTask_级联删除子项(t *testing.T) {
	st, db := testdb.NewWithDB(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "父")
	testdb.MustSub(t, st, parent.ID, "子1")
	testdb.MustSub(t, st, parent.ID, "子2")

	if err := st.DeleteTask(ctx, parent.ID); err != nil {
		t.Fatalf("DeleteTask 返回错误: %v", err)
	}

	var left int
	if err := db.QueryRowContext(ctx, `select count(*) from task`).Scan(&left); err != nil {
		t.Fatalf("统计残留失败: %v", err)
	}
	if left != 0 {
		t.Errorf("残留 %d 行; want 0（子项应随父任务级联删除）", left)
	}
}

// 父任务不能"完成"却又挂着未完成的子项，否则看板会撒谎。
func TestUpdateTask_父有未完成子项拒绝完成(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "还有活没干")
	finished := testdb.MustSub(t, st, parent.ID, "做完了")
	testdb.MustSub(t, st, parent.ID, "还没做")
	testdb.MustSetSub(t, st, finished.ID, true)

	_, err := st.UpdateTask(ctx, parent.ID, store.Patch{Status: str(store.StatusDone)})
	var pending *store.PendingSubtasksError
	if !errors.As(err, &pending) {
		t.Fatalf("err = %v; want PendingSubtasksError", err)
	}
	if pending.Count != 1 {
		t.Errorf("pending.Count = %d; want 1", pending.Count)
	}

	got, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	if got[0].Status != store.StatusTodo {
		t.Errorf("status = %q; want todo（拒绝后不能有副作用）", got[0].Status)
	}
}

func TestUpdateTask_带complete_subtasks一并收尾(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "决定收尾")
	testdb.MustSub(t, st, parent.ID, "做完了")
	testdb.MustSub(t, st, parent.ID, "不做了")

	got, err := st.UpdateTask(ctx, parent.ID, store.Patch{
		Status:           str(store.StatusDone),
		CompleteSubtasks: true,
	})
	if err != nil {
		t.Fatalf("UpdateTask 返回错误: %v", err)
	}
	if got.Status != store.StatusDone {
		t.Errorf("status = %q; want done", got.Status)
	}
	if got.SubtaskDone != 2 || got.SubtaskTotal != 2 {
		t.Errorf("子项进度 = %d/%d; want 2/2", got.SubtaskDone, got.SubtaskTotal)
	}

	// 两个子项的 done_at 都要写，否则日报里对不上。
	subs, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks 返回错误: %v", err)
	}
	for _, sub := range subs[0].Subtasks {
		if !sub.Done {
			t.Errorf("子项 %q 未完成", sub.Title)
		}
		if sub.DoneAt == nil {
			t.Errorf("子项 %q done_at 为空", sub.Title)
		}
	}
}

func TestDayReport_父任务未完成但子项完成(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "统一四仓日志管理")
	a := testdb.MustSub(t, st, parent.ID, "rblogserver 改用公共包")
	b := testdb.MustSub(t, st, parent.ID, "rbEdge 改用公共包")
	testdb.MustSub(t, st, parent.ID, "rbiotserver 改用公共包")

	testdb.MustSetSub(t, st, a.ID, true)
	testdb.MustSetSub(t, st, b.ID, true)

	rep, err := st.DayReport(ctx, "", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if len(rep.Done) != 1 {
		t.Fatalf("今日完成行数 = %d; want 1（只有父行）", len(rep.Done))
	}
	if rep.Done[0].Title != "统一四仓日志管理" {
		t.Errorf("今日完成标题 = %q", rep.Done[0].Title)
	}
	if len(rep.Done[0].Subs) != 2 {
		t.Errorf("今日完成子项 = %v; want 2 条", rep.Done[0].Subs)
	}
	if len(rep.Pending) != 1 || rep.Pending[0].Title != "统一四仓日志管理（2/3）" {
		t.Fatalf("待处理 = %+v; want 单行带 (2/3)", rep.Pending)
	}
	if len(rep.Pending[0].Subs) != 1 || rep.Pending[0].Subs[0] != "rbiotserver 改用公共包" {
		t.Errorf("待处理子项 = %v; want 只剩未完成那条", rep.Pending[0].Subs)
	}

	const wantBody = `10/23 周五
【今日工作内容】
1. 统一四仓日志管理
   1. rblogserver 改用公共包
   2. rbEdge 改用公共包

【明日待处理】
1. 统一四仓日志管理（2/3）
   1. rbiotserver 改用公共包`
	if rep.Body != wantBody {
		t.Errorf("body =\n%s\nwant\n%s", rep.Body, wantBody)
	}
}

func TestDayReport_父任务完成只写父行(t *testing.T) {
	st := testdb.NewWith(t, clock.NewFixed(today10AMMS))
	ctx := context.Background()
	parent := testdb.MustCreate(t, st, "成都银行 测试服务器部署")
	testdb.MustSetSub(t, st, testdb.MustSub(t, st, parent.ID, "服务支持 Nacos 开启鉴权").ID, true)
	testdb.MustSetSub(t, st, testdb.MustSub(t, st, parent.ID, "整理 DDL 文档").ID, true)

	rep, err := st.DayReport(ctx, "", false)
	if err != nil {
		t.Fatalf("DayReport 返回错误: %v", err)
	}
	if len(rep.Done) != 1 || rep.Done[0].Title != "成都银行 测试服务器部署" {
		t.Fatalf("done = %+v; want 单条父任务", rep.Done)
	}
	if len(rep.Done[0].Subs) != 0 {
		t.Errorf("父任务完成时不应展开子项，got %v", rep.Done[0].Subs)
	}
	if len(rep.Pending) != 0 {
		t.Errorf("pending = %+v; want 空", rep.Pending)
	}
}
