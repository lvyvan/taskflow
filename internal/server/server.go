package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"taskflow/internal/config"
	"taskflow/internal/model"
	"taskflow/internal/scheduler"
	"taskflow/internal/store"
	"taskflow/internal/web"
)

// Server 是 HTTP 应用服务器，处理 TaskFlow 守护进程的所有 API 请求。
// 持有数据存储、配置、调度器的引用，
// 并提供 UDS 和 TCP 监听器。quitCh 通道用于通知守护进程优雅退出。
type Server struct {
	// store 提供数据持久化和业务逻辑操作。
	store *store.Store
	// config 持有应用的运行时配置。
	config *config.Config
	// scheduler 管理定时任务和提醒。
	scheduler *scheduler.Scheduler
	// logger 是服务器中使用的结构化 JSON 日志记录器。
	logger *slog.Logger
	// udsServer 是绑定到 Unix Domain Socket 的 HTTP 服务器。
	udsServer *http.Server
	// tcpServer 是可选的绑定到 TCP 地址的 HTTP 服务器。
	tcpServer *http.Server
	// quitCh 在守护进程应优雅退出时关闭。
	quitCh chan struct{}
}

// NewServer 使用给定的 store、config 和 scheduler 创建新的 Server 实例。
// 配置结构化 JSON 日志记录器，日志级别由 config.Daemon.LogLevel 决定
// （可选 "debug"、"warn"、"error"；其他值默认 info 级别）。
// 日志输出到 stderr。
func NewServer(st *store.Store, cfg *config.Config, sc *scheduler.Scheduler) *Server {
	level := slog.LevelInfo
	switch cfg.Daemon.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	return &Server{
		store:     st,
		config:    cfg,
		scheduler: sc,
		logger:    logger,
		quitCh:    make(chan struct{}),
	}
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

	s.udsServer = &http.Server{
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	go func() {
		s.logger.Info("UDS 服务启动", "path", socketPath)
		if err := s.udsServer.Serve(udsListener); err != nil && err != http.ErrServerClosed {
			s.logger.Error("UDS 服务异常", "error", err)
		}
	}()

	// TCP 监听器——可选，由 config.Daemon.HTTPEnabled 控制。
	if s.config.Daemon.HTTPEnabled {
		addr := fmt.Sprintf("%s:%d", s.config.Daemon.HTTPHost, s.config.Daemon.HTTPPort)
		s.tcpServer = &http.Server{
			Addr:         addr,
			Handler:      mux,
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 30 * time.Second,
			IdleTimeout:  120 * time.Second,
		}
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
	os.Remove(config.PIDPath())
	s.logger.Info("服务器已停止")
}

// QuitChan 返回一个只读通道，当守护进程应退出时关闭。
// 调用者（通常是守护进程主循环）应监听此通道
// 以检测由 /api/daemon/stop 端点发起的关闭信号。
func (s *Server) QuitChan() <-chan struct{} {
	return s.quitCh
}

// writeJSON 是 Server 的辅助方法，委托给包级别的 writeJSON 函数。
func (s *Server) writeJSON(w http.ResponseWriter, code int, resp APIResponse) {
	writeJSON(w, code, resp)
}

// getID 是 Server 的辅助方法，委托给包级别的 getID 函数。
func (s *Server) getID(r *http.Request) (int64, error) {
	return getID(r)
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
	mux.HandleFunc("GET /api/events/{id}/tags", s.handleGetEventTags)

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

	// 数据备份端点。
	mux.HandleFunc("GET /api/backup/export", s.handleBackupExport)

	// Web UI 静态文件服务（catch-all，放最后）。
	webHandler := web.Handler("/api")
	mux.Handle("/{path...}", webHandler)

	return mux
}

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
	pid, _ := os.ReadFile(config.PIDPath())
	s.writeJSON(w, 200, apiOK(map[string]any{
		"status":  "running",
		"pid":     strings.TrimSpace(string(pid)),
		"started": model.NowStr(),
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
