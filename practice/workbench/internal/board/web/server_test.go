package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
	"workbench/internal/board/testdb"
	"workbench/internal/board/web"
)

type env struct {
	handler http.Handler
	store   *store.Store
	now     *int64
}

func newEnv(t *testing.T) *env {
	t.Helper()
	var now int64 = 1792720800000 // 2026-10-23T10:00+08:00
	c := clock.NewFunc(func() int64 { return now })

	st := testdb.NewWith(t, c)
	h := web.NewHandler(web.Options{Store: st, Clock: c})
	return &env{handler: h, store: st, now: &now}
}

func (e *env) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body == nil {
		rdr = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func TestCreateTask(t *testing.T) {
	e := newEnv(t)

	rec := e.do(t, http.MethodPost, "/api/tasks", map[string]string{"title": "整理 DDL 文档"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; want 201 (%s)", rec.Code, rec.Body.String())
	}
	var task store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if task.Title != "整理 DDL 文档" || task.Status != store.StatusTodo {
		t.Errorf("task = %+v; want 待办/整理 DDL 文档", task)
	}
	if task.CreatedDay != "2026-10-23" || task.ID == 0 {
		t.Errorf("created_day/id = %q/%d; want 2026-10-23/非 0", task.CreatedDay, task.ID)
	}
}

func TestCreateTask_空标题返回400(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, http.MethodPost, "/api/tasks", map[string]string{"title": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", rec.Code)
	}
}

func TestUpdateTask_未知字段被拒绝(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "样例")

	rec := e.do(t, http.MethodPatch, "/api/tasks/"+itoa(task.ID), map[string]any{"priority": 3})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", rec.Code)
	}
}

func TestUpdateTask_不存在返回404(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, http.MethodPatch, "/api/tasks/999", map[string]string{"status": store.StatusDoing})
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d; want 404", rec.Code)
	}
}

func TestUpdateTask_拖进已完成写入done_day(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "拖我")

	rec := e.do(t, http.MethodPatch, "/api/tasks/"+itoa(task.ID), map[string]string{"status": store.StatusDone})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var got store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Status != store.StatusDone {
		t.Errorf("status = %q; want done", got.Status)
	}
	if got.DoneAt == nil || *got.DoneAt != *e.now {
		t.Errorf("done_at = %v; want %d", got.DoneAt, *e.now)
	}
	if got.DoneDay != "2026-10-23" {
		t.Errorf("done_day = %q; want 2026-10-23", got.DoneDay)
	}
}

func TestDeleteTask(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "删我")

	if rec := e.do(t, http.MethodDelete, "/api/tasks/"+itoa(task.ID), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("第一次删除 status = %d; want 204", rec.Code)
	}
	if rec := e.do(t, http.MethodDelete, "/api/tasks/"+itoa(task.ID), nil); rec.Code != http.StatusNotFound {
		t.Errorf("重复删除 status = %d; want 404", rec.Code)
	}
}

func TestDaily_生成保存与重新生成(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "今天做完的")
	testdb.MustUpdate(t, e.store, task.ID, store.Patch{Status: str(store.StatusDone)})

	rec := e.do(t, http.MethodGet, "/api/report", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var rep store.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if rep.Day != "2026-10-23" || rep.Saved {
		t.Errorf("day/saved = %q/%v; want 2026-10-23/false", rep.Day, rep.Saved)
	}
	if len(rep.Done) != 1 || rep.Done[0].Title != "今天做完的" {
		t.Errorf("done = %v; want [今天做完的]", rep.Done)
	}

	const manual = "10/23 周五\n【今日工作内容】\n1. 手写版"
	if rec := e.do(t, http.MethodPut, "/api/report", map[string]string{"day": "2026-10-23", "body": manual}); rec.Code != http.StatusNoContent {
		t.Fatalf("保存 status = %d; want 204", rec.Code)
	}
	saved := e.do(t, http.MethodGet, "/api/report?day=2026-10-23", nil)
	var rep2 store.Report
	if err := json.Unmarshal(saved.Body.Bytes(), &rep2); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !rep2.Saved || rep2.Body != manual {
		t.Errorf("saved/body = %v/%q; want true/保存版", rep2.Saved, rep2.Body)
	}

	fresh := e.do(t, http.MethodGet, "/api/report?fresh=1", nil)
	var rep3 store.Report
	if err := json.Unmarshal(fresh.Body.Bytes(), &rep3); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if rep3.Saved || rep3.Body == manual {
		t.Errorf("fresh 应重新生成: saved=%v body=%q", rep3.Saved, rep3.Body)
	}
}

func TestDaily_非法日期返回400(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, http.MethodGet, "/api/report?day=2026-13-01", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestTasks_无子项时序列化为空数组(t *testing.T) {
	e := newEnv(t)
	testdb.MustCreate(t, e.store, "没有子项的任务")

	rec := e.do(t, http.MethodGet, "/api/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rec.Code)
	}
	// 前端直接遍历 subtasks / done_groups，null 会让它多一层判空；契约固定为 []。
	if !strings.Contains(rec.Body.String(), `"subtasks":[]`) {
		t.Errorf("响应里 subtasks 不是 []：%s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"done_groups":[]`) {
		t.Errorf("响应里 done_groups 不是 []：%s", rec.Body.String())
	}
}

func TestTasks_返回已完成分组(t *testing.T) {
	e := newEnv(t)
	parent := testdb.MustCreate(t, e.store, "日常运维")
	testdb.MustUpdate(t, e.store, parent.ID, store.Patch{Recurring: boolp(true)})
	done := testdb.MustSub(t, e.store, parent.ID, "处理 Nacos logrotate")
	testdb.MustSub(t, e.store, parent.ID, "还没做")
	testdb.MustSetSub(t, e.store, done.ID, true)

	rec := e.do(t, http.MethodGet, "/api/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var payload struct {
		Tasks      []store.Task      `json:"tasks"`
		DoneGroups []store.DoneGroup `json:"done_groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析任务列表失败: %v", err)
	}
	if len(payload.DoneGroups) != 1 {
		t.Fatalf("done_groups 条数 = %d; want 1", len(payload.DoneGroups))
	}
	g := payload.DoneGroups[0]
	if g.Title != "日常运维" || g.ParentID != parent.ID {
		t.Errorf("分组 title/parent_id = %q/%d; want 日常运维/%d", g.Title, g.ParentID, parent.ID)
	}
	if len(g.Subtasks) != 1 || g.Subtasks[0].Title != "处理 Nacos logrotate" {
		t.Errorf("分组子项 = %+v; want 单条已完成子项", g.Subtasks)
	}
	if g.DoneDay != "2026-10-23" {
		t.Errorf("分组 done_day = %q; want 2026-10-23", g.DoneDay)
	}
}

func TestUpdateTask_切换长期标记(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "日常运维")

	rec := e.do(t, http.MethodPatch, "/api/tasks/"+itoa(task.ID), map[string]bool{"recurring": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var got store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !got.Recurring {
		t.Error("recurring = false; want true")
	}
}

func TestSubtask_创建勾选删除(t *testing.T) {
	e := newEnv(t)
	parent := testdb.MustCreate(t, e.store, "成都银行 测试服务器部署")

	rec := e.do(t, http.MethodPost, "/api/subtasks", map[string]any{
		"parent_id": parent.ID,
		"title":     "服务支持 Nacos 开启鉴权",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建 status = %d; want 201 (%s)", rec.Code, rec.Body.String())
	}
	var sub store.Subtask
	if err := json.Unmarshal(rec.Body.Bytes(), &sub); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if sub.Title != "服务支持 Nacos 开启鉴权" || sub.ParentID != parent.ID || sub.Done {
		t.Errorf("subtask = %+v; want 未完成且挂在父任务下", sub)
	}

	rec = e.do(t, http.MethodPatch, "/api/subtasks/"+itoa(sub.ID), map[string]bool{"done": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("勾选 status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var done store.Subtask
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if !done.Done || done.DoneAt == nil {
		t.Errorf("done/done_at = %v/%v; want true/非空", done.Done, done.DoneAt)
	}

	// 唯一子项做完了，父任务应自动进入已完成。
	list := e.do(t, http.MethodGet, "/api/tasks", nil)
	var payload struct {
		Tasks []store.Task `json:"tasks"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析任务列表失败: %v", err)
	}
	if payload.Tasks[0].Status != store.StatusDone {
		t.Errorf("父任务 status = %q; want done", payload.Tasks[0].Status)
	}

	if rec := e.do(t, http.MethodDelete, "/api/subtasks/"+itoa(sub.ID), nil); rec.Code != http.StatusNoContent {
		t.Errorf("删除 status = %d; want 204", rec.Code)
	}
}

func TestUpdateTask_有未完成子项返回400并带计数(t *testing.T) {
	e := newEnv(t)
	parent := testdb.MustCreate(t, e.store, "还没干完")
	finished := testdb.MustSub(t, e.store, parent.ID, "做完了")
	testdb.MustSub(t, e.store, parent.ID, "还没做")
	testdb.MustSetSub(t, e.store, finished.ID, true)

	rec := e.do(t, http.MethodPatch, "/api/tasks/"+itoa(parent.ID), map[string]string{"status": store.StatusDone})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; want 400 (%s)", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error           string `json:"error"`
		PendingSubtasks int    `json:"pending_subtasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("解析错误响应失败: %v", err)
	}
	if errBody.PendingSubtasks != 1 {
		t.Errorf("pending_subtasks = %d; want 1", errBody.PendingSubtasks)
	}

	rec = e.do(t, http.MethodPatch, "/api/tasks/"+itoa(parent.ID), map[string]any{
		"status":            store.StatusDone,
		"complete_subtasks": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("收尾 status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var task store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if task.Status != store.StatusDone || task.SubtaskDone != 2 {
		t.Errorf("status/subtask_done = %q/%d; want done/2", task.Status, task.SubtaskDone)
	}
}

func TestUpdateTask_行内编辑标题(t *testing.T) {
	e := newEnv(t)
	task := testdb.MustCreate(t, e.store, "成都银行 测试服务器部署")

	rec := e.do(t, http.MethodPatch, "/api/tasks/"+itoa(task.ID),
		map[string]string{"title": "成都银行 测试服务器部署（二期）"})
	if rec.Code != http.StatusOK {
		t.Fatalf("改标题 status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var got store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Title != "成都银行 测试服务器部署（二期）" {
		t.Errorf("title = %q; want 改后的标题", got.Title)
	}
	if got.Status != store.StatusTodo {
		t.Errorf("status = %q; want 改标题不影响列", got.Status)
	}
}

// 项目字段已删除，旧前端若还带 project 会被 DisallowUnknownFields 挡下来。
func TestCreateTask_多余的project字段被拒绝(t *testing.T) {
	e := newEnv(t)

	rec := e.do(t, http.MethodPost, "/api/tasks",
		map[string]string{"title": "带项目的旧请求", "project": "成都银行"})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", rec.Code)
	}
}

func TestUpdateSubtask_行内编辑标题(t *testing.T) {
	e := newEnv(t)
	parent := testdb.MustCreate(t, e.store, "父任务")
	sub := testdb.MustSub(t, e.store, parent.ID, "旧子项标题")

	rec := e.do(t, http.MethodPatch, "/api/subtasks/"+itoa(sub.ID),
		map[string]string{"title": "  新子项标题  "})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200 (%s)", rec.Code, rec.Body.String())
	}
	var got store.Subtask
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Title != "新子项标题" {
		t.Errorf("title = %q; want 去空格后的新标题", got.Title)
	}
	if got.Done {
		t.Error("改标题不应改变完成态")
	}
}

func TestUpdateSubtask_空标题返回400(t *testing.T) {
	e := newEnv(t)
	parent := testdb.MustCreate(t, e.store, "父任务")
	sub := testdb.MustSub(t, e.store, parent.ID, "子项")

	rec := e.do(t, http.MethodPatch, "/api/subtasks/"+itoa(sub.ID), map[string]string{"title": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", rec.Code)
	}
}

// 云库不可达时看板降级为 503，会话模块不受影响（见 main.go openBoard）。
func TestAPI_数据库不可达返回503(t *testing.T) {
	c := clock.New()
	h := web.NewHandler(web.Options{Store: nil, StoreErr: "dial tcp 10.0.0.1:5432: connect: connection refused", Clock: c})

	req := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d; want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "看板数据库不可达") {
		t.Errorf("body = %q; 应包含离线原因", rec.Body.String())
	}
}

func str(v string) *string { return &v }

func boolp(v bool) *bool { return &v }

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
