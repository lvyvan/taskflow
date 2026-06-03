package store

import (
	"fmt"
	"strings"
	"time"

	"taskflow/internal/model"
)

// TodayStage 表示"今日视图"中的单个阶段条目。
type TodayStage struct {
	StageID      int64    `json:"stage_id"`
	EventID      int64    `json:"event_id"`
	EventName    string   `json:"event_name"`
	StageName    string   `json:"stage_name"`
	Category     string   `json:"category"`
	Tags         []string `json:"tags"`
	Important    bool     `json:"important"`
	Urgent       bool     `json:"urgent"`
	Deadline     string   `json:"deadline"`
	PriorityMark string   `json:"priority_marker"`
	OverdueDays  int      `json:"overdue_days"`
}

// TodayData 包含"今日视图"仪表盘的完整响应。
type TodayData struct {
	Date    string       `json:"date"`
	Weekday string       `json:"weekday"`
	Stages  []TodayStage `json:"stages"`
	Summary struct {
		Total         int `json:"total"`
		Overdue       int `json:"overdue"`
		TodayDeadline int `json:"today_deadline"`
	} `json:"summary"`
}

// QuadrantData 包含四象限矩阵的仪表盘数据。
type QuadrantData struct {
	Quadrants map[string]QuadrantInfo `json:"quadrants"`
}

// QuadrantInfo 表示单个象限的统计信息。
type QuadrantInfo struct {
	Count   int             `json:"count"`
	Preview []string        `json:"preview"`
	Events  []QuadrantEvent `json:"events"`
}

// QuadrantEvent 表示四象限中的单个事件摘要。
type QuadrantEvent struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Deadline string `json:"deadline"`
	Status   string `json:"status"`
}

// ProgressEvent 表示单个事件的进度摘要。
type ProgressEvent struct {
	EventID         int64  `json:"event_id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	Deadline        string `json:"deadline"`
	TotalStages     int    `json:"total_stages"`
	CompletedStages int    `json:"completed_stages"`
	SkippedStages   int    `json:"skipped_stages"`
	ProgressPercent int    `json:"progress_percent"`
}

// GetTodayData 获取"今日视图"仪表盘数据。
// 修复 NULL deadline：使用 AND (st.plan_date<=? OR (st.deadline IS NOT NULL AND st.deadline<=?))
func (s *Store) GetTodayData() (*TodayData, *model.AppError) {
	today := model.TodayStr()
	t, _ := time.Parse("2006-01-02", today)
	weekday := t.Format("Mon")

	data := &TodayData{Date: today, Weekday: weekday}

	rows, err := s.db.Query(`
		SELECT st.id, st.event_id, e.name, st.name, e.category, e.important, e.urgent, st.deadline,
			COALESCE(st.important, e.important), COALESCE(st.urgent, e.urgent)
		FROM stages st JOIN events e ON st.event_id=e.id
		WHERE st.is_deleted=0 AND e.is_deleted=0 AND e.status='active'
		AND (st.status='pending' OR st.status='active')
		AND (st.plan_date<=? OR (st.deadline IS NOT NULL AND st.deadline<=?))
		ORDER BY st.deadline ASC`, today, today)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	var eventIDs []int64
	for rows.Next() {
		var ts TodayStage
		var eImportant, eUrgent, sImportant, sUrgent int
		var deadlineVal *string
		if err := rows.Scan(&ts.StageID, &ts.EventID, &ts.EventName, &ts.StageName, &ts.Category, &eImportant, &eUrgent, &deadlineVal, &sImportant, &sUrgent); err != nil {
			continue
		}
		if deadlineVal != nil {
			ts.Deadline = *deadlineVal
		}
		ts.Important = sImportant == 1
		ts.Urgent = sUrgent == 1
		ts.PriorityMark = model.PriorityMarker(sImportant, sUrgent)

		if ts.Deadline != "" && ts.Deadline < today {
			ts.OverdueDays = model.DaysBetween(ts.Deadline, today)
		}

		data.Stages = append(data.Stages, ts)
		eventIDs = append(eventIDs, ts.EventID)
	}

	// 批量查询所有关联标签（避免 N+1 查询）
	if len(eventIDs) > 0 {
		tagsByEvent := make(map[int64][]string)
		placeholders := strings.Repeat("?,", len(eventIDs))
		placeholders = placeholders[:len(placeholders)-1]
		tagArgs := make([]any, len(eventIDs))
		for i, id := range eventIDs {
			tagArgs[i] = id
		}
		tagRows, err := s.db.Query(
			"SELECT et.event_id, t.name FROM tags t JOIN event_tags et ON t.id=et.tag_id WHERE et.event_id IN ("+placeholders+") AND t.is_deleted=0",
			tagArgs...,
		)
		if err == nil {
			defer tagRows.Close()
			for tagRows.Next() {
				var eid int64
				var name string
				tagRows.Scan(&eid, &name)
				tagsByEvent[eid] = append(tagsByEvent[eid], name)
			}
		}
		for i := range data.Stages {
			data.Stages[i].Tags = tagsByEvent[data.Stages[i].EventID]
		}
	}

	data.Summary.Total = len(data.Stages)
	for _, ts := range data.Stages {
		if ts.OverdueDays > 0 {
			data.Summary.Overdue++
		}
		if ts.Deadline == today {
			data.Summary.TodayDeadline++
		}
	}

	return data, nil
}

// GetQuadrantData 获取四象限矩阵数据。
func (s *Store) GetQuadrantData() (*QuadrantData, *model.AppError) {
	data := &QuadrantData{Quadrants: map[string]QuadrantInfo{}}
	keys := []string{"important_urgent", "important_not_urgent", "not_important_urgent", "not_important_not_urgent"}
	for _, k := range keys {
		data.Quadrants[k] = QuadrantInfo{Preview: []string{}, Events: []QuadrantEvent{}}
	}

	rows, err := s.db.Query("SELECT id, name, status, deadline, important, urgent FROM events WHERE is_deleted=0 AND status NOT IN ('completed','jumped','abandoned')")
	if err != nil {
		return data, nil
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var name, status, deadline string
		var imp, urg int
		rows.Scan(&id, &name, &status, &deadline, &imp, &urg)
		var key string
		switch {
		case imp == 1 && urg == 1:
			key = "important_urgent"
		case imp == 1 && urg == 0:
			key = "important_not_urgent"
		case imp == 0 && urg == 1:
			key = "not_important_urgent"
		default:
			key = "not_important_not_urgent"
		}
		info := data.Quadrants[key]
		info.Count++
		if len(info.Preview) < 3 {
			info.Preview = append(info.Preview, name)
		}
		info.Events = append(info.Events, QuadrantEvent{ID: id, Name: name, Deadline: deadline, Status: status})
		data.Quadrants[key] = info
	}
	return data, nil
}

// GetProgressData 获取所有非终态事件的进度摘要。
func (s *Store) GetProgressData() ([]ProgressEvent, *model.AppError) {
	rows, err := s.db.Query(`
		SELECT e.id, e.name, e.status, e.deadline,
			COALESCE(st.total, 0), COALESCE(st.completed, 0), COALESCE(st.skipped, 0)
		FROM events e
		LEFT JOIN (
			SELECT event_id,
				COUNT(*) as total,
				SUM(CASE WHEN status='completed' THEN 1 ELSE 0 END) as completed,
				SUM(CASE WHEN status='skipped' THEN 1 ELSE 0 END) as skipped
			FROM stages WHERE is_deleted=0
			GROUP BY event_id
		) st ON e.id = st.event_id
		WHERE e.is_deleted=0 AND e.status NOT IN ('completed','jumped','abandoned')
		ORDER BY e.deadline`)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询进度数据失败: %v", err)}
	}
	defer rows.Close()

	var events []ProgressEvent
	for rows.Next() {
		var pe ProgressEvent
		rows.Scan(&pe.EventID, &pe.Name, &pe.Status, &pe.Deadline, &pe.TotalStages, &pe.CompletedStages, &pe.SkippedStages)
		if pe.TotalStages > 0 {
			pe.ProgressPercent = (pe.CompletedStages + pe.SkippedStages) * 100 / pe.TotalStages
		}
		events = append(events, pe)
	}
	return events, nil
}
