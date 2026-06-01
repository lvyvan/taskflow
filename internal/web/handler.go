package web

import (
	"io/fs"
	"net/http"
	"strings"
)

// Handler 返回包含 Web UI 静态文件服务的 http.Handler。
// 所有非静态文件请求都返回 index.html（SPA 路由）。
func Handler(apiPrefix string) http.Handler {
	staticFS, _ := fs.Sub(StaticFiles, "static")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// API 请求跳过（由上层 mux 处理）
		if strings.HasPrefix(r.URL.Path, apiPrefix) {
			http.NotFound(w, r)
			return
		}

		// 尝试静态文件
		path := r.URL.Path
		if path == "/" {
			path = "/index.html"
		}

		// 去掉前导 /
		filePath := strings.TrimPrefix(path, "/")

		// 检查文件是否存在
		if f, err := staticFS.Open(filePath); err == nil {
			f.Close()
			http.FileServer(http.FS(staticFS)).ServeHTTP(w, r)
			return
		}

		// SPA fallback：返回 index.html
		r.URL.Path = "/"
		http.FileServer(http.FS(staticFS)).ServeHTTP(w, r)
	})
}
