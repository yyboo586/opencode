// Package web 是日报看板的 JSON API。
//
// 认证不在这一层：整个工作台由 internal/webui 的单口令中间件统一保护。
// 看板独占的只有任务 / 子项 / 日报三组接口。
package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"workbench/internal/board/clock"
	"workbench/internal/board/store"
)

const maxBody = 1 << 20 // 1MB，日报正文远小于此

// Options 是装配看板 API 所需的全部依赖。
type Options struct {
	// Store 为 nil 表示数据库不可达：所有接口回 503，静态页与会话模块不受影响。
	Store *store.Store
	// StoreErr 是 Store 为 nil 的原因，直接回给前端（本地单用户，无需隐藏）。
	StoreErr string
	Clock    *clock.Clock
}

// NewHandler 组装看板 API 路由。返回的 handler 可直接挂到 http.Server 或 httptest。
func NewHandler(o Options) http.Handler {
	h := &handler{store: o.Store, storeErr: o.StoreErr, clock: o.Clock}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tasks", h.needStore(h.listTasks))
	mux.HandleFunc("POST /api/tasks", h.needStore(h.createTask))
	mux.HandleFunc("PATCH /api/tasks/{id}", h.needStore(h.updateTask))
	mux.HandleFunc("DELETE /api/tasks/{id}", h.needStore(h.deleteTask))
	mux.HandleFunc("POST /api/subtasks", h.needStore(h.createSubtask))
	mux.HandleFunc("PATCH /api/subtasks/{id}", h.needStore(h.updateSubtask))
	mux.HandleFunc("DELETE /api/subtasks/{id}", h.needStore(h.deleteSubtask))
	mux.HandleFunc("GET /api/report", h.needStore(h.getReport))
	mux.HandleFunc("PUT /api/report", h.needStore(h.putReport))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, "接口不存在")
	})
	return mux
}

type handler struct {
	store    *store.Store
	storeErr string
	clock    *clock.Clock
}

// needStore 是数据库降级的唯一落点：云库不可达时看板 API 统一 503，
// 进程继续服务会话模块，不因一次启动时的网络抖动整个退出。
func (h *handler) needStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.store == nil {
			writeErr(w, http.StatusServiceUnavailable, "看板数据库不可达: "+h.storeErr)
			return
		}
		next(w, r)
	}
}

// listTasks 返回三列任务 + 已完成分组 + 服务端认定的"今天"。
// 前端只用 today 与 created_day / done_day 两个字符串做比较，不碰时区。
func (h *handler) listTasks(w http.ResponseWriter, r *http.Request) {
	tasks, groups, err := h.store.ListBoard(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tasks":       tasks,
		"done_groups": groups,
		"today":       h.clock.Today(),
	})
}

func (h *handler) createTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &body) {
		return
	}
	task, err := h.store.CreateTask(r.Context(), body.Title)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (h *handler) updateTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var p store.Patch
	if !decode(w, r, &p) {
		return
	}
	task, err := h.store.UpdateTask(r.Context(), id, p)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *handler) deleteTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteTask(r.Context(), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) createSubtask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ParentID int64  `json:"parent_id"`
		Title    string `json:"title"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.ParentID <= 0 {
		writeErr(w, http.StatusBadRequest, "parent_id 不合法")
		return
	}
	sub, err := h.store.CreateSubtask(r.Context(), body.ParentID, body.Title)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sub)
}

func (h *handler) updateSubtask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var p store.SubtaskPatch
	if !decode(w, r, &p) {
		return
	}
	sub, err := h.store.UpdateSubtask(r.Context(), id, p)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

func (h *handler) deleteSubtask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteSubtask(r.Context(), id); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) getReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	fresh, _ := strconv.ParseBool(q.Get("fresh"))

	rep, err := h.store.DayReport(r.Context(), q.Get("day"), fresh)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (h *handler) putReport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Day  string `json:"day"`
		Body string `json:"body"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := h.store.SaveDaily(r.Context(), body.Day, body.Body); err != nil {
		h.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail 把业务错误映射成状态码；500 只回通用文案，真实原因进日志。
func (h *handler) fail(w http.ResponseWriter, err error) {
	var pending *store.PendingSubtasksError
	switch {
	case errors.As(err, &pending):
		// 带上计数，前端据此弹"一并完成"确认，不用再查一次。
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":            pending.Error(),
			"pending_subtasks": pending.Count,
		})
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrEmptyTitle), errors.Is(err, store.ErrBadStatus):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, clock.ErrBadDay):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		log.Printf("[error] %v", err)
		writeErr(w, http.StatusInternalServerError, "服务器内部错误")
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法: "+err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "任务 id 不合法")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[error] 写响应失败: %v", err)
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
