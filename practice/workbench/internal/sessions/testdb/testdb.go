package testdb

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE project (
	id TEXT PRIMARY KEY, worktree TEXT
);
CREATE TABLE session (
	id TEXT PRIMARY KEY, directory TEXT, title TEXT, agent TEXT, model TEXT, cost REAL,
	tokens_input INTEGER, tokens_output INTEGER, tokens_reasoning INTEGER,
	tokens_cache_read INTEGER, tokens_cache_write INTEGER,
	time_created INTEGER, time_updated INTEGER, parent_id TEXT, project_id TEXT
);
CREATE TABLE message (
	id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT
);
CREATE INDEX message_session_time_created_id_idx ON message(session_id, time_created, id);
CREATE TABLE part (
	id TEXT PRIMARY KEY, message_id TEXT, session_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT
);
CREATE INDEX part_message_id_id_idx ON part(message_id, id);
CREATE TABLE todo (
	session_id TEXT, content TEXT, status TEXT, priority TEXT, position INTEGER,
	time_created INTEGER, time_updated INTEGER
);
CREATE INDEX todo_session_idx ON todo(session_id);

-- v2 表：opencode ≥2.0 新会话写这里（旧表停写但保留）。部件在 2.4.1 前内嵌
-- 在 assistant 消息的 $.content 数组，2.4.1 起移到 session_part（ordinal 定序）。
CREATE TABLE session_v2 (
	id TEXT PRIMARY KEY, directory TEXT, title TEXT, agent TEXT, model TEXT, cost REAL,
	tokens_input INTEGER, tokens_output INTEGER, tokens_reasoning INTEGER,
	tokens_cache_read INTEGER, tokens_cache_write INTEGER,
	time_created INTEGER, time_updated INTEGER, parent_id TEXT, project_id TEXT,
	time_idle INTEGER
);
CREATE TABLE session_message (
	id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER,
	time_created INTEGER, time_updated INTEGER, data TEXT
);
CREATE INDEX session_message_session_seq_idx ON session_message(session_id, seq);
CREATE INDEX session_message_session_type_seq_idx ON session_message(session_id, type, seq);
CREATE INDEX session_message_time_created_idx ON session_message(time_created);
CREATE TABLE session_part (
	message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL,
	type TEXT, call_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT NOT NULL,
	PRIMARY KEY (message_id, ordinal)
);
CREATE INDEX session_part_session_message_idx ON session_part(session_id, message_id, ordinal);
`

// New creates a temp-file SQLite DB with the opencode schema subset.
// The file lives in t.TempDir() and is removed by the test framework.
func New(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return db
}

type Seeds struct{ S1, S2, S3, M1, M2, M3 string }

// Seed inserts 3 sessions (S1 dir=/a agent=build model glm-5.3 "fix login bug";
// S2 dir=/a agent=plan model deepseek-v4 "design cache"; S3 dir=/b agent=build
// model NULL "random notes"), 3 messages on S1 (M1 user@10, M2 assistant@20,
// M3 user@30; M2 has step-start+text+tool+patch parts, M1 one text part), and
// 2 todos on S1 (positions 0,1).
func Seed(t *testing.T, db *sql.DB) Seeds {
	t.Helper()
	seeds := Seeds{S1: "ses_1", S2: "ses_2", S3: "ses_3", M1: "msg_1", M2: "msg_2", M3: "msg_3"}
	insS := `INSERT INTO session (id, directory, title, agent, model, cost, tokens_input, tokens_output, time_created, time_updated)
	         VALUES (?,?,?,?,?,?,?,?,?,?)`
	must(t, db, insS, seeds.S1, "/a", "fix login bug", "build", `{"id":"glm-5.3","providerID":"p1"}`, 0.5, 10, 20, 1, 300)
	must(t, db, insS, seeds.S2, "/a", "design cache", "plan", `{"id":"deepseek-v4","providerID":"p2"}`, 0, 0, 0, 2, 200)
	must(t, db, insS, seeds.S3, "/b", "random notes", "build", nil, 0, 0, 0, 3, 100)
	insM := `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`
	must(t, db, insM, seeds.M1, seeds.S1, 10, 10, `{"role":"user"}`)
	must(t, db, insM, seeds.M2, seeds.S1, 20, 20, `{"role":"assistant","modelID":"glm-5.3"}`)
	must(t, db, insM, seeds.M3, seeds.S1, 30, 30, `{"role":"user"}`)
	insP := `INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?,?)`
	must(t, db, insP, "prt_a", seeds.M2, seeds.S1, 21, 21, `{"type":"step-start"}`)
	must(t, db, insP, "prt_b", seeds.M2, seeds.S1, 22, 22, `{"type":"text","text":"hello"}`)
	must(t, db, insP, "prt_c", seeds.M2, seeds.S1, 23, 23, `{"type":"tool","tool":"bash","callID":"c1","state":{"status":"completed","input":{"command":"ls"},"output":"file.txt"}}`)
	must(t, db, insP, "prt_d", seeds.M2, seeds.S1, 24, 24, `{"type":"patch","hash":"h1","files":["/x/main.go"]}`)
	must(t, db, insP, "prt_e", seeds.M1, seeds.S1, 11, 11, `{"type":"text","text":"question"}`)
	insT := `INSERT INTO todo (session_id, content, status, priority, position, time_created, time_updated) VALUES (?,?,?,?,?,?,?)`
	must(t, db, insT, seeds.S1, "step one", "completed", "high", 0, 1, 1)
	must(t, db, insT, seeds.S1, "step two", "pending", "medium", 1, 1, 1)
	return seeds
}

func must(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("seed %q: %v", q, err)
	}
}
