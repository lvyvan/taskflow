package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"taskflow/internal/config"
)

// handleGetConfig 响应 GET /api/config，返回当前运行时配置对象。
func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(s.config))
}

// handleUpdateConfig 响应 PATCH /api/config，从请求体应用配置变更。
// 支持的键包括 user.name、daemon.log_level、daemon.http_port、
// daemon.http_host（仅限 localhost 绑定：127.0.0.1、localhost、::1 以确保安全）、
// daemon.http_enabled、display.no_color、display.date_format，
// 以及 time_aliases.* 用于自定义时间别名映射。
// 应用变更后，通过 SaveConfig 将配置持久化到磁盘。
func (s *Server) handleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}

	for key, val := range patch {
		v := fmt.Sprintf("%v", val)
		switch key {
		case "user.name":
			if strings.TrimSpace(v) == "" {
				s.writeJSON(w, 400, apiError(400, "用户名不能为空"))
				return
			}
			s.config.User.Name = v
		case "daemon.log_level":
			if v != "debug" && v != "info" && v != "warn" && v != "error" {
				s.writeJSON(w, 400, apiError(400, "无效的日志级别，可选值: debug, info, warn, error"))
				return
			}
			s.config.Daemon.LogLevel = v
		case "daemon.http_port":
			if port, err := strconv.Atoi(v); err == nil {
				s.config.Daemon.HTTPPort = port
			}
		case "daemon.http_host":
			// 安全性：仅允许 localhost 绑定以防止守护进程 API
			// 被未授权的网络访问。
			if v != "127.0.0.1" && v != "localhost" && v != "::1" {
				s.logger.Warn("拒绝非 localhost 的 http_host 设置", "value", v)
				continue
			}
			s.config.Daemon.HTTPHost = v
		case "daemon.http_enabled":
			s.config.Daemon.HTTPEnabled = v == "true" || v == "1"
		case "display.no_color":
			s.config.Display.NoColor = v == "true" || v == "1"
		case "display.date_format":
			s.config.Display.DateFormat = v
		default:
			// 检查是否为时间别名——如 "time_aliases.morning"
			// 的键映射到自定义时间表达式。
			if strings.HasPrefix(key, "time_aliases.") {
				alias := strings.TrimPrefix(key, "time_aliases.")
				if s.config.TimeAliases == nil {
					s.config.TimeAliases = map[string]string{}
				}
				s.config.TimeAliases[alias] = v
			}
		}
	}

	if err := config.SaveConfig(s.config); err != nil {
		s.writeJSON(w, 500, apiError(500, "保存配置失败"))
		return
	}
	s.writeJSON(w, 200, apiOK(s.config))
}
