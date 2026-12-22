package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"workbench/internal/sessions/logfile"
	"workbench/internal/sessions/store"
)

type Server struct {
	st  *store.Store
	lr  *logfile.Reader
	clk Clock
	mux *http.ServeMux
}

// Clock supplies the application's current time and Shanghai calendar-day
// bounds. main wires the board clock (*clock.Clock); tests pass a fixed
// implementation. It is an interface so this package does not depend on the
// board module.
type Clock interface {
	NowMilli() int64
	Today() string
	Bounds(day string) (start, end int64, err error)
}

// New builds the API server on top of a read-only store, log reader and clock.
// Static files are attached by main on the returned mux. Routes: GET /api/meta,
// GET /api/sessions, GET /api/sessions/{id}, GET /api/sessions/{id}/messages,
// GET /api/sessions/{id}/request/{messageID}, GET /api/sessions/{id}/timeline,
// GET /api/sessions/{id}/context-stats, GET /api/llm-logs/{index}.
// Errors are JSON {"error": msg}: 400 bad params, 404 unknown resource,
// 500 storage failures.
func New(st *store.Store, lr *logfile.Reader, clk Clock) *Server {
	if clk == nil {
		panic("sessions/web: nil Clock")
	}
	s := &Server{st: st, lr: lr, clk: clk, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /api/meta", s.handleMeta)
	s.mux.HandleFunc("GET /api/sessions", s.handleSessions)
	s.mux.HandleFunc("GET /api/sessions/{id}/context-stats", s.handleContextStats)
	s.mux.HandleFunc("GET /api/sessions/{id}/memory-stats", s.handleMemoryStats)
	s.mux.HandleFunc("GET /api/sessions/{id}/messages", s.handleMessages)
	s.mux.HandleFunc("GET /api/sessions/{id}/request/{messageID}", s.handleRequestHistory)
	s.mux.HandleFunc("GET /api/sessions/{id}/timeline", s.handleTimeline)
	s.mux.HandleFunc("GET /api/llm-logs/{index}", s.handleLLMLogPrompt)
	s.mux.HandleFunc("GET /api/sessions/{id}", s.handleSession)
	s.mux.HandleFunc("PATCH /api/sessions/{id}", s.handleRename)
	s.mux.HandleFunc("DELETE /api/sessions/{id}", s.handleDelete)
	return s
}

// Mux exposes the HTTP handler for mounting (static files in main).
func (s *Server) Mux() *http.ServeMux { return s.mux }

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	m, err := s.st.Meta(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, m)
}

// handleSessions returns the session list. Filter params: dir, repo, q, month
// (YYYY-MM, all-time scope only), top=1 (hide subagent sessions), limit,
// offset. Usage params: scope=today|7d|all (default all), sort=usage|recent
// (default recent). today/7d slice provider-reported assistant usage to the
// Shanghai calendar day / the last 7 calendar days; all uses the session-level
// billing counters. The response carries items, total, summary and period.
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, bad := pageParams(q)
	if bad != nil {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	scope := q.Get("scope")
	if scope == "" {
		scope = store.ScopeAll
	}
	switch scope {
	case store.ScopeAll, store.ScopeToday, store.Scope7d:
	default:
		writeErr(w, http.StatusBadRequest, errors.New("scope must be all, today or 7d"))
		return
	}
	sortBy := q.Get("sort")
	if sortBy == "" {
		sortBy = store.SortRecent
	}
	switch sortBy {
	case store.SortRecent, store.SortUsage:
	default:
		writeErr(w, http.StatusBadRequest, errors.New("sort must be recent or usage"))
		return
	}
	source := q.Get("source")
	switch source {
	case "", store.SourceOpenCode, store.SourceAgy:
	default:
		writeErr(w, http.StatusBadRequest, errors.New("source must be opencode or agy"))
		return
	}
	// Month belongs to the all-time view; period scopes are already bounded
	// by the calendar window and ignore a stale month filter.
	month := q.Get("month")
	if scope != store.ScopeAll {
		month = ""
	}
	var from, to int64
	if scope != store.ScopeAll {
		start, end, err := s.clk.Bounds(s.clk.Today())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		from, to = start, end
		if scope == store.Scope7d {
			// Shanghai has no DST; subtracting calendar days in ms is exact.
			from = start - 6*24*60*60*1000
		}
	}
	list, err := s.st.ListSessionsPage(r.Context(), store.SessionFilter{
		Source: source,
		Dir:    q.Get("dir"), Repo: q.Get("repo"), Q: q.Get("q"), Month: month,
		TopOnly: q.Get("top") == "1",
		Limit:   limit, Offset: offset,
		Scope: scope, Sort: sortBy, From: from, To: to, Now: s.clk.NowMilli(),
	})
	if errors.Is(err, store.ErrInvalidMonth) {
		writeErr(w, http.StatusBadRequest, errors.New("month must be YYYY-MM"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, list)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sess, todos, err := s.st.SessionDetail(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"session": sess, "todos": todos})
}

// handleContextStats returns the session's context-composition aggregate:
// token curve, part-type bytes, per-tool bytes, top parts, compactions.
func (s *Server) handleContextStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.st.ContextStats(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, stats)
}

// requestOut is one request snapshot plus the paired log pointer. The pointer
// (not the prompt body) keeps the segment endpoint the single source of truth.
type requestOut struct {
	*store.RequestHistory
	LLMLog *logfile.Record `json:"llm_log,omitempty"`
}

// handleRequestHistory returns the messages one assistant call received plus
// its provider-reported usage. Unknown / non-assistant / cross-session IDs are
// 404; a broken log directory degrades to a response without llm_log.
func (s *Server) handleRequestHistory(w http.ResponseWriter, r *http.Request) {
	id, mid := r.PathValue("id"), r.PathValue("messageID")
	snap, err := s.st.RequestHistory(r.Context(), id, mid)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("message not found or not an assistant message"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := requestOut{RequestHistory: snap}
	if times, err := s.st.AssistantTimes(r.Context(), id); err == nil {
		if recs, err := s.lr.Records(r.Context(), id); err == nil {
			if rec, ok := pairLLMLogs(times, pairableRecords(recs))[mid]; ok {
				rec := rec
				out.LLMLog = &rec
			}
		}
	}
	writeJSON(w, out)
}

// handleTimeline returns the per-turn report and the light per-step array
// shared by the step and report views. Unknown sessions yield empty non-nil
// slices (no 404), matching context-stats.
func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	tl, err := s.st.Timeline(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, tl)
}

// messageOut is one messages item: the store message plus the paired LLM
// request log record (omitted for user messages, unpaired assistant
// messages, and when the log is unavailable).
type messageOut struct {
	store.Message
	LLMLog *logfile.Record `json:"llm_log,omitempty"`
}

// handleMessages returns one page of messages; assistant messages carry
// llm_log when a plugin log record pairs with them. Pairing is greedy by
// time (see pairLLMLogs) — an inference, not a recorded link. A broken or
// missing log directory degrades to responses without llm_log, never an
// error; a store failure is still a 500.
func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, bad := pageParams(q)
	if bad != nil {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	id := r.PathValue("id")
	items, total, err := s.st.Messages(r.Context(), id, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	times, err := s.st.AssistantTimes(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]messageOut, len(items))
	for i, m := range items {
		out[i] = messageOut{Message: m}
	}
	if recs, err := s.lr.Records(r.Context(), id); err == nil {
		pairs := pairLLMLogs(times, pairableRecords(recs))
		for i := range out {
			if rec, ok := pairs[out[i].ID]; ok {
				rec := rec
				out[i].LLMLog = &rec
			}
		}
	}
	writeJSON(w, map[string]any{"total": total, "items": out})
}

// pairableRecords keeps main-kind records with parseable timestamps:
// auxiliary calls (title, and v2 compaction/generate) are intentionally
// excluded — a compaction summary does produce a message, but its prompt
// entry is not surfaced — and an unparseable time would pair
// nondeterministically.
func pairableRecords(recs []logfile.Record) []logfile.Record {
	out := []logfile.Record{}
	for _, rec := range recs {
		if rec.Kind == "main" {
			if _, err := time.Parse(time.RFC3339Nano, rec.Time); err == nil {
				out = append(out, rec)
			}
		}
	}
	return out
}

// pairLLMLogs greedily matches each assistant message with the last record
// created no later than the message, consuming records so each pairs at most
// one message. times and recs must be in ascending time order. Unconsumed
// records (request not answered yet) and messages with no prior record stay
// unpaired.
func pairLLMLogs(times []store.MsgTime, recs []logfile.Record) map[string]logfile.Record {
	out := map[string]logfile.Record{}
	li := 0
	for _, mt := range times {
		best := -1
		for li < len(recs) {
			rt, err := time.Parse(time.RFC3339Nano, recs[li].Time)
			if err != nil || rt.UnixMilli() > mt.TimeCreated {
				break
			}
			best = li
			li++
		}
		if best >= 0 {
			out[mt.ID] = recs[best]
		}
	}
	return out
}

// handleLLMLogPrompt returns one record's full system-prompt text by its
// file-wide index; a record belonging to another session or out of range is
// 404.
func (s *Server) handleLLMLogPrompt(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	if session == "" {
		writeErr(w, http.StatusBadRequest, errors.New("session parameter is required"))
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("index must be an integer"))
		return
	}
	prompt, err := s.lr.Prompt(r.Context(), session, index)
	if errors.Is(err, logfile.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("log record not found"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"segments": logfile.Segments(prompt)})
}

func pageParams(q map[string][]string) (limit, offset int, _ error) {
	query := map[string]string{}
	for k, v := range q {
		query[k] = v[0]
	}
	var err error
	if limit, err = atoiOr(query["limit"], 50); err != nil {
		return 0, 0, errors.New("limit must be an integer")
	}
	if offset, err = atoiOr(query["offset"], 0); err != nil {
		return 0, 0, errors.New("offset must be an integer")
	}
	return limit, offset, nil
}

func atoiOr(s string, def int) (int, error) {
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// handleRename expects JSON {"title": "..."} and returns the updated session.
func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("body must be JSON {\"title\": string}"))
		return
	}
	sess, _, err := s.st.SessionDetail(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.st.RenameSession(r.Context(), sess.ID, in.Title); err != nil {
		if errors.Is(err, store.ErrReadOnly) {
			writeErr(w, http.StatusMethodNotAllowed, errors.New("agy session is read-only"))
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	sess.Title = in.Title
	writeJSON(w, map[string]any{"session": sess})
}

// handleDelete removes the session with all its messages, parts and todos.
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	err := s.st.DeleteSession(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, errors.New("session not found"))
		return
	}
	if errors.Is(err, store.ErrReadOnly) {
		writeErr(w, http.StatusMethodNotAllowed, errors.New("agy session is read-only"))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]any{"deleted": true})
}
