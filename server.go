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

// Server is the HTTP application server.
type Server struct {
	store     *Store
	config    *Config
	scheduler *Scheduler
	udsServer *http.Server
	tcpServer *http.Server
	logger    *slog.Logger
	quitCh    chan struct{} // closed when daemon should exit
}

// NewServer creates a new server.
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

// APIResponse is the standard API response.
type APIResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func apiOK(data any) APIResponse {
	return APIResponse{Code: 0, Message: "操作成功", Data: data}
}

func apiError(code int, msg string) APIResponse {
	return APIResponse{Code: code, Message: msg, Data: nil}
}

// Start starts both UDS and TCP listeners.
func (s *Server) Start() error {
	mux := s.buildMux()

	// UDS listener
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

	// TCP listener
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

// Stop gracefully stops the server.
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

func (s *Server) buildMux() *http.ServeMux {
	mux := http.NewServeMux()

	// Health
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/daemon/status", s.handleDaemonStatus)
	mux.HandleFunc("POST /api/daemon/stop", s.handleDaemonStop)

	// Events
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

	// Stages
	mux.HandleFunc("GET /api/events/{id}/stages", s.handleListStages)
	mux.HandleFunc("POST /api/events/{id}/stages", s.handleCreateStage)
	mux.HandleFunc("GET /api/stages/{id}", s.handleGetStage)
	mux.HandleFunc("PATCH /api/stages/{id}", s.handleUpdateStage)
	mux.HandleFunc("DELETE /api/stages/{id}", s.handleDeleteStage)
	mux.HandleFunc("POST /api/stages/{id}/activate", s.handleActivateStage)
	mux.HandleFunc("POST /api/stages/{id}/complete", s.handleCompleteStage)
	mux.HandleFunc("POST /api/stages/{id}/skip", s.handleSkipStage)
	mux.HandleFunc("POST /api/stages/{id}/log", s.handleStageLog)

	// Tags
	mux.HandleFunc("GET /api/tags", s.handleListTags)
	mux.HandleFunc("POST /api/tags", s.handleCreateTag)
	mux.HandleFunc("GET /api/tags/{id}", s.handleGetTag)
	mux.HandleFunc("PATCH /api/tags/{id}", s.handleUpdateTag)
	mux.HandleFunc("DELETE /api/tags/{id}", s.handleDeleteTag)

	// Inbox
	mux.HandleFunc("GET /api/inbox", s.handleListInbox)
	mux.HandleFunc("GET /api/inbox/{id}", s.handleGetInbox)
	mux.HandleFunc("PATCH /api/inbox/{id}/read", s.handleReadInbox)
	mux.HandleFunc("POST /api/inbox/read-all", s.handleReadAllInbox)
	mux.HandleFunc("DELETE /api/inbox/{id}", s.handleClearInbox)
	mux.HandleFunc("POST /api/inbox/clear-all", s.handleClearAllInbox)

	// Logs
	mux.HandleFunc("GET /api/logs", s.handleListLogs)
	mux.HandleFunc("GET /api/logs/{id}", s.handleGetLog)

	// Config
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PATCH /api/config", s.handleUpdateConfig)

	// Export
	mux.HandleFunc("GET /api/export/events/{id}", s.handleExportEvent)
	mux.HandleFunc("GET /api/export/events", s.handleExportEvents)
	mux.HandleFunc("GET /api/export/stages/{event_id}", s.handleExportStages)
	mux.HandleFunc("GET /api/export/report", s.handleExportReport)
	mux.HandleFunc("GET /api/export/log", s.handleExportLog)
	mux.HandleFunc("GET /api/export/tags", s.handleExportTags)

	// Dashboard
	mux.HandleFunc("GET /api/dashboard/today", s.handleDashboardToday)
	mux.HandleFunc("GET /api/dashboard/quadrant", s.handleDashboardQuadrant)
	mux.HandleFunc("GET /api/dashboard/progress", s.handleDashboardProgress)

	return mux
}

// --- Helper ---

func (s *Server) writeJSON(w http.ResponseWriter, code int, resp APIResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) getID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func decodeJSON(r *http.Request, v any) error {
	// Limit request body to 1MB to prevent OOM attacks
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20) // 1MB
	return json.NewDecoder(r.Body).Decode(v)
}

// isValidDate checks if a string is a valid YYYY-MM-DD date.
func isValidDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// --- Handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(map[string]string{"status": "ok"}))
}

func (s *Server) handleDaemonStatus(w http.ResponseWriter, r *http.Request) {
	pid, _ := os.ReadFile(PIDPath())
	s.writeJSON(w, 200, apiOK(map[string]any{
		"status":  "running",
		"pid":     strings.TrimSpace(string(pid)),
		"started": NowStr(),
	}))
}

func (s *Server) handleDaemonStop(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(map[string]string{"message": "正在停止守护进程"}))
	go func() {
		time.Sleep(100 * time.Millisecond)
		close(s.quitCh) // Signal daemonRunAction to exit gracefully
	}()
}

// QuitChan returns a channel that is closed when the daemon should exit.
func (s *Server) QuitChan() <-chan struct{} {
	return s.quitCh
}

// Events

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

	// Validate date formats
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

// Stages

func (s *Server) handleListStages(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	stages, appErr := s.store.ListStages(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(stages))
}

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

func (s *Server) handleGetStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	st, appErr := s.store.GetStage(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(st))
}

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

func (s *Server) handleDeleteStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.DeleteStage(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

func (s *Server) handleActivateStage(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ActivateStage(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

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

// Tags

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	tags, appErr := s.store.ListTags()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(tags))
}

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

func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.DeleteTag(id, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

// Inbox

func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, appErr := s.store.ListInbox(q.Get("type"), q.Get("unread") == "true")
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(items))
}

func (s *Server) handleGetInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	item, appErr := s.store.GetInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(item))
}

func (s *Server) handleReadInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ReadInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

func (s *Server) handleReadAllInbox(w http.ResponseWriter, r *http.Request) {
	s.store.ReadAllInbox()
	s.writeJSON(w, 200, apiOK(nil))
}

func (s *Server) handleClearInbox(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	appErr := s.store.ClearInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}

func (s *Server) handleClearAllInbox(w http.ResponseWriter, r *http.Request) {
	s.store.ClearAllInbox()
	s.writeJSON(w, 200, apiOK(nil))
}

// Logs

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

func (s *Server) handleGetLog(w http.ResponseWriter, r *http.Request) {
	id, _ := s.getID(r)
	log, appErr := s.store.GetActivityLog(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(log))
}

// Config

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, 200, apiOK(s.config))
}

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
			// Security: only allow localhost bindings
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
			// Check if it's a time alias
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

// Export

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

func (s *Server) handleExportReport(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")

	// Default to current month
	if from == "" && to == "" {
		now := time.Now()
		from = now.Format("2006-01") + "-01"
		to = now.Format("2006-01") + "-31"
	}

	filter := EventFilter{From: from, To: to}
	events, _ := s.store.ListEvents(filter)
	pe, _ := s.store.GetProgressData()

	// Count by status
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

// Dashboard

func (s *Server) handleDashboardToday(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetTodayData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}

func (s *Server) handleDashboardQuadrant(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetQuadrantData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}

func (s *Server) handleDashboardProgress(w http.ResponseWriter, r *http.Request) {
	data, appErr := s.store.GetProgressData()
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(data))
}
