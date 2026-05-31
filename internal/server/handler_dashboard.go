package server

import "net/http"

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
