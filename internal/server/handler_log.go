package server

import (
	"net/http"
	"strconv"

	"taskflow/internal/model"
)

// handleListLogs 响应 GET /api/logs，返回活动日志条目，
// 可选按操作类型、对象类型、对象 ID 和日期范围（from/to）过滤。
func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := model.LogFilter{
		Operation:  q.Get("operation"),
		ObjectType: q.Get("object_type"),
		ObjectID:   q.Get("object_id"),
		From:       q.Get("from"),
		To:         q.Get("to"),
	}
	if p, _ := strconv.Atoi(q.Get("page")); p > 0 {
		filter.Pagination.Page = p
		filter.Pagination.PageSize, _ = strconv.Atoi(q.Get("page_size"))
	}
	logs, total, appErr := s.store.ListActivityLogs(filter)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	if !filter.Pagination.IsEmpty() {
		s.writeJSON(w, 200, apiOK(model.NewPageResult(logs, total, filter.Pagination.Page, filter.Pagination.PageSize)))
	} else {
		s.writeJSON(w, 200, apiOK(logs))
	}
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
