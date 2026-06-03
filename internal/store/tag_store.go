package store

import (
	"database/sql"
	"fmt"
	"strings"

	"taskflow/internal/model"
)

// CreateTag 创建新标签。
// 验证规则：名称非空、不含逗号、在未删除标签中唯一（大小写不敏感）。
func (s *Store) CreateTag(name, desc, color string) (*model.Tag, *model.AppError) {
	if name == "" {
		return nil, model.ValidationErrorf("标签名不能为空")
	}
	if strings.Contains(name, ",") {
		return nil, model.ValidationErrorf("标签名不允许包含逗号")
	}
	var count int
	s.db.QueryRow("SELECT COUNT(*) FROM tags WHERE LOWER(name)=LOWER(?) AND is_deleted=0", name).Scan(&count)
	if count > 0 {
		return nil, model.Conflictf("标签 %s 已存在", name)
	}

	now := model.NowStr()
	res, err := s.db.Exec("INSERT INTO tags(name, description, color, created_at) VALUES(?,?,?,?)", name, desc, color, now)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("创建标签失败: %v", err)}
	}
	id, _ := res.LastInsertId()
	return &model.Tag{ID: id, Name: name, Description: desc, Color: color, CreatedAt: now}, nil
}

// GetTag 根据 ID 查询单个标签，软删除的标签视为不存在。
// 修复：对非 ErrNoRows 的数据库错误正确返回内部错误。
func (s *Store) GetTag(id int64) (*model.Tag, *model.AppError) {
	t := &Tag{}
	err := s.db.QueryRow("SELECT id, name, description, color, is_deleted, deleted_at, created_at FROM tags WHERE id=?", id).Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.IsDeleted, &t.DeletedAt, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, model.NotFoundf("标签 %d 不存在", id)
	}
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询标签失败: %v", err)}
	}
	if t.IsDeleted == 1 {
		return nil, model.NotFoundf("标签 %d 不存在", id)
	}
	return &model.Tag{ID: t.ID, Name: t.Name, Description: t.Description, Color: t.Color, IsDeleted: t.IsDeleted, DeletedAt: t.DeletedAt, CreatedAt: t.CreatedAt}, nil
}

// Tag 是内部扫描辅助结构体。
type Tag struct {
	ID          int64
	Name        string
	Description string
	Color       string
	IsDeleted   int
	DeletedAt   string
	CreatedAt   string
}

// ListTags 返回所有未删除的标签，按 ID 升序排列。
func (s *Store) ListTags() ([]model.Tag, *model.AppError) {
	rows, err := s.db.Query("SELECT id, name, description, color, created_at FROM tags WHERE is_deleted=0 ORDER BY id")
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()
	var tags []model.Tag
	for rows.Next() {
		var t model.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.CreatedAt); err != nil {
			continue
		}
		tags = append(tags, t)
	}
	return tags, nil
}

// UpdateTag 选择性更新标签的名称、描述和/或颜色。
// 修复：合并为单条原子 UPDATE 语句，避免多次独立 UPDATE 导致的部分更新问题。
func (s *Store) UpdateTag(id int64, name, desc, color *string, operator string) *model.AppError {
	_, appErr := s.GetTag(id)
	if appErr != nil {
		return appErr
	}

	if name != nil {
		if strings.Contains(*name, ",") {
			return model.ValidationErrorf("标签名不允许包含逗号")
		}
		var count int
		s.db.QueryRow("SELECT COUNT(*) FROM tags WHERE LOWER(name)=LOWER(?) AND is_deleted=0 AND id!=?", *name, id).Scan(&count)
		if count > 0 {
			return model.Conflictf("标签 %s 已存在", *name)
		}
	}

	setClauses := []string{}
	args := []any{}
	changed := []string{}

	if name != nil {
		setClauses = append(setClauses, "name=?")
		args = append(args, *name)
		changed = append(changed, "name")
	}
	if desc != nil {
		setClauses = append(setClauses, "description=?")
		args = append(args, *desc)
		changed = append(changed, "description")
	}
	if color != nil {
		setClauses = append(setClauses, "color=?")
		args = append(args, *color)
		changed = append(changed, "color")
	}

	if len(setClauses) > 0 {
		args = append(args, id)
		_, err := s.db.Exec("UPDATE tags SET "+strings.Join(setClauses, ",")+" WHERE id=?", args...)
		if err != nil {
			return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("更新标签失败: %v", err)}
		}
		s.LogActivity("update", "tag", fmt.Sprintf("%d", id), fmt.Sprintf("更新标签字段: %v", changed), operator)
	}
	return nil
}

// DeleteTag 软删除标签。
func (s *Store) DeleteTag(id int64, operator string) *model.AppError {
	t, appErr := s.GetTag(id)
	if appErr != nil {
		return appErr
	}
	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE tags SET is_deleted=1, deleted_at=? WHERE id=?", now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("删除标签失败: %v", err)}
	}
	s.LogActivity("delete", "tag", fmt.Sprintf("%d", id), fmt.Sprintf("删除标签: %s", t.Name), operator)
	return nil
}

// GetTagEvents 查询与指定标签关联的所有未删除事件。
func (s *Store) GetTagEvents(tagID int64) ([]model.Event, *model.AppError) {
	rows, err := s.db.Query(`
		SELECT e.id, e.name, e.description, e.category, e.type, e.plan_start_date, e.deadline, e.original_deadline, e.delay_count, e.delay_log, e.calendar_rule, e.status, e.conclusion_notes, e.jump_targets, e.jump_reason, e.linked_paths, e.note, e.important, e.urgent, e.default_reminder, e.is_deleted, e.deleted_at, e.created_at, e.updated_at
		FROM events e JOIN event_tags et ON e.id=et.event_id JOIN tags t ON et.tag_id=t.id
		WHERE et.tag_id=? AND e.is_deleted=0 AND t.is_deleted=0`, tagID)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()
	var events []model.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			continue
		}
		events = append(events, *e)
	}
	return events, nil
}

// GetEventTags 查询指定事件关联的所有未删除标签。
func (s *Store) GetEventTags(eventID int64) ([]model.Tag, *model.AppError) {
	rows, err := s.db.Query(`
		SELECT t.id, t.name, t.description, t.color, t.created_at
		FROM tags t JOIN event_tags et ON t.id=et.tag_id
		WHERE et.event_id=? AND t.is_deleted=0`, eventID)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: err.Error()}
	}
	defer rows.Close()
	var tags []model.Tag
	for rows.Next() {
		var t model.Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.CreatedAt); err != nil {
			continue
		}
		tags = append(tags, t)
	}
	return tags, nil
}
