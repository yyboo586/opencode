package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/internal/sessions/testdb"
)

func writeAgyTranscript(t *testing.T, brainDir, cid string, lines []string) string {
	t.Helper()
	dir := filepath.Join(brainDir, cid, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	p := filepath.Join(dir, "transcript.jsonl")
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func sampleAgyLines() []string {
	return []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:20:40Z","content":"<USER_REQUEST>\n检查 MEMORY.md 并修 bug\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-12-19T10:20:40+08:00.\n</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:20:41Z","model":"gemini-4-neon-high","input_tokens":3000,"cache_read_tokens":0,"output_tokens":200,"thinking":"先读记忆与代码","tool_calls":[{"name":"read_file","args":{"Path":"\"/repo/.opencode/MEMORY.md\""}},{"name":"run_command","args":{"CommandLine":"\"go test ./...\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-19T02:20:42Z","content":"MEMORY.md content here"}`,
		`{"step_index":3,"source":"MODEL","type":"GENERIC","status":"ERROR","exit_code":1,"error":"test failed","created_at":"2026-12-19T02:20:43Z","content":"FAIL pkg/foo"}`,
		`{"step_index":4,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:20:45Z","model":"gemini-4-neon-high","input_tokens":1200,"cache_read_tokens":3000,"output_tokens":350,"tool_calls":[{"name":"edit_file","args":{"Path":"\"/repo/main.go\""}}],"content":"已经定位并修复。"}`,
		`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-19T02:20:46Z","content":"edit ok"}`,
		`{"step_index":6,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:25:00Z","content":"<USER_REQUEST>\n更新 tracking 记录\n</USER_REQUEST>"}`,
		`{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:25:05Z","model":"gemini-4-neon-high","input_tokens":800,"cache_read_tokens":4000,"output_tokens":150,"tool_calls":[{"name":"write_file","args":{"Path":"\"/repo/.opencode/tracking/fix.md\""}}],"content":"已写入 tracking。"}`,
		`{"step_index":8,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-19T02:25:06Z","content":"write ok"}`,
	}
}

func sqliteFilePath(t *testing.T, dbPathSeed bool) string {
	t.Helper()
	db := testdb.New(t)
	if dbPathSeed {
		testdb.Seed(t, db)
	}
	var seq int
	var name, file string
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &file); err != nil {
		t.Fatalf("pragma database_list: %v", err)
	}
	return file
}

func TestOpenSources_BothMissingReturnsError(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "nope.db")
	missingAgy := filepath.Join(t.TempDir(), "nope-brain")

	st, err := OpenSources(missingDB, missingAgy)
	if err == nil {
		st.Close()
		t.Fatal("expected error when both opencode db and agy dir are missing, got nil")
	}
}

func TestOpenSources_AgyOnlyListMetaAndScopes(t *testing.T) {
	brainDir := t.TempDir()
	cid1 := "11111111-1111-1111-1111-111111111111"
	cid2 := "22222222-2222-2222-2222-222222222222"
	writeAgyTranscript(t, brainDir, cid1, sampleAgyLines())
	writeAgyTranscript(t, brainDir, cid2, []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-10T01:00:00Z","content":"旧会话问题"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-10T01:00:02Z","model":"gemini-4-carbon","input_tokens":500,"cache_read_tokens":100,"output_tokens":50,"content":"旧回复"}`,
	})

	st, err := OpenSources(filepath.Join(t.TempDir(), "missing.db"), brainDir)
	if err != nil {
		t.Fatalf("OpenSources agy-only: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	meta, err := st.Meta(ctx)
	if err != nil {
		t.Fatalf("Meta: %v", err)
	}
	if len(meta.Months) != 2 || meta.Months[0].Value != "2026-11" || meta.Months[1].Value != "2026-12" {
		t.Fatalf("Meta.Months = %+v, want [2026-11, 2026-12]", meta.Months)
	}

	now, _ := time.Parse(time.RFC3339, "2026-12-19T02:28:00Z")
	allPage, err := st.ListSessionsPage(ctx, SessionFilter{Scope: ScopeAll, Sort: SortUsage, Now: now.UnixMilli()})
	if err != nil {
		t.Fatalf("ListSessionsPage all: %v", err)
	}
	if allPage.Total != 2 || len(allPage.Items) != 2 {
		t.Fatalf("allPage total=%d items=%d, want 2", allPage.Total, len(allPage.Items))
	}
	// cid1 total = (3000+1200+800) + (0+3000+4000) + (200+350+150) = 12700
	first := allPage.Items[0]
	if first.ID != cid1 {
		t.Fatalf("first.ID = %q, want %q", first.ID, cid1)
	}
	if first.Source != SourceAgy {
		t.Errorf("first.Source = %q, want %q", first.Source, SourceAgy)
	}
	if first.Title != "检查 MEMORY.md 并修 bug" {
		t.Errorf("first.Title = %q, want cleaned USER_REQUEST", first.Title)
	}
	if first.ModelID != "gemini-4-neon-high" || first.ProviderID != "antigravity" || first.Agent != "agy" {
		t.Errorf("first metadata = model:%q provider:%q agent:%q", first.ModelID, first.ProviderID, first.Agent)
	}
	if first.MessageCount != 5 {
		t.Errorf("first.MessageCount = %d, want 5 (2 user + 3 assistant)", first.MessageCount)
	}
	if !first.Running {
		t.Errorf("first.Running = false, want true (within 10m of Now)")
	}
	if first.Usage == nil || first.Usage.Input != 5000 || first.Usage.CacheRead != 7000 || first.Usage.Output != 700 || first.Usage.Total != 12700 || first.Usage.Calls != 3 {
		t.Errorf("first.Usage = %+v, want in=5000 cache_read=7000 out=700 total=12700 calls=3", first.Usage)
	}

	// Today scope [2026-12-19T00:00Z, 2026-12-20T00:00Z) should only include cid1.
	from, _ := time.Parse(time.RFC3339, "2026-12-19T00:00:00Z")
	to, _ := time.Parse(time.RFC3339, "2026-12-20T00:00:00Z")
	todayPage, err := st.ListSessionsPage(ctx, SessionFilter{
		Scope: ScopeToday, Sort: SortRecent, From: from.UnixMilli(), To: to.UnixMilli(), Now: now.UnixMilli(),
	})
	if err != nil {
		t.Fatalf("ListSessionsPage today: %v", err)
	}
	if todayPage.Total != 1 || len(todayPage.Items) != 1 || todayPage.Items[0].ID != cid1 {
		t.Fatalf("todayPage = total:%d items:%+v, want only %s", todayPage.Total, todayPage.Items, cid1)
	}
	if todayPage.Summary.Calls == nil || *todayPage.Summary.Calls != 3 || todayPage.Summary.Total != 12700 {
		t.Errorf("todayPage.Summary = %+v, want calls=3 total=12700", todayPage.Summary)
	}

	// Query and month filter
	qPage, err := st.ListSessionsPage(ctx, SessionFilter{Scope: ScopeAll, Q: "旧会话", Month: "2026-11"})
	if err != nil {
		t.Fatalf("ListSessionsPage filter: %v", err)
	}
	if qPage.Total != 1 || qPage.Items[0].ID != cid2 {
		t.Fatalf("qPage = total:%d items:%+v, want only %s", qPage.Total, qPage.Items, cid2)
	}
}

func TestOpenSources_DualSourceMergeAndFilter(t *testing.T) {
	dbFile := sqliteFilePath(t, true)
	brainDir := t.TempDir()
	cid := "33333333-3333-3333-3333-333333333333"
	writeAgyTranscript(t, brainDir, cid, sampleAgyLines())

	st, err := OpenSources(dbFile, brainDir)
	if err != nil {
		t.Fatalf("OpenSources dual: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	merged, err := st.ListSessionsPage(ctx, SessionFilter{Scope: ScopeAll, Sort: SortRecent})
	if err != nil {
		t.Fatalf("ListSessionsPage merged: %v", err)
	}
	// 3 opencode sessions + 1 agy session = 4
	if merged.Total != 4 || len(merged.Items) != 4 {
		t.Fatalf("merged total=%d len=%d, want 4", merged.Total, len(merged.Items))
	}
	if merged.Items[0].ID != cid || merged.Items[0].Source != SourceAgy {
		t.Errorf("merged.Items[0] = (%q, %q), want (%q, %q)", merged.Items[0].ID, merged.Items[0].Source, cid, SourceAgy)
	}
	if merged.Items[1].Source != SourceOpenCode {
		t.Errorf("merged.Items[1].Source = %q, want %q", merged.Items[1].Source, SourceOpenCode)
	}

	onlyAgy, err := st.ListSessionsPage(ctx, SessionFilter{Scope: ScopeAll, Source: SourceAgy})
	if err != nil {
		t.Fatalf("filter source=agy: %v", err)
	}
	if onlyAgy.Total != 1 || onlyAgy.Items[0].ID != cid {
		t.Fatalf("onlyAgy = %+v, want only %s", onlyAgy.Items, cid)
	}

	onlyOC, err := st.ListSessionsPage(ctx, SessionFilter{Scope: ScopeAll, Source: SourceOpenCode})
	if err != nil {
		t.Fatalf("filter source=opencode: %v", err)
	}
	if onlyOC.Total != 3 {
		t.Fatalf("onlyOC.Total = %d, want 3", onlyOC.Total)
	}
	for _, it := range onlyOC.Items {
		if it.Source != SourceOpenCode {
			t.Errorf("unexpected source %q for %s", it.Source, it.ID)
		}
	}
}

func TestAgySession_DetailMessagesAndToolPairing(t *testing.T) {
	brainDir := t.TempDir()
	cid := "44444444-4444-4444-4444-444444444444"
	writeAgyTranscript(t, brainDir, cid, sampleAgyLines())

	st, err := OpenSources(filepath.Join(t.TempDir(), "missing.db"), brainDir)
	if err != nil {
		t.Fatalf("OpenSources: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	sess, todos, err := st.SessionDetail(ctx, cid)
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if sess.ID != cid || sess.Source != SourceAgy || sess.MessageCount != 5 {
		t.Errorf("sess = %+v", sess)
	}
	if todos == nil || len(todos) != 0 {
		t.Errorf("todos = %#v, want empty non-nil slice", todos)
	}

	if _, _, err := st.SessionDetail(ctx, "unknown-id"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown detail err = %v, want ErrNotFound", err)
	}

	msgs, total, err := st.Messages(ctx, cid, 2, 0)
	if err != nil {
		t.Fatalf("Messages page 1: %v", err)
	}
	if total != 5 || len(msgs) != 2 {
		t.Fatalf("Messages page 1 total=%d len=%d, want 5, 2", total, len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].ID != "step_0" {
		t.Errorf("msgs[0] = role:%q id:%q, want user/step_0", msgs[0].Role, msgs[0].ID)
	}
	if msgs[1].Role != "assistant" || msgs[1].ID != "step_1" {
		t.Errorf("msgs[1] = role:%q id:%q, want assistant/step_1", msgs[1].Role, msgs[1].ID)
	}
	// step_1 has thinking + 2 tool calls (read_file completed, run_command error)
	if len(msgs[1].Parts) != 3 {
		t.Fatalf("msgs[1].Parts len = %d, want 3 (reasoning + 2 tools)", len(msgs[1].Parts))
	}
	var p0 struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(msgs[1].Parts[0], &p0); err != nil || p0.Type != "reasoning" || p0.Text != "先读记忆与代码" {
		t.Errorf("part[0] = %+v err=%v", p0, err)
	}
	var p1, p2 struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		State struct {
			Status string         `json:"status"`
			Input  map[string]any `json:"input"`
			Output string         `json:"output"`
		} `json:"state"`
	}
	if err := json.Unmarshal(msgs[1].Parts[1], &p1); err != nil {
		t.Fatalf("unmarshal part[1]: %v", err)
	}
	if p1.Type != "tool" || p1.Name != "read_file" || p1.State.Status != "completed" || p1.State.Output != "MEMORY.md content here" {
		t.Errorf("part[1] = %+v", p1)
	}
	if gotPath, _ := p1.State.Input["Path"].(string); gotPath != "/repo/.opencode/MEMORY.md" {
		t.Errorf("part[1].Input.Path = %q, want unquoted /repo/.opencode/MEMORY.md", gotPath)
	}
	if err := json.Unmarshal(msgs[1].Parts[2], &p2); err != nil {
		t.Fatalf("unmarshal part[2]: %v", err)
	}
	if p2.Name != "run_command" || p2.State.Status != "error" || !strings.Contains(p2.State.Output, "FAIL pkg/foo") {
		t.Errorf("part[2] = %+v", p2)
	}
}

func TestAgySession_RequestTimelineContextAndMemory(t *testing.T) {
	brainDir := t.TempDir()
	cid := "55555555-5555-5555-5555-555555555555"
	writeAgyTranscript(t, brainDir, cid, sampleAgyLines())

	st, err := OpenSources(filepath.Join(t.TempDir(), "missing.db"), brainDir)
	if err != nil {
		t.Fatalf("OpenSources: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	// RequestHistory on assistant step_4 (index 2: after step_0 user and step_1 assistant)
	rh, err := st.RequestHistory(ctx, cid, "step_4")
	if err != nil {
		t.Fatalf("RequestHistory: %v", err)
	}
	if rh.Index != 2 || rh.History.Count != 2 || rh.Actual.Input != 1200 || rh.Actual.CacheRead != 3000 || rh.Actual.Output != 350 {
		t.Errorf("RequestHistory = %+v", rh)
	}
	if rh.CacheMiss {
		t.Errorf("step_4 CacheMiss = true, want false (cache_read=3000)")
	}
	// Non-assistant id -> ErrNotFound
	if _, err := st.RequestHistory(ctx, cid, "step_0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RequestHistory on user msg err = %v, want ErrNotFound", err)
	}

	// Timeline
	tl, err := st.Timeline(ctx, cid)
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if tl.Totals.Turns != 2 || tl.Totals.Steps != 3 || tl.Totals.ToolCalls != 4 || tl.Totals.PeakContext != 4800 || tl.Totals.BilledTokens != 12000 {
		t.Errorf("Timeline.Totals = %+v, want turns=2 steps=3 tools=4 peak=4800 billed=12000", tl.Totals)
	}
	if len(tl.Turns) != 2 || len(tl.Turns[0].Files) != 1 || tl.Turns[0].Files[0] != "/repo/main.go" {
		t.Errorf("Turn[0].Files = %+v, want [/repo/main.go]", tl.Turns[0].Files)
	}
	if len(tl.Turns[0].Shell) != 1 || tl.Turns[0].Shell[0] != "go test ./..." {
		t.Errorf("Turn[0].Shell = %+v, want [go test ./...]", tl.Turns[0].Shell)
	}

	// ContextStats
	cs, err := st.ContextStats(ctx, cid)
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}
	if len(cs.Tokens) != 3 || cs.Tokens[0].MessageID != "step_1" || cs.Tokens[2].MessageID != "step_7" {
		t.Errorf("ContextStats.Tokens = %+v", cs.Tokens)
	}
	if len(cs.Tools) != 4 {
		t.Errorf("ContextStats.Tools len = %d, want 4 distinct tools", len(cs.Tools))
	}

	// MemoryEvents
	evs, err := st.MemoryEvents(ctx, cid)
	if err != nil {
		t.Fatalf("MemoryEvents: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("MemoryEvents = %+v, want 2 (read MEMORY.md + write tracking/fix.md)", evs)
	}
	if evs[0].Kind != "read" || evs[0].Scope != "memory" || evs[1].Kind != "write" || evs[1].Scope != "doc" {
		t.Errorf("MemoryEvents = %+v", evs)
	}
}

func TestAgySession_ReadOnlyAndCacheRefresh(t *testing.T) {
	brainDir := t.TempDir()
	cid := "66666666-6666-6666-6666-666666666666"
	p := writeAgyTranscript(t, brainDir, cid, []string{
		`not-valid-json`,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:00:00Z","content":"第一版"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:00:01Z","model":"gemini-4-neon","input_tokens":100,"output_tokens":20,"content":"ok"}`,
	})

	st, err := OpenSources(filepath.Join(t.TempDir(), "missing.db"), brainDir)
	if err != nil {
		t.Fatalf("OpenSources: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	if err := st.RenameSession(ctx, cid, "new"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("RenameSession agy err = %v, want ErrReadOnly", err)
	}
	if err := st.DeleteSession(ctx, cid); !errors.Is(err, ErrReadOnly) {
		t.Errorf("DeleteSession agy err = %v, want ErrReadOnly", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("transcript should remain untouched after delete attempt: %v", err)
	}

	// Update file with a new turn and future mtime -> cache must refresh.
	updated := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:00:00Z","content":"第一版"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:00:01Z","model":"gemini-4-neon","input_tokens":100,"output_tokens":20,"content":"ok"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:01:00Z","content":"第二轮追问"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(updated), 0o644); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)

	_, total, err := st.Messages(ctx, cid, 50, 0)
	if err != nil {
		t.Fatalf("Messages after update: %v", err)
	}
	if total != 3 {
		t.Errorf("Messages total after cache refresh = %d, want 3", total)
	}
}
