package store_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
)

func insertProject(t *testing.T, db *sql.DB, id, worktree string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO project (id, worktree) VALUES (?,?)`, id, worktree); err != nil {
		t.Fatal(err)
	}
}

func insertV2Session(t *testing.T, db *sql.DB, id, directory, projectID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO session_v2 (id, directory, title, project_id, time_created, time_updated)
		VALUES (?,?,?,?,?,?)`, id, directory, "memory test", projectID, 1, 1); err != nil {
		t.Fatal(err)
	}
}

func insertV2Message(t *testing.T, db *sql.DB, id, sessionID string, seq int, data string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
		VALUES (?,?,?,?,?,?,?)`, id, sessionID, "assistant", seq, seq, seq, data); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryEvents_V2_ReadWriteAndDocScope(t *testing.T) {
	db := testdb.New(t)
	insertProject(t, db, "p1", "/repo")
	insertV2Session(t, db, "s1", "/repo", "p1")
	if _, err := db.Exec(`INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
		VALUES ('m1','s1','user',1,1,1,'{"text":"go"}')`); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 6000)
	content := `[
		{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"/repo/.opencode/MEMORY.md"},"content":[{"type":"text","text":"` + big + `"}]}},
		{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"/repo/.opencode/tracking/a.md"},"content":[{"type":"text","text":"doc"}]}},
		{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"/repo/.opencode/archive/tracking/old.md"},"content":[{"type":"text","text":"old"}]}},
		{"type":"tool","name":"edit","state":{"status":"completed","input":{"path":"/repo/.opencode/MEMORY.md"},"content":[{"type":"text","text":"ok"}]}}
	]`
	insertV2Message(t, db, "m2", "s1", 2, `{"content":`+content+`}`)

	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("events = %d; want 4: %+v", len(events), events)
	}
	if events[0].Kind != "read" || events[0].Scope != "memory" || !events[0].Full {
		t.Errorf("first event = %+v; want full memory read", events[0])
	}
	if events[1].Kind != "read" || events[1].Scope != "doc" || events[1].Full {
		t.Errorf("second event = %+v; want partial doc read", events[1])
	}
	if events[2].Kind != "read" || events[2].Scope != "doc" {
		t.Errorf("third event = %+v; want archived doc read", events[2])
	}
	if events[3].Kind != "write" || events[3].Scope != "memory" {
		t.Errorf("fourth event = %+v; want memory write", events[3])
	}
	if events[0].Index != 1 {
		t.Errorf("index = %d; want 1 (assistant message position)", events[0].Index)
	}
}

func TestMemoryEvents_V2_SessionPart(t *testing.T) {
	// 2.4.1 布局：消息 content 为空，工具部件在 session_part。
	db := testdb.New(t)
	insertProject(t, db, "p1", "/repo")
	insertV2Session(t, db, "s1", "/repo", "p1")
	if _, err := db.Exec(`INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
		VALUES ('m1','s1','user',1,1,1,'{"text":"go"}')`); err != nil {
		t.Fatal(err)
	}
	insertV2Message(t, db, "m2", "s1", 2, `{"content":[]}`)
	if _, err := db.Exec(`INSERT INTO session_part (message_id, session_id, ordinal, type, time_created, time_updated, data)
		VALUES ('m2','s1',0,'tool',2,2,?)`,
		`{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"/repo/.opencode/MEMORY.md"},"content":[{"type":"text","text":"doc"}]}}`); err != nil {
		t.Fatal(err)
	}

	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != "read" || events[0].Scope != "memory" || events[0].Index != 1 {
		t.Fatalf("events = %+v; want 1 条 memory read @ index 1", events)
	}
}

func TestMemoryEvents_V1_ReadAndShellCat(t *testing.T) {
	db := testdb.New(t)
	if _, err := db.Exec(`INSERT INTO session (id, directory, title, time_created, time_updated)
		VALUES ('s2','/repo','v1',1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO message (id, session_id, time_created, time_updated, data)
		VALUES ('m1','s2',1,1,'{"role":"assistant"}')`); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 6000)
	parts := []string{
		`{"type":"tool","tool":"read","state":{"status":"completed","input":{"filePath":"/repo/.opencode/MEMORY.md"},"output":"` + big + `"}}`,
		`{"type":"tool","tool":"shell","state":{"status":"completed","input":{"command":"cat .opencode/tracking/a.md"},"output":"doc"}}`,
	}
	for i, part := range parts {
		if _, err := db.Exec(`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data)
			VALUES (?,?,?,?,?,?)`, "p"+string(rune('a'+i)), "m1", "s2", i+1, i+1, part); err != nil {
			t.Fatal(err)
		}
	}

	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d; want 2: %+v", len(events), events)
	}
	if events[0].Scope != "memory" || !events[0].Full {
		t.Errorf("read event = %+v; want full memory read", events[0])
	}
	if events[1].Scope != "doc" || events[1].Kind != "read" {
		t.Errorf("shell cat event = %+v; want doc read", events[1])
	}
}

func TestMemoryEvents_ShellHeredocIgnored(t *testing.T) {
	db := testdb.New(t)
	insertV2Session(t, db, "s1", "/repo", "")
	content := `[
		{"type":"tool","name":"shell","state":{"status":"completed","input":{"command":"python3 - <<'PY'\nprint('.opencode/MEMORY.md')\nPY"},"content":[{"type":"text","text":"script"}]}},
		{"type":"tool","name":"shell","state":{"status":"completed","input":{"command":"cat .opencode/MEMORY.md"},"content":[{"type":"text","text":"` + strings.Repeat("x", 6000) + `"}]}}
	]`
	insertV2Message(t, db, "m1", "s1", 1, `{"content":`+content+`}`)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %+v; want only the cat read", events)
	}
	if events[0].Tool != "shell" || events[0].Path != ".opencode/MEMORY.md" || !events[0].Full {
		t.Errorf("event = %+v; want full cat read", events[0])
	}
}

func TestSessionWorktree_PrefersProjectWorktree(t *testing.T) {
	db := testdb.New(t)
	insertProject(t, db, "p1", "/repo")
	insertV2Session(t, db, "s1", "/stale", "p1")
	if _, err := db.Exec(`INSERT INTO session_v2 (id, directory, title, time_created, time_updated)
		VALUES ('s2','/fallback','no project',1,1)`); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.SessionWorktree(context.Background(), "s1"); err != nil || got != "/repo" {
		t.Fatalf("worktree = %q, err=%v; want /repo", got, err)
	}
	if got, err := st.SessionWorktree(context.Background(), "s2"); err != nil || got != "/fallback" {
		t.Fatalf("fallback worktree = %q, err=%v; want /fallback", got, err)
	}
}

func TestMemoryEvents_UnknownSession_Empty(t *testing.T) {
	db := testdb.New(t)
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "missing")
	if err != nil {
		t.Fatal(err)
	}
	if events == nil || len(events) != 0 {
		t.Fatalf("events = %#v; want empty non-nil", events)
	}
}

func TestMemoryEvents_MalformedPayloadSkipped(t *testing.T) {
	db := testdb.New(t)
	insertV2Session(t, db, "s1", "/repo", "")
	insertV2Message(t, db, "m1", "s1", 1, `{"content": [{"type": "tool"`) // truncated JSON
	st, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	events, err := st.MemoryEvents(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("events = %+v; want none", events)
	}
}
