package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"taskflow/internal/model"
)

// statusOrder 定义状态输出的固定顺序，避免 Go map 迭代顺序不确定。
var statusOrder = []string{"pending", "active", "paused", "awaiting_completion", "completed", "jumped", "abandoned"}

// handleExportEvent 响应 GET /api/export/events/{id}，以请求的格式
// 导出单个事件（json、csv 或默认 markdown）。
// 响应包含 Content-Disposition 头用于文件下载。
func (s *Server) handleExportEvent(w http.ResponseWriter, r *http.Request) {
	id, err := s.getID(r)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的ID"))
		return
	}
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
		csv, _ := s.store.ExportEventsCSV([]model.Event{*e})
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Write([]byte(csv))
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprintf(w, "# %s\n\n- 分类: %s\n- 状态: %s\n- 截止: %s\n\n%s", e.Name, e.Category, e.Status, e.Deadline, e.Description)
	}
}

// handleExportEvents 响应 GET /api/export/events，按状态和分类过滤导出多个事件。
// 支持 json、csv 和 markdown 输出格式。
func (s *Server) handleExportEvents(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	q := r.URL.Query()
	filter := model.EventFilter{
		Status:   q.Get("status"),
		Category: q.Get("category"),
	}
	events, _, _ := s.store.ListEvents(filter)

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
		fmt.Fprintln(w, "# 事件列表")
		fmt.Fprintln(w)
		for _, e := range events {
			fmt.Fprintf(w, "- [%s] %s (截止: %s)\n", e.Status, e.Name, e.Deadline)
		}
	}
}

// handleExportStages 响应 GET /api/export/stages/{event_id}，导出指定事件的所有阶段。
// 支持 json、csv 和 markdown 格式。
func (s *Server) handleExportStages(w http.ResponseWriter, r *http.Request) {
	eventIDStr := r.PathValue("event_id")
	eventID, err := strconv.ParseInt(eventIDStr, 10, 64)
	if err != nil {
		s.writeJSON(w, 400, apiError(400, "无效的事件ID"))
		return
	}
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
		fmt.Fprintln(w, "# 阶段列表")
		fmt.Fprintln(w)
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

	filter := model.EventFilter{From: from, To: to}
	events, _, _ := s.store.ListEvents(filter)
	pe, _ := s.store.GetProgressData()

	// 按状态统计，使用固定顺序遍历确保输出确定性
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
				"total":    len(events),
				"statuses": statusCount,
			},
		})
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprintln(w, "═══ TaskFlow 工作报告 ═══")
		fmt.Fprintf(w, "时间范围: %s ~ %s\n", from, to)
		fmt.Fprintf(w, "生成时间: %s\n\n", model.NowStr())

		fmt.Fprintf(w, "总事件数: %d", len(events))
		if len(statusCount) > 0 {
			fmt.Fprintf(w, " (")
			first := true
			for _, st := range statusOrder {
				if cnt, ok := statusCount[st]; ok && cnt > 0 {
					if !first {
						fmt.Fprintf(w, ", ")
					}
					fmt.Fprintf(w, "%s: %d", st, cnt)
					first = false
				}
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
	filter := model.LogFilter{Operation: q.Get("operation"), ObjectType: q.Get("object_type")}
	logs, _, _ := s.store.ListActivityLogs(filter)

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
		fmt.Fprintln(w, "# 活动日志")
		fmt.Fprintln(w)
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
		fmt.Fprintln(w, "# 标签列表")
		fmt.Fprintln(w)
		for _, t := range tags {
			fmt.Fprintf(w, "- %s: %s\n", t.Name, t.Description)
		}
	}
}
