// Package server 实现 TaskFlow 守护进程的 HTTP API 服务器层。
//
// 服务器暴露 RESTful JSON API，用于管理事件、阶段、标签、
// 站内信、活动日志、配置和仪表盘数据。同时监听
// Unix Domain Socket（UDS）供本地 CLI 访问，以及可选的 TCP
// 监听器供 HTTP 客户端使用。所有端点返回标准 APIResponse 信封，
// 包含 code、message 和 data 字段。
package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// APIResponse 是所有 API 端点返回的标准 JSON 信封。
// Code 为 0 表示成功；非零表示错误。Data 持有响应载荷
// （错误或空响应时为 nil）。
type APIResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// apiOK 返回成功的 APIResponse，包含给定的数据载荷和默认成功消息 "操作成功"。
func apiOK(data any) APIResponse {
	return APIResponse{Code: 0, Message: "操作成功", Data: data}
}

// apiError 返回错误的 APIResponse，包含给定的错误代码和消息。
// 错误响应的 data 字段始终为 nil。
func apiError(code int, msg string) APIResponse {
	return APIResponse{Code: code, Message: msg, Data: nil}
}

// writeJSON 将给定的 APIResponse 序列化为 JSON 并写入 HTTP 响应，
// 使用指定的状态码。设置 Content-Type 为 "application/json"。
func writeJSON(w http.ResponseWriter, code int, resp APIResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(resp)
}

// getID 从请求中提取 {id} 路径参数并解析为 int64。
// 路径值缺失或非有效整数时返回错误。
func getID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// decodeJSON 读取请求体并解码为给定值 v。
// 使用 http.MaxBytesReader 将请求体限制为 1MB 以防止内存耗尽攻击。
func decodeJSON(r *http.Request, v any) error {
	// 限制请求体为 1MB 以防止 OOM 攻击
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20) // 1MB
	return json.NewDecoder(r.Body).Decode(v)
}

// isValidDate 检查字符串是否为 "YYYY-MM-DD" 格式的有效日期。
// 对长度不为 10 或 time.Parse 无法解析的字符串返回 false。
func isValidDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// formatType 规范化导出格式字符串。"json" 返回 "json"，
// "csv" 返回 "csv"，其他值（含空字符串）默认返回 "md"（Markdown）。
func formatType(f string) string {
	switch f {
	case "json":
		return "json"
	case "csv":
		return "csv"
	default:
		return "md"
	}
}
