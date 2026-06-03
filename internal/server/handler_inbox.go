package server

import (
	"net/http"
	"strconv"

	"taskflow/internal/model"
)

// handleListInbox 响应 GET /api/inbox，返回站内信消息，
// 可选按类型和未读状态过滤。查询参数：type（消息类型过滤）、
// unread（布尔值，"true" 仅显示未读消息）。
func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var pagination model.Pagination
	if p, _ := strconv.Atoi(q.Get("page")); p > 0 {
		pagination.Page = p
		pagination.PageSize, _ = strconv.Atoi(q.Get("page_size"))
	}
	items, total, appErr := s.store.ListInbox(q.Get("type"), q.Get("unread") == "true", pagination)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	if !pagination.IsEmpty() {
		s.writeJSON(w, 200, apiOK(model.NewPageResult(items, total, pagination.Page, pagination.PageSize)))
	} else {
		s.writeJSON(w, 200, apiOK(items))
	}
}

// handleGetInbox 响应 GET /api/inbox/{id}，返回指定站内信消息的完整详情。
func (s *Server) handleGetInbox(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	item, appErr := s.store.GetInbox(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(item))
}

// handleReadInbox 响应 PATCH /api/inbox/{id}/read，将指定站内信消息标记为已读。
func (s *Server) handleReadInbox(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
