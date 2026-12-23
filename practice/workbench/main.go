// workbench 是个人工作台：日报看板 + opencode 会话浏览，一个进程、一个端口。
package main

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"workbench/internal/board/clock"
	boardstore "workbench/internal/board/store"
	boardweb "workbench/internal/board/web"
	"workbench/internal/sessions/logfile"
	sessionsstore "workbench/internal/sessions/store"
	sessionsweb "workbench/internal/sessions/web"
	"workbench/internal/webui"
)

//go:embed all:static
var staticFiles embed.FS

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}

	addr := flag.String("addr", envOr("WORKBENCH_ADDR", "127.0.0.1:7799"), "监听地址（默认只绑本机）")
	pass := flag.String("pass", os.Getenv("WORKBENCH_PASS"), "登录口令（必填，也可用 WORKBENCH_PASS）")
	dsn := flag.String("dsn", envOr("WORKBENCH_DSN", "postgres://daily:daily@127.0.0.1:55432/daily?sslmode=disable"), "看板 PostgreSQL 连接串（可用云端库）")
	dbPath := flag.String("db", envOr("WORKBENCH_DB", filepath.Join(home, ".local", "share", "opencode", "opencode.db")), "opencode SQLite 路径")
	agyPath := flag.String("agy", envOr("WORKBENCH_AGY", filepath.Join(home, ".gemini", "antigravity-cli", "brain")), "Antigravity CLI 会话目录（brain）")
	logPath := flag.String("log", envOr("WORKBENCH_LOG", filepath.Join(home, ".local", "share", "opencode", "log")), "opencode 日志目录（传文件则取其父目录）")
	flag.Parse()

	if *pass == "" {
		log.Fatal("必须设置登录口令：-pass 或 WORKBENCH_PASS")
	}

	c := clock.New()

	// 看板库不可达不阻止启动：会话浏览不依赖云库，不该被它拖死。
	boardDB, boardSt, boardErr := openBoard(*dsn, c)
	if boardDB != nil {
		defer boardDB.Close()
	}
	if boardSt == nil {
		log.Printf("[WARN] 看板数据库不可达，/board/api/* 将返回 503: %s", boardErr)
	}

	sessSt, err := sessionsstore.OpenSources(*dbPath, *agyPath)
	if err != nil {
		log.Fatalf("打开会话数据源失败: %v", err)
	}
	defer sessSt.Close()
	if !sessSt.HasOpenCode() {
		log.Printf("[WARN] 未找到 opencode 数据库（%s），仅启用 agy 会话源", *dbPath)
	}
	if !sessSt.HasAgy() {
		log.Printf("[WARN] 未找到 agy 会话目录（%s），仅启用 opencode 会话源", *agyPath)
	}

	// -log 允许传文件路径（旧参数习惯）；无论哪种都按目录扫描，覆盖滚动归档。
	logDir := *logPath
	if info, statErr := os.Stat(logDir); statErr == nil && !info.IsDir() {
		logDir = filepath.Dir(logDir)
	}
	lr := logfile.OpenDir(logDir)

	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		log.Fatalf("加载静态资源失败: %v", err)
	}
	static := webui.Static(sub)
	auth := webui.NewAuth(*pass, c)

	// 受保护区域：看板 API / 会话 API / 静态页。前缀由外层 mux 决定，
	// 两个子应用内部仍用各自的 /api/... 路径，挂载处 StripPrefix。
	protected := http.NewServeMux()
	protected.Handle("/board/api/", http.StripPrefix("/board",
		boardweb.NewHandler(boardweb.Options{Store: boardSt, StoreErr: boardErr, Clock: c})))
	protected.Handle("/sessions/api/", http.StripPrefix("/sessions",
		sessionsweb.New(sessSt, lr, c).Mux()))
	protected.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"接口不存在"}`, http.StatusNotFound)
	})
	protected.Handle("/", static)

	root := http.NewServeMux()
	root.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	root.Handle("/api/auth/", auth.Routes())
	root.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		if auth.SignedIn(r) {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		serveLogin(static, w, r)
	})
	root.Handle("/", auth.Require(protected))

	srv := &http.Server{
		Addr:              *addr,
		Handler:           root,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("个人工作台已启动 http://%s（今天 %s）", *addr, c.Today())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("服务异常退出: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("关闭超时: %v", err)
	}
	log.Print("已停止")
}

// openBoard 连接看板库并执行迁移。失败时返回 nil store + 原因，不退出进程。
func openBoard(dsn string, c *clock.Clock) (*sql.DB, *boardstore.Store, string) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, nil, err.Error()
	}
	db.SetMaxOpenConns(8)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, nil, err.Error()
	}

	st := boardstore.New(db, c)
	if err := st.Migrate(ctx); err != nil {
		_ = db.Close()
		return nil, nil, err.Error()
	}
	return db, st, ""
}

// serveLogin 把 /login 映射到 embed 的 login.html，复用静态资源的缓存头。
func serveLogin(static http.Handler, w http.ResponseWriter, r *http.Request) {
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/login.html"
	static.ServeHTTP(w, r2)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
