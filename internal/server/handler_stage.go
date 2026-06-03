package server

import (
	"net/http"

	"taskflow/internal/model"
)

// handleListStages 响应 GET /api/events/{id}/stages，返回指定事件的所有阶段，
// 按序号排列。
func (s *Server) handleListStages(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
	eventID, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		PlanDate    string `json:"plan_date"`
		Deadline    string `json:"deadline"`
		Reminder    any    `json:"reminder"`
		Important   *bool  `json:"important"`
		Urgent      *bool  `json:"urgent"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}

	st := &model.Stage{
		Name:        req.Name,
		Description: req.Description,
		PlanDate:    req.PlanDate,
		Deadline:    req.Deadline,
	}
	if req.Reminder != nil {
		st.Reminder = model.ToJSONString(req.Reminder)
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		ConclusionNotes string `json:"conclusion_notes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
	appErr := s.store.AppendProgressLog(id, req.Content, s.config.User.Name)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(nil))
}
