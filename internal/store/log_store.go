package store

import (
	"database/sql"
	"fmt"

	"taskflow/internal/model"
)

// LogActivity 记录一条活动日志，用于操作审计和变更追踪。
// 日志记录采用"尽力而为"策略：INSERT 失败时静默忽略，不阻塞主操作。
func (s *Store) LogActivity(operation, objectType, objectID, summary, operator string) {
	s.db.Exec(
		"INSERT INTO activity_logs(timestamp, operation, object_type, object_id, change_summary, operator) VALUES(?,?,?,?,?,?)",
		model.NowStr(), operation, objectType, objectID, summary, operator,
	)
}

// ListActivityLogs 根据过滤条件查询活动日志，按时间戳降序排列。
func (s *Store) ListActivityLogs(filter model.LogFilter) ([]model.ActivityLog, *model.AppError) {
	query := "SELECT id, timestamp, operation, object_type, object_id, change_summary, operator FROM activity_logs WHERE 1=1"
	args := []any{}
	if filter.Operation != "" {
		query += " AND operation=?"
		args = append(args, filter.Operation)
	}
	if filter.ObjectType != "" {
		query += " AND object_type=?"
		args = append(args, filter.ObjectType)
	}
	if filter.ObjectID != "" {
		query += " AND object_id=?"
		args = append(args, filter.ObjectID)
	}
	if filter.From != "" {
		query += " AND timestamp>=?"
		args = append(args, filter.From)
	}
	if filter.To != "" {
		query += " AND timestamp<=?"
		args = append(args, filter.To+" 23:59:59")
	}
	query += " ORDER BY timestamp DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	var logs []model.ActivityLog
	for rows.Next() {
		var l model.ActivityLog
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.Operation, &l.ObjectType, &l.ObjectID, &l.ChangeSummary, &l.Operator); err != nil {
			continue
		}
		logs = append(logs, l)
	}
	return logs, nil
}

// GetActivityLog 根据 ID 查询单条活动日志。
func (s *Store) GetActivityLog(id int64) (*model.ActivityLog, *model.AppError) {
	l := &model.ActivityLog{}
	err := s.db.QueryRow("SELECT id, timestamp, operation, object_type, object_id, change_summary, operator FROM activity_logs WHERE id=?", id).Scan(
		&l.ID, &l.Timestamp, &l.Operation, &l.ObjectType, &l.ObjectID, &l.ChangeSummary, &l.Operator,
	)
	if err == sql.ErrNoRows {
		return nil, model.NotFoundf("日志 %d 不存在", id)
	}
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询日志失败: %v", err)}
	}
	return l, nil
}

// GetScheduledExecuteTime 查询指定定时任务今天最后一次执行的时间戳。
func (s *Store) GetScheduledExecuteTime(action string) string {
	today := model.TodayStr()
	var ts string
	s.db.QueryRow("SELECT COALESCE(MAX(timestamp),'') FROM activity_logs WHERE operation='schedule_execute' AND object_id=? AND timestamp>=?", action, today).Scan(&ts)
	return ts
}
