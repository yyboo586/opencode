package web_test

import (
	"net/http"
	"testing"
)

// 001：request 快照 + timeline 端点的行为契约（v1 fixture）。

func TestAPI_RequestHistory(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/request/"+seeds.M2)
	if code != http.StatusOK {
		t.Fatalf("code = %d; want 200", code)
	}
	if n := body["index"].(float64); n != 1 {
		t.Fatalf("index = %v; want 1", n)
	}
	history := body["history"].(map[string]any)
	if n := history["count"].(float64); n != 1 {
		t.Fatalf("history.count = %v; want 1", n)
	}
	items := history["items"].([]any)
	first := items[0].(map[string]any)
	if first["id"] != seeds.M1 || first["role"] != "user" {
		t.Fatalf("item0 = %v; want %s/user", first, seeds.M1)
	}
	wantBytes := len(`{"role":"user"}`) + len(`{"type":"text","text":"question"}`)
	if n := first["bytes"].(float64); int(n) != wantBytes {
		t.Fatalf("item0.bytes = %v; want %d", n, wantBytes)
	}

	log, ok := body["llm_log"].(map[string]any)
	if !ok {
		t.Fatalf("llm_log missing: %v", body)
	}
	if n := log["index"].(float64); n != 0 {
		t.Fatalf("llm_log.index = %v; want 0", n)
	}
}

func TestAPI_RequestHistory_NotFound(t *testing.T) {
	srv, seeds := newServer(t)

	cases := []struct {
		name string
		url  string
	}{
		{"用户消息不是一次调用", srv.URL + "/api/sessions/" + seeds.S1 + "/request/" + seeds.M1},
		{"未知消息", srv.URL + "/api/sessions/" + seeds.S1 + "/request/msg_nope"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, body := get(t, c.url)
			if code != http.StatusNotFound {
				t.Fatalf("code = %d; want 404 (%v)", code, body)
			}
		})
	}
}

func TestAPI_Timeline(t *testing.T) {
	srv, seeds := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/"+seeds.S1+"/timeline")
	if code != http.StatusOK {
		t.Fatalf("code = %d; want 200", code)
	}
	totals := body["totals"].(map[string]any)
	if totals["turns"].(float64) != 2 || totals["steps"].(float64) != 2 || totals["tool_calls"].(float64) != 1 {
		t.Fatalf("totals = %v; want 2 turns / 2 steps / 1 tool", totals)
	}

	turns := body["turns"].([]any)
	turn0 := turns[0].(map[string]any)
	if turn0["user_id"] != seeds.M1 || turn0["answer"] != "hello" || turn0["answer_id"] != seeds.M2 {
		t.Fatalf("turn0 = %v", turn0)
	}
	turn1 := turns[1].(map[string]any)
	if turn1["user_id"] != seeds.M3 || turn1["answer"] != "" || turn1["steps"].(float64) != 1 {
		t.Fatalf("turn1 = %v", turn1)
	}

	steps := body["steps"].([]any)
	if len(steps) != 2 {
		t.Fatalf("steps len = %d; want 2", len(steps))
	}
	step0 := steps[0].(map[string]any)
	if step0["index"].(float64) != 1 || step0["turn"].(float64) != 0 {
		t.Fatalf("step0 = %v", step0)
	}
	if tools := step0["tools"].([]any); len(tools) != 1 || tools[0] != "bash" {
		t.Fatalf("step0.tools = %v; want [bash]", tools)
	}
}

func TestAPI_Timeline_UnknownSession_Empty(t *testing.T) {
	srv, _ := newServer(t)

	code, body := get(t, srv.URL+"/api/sessions/ses_nope/timeline")
	if code != http.StatusOK {
		t.Fatalf("code = %d; want 200", code)
	}
	if turns := body["turns"].([]any); len(turns) != 0 {
		t.Fatalf("turns = %v; want empty", turns)
	}
	if steps := body["steps"].([]any); len(steps) != 0 {
		t.Fatalf("steps = %v; want empty", steps)
	}
}
