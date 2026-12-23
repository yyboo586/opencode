package webui_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"workbench/internal/webui"
)

const pass = "s3cret"

type fakeClock struct{ now *int64 }

func (c fakeClock) NowMilli() int64 { return *c.now }

// newEnv 装一个最小工作台：认证 + 一个受保护的 API + 一套静态页。
func newEnv(t *testing.T) (http.Handler, *int64) {
	t.Helper()
	var now int64 = 1792720800000 // 2026-10-23T10:00+08:00
	auth := webui.NewAuth(pass, fakeClock{now: &now})

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/tasks", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	protected.Handle("/", webui.Static(fstest.MapFS{
		"index.html":       &fstest.MapFile{Data: []byte("<!doctype html>workbench")},
		"board/index.html": &fstest.MapFile{Data: []byte("<!doctype html>board")},
		"board/style.css":  &fstest.MapFile{Data: []byte("body{}")},
	}))

	root := http.NewServeMux()
	root.Handle("/api/auth/", auth.Routes())
	root.Handle("/", auth.Require(protected))
	return root, &now
}

func do(t *testing.T, h http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *bytes.Reader
	if body == nil {
		rdr = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/auth/login", map[string]string{"pass": pass}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("登录失败: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("登录成功但没下发 cookie")
	}
	return cookies[0]
}

func TestAuth_口令错误不发放会话(t *testing.T) {
	h, _ := newEnv(t)
	rec := do(t, h, http.MethodPost, "/api/auth/login", map[string]string{"pass": "wrong"}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("失败登录不应下发 cookie")
	}
	if rec := do(t, h, http.MethodGet, "/api/tasks", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("未登录访问 API status = %d; want 401", rec.Code)
	}
}

func TestAuth_正确口令后接口可用(t *testing.T) {
	h, _ := newEnv(t)
	cookie := login(t, h)

	rec := do(t, h, http.MethodGet, "/api/tasks", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rec.Code)
	}
}

func TestAuth_连续失败触发锁定(t *testing.T) {
	h, now := newEnv(t)
	for i := 0; i < 5; i++ {
		if rec := do(t, h, http.MethodPost, "/api/auth/login", map[string]string{"pass": "wrong"}, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次失败登录 status = %d; want 401", i+1, rec.Code)
		}
	}

	if rec := do(t, h, http.MethodPost, "/api/auth/login", map[string]string{"pass": pass}, nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("锁定期内正确口令 status = %d; want 429", rec.Code)
	}

	*now += 61_000
	if rec := do(t, h, http.MethodPost, "/api/auth/login", map[string]string{"pass": pass}, nil); rec.Code != http.StatusOK {
		t.Errorf("解锁后 status = %d; want 200", rec.Code)
	}
}

func TestAuth_登出清除会话(t *testing.T) {
	h, _ := newEnv(t)
	cookie := login(t, h)

	rec := do(t, h, http.MethodPost, "/api/auth/logout", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("登出 status = %d; want 200", rec.Code)
	}
	var cleared *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == webui.CookieName {
			cleared = c
		}
	}
	if cleared == nil || cleared.Value != "" {
		t.Fatal("登出未下发清空 cookie")
	}
	if rec := do(t, h, http.MethodGet, "/api/tasks", nil, cleared); rec.Code != http.StatusUnauthorized {
		t.Errorf("登出后 status = %d; want 401", rec.Code)
	}
}

func TestAuth_子应用API未登录回401(t *testing.T) {
	h, _ := newEnv(t)
	for _, path := range []string{"/board/api/tasks", "/sessions/api/meta"} {
		if rec := do(t, h, http.MethodGet, path, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s status = %d; want 401", path, rec.Code)
		}
	}
}

func TestAuth_页面未登录跳登录页并带next(t *testing.T) {
	h, _ := newEnv(t)

	rec := do(t, h, http.MethodGet, "/board/", nil, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d; want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, "/login?next=%2Fboard%2F") {
		t.Errorf("Location = %q; want /login?next=...", loc)
	}

	rec = do(t, h, http.MethodGet, "/", nil, nil)
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("首页 Location = %q; want /login", loc)
	}
}

func TestStatic_按目录映射index(t *testing.T) {
	h, _ := newEnv(t)
	cookie := login(t, h)

	rec := do(t, h, http.MethodGet, "/board/", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rec.Code)
	}
	if rec.Body.String() != "<!doctype html>board" {
		t.Errorf("body = %q; want board/index.html", rec.Body.String())
	}

	rec = do(t, h, http.MethodGet, "/board/style.css", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Errorf("/board/style.css status = %d; want 200", rec.Code)
	}
}

// embed.FS 没有修改时间，必须自己发 ETag + Cache-Control，否则部署后浏览器会用旧资源。
func TestStatic_带ETag并支持协商缓存(t *testing.T) {
	h, _ := newEnv(t)
	cookie := login(t, h)

	rec := do(t, h, http.MethodGet, "/board/style.css", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("缺少 ETag")
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q; want no-cache", cc)
	}

	req := httptest.NewRequest(http.MethodGet, "/board/style.css", nil)
	req.Header.Set("If-None-Match", etag)
	req.AddCookie(cookie)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusNotModified {
		t.Errorf("带 If-None-Match 时 status = %d; want 304", rec2.Code)
	}
	if rec2.Body.Len() != 0 {
		t.Errorf("304 不应带 body，got %q", rec2.Body.String())
	}
}

func TestStatic_目录补斜杠并404(t *testing.T) {
	h, _ := newEnv(t)
	cookie := login(t, h)

	rec := do(t, h, http.MethodGet, "/board", nil, cookie)
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d; want 301", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/board/" {
		t.Errorf("Location = %q; want /board/", loc)
	}

	if rec := do(t, h, http.MethodGet, "/nope.js", nil, cookie); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d; want 404", rec.Code)
	}
}
