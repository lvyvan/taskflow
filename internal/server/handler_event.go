package server

import (
	"net/http"
	"strconv"

	"taskflow/internal/model"
)

// handleListEvents 响应 GET /api/events，返回过滤后的事件列表。
// 支持状态、分类、标签、重要性、紧急性、日期范围
// （from/to、deadline_from/deadline_to、plan_from/plan_to）、
// 关键词搜索（q）和超期时长过滤的查询参数。
func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := model.EventFilter{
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
		if days, err := model.ParseDuration(d); err == nil {
			filter.OverdueDays = days
		}
	}

	// 分页参数
	if p, _ := strconv.Atoi(q.Get("page")); p > 0 {
		filter.Pagination.Page = p
		filter.Pagination.PageSize, _ = strconv.Atoi(q.Get("page_size"))
	}

	events, total, appErr := s.store.ListEvents(filter)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	if !filter.Pagination.IsEmpty() {
		s.writeJSON(w, 200, apiOK(model.NewPageResult(events, total, filter.Pagination.Page, filter.Pagination.PageSize)))
	} else {
		s.writeJSON(w, 200, apiOK(events))
	}
}

// handleCreateEvent 响应 POST /api/events，创建新事件。
// 请求体必须包含 JSON 格式的事件字段。日期字段
// （plan_start_date、deadline）校验为 YYYY-MM-DD 格式。
// 未指定分类时默认为 "work"。可通过提供标签 ID 数组关联标签。
func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		Description     string `json:"description"`
		Category        string `json:"category"`
		Type            string `json:"type"`
		PlanStartDate   string `json:"plan_start_date"`
		Deadline        string `json:"deadline"`
		CalendarRule    string `json:"calendar_rule"`
		Important       bool   `json:"important"`
		Urgent          bool   `json:"urgent"`
		Tags            []int  `json:"tags"`
		DefaultReminder any    `json:"default_reminder"`
		Note            string `json:"note"`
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
		reminder = model.ToJSONString(req.DefaultReminder)
	}

	e := &model.Event{
		Name:            req.Name,
		Description:     req.Description,
		Category:        model.Category(req.Category),
		Type:            model.EventType(req.Type),
		PlanStartDate:   req.PlanStartDate,
		Deadline:        req.Deadline,
		CalendarRule:    req.CalendarRule,
		Important:       imp,
		Urgent:          urg,
		DefaultReminder: reminder,
		Note:            req.Note,
	}
	if e.Category == "" {
		e.Category = model.CatWork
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
	appErr := s.store.ChangeEventStatus(id, model.EventStatus(req.Status), s.config.User.Name)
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		NewDeadline string `json:"new_deadline"`
		Reason      string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		TargetIDs       []int64 `json:"target_ids"`
		Reason          string  `json:"reason"`
		ConclusionNotes string  `json:"conclusion_notes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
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
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	var req struct {
		Paths  []string `json:"paths"`
		Action string   `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.writeJSON(w, 400, apiError(400, "请求格式错误"))
		return
	}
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

// handleGetEventTags 响应 GET /api/events/{id}/tags，返回指定事件关联的所有标签。
func (s *Server) handleGetEventTags(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
	tags, appErr := s.store.GetEventTags(id)
	if appErr != nil {
		s.writeJSON(w, int(appErr.Code), apiError(int(appErr.Code), appErr.Message))
		return
	}
	s.writeJSON(w, 200, apiOK(tags))
}
