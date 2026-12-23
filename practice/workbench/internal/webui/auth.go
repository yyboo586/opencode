// Package webui 提供工作台级别的 HTTP 基建：单口令会话与静态资源托管。
//
// 认证只有一层：口令换一个 HttpOnly cookie。cookie 值由进程启动时随机生成的
// 密钥做 HMAC 得出，因此重启后所有会话失效——单用户场景下这是可接受的代价，
// 换来的是不需要会话表。
package webui

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const (
	// CookieName 是工作台会话 cookie。改名等于让所有旧会话失效。
	CookieName = "wb_session"

	cookieTTL = 7 * 24 * 60 * 60 // 秒
	maxBody   = 1 << 20

	maxLoginFails = 5
	lockDuration  = int64(60 * 1000) // 毫秒
)

// Clock 是认证唯一的时钟依赖：登录失败锁定需要"现在"。
type Clock interface {
	NowMilli() int64
}

// Auth 是单口令会话。进程重启后 token 重新生成，旧 cookie 全部失效。
type Auth struct {
	pass  string
	token string
	clock Clock
	guard loginGuard
}

// NewAuth 生成会话密钥并绑定口令。pass 由调用方保证非空。
func NewAuth(pass string, clock Clock) *Auth {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("生成会话密钥失败: " + err.Error())
	}
	return &Auth{
		pass:  pass,
		token: signSession(key, pass),
		clock: clock,
	}
}

// Routes 只挂 /api/auth/{login,logout,me}。登录本身不要求会话。
func (a *Auth) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.requireAuth(a.logout))
	mux.HandleFunc("GET /api/auth/me", a.requireAuth(a.me))
	return mux
}

// Require 保护工作台其余全部路由：API 回 401 JSON，页面跳登录页。
// 静态资源同样受保护——它们只在登录后的页面里被引用。
func (a *Auth) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.authed(r) {
			next.ServeHTTP(w, r)
			return
		}
		if isAPIPath(r.URL.Path) {
			writeErr(w, http.StatusUnauthorized, "未登录")
			return
		}
		target := "/login"
		if uri := r.URL.RequestURI(); uri != "/" {
			target += "?next=" + url.QueryEscape(uri)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	})
}

// signSession 让 cookie 值与口令绑定：改口令后旧 cookie 自动失效。
func signSession(key []byte, pass string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(pass))
	return hex.EncodeToString(mac.Sum(nil))
}

// SignedIn 报告请求是否带有有效会话，供 /login 判断是否直接跳回工作台。
func (a *Auth) SignedIn(r *http.Request) bool { return a.authed(r) }

// isAPIPath 覆盖工作台根路径与两个子应用挂载前缀下的 API。
// 前缀判断不能只看 /api/：/board/api/... 与 /sessions/api/... 也必须回 401 JSON，
// 否则 fetch 会跟着 302 拿到登录页 HTML，前端只能报一个看不懂的解析错误。
func isAPIPath(p string) bool {
	return strings.HasPrefix(p, "/api/") ||
		strings.HasPrefix(p, "/board/api/") ||
		strings.HasPrefix(p, "/sessions/api/")
}

func (a *Auth) authed(r *http.Request) bool {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(a.token)) == 1
}

func (a *Auth) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.authed(r) {
			writeErr(w, http.StatusUnauthorized, "未登录")
			return
		}
		next(w, r)
	}
}

func (a *Auth) me(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	now := a.clock.NowMilli()
	if a.guard.locked(now) {
		writeErr(w, http.StatusTooManyRequests, "口令错误次数过多，请稍后再试")
		return
	}

	var body struct {
		Pass string `json:"pass"`
	}
	if !decode(w, r, &body) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Pass), []byte(a.pass)) != 1 {
		a.guard.recordFail(now)
		writeErr(w, http.StatusUnauthorized, "口令不正确")
		return
	}

	a.guard.reset()
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    a.token,
		Path:     "/",
		MaxAge:   cookieTTL,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *Auth) logout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不合法: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[error] 写响应失败: %v", err)
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// loginGuard 是全局失败计数：单用户场景，不需要按 IP 区分。
type loginGuard struct {
	mu     sync.Mutex
	fails  int
	lockTo int64
}

func (g *loginGuard) locked(now int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now < g.lockTo
}

func (g *loginGuard) recordFail(now int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fails++
	if g.fails >= maxLoginFails {
		g.fails = 0
		g.lockTo = now + lockDuration
	}
}

func (g *loginGuard) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fails = 0
	g.lockTo = 0
}
