package store

import (
	"database/sql"
	"fmt"

	"taskflow/internal/model"
)

// CreateInbox 在收件箱中创建系统通知消息。
func (s *Store) CreateInbox(msgType, content string, eventID, stageID *int64) {
	s.db.Exec("INSERT INTO inbox(type, content, related_event_id, related_stage_id, created_at) VALUES(?,?,?,?,?)",
		msgType, content, eventID, stageID, model.NowStr())
}

// ListInbox 根据过滤条件查询收件箱消息，按创建时间降序排列。
// 返回 (消息列表, 总数, 错误)。若 pagination 为空则不分页。
func (s *Store) ListInbox(msgType string, unreadOnly bool, pagination model.Pagination) ([]model.Inbox, int, *model.AppError) {
	where := " WHERE is_deleted=0"
	args := []any{}
	if msgType != "" {
		where += " AND type=?"
		args = append(args, msgType)
	}
	if unreadOnly {
		where += " AND is_read=0"
	}

	// COUNT 查询
	var total int
	s.db.QueryRow("SELECT COUNT(*) FROM inbox"+where, args...).Scan(&total)

	// 主查询
	query := "SELECT id, type, content, related_event_id, related_stage_id, is_read, is_deleted, deleted_at, created_at FROM inbox" + where + " ORDER BY created_at DESC"
	if !pagination.IsEmpty() {
		pagination.Normalize()
		query += " LIMIT ? OFFSET ?"
		args = append(args, pagination.PageSize, pagination.Offset())
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	var items []model.Inbox
	for rows.Next() {
		var m model.Inbox
		var evtID, stgID sql.NullInt64
		var delAt sql.NullString
		if err := rows.Scan(&m.ID, &m.Type, &m.Content, &evtID, &stgID, &m.IsRead, &m.IsDeleted, &delAt, &m.CreatedAt); err != nil {
			continue
		}
		m.DeletedAt = delAt.String
		if evtID.Valid {
			m.RelatedEventID = &evtID.Int64
		}
		if stgID.Valid {
			m.RelatedStageID = &stgID.Int64
		}
		items = append(items, m)
	}
	return items, total, nil
}

// GetInbox 根据 ID 查询单条收件箱消息，软删除的消息视为不存在。
func (s *Store) GetInbox(id int64) (*model.Inbox, *model.AppError) {
	m := &model.Inbox{}
	var evtID, stgID sql.NullInt64
	var delAt sql.NullString
	err := s.db.QueryRow("SELECT id, type, content, related_event_id, related_stage_id, is_read, is_deleted, deleted_at, created_at FROM inbox WHERE id=?", id).Scan(
		&m.ID, &m.Type, &m.Content, &evtID, &stgID, &m.IsRead, &m.IsDeleted, &delAt, &m.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, model.NotFoundf("消息 %d 不存在", id)
	}
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询消息失败: %v", err)}
	}
	m.DeletedAt = delAt.String
	if m.IsDeleted == 1 {
		return nil, model.NotFoundf("消息 %d 不存在", id)
	}
	if evtID.Valid {
		m.RelatedEventID = &evtID.Int64
	}
	if stgID.Valid {
		m.RelatedStageID = &stgID.Int64
	}
	return m, nil
}

// ReadInbox 将单条消息标记为已读。
func (s *Store) ReadInbox(id int64) *model.AppError {
	_, appErr := s.GetInbox(id)
	if appErr != nil {
		return appErr
	}
	s.db.Exec("UPDATE inbox SET is_read=1 WHERE id=?", id)
	return nil
}

// ReadAllInbox 批量将所有未读消息标记为已读。
func (s *Store) ReadAllInbox() {
	s.db.Exec("UPDATE inbox SET is_read=1 WHERE is_read=0 AND is_deleted=0")
}

// ClearInbox 软删除单条消息。
func (s *Store) ClearInbox(id int64) *model.AppError {
	_, appErr := s.GetInbox(id)
	if appErr != nil {
		return appErr
	}
	now := model.NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE id=?", now, id)
	return nil
}

// ClearAllInbox 批量软删除所有消息（清空收件箱）。
func (s *Store) ClearAllInbox() {
	now := model.NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE is_deleted=0", now)
}

// HasToday 检查今天是否已创建过匹配指定内容前缀的站内信（用于去重）。
//
// 参数：
//   - contentPrefix: 消息内容前缀（如 "超期提醒: 事件「X」"）
//   - eventID: 关联事件 ID（nil 表示不限制）
//   - stageID: 关联阶段 ID（nil 表示不限制）
//
// 返回 true 表示今天已有匹配消息，调用方应跳过创建。
func (s *Store) HasToday(contentPrefix string, eventID, stageID *int64) bool {
	today := model.TodayStr()
	var count int
	query := "SELECT COUNT(*) FROM inbox WHERE is_deleted=0 AND content LIKE ? AND created_at>=?"
	args := []any{contentPrefix + "%", today}
	if eventID != nil {
		query += " AND related_event_id=?"
		args = append(args, *eventID)
	}
	if stageID != nil {
		query += " AND related_stage_id=?"
		args = append(args, *stageID)
	}
	s.db.QueryRow(query, args...).Scan(&count)
	return count > 0
}
