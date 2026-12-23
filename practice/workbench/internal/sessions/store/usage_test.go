package store_test

import (
	"context"
	"database/sql"
	"testing"

	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
)

// usageFixture builds a fixed-time fixture around one UTC day. The store only
// sees the [from,to) bounds, so the day does not need to be a real Shanghai
// calendar day here; the web layer supplies those bounds.
const (
	usageDayStart = int64(1_700_000_000_000)
	usageDayEnd   = usageDayStart + 24*60*60*1000
	usageNow      = usageDayStart + 4_000
)

type usageFixture struct {
	v2, sub, v1, dup, empty string
}

func seedUsage(t *testing.T, db *sql.DB) usageFixture {
	t.Helper()
	f := usageFixture{v2: "ses_v2", sub: "ses_v2_sub", v1: "ses_v1", dup: "ses_dup", empty: "ses_empty"}

	insV2 := `INSERT INTO session_v2
		(id, directory, title, agent, model, cost, tokens_input, tokens_output, tokens_reasoning,
		 tokens_cache_read, tokens_cache_write, time_created, time_updated, parent_id, time_idle)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	insV1 := `INSERT INTO session
		(id, directory, title, agent, model, cost, tokens_input, tokens_output, tokens_reasoning,
		 time_created, time_updated, parent_id)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`

	mustExec(t, db, insV2, f.v2, "/repo", "v2 main", "build", `{"id":"m","providerID":"p"}`, 1.0,
		1000, 100, 5, 7000, 200, usageDayStart, usageDayStart+2000, "", 0)
	mustExec(t, db, insV2, f.sub, "/repo", "v2 sub", "explore", nil, 0.1,
		60, 6, 0, 0, 0, usageDayStart, usageDayStart+3000, f.v2, 0)
	// v1-only session: no session_v2 row, so legacy messages are authoritative.
	mustExec(t, db, insV1, f.v1, "/repo", "v1 only", "build", nil, 0.4,
		40, 4, 0, usageDayStart, usageDayStart+1500, "")
	// Migrated session: both generations exist; v2 is authoritative and the
	// legacy message copies must not be counted again. Its cache-heavy counter
	// makes it sort ahead of the main session in the all-time scope.
	mustExec(t, db, insV2, f.dup, "/repo", "migrated", "build", nil, 0.8,
		800, 80, 0, 9000, 0, usageDayStart, usageDayStart+1800, "", usageDayStart+1800)
	mustExec(t, db, insV1, f.dup, "/repo", "migrated", "build", nil, 0.8,
		800, 80, 0, usageDayStart, usageDayStart+1800, "")
	// No assistant calls, stale update: appears only in the all scope, and is
	// not running despite a zero time_idle.
	mustExec(t, db, insV2, f.empty, "/repo", "empty", "build", nil, 0,
		0, 0, 0, 0, 0, usageDayStart, usageDayStart-20*60*1000, "", 0)

	insM2 := `INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data)
	          VALUES (?,?,?,?,?,?,?)`
	mustExec(t, db, insM2, "m_v2_a", f.v2, "assistant", 0, usageDayStart+1000, usageDayStart+1000,
		`{"tokens":{"input":100,"output":10,"reasoning":5,"cache":{"read":1000,"write":0}}}`)
	mustExec(t, db, insM2, "m_v2_b", f.v2, "assistant", 1, usageDayStart+2000, usageDayStart+2000,
		`{"tokens":{"input":200,"output":20,"reasoning":0,"cache":{"read":2000,"write":0}}}`)
	mustExec(t, db, insM2, "m_v2_user", f.v2, "user", 2, usageDayStart+1500, usageDayStart+1500,
		`{"text":"hi"}`)
	// Outside the day window.
	mustExec(t, db, insM2, "m_v2_old", f.v2, "assistant", 3, usageDayStart-1000, usageDayStart-1000,
		`{"tokens":{"input":999,"output":999,"reasoning":0}}`)
	// Subagent usage is its own row and rolls up only when the caller asks.
	mustExec(t, db, insM2, "m_sub", f.sub, "assistant", 0, usageDayStart+2500, usageDayStart+2500,
		`{"tokens":{"input":50,"output":5,"reasoning":0}}`)
	// Migrated copy: same timestamp, much larger legacy tokens.
	mustExec(t, db, insM2, "m_dup", f.dup, "assistant", 0, usageDayStart+1800, usageDayStart+1800,
		`{"tokens":{"input":7,"output":1,"reasoning":0}}`)
	mustExec(t, db, insM2, "m_empty_user", f.empty, "user", 0, usageDayStart-20*60*1000, usageDayStart-20*60*1000,
		`{"text":"old"}`)

	insM1 := `INSERT INTO message (id, session_id, time_created, time_updated, data)
	          VALUES (?,?,?,?,?)`
	mustExec(t, db, insM1, "m_v1_a", f.v1, usageDayStart+1500, usageDayStart+1500,
		`{"role":"assistant","tokens":{"input":30,"output":3,"reasoning":0,"cache":{"read":400,"write":10}}}`)
	mustExec(t, db, insM1, "m_v1_old", f.v1, usageDayStart-1000, usageDayStart-1000,
		`{"role":"assistant","tokens":{"input":999,"output":999,"reasoning":0}}`)
	mustExec(t, db, insM1, "m_dup_legacy", f.dup, usageDayStart+1800, usageDayStart+1800,
		`{"role":"assistant","tokens":{"input":700,"output":100,"reasoning":0}}`)

	return f
}

func TestListSessionsPage_TodayUsagePerSession(t *testing.T) {
	db := testdb.New(t)
	f := seedUsage(t, db)
	s := openStore(t, db)

	list, err := s.ListSessionsPage(context.Background(), store.SessionFilter{
		Scope: store.ScopeToday, From: usageDayStart, To: usageDayEnd,
		Sort: store.SortUsage, Now: usageNow, Limit: 50,
	})
	if err != nil {
		t.Fatalf("ListSessionsPage: %v", err)
	}
	if list.Total != 4 || len(list.Items) != 4 {
		t.Fatalf("total/items = %d/%d, want 4/4", list.Total, len(list.Items))
	}
	if list.Period.Scope != store.ScopeToday || list.Period.From != usageDayStart || list.Period.To != usageDayEnd {
		t.Fatalf("period = %+v", list.Period)
	}
	if list.Summary.Sessions != 4 || list.Summary.Calls == nil || *list.Summary.Calls != 5 {
		t.Fatalf("summary = %+v, want 4 sessions / 5 calls", list.Summary)
	}
	if list.Summary.Input != 387 || list.Summary.Output != 39 || list.Summary.Reasoning != 5 {
		t.Fatalf("summary tokens = %+v, want 387/39/5", list.Summary)
	}
	if list.Summary.CacheRead != 3400 || list.Summary.CacheWrite != 10 || list.Summary.Total != 3841 {
		t.Fatalf("summary cache/total = %+v, want cache 3400/10, total 3841", list.Summary)
	}

	wantOrder := []string{f.v2, f.v1, f.sub, f.dup}
	for i, want := range wantOrder {
		if list.Items[i].ID != want {
			t.Fatalf("items[%d].ID = %s, want %s (order %v)", i, list.Items[i].ID, want, ids(list.Items))
		}
	}
	wantUsage := map[string]store.Usage{
		f.v2:  {Calls: 2, Input: 300, Output: 30, Reasoning: 5, CacheRead: 3000, Total: 3335},
		f.sub: {Calls: 1, Input: 50, Output: 5, Total: 55},
		f.v1:  {Calls: 1, Input: 30, Output: 3, CacheRead: 400, CacheWrite: 10, Total: 443},
		f.dup: {Calls: 1, Input: 7, Output: 1, Total: 8},
	}
	for _, it := range list.Items {
		if it.Usage == nil || *it.Usage != wantUsage[it.ID] {
			t.Fatalf("%s usage = %+v, want %+v", it.ID, it.Usage, wantUsage[it.ID])
		}
	}
	// Lifetime counters stay intact next to the period slice.
	if got := findSession(t, list.Items, f.v2); got.TokensInput != 1000 || got.TokensOutput != 100 ||
		got.TokensCacheRead != 7000 || got.TokensCacheWrite != 200 {
		t.Fatalf("v2 lifetime tokens = %d/%d cache %d/%d, want 1000/100 cache 7000/200",
			got.TokensInput, got.TokensOutput, got.TokensCacheRead, got.TokensCacheWrite)
	}
	if got := findSession(t, list.Items, f.sub); got.ParentTitle != "v2 main" {
		t.Fatalf("sub parent title = %q, want v2 main", got.ParentTitle)
	}
	if got := findSession(t, list.Items, f.v2); !got.Running {
		t.Fatalf("v2 should be running (time_idle=0, recent update)")
	}
	if got := findSession(t, list.Items, f.dup); got.Running {
		t.Fatalf("dup should not be running (time_idle set)")
	}
}

func TestListSessionsPage_AllUsesSessionTotals(t *testing.T) {
	db := testdb.New(t)
	f := seedUsage(t, db)
	s := openStore(t, db)

	list, err := s.ListSessionsPage(context.Background(), store.SessionFilter{
		Scope: store.ScopeAll, Sort: store.SortUsage, Now: usageNow, Limit: 50,
	})
	if err != nil {
		t.Fatalf("ListSessionsPage: %v", err)
	}
	if list.Total != 5 || len(list.Items) != 5 {
		t.Fatalf("total/items = %d/%d, want 5/5", list.Total, len(list.Items))
	}
	if list.Summary.Sessions != 5 || list.Summary.Calls != nil {
		t.Fatalf("summary = %+v, want 5 sessions and no call total", list.Summary)
	}
	if list.Summary.Input != 1900 || list.Summary.Output != 190 || list.Summary.Reasoning != 5 {
		t.Fatalf("summary tokens = %+v, want 1900/190/5", list.Summary)
	}
	if list.Summary.CacheRead != 16000 || list.Summary.CacheWrite != 200 || list.Summary.Total != 18295 {
		t.Fatalf("summary cache/total = %+v, want cache 16000/200, total 18295", list.Summary)
	}
	// Cache-heavy lifetime counters decide the order: dup's 9000 cache-read
	// tokens push it ahead of the 7000-cache main session.
	wantOrder := []string{f.dup, f.v2, f.sub, f.v1, f.empty}
	if got := ids(list.Items); !equalStrings(got, wantOrder) {
		t.Fatalf("order = %v, want %v", got, wantOrder)
	}
	wantCalls := map[string]int64{f.v2: 3, f.dup: 1, f.sub: 1, f.v1: 2, f.empty: 0}
	wantTotals := map[string]int64{f.v2: 8305, f.dup: 9880, f.sub: 66, f.v1: 44, f.empty: 0}
	for _, it := range list.Items {
		if it.Usage == nil || it.Usage.Calls != wantCalls[it.ID] || it.Usage.Total != wantTotals[it.ID] {
			t.Fatalf("%s usage = %+v, want calls %d total %d", it.ID, it.Usage, wantCalls[it.ID], wantTotals[it.ID])
		}
	}
	if got := findSession(t, list.Items, f.empty); got.Running {
		t.Fatalf("stale empty session should not be running")
	}
}

func TestListSessionsPage_TopOnlyAndSummaryFollowFilter(t *testing.T) {
	db := testdb.New(t)
	f := seedUsage(t, db)
	s := openStore(t, db)

	list, err := s.ListSessionsPage(context.Background(), store.SessionFilter{
		Scope: store.ScopeToday, From: usageDayStart, To: usageDayEnd,
		Sort: store.SortUsage, TopOnly: true, Now: usageNow, Limit: 50,
	})
	if err != nil {
		t.Fatalf("ListSessionsPage: %v", err)
	}
	if list.Total != 3 || list.Summary.Sessions != 3 {
		t.Fatalf("top-only total/summary = %d/%d, want 3/3", list.Total, list.Summary.Sessions)
	}
	for _, it := range list.Items {
		if it.ID == f.sub {
			t.Fatalf("subagent row should be hidden: %v", ids(list.Items))
		}
	}
	if list.Summary.Input != 337 || list.Summary.Output != 34 || list.Summary.Total != 3786 {
		t.Fatalf("top-only summary = %+v, want input 337 / output 34 / total 3786", list.Summary)
	}

	list, err = s.ListSessionsPage(context.Background(), store.SessionFilter{
		Scope: store.ScopeToday, From: usageDayStart, To: usageDayEnd,
		Sort: store.SortRecent, Q: "sub", Now: usageNow, Limit: 50,
	})
	if err != nil {
		t.Fatalf("ListSessionsPage (search): %v", err)
	}
	if list.Total != 1 || list.Summary.Sessions != 1 || list.Summary.Input != 50 || list.Summary.Total != 55 {
		t.Fatalf("search summary = %+v, want 1 session / input 50 / total 55", list.Summary)
	}
}

func TestListSessionsPage_SortRecent(t *testing.T) {
	db := testdb.New(t)
	f := seedUsage(t, db)
	s := openStore(t, db)

	list, err := s.ListSessionsPage(context.Background(), store.SessionFilter{
		Scope: store.ScopeToday, From: usageDayStart, To: usageDayEnd,
		Sort: store.SortRecent, Now: usageNow, Limit: 50,
	})
	if err != nil {
		t.Fatalf("ListSessionsPage: %v", err)
	}
	want := []string{f.sub, f.v2, f.dup, f.v1}
	if got := ids(list.Items); !equalStrings(got, want) {
		t.Fatalf("recent order = %v, want %v", got, want)
	}
}

func TestListSessions_IgnoresUsageFields(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	items, total, err := s.ListSessions(context.Background(), store.SessionFilter{Limit: 50, Scope: store.ScopeToday})
	if err != nil || total != 3 {
		t.Fatalf("ListSessions: total=%d err=%v, want 3", total, err)
	}
	for _, it := range items {
		if it.Usage != nil || it.ParentTitle != "" || it.Running {
			t.Fatalf("legacy ListSessions should not attach usage: %+v", it)
		}
	}
}

func findSession(t *testing.T, items []store.Session, id string) store.Session {
	t.Helper()
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("session %s not found in %v", id, ids(items))
	return store.Session{}
}

func ids(items []store.Session) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
