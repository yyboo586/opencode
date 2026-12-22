package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"workbench/internal/sessions/store"
	"workbench/internal/sessions/testdb"
)

func TestOpen_MissingFile_ReturnsError(t *testing.T) {
	_, err := store.Open(filepath.Join(t.TempDir(), "nope.db"))
	if err == nil {
		t.Fatal("Open() on missing file: err = nil, want error")
	}
}

func openStore(t *testing.T, db *sql.DB) *store.Store {
	t.Helper()
	s, err := store.OpenFromDB(db)
	if err != nil {
		t.Fatalf("OpenFromDB: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestListSessions_Table(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	cases := []struct {
		name   string
		filter store.SessionFilter
		total  int
		first  string
		count  int
	}{
		{"无过滤按 time_updated 降序返回全部", store.SessionFilter{Limit: 50}, 3, seeds.S1, 3},
		{"directory 过滤", store.SessionFilter{Dir: "/a", Limit: 50}, 2, seeds.S1, 2},
		{"仓库名过滤命中 basename", store.SessionFilter{Repo: "a", Limit: 50}, 2, seeds.S1, 2},
		{"仓库名无命中", store.SessionFilter{Repo: "nope", Limit: 50}, 0, "", 0},
		{"标题模糊匹配", store.SessionFilter{Q: "login", Limit: 50}, 1, seeds.S1, 1},
		{"月份过滤命中全部", store.SessionFilter{Month: "1970-01", Limit: 50}, 3, seeds.S1, 3},
		{"月份过滤无命中", store.SessionFilter{Month: "1970-02", Limit: 50}, 0, "", 0},
		{"offset 翻页 total 不变", store.SessionFilter{Limit: 2, Offset: 2}, 3, seeds.S3, 1},
		{"limit=0 默认 50", store.SessionFilter{}, 3, seeds.S1, 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items, total, err := s.ListSessions(ctx, c.filter)
			if err != nil {
				t.Fatalf("ListSessions: %v", err)
			}
			if total != c.total {
				t.Fatalf("total = %d, want %d", total, c.total)
			}
			if len(items) != c.count {
				t.Fatalf("len(items) = %d, want %d", len(items), c.count)
			}
			if c.count > 0 && items[0].ID != c.first {
				t.Fatalf("items[0].ID = %s, want %s", items[0].ID, c.first)
			}
		})
	}

	t.Run("行字段完整断言", func(t *testing.T) {
		items, total, err := s.ListSessions(ctx, store.SessionFilter{Dir: "/a"})
		if err != nil || total != 2 {
			t.Fatalf("ListSessions: items=%d total=%d err=%v", len(items), total, err)
		}
		got := items[0]
		want := store.Session{
			ID: seeds.S1, Source: store.SourceOpenCode, Title: "fix login bug", Directory: "/a", Agent: "build",
			ModelID: "glm-5.3", ProviderID: "p1", Cost: 0.5,
			TokensInput: 10, TokensOutput: 20,
			TimeCreated: 1, TimeUpdated: 300, MessageCount: 3,
		}
		if got != want {
			t.Fatalf("session = %+v, want %+v", got, want)
		}
	})
}

func TestListSessions_InvalidMonth_ReturnsErrInvalidMonth(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	for _, m := range []string{"2026-13", "2026-1", "abc", "2026-01-05"} {
		_, _, err := s.ListSessions(context.Background(), store.SessionFilter{Month: m})
		if !errors.Is(err, store.ErrInvalidMonth) {
			t.Fatalf("month %q: err = %v, want ErrInvalidMonth", m, err)
		}
	}
}

func TestMeta_Table(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	m, err := s.Meta(context.Background())
	if err != nil {
		t.Fatalf("Meta: %v", err)
	}
	wantDirs := []store.Facet{{Value: "/a", Count: 2}, {Value: "/b", Count: 1}}
	if !reflect.DeepEqual(m.Dirs, wantDirs) {
		t.Fatalf("dirs = %+v, want %+v", m.Dirs, wantDirs)
	}
	wantRepos := []store.Facet{{Value: "a", Count: 2}, {Value: "b", Count: 1}}
	if !reflect.DeepEqual(m.Repos, wantRepos) {
		t.Fatalf("repos = %+v, want %+v", m.Repos, wantRepos)
	}
	wantMonths := []store.Facet{{Value: "1970-01", Count: 3}}
	if !reflect.DeepEqual(m.Months, wantMonths) {
		t.Fatalf("months = %+v, want %+v", m.Months, wantMonths)
	}
}

func TestRepoFilter_MergesSameBasenameAcrossPathPrefixes(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	insS := `INSERT INTO session (id, directory, title, agent, model, cost, tokens_input, tokens_output, time_created, time_updated)
	         VALUES (?,?,?,?,?,?,?,?,?,?)`
	mustExec(t, db, insS, "ses_m1", "/mnt/x/repoA", "one", "build", nil, 0, 0, 0, 10, 100)
	mustExec(t, db, insS, "ses_m2", "/home/other/repoA", "two", "build", nil, 0, 0, 0, 11, 101)

	items, total, err := s.ListSessions(ctx, store.SessionFilter{Repo: "repoA", Limit: 50})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("repo filter: total=%d len=%d err=%v, want 2/2（两个路径前缀都命中）", total, len(items), err)
	}
	for _, it := range items {
		if it.Directory != "/mnt/x/repoA" && it.Directory != "/home/other/repoA" {
			t.Fatalf("unexpected directory %q", it.Directory)
		}
	}

	m, err := s.Meta(ctx)
	if err != nil {
		t.Fatalf("Meta: %v", err)
	}
	wantRepos := []store.Facet{{Value: "a", Count: 2}, {Value: "b", Count: 1}, {Value: "repoA", Count: 2}}
	if !reflect.DeepEqual(m.Repos, wantRepos) {
		t.Fatalf("repos = %+v, want %+v（同 basename 不同前缀合并计数）", m.Repos, wantRepos)
	}
}

func TestSessionDetail_Found_ReturnsRowAndTodos(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)

	sess, todos, err := s.SessionDetail(context.Background(), seeds.S1)
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if sess.ID != seeds.S1 || sess.Title != "fix login bug" || sess.MessageCount != 3 ||
		sess.ModelID != "glm-5.3" || sess.Directory != "/a" {
		t.Fatalf("session = %+v", sess)
	}
	if len(todos) != 2 ||
		todos[0].Content != "step one" || todos[0].Status != "completed" || todos[0].Position != 0 ||
		todos[1].Content != "step two" || todos[1].Status != "pending" || todos[1].Position != 1 {
		t.Fatalf("todos = %+v", todos)
	}
}

func TestSessionDetail_UnknownID_ReturnsErrNotFound(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	_, _, err := s.SessionDetail(context.Background(), "ses_missing")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestSessionDetail_NoTodos_ReturnsEmptyNonNil(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)

	_, todos, err := s.SessionDetail(context.Background(), seeds.S3)
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if todos == nil || len(todos) != 0 {
		t.Fatalf("todos = %#v, want empty non-nil", todos)
	}
}

func TestMessages_OrderAndParts(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)

	items, total, err := s.Messages(context.Background(), seeds.S1, 50, 0)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("total=%d len=%d, want 3/3", total, len(items))
	}
	if items[0].ID != seeds.M1 || items[2].ID != seeds.M3 {
		t.Fatalf("order wrong: %s,%s", items[0].ID, items[2].ID)
	}
	var role struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(items[0].Data, &role); err != nil || role.Role != "user" {
		t.Fatalf("M1 data role = %q err=%v", role.Role, err)
	}
	if len(items[0].Parts) != 1 || len(items[1].Parts) != 4 || len(items[2].Parts) != 0 {
		t.Fatalf("parts counts = %d,%d,%d, want 1,4,0",
			len(items[0].Parts), len(items[1].Parts), len(items[2].Parts))
	}
	var tool struct {
		Type string `json:"type"`
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal(items[1].Parts[2], &tool); err != nil || tool.Type != "tool" || tool.Tool != "bash" {
		t.Fatalf("M2 part[2] = %+v err=%v", tool, err)
	}
}

func TestMessages_PaginationAndEdge(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	t.Run("limit=2 offset=1 取中间页", func(t *testing.T) {
		items, total, err := s.Messages(ctx, seeds.S1, 2, 1)
		if err != nil || total != 3 || len(items) != 2 || items[0].ID != seeds.M2 {
			t.Fatalf("got total=%d len=%d err=%v items0=%s", total, len(items), err, firstID(items))
		}
	})
	t.Run("offset 超界返回空但 total 正确", func(t *testing.T) {
		items, total, err := s.Messages(ctx, seeds.S1, 50, 99)
		if err != nil || total != 3 || len(items) != 0 {
			t.Fatalf("got total=%d len=%d err=%v", total, len(items), err)
		}
	})
	t.Run("未知 session 返回空非错误", func(t *testing.T) {
		items, total, err := s.Messages(ctx, "ses_none", 50, 0)
		if err != nil || total != 0 || items == nil || len(items) != 0 {
			t.Fatalf("got total=%d len=%d nil=%v err=%v", total, len(items), items == nil, err)
		}
	})
}

func TestAssistantTimes_AssistantOnlyOrderedAndIsolated(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`,
		"msg_asst_early", seeds.S1, 15, 15, `{"role":"assistant"}`)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?)`,
		"msg_asst_other", seeds.S2, 16, 16, `{"role":"assistant"}`)

	items, err := s.AssistantTimes(ctx, seeds.S1)
	if err != nil {
		t.Fatalf("AssistantTimes: %v", err)
	}
	want := []store.MsgTime{
		{ID: "msg_asst_early", TimeCreated: 15},
		{ID: seeds.M2, TimeCreated: 20},
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("items = %+v, want %+v（只含本会话 assistant，按时间升序）", items, want)
	}
}

func TestAssistantTimes_UnknownSession_ReturnsEmptyNonNil(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	items, err := s.AssistantTimes(context.Background(), "ses_none")
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("items=%#v err=%v, want empty non-nil", items, err)
	}
}

func TestContextStats_CompositionOrderingAndIsolation(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	sid := "ses_cs"
	mustExec(t, db, `INSERT INTO session (id, directory, title, agent, model, cost, tokens_input, tokens_output, time_created, time_updated)
		VALUES ('ses_cs','/x','big session','build',NULL,0,0,0,100,400)`)
	msgTok1 := `{"role":"assistant","tokens":{"total":105,"input":100,"output":5,"reasoning":1,"cache":{"read":7,"write":8}}}`
	msgTok2 := `{"role":"assistant","tokens":{"total":210,"input":200,"output":10,"reasoning":0,"cache":{"read":0,"write":0}}}`
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_c1','ses_cs',10,10,'{"role":"user"}')`)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_c2','ses_cs',20,20,?)`, msgTok1)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_c3','ses_cs',30,30,'{"role":"user"}')`)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_c4','ses_cs',40,40,?)`, msgTok2)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES ('msg_c5','ses_cs',50,50,'{"role":"assistant"}')`)

	textData := `{"type":"text","text":"hello answer"}`
	bashInput := `{"command":"ls"}`
	bashOutput := "file one"
	editMeta := `{"diff":"@@ -1 +1 @@"}`
	editTitle := "big file edit"
	bashData := `{"type":"tool","tool":"bash","callID":"c1","state":{"status":"completed","input":` + bashInput + `,"output":"` + bashOutput + `","metadata":{},"title":"ls"}}`
	editData := `{"type":"tool","tool":"edit","callID":"c2","state":{"status":"completed","input":{},"output":"done","metadata":` + editMeta + `,"title":"` + editTitle + `"}}`
	compData := `{"type":"compaction"}`
	insP := `INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES (?,?,?,?,?,?)`
	mustExec(t, db, insP, "prt_c1", "msg_c2", sid, 21, 21, textData)
	mustExec(t, db, insP, "prt_c2", "msg_c2", sid, 22, 22, bashData)
	mustExec(t, db, insP, "prt_c3", "msg_c4", sid, 41, 41, editData)
	mustExec(t, db, insP, "prt_c4", "msg_c4", sid, 42, 42, compData)
	mustExec(t, db, insP, "prt_other", "msg_1", seeds.S1, 12, 12, `{"type":"text","text":"other session"}`)

	stats, err := s.ContextStats(ctx, sid)
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}

	t.Run("tokens 曲线只含带 tokens 的 assistant 消息且 index 为全会话序号", func(t *testing.T) {
		want := []store.TokenPoint{
			{MessageID: "msg_c2", Index: 1, TimeCreated: 20, Input: 100, Output: 5, Reasoning: 1, CacheRead: 7, CacheWrite: 8},
			{MessageID: "msg_c4", Index: 3, TimeCreated: 40, Input: 200, Output: 10},
		}
		if !reflect.DeepEqual(stats.Tokens, want) {
			t.Fatalf("tokens = %+v, want %+v（msg_c5 无 tokens 应被排除）", stats.Tokens, want)
		}
	})
	t.Run("types 按字节降序且字节数精确", func(t *testing.T) {
		if len(stats.Types) != 3 {
			t.Fatalf("types = %+v, want 3 类（compaction/text/tool）", stats.Types)
		}
		if stats.Types[0].Type != "tool" {
			t.Fatalf("types[0] = %+v, want tool（edit 的 metadata 最大）", stats.Types[0])
		}
		byType := map[string]store.TypeStat{}
		for _, st := range stats.Types {
			byType[st.Type] = st
		}
		if byType["text"].Bytes != int64(len(textData)) || byType["text"].Count != 1 {
			t.Fatalf("text = %+v, want bytes=%d count=1", byType["text"], len(textData))
		}
		if byType["tool"].Count != 2 {
			t.Fatalf("tool count = %d, want 2", byType["tool"].Count)
		}
		wantToolBytes := int64(len(bashData) + len(editData))
		if byType["tool"].Bytes != wantToolBytes {
			t.Fatalf("tool bytes = %d, want %d", byType["tool"].Bytes, wantToolBytes)
		}
	})
	t.Run("tools 聚合 input/output/metadata 字节", func(t *testing.T) {
		if len(stats.Tools) != 2 {
			t.Fatalf("tools = %+v, want 2", stats.Tools)
		}
		if stats.Tools[0].Tool != "edit" {
			t.Fatalf("tools[0] = %+v, want edit（metadata 大于 bash 总量）", stats.Tools[0])
		}
		wantEdit := store.ToolStat{Tool: "edit", Count: 1, InputBytes: 2, OutputBytes: 4, MetadataBytes: int64(len(editMeta))}
		if stats.Tools[0] != wantEdit {
			t.Fatalf("edit = %+v, want %+v", stats.Tools[0], wantEdit)
		}
		wantBash := store.ToolStat{Tool: "bash", Count: 1, InputBytes: int64(len(bashInput)), OutputBytes: int64(len(bashOutput)), MetadataBytes: 2}
		if stats.Tools[1] != wantBash {
			t.Fatalf("bash = %+v, want %+v", stats.Tools[1], wantBash)
		}
	})
	t.Run("top_parts 按字节降序且带消息序号", func(t *testing.T) {
		if len(stats.TopParts) != 4 {
			t.Fatalf("top_parts = %+v, want 4（text/bash/edit/compaction；隔离：不含其他 session 的 part）", len(stats.TopParts))
		}
		first := stats.TopParts[0]
		if first.Tool != "edit" || first.Index != 3 || first.Bytes != int64(len(editData)) || first.Title != editTitle {
			t.Fatalf("top_parts[0] = %+v, want edit/index=3/bytes=%d", first, len(editData))
		}
		for i := 1; i < len(stats.TopParts); i++ {
			if stats.TopParts[i].Bytes > stats.TopParts[i-1].Bytes {
				t.Fatalf("top_parts 未按字节降序: %+v", stats.TopParts)
			}
		}
	})
	t.Run("compaction 事件定位到消息", func(t *testing.T) {
		want := []store.Compaction{{MessageID: "msg_c4", Index: 3, TimeCreated: 42, Bytes: int64(len(compData))}}
		if !reflect.DeepEqual(stats.Compactions, want) {
			t.Fatalf("compactions = %+v, want %+v", stats.Compactions, want)
		}
	})
}

func TestContextStats_UnknownSession_ReturnsEmptyNonNil(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	stats, err := s.ContextStats(context.Background(), "ses_none")
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}
	if stats == nil || stats.Tokens == nil || stats.Types == nil || stats.Tools == nil ||
		stats.TopParts == nil || stats.Compactions == nil {
		t.Fatalf("stats = %#v, want 非nil且各切片 empty non-nil", stats)
	}
	if len(stats.Tokens) != 0 || len(stats.Types) != 0 || len(stats.Tools) != 0 ||
		len(stats.TopParts) != 0 || len(stats.Compactions) != 0 {
		t.Fatalf("stats = %+v, want 全部为空", stats)
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func firstID(items []store.Message) string {
	if len(items) == 0 {
		return ""
	}
	return items[0].ID
}

func TestDeleteSession_RemovesSessionAndChildren(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	if err := s.DeleteSession(ctx, seeds.S1); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, _, err := s.SessionDetail(ctx, seeds.S1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("detail err = %v, want ErrNotFound", err)
	}
	var msgs, parts, todos int
	db.QueryRow(`SELECT COUNT(*) FROM message`).Scan(&msgs)
	db.QueryRow(`SELECT COUNT(*) FROM part`).Scan(&parts)
	db.QueryRow(`SELECT COUNT(*) FROM todo`).Scan(&todos)
	if msgs != 0 || parts != 0 || todos != 0 {
		t.Fatalf("orphans: msgs=%d parts=%d todos=%d, want 0/0/0", msgs, parts, todos)
	}
	items, total, err := s.ListSessions(ctx, store.SessionFilter{})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("other sessions gone: total=%d len=%d err=%v", total, len(items), err)
	}
}

func TestDeleteSession_UnknownID_ReturnsErrNotFound(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	s := openStore(t, db)

	err := s.DeleteSession(context.Background(), "ses_none")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestRenameSession_SetsTitle(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)
	ctx := context.Background()

	if err := s.RenameSession(ctx, seeds.S1, "renamed title"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	sess, _, err := s.SessionDetail(ctx, seeds.S1)
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if sess.Title != "renamed title" || sess.Directory != "/a" || sess.MessageCount != 3 {
		t.Fatalf("session after rename = %+v", sess)
	}
	if err := s.RenameSession(ctx, "ses_none", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown id err = %v, want ErrNotFound", err)
	}
}

// ---------- v2 表适配（session_v2 / session_message）----------
//
// opencode ≥2.0 新会话写 session_v2 / session_message（type 即角色，assistant
// 消息的部件内嵌在 $.content 数组，seq 为序）；旧表停写但保留（v1 二进制与
// 迁移副本仍使用）。以下用例钉住：v2 会话可见性、消息/部件双源分发、上下文
// 聚合、改名/删除。

func seedV2Session(t *testing.T, db *sql.DB, id, title string, created, updated int64) {
	t.Helper()
	mustExec(t, db, `INSERT INTO session_v2 (id, directory, title, agent, model, cost, tokens_input, tokens_output, time_created, time_updated)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		id, "/a", title, "build", `{"id":"glm-5.3","providerID":"p1"}`, 0.25, 100, 200, created, updated)
}

func seedV2Message(t *testing.T, db *sql.DB, id, session, typ string, seq, created int64, data string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data) VALUES (?,?,?,?,?,?,?)`,
		id, session, typ, seq, created, created, data)
}

func v2UserData(text string, created int64) string {
	b, _ := json.Marshal(map[string]any{
		"time": map[string]any{"created": created}, "text": text, "files": []any{}, "agents": []any{},
	})
	return string(b)
}

// v2AssistantData: text part + tool part（v2 工具输出在 state.content）+ tokens。
func v2AssistantData(text string, created int64) string {
	b, _ := json.Marshal(map[string]any{
		"time":  map[string]any{"created": created, "completed": created},
		"agent": "build",
		"model": map[string]any{"id": "glm-5.3", "providerID": "p1"},
		"content": []map[string]any{
			{"type": "text", "text": text},
			{"type": "tool", "name": "bash", "state": map[string]any{
				"input": map[string]any{"command": "ls"}, "content": "file.txt",
				"metadata": map[string]any{}, "status": "completed",
			}},
		},
		"finish": "stop",
		"tokens": map[string]any{"input": 5, "output": 6, "reasoning": 2, "cache": map[string]any{"read": 7, "write": 8}},
	})
	return string(b)
}

func seedV2Part(t *testing.T, db *sql.DB, messageID, sessionID string, ordinal int, typ, data string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO session_part (message_id, session_id, ordinal, type, time_created, time_updated, data)
		VALUES (?,?,?,?,?,?,?)`, messageID, sessionID, ordinal, typ, ordinal, ordinal, data)
}

// seedV2SessionPartLayout inserts one user + one assistant message in the
// opencode 2.4.1 layout: message.content is empty, parts live in session_part.
func seedV2SessionPartLayout(t *testing.T, db *sql.DB) {
	t.Helper()
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello v2", 10))
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20,
		`{"time":{"created":20},"model":{"id":"glm-5.3","providerID":"p1"},"content":[],"tokens":{"input":5,"output":6,"reasoning":2,"cache":{"read":7,"write":8}}}`)
	// 插入顺序与 ordinal 相反，确保读取按 ordinal 而不是插入顺序。
	seedV2Part(t, db, "vm_a", "ses_v2", 1, "tool",
		`{"type":"tool","name":"bash","state":{"status":"completed","input":{"command":"ls"},"content":[{"type":"text","text":"file.txt"}]}}`)
	seedV2Part(t, db, "vm_a", "ses_v2", 0, "text", `{"type":"text","text":"hi from session_part"}`)
	seedV2Part(t, db, "vm_a", "ses_v2", 2, "reasoning", `{"type":"reasoning","text":"think"}`)
}

func TestV2_SessionListAndDetail(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db) // 旧表 3 会话，time_updated 100~300
	seedV2Session(t, db, "ses_v2", "v2 会话甲", 1, 400)
	s := openStore(t, db)
	ctx := context.Background()

	items, total, err := s.ListSessions(ctx, store.SessionFilter{Limit: 50})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if total != 4 || len(items) != 4 {
		t.Fatalf("total=%d items=%d, want 4（v2 会话必须可见）", total, len(items))
	}
	if items[0].ID != "ses_v2" || items[0].Title != "v2 会话甲" || items[0].ModelID != "glm-5.3" || items[0].ProviderID != "p1" {
		t.Fatalf("items[0] = %+v, want 最新的 v2 会话在前", items[0])
	}

	sess, todos, err := s.SessionDetail(ctx, "ses_v2")
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if sess.Title != "v2 会话甲" || sess.Cost != 0.25 || sess.MessageCount != 0 {
		t.Fatalf("detail = %+v, want v2 会话字段齐全", sess)
	}
	if todos == nil || len(todos) != 0 {
		t.Fatalf("todos = %v, want 空 non-nil", todos)
	}
}

func TestV2_Messages_PartsFromContentArray(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello v2", 10))
	seedV2Message(t, db, "vm_sys", "ses_v2", "agent-switched", 5, 11, `{"agent":"build"}`)
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20, v2AssistantData("hi v2", 20))
	s := openStore(t, db)

	items, total, err := s.Messages(context.Background(), "ses_v2", 50, 0)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total=%d items=%d, want 2（agent-switched 等非消息行必须排除）", total, len(items))
	}
	if items[0].ID != "vm_u" || items[1].ID != "vm_a" {
		t.Fatalf("顺序 = %s,%s, want 按 seq", items[0].ID, items[1].ID)
	}
	if len(items[1].Parts) != 2 {
		t.Fatalf("assistant parts = %d, want 2（$.content 数组内嵌部件）", len(items[1].Parts))
	}
	var p0 struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(items[1].Parts[0], &p0); err != nil || p0.Type != "text" || p0.Text != "hi v2" {
		t.Fatalf("part[0] = %s err=%v, want text/hi v2", items[1].Parts[0], err)
	}
	if len(items[0].Parts) != 0 {
		t.Fatalf("user parts = %v, want 空数组", items[0].Parts)
	}
}

func TestV2_Messages_PartsFromSessionPart(t *testing.T) {
	db := testdb.New(t)
	seedV2SessionPartLayout(t, db)
	s := openStore(t, db)

	items, total, err := s.Messages(context.Background(), "ses_v2", 50, 0)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total=%d items=%d, want 2", total, len(items))
	}
	if len(items[1].Parts) != 3 {
		t.Fatalf("assistant parts = %d, want 3（session_part 按 ordinal 读取）", len(items[1].Parts))
	}
	var p0 struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(items[1].Parts[0], &p0); err != nil || p0.Type != "text" || p0.Text != "hi from session_part" {
		t.Fatalf("part[0] = %s err=%v, want text/hi from session_part", items[1].Parts[0], err)
	}
	var p1 struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(items[1].Parts[1], &p1); err != nil || p1.Type != "tool" || p1.Name != "bash" {
		t.Fatalf("part[1] = %s err=%v, want tool/bash", items[1].Parts[1], err)
	}
	if len(items[0].Parts) != 0 {
		t.Fatalf("user parts = %v, want 空数组", items[0].Parts)
	}
}

func TestV2_Messages_EmbeddedWithoutSessionPartTable(t *testing.T) {
	// 2.4.1 之前的库没有 session_part：探测必须放过，部件继续从 $.content 读。
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20, v2AssistantData("hi embedded", 20))
	mustExec(t, db, `DROP TABLE session_part`)
	s := openStore(t, db)

	items, _, err := s.Messages(context.Background(), "ses_v2", 50, 0)
	if err != nil {
		t.Fatalf("Messages without session_part: %v", err)
	}
	if len(items) != 1 || len(items[0].Parts) != 2 {
		t.Fatalf("items=%+v, want 1 条 assistant 且 2 个内嵌部件", items)
	}
}

func TestV2_RequestHistory_UsesSessionPart(t *testing.T) {
	db := testdb.New(t)
	seedV2SessionPartLayout(t, db)
	s := openStore(t, db)

	req, err := s.RequestHistory(context.Background(), "ses_v2", "vm_a")
	if err != nil {
		t.Fatalf("RequestHistory: %v", err)
	}
	if len(req.Response) != 3 {
		t.Fatalf("response parts = %d, want 3（allMessages 同样走 session_part）", len(req.Response))
	}
	if req.History.Count != 1 || req.History.Items[0].Role != "user" || !strings.Contains(req.History.Items[0].Summary, "hello v2") {
		t.Fatalf("history = %+v, want 1 条 user/hello v2", req.History)
	}
}

func TestV2_ContextStats_SessionPartLayout(t *testing.T) {
	db := testdb.New(t)
	seedV2SessionPartLayout(t, db)
	s := openStore(t, db)

	cs, err := s.ContextStats(context.Background(), "ses_v2")
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}
	if len(cs.Tokens) != 1 || cs.Tokens[0].MessageID != "vm_a" {
		t.Fatalf("tokens = %+v, want vm_a", cs.Tokens)
	}
	if len(cs.Types) != 3 {
		t.Fatalf("types = %+v, want text+tool+reasoning", cs.Types)
	}
	var bash *store.ToolStat
	for i, tl := range cs.Tools {
		if tl.Tool == "bash" {
			bash = &cs.Tools[i]
		}
	}
	if bash == nil || bash.Count != 1 || bash.InputBytes == 0 || bash.OutputBytes == 0 {
		t.Fatalf("tools = %+v, want bash 且输入/输出字节非零", cs.Tools)
	}
	if len(cs.TopParts) != 3 {
		t.Fatalf("top parts = %d, want 3（session_part 也要参与统计）", len(cs.TopParts))
	}
}

func TestV2_AssistantTimes(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello v2", 10))
	seedV2Message(t, db, "vm_sys", "ses_v2", "agent-switched", 5, 11, `{"agent":"build"}`)
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20, v2AssistantData("hi v2", 20))
	s := openStore(t, db)
	ctx := context.Background()

	times, err := s.AssistantTimes(ctx, "ses_v2")
	if err != nil || len(times) != 1 || times[0].ID != "vm_a" || times[0].TimeCreated != 20 {
		t.Fatalf("AssistantTimes = %+v err=%v, want vm_a@20（type 列即角色）", times, err)
	}

}
func TestV2_ContextStats(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello v2", 10))
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20, v2AssistantData("hi v2", 20))
	s := openStore(t, db)

	cs, err := s.ContextStats(context.Background(), "ses_v2")
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}
	if len(cs.Tokens) != 1 {
		t.Fatalf("tokens = %d 点, want 1（仅 assistant）", len(cs.Tokens))
	}
	tp := cs.Tokens[0]
	if tp.MessageID != "vm_a" || tp.Input != 5 || tp.Output != 6 || tp.Reasoning != 2 || tp.CacheRead != 7 || tp.CacheWrite != 8 {
		t.Fatalf("token point = %+v", tp)
	}
	if len(cs.Types) < 2 {
		t.Fatalf("types = %+v, want text+tool 两类", cs.Types)
	}
	var bash *store.ToolStat
	for i, tl := range cs.Tools {
		if tl.Tool == "bash" {
			bash = &cs.Tools[i]
		}
	}
	if bash == nil || bash.OutputBytes != int64(len("file.txt")) || bash.InputBytes == 0 {
		t.Fatalf("tools = %+v, want bash 且 v2 输出字节取 state.content", cs.Tools)
	}
	if len(cs.TopParts) != 2 {
		t.Fatalf("top parts = %d, want 2", len(cs.TopParts))
	}
	if len(cs.Compactions) != 0 {
		t.Fatalf("compactions = %v, want 空", cs.Compactions)
	}
}

func TestV2_RenameAndDelete(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2 会话甲", 1, 400)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello v2", 10))
	s := openStore(t, db)
	ctx := context.Background()

	if err := s.RenameSession(ctx, "ses_v2", "改名后"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	if sess, _, err := s.SessionDetail(ctx, "ses_v2"); err != nil || sess.Title != "改名后" {
		t.Fatalf("after rename: %+v err=%v", sess, err)
	}
	if err := s.DeleteSession(ctx, "ses_v2"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, _, err := s.SessionDetail(ctx, "ses_v2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete err = %v, want ErrNotFound", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM session_message WHERE session_id='ses_v2'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("session_message 残留 %d 行 err=%v, want 0", n, err)
	}
	if err := s.DeleteSession(ctx, "ses_none"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown delete err = %v, want ErrNotFound", err)
	}
}

func TestMigratedSession_PrefersV2Messages_DeleteRemovesBoth(t *testing.T) {
	// 迁移会话：旧表行是迁移副本（含 part），session_message 是权威且继续追加。
	// Messages 必须只出 session_message 行（去重）；Delete 必须两代表都清。
	db := testdb.New(t)
	mustExec(t, db, `INSERT INTO session (id, directory, title, time_created, time_updated) VALUES ('ses_m','/a','旧标题',1,2)`)
	mustExec(t, db, `INSERT INTO message (id, session_id, time_created, time_updated, data)
		VALUES ('mo_1','ses_m',10,10,'{"role":"assistant","modelID":"old"}')`)
	mustExec(t, db, `INSERT INTO part (id, message_id, session_id, time_created, time_updated, data)
		VALUES ('po_1','mo_1','ses_m',11,11,'{"type":"text","text":"旧副本正文"}')`)
	seedV2Session(t, db, "ses_m", "迁移会话", 1, 400)
	seedV2Message(t, db, "mo_1", "ses_m", "assistant", 4, 10,
		`{"content":[{"type":"text","text":"v2 权威正文"}],"tokens":{"input":1,"output":1}}`)
	seedV2Message(t, db, "vn_1", "ses_m", "user", 8, 30, v2UserData("升级后继续", 30))
	s := openStore(t, db)
	ctx := context.Background()

	items, total, err := s.Messages(ctx, "ses_m", 50, 0)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if total != 2 || len(items) != 2 || items[0].ID != "mo_1" || items[1].ID != "vn_1" {
		t.Fatalf("total=%d items=%+v, want 2 条且无旧副本重复", total, items)
	}
	var p0 struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(items[0].Parts[0], &p0); err != nil || p0.Text != "v2 权威正文" {
		t.Fatalf("mo_1 part = %s err=%v, want v2 权威正文（part 表副本被忽略）", items[0].Parts[0], err)
	}

	if err := s.DeleteSession(ctx, "ses_m"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM session WHERE id='ses_m'`,
		`SELECT COUNT(*) FROM session_v2 WHERE id='ses_m'`,
		`SELECT COUNT(*) FROM message WHERE session_id='ses_m'`,
		`SELECT COUNT(*) FROM session_message WHERE session_id='ses_m'`,
		`SELECT COUNT(*) FROM part WHERE session_id='ses_m'`,
	} {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s = %d err=%v, want 0（两代表全部清除）", q, n, err)
		}
	}
}

// ---------- v2.0.x schema 漂移适配（2026-10-20）----------
//
// opencode 2.0.18→2.0.32 期间实测出的形态：session_v2.title 可为 NULL（title
// 生成失败）、session_v2/session 均带 parent_id（subagent 子会话）、
// session_message 出现 type=compaction 顶层行（上下文压缩摘要，user/assistant
// 之外的第三种会话消息）。synthetic/system 行维持隐藏（2026-10-20 拍板）。

func TestV2_NullTitle_ListAndDetail(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db)
	mustExec(t, db, `INSERT INTO session_v2 (id, directory, title, time_created, time_updated)
		VALUES ('ses_nt','/a',NULL,1,500)`)
	s := openStore(t, db)
	ctx := context.Background()

	items, total, err := s.ListSessions(ctx, store.SessionFilter{Limit: 50})
	if err != nil {
		t.Fatalf("ListSessions with NULL title: %v（title 生成失败的 v2 会话不得炸掉列表）", err)
	}
	if total != 4 || len(items) != 4 {
		t.Fatalf("total=%d items=%d, want 4", total, len(items))
	}
	if items[0].ID != "ses_nt" || items[0].Title != "" {
		t.Fatalf("items[0] = %+v, want NULL title 归一为空串", items[0])
	}

	sess, _, err := s.SessionDetail(ctx, "ses_nt")
	if err != nil {
		t.Fatalf("SessionDetail with NULL title: %v", err)
	}
	if sess.Title != "" {
		t.Fatalf("detail title = %q, want 空串", sess.Title)
	}
}

func TestListSessions_TopOnly_FiltersSubagentSessions(t *testing.T) {
	db := testdb.New(t)
	testdb.Seed(t, db) // 3 个无 parent 的主会话
	mustExec(t, db, `INSERT INTO session (id, directory, title, parent_id, time_created, time_updated)
		VALUES ('ses_sub1','/a','v1 子会话','ses_1',1,50)`)
	mustExec(t, db, `INSERT INTO session_v2 (id, directory, title, parent_id, time_created, time_updated)
		VALUES ('ses_sub2','/a','v2 子会话','ses_1',1,60)`)
	s := openStore(t, db)
	ctx := context.Background()

	items, total, err := s.ListSessions(ctx, store.SessionFilter{TopOnly: true, Limit: 50})
	if err != nil {
		t.Fatalf("ListSessions TopOnly: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("TopOnly: total=%d items=%d, want 3（子会话必须隐藏）", total, len(items))
	}
	for _, it := range items {
		if it.ID == "ses_sub1" || it.ID == "ses_sub2" {
			t.Fatalf("TopOnly 返回了子会话 %s", it.ID)
		}
	}

	_, total, err = s.ListSessions(ctx, store.SessionFilter{Limit: 50})
	if err != nil || total != 5 {
		t.Fatalf("不过滤: total=%d err=%v, want 5", total, err)
	}
}

func TestMessages_V1_RoleFromData(t *testing.T) {
	db := testdb.New(t)
	seeds := testdb.Seed(t, db)
	s := openStore(t, db)

	items, total, err := s.Messages(context.Background(), seeds.S1, 50, 0)
	if err != nil || total != 3 {
		t.Fatalf("Messages: total=%d err=%v, want 3", total, err)
	}
	want := []string{"user", "assistant", "user"}
	for i, w := range want {
		if items[i].Role != w {
			t.Fatalf("items[%d].Role = %q, want %q（v1 从 $.role 提取）", i, items[i].Role, w)
		}
	}
}

func TestV2_Messages_RoleAndCompactionRows(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u", "ses_v2", "user", 4, 10, v2UserData("hello", 10))
	seedV2Message(t, db, "vm_a", "ses_v2", "assistant", 6, 20, v2AssistantData("hi", 20))
	seedV2Message(t, db, "vm_c", "ses_v2", "compaction", 8, 30,
		`{"status":"completed","reason":"manual","summary":"## Goal\n- 压缩摘要正文"}`)
	seedV2Message(t, db, "vm_x", "ses_v2", "synthetic", 9, 31, `{"text":"<system-reminder>plan</system-reminder>"}`)
	seedV2Message(t, db, "vm_y", "ses_v2", "system", 10, 32, `{"text":"instructions changed"}`)
	s := openStore(t, db)
	ctx := context.Background()

	items, total, err := s.Messages(ctx, "ses_v2", 50, 0)
	if err != nil {
		t.Fatalf("Messages: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("total=%d items=%d, want 3（compaction 计入，synthetic/system 隐藏）", total, len(items))
	}
	wantRole := []string{"user", "assistant", "compaction"}
	for i, w := range wantRole {
		if items[i].Role != w {
			t.Fatalf("items[%d].Role = %q, want %q（v2 role 来自 type 列）", i, items[i].Role, w)
		}
	}
	if string(items[2].Data) == "" || !strings.Contains(string(items[2].Data), "压缩摘要正文") {
		t.Fatalf("compaction data = %s, want 原样透传含 summary", items[2].Data)
	}

	sess, _, err := s.SessionDetail(ctx, "ses_v2")
	if err != nil || sess.MessageCount != 3 {
		t.Fatalf("MessageCount = %d err=%v, want 3（列表计数与详情页 total 口径一致）", sess.MessageCount, err)
	}
}

func TestV2_ContextStats_ConversationIndexAndCompaction(t *testing.T) {
	db := testdb.New(t)
	seedV2Session(t, db, "ses_v2", "v2", 1, 100)
	seedV2Message(t, db, "vm_u1", "ses_v2", "user", 4, 10, v2UserData("first", 10))
	seedV2Message(t, db, "vm_a1", "ses_v2", "assistant", 6, 20, v2AssistantData("hi", 20))
	seedV2Message(t, db, "vm_c", "ses_v2", "compaction", 8, 30,
		`{"status":"completed","reason":"manual","summary":"compact summary"}`)
	seedV2Message(t, db, "vm_a2", "ses_v2", "assistant", 10, 40, v2AssistantData("after", 40))
	s := openStore(t, db)

	cs, err := s.ContextStats(context.Background(), "ses_v2")
	if err != nil {
		t.Fatalf("ContextStats: %v", err)
	}
	if len(cs.Tokens) != 2 {
		t.Fatalf("tokens = %d 点, want 2", len(cs.Tokens))
	}
	// 回归钉：index 必须是会话消息序号（user 占 idx0），不是 assistant 序号。
	if cs.Tokens[0].MessageID != "vm_a1" || cs.Tokens[0].Index != 1 {
		t.Fatalf("tokens[0] = %+v, want vm_a1@idx1（会话序号，非 assistant 序号）", cs.Tokens[0])
	}
	if cs.Tokens[1].MessageID != "vm_a2" || cs.Tokens[1].Index != 3 {
		t.Fatalf("tokens[1] = %+v, want vm_a2@idx3", cs.Tokens[1])
	}
	if len(cs.Compactions) != 1 {
		t.Fatalf("compactions = %d, want 1（v2 顶层 compaction 行必须进统计）", len(cs.Compactions))
	}
	c := cs.Compactions[0]
	if c.MessageID != "vm_c" || c.Index != 2 || c.Bytes <= 0 {
		t.Fatalf("compaction = %+v, want vm_c@idx2 且字节>0", c)
	}
}
