package store

import (
	"database/sql"
	"fmt"
	"strings"

	"taskflow/internal/cronutil"
	"taskflow/internal/model"
)

const stageColumns = `id, event_id, name, description, plan_date, deadline, status, conclusion_notes, progress_log, reminder, important, urgent, is_deleted, deleted_at, created_at, updated_at`

// scanStage 将数据库行扫描为 Stage 结构体。
// important/urgent 使用 sql.NullInt64 → *int 指针，nil 表示 NULL（继承父事件）。
func scanStage(row interface{ Scan(dest ...any) error }) (*model.Stage, error) {
	st := &model.Stage{}
	var imp, urg sql.NullInt64
	var name, desc, deadline, concl, progLog, reminder, delAt sql.NullString
	err := row.Scan(
		&st.ID, &st.EventID, &name, &desc, &st.PlanDate, &deadline, &st.Status, &concl, &progLog, &reminder, &imp, &urg, &st.IsDeleted, &delAt, &st.CreatedAt, &st.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	st.Name = name.String
	st.Description = desc.String
	st.Deadline = deadline.String
	st.ConclusionNotes = concl.String
	st.ProgressLog = progLog.String
	st.Reminder = reminder.String
	st.DeletedAt = delAt.String
	if imp.Valid {
		v := int(imp.Int64)
		st.Important = &v
	}
	if urg.Valid {
		v := int(urg.Int64)
		st.Urgent = &v
	}
	return st, nil
}

// CreateStage 为指定事件创建新阶段。
// 自动行为：状态根据 plan_date 分配，名称未指定时自动生成"阶段 N"。
func (s *Store) CreateStage(eventID int64, st *model.Stage, operator string) (*model.Stage, *model.AppError) {
	_, appErr := s.GetEvent(eventID)
	if appErr != nil {
		return nil, appErr
	}

	now := model.NowStr()
	if st.CreatedAt == "" {
		st.CreatedAt = now
	}
	st.UpdatedAt = now
	st.EventID = eventID

	if st.Status == "" {
		if st.PlanDate <= model.TodayStr() {
			st.Status = model.StageActive
		} else {
			st.Status = model.StagePending
		}
	}

	if st.Name == "" {
		var count int
		s.db.QueryRow("SELECT COUNT(*) FROM stages WHERE event_id=? AND is_deleted=0", eventID).Scan(&count)
		st.Name = fmt.Sprintf("阶段 %d", count+1)
	}

	res, err := s.db.Exec(`
		INSERT INTO stages(event_id, name, description, plan_date, deadline, status, reminder, important, urgent, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		st.EventID, st.Name, st.Description, st.PlanDate, st.Deadline, st.Status, st.Reminder, st.Important, st.Urgent, st.CreatedAt, st.UpdatedAt,
	)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("创建阶段失败: %v", err)}
	}
	id, _ := res.LastInsertId()
	st.ID = id

	s.LogActivity("create", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("创建阶段: %s (事件 %d)", st.Name, eventID), operator)
	return st, nil
}

// GetStage 根据 ID 查询单个阶段，软删除的阶段视为不存在。
func (s *Store) GetStage(id int64) (*model.Stage, *model.AppError) {
	row := s.db.QueryRow("SELECT "+stageColumns+" FROM stages WHERE id=?", id)
	st, err := scanStage(row)
	if err == sql.ErrNoRows {
		return nil, model.NotFoundf("阶段 %d 不存在", id)
	}
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询阶段失败: %v", err)}
	}
	if st.IsDeleted == 1 {
		return nil, model.NotFoundf("阶段 %d 不存在", id)
	}
	return st, nil
}

// ListStages 查询指定事件的所有非删除阶段，按 ID 升序排列。
func (s *Store) ListStages(eventID int64) ([]model.Stage, *model.AppError) {
	rows, err := s.db.Query("SELECT "+stageColumns+" FROM stages WHERE event_id=? AND is_deleted=0 ORDER BY id ASC", eventID)
	if err != nil {
		return nil, &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("查询阶段列表失败: %v", err)}
	}
	defer rows.Close()

	var stages []model.Stage
	for rows.Next() {
		st, err := scanStage(rows)
		if err != nil {
			continue
		}
		stages = append(stages, *st)
	}
	return stages, nil
}

// UpdateStage 对阶段的部分字段进行更新（PATCH 语义）。
func (s *Store) UpdateStage(id int64, patch map[string]any, operator string) *model.AppError {
	_, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}

	allowed := map[string]bool{
		"name": true, "description": true, "plan_date": true, "deadline": true,
		"reminder": true, "important": true, "urgent": true,
	}

	setClauses := []string{}
	args := []any{}
	for k, v := range patch {
		if !isValidColumnName(k) {
			return model.ValidationErrorf("无效的字段名: %s", k)
		}
		if !allowed[k] {
			return model.ValidationErrorf("字段 %s 不可直接修改", k)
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

	_, err := s.db.Exec("UPDATE stages SET "+strings.Join(setClauses, ",")+" WHERE id=?", args...)
	if err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("更新阶段失败: %v", err)}
	}
	s.LogActivity("update", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("更新阶段字段: %v", getKeys(patch)), operator)
	return nil
}

// DeleteStage 软删除阶段。
func (s *Store) DeleteStage(id int64, operator string) *model.AppError {
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE stages SET is_deleted=1, deleted_at=?, updated_at=? WHERE id=?", now, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("删除阶段失败: %v", err)}
	}
	s.LogActivity("delete", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("删除阶段: %s", st.Name), operator)
	return nil
}

// ActivateStage 将阶段从 pending 手动激活为 active。
func (s *Store) ActivateStage(id int64, operator string) *model.AppError {
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if st.Status != model.StagePending {
		return model.Conflictf("阶段只能从 pending 状态激活，当前状态: %s", st.Status)
	}
	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE stages SET status=?, updated_at=? WHERE id=?", model.StageActive, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("激活阶段失败: %v", err)}
	}
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), "pending → active", operator)
	return nil
}

// CompleteStage 将阶段标记为"已完成"，需要提供结局说明。
func (s *Store) CompleteStage(id int64, conclusion, operator string) *model.AppError {
	if conclusion == "" {
		return model.ValidationErrorf("完成阶段必须填写结局说明")
	}
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if model.IsStageTerminal(st.Status) {
		return model.Conflictf("阶段已进入终态 %s，无法变更", st.Status)
	}

	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE stages SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", model.StageCompleted, conclusion, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("完成阶段失败: %v", err)}
	}
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("%s → completed", st.Status), operator)

	s.checkEventProgress(st.EventID, operator)
	s.tryGenerateNextStage(st.EventID, operator)
	return nil
}

// SkipStage 将阶段标记为"已跳过"，需要提供跳过原因。
func (s *Store) SkipStage(id int64, conclusion, operator string) *model.AppError {
	if conclusion == "" {
		return model.ValidationErrorf("跳过阶段必须填写结局说明")
	}
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if model.IsStageTerminal(st.Status) {
		return model.Conflictf("阶段已进入终态 %s，无法变更", st.Status)
	}

	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE stages SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", model.StageSkipped, conclusion, now, id); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("跳过阶段失败: %v", err)}
	}
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("%s → skipped", st.Status), operator)

	s.checkEventProgress(st.EventID, operator)
	s.tryGenerateNextStage(st.EventID, operator)
	return nil
}

// AppendProgressLog 向阶段的进展日志追加一条带时间戳的记录。
func (s *Store) AppendProgressLog(stageID int64, content, operator string) *model.AppError {
	st, appErr := s.GetStage(stageID)
	if appErr != nil {
		return appErr
	}

	entry := model.FormatLogEntry(content)
	newLog := st.ProgressLog
	if newLog != "" {
		newLog += "\n"
	}
	newLog += entry

	now := model.NowStr()
	if _, err := s.db.Exec("UPDATE stages SET progress_log=?, updated_at=? WHERE id=?", newLog, now, stageID); err != nil {
		return &model.AppError{Code: model.ErrInternal, Message: fmt.Sprintf("追加进展日志失败: %v", err)}
	}
	s.LogActivity("update", "stage", fmt.Sprintf("%d", stageID), "追加进展日志", operator)
	return nil
}

// checkEventProgress 检查一次性事件的所有阶段是否都已完成或跳过，
// 若是则将事件自动提升为 awaiting_completion。
func (s *Store) checkEventProgress(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Status != model.StatusActive {
		return
	}

	if e.Type == model.TypeOnce {
		var total, done, skipped int
		s.db.QueryRow("SELECT COUNT(*), SUM(CASE WHEN status='completed' THEN 1 ELSE 0 END), SUM(CASE WHEN status='skipped' THEN 1 ELSE 0 END) FROM stages WHERE event_id=? AND is_deleted=0", eventID).Scan(&total, &done, &skipped)
		if total > 0 && done+skipped >= total {
			now := model.NowStr()
			s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusAwaitingCompletion, now, eventID)
			s.LogActivity("status_change", "event", fmt.Sprintf("%d", eventID), "active → awaiting_completion", operator)
			s.CreateInbox("suggestion", fmt.Sprintf("事件「%s」所有阶段已完成，建议确认完成", e.Name), &eventID, nil)
		}
	}
}

// tryGenerateNextStage 为循环事件自动生成下一个阶段。
func (s *Store) tryGenerateNextStage(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Type != model.TypeRecurring || e.CalendarRule == "" {
		return
	}
	if e.Status != model.StatusActive {
		return
	}

	var lastPlanDate string
	s.db.QueryRow("SELECT COALESCE(MAX(plan_date),'') FROM stages WHERE event_id=? AND is_deleted=0 AND status IN ('completed','skipped')", eventID).Scan(&lastPlanDate)

	nextDate := cronutil.NextCronDate(e.CalendarRule, lastPlanDate)
	if nextDate == "" || nextDate > e.Deadline {
		return
	}

	var exists int
	s.db.QueryRow("SELECT COUNT(*) FROM stages WHERE event_id=? AND plan_date=? AND is_deleted=0", eventID, nextDate).Scan(&exists)
	if exists > 0 {
		return
	}

	newStage := &model.Stage{
		PlanDate: nextDate,
		Deadline: nextDate,
	}
	s.CreateStage(eventID, newStage, operator)
	s.LogActivity("stage_generate", "stage", "", fmt.Sprintf("自动生成阶段 (事件 %d, 日期 %s)", eventID, nextDate), operator)
}
