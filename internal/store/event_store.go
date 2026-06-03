package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"taskflow/internal/model"
)

// scanEvent 将数据库行扫描为 Event 结构体。
// 使用 sql.NullString 处理 NULL 值，扫描完成后 NULL 转为空字符串。
// 24 个字段严格对应 SELECT 列顺序。
func scanEvent(row interface{ Scan(dest ...any) error }) (*model.Event, error) {
	e := &model.Event{}
	var desc, psd, origDL, dlLog, calRule, concl, jTargets, jReason, lPaths, note, defRem, delAt sql.NullString
	err := row.Scan(
		&e.ID, &e.Name, &desc, &e.Category, &e.Type, &psd, &e.Deadline, &origDL, &e.DelayCount, &dlLog, &calRule, &e.Status, &concl, &jTargets, &jReason, &lPaths, &note, &e.Important, &e.Urgent, &defRem, &e.IsDeleted, &delAt, &e.CreatedAt, &e.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	e.Description = desc.String
	e.PlanStartDate = psd.String
	e.OriginalDeadline = origDL.String
	e.DelayLog = dlLog.String
	e.CalendarRule = calRule.String
	e.ConclusionNotes = concl.String
	e.JumpTargets = jTargets.String
	e.JumpReason = jReason.String
	e.LinkedPaths = lPaths.String
	e.Note = note.String
	e.DefaultReminder = defRem.String
	e.DeletedAt = delAt.String
	return e, nil
}

const eventColumns = `id, name, description, category, type, plan_start_date, deadline, original_deadline, delay_count, delay_log, calendar_rule, status, conclusion_notes, jump_targets, jump_reason, linked_paths, note, important, urgent, default_reminder, is_deleted, deleted_at, created_at, updated_at`

// isValidColumnName 校验 SQL 列名仅含小写字母和下划线，防止注入。
func isValidColumnName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !((c >= 'a' && c <= 'z') || c == '_') {
			return false
		}
	}
	return true
}

// CreateEvent 创建新事件并可选关联标签。
func (s *Store) CreateEvent(e *model.Event, tagIDs []int, operator string) (*model.Event, *model.AppError) {
	if strings.TrimSpace(e.Name) == "" {
		return nil, model.ValidationErrorf("事件名称不能为空")
	}
	if err := model.ValidateCategory(string(e.Category)); err != nil {
		return nil, err.(*model.AppError)
	}
	if err := model.ValidateEventType(string(e.Type)); err != nil {
		return nil, err.(*model.AppError)
	}

	now := model.NowStr()
	if e.CreatedAt == "" {
		e.CreatedAt = now
	}
	e.UpdatedAt = now

	if e.Deadline == "" {
		base := e.PlanStartDate
		if base == "" {
			base = model.TodayStr()
		}
		t, _ := time.Parse("2006-01-02", base)
		if e.Type == model.TypeRecurring {
			t = t.AddDate(1, 0, 0)
		} else {
			t = t.AddDate(0, 0, 30)
		}
		e.Deadline = t.Format("2006-01-02")
	}

	if e.PlanStartDate == "" || e.PlanStartDate <= model.TodayStr() {
		e.Status = model.StatusActive
	} else {
		e.Status = model.StatusPending
	}

	res, err := s.db.Exec(`
		INSERT INTO events(name, description, category, type, plan_start_date, deadline, calendar_rule, status, note, important, urgent, default_reminder, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.Name, e.Description, e.Category, e.Type, e.PlanStartDate, e.Deadline, e.CalendarRule, e.Status, e.Note, e.Important, e.Urgent, e.DefaultReminder, e.CreatedAt, e.UpdatedAt,
	)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("创建事件失败: %v", err)}
	}

	id, _ := res.LastInsertId()
	e.ID = id

	for _, tid := range tagIDs {
		s.db.Exec("INSERT OR IGNORE INTO event_tags(event_id, tag_id) VALUES(?,?)", id, tid)
	}

	s.LogActivity("create", "event", fmt.Sprintf("%d", id), fmt.Sprintf("创建事件: %s", e.Name), operator)
	return e, nil
}

// GetEvent 根据 ID 查询单个事件。软删除的事件视为不存在。
func (s *Store) GetEvent(id int64) (*model.Event, *model.AppError) {
	row := s.db.QueryRow("SELECT "+eventColumns+" FROM events WHERE id=?", id)
	e, err := scanEvent(row)
	if err == sql.ErrNoRows {
		return nil, model.NotFoundf("事件 %d 不存在", id)
	}
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询事件失败: %v", err)}
	}
	if e.IsDeleted == 1 {
		return nil, model.NotFoundf("事件 %d 不存在", id)
	}
	return e, nil
}

// ListEvents 根据过滤条件查询事件列表，返回所有符合条件的非删除事件。
// 返回 (事件列表, 总数, 错误)。若 filter.Pagination 为空则不分页，返回全部数据。
func (s *Store) ListEvents(filter model.EventFilter) ([]model.Event, int, *model.AppError) {
	where := " WHERE is_deleted=0"
	args := []any{}

	if filter.Status != "" {
		where += " AND status=?"
		args = append(args, filter.Status)
	}
	if filter.Category != "" {
		where += " AND category=?"
		args = append(args, filter.Category)
	}
	if filter.Important {
		where += " AND important=1"
	}
	if filter.Urgent {
		where += " AND urgent=1"
	}
	if filter.From != "" {
		where += " AND created_at>=?"
		args = append(args, filter.From)
	}
	if filter.To != "" {
		where += " AND created_at<=?"
		args = append(args, filter.To+" 23:59:59")
	}
	if filter.DeadlineFrom != "" {
		where += " AND deadline>=?"
		args = append(args, filter.DeadlineFrom)
	}
	if filter.DeadlineTo != "" {
		where += " AND deadline<=?"
		args = append(args, filter.DeadlineTo)
	}
	if filter.PlanFrom != "" {
		where += " AND plan_start_date>=?"
		args = append(args, filter.PlanFrom)
	}
	if filter.PlanTo != "" {
		where += " AND plan_start_date<=?"
		args = append(args, filter.PlanTo)
	}
	if filter.Tag != "" {
		where += " AND id IN (SELECT et.event_id FROM event_tags et JOIN tags t ON et.tag_id=t.id WHERE LOWER(t.name)=LOWER(?) AND t.is_deleted=0)"
		args = append(args, filter.Tag)
	}
	if filter.OverdueDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -filter.OverdueDays).Format("2006-01-02")
		where += " AND deadline<? AND status NOT IN ('completed','jumped','abandoned')"
		args = append(args, cutoff)
	}
	if filter.Keyword != "" {
		sanitized := model.SanitizeFTSQuery(filter.Keyword)
		if sanitized != "" {
			where += " AND id IN (SELECT rowid FROM events_fts WHERE events_fts MATCH ?)"
			args = append(args, sanitized)
		}
	}

	// COUNT 查询
	var total int
	countQuery := "SELECT COUNT(*) FROM events" + where
	s.db.QueryRow(countQuery, args...).Scan(&total)

	// 主查询
	query := "SELECT " + eventColumns + " FROM events" + where
	query += " ORDER BY CASE WHEN deadline < ? THEN 0 WHEN deadline = ? THEN 1 ELSE 2 END, CASE WHEN important=1 AND urgent=1 THEN 0 WHEN important=1 THEN 1 WHEN urgent=1 THEN 2 ELSE 3 END, deadline ASC"
	today := model.TodayStr()
	args = append(args, today, today)

	if !filter.Pagination.IsEmpty() {
		filter.Pagination.Normalize()
		query += " LIMIT ? OFFSET ?"
		args = append(args, filter.Pagination.PageSize, filter.Pagination.Offset())
	}

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询事件列表失败: %v", err)}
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
	return events, total, nil
}

// UpdateEvent 对事件的部分字段进行更新（PATCH 语义）。
func (s *Store) UpdateEvent(id int64, patch map[string]any, operator string) *model.AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	prohibited := []string{"type", "status", "delay_count", "delay_log", "original_deadline", "jump_targets", "jump_reason", "conclusion_notes"}
	for _, f := range prohibited {
		if _, ok := patch[f]; ok {
			return model.ValidationErrorf("字段 %s 不可直接修改，请使用专用命令", f)
		}
	}

	allowed := map[string]bool{
		"name": true, "description": true, "category": true, "plan_start_date": true,
		"deadline": true, "calendar_rule": true, "note": true, "important": true,
		"urgent": true, "default_reminder": true,
	}

	setClauses := []string{}
	args := []any{}
	for k, v := range patch {
		if !isValidColumnName(k) {
			return model.ValidationErrorf("无效的字段名: %s", k)
		}
		if !allowed[k] {
			return model.ValidationErrorf("字段 %s 不可直接修改，请使用专用命令", k)
		}
		if k == "category" {
			if err := model.ValidateCategory(fmt.Sprintf("%v", v)); err != nil {
				return err.(*model.AppError)
			}
		}
		setClauses = append(setClauses, k+"=?")
		args = append(args, v)
	}

	if len(setClauses) == 0 {
		return nil
	}

	setClauses = append(setClauses, "updated_at=?")
	args = append(args, model.NowStr())
	args = append(args, id)

	_, err := s.db.Exec("UPDATE events SET "+strings.Join(setClauses, ",")+" WHERE id=?", args...)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("更新事件失败: %v", err)}
	}

	if psd, ok := patch["plan_start_date"]; ok {
		if psdStr, ok := psd.(string); ok && psdStr <= model.TodayStr() && e.Status == model.StatusPending {
			s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusActive, model.NowStr(), id)
		}
	}

	s.LogActivity("update", "event", fmt.Sprintf("%d", id), fmt.Sprintf("更新事件字段: %v", getKeys(patch)), operator)
	return nil
}

// getKeys 提取 map 的所有键名，用于日志记录显示被修改的字段。
func getKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// DeleteEvent 软删除事件及其所有关联阶段（事务保护）。
func (s *Store) DeleteEvent(id int64, operator string) *model.AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	var count int
	s.db.QueryRow("SELECT COUNT(*) FROM events WHERE is_deleted=0 AND (jump_targets=? OR jump_targets LIKE ? OR jump_targets LIKE ? OR jump_targets LIKE ?)",
		fmt.Sprintf("[%d]", id),
		fmt.Sprintf("[%d,", id),
		fmt.Sprintf(",%d]", id),
		fmt.Sprintf(",%d,", id),
	).Scan(&count)
	if count > 0 {
		return model.Conflictf("事件 %d 被其他事件跳转关联，无法删除", id)
	}

	now := model.NowStr()
	tx, err := s.db.Begin()
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("开始事务失败: %v", err)}
	}
	defer tx.Rollback()

	if _, err := tx.Exec("UPDATE events SET is_deleted=1, deleted_at=?, updated_at=? WHERE id=?", now, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("删除事件失败: %v", err)}
	}
	if _, err := tx.Exec("UPDATE stages SET is_deleted=1, deleted_at=?, updated_at=? WHERE event_id=? AND is_deleted=0", now, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("删除关联阶段失败: %v", err)}
	}

	if err := tx.Commit(); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("提交事务失败: %v", err)}
	}

	s.LogActivity("delete", "event", fmt.Sprintf("%d", id), fmt.Sprintf("删除事件: %s", e.Name), operator)
	return nil
}

// ChangeEventStatus 变更事件状态，实现有限状态机流转。
func (s *Store) ChangeEventStatus(id int64, newStatus model.EventStatus, operator string) *model.AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	if model.IsTerminal(e.Status) {
		return model.Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}
	if newStatus == model.StatusAwaitingCompletion {
		return model.ValidationErrorf("awaiting_completion 由系统自动触发，不可手动设置")
	}
	if !model.CanTransition(e.Status, newStatus) {
		return model.Conflictf("事件无法从 %s 转换为 %s", e.Status, newStatus)
	}

	now := model.NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", newStatus, now, id)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("更新状态失败: %v", err)}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → %s", e.Status, newStatus), operator)
	return nil
}

// CompleteEvent 将事件标记为"已完成"，需要提供结局说明。
func (s *Store) CompleteEvent(id int64, conclusion, operator string) *model.AppError {
	if conclusion == "" {
		return model.ValidationErrorf("完成事件必须填写结局说明")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if model.IsTerminal(e.Status) {
		return model.Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}
	if e.Status != model.StatusAwaitingCompletion {
		return model.Conflictf("事件无法从 %s 转换为 completed，请先等待系统标记为 awaiting_completion", e.Status)
	}

	now := model.NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", model.StatusCompleted, conclusion, now, id)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("完成事件失败: %v", err)}
	}
	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → completed", e.Status), operator)
	return nil
}

// AbandonEvent 将事件标记为"已放弃"，需要提供放弃原因。
func (s *Store) AbandonEvent(id int64, conclusion, operator string) *model.AppError {
	if conclusion == "" {
		return model.ValidationErrorf("放弃事件必须填写结局说明")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if !model.CanTransition(e.Status, model.StatusAbandoned) {
		return model.Conflictf("事件无法从 %s 转换为 abandoned", e.Status)
	}

	now := model.NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", model.StatusAbandoned, conclusion, now, id)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("放弃事件失败: %v", err)}
	}
	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → abandoned", e.Status), operator)
	return nil
}

// ReopenEvent 将 awaiting_completion 状态的事件重新开放为 active。
func (s *Store) ReopenEvent(id int64, newDeadline, operator string) *model.AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if e.Status != model.StatusAwaitingCompletion {
		return model.Conflictf("只有 awaiting_completion 状态的事件可以重新开放")
	}
	if e.Type == model.TypeRecurring && newDeadline == "" {
		return model.ValidationErrorf("循环事件重新开放必须设置新的截止日期")
	}
	if newDeadline != "" && newDeadline <= e.Deadline {
		return model.ValidationErrorf("新截止日期必须晚于当前截止日期 (%s)", e.Deadline)
	}

	now := model.NowStr()
	if newDeadline != "" {
		_, err := s.db.Exec("UPDATE events SET status=?, deadline=?, updated_at=? WHERE id=?", model.StatusActive, newDeadline, now, id)
		if err != nil {
			return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("重新开放事件失败: %v", err)}
		}
	} else {
		_, err := s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusActive, now, id)
		if err != nil {
			return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("重新开放事件失败: %v", err)}
		}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "awaiting_completion → active", operator)
	return nil
}

// ExtendDeadline 延长事件截止日期，需要提供延期原因（事务保护）。
func (s *Store) ExtendDeadline(id int64, newDeadline, reason, operator string) *model.AppError {
	if reason == "" {
		return model.ValidationErrorf("延期说明不能为空")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if newDeadline <= e.Deadline {
		return model.ValidationErrorf("新截止日期必须晚于当前截止日期 (%s)", e.Deadline)
	}

	now := model.NowStr()
	logEntry := model.FormatLogEntry(reason)
	newLog := e.DelayLog
	if newLog != "" {
		newLog += "\n"
	}
	newLog += logEntry

	tx, err := s.db.Begin()
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("开始事务失败: %v", err)}
	}
	defer tx.Rollback()

	if e.DelayCount == 0 {
		_, err := tx.Exec("UPDATE events SET deadline=?, original_deadline=?, delay_count=delay_count+1, delay_log=?, updated_at=? WHERE id=?",
			newDeadline, e.Deadline, newLog, now, id)
		if err != nil {
			return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("延期失败: %v", err)}
		}
	} else {
		_, err := tx.Exec("UPDATE events SET deadline=?, delay_count=delay_count+1, delay_log=?, updated_at=? WHERE id=?",
			newDeadline, newLog, now, id)
		if err != nil {
			return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("延期失败: %v", err)}
		}
	}

	if e.Status == model.StatusAwaitingCompletion {
		tx.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusActive, now, id)
	}

	if err := tx.Commit(); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("提交事务失败: %v", err)}
	}

	s.LogActivity("deadline_extend", "event", fmt.Sprintf("%d", id), fmt.Sprintf("deadline: %s → %s, 原因: %s", e.Deadline, newDeadline, reason), operator)
	return nil
}

// JumpEvent 将事件标记为"已跳转"，记录跳转目标和原因。
func (s *Store) JumpEvent(id int64, targetIDs []int64, reason, conclusion, operator string) *model.AppError {
	if len(targetIDs) == 0 {
		return model.ValidationErrorf("跳转操作必须关联至少一个目标事件")
	}
	if reason == "" {
		return model.ValidationErrorf("跳转原因不能为空")
	}
	if conclusion == "" {
		return model.ValidationErrorf("跳转事件必须填写结局说明")
	}

	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if model.IsTerminal(e.Status) {
		return model.Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}

	if err := s.checkJumpCycle(id, targetIDs, 0); err != nil {
		return err
	}

	targetJSON, _ := json.Marshal(targetIDs)
	now := model.NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, jump_targets=?, jump_reason=?, conclusion_notes=?, updated_at=? WHERE id=?",
		model.StatusJumped, string(targetJSON), reason, conclusion, now, id)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("跳转事件失败: %v", err)}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → jumped", e.Status), operator)
	return nil
}

// checkJumpCycle 通过 DFS 检测跳转图中的循环依赖。
func (s *Store) checkJumpCycle(sourceID int64, targets []int64, depth int) *model.AppError {
	if depth >= 50 {
		return model.ValidationErrorf("跳转链过深（超过 50 层），请检查是否存在循环依赖")
	}
	for _, tid := range targets {
		if tid == sourceID {
			return model.ValidationErrorf("检测到循环跳转：事件 %d 的跳转目标包含自身", sourceID)
		}
		var exists int
		s.db.QueryRow("SELECT COUNT(*) FROM events WHERE id=? AND is_deleted=0", tid).Scan(&exists)
		if exists == 0 {
			return model.NotFoundf("目标事件 %d 不存在", tid)
		}
		var jumpTargets string
		s.db.QueryRow("SELECT COALESCE(jump_targets,'') FROM events WHERE id=? AND is_deleted=0", tid).Scan(&jumpTargets)
		if jumpTargets != "" {
			var subTargets []int64
			json.Unmarshal([]byte(jumpTargets), &subTargets)
			if err := s.checkJumpCycle(sourceID, subTargets, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// LinkEvent 管理事件的关联路径（linked_paths 字段）。
func (s *Store) LinkEvent(id int64, paths []string, action, operator string) *model.AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	existing := model.ParseJSONStringArray(e.LinkedPaths)
	if action == "remove" {
		filtered := []string{}
		for _, p := range existing {
			found := false
			for _, rp := range paths {
				if p == rp {
					found = true
					break
				}
			}
			if !found {
				filtered = append(filtered, p)
			}
		}
		existing = filtered
	} else {
		for _, p := range paths {
			found := false
			for _, ep := range existing {
				if ep == p {
					found = true
					break
				}
			}
			if !found {
				existing = append(existing, p)
			}
		}
	}

	newJSON := model.ToJSONString(existing)
	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE events SET linked_paths=?, updated_at=? WHERE id=?", newJSON, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("更新关联路径失败: %v", err)}
	}
	s.LogActivity("update", "event", fmt.Sprintf("%d", id), "更新关联路径", operator)
	return nil
}
