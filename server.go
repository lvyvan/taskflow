// Package main 实现 TaskFlow 守护进程 HTTP 服务器。
//
// 服务器暴露 RESTful JSON API，用于管理事件、阶段、标签、
// 站内信、活动日志、配置和仪表盘数据。同时监听
// Unix Domain Socket（UDS）供本地 CLI 访问，以及可选的 TCP
// 监听器供 HTTP 客户端使用。所有端点返回标准 APIResponse 信封，
// 包含 code、message 和 data 字段。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Server 是 HTTP 应用服务器，处理 TaskFlow 守护进程的所有 API 请求。
// 持有数据存储、配置、调度器的引用，
// 并提供 UDS 和 TCP 监听器。quitCh 通道用于通知守护进程优雅退出。
type Server struct {
	// store 提供数据持久化和业务逻辑操作。
	store *Store
	// config 持有应用的运行时配置。
	config *Config
	// scheduler 管理定时任务和提醒。
	scheduler *Scheduler
	// udsServer 是绑定到 Unix Domain Socket 的 HTTP 服务器。
	udsServer *http.Server
	// tcpServer 是可选的绑定到 TCP 地址的 HTTP 服务器。
	tcpServer *http.Server
	// logger 是服务器中使用的结构化 JSON 日志记录器。
	logger *slog.Logger
	// quitCh 在守护进程应优雅退出时关闭。
	quitCh chan struct{}
}

// NewServer 使用给定的 store、config 和 scheduler 创建新的 Server 实例。
// 配置结构化 JSON 日志记录器，日志级别由 config.Daemon.LogLevel 决定
// （可选 "debug"、"warn"、"error"；其他值默认 info 级别）。
// 日志输出到 stderr。
func NewServer(store *Store, config *Config, scheduler *Scheduler) *Server {
	level := slog.LevelInfo
	switch config.Daemon.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	return &Server{
		store:     store,
		config:    config,
		scheduler: scheduler,
		logger:    logger,
		quitCh:    make(chan struct{}),
	}
}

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

// Start 启动 UDS 和可选的 TCP HTTP 监听器。UDS 监听器始终启动，
// 绑定到 config.ResolvedSocketPath() 的 socket 路径，权限 0600。
// 若 config.Daemon.HTTPEnabled 为 true，同时在配置的主机和端口
// 启动 TCP 监听器。两个监听器共享由 buildMux 构建的请求复用器。
// 每个监听器在独立的 goroutine 中运行，记录启动和错误信息。
func (s *Server) Start() error {
	mux := s.buildMux()

	// UDS 监听器——始终启用，用于本地 CLI 通信。
	socketPath := s.config.ResolvedSocketPath()
	os.Remove(socketPath)
	udsListener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("UDS 监听失败: %w", err)
	}
	os.Chmod(socketPath, 0600)

	s.udsServer = &http.Server{Handler: mux}
	go func() {
		s.logger.Info("UDS 服务启动", "path", socketPath)
		if err := s.udsServer.Serve(udsListener); err != nil && err != http.ErrServerClosed {
			s.logger.Error("UDS 服务异常", "error", err)
		}
	}()

	// TCP 监听器——可选，由 config.Daemon.HTTPEnabled 控制。
	if s.config.Daemon.HTTPEnabled {
		addr := fmt.Sprintf("%s:%d", s.config.Daemon.HTTPHost, s.config.Daemon.HTTPPort)
		s.tcpServer = &http.Server{Addr: addr, Handler: mux}
		go func() {
			s.logger.Info("TCP 服务启动", "addr", addr)
			if err := s.tcpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				s.logger.Error("TCP 服务异常", "error", err)
			}
		}()
	}

	return nil
}

// Stop 优雅关闭 UDS 和 TCP HTTP 服务器，超时时间为 10 秒。
// 服务器停止后，移除 Unix socket 文件和 PID 文件以清理资源。
// 此方法应在守护进程关闭时调用一次。
func (s *Server) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if s.udsServer != nil {
		s.udsServer.Shutdown(ctx)
	}
	if s.tcpServer != nil {
		s.tcpServer.Shutdown(ctx)
	}
	os.Remove(s.config.ResolvedSocketPath())
	os.Remove(PIDPath())
	s.logger.Info("服务器已停止")
}

// QuitChan 返回一个只读通道，当守护进程应退出时关闭。
// 调用者（通常是守护进程主循环）应监听此通道
// 以检测由 /api/daemon/stop 端点发起的关闭信号。
func (s *Server) QuitChan() <-chan struct{} {
	return s.quitCh
}

// buildMux 构建并返回包含所有 API 路由注册的 http.ServeMux。
// 路由按以下分组组织：
//   - 健康检查和守护进程管理：/health、/api/daemon/*
//   - 事件 CRUD 和生命周期：/api/events/*
//   - 阶段 CRUD 和生命周期：/api/stages/*、/api/events/{id}/stages
//   - 标签 CRUD：/api/tags/*
//   - 站内信：/api/inbox/*
//   - 活动日志：/api/logs/*
//   - 配置：/api/config
//   - 数据导出（JSON/CSV/Markdown）：/api/export/*
//   - 仪表盘聚合：/api/dashboard/*
//
// 所有路由使用 Go 1.22+ 的方法模式路由（如 "GET /path"）。
func (s *Server) buildMux() *http.ServeMux {
	mux := http.NewServeMux()

	// 健康检查和守护进程管理端点。
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/daemon/status", s.handleDaemonStatus)
	mux.HandleFunc("POST /api/daemon/stop", s.handleDaemonStop)

	// 事件 CRUD 和生命周期状态转换。
	mux.HandleFunc("GET /api/events", s.handleListEvents)
	mux.HandleFunc("POST /api/events", s.handleCreateEvent)
	mux.HandleFunc("GET /api/events/{id}", s.handleGetEvent)
	mux.HandleFunc("PATCH /api/events/{id}", s.handleUpdateEvent)
	mux.HandleFunc("DELETE /api/events/{id}", s.handleDeleteEvent)
	mux.HandleFunc("POST /api/events/{id}/status", s.handleEventStatus)
	mux.HandleFunc("POST /api/events/{id}/reopen", s.handleEventReopen)
	mux.HandleFunc("POST /api/events/{id}/complete", s.handleEventComplete)
	mux.HandleFunc("POST /api/events/{id}/abandon", s.handleEventAbandon)
	mux.HandleFunc("POST /api/events/{id}/extend", s.handleEventExtend)
	mux.HandleFunc("POST /api/events/{id}/jump", s.handleEventJump)
	mux.HandleFunc("POST /api/events/{id}/links", s.handleEventLinks)

	// 阶段 CRUD 和生命周期操作，支持通过事件 ID 或阶段 ID 访问。
	mux.HandleFunc("GET /api/events/{id}/stages", s.handleListStages)
	mux.HandleFunc("POST /api/events/{id}/stages", s.handleCreateStage)
	mux.HandleFunc("GET /api/stages/{id}", s.handleGetStage)
	mux.HandleFunc("PATCH /api/stages/{id}", s.handleUpdateStage)
	mux.HandleFunc("DELETE /api/stages/{id}", s.handleDeleteStage)
	mux.HandleFunc("POST /api/stages/{id}/activate", s.handleActivateStage)
	mux.HandleFunc("POST /api/stages/{id}/complete", s.handleCompleteStage)
	mux.HandleFunc("POST /api/stages/{id}/skip", s.handleSkipStage)
	mux.HandleFunc("POST /api/stages/{id}/log", s.handleStageLog)

	// 标签 CRUD 端点。
	mux.HandleFunc("GET /api/tags", s.handleListTags)
	mux.HandleFunc("POST /api/tags", s.handleCreateTag)
	mux.HandleFunc("GET /api/tags/{id}", s.handleGetTag)
	mux.HandleFunc("PATCH /api/tags/{id}", s.handleUpdateTag)
	mux.HandleFunc("DELETE /api/tags/{id}", s.handleDeleteTag)

	// 站内信端点：列表、已读和清除。
	mux.HandleFunc("GET /api/inbox", s.handleListInbox)
	mux.HandleFunc("GET /api/inbox/{id}", s.handleGetInbox)
	mux.HandleFunc("PATCH /api/inbox/{id}/read", s.handleReadInbox)
	mux.HandleFunc("POST /api/inbox/read-all", s.handleReadAllInbox)
	mux.HandleFunc("DELETE /api/inbox/{id}", s.handleClearInbox)
	mux.HandleFunc("POST /api/inbox/clear-all", s.handleClearAllInbox)

	// 活动日志查询端点。
	mux.HandleFunc("GET /api/logs", s.handleListLogs)
	mux.HandleFunc("GET /api/logs/{id}", s.handleGetLog)

	// 配置读取和更新端点。
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PATCH /api/config", s.handleUpdateConfig)

	// 数据导出端点，支持 JSON、CSV 和 Markdown 格式。
	mux.HandleFunc("GET /api/export/events/{id}", s.handleExportEvent)
	mux.HandleFunc("GET /api/export/events", s.handleExportEvents)
	mux.HandleFunc("GET /api/export/stages/{event_id}", s.handleExportStages)
	mux.HandleFunc("GET /api/export/report", s.handleExportReport)
	mux.HandleFunc("GET /api/export/log", s.handleExportLog)
	mux.HandleFunc("GET /api/export/tags", s.handleExportTags)

	// 仪表盘聚合数据端点。
	mux.HandleFunc("GET /api/dashboard/today", s.handleDashboardToday)
	mux.HandleFunc("GET /api/dashboard/quadrant", s.handleDashboardQuadrant)
	mux.HandleFunc("GET /api/dashboard/progress", s.handleDashboardProgress)

	return mux
}

// --- 辅助函数 ---

// writeJSON 将给定的 APIResponse 序列化为 JSON 并写入 HTTP 响应，
// 使用指定的状态码。设置 Content-Type 为 "application/json"。
func (s *Server) writeJSON(w http.ResponseWriter, code int, resp APIResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(resp)
}

// getID 从请求中提取 {id} 路径参数并解析为 int64。
// 路径值缺失或非有效整数时返回错误。
func (s *Server) getID(r *http.Request) (int64, error) {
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

// --- 处理器 ---

// handleHealth 响应 GET /health，返回简单的状态检查。
// 返回 {"code":0,"message":"操作成功","data":{"status":"ok"}}，
// 供负载均衡器和监控系统验证服务器是否运行。
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(map[string]string{"status": "ok"}))
}

// handleDaemonStatus 响应 GET /api/daemon/status，返回当前守护进程状态，
// 包括从 PID 文件读取的 PID 和当前时间戳。
// 此端点供 CLI 工具检查守护进程健康状态。
func (s *Server) handleDaemonStatus(w http.ResponseWriter, r *http.Request) {
	pid, _ := os.ReadFile(PIDPath())
	s.writeJSON(w, 200, apiOK(map[string]any{
		"status":  "running",
		"pid":     strings.TrimSpace(string(pid)),
		"started": NowStr(),
	}))
}

// handleDaemonStop 响应 POST /api/daemon/stop，返回确认消息，
// 然后在 100ms 延迟后发起优雅关闭。
// 关闭通过关闭 quitCh 通道通知，守护进程主循环监听此通道以干净退出。
func (s *Server) handleDaemonStop(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(map[string]string{"message": "正在停止守护进程"}))
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(s.quitCh) // 通知 daemonRunAction 优雅退出
	}()
}

// --- 事件 ---

// handleListEvents 响应 GET /api/events，返回过滤后的事件列表。
// 支持状态、分类、标签、重要性、紧急性、日期范围
// （from/to、deadline_from/deadline_to、plan_from/plan_to）、
// 关键词搜索（q）和超期时长过滤的查询参数。
func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := EventFilter{
		Status:       q.Get("status"),
		Category:     q.Get("category"),
		Tag:          q.Get("tag"),
		Important:    q.Get("important") == "true" || q.Get("important") == "1",
		Urgent:       q.Get("urgent") == "true" || q.Get("urgent") == "1",
		From:         q.Get("from"),
		To:           q.Get("to"),
		DeadlineFrom: q.Get("deadline_from"),
		DeadlineTo:   q.Get("deadline_to"),
		PlanFrom:     q.Get("plan_from"),
		PlanTo:       q.Get("plan_to"),
		Keyword:      q.Get("q"),
	}
	if d := q.Get("overdue"); d != "" {
		if days, err := ParseDuration(d); err == nil {
			filter.OverdueDays = days
		}
	}

	events, appErr := s.store.ListEvents(filter)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(events))
}

// handleCreateEvent 响应 POST /api/events，创建新事件。
// 请求体必须包含 JSON 格式的事件字段。日期字段
// （plan_start_date、deadline）校验为 YYYY-MM-DD 格式。
// 未指定分类时默认为 "work"。可通过提供标签 ID 数组关联标签。
func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Category        string   `json:"category"`
		Type            string   `json:"type"`
		PlanStartDate   string   `json:"plan_start_date"`
		Deadline        string   `json:"deadline"`
		CalendarRule    string   `json:"calendar_rule"`
		Important       bool     `json:"important"`
		Urgent          bool     `json:"urgent"`
		Tags            []int    `json:"tags"`
		DefaultReminder any      `json:"default_reminder"`
		Note            string   `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}

	// 校验日期格式
	if req.PlanStartDate != "" && !isValidDate(req.PlanStartDate) {
		s.writeJSON(w, 400, apiError(400, "无效的计划开始日期格式，应为 YYYY-MM-DD"))
		return
	}
	if req.Deadline != "" && !isValidDate(req.Deadline) {
		s.writeJSON(w, 400, apiError(400, "无效的截止日期格式，应为 YYYY-MM-DD"))
		return
	}

	imp, urg := 0, 0
	if req.Important {
		imp = 1
	}
	if req.Urgent {
		urg = 1
	}
	reminder := ""
	if req.DefaultReminder != nil {
		reminder = ToJSONString(req.DefaultReminder)
	}

	e := &Event{
		Name:            req.Name,
		Description:     req.Description,
		Category:        Category(req.Category),
		Type:            EventType(req.Type),
		PlanStartDate:   req.PlanStartDate,
		Deadline:        req.Deadline,
		CalendarRule:    req.CalendarRule,
		Important:       imp,
		Urgent:          urg,
		DefaultReminder: reminder,
		Note:            req.Note,
	}
	if e.Category == "" {
		e.Category = CatWork
	}

	result, appErr := s.store.CreateEvent(e, req.Tags, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 201, apiOK(result))
}

// handleGetEvent 响应 GET /api/events/{id}，返回给定 ID 的完整事件详情。
// ID 无效时返回 400。
func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	e, appErr := s.store.GetEvent(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(e))
}

// handleUpdateEvent 响应 PATCH /api/events/{id}，对指定事件应用部分更新（补丁）。
// 补丁是包含要更新的字段-值对的 JSON 对象。成功时返回更新后的事件。
func (s *Server) handleUpdateEvent(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
	appErr := s.store.UpdateEvent(id, patch, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	e, _ := s.store.GetEvent(id)
	s.writeJSON(w, 200, apiOK(e))
}

// handleDeleteEvent 响应 DELETE /api/events/{id}，永久移除指定事件及其关联数据。
func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	appErr := s.store.DeleteEvent(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventStatus 响应 POST /api/events/{id}/status，更改指定事件的状态。
// 新状态在请求体中以 {"status": "..."} 提供。
func (s *Server) handleEventStatus(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
	appErr := s.store.ChangeEventStatus(id, EventStatus(req.Status), s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventReopen 响应 POST /api/events/{id}/reopen，重新开放
// 之前已完成或已放弃的事件。可选提供 new_deadline 延长事件截止日期。
func (s *Server) handleEventReopen(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		NewDeadline string `json:"new_deadline"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
	appErr := s.store.ReopenEvent(id, req.NewDeadline, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventComplete 响应 POST /api/events/{id}/complete，将事件标记为已完成。
// 可选提供 conclusion_notes 记录结果或摘要。
func (s *Server) handleEventComplete(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	decodeJSON(r, &req)
	appErr := s.store.CompleteEvent(id, req.ConclusionNotes, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventAbandon 响应 POST /api/events/{id}/abandon，将事件标记为已放弃。
// 可选提供 conclusion_notes 记录放弃原因。
func (s *Server) handleEventAbandon(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	decodeJSON(r, &req)
	appErr := s.store.AbandonEvent(id, req.ConclusionNotes, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventExtend 响应 POST /api/events/{id}/extend，延长事件截止日期到新日期。
// 延期原因为必填项，记录在活动日志中。
func (s *Server) handleEventExtend(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		NewDeadline string `json:"new_deadline"`
		Reason      string `json:"reason"`
	}
	decodeJSON(r, &req)
	appErr := s.store.ExtendDeadline(id, req.NewDeadline, req.Reason, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventJump 响应 POST /api/events/{id}/jump，将当前事件标记为已跳转，
// 并可选创建新的目标事件。target_ids 字段指定要关联的现有事件，
// 也可创建新事件。记录原因和可选的 conclusion_notes。
func (s *Server) handleEventJump(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		TargetIDs      []int64 `json:"target_ids"`
		Reason         string  `json:"reason"`
		ConclusionNotes string `json:"conclusion_notes"`
	}
	decodeJSON(r, &req)
	appErr := s.store.JumpEvent(id, req.TargetIDs, req.Reason, req.ConclusionNotes, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleEventLinks 响应 POST /api/events/{id}/links，添加或移除
// 与事件关联的文件/目录路径。action 字段控制操作
// （默认 "add"，或 "remove"）。paths 为要关联或解除关联的文件系统路径。
func (s *Server) handleEventLinks(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		Paths  []string `json:"paths"`
		Action string   `json:"action"`
	}
	decodeJSON(r, &req)
	if req.Action == "" {
		req.Action = "add"
	}
	appErr := s.store.LinkEvent(id, req.Paths, req.Action, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// --- 阶段 ---

// handleListStages 响应 GET /api/events/{id}/stages，返回指定事件的所有阶段，
// 按序号排列。
func (s *Server) handleListStages(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	stages, appErr := s.store.ListStages(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(stages))
}

// handleCreateStage 响应 POST /api/events/{id}/stages，在指定事件中创建新阶段。
// 请求体包含阶段详情，如名称、描述、plan_date、deadline、提醒设置
// 以及重要性/紧急性标记。
func (s *Server) handleCreateStage(w http.ResponseWriter, r *http.Request) {
	eventID, _ := s.getID(r)
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		PlanDate    string `json:"plan_date"`
		Deadline    string `json:"deadline"`
		Reminder    any    `json:"reminder"`
		Important   *bool  `json:"important"`
		Urgent      *bool  `json:"urgent"`
	}
	decodeJSON(r, &req)

	st := &Stage{
		Name:        req.Name,
		Description: req.Description,
		PlanDate:    req.PlanDate,
		Deadline:    req.Deadline,
	}
	if req.Reminder != nil {
		st.Reminder = ToJSONString(req.Reminder)
	}
	if req.Important != nil {
		v := 0
		if *req.Important {
			v = 1
		}
		st.Important = &v
	}
	if req.Urgent != nil {
		v := 0
		if *req.Urgent {
			v = 1
		}
		st.Urgent = &v
	}

	result, appErr := s.store.CreateStage(eventID, st, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 201, apiOK(result))
}

// handleGetStage 响应 GET /api/stages/{id}，返回指定阶段的完整详情。
func (s *Server) handleGetStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	st, appErr := s.store.GetStage(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(st))
}

// handleUpdateStage 响应 PATCH /api/stages/{id}，对指定阶段应用部分更新。
// 成功时返回更新后的阶段。
func (s *Server) handleUpdateStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var patch map[string]any
	decodeJSON(r, &patch)
	appErr := s.store.UpdateStage(id, patch, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	st, _ := s.store.GetStage(id)
	s.writeJSON(w, 200, apiOK(st))
}

// handleDeleteStage 响应 DELETE /api/stages/{id}，永久移除指定阶段。
func (s *Server) handleDeleteStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.DeleteStage(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleActivateStage 响应 POST /api/stages/{id}/activate，将阶段转为 "active" 状态，
// 表示此阶段的工作已开始。
func (s *Server) handleActivateStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ActivateStage(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleCompleteStage 响应 POST /api/stages/{id}/complete，将阶段标记为已完成。
// 可选的 conclusion_notes 记录结果。
func (s *Server) handleCompleteStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	decodeJSON(r, &req)
	appErr := s.store.CompleteStage(id, req.ConclusionNotes, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleSkipStage 响应 POST /api/stages/{id}/skip，将阶段标记为已跳过。
// 可选的 conclusion_notes 解释跳过原因。
func (s *Server) handleSkipStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	decodeJSON(r, &req)
	appErr := s.store.SkipStage(id, req.ConclusionNotes, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleStageLog 响应 POST /api/stages/{id}/log，向指定阶段追加进展日志条目。
// content 字段包含日志文本。
func (s *Server) handleStageLog(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		Content string `json:"content"`
	}
	decodeJSON(r, &req)
	appErr := s.store.AppendProgressLog(id, req.Content, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// --- 标签 ---

// handleListTags 响应 GET /api/tags，返回所有已定义的标签。
func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	tags, appErr := s.store.ListTags()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(tags))
}

// handleCreateTag 响应 POST /api/tags，使用给定的名称、描述和颜色创建新标签。
func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	decodeJSON(r, &req)
	tag, appErr := s.store.CreateTag(req.Name, req.Description, req.Color)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 201, apiOK(tag))
}

// handleGetTag 响应 GET /api/tags/{id}，返回标签详情及与该标签关联的所有事件。
func (s *Server) handleGetTag(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	tag, appErr := s.store.GetTag(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	events, _ := s.store.GetTagEvents(id)
	s.writeJSON(w, 200, apiOK(map[string]any{"tag": tag, "events": events}))
}

// handleUpdateTag 响应 PATCH /api/tags/{id}，更新标签的名称、描述和/或颜色。
// 使用指针字段区分"未提供"和"设为空字符串"。
func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Color       *string `json:"color"`
	}
	decodeJSON(r, &req)
	appErr := s.store.UpdateTag(id, req.Name, req.Description, req.Color, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	tag, _ := s.store.GetTag(id)
	s.writeJSON(w, 200, apiOK(tag))
}

// handleDeleteTag 响应 DELETE /api/tags/{id}，永久移除指定标签。
func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.DeleteTag(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// --- 站内信 ---

// handleListInbox 响应 GET /api/inbox，返回站内信消息，
// 可选按类型和未读状态过滤。查询参数：type（消息类型过滤）、
// unread（布尔值，"true" 仅显示未读消息）。
func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, appErr := s.store.ListInbox(q.Get("type"), q.Get("unread") == "true")
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(items))
}

// handleGetInbox 响应 GET /api/inbox/{id}，返回指定站内信消息的完整详情。
func (s *Server) handleGetInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	item, appErr := s.store.GetInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(item))
}

// handleReadInbox 响应 PATCH /api/inbox/{id}/read，将指定站内信消息标记为已读。
func (s *Server) handleReadInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ReadInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleReadAllInbox 响应 POST /api/inbox/read-all，将所有未读消息一次性标记为已读。
func (s *Server) handleReadAllInbox(w http.ResponseWriter, r *http.Request) {
	s.store.ReadAllInbox()
	s.writeJSON(w, 200, apiOK(nil))
}

// handleClearInbox 响应 DELETE /api/inbox/{id}，永久移除指定站内信消息。
func (s *Server) handleClearInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ClearInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// handleClearAllInbox 响应 POST /api/inbox/clear-all，永久移除所有站内信消息（清空收件箱）。
func (s *Server) handleClearAllInbox(w http.ResponseWriter, r *http.Request) {
	s.store.ClearAllInbox()
	s.writeJSON(w, 200, apiOK(nil))
}

// --- 活动日志 ---

// handleListLogs 响应 GET /api/logs，返回活动日志条目，
// 可选按操作类型、对象类型、对象 ID 和日期范围（from/to）过滤。
func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := LogFilter{
		Operation:  q.Get("operation"),
		ObjectType: q.Get("object_type"),
		ObjectID:   q.Get("object_id"),
		From:       q.Get("from"),
		To:         q.Get("to"),
	}
	logs, appErr := s.store.ListActivityLogs(filter)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(logs))
}

// handleGetLog 响应 GET /api/logs/{id}，返回指定活动日志条目的完整详情。
func (s *Server) handleGetLog(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	log, appErr := s.store.GetActivityLog(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(log))
}

// --- 配置 ---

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
			s.config.User.Name = v
		case "daemon.log_level":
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

	if err := SaveConfig(s.config); err != nil {
		s.writeJSON(w, 500, apiError(500, "保存配置失败"))
		return
	}
	s.writeJSON(w, 200, apiOK(s.config))
}

// --- 导出 ---

// handleExportEvent 响应 GET /api/export/events/{id}，以请求的格式
// 导出单个事件（json、csv 或默认 markdown）。
// 响应包含 Content-Disposition 头用于文件下载。
func (s *Server) handleExportEvent(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	format := r.URL.Query().Get("format")
	e, appErr := s.store.GetEvent(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=event_%d.%s", id, formatType(format)))
	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(e)
	case "csv":
		csv, _ := s.store.ExportEventsCSV([]Event{*e})
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\n- 分类: %s\n- 状态: %s\n- 截止: %s\n\n%s", e.Name, e.Category, e.Status, e.Deadline, e.Description)
	}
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

// handleExportEvents 响应 GET /api/export/events，按状态和分类过滤导出多个事件。
// 支持 json、csv 和 markdown 输出格式。
func (s *Server) handleExportEvents(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	q := r.URL.Query()
	filter := EventFilter{
		Status:   q.Get("status"),
		Category: q.Get("category"),
	}
	events, _ := s.store.ListEvents(filter)

	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(events)
	case "csv":
		csv, _ := s.store.ExportEventsCSV(events)
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown")
		fmt.Fprintln(w, "# 事件列表"); fmt.Fprintln(w)
		for _, e := range events {
			fmt.Fprintf(w, "- [%s] %s (截止: %s)\n", e.Status, e.Name, e.Deadline)
		}
	}
}

// handleExportStages 响应 GET /api/export/stages/{event_id}，导出指定事件的所有阶段。
// 支持 json、csv 和 markdown 格式。
func (s *Server) handleExportStages(w http.ResponseWriter, r *http.Request) {
	eventIDStr := r.PathValue("event_id")
	eventID, _ := strconv.ParseInt(eventIDStr, 10, 64)
	format := r.URL.Query().Get("format")
	stages, _ := s.store.ListStages(eventID)

	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stages)
	case "csv":
		csv, _ := s.store.ExportStagesCSV(stages)
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown")
		fmt.Fprintln(w, "# 阶段列表"); fmt.Fprintln(w)
		for _, st := range stages {
			fmt.Fprintf(w, "- [%s] %s (计划: %s)\n", st.Status, st.Name, st.PlanDate)
		}
	}
}

// handleExportReport 响应 GET /api/export/report，生成指定日期范围的综合工作报告。
// 未提供 from/to 日期时默认为当月。报告包含按状态分组的事件摘要
// 和每个事件的进度百分比。支持 json 和 markdown 格式。
func (s *Server) handleExportReport(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	// 默认为当月
	if from == "" && to == "" {
		now := time.Now()
		from = now.Format("2006-01") + "-01"
		to = now.Format("2006-01") + "-31"
	}

	filter := EventFilter{From: from, To: to}
	events, _ := s.store.ListEvents(filter)
	pe, _ := s.store.GetProgressData()

	// 按状态统计
	statusCount := map[string]int{}
	for _, e := range events {
		statusCount[string(e.Status)]++
	}

	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"events":   events,
			"progress": pe,
			"summary": map[string]any{
				"total":   len(events),
				"statuses": statusCount,
			},
		})
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprintln(w, "═══ TaskFlow 工作报告 ═══")
		fmt.Fprintf(w, "时间范围: %s ~ %s\n", from, to)
		fmt.Fprintf(w, "生成时间: %s\n\n", NowStr())

		fmt.Fprintf(w, "总事件数: %d", len(events))
		if len(statusCount) > 0 {
			fmt.Fprintf(w, " (")
			first := true
			for st, cnt := range statusCount {
				if !first {
					fmt.Fprintf(w, ", ")
				}
				fmt.Fprintf(w, "%s: %d", st, cnt)
				first = false
			}
			fmt.Fprintf(w, ")")
		}
		fmt.Fprintln(w)

		fmt.Fprintln(w, "\n─── 事件进度 ─────────────────────")
		for _, p := range pe {
			fmt.Fprintf(w, "  - %s: %d%% (%d/%d)\n", p.Name, p.ProgressPercent, p.CompletedStages+p.SkippedStages, p.TotalStages)
		}
	}
}

// handleExportLog 响应 GET /api/export/log，按操作和对象类型过滤导出活动日志条目。
// 支持 json、csv 和 markdown 格式。
func (s *Server) handleExportLog(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	q := r.URL.Query()
	filter := LogFilter{Operation: q.Get("operation"), ObjectType: q.Get("object_type")}
	logs, _ := s.store.ListActivityLogs(filter)

	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(logs)
	case "csv":
		csv, _ := s.store.ExportLogsCSV(logs)
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown")
		fmt.Fprintln(w, "# 活动日志"); fmt.Fprintln(w)
		for _, l := range logs {
			fmt.Fprintf(w, "- %s [%s] %s %s: %s\n", l.Timestamp, l.Operation, l.ObjectType, l.ObjectID, l.ChangeSummary)
		}
	}
}

// handleExportTags 响应 GET /api/export/tags，导出所有标签。
// 支持 json、csv 和 markdown 格式。
func (s *Server) handleExportTags(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	tags, _ := s.store.ListTags()

	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(tags)
	case "csv":
		csv, _ := s.store.ExportTagsCSV(tags)
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown")
		fmt.Fprintln(w, "# 标签列表"); fmt.Fprintln(w)
		for _, t := range tags {
			fmt.Fprintf(w, "- %s: %s\n", t.Name, t.Description)
		}
	}
}

// --- 仪表盘 ---

// handleDashboardToday 响应 GET /api/dashboard/today，返回今日事件和任务的汇总数据，
// 包括按状态统计的数量和即将到来的截止日期。
func (s *Server) handleDashboardToday(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetTodayData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}

// handleDashboardQuadrant 响应 GET /api/dashboard/quadrant，返回按艾森豪威尔矩阵
// （紧急/重要象限）组织的事件数据，用于优先级可视化。
func (s *Server) handleDashboardQuadrant(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetQuadrantData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}

// handleDashboardProgress 响应 GET /api/dashboard/progress，返回每个事件的阶段完成进度数据，
// 包括阶段总数、已完成/已跳过数量和百分比。
func (s *Server) handleDashboardProgress(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetProgressData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}
