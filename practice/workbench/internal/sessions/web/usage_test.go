package web_test

import (
	"database/sql"
	"net/http/httptest"
	"testing"
	"time"

	"workbench/internal/sessions/logfile"
	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
	"workbench/internal/sessions/web"
)

// usageServer builds a two-session v2 fixture around a fixed Shanghai day.
func usageServer(t *testing.T) (*httptest.Server, fixedClock, string, string) {
	t.Helper()
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 10, 27, 0, 0, 0, 0, loc).UnixMilli()
	end := start + 24*60*60*1000
	clk := fixedClock{now: start + 2_000 + 60_000, today: "2026-10-27", start: start, end: end}

	db := testdb.New(t)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	insV2 := `INSERT INTO session_v2
		(id, directory, title, agent, model, cost, tokens_input, tokens_output, tokens_reasoning,
		 tokens_cache_read, tokens_cache_write, time_created, time_updated, parent_id, time_idle)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	mustExec(t, db, insV2, "ses_api", "/repo", "api usage", "build", `{"id":"m","providerID":"p"}`, 0.2,
		1000, 100, 5, 7000, 200, start, start+2000, "", 0)
	mustExec(t, db, insV2, "ses_api_sub", "/repo", "api sub", "explore", nil, 0.05,
		60, 6, 0, 0, 0, start, start+1500, "ses_api", 0)

	insM := `INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
	         VALUES (?,?,?,?,?,?,?)`
	mustExec(t, db, insM, "api_m1", "ses_api", "assistant", 0, start+1000, start+1000,
		`{"tokens":{"input":100,"output":10,"reasoning":5,"cache":{"read":1000,"write":0}}}`)
	mustExec(t, db, insM, "api_m2", "ses_api", "assistant", 1, start+2000, start+2000,
		`{"tokens":{"input":200,"output":20,"reasoning":0,"cache":{"read":2000,"write":0}}}`)
	mustExec(t, db, insM, "api_m_old", "ses_api", "assistant", 2, start-1000, start-1000,
		`{"tokens":{"input":999,"output":999,"reasoning":0}}`)
	mustExec(t, db, insM, "api_sub_m", "ses_api_sub", "assistant", 0, start+1500, start+1500,
		`{"tokens":{"input":50,"output":5,"reasoning":0}}`)

	srv := httptest.NewServer(web.New(st, logfile.OpenDir(t.TempDir()), clk).Mux())
	t.Cleanup(srv.Close)
	return srv, clk, "ses_api", "ses_api_sub"
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func TestAPI_Sessions_UsageToday(t *testing.T) {
	srv, clk, mainID, subID := usageServer(t)
	code, body := get(t, srv.URL+"/api/sessions?scope=today&sort=usage&limit=50")
	if code != 200 {
		t.Fatalf("code = %d, body = %v", code, body)
	}
	if body["total"].(float64) != 2 {
		t.Fatalf("total = %v, want 2", body["total"])
	}
	period := body["period"].(map[string]any)
	if period["scope"] != "today" || int64(period["from"].(float64)) != clk.start || int64(period["to"].(float64)) != clk.end {
		t.Fatalf("period = %v", period)
	}
	summary := body["summary"].(map[string]any)
	if summary["sessions"].(float64) != 2 || summary["calls"].(float64) != 3 {
		t.Fatalf("summary = %v, want 2 sessions / 3 calls", summary)
	}
	if summary["input"].(float64) != 350 || summary["output"].(float64) != 35 || summary["reasoning"].(float64) != 5 {
		t.Fatalf("summary tokens = %v, want 350/35/5", summary)
	}
	if summary["cache_read"].(float64) != 3000 || summary["cache_write"].(float64) != 0 ||
		summary["total"].(float64) != 3390 {
		t.Fatalf("summary cache/total = %v, want cache 3000/0, total 3390", summary)
	}
	items := body["items"].([]any)
	first := items[0].(map[string]any)
	if first["id"] != mainID {
		t.Fatalf("items[0] = %v, want %s", first["id"], mainID)
	}
	usage := first["usage"].(map[string]any)
	if usage["calls"].(float64) != 2 || usage["input"].(float64) != 300 || usage["output"].(float64) != 30 {
		t.Fatalf("main usage = %v", usage)
	}
	if usage["cache_read"].(float64) != 3000 || usage["cache_write"].(float64) != 0 ||
		usage["total"].(float64) != 3335 {
		t.Fatalf("main usage cache/total = %v, want cache 3000/0, total 3335", usage)
	}
	if first["running"] != true {
		t.Fatalf("main should be running: %v", first["running"])
	}
	sub := items[1].(map[string]any)
	if sub["id"] != subID || sub["parent_title"] != "api usage" {
		t.Fatalf("sub = %v", sub)
	}
}

func TestAPI_Sessions_UsageAllAndBadParams(t *testing.T) {
	srv, _, mainID, _ := usageServer(t)

	code, body := get(t, srv.URL+"/api/sessions?scope=all&sort=usage")
	if code != 200 {
		t.Fatalf("all: code = %d, body = %v", code, body)
	}
	summary := body["summary"].(map[string]any)
	if _, ok := summary["calls"]; ok {
		t.Fatalf("all summary should omit calls: %v", summary)
	}
	first := body["items"].([]any)[0].(map[string]any)
	if first["id"] != mainID {
		t.Fatalf("all items[0] = %v, want %s", first["id"], mainID)
	}
	usage := first["usage"].(map[string]any)
	// Lifetime calls include the pre-day assistant message; period calls above do not.
	if usage["calls"].(float64) != 3 || usage["input"].(float64) != 1000 || usage["output"].(float64) != 100 {
		t.Fatalf("all usage = %v", usage)
	}
	if usage["cache_read"].(float64) != 7000 || usage["cache_write"].(float64) != 200 ||
		usage["total"].(float64) != 8305 {
		t.Fatalf("all usage cache/total = %v, want cache 7000/200, total 8305", usage)
	}
	if summary["total"].(float64) != 8371 {
		t.Fatalf("all summary total = %v, want 8371", summary)
	}

	for _, q := range []string{"scope=yesterday", "sort=magic"} {
		code, body := get(t, srv.URL+"/api/sessions?"+q)
		if code != 400 || body["error"] == nil {
			t.Fatalf("%s: code=%d body=%v, want 400 + error", q, code, body)
		}
	}
}

func TestAPI_Sessions_Usage7dAndFilters(t *testing.T) {
	srv, clk, _, subID := usageServer(t)

	code, body := get(t, srv.URL+"/api/sessions?scope=7d&sort=usage")
	if code != 200 {
		t.Fatalf("7d: code = %d, body = %v", code, body)
	}
	period := body["period"].(map[string]any)
	if int64(period["from"].(float64)) != clk.start-6*24*60*60*1000 {
		t.Fatalf("7d from = %v, want start-6d", period["from"])
	}

	// month belongs to the all-time view; a stale month must not empty today.
	code, body = get(t, srv.URL+"/api/sessions?scope=today&month=1999-01")
	if code != 200 || body["total"].(float64) != 2 {
		t.Fatalf("today ignores month: code=%d body=%v", code, body)
	}

	code, body = get(t, srv.URL+"/api/sessions?scope=today&q=sub")
	if code != 200 || body["total"].(float64) != 1 {
		t.Fatalf("search: code=%d body=%v", code, body)
	}
	if body["items"].([]any)[0].(map[string]any)["id"] != subID {
		t.Fatalf("search item = %v, want %s", body["items"], subID)
	}

	code, body = get(t, srv.URL+"/api/sessions?scope=today&top=1")
	if code != 200 || body["total"].(float64) != 1 {
		t.Fatalf("top-only: code=%d body=%v", code, body)
	}
	if body["summary"].(map[string]any)["input"].(float64) != 300 {
		t.Fatalf("top-only summary = %v, want input 300", body["summary"])
	}
	if body["summary"].(map[string]any)["total"].(float64) != 3335 {
		t.Fatalf("top-only summary total = %v, want 3335", body["summary"])
	}
}
