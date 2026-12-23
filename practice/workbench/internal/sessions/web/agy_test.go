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

func newDualMux(t *testing.T) (http.Handler, string) {
	t.Helper()
	db := testdb.New(t)
	testdb.Seed(t, db)
	var seq int
	var name, dbFile string
	if err := db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &dbFile); err != nil {
		t.Fatalf("pragma database_list: %v", err)
	}

	brainDir := t.TempDir()
	cid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	logDir := filepath.Join(brainDir, cid, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	lines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-19T02:20:40Z","content":"<USER_REQUEST>\nagy web test\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-19T02:20:41Z","model":"gemini-4-neon","input_tokens":100,"output_tokens":50,"content":"done"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "transcript.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	st, err := store.OpenSources(dbFile, brainDir)
	if err != nil {
		t.Fatalf("OpenSources: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	lr := logfile.OpenDir(t.TempDir())
	return web.New(st, lr, realTestClock()).Mux(), cid
}

func TestSessions_SourceFilter(t *testing.T) {
	mux, cid := newDualMux(t)

	t.Run("source=agy 仅返回 agy 会话", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/sessions?scope=all&source=agy", nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Total int `json:"total"`
			Items []struct {
				ID     string `json:"id"`
				Source string `json:"source"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Total != 1 || len(body.Items) != 1 || body.Items[0].ID != cid || body.Items[0].Source != "agy" {
			t.Fatalf("got = %+v, want only agy %s", body, cid)
		}
	})

	t.Run("source=opencode 仅返回 opencode 会话", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/sessions?scope=all&source=opencode", nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Total int `json:"total"`
			Items []struct {
				Source string `json:"source"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Total != 3 {
			t.Fatalf("total = %d, want 3", body.Total)
		}
		for _, it := range body.Items {
			if it.Source != "opencode" {
				t.Errorf("unexpected source %q", it.Source)
			}
		}
	})

	t.Run("非法 source 参数返回 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/sessions?scope=all&source=unknown", nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})
}

func TestSessions_AgyReadOnlyReturns405(t *testing.T) {
	mux, cid := newDualMux(t)

	t.Run("PATCH agy 会话返回 405", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/sessions/"+cid, strings.NewReader(`{"title":"x"}`))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("PATCH status = %d body=%s, want 405", rec.Code, rec.Body.String())
		}
	})

	t.Run("DELETE agy 会话返回 405", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodDelete, "/api/sessions/"+cid, nil)
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("DELETE status = %d body=%s, want 405", rec.Code, rec.Body.String())
		}
	})
}
