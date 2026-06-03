package web

import (
	"io"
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

		// 解析文件路径
		path := r.URL.Path
		if path == "/" {
			path = "index.html"
		} else {
			path = strings.TrimPrefix(path, "/")
		}

		// 尝试打开请求的文件
		f, err := staticFS.Open(path)
		if err != nil {
			// SPA fallback：文件不存在时返回 index.html
			f, err = staticFS.Open("index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
		}
		defer f.Close()

		// 读取文件内容并写入响应
		data, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		// 根据文件扩展名设置 Content-Type
		if ct := http.DetectContentType(data); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Write(data)
	})
}
