package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/internal/sessions/logfile"
	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
	"workbench/internal/sessions/web"
)

func newServer(t *testing.T) (*httptest.Server, testdb.Seeds) {
	t.Helper()
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	// LLM 请求日志 fixture（全文件序 index 0-3）。时间戳取消息 time_created
	// 毫秒纪元附近，供 messages 配对断言：S1 消息 M2 assistant@20ms、
	// msg_asst@40ms（后者由测试按需插入）。
	logDir := t.TempDir()
	logFixture := `timestamp=1970-01-01T00:00:00.018Z level=INFO run=a message="\nYou are a helpful assistant.\n# Instructions"` +
		` sessionID=` + seeds.S1 + ` providerID=p1 modelID=glm-5.3` + "\n" +
		`timestamp=1970-01-01T00:00:00.019Z level=INFO run=t message="\nYou are a title generator."` +
		` sessionID=` + seeds.S1 + ` providerID=p1 modelID=glm-5.3` + "\n" +
		`timestamp=1970-01-01T00:00:00.022Z level=INFO run=b message="other session body"` +
		` sessionID=ses_other providerID=p2 modelID=m2` + "\n" +
		`timestamp=1970-01-01T00:00:00.025Z level=INFO run=c message="second main body"` +
		` sessionID=` + seeds.S1 + ` providerID=p1 modelID=glm-5.3` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "opencode.log"), []byte(logFixture), 0o644); err != nil {
		t.Fatalf("write log fixture: %v", err)
	}
	lr := logfile.OpenDir(logDir)
	// 第四条消息 msg_asst assistant@40ms：配对断言用（index 3 的 main@25ms）
	if _, err := db.Exec(`INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`,
		"msg_asst", seeds.S1, 40, 40, `{"role":"assistant"}`); err != nil {
		t.Fatalf("seed msg_asst: %v", err)
	}
	srv := httptest.NewServer(web.New(st, lr, realTestClock()).Mux())
	t.Cleanup(srv.Close)
	return srv, seeds
}

func get(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return res.StatusCode, body
}

func TestAPI_Meta(t *testing.T) {
	srv, _ := newServer(t)

	code, body := get(t, srv.URL+"/api/meta")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	dirs := body["dirs"].([]any)
	if len(dirs) != 2 || dirs[0].(map[string]any)["value"] != "/a" {
		t.Fatalf("dirs = %v", dirs)
	}
	repos := body["repos"].([]any)
	if len(repos) != 2 || repos[0].(map[string]any)["value"] != "a" || repos[0].(map[string]any)["count"].(float64) != 2 {
		t.Fatalf("repos = %v", repos)
	}
}

func TestAPI_Sessions_FiltersAndPagination(t *testing.T) {
	srv, _ := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions?dir=/a&limit=1&offset=1")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if body["total"].(float64) != 2 {
		t.Fatalf("total = %v", body["total"])
	}
	items := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	first := items[0].(map[string]any)
	if first["title"] != "design cache" || first["message_count"].(float64) != 0 {
		t.Fatalf("first = %v", first)
	}

	code, body = get(t, srv.URL+"/api/sessions?repo=a")
	if code != 200 || body["total"].(float64) != 2 {
		t.Fatalf("repo filter: code=%d total=%v", code, body["total"])
	}
	code, body = get(t, srv.URL+"/api/sessions?repo=zzz")
	if code != 200 || body["total"].(float64) != 0 {
		t.Fatalf("repo miss: code=%d total=%v", code, body["total"])
	}
}

func TestAPI_Sessions_BadLimit_Returns400(t *testing.T) {
	srv, _ := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions?limit=abc")
	if code != 400 || body["error"] == nil {
		t.Fatalf("bad limit: code = %d, body = %v, want 400 + error", code, body)
	}
}

func TestAPI_Sessions_MonthFilter(t *testing.T) {
	srv, _ := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions?month=1970-01")
	if code != 200 || body["total"].(float64) != 3 {
		t.Fatalf("month hit: code=%d body=%v", code, body)
	}

	code, body = get(t, srv.URL+"/api/sessions?month=1970-02")
	if code != 200 || body["total"].(float64) != 0 {
		t.Fatalf("month miss: code=%d body=%v", code, body)
	}

	code, body = get(t, srv.URL+"/api/sessions?month=2026-13")
	if code != 400 || body["error"] == nil {
		t.Fatalf("bad month: code=%d body=%v, want 400 + error", code, body)
	}
}

func TestAPI_SessionDetail_And_Messages(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1)
	if code != 200 || body["session"].(map[string]any)["id"] != seeds.S1 {
		t.Fatalf("detail code=%d body=%v", code, body)
	}
	if len(body["todos"].([]any)) != 2 {
		t.Fatalf("todos = %v", body["todos"])
	}

	code, body = get(t, srv.URL+"/api/sessions/"+seeds.S1+"/messages?limit=2")
	if code != 200 || body["total"].(float64) != 4 || len(body["items"].([]any)) != 2 {
		t.Fatalf("messages code=%d body=%v", code, body)
	}
	msg := body["items"].([]any)[1].(map[string]any)
	if len(msg["parts"].([]any)) != 4 {
		t.Fatalf("parts = %d", len(msg["parts"].([]any)))
	}

	code, body = get(t, srv.URL+"/api/sessions/ses_none")
	if code != 404 || body["error"] == nil {
		t.Fatalf("unknown session: code=%d body=%v", code, body)
	}
}

// TestAPI_Messages_IncludesRole 钉住 JSON 契约里的顶层 role 字段：前端按它
// 区分用户/AI 气泡（v2 消息 data 内无 role，服务端必须补齐）。
func TestAPI_Messages_IncludesRole(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/messages?limit=1")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	first := body["items"].([]any)[0].(map[string]any)
	if first["role"] != "user" {
		t.Fatalf("role = %v, want user", first["role"])
	}
}

func TestAPI_ContextStats(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/context-stats")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	for _, key := range []string{"tokens", "types", "tools", "top_parts", "compactions"} {
		if _, ok := body[key].([]any); !ok {
			t.Fatalf("body[%q] 缺失或不是数组: %v", key, body[key])
		}
	}

	code, body = get(t, srv.URL+"/api/sessions/ses_none/context-stats")
	if code != 200 {
		t.Fatalf("unknown session: code = %d, want 200", code)
	}
	if n := len(body["tokens"].([]any)); n != 0 {
		t.Fatalf("unknown session tokens = %d, want 0", n)
	}
}

func TestAPI_LLMLogPrompt(t *testing.T) {
	srv, seeds := newServer(t)

	t.Run("全文端点返回分类分段", func(t *testing.T) {
		code, body := get(t, srv.URL+"/api/llm-logs/0?session="+seeds.S1)
		if code != 200 {
			t.Fatalf("code = %d", code)
		}
		segs := body["segments"].([]any)
		if len(segs) != 1 {
			t.Fatalf("segments = %d 段, want 1（fixture 无注入标记）", len(segs))
		}
		seg := segs[0].(map[string]any)
		if seg["label"] != "系统提示" || seg["text"] != "\nYou are a helpful assistant.\n# Instructions" {
			t.Fatalf("seg = %v", seg)
		}
	})
	t.Run("index 非整数 400", func(t *testing.T) {
		code, body := get(t, srv.URL+"/api/llm-logs/abc?session="+seeds.S1)
		if code != 400 || body["error"] == nil {
			t.Fatalf("code=%d body=%v, want 400 + error", code, body)
		}
	})
	t.Run("跨 session 与越界均 404", func(t *testing.T) {
		code, body := get(t, srv.URL+"/api/llm-logs/2?session="+seeds.S1)
		if code != 404 || body["error"] == nil {
			t.Fatalf("cross-session: code=%d body=%v, want 404 + error", code, body)
		}
		code, body = get(t, srv.URL+"/api/llm-logs/99?session="+seeds.S1)
		if code != 404 || body["error"] == nil {
			t.Fatalf("out-of-range: code=%d body=%v, want 404 + error", code, body)
		}
	})
}

func TestAPI_Messages_InlineLLMLog(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/messages?limit=50")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	items := body["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4", len(items))
	}

	// M2 (assistant@20ms) 配 index 0（main@18ms）；index 1 是 title 辅助
	// 请求（@19ms），若未被排除 M2 会错配到它 → 本断言同时反证排除逻辑。
	msg2 := items[1].(map[string]any)
	if msg2["id"] != seeds.M2 {
		t.Fatalf("items[1].id = %v", msg2["id"])
	}
	log0, ok := msg2["llm_log"].(map[string]any)
	if !ok || log0["index"].(float64) != 0 {
		t.Fatalf("M2 llm_log = %v, want index 0（title 请求被排除）", msg2["llm_log"])
	}
	if log0["provider_id"] != "p1" || log0["model_id"] != "glm-5.3" || log0["kind"] != "main" {
		t.Fatalf("llm_log = %v, want p1/glm-5.3/main", log0)
	}

	// user 消息不带 llm_log 字段
	if _, has := items[0].(map[string]any)["llm_log"]; has {
		t.Fatalf("user 消息 M1 不应带 llm_log: %v", items[0])
	}

	// msg_asst assistant@40ms 配 index 3（main@25ms；ses_other 的 index 2 不串线）
	var asstLog map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["id"] == "msg_asst" {
			asstLog, _ = m["llm_log"].(map[string]any)
		}
	}
	if asstLog == nil || asstLog["index"].(float64) != 3 {
		t.Fatalf("msg_asst llm_log = %v, want index 3（@25ms 的 main；ses_other@22ms 不串线）", asstLog)
	}
}

func TestAPI_Messages_MissingLogDir_DegradesWithoutLLMLog(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	lr := logfile.OpenDir(filepath.Join(t.TempDir(), "no-such-dir"))
	srv := httptest.NewServer(web.New(st, lr, realTestClock()).Mux())
	t.Cleanup(srv.Close)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/messages?limit=50")
	if code != 200 || len(body["items"].([]any)) != 3 {
		t.Fatalf("code=%d items=%v, want 200 + 3（日志目录缺失只降级不报错）", code, body["total"])
	}
	if _, has := body["items"].([]any)[1].(map[string]any)["llm_log"]; has {
		t.Fatal("日志不可用时 messages 不应带 llm_log")
	}
}

func TestAPI_Messages_PairsV2JSONLRecord(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	// 第二条 assistant 消息 msg_asst@40ms（M2@20ms 已由种子数据提供）。
	if _, err := db.Exec(`INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`,
		"msg_asst", seeds.S1, 40, 40, `{"role":"assistant"}`); err != nil {
		t.Fatalf("seed msg_asst: %v", err)
	}

	// v1 来源 18ms main + v2 JSONL 来源 24ms context（时间落在两消息之间）：
	// 分别配给 M2 与 msg_asst；JSONL 未被解析时 msg_asst 将无 llm_log。
	logDir := t.TempDir()
	logLine := `timestamp=1970-01-01T00:00:00.018Z level=INFO run=a message="v1 body" sessionID=` +
		seeds.S1 + ` providerID=p1 modelID=m1` + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "opencode.log"), []byte(logLine), 0o644); err != nil {
		t.Fatalf("write log fixture: %v", err)
	}
	line, err := json.Marshal(map[string]string{
		"time": "1970-01-01T00:00:00.024Z", "session_id": seeds.S1,
		"provider_id": "p2", "model_id": "m2", "kind": "context", "message": "v2 body",
	})
	if err != nil {
		t.Fatalf("marshal jsonl: %v", err)
	}
	sink := filepath.Join(logDir, "system-prompt", "1970-01-01.jsonl")
	if err := os.MkdirAll(filepath.Dir(sink), 0o755); err != nil {
		t.Fatalf("mkdir sink: %v", err)
	}
	if err := os.WriteFile(sink, append(line, '\n'), 0o644); err != nil {
		t.Fatalf("write sink: %v", err)
	}

	srv := httptest.NewServer(web.New(st, logfile.OpenDir(logDir), realTestClock()).Mux())
	t.Cleanup(srv.Close)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/messages?limit=50")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	pairs := map[string]map[string]any{}
	for _, it := range body["items"].([]any) {
		m := it.(map[string]any)
		if l, ok := m["llm_log"].(map[string]any); ok {
			pairs[m["id"].(string)] = l
		}
	}
	if l := pairs[seeds.M2]; l == nil || l["index"].(float64) != 0 || l["kind"] != "main" {
		t.Fatalf("M2 llm_log = %v, want index 0（v1 日志来源）", l)
	}
	asst, ok := pairs["msg_asst"]
	if !ok || asst["index"].(float64) != 1 || asst["provider_id"] != "p2" ||
		asst["model_id"] != "m2" || asst["kind"] != "main" {
		t.Fatalf("msg_asst llm_log = %v, want JSONL index 1 / p2 / m2 / main（v2 来源配对）", asst)
	}

	code, body = get(t, srv.URL+"/api/llm-logs/1?session="+seeds.S1)
	if code != 200 {
		t.Fatalf("llm-logs code = %d", code)
	}
	segs := body["segments"].([]any)
	if len(segs) != 1 || segs[0].(map[string]any)["text"] != "v2 body" {
		t.Fatalf("segments = %v, want JSONL 正文单段", segs)
	}
}

func TestAPI_Delete_And_Rename(t *testing.T) {
	srv, seeds := newServer(t)

	req, _ := http.NewRequest("PATCH", srv.URL+"/api/sessions/"+seeds.S2,
		strings.NewReader(`{"title":"new name"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	var body map[string]any
	json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	if res.StatusCode != 200 || body["session"].(map[string]any)["title"] != "new name" {
		t.Fatalf("rename: code=%d body=%v", res.StatusCode, body)
	}

	req, _ = http.NewRequest("PATCH", srv.URL+"/api/sessions/"+seeds.S2,
		strings.NewReader(`not json`))
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PATCH bad: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("bad json: code=%d, want 400", res.StatusCode)
	}

	req, _ = http.NewRequest("DELETE", srv.URL+"/api/sessions/"+seeds.S2, nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	var delBody map[string]any
	json.NewDecoder(res.Body).Decode(&delBody)
	res.Body.Close()
	if res.StatusCode != 200 || delBody["deleted"] != true {
		t.Fatalf("delete: code=%d body=%v", res.StatusCode, delBody)
	}

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S2)
	if code != 404 {
		t.Fatalf("after delete: code=%d, want 404", code)
	}

	req, _ = http.NewRequest("DELETE", srv.URL+"/api/sessions/ses_none", nil)
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("delete unknown: code=%d, want 404", res.StatusCode)
	}
}
