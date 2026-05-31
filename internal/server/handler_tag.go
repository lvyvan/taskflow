package server

import "net/http"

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
