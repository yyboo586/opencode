package store_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
)

// 001 请求快照 + 人话时间线：v1 / v2 各一套同构 fixture，断言同一组业务字段。
// 数字全部手算，便于反证（改错聚合逻辑必红）。

const (
	tlV1 = "ses_tl_v1"
	tlV2 = "ses_tl_v2"
)

func seedTimelineV1(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO session (id, directory, title, agent, model, cost,
		tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write,
		time_created, time_updated) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		tlV1, "/a", "timeline v1", "build", `{"id":"m","providerID":"p"}`,
		0.5, 1000, 200, 30, 500, 0, 1, 100)

	insM := `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`
	mustExec(t, db, insM, "u1", tlV1, 10, 10, `{"role":"user"}`)
	mustExec(t, db, insM, "a1", tlV1, 20, 20,
		`{"role":"assistant","cost":0.01,"finish":"tool-calls","tokens":{"input":3000,"output":10,"reasoning":2,"cache":{"read":0,"write":0}}}`)
	mustExec(t, db, insM, "a2", tlV1, 30, 30,
		`{"role":"assistant","cost":0.02,"finish":"stop","tokens":{"input":160,"output":20,"reasoning":5,"cache":{"read":3000,"write":0}}}`)
	mustExec(t, db, insM, "u2", tlV1, 40, 40, `{"role":"user"}`)
	mustExec(t, db, insM, "a3", tlV1, 50, 50,
		`{"role":"assistant","finish":"stop","tokens":{"input":200,"output":5,"reasoning":0,"cache":{"read":3200,"write":0}}}`)

	insP := `INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?,?)`
	mustExec(t, db, insP, "p1", "u1", tlV1, 11, 11, `{"type":"text","text":"第一问"}`)
	mustExec(t, db, insP, "p2", "a1", tlV1, 21, 21, `{"type":"text","text":"先看看"}`)
	mustExec(t, db, insP, "p3", "a1", tlV1, 22, 22,
		`{"type":"tool","tool":"shell","state":{"status":"completed","input":{"command":"ls -la\n echo x"},"output":"a\nb"}}`)
	mustExec(t, db, insP, "p4", "a2", tlV1, 31, 31,
		`{"type":"tool","tool":"edit","state":{"status":"completed","input":{"filePath":"/x/main.go"}}}`)
	mustExec(t, db, insP, "p5", "a2", tlV1, 32, 32, `{"type":"patch","files":["/x/a.go","/x/b.go"]}`)
	mustExec(t, db, insP, "p6", "a2", tlV1, 33, 33, `{"type":"text","text":"第一问答案"}`)
	mustExec(t, db, insP, "p7", "a3", tlV1, 51, 51, `{"type":"reasoning","text":"hmm"}`)
}

func seedTimelineV2(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO session_v2 (id, directory, title, agent, model, cost,
		tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write,
		time_created, time_updated) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		tlV2, "/a", "timeline v2", "build", `{"id":"m","providerID":"p"}`,
		0.5, 1000, 200, 30, 500, 0, 1, 100)

	seedV2Message(t, db, "u1", tlV2, "user", 1, 10, `{"text":"第一问"}`)
	seedV2Message(t, db, "a1", tlV2, "assistant", 2, 20, `{
		"cost":0.01,"finish":"tool-calls",
		"tokens":{"input":3000,"output":10,"reasoning":2,"cache":{"read":0,"write":0}},
		"content":[
			{"type":"text","text":"先看看"},
			{"type":"tool","name":"shell","state":{"status":"completed","input":{"command":"ls -la\n echo x"},"output":"a\nb"}}
		]}`)
	seedV2Message(t, db, "a2", tlV2, "assistant", 3, 30, `{
		"cost":0.02,"finish":"stop",
		"tokens":{"input":160,"output":20,"reasoning":5,"cache":{"read":3000,"write":0}},
		"content":[
			{"type":"tool","name":"edit","state":{"status":"completed","input":{"filePath":"/x/main.go"}}},
			{"type":"patch","files":["/x/a.go","/x/b.go"]},
			{"type":"text","text":"第一问答案"}
		]}`)
	seedV2Message(t, db, "u2", tlV2, "user", 4, 40, `{"text":"第二问"}`)
	seedV2Message(t, db, "a3", tlV2, "assistant", 5, 50, `{
		"finish":"stop",
		"tokens":{"input":200,"output":5,"reasoning":0,"cache":{"read":3200,"write":0}},
		"content":[{"type":"reasoning","text":"hmm"}]}`)
}

func TestTimeline_V1(t *testing.T) {
	db := testdb.New(t)
	seedTimelineV1(t, db)
	assertTimeline(t, openStore(t, db), tlV1)
}

func TestTimeline_V2(t *testing.T) {
	db := testdb.New(t)
	seedTimelineV2(t, db)
	assertTimeline(t, openStore(t, db), tlV2)
}

func assertTimeline(t *testing.T, s *store.Store, id string) {
	t.Helper()
	got, err := s.Timeline(context.Background(), id)
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}

	wantTotals := store.TimelineTotals{
		Turns: 2, Steps: 3, ToolCalls: 2,
		PeakContext: 3400, BilledTokens: 1500, Cost: 0.5, ToolOutputBytes: 3,
	}
	if got.Totals != wantTotals {
		t.Fatalf("Totals = %+v; want %+v", got.Totals, wantTotals)
	}

	if len(got.Turns) != 2 {
		t.Fatalf("Turns len = %d; want 2", len(got.Turns))
	}
	turn0 := got.Turns[0]
	if turn0.Index != 0 || turn0.UserID != "u1" || turn0.Text != "第一问" || turn0.Steps != 2 {
		t.Fatalf("turn0 head = %+v", turn0)
	}
	if want := map[string]int{"shell": 1, "edit": 1}; !reflect.DeepEqual(turn0.Tools, want) {
		t.Fatalf("turn0.Tools = %v; want %v", turn0.Tools, want)
	}
	if want := []string{"/x/main.go", "/x/a.go", "/x/b.go"}; !reflect.DeepEqual(turn0.Files, want) {
		t.Fatalf("turn0.Files = %v; want %v", turn0.Files, want)
	}
	if want := []string{"ls -la"}; !reflect.DeepEqual(turn0.Shell, want) {
		t.Fatalf("turn0.Shell = %v; want %v", turn0.Shell, want)
	}
	if turn0.Context != 3160 || turn0.EndIndex != 2 {
		t.Fatalf("turn0 ctx/end = %d/%d; want 3160/2", turn0.Context, turn0.EndIndex)
	}
	if turn0.Answer != "第一问答案" || turn0.AnswerID != "a2" {
		t.Fatalf("turn0 answer = %q/%q", turn0.Answer, turn0.AnswerID)
	}

	turn1 := got.Turns[1]
	if turn1.Index != 3 || turn1.Steps != 1 || turn1.Context != 3400 || turn1.Answer != "" {
		t.Fatalf("turn1 = %+v", turn1)
	}
	if turn1.Tools == nil || turn1.Files == nil || turn1.Shell == nil {
		t.Fatalf("turn1 empty collections must be non-nil: %+v", turn1)
	}

	wantSteps := []store.TimelineStep{
		{Index: 1, ID: "a1", Turn: 0, Context: 3000, Output: 10, Tools: []string{"shell"}},
		{Index: 2, ID: "a2", Turn: 0, Context: 3160, Output: 20, Tools: []string{"edit"}},
		{Index: 4, ID: "a3", Turn: 1, Context: 3400, Output: 5, Tools: []string{}},
	}
	if !reflect.DeepEqual(got.Steps, wantSteps) {
		t.Fatalf("Steps = %+v; want %+v", got.Steps, wantSteps)
	}
}

func TestTimeline_UnknownSession_EmptyNonNil(t *testing.T) {
	s := openStore(t, testdb.New(t))
	got, err := s.Timeline(context.Background(), "ses_nope")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if got.Totals.Turns != 0 || len(got.Turns) != 0 || len(got.Steps) != 0 {
		t.Fatalf("want empty timeline, got %+v", got)
	}
	if got.Turns == nil || got.Steps == nil {
		t.Fatalf("empty slices must be non-nil: %+v", got)
	}
}

func TestRequestHistory_V1(t *testing.T) {
	db := testdb.New(t)
	seedTimelineV1(t, db)
	s := openStore(t, db)

	got, err := s.RequestHistory(context.Background(), tlV1, "a2")
	if err != nil {
		t.Fatalf("RequestHistory: %v", err)
	}
	if got.Index != 2 || got.History.Count != 2 || len(got.History.Items) != 2 {
		t.Fatalf("index/count = %d/%d/%d; want 2/2/2", got.Index, got.History.Count, len(got.History.Items))
	}
	first, second := got.History.Items[0], got.History.Items[1]
	if first.Index != 0 || first.ID != "u1" || first.Role != "user" || first.Summary != "第一问" {
		t.Fatalf("item0 = %+v", first)
	}
	if second.Index != 1 || second.ID != "a1" || second.Role != "assistant" {
		t.Fatalf("item1 = %+v", second)
	}
	// v1 bytes = message.data + Σ part.data
	wantFirst := len(`{"role":"user"}`) + len(`{"type":"text","text":"第一问"}`)
	if first.Bytes != wantFirst {
		t.Fatalf("item0.Bytes = %d; want %d", first.Bytes, wantFirst)
	}
	if want := []string{"shell"}; !reflect.DeepEqual(second.Tools, want) {
		t.Fatalf("item1.Tools = %v; want %v", second.Tools, want)
	}
	if got.History.Bytes != first.Bytes+second.Bytes {
		t.Fatalf("history.Bytes = %d; want %d", got.History.Bytes, first.Bytes+second.Bytes)
	}

	wantActual := store.CallTokens{Input: 160, CacheRead: 3000, Output: 20, Reasoning: 5, Cost: 0.02, Finish: "stop"}
	if got.Actual != wantActual {
		t.Fatalf("Actual = %+v; want %+v", got.Actual, wantActual)
	}
	if got.CacheMiss {
		t.Fatal("CacheMiss = true; want false (cache_read 3000)")
	}
	if len(got.Response) != 3 {
		t.Fatalf("Response len = %d; want 3 (tool/patch/text)", len(got.Response))
	}

	cold, err := s.RequestHistory(context.Background(), tlV1, "a1")
	if err != nil {
		t.Fatalf("RequestHistory(a1): %v", err)
	}
	if cold.History.Count != 1 || !cold.CacheMiss {
		t.Fatalf("a1 history=%d cache_miss=%v; want 1/true", cold.History.Count, cold.CacheMiss)
	}
}

func TestRequestHistory_V2(t *testing.T) {
	db := testdb.New(t)
	seedTimelineV2(t, db)
	s := openStore(t, db)

	got, err := s.RequestHistory(context.Background(), tlV2, "a2")
	if err != nil {
		t.Fatalf("RequestHistory: %v", err)
	}
	if got.Index != 2 || got.History.Count != 2 {
		t.Fatalf("index/count = %d/%d; want 2/2", got.Index, got.History.Count)
	}
	if got.History.Items[0].Summary != "第一问" || got.History.Items[0].Role != "user" {
		t.Fatalf("item0 = %+v", got.History.Items[0])
	}
	// v2 bytes = 整个 message.data（parts 内嵌）
	if want := len(`{"text":"第一问"}`); got.History.Items[0].Bytes != want {
		t.Fatalf("item0.Bytes = %d; want %d", got.History.Items[0].Bytes, want)
	}
	if want := []string{"shell"}; !reflect.DeepEqual(got.History.Items[1].Tools, want) {
		t.Fatalf("item1.Tools = %v; want %v", got.History.Items[1].Tools, want)
	}
}

func TestRequestHistory_UnknownOrNonAssistant_NotFound(t *testing.T) {
	db := testdb.New(t)
	seedTimelineV1(t, db)
	s := openStore(t, db)

	cases := []struct {
		name string
		sid  string
		mid  string
	}{
		{"用户消息不是一次调用", tlV1, "u1"},
		{"未知消息", tlV1, "nope"},
		{"跨会话", tlV2, "a1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.RequestHistory(context.Background(), c.sid, c.mid)
			if !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("err = %v; want ErrNotFound", err)
			}
		})
	}
}
