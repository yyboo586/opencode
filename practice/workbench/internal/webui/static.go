package webui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// Static 托管 embed 进去的静态文件。
//
// 必须自己做缓存头：embed.FS 的 ModTime 是零值，http.FileServer 因此不发
// Last-Modified，也不发 ETag，浏览器无法判断资源是否过期。后果实测过：
// 删掉某个字段后，用户手上的旧 JS 还继续发它，接口回 400。
//
// 这里按内容算 ETag + Cache-Control: no-cache（允许缓存但每次协商），
// 未变更时回 304，几乎零成本；部署后普通刷新就能拿到新资源。
//
// 目录请求（/board/）映射到其 index.html，不带斜杠的目录先重定向，
// 否则页面里的相对路径（style.css）会解析到错误的父目录。
func Static(fsys fs.FS) http.Handler {
	h := &staticHandler{fsys: fsys, etags: make(map[string]string, 8)}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, readErr := fs.ReadFile(fsys, p)
		if readErr != nil {
			return nil
		}
		h.etags[p] = etagOf(data)
		return nil
	})
	return h
}

type staticHandler struct {
	fsys  fs.FS
	etags map[string]string
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	} else if strings.HasSuffix(r.URL.Path, "/") {
		name = path.Join(name, "index.html")
	}

	if info, err := fs.Stat(h.fsys, name); err == nil && info.IsDir() {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}

	data, err := fs.ReadFile(h.fsys, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	etag, ok := h.etags[name]
	if !ok {
		etag = etagOf(data)
	}

	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func etagOf(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}
