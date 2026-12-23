package web_test

import (
	"database/sql"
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

func TestAPI_MemoryStats_FoundAndEvents(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	repo := t.TempDir()
	writeTestFile(t, filepath.Join(repo, ".opencode", "MEMORY.md"), `## Tracking — 当前

- [Active](tracking/active-memory.md) — **进行中**（2026-10-01）
`)
	writeTestFile(t, filepath.Join(repo, ".opencode", "tracking", "active-memory.md"),
		"---\ntype: design\ndate: 2026-10-01\n---\n# active memory\n")
	if _, err := db.Exec(`INSERT INTO project (id, worktree) VALUES ('p1', ?)`, repo); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE session SET project_id='p1' WHERE id=?`, seeds.S1); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 6000)
	if _, err := db.Exec(`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data)
		VALUES ('prt_mem', ?, ?, 25, 25, ?)`,
		seeds.M2, seeds.S1, `{"type":"tool","tool":"read","state":{"status":"completed","input":{"filePath":"`+repo+`/.opencode/MEMORY.md"},"output":"`+big+`"}}`); err != nil {
		t.Fatal(err)
	}

	srv := memoryServer(t, db, seeds)
	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/memory-stats")
	if code != 200 {
		t.Fatalf("code = %d, body=%v", code, body)
	}
	if body["found"] != true {
		t.Fatalf("found = %v; want true", body["found"])
	}
	if body["entries"].(float64) != 1 {
		t.Errorf("entries = %v; want 1", body["entries"])
	}
	summary := body["summary"].(map[string]any)
	if summary["read_count"].(float64) != 1 {
		t.Errorf("read_count = %v; want 1", summary["read_count"])
	}
	if summary["read_ahead"] != true {
		t.Errorf("read_ahead = %v; want true", summary["read_ahead"])
	}
	if summary["first_read_index"].(float64) != 1 {
		t.Errorf("first_read_index = %v; want 1", summary["first_read_index"])
	}
	docs := body["docs"].(map[string]any)
	if docs["total"].(float64) != 1 || docs["linked"].(float64) != 1 || docs["orphans"].(float64) != 0 {
		t.Errorf("docs = %v; want 1/1/0", docs)
	}
	events := body["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %v; want 1", events)
	}
	ev := events[0].(map[string]any)
	if ev["kind"] != "read" || ev["scope"] != "memory" || ev["purpose"] != "read_ahead" {
		t.Errorf("event = %v; want read/memory/read_ahead", ev)
	}
	if lint, ok := body["lint"].([]any); !ok || len(lint) != 0 {
		t.Errorf("lint = %v; want empty array", body["lint"])
	}
}

func TestAPI_MemoryStats_MissingIndexIsEmptyNotError(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	srv := memoryServer(t, db, seeds)
	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S2+"/memory-stats")
	if code != 200 {
		t.Fatalf("code = %d, body=%v", code, body)
	}
	if body["found"] != false {
		t.Fatalf("found = %v; want false", body["found"])
	}
	if events, ok := body["events"].([]any); !ok || len(events) != 0 {
		t.Errorf("events = %v; want empty array", body["events"])
	}
}

func TestAPI_MemoryStats_UnknownSession_404(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	srv := memoryServer(t, db, seeds)
	code, body := get(t, srv.URL+"/api/sessions/nope/memory-stats")
	if code != 404 {
		t.Fatalf("code = %d, body=%v; want 404", code, body)
	}
}

func memoryServer(t *testing.T, db *sql.DB, seeds testdb.Seeds) *httptest.Server {
	t.Helper()
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	lr := logfile.OpenDir(t.TempDir())
	srv := httptest.NewServer(web.New(st, lr, realTestClock()).Mux())
	t.Cleanup(srv.Close)
	return srv
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
