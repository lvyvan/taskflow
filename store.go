package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store handles all database operations.
type Store struct {
	db      *sql.DB
	dataDir string
}

// DataDirPath returns the data directory path used by this store.
func (s *Store) DataDirPath() string { return s.dataDir }

// NewStore creates a new Store and initializes the database.
func NewStore() (*Store, error) {
	dir := DataDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	db, err := sql.Open("sqlite", DBPath()+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}

	s := &Store{db: db, dataDir: dir}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("数据库迁移失败: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// --- Schema & Migration ---

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL, applied_at TEXT NOT NULL);

	CREATE TABLE IF NOT EXISTS events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		description TEXT,
		category TEXT NOT NULL,
		type TEXT NOT NULL,
		plan_start_date TEXT,
		deadline TEXT NOT NULL,
		original_deadline TEXT,
		delay_count INTEGER DEFAULT 0,
		delay_log TEXT,
		calendar_rule TEXT,
		status TEXT NOT NULL,
		conclusion_notes TEXT,
		jump_targets TEXT,
		jump_reason TEXT,
		linked_paths TEXT,
		note TEXT,
		important INTEGER DEFAULT 0,
		urgent INTEGER DEFAULT 0,
		default_reminder TEXT,
		is_deleted INTEGER DEFAULT 0,
		deleted_at TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS stages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		event_id INTEGER NOT NULL,
		name TEXT,
		description TEXT,
		plan_date TEXT NOT NULL,
		deadline TEXT,
		status TEXT NOT NULL,
		conclusion_notes TEXT,
		progress_log TEXT,
		reminder TEXT,
		important INTEGER,
		urgent INTEGER,
		is_deleted INTEGER DEFAULT 0,
		deleted_at TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		FOREIGN KEY (event_id) REFERENCES events(id)
	);

	CREATE TABLE IF NOT EXISTS tags (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		description TEXT,
		color TEXT,
		is_deleted INTEGER DEFAULT 0,
		deleted_at TEXT,
		created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS event_tags (
		event_id INTEGER NOT NULL,
		tag_id INTEGER NOT NULL,
		PRIMARY KEY (event_id, tag_id),
		FOREIGN KEY (event_id) REFERENCES events(id),
		FOREIGN KEY (tag_id) REFERENCES tags(id)
	);

	CREATE TABLE IF NOT EXISTS inbox (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		type TEXT NOT NULL,
		content TEXT NOT NULL,
		related_event_id INTEGER,
		related_stage_id INTEGER,
		is_read INTEGER DEFAULT 0,
		is_deleted INTEGER DEFAULT 0,
		deleted_at TEXT,
		created_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS activity_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		operation TEXT NOT NULL,
		object_type TEXT NOT NULL,
		object_id TEXT,
		change_summary TEXT,
		operator TEXT NOT NULL
	);
	`
	_, err := s.db.Exec(schema)
	if err != nil {
		return err
	}

	// Create indexes
	indexes := []string{
		`CREATE INDEX IF NOT EXISTS idx_events_status ON events(status)`,
		`CREATE INDEX IF NOT EXISTS idx_events_deadline ON events(deadline)`,
		`CREATE INDEX IF NOT EXISTS idx_events_category ON events(category)`,
		`CREATE INDEX IF NOT EXISTS idx_events_is_deleted ON events(is_deleted)`,
		`CREATE INDEX IF NOT EXISTS idx_events_plan_start ON events(plan_start_date)`,
		`CREATE INDEX IF NOT EXISTS idx_stages_event_id ON stages(event_id)`,
		`CREATE INDEX IF NOT EXISTS idx_stages_status ON stages(status)`,
		`CREATE INDEX IF NOT EXISTS idx_stages_plan_date ON stages(plan_date)`,
		`CREATE INDEX IF NOT EXISTS idx_stages_deadline ON stages(deadline)`,
		`CREATE INDEX IF NOT EXISTS idx_stages_is_deleted ON stages(is_deleted)`,
		`CREATE INDEX IF NOT EXISTS idx_tags_name ON tags(name)`,
		`CREATE INDEX IF NOT EXISTS idx_inbox_type ON inbox(type)`,
		`CREATE INDEX IF NOT EXISTS idx_inbox_is_read ON inbox(is_read)`,
		`CREATE INDEX IF NOT EXISTS idx_inbox_is_deleted ON inbox(is_deleted)`,
		`CREATE INDEX IF NOT EXISTS idx_inbox_created_at ON inbox(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_timestamp ON activity_logs(timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_operation ON activity_logs(operation)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_object_type ON activity_logs(object_type)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_object_id ON activity_logs(object_id)`,
	}
	for _, idx := range indexes {
		if _, err := s.db.Exec(idx); err != nil {
			return err
		}
	}

	// Create FTS5 virtual table for events
	_, err = s.db.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS events_fts USING fts5(name, description, content='events', content_rowid='id')`)
	if err != nil {
		return err
	}

	// FTS5 triggers
	ftsTriggers := []string{
		`CREATE TRIGGER IF NOT EXISTS events_ai AFTER INSERT ON events BEGIN
			INSERT INTO events_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
		END`,
		`CREATE TRIGGER IF NOT EXISTS events_ad AFTER DELETE ON events BEGIN
			INSERT INTO events_fts(events_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
		END`,
		`CREATE TRIGGER IF NOT EXISTS events_au AFTER UPDATE ON events BEGIN
			INSERT INTO events_fts(events_fts, rowid, name, description) VALUES('delete', old.id, old.name, old.description);
			INSERT INTO events_fts(rowid, name, description) VALUES (new.id, new.name, new.description);
		END`,
	}
	for _, trg := range ftsTriggers {
		s.db.Exec(trg) // ignore errors for existing triggers
	}

	// Set schema version
	var ver int
	s.db.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_version").Scan(&ver)
	if ver == 0 {
		s.db.Exec("INSERT INTO schema_version(version, applied_at) VALUES(1, ?)", NowStr())
	}

	return nil
}

// --- Activity Log ---

func (s *Store) LogActivity(operation, objectType, objectID, summary, operator string) {
	s.db.Exec(
		"INSERT INTO activity_logs(timestamp, operation, object_type, object_id, change_summary, operator) VALUES(?,?,?,?,?,?)",
		NowStr(), operation, objectType, objectID, summary, operator,
	)
}

// --- Event Operations ---

func (s *Store) CreateEvent(e *Event, tagIDs []int, operator string) (*Event, *AppError) {
	if strings.TrimSpace(e.Name) == "" {
		return nil, ValidationErrorf("事件名称不能为空")
	}
	if err := ValidateCategory(string(e.Category)); err != nil {
		return nil, err.(*AppError)
	}
	if err := ValidateEventType(string(e.Type)); err != nil {
		return nil, err.(*AppError)
	}

	now := NowStr()
	if e.CreatedAt == "" {
		e.CreatedAt = now
	}
	e.UpdatedAt = now

	// Default deadline
	if e.Deadline == "" {
		base := e.PlanStartDate
		if base == "" {
			base = TodayStr()
		}
		t, _ := time.Parse("2006-01-02", base)
		if e.Type == TypeRecurring {
			t = t.AddDate(1, 0, 0)
		} else {
			t = t.AddDate(0, 0, 30)
		}
		e.Deadline = t.Format("2006-01-02")
	}

	// Auto-assign status based on plan_start_date (ignore any client-provided status)
	if e.PlanStartDate == "" || e.PlanStartDate <= TodayStr() {
		e.Status = StatusActive
	} else {
		e.Status = StatusPending
	}

	res, err := s.db.Exec(`
		INSERT INTO events(name, description, category, type, plan_start_date, deadline, calendar_rule, status, note, important, urgent, default_reminder, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.Name, e.Description, e.Category, e.Type, e.PlanStartDate, e.Deadline, e.CalendarRule, e.Status, e.Note, e.Important, e.Urgent, e.DefaultReminder, e.CreatedAt, e.UpdatedAt,
	)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("创建事件失败: %v", err)}
	}

	id, _ := res.LastInsertId()
	e.ID = id

	// Associate tags
	for _, tid := range tagIDs {
		s.db.Exec("INSERT OR IGNORE INTO event_tags(event_id, tag_id) VALUES(?,?)", id, tid)
	}

	s.LogActivity("create", "event", fmt.Sprintf("%d", id), fmt.Sprintf("创建事件: %s", e.Name), operator)
	return e, nil
}

func scanEvent(row interface{ Scan(dest ...any) error }) (*Event, error) {
	e := &Event{}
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

func (s *Store) GetEvent(id int64) (*Event, *AppError) {
	row := s.db.QueryRow(`
		SELECT id, name, description, category, type, plan_start_date, deadline, original_deadline, delay_count, delay_log, calendar_rule, status, conclusion_notes, jump_targets, jump_reason, linked_paths, note, important, urgent, default_reminder, is_deleted, deleted_at, created_at, updated_at
		FROM events WHERE id=?`, id)
	e, err := scanEvent(row)
	if err == sql.ErrNoRows {
		return nil, NotFoundf("事件 %d 不存在", id)
	}
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("查询事件失败: %v", err)}
	}
	if e.IsDeleted == 1 {
		return nil, NotFoundf("事件 %d 不存在", id)
	}
	return e, nil
}

func (s *Store) ListEvents(filter EventFilter) ([]Event, *AppError) {
	query := "SELECT id, name, description, category, type, plan_start_date, deadline, original_deadline, delay_count, delay_log, calendar_rule, status, conclusion_notes, jump_targets, jump_reason, linked_paths, note, important, urgent, default_reminder, is_deleted, deleted_at, created_at, updated_at FROM events WHERE is_deleted=0"
	args := []any{}

	if filter.Status != "" {
		query += " AND status=?"
		args = append(args, filter.Status)
	}
	if filter.Category != "" {
		query += " AND category=?"
		args = append(args, filter.Category)
	}
	if filter.Important {
		query += " AND important=1"
	}
	if filter.Urgent {
		query += " AND urgent=1"
	}
	if filter.From != "" {
		query += " AND created_at>=?"
		args = append(args, filter.From)
	}
	if filter.To != "" {
		query += " AND created_at<=?"
		args = append(args, filter.To+" 23:59:59")
	}
	if filter.DeadlineFrom != "" {
		query += " AND deadline>=?"
		args = append(args, filter.DeadlineFrom)
	}
	if filter.DeadlineTo != "" {
		query += " AND deadline<=?"
		args = append(args, filter.DeadlineTo)
	}
	if filter.PlanFrom != "" {
		query += " AND plan_start_date>=?"
		args = append(args, filter.PlanFrom)
	}
	if filter.PlanTo != "" {
		query += " AND plan_start_date<=?"
		args = append(args, filter.PlanTo)
	}

	// Tag filter
	if filter.Tag != "" {
		query += " AND id IN (SELECT et.event_id FROM event_tags et JOIN tags t ON et.tag_id=t.id WHERE LOWER(t.name)=LOWER(?) AND t.is_deleted=0)"
		args = append(args, filter.Tag)
	}

	// Overdue filter
	if filter.OverdueDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -filter.OverdueDays).Format("2006-01-02")
		query += " AND deadline<? AND status NOT IN ('completed','jumped','abandoned')"
		args = append(args, cutoff)
	}

	// FTS keyword search (sanitize special chars to prevent MATCH syntax errors)
	if filter.Keyword != "" {
		sanitized := SanitizeFTSQuery(filter.Keyword)
		if sanitized != "" {
			query += " AND id IN (SELECT rowid FROM events_fts WHERE events_fts MATCH ?)"
			args = append(args, sanitized)
		}
	}

	query += " ORDER BY CASE WHEN deadline < ? THEN 0 WHEN deadline = ? THEN 1 ELSE 2 END, CASE WHEN important=1 AND urgent=1 THEN 0 WHEN important=1 THEN 1 WHEN urgent=1 THEN 2 ELSE 3 END, deadline ASC"

	today := TodayStr()
	args = append(args, today, today)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("查询事件列表失败: %v", err)}
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			continue
		}
		events = append(events, *e)
	}
	return events, nil
}

func (s *Store) UpdateEvent(id int64, patch map[string]any, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	// Check prohibited fields
	prohibited := []string{"type", "status", "delay_count", "delay_log", "original_deadline", "jump_targets", "jump_reason", "conclusion_notes"}
	for _, f := range prohibited {
		if _, ok := patch[f]; ok {
			return ValidationErrorf("字段 %s 不可直接修改，请使用专用命令", f)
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
		if !allowed[k] {
			return ValidationErrorf("字段 %s 不可直接修改，请使用专用命令", k)
		}
		if k == "category" {
			if err := ValidateCategory(fmt.Sprintf("%v", v)); err != nil {
				return err.(*AppError)
			}
		}
		setClauses = append(setClauses, k+"=?")
		args = append(args, v)
	}

	if len(setClauses) == 0 {
		return nil
	}

	setClauses = append(setClauses, "updated_at=?")
	args = append(args, NowStr())
	args = append(args, id)

	_, err := s.db.Exec("UPDATE events SET "+strings.Join(setClauses, ",")+" WHERE id=?", args...)
	if err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("更新事件失败: %v", err)}
	}

	// Auto-activate if plan_start_date reached
	if psd, ok := patch["plan_start_date"]; ok {
		if psdStr, ok := psd.(string); ok && psdStr <= TodayStr() && e.Status == StatusPending {
			s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, NowStr(), id)
		}
	}

	s.LogActivity("update", "event", fmt.Sprintf("%d", id), fmt.Sprintf("更新事件字段: %v", getKeys(patch)), operator)
	return nil
}

func getKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func (s *Store) DeleteEvent(id int64, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	// Check if event is jump target of another event
	var count int
	// Use precise JSON array search instead of LIKE to avoid false positives (e.g., ID 1 matching 10, 21)
	s.db.QueryRow("SELECT COUNT(*) FROM events WHERE is_deleted=0 AND (jump_targets=? OR jump_targets LIKE ? OR jump_targets LIKE ? OR jump_targets LIKE ?)",
		fmt.Sprintf("[%d]", id),
		fmt.Sprintf("[%d,", id),
		fmt.Sprintf(",%d]", id),
		fmt.Sprintf(",%d,", id),
	).Scan(&count)
	if count > 0 {
		return Conflictf("事件 %d 被其他事件跳转关联，无法删除", id)
	}

	now := NowStr()
	if _, err := s.db.Exec("UPDATE events SET is_deleted=1, deleted_at=?, updated_at=? WHERE id=?", now, now, id); err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("删除事件失败: %v", err)}
	}
	if _, err := s.db.Exec("UPDATE stages SET is_deleted=1, deleted_at=?, updated_at=? WHERE event_id=? AND is_deleted=0", now, now, id); err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("删除关联阶段失败: %v", err)}
	}

	s.LogActivity("delete", "event", fmt.Sprintf("%d", id), fmt.Sprintf("删除事件: %s", e.Name), operator)
	return nil
}

func (s *Store) ChangeEventStatus(id int64, newStatus EventStatus, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	if IsTerminal(e.Status) {
		return Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}
	if newStatus == StatusAwaitingCompletion {
		return ValidationErrorf("awaiting_completion 由系统自动触发，不可手动设置")
	}
	if !CanTransition(e.Status, newStatus) {
		return Conflictf("事件无法从 %s 转换为 %s", e.Status, newStatus)
	}

	now := NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", newStatus, now, id)
	if err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("更新状态失败: %v", err)}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → %s", e.Status, newStatus), operator)
	return nil
}

func (s *Store) CompleteEvent(id int64, conclusion string, operator string) *AppError {
	if conclusion == "" {
		return ValidationErrorf("完成事件必须填写结局说明")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if IsTerminal(e.Status) {
		return Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}
	if e.Status != StatusAwaitingCompletion {
		return Conflictf("事件无法从 %s 转换为 completed，请先等待系统标记为 awaiting_completion", e.Status)
	}

	now := NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", StatusCompleted, conclusion, now, id)
	if err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("完成事件失败: %v", err)}
	}
	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → completed", e.Status), operator)
	return nil
}

func (s *Store) AbandonEvent(id int64, conclusion string, operator string) *AppError {
	if conclusion == "" {
		return ValidationErrorf("放弃事件必须填写结局说明")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if IsTerminal(e.Status) {
		return Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}
	if e.Status == StatusPending || e.Status == StatusActive || e.Status == StatusPaused || e.Status == StatusAwaitingCompletion {
		now := NowStr()
		_, err := s.db.Exec("UPDATE events SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", StatusAbandoned, conclusion, now, id)
		if err != nil {
			return &AppError{Code: ErrInternal, Message: fmt.Sprintf("放弃事件失败: %v", err)}
		}
		s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → abandoned", e.Status), operator)
		return nil
	}
	return Conflictf("事件无法从 %s 转换为 abandoned", e.Status)
}

func (s *Store) ReopenEvent(id int64, newDeadline string, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if e.Status != StatusAwaitingCompletion {
		return Conflictf("只有 awaiting_completion 状态的事件可以重新开放")
	}
	if e.Type == TypeRecurring && newDeadline == "" {
		return ValidationErrorf("循环事件重新开放必须设置新的截止日期")
	}
	if newDeadline != "" && newDeadline <= e.Deadline {
		return ValidationErrorf("新截止日期必须晚于当前截止日期 (%s)", e.Deadline)
	}

	now := NowStr()
	if newDeadline != "" {
		_, err := s.db.Exec("UPDATE events SET status=?, deadline=?, updated_at=? WHERE id=?", StatusActive, newDeadline, now, id)
		if err != nil {
			return &AppError{Code: ErrInternal, Message: fmt.Sprintf("重新开放事件失败: %v", err)}
		}
	} else {
		_, err := s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, now, id)
		if err != nil {
			return &AppError{Code: ErrInternal, Message: fmt.Sprintf("重新开放事件失败: %v", err)}
		}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("awaiting_completion → active"), operator)
	return nil
}

func (s *Store) ExtendDeadline(id int64, newDeadline, reason string, operator string) *AppError {
	if reason == "" {
		return ValidationErrorf("延期说明不能为空")
	}
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if newDeadline <= e.Deadline {
		return ValidationErrorf("新截止日期必须晚于当前截止日期 (%s)", e.Deadline)
	}

	now := NowStr()
	logEntry := FormatLogEntry(reason)
	newLog := e.DelayLog
	if newLog != "" {
		newLog += "\n"
	}
	newLog += logEntry

	if e.DelayCount == 0 {
		_, err := s.db.Exec("UPDATE events SET deadline=?, original_deadline=?, delay_count=delay_count+1, delay_log=?, updated_at=? WHERE id=?",
			newDeadline, e.Deadline, newLog, now, id)
		if err != nil {
			return &AppError{Code: ErrInternal, Message: fmt.Sprintf("延期失败: %v", err)}
		}
	} else {
		_, err := s.db.Exec("UPDATE events SET deadline=?, delay_count=delay_count+1, delay_log=?, updated_at=? WHERE id=?",
			newDeadline, newLog, now, id)
		if err != nil {
			return &AppError{Code: ErrInternal, Message: fmt.Sprintf("延期失败: %v", err)}
		}
	}

	// Check if we should reactivate from awaiting_completion
	if e.Status == StatusAwaitingCompletion {
		s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, now, id)
	}

	s.LogActivity("deadline_extend", "event", fmt.Sprintf("%d", id), fmt.Sprintf("deadline: %s → %s, 原因: %s", e.Deadline, newDeadline, reason), operator)
	return nil
}

func (s *Store) JumpEvent(id int64, targetIDs []int64, reason, conclusion string, operator string) *AppError {
	if len(targetIDs) == 0 {
		return ValidationErrorf("跳转操作必须关联至少一个目标事件")
	}
	if reason == "" {
		return ValidationErrorf("跳转原因不能为空")
	}
	if conclusion == "" {
		return ValidationErrorf("跳转事件必须填写结局说明")
	}

	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}
	if IsTerminal(e.Status) {
		return Conflictf("事件已进入终态 %s，无法变更", e.Status)
	}

	// Check for circular jumps
	if err := s.checkJumpCycle(id, targetIDs, 0); err != nil {
		return err
	}

	targetJSON, _ := json.Marshal(targetIDs)
	now := NowStr()
	_, err := s.db.Exec("UPDATE events SET status=?, jump_targets=?, jump_reason=?, conclusion_notes=?, updated_at=? WHERE id=?",
		StatusJumped, string(targetJSON), reason, conclusion, now, id)
	if err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("跳转事件失败: %v", err)}
	}

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), fmt.Sprintf("%s → jumped", e.Status), operator)
	return nil
}

func (s *Store) checkJumpCycle(sourceID int64, targets []int64, depth int) *AppError {
	if depth >= 50 {
		return ValidationErrorf("跳转链过深（超过 50 层），请检查是否存在循环依赖")
	}
	for _, tid := range targets {
		if tid == sourceID {
			return ValidationErrorf("跳转链过深（超过 50 层），请检查是否存在循环依赖")
		}
		// Check if target event exists
		var exists int
		s.db.QueryRow("SELECT COUNT(*) FROM events WHERE id=? AND is_deleted=0", tid).Scan(&exists)
		if exists == 0 {
			return NotFoundf("目标事件 %d 不存在", tid)
		}
		// Check if target's jump targets form a cycle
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

func (s *Store) LinkEvent(id int64, paths []string, action string, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	existing := ParseJSONStringArray(e.LinkedPaths)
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

	newJSON := ToJSONString(existing)
	now := NowStr()
	s.db.Exec("UPDATE events SET linked_paths=?, updated_at=? WHERE id=?", newJSON, now, id)
	s.LogActivity("update", "event", fmt.Sprintf("%d", id), fmt.Sprintf("更新关联路径"), operator)
	return nil
}

// --- Stage Operations ---

func (s *Store) CreateStage(eventID int64, st *Stage, operator string) (*Stage, *AppError) {
	_, appErr := s.GetEvent(eventID)
	if appErr != nil {
		return nil, appErr
	}

	now := NowStr()
	if st.CreatedAt == "" {
		st.CreatedAt = now
	}
	st.UpdatedAt = now
	st.EventID = eventID

	// Auto-activate if plan_date reached
	if st.Status == "" {
		if st.PlanDate <= TodayStr() {
			st.Status = StageActive
		} else {
			st.Status = StagePending
		}
	}

	// Default name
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
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("创建阶段失败: %v", err)}
	}
	id, _ := res.LastInsertId()
	st.ID = id

	s.LogActivity("create", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("创建阶段: %s (事件 %d)", st.Name, eventID), operator)
	return st, nil
}

func scanStage(row interface{ Scan(dest ...any) error }) (*Stage, error) {
	st := &Stage{}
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

func (s *Store) GetStage(id int64) (*Stage, *AppError) {
	row := s.db.QueryRow(`
		SELECT id, event_id, name, description, plan_date, deadline, status, conclusion_notes, progress_log, reminder, important, urgent, is_deleted, deleted_at, created_at, updated_at
		FROM stages WHERE id=?`, id)
	st, err := scanStage(row)
	if err == sql.ErrNoRows {
		return nil, NotFoundf("阶段 %d 不存在", id)
	}
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("查询阶段失败: %v", err)}
	}
	if st.IsDeleted == 1 {
		return nil, NotFoundf("阶段 %d 不存在", id)
	}
	return st, nil
}

func (s *Store) ListStages(eventID int64) ([]Stage, *AppError) {
	rows, err := s.db.Query(`
		SELECT id, event_id, name, description, plan_date, deadline, status, conclusion_notes, progress_log, reminder, important, urgent, is_deleted, deleted_at, created_at, updated_at
		FROM stages WHERE event_id=? AND is_deleted=0 ORDER BY id ASC`, eventID)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("查询阶段列表失败: %v", err)}
	}
	defer rows.Close()

	var stages []Stage
	for rows.Next() {
		st, err := scanStage(rows)
		if err != nil {
			continue
		}
		stages = append(stages, *st)
	}
	return stages, nil
}

func (s *Store) UpdateStage(id int64, patch map[string]any, operator string) *AppError {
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
		if !allowed[k] {
			return ValidationErrorf("字段 %s 不可直接修改", k)
		}
		setClauses = append(setClauses, k+"=?")
		args = append(args, v)
	}
	if len(setClauses) == 0 {
		return nil
	}
	setClauses = append(setClauses, "updated_at=?")
	args = append(args, NowStr())
	args = append(args, id)

	_, err := s.db.Exec("UPDATE stages SET "+strings.Join(setClauses, ",")+" WHERE id=?", args...)
	if err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("更新阶段失败: %v", err)}
	}
	s.LogActivity("update", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("更新阶段字段: %v", getKeys(patch)), operator)
	return nil
}

func (s *Store) DeleteStage(id int64, operator string) *AppError {
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	now := NowStr()
	s.db.Exec("UPDATE stages SET is_deleted=1, deleted_at=?, updated_at=? WHERE id=?", now, now, id)
	s.LogActivity("delete", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("删除阶段: %s", st.Name), operator)
	return nil
}

func (s *Store) ActivateStage(id int64, operator string) *AppError {
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if st.Status != StagePending {
		return Conflictf("阶段只能从 pending 状态激活，当前状态: %s", st.Status)
	}
	now := NowStr()
	s.db.Exec("UPDATE stages SET status=?, updated_at=? WHERE id=?", StageActive, now, id)
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("pending → active"), operator)
	return nil
}

func (s *Store) CompleteStage(id int64, conclusion string, operator string) *AppError {
	if conclusion == "" {
		return ValidationErrorf("完成阶段必须填写结局说明")
	}
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if IsStageTerminal(st.Status) {
		return Conflictf("阶段已进入终态 %s，无法变更", st.Status)
	}

	now := NowStr()
	s.db.Exec("UPDATE stages SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", StageCompleted, conclusion, now, id)
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("%s → completed", st.Status), operator)

	// Check if we should trigger auto-completion of event or lazy stage generation
	s.checkEventProgress(st.EventID, operator)
	s.tryGenerateNextStage(st.EventID, operator)
	return nil
}

func (s *Store) SkipStage(id int64, conclusion string, operator string) *AppError {
	if conclusion == "" {
		return ValidationErrorf("跳过阶段必须填写结局说明")
	}
	st, appErr := s.GetStage(id)
	if appErr != nil {
		return appErr
	}
	if IsStageTerminal(st.Status) {
		return Conflictf("阶段已进入终态 %s，无法变更", st.Status)
	}

	now := NowStr()
	s.db.Exec("UPDATE stages SET status=?, conclusion_notes=?, updated_at=? WHERE id=?", StageSkipped, conclusion, now, id)
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), fmt.Sprintf("%s → skipped", st.Status), operator)

	s.checkEventProgress(st.EventID, operator)
	s.tryGenerateNextStage(st.EventID, operator)
	return nil
}

func (s *Store) AppendProgressLog(stageID int64, content string, operator string) *AppError {
	st, appErr := s.GetStage(stageID)
	if appErr != nil {
		return appErr
	}

	entry := FormatLogEntry(content)
	newLog := st.ProgressLog
	if newLog != "" {
		newLog += "\n"
	}
	newLog += entry

	now := NowStr()
	s.db.Exec("UPDATE stages SET progress_log=?, updated_at=? WHERE id=?", newLog, now, stageID)
	s.LogActivity("update", "stage", fmt.Sprintf("%d", stageID), fmt.Sprintf("追加进展日志"), operator)
	return nil
}

// --- Auto State Transitions ---

func (s *Store) checkEventProgress(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Status != StatusActive {
		return
	}

	// For once-type events: check if all non-skipped stages are completed
	if e.Type == TypeOnce {
		var total, done, skipped int
		s.db.QueryRow("SELECT COUNT(*), SUM(CASE WHEN status='completed' THEN 1 ELSE 0 END), SUM(CASE WHEN status='skipped' THEN 1 ELSE 0 END) FROM stages WHERE event_id=? AND is_deleted=0", eventID).Scan(&total, &done, &skipped)
		if total > 0 && done+skipped >= total {
			now := NowStr()
			s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusAwaitingCompletion, now, eventID)
			s.LogActivity("status_change", "event", fmt.Sprintf("%d", eventID), "active → awaiting_completion", operator)
			s.CreateInbox("suggestion", fmt.Sprintf("事件「%s」所有阶段已完成，建议确认完成", e.Name), &eventID, nil)
		}
	}
}

func (s *Store) tryGenerateNextStage(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Type != TypeRecurring || e.CalendarRule == "" {
		return
	}
	if e.Status != StatusActive {
		return
	}

	// Get the most recent stage's plan_date (completed or skipped, to avoid regenerating for deleted stages)
	var lastPlanDate string
	s.db.QueryRow("SELECT COALESCE(MAX(plan_date),'') FROM stages WHERE event_id=? AND is_deleted=0 AND status IN ('completed','skipped')", eventID).Scan(&lastPlanDate)

	nextDate := NextCronDate(e.CalendarRule, lastPlanDate)
	if nextDate == "" || nextDate > e.Deadline {
		return
	}

	// Check if a stage with this plan_date already exists (avoid duplicates)
	var exists int
	s.db.QueryRow("SELECT COUNT(*) FROM stages WHERE event_id=? AND plan_date=? AND is_deleted=0", eventID, nextDate).Scan(&exists)
	if exists > 0 {
		return
	}

	newStage := &Stage{
		PlanDate: nextDate,
		Deadline: nextDate,
	}
	s.CreateStage(eventID, newStage, operator)
	s.LogActivity("stage_generate", "stage", "", fmt.Sprintf("自动生成阶段 (事件 %d, 日期 %s)", eventID, nextDate), operator)
}

// --- Tag Operations ---

func (s *Store) CreateTag(name, desc, color string) (*Tag, *AppError) {
	if name == "" {
		return nil, ValidationErrorf("标签名不能为空")
	}
	if strings.Contains(name, ",") {
		return nil, ValidationErrorf("标签名不允许包含逗号")
	}
	// Check uniqueness
	var count int
	s.db.QueryRow("SELECT COUNT(*) FROM tags WHERE LOWER(name)=LOWER(?) AND is_deleted=0", name).Scan(&count)
	if count > 0 {
		return nil, Conflictf("标签 %s 已存在", name)
	}

	now := NowStr()
	res, err := s.db.Exec("INSERT INTO tags(name, description, color, created_at) VALUES(?,?,?,?)", name, desc, color, now)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: fmt.Sprintf("创建标签失败: %v", err)}
	}
	id, _ := res.LastInsertId()
	return &Tag{ID: id, Name: name, Description: desc, Color: color, CreatedAt: now}, nil
}

func (s *Store) GetTag(id int64) (*Tag, *AppError) {
	t := &Tag{}
	err := s.db.QueryRow("SELECT id, name, description, color, is_deleted, deleted_at, created_at FROM tags WHERE id=?", id).Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.IsDeleted, &t.DeletedAt, &t.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, NotFoundf("标签 %d 不存在", id)
	}
	if t.IsDeleted == 1 {
		return nil, NotFoundf("标签 %d 不存在", id)
	}
	return t, nil
}

func (s *Store) ListTags() ([]Tag, *AppError) {
	rows, err := s.db.Query("SELECT id, name, description, color, created_at FROM tags WHERE is_deleted=0 ORDER BY id")
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
	}
	defer rows.Close()
	var tags []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Color, &t.CreatedAt); err != nil {
			continue
		}
		tags = append(tags, t)
	}
	return tags, nil
}

func (s *Store) UpdateTag(id int64, name, desc, color *string, operator string) *AppError {
	_, appErr := s.GetTag(id)
	if appErr != nil {
		return appErr
	}
	changed := []string{}
	if name != nil {
		if strings.Contains(*name, ",") {
			return ValidationErrorf("标签名不允许包含逗号")
		}
		var count int
		s.db.QueryRow("SELECT COUNT(*) FROM tags WHERE LOWER(name)=LOWER(?) AND is_deleted=0 AND id!=?", *name, id).Scan(&count)
		if count > 0 {
			return Conflictf("标签 %s 已存在", *name)
		}
		s.db.Exec("UPDATE tags SET name=? WHERE id=?", *name, id)
		changed = append(changed, "name")
	}
	if desc != nil {
		s.db.Exec("UPDATE tags SET description=? WHERE id=?", *desc, id)
		changed = append(changed, "description")
	}
	if color != nil {
		s.db.Exec("UPDATE tags SET color=? WHERE id=?", *color, id)
		changed = append(changed, "color")
	}
	if len(changed) > 0 {
		s.LogActivity("update", "tag", fmt.Sprintf("%d", id), fmt.Sprintf("更新标签字段: %v", changed), operator)
	}
	return nil
}

func (s *Store) DeleteTag(id int64, operator string) *AppError {
	t, appErr := s.GetTag(id)
	if appErr != nil {
		return appErr
	}
	now := NowStr()
	s.db.Exec("UPDATE tags SET is_deleted=1, deleted_at=? WHERE id=?", now, id)
	s.LogActivity("delete", "tag", fmt.Sprintf("%d", id), fmt.Sprintf("删除标签: %s", t.Name), operator)
	return nil
}

func (s *Store) GetTagEvents(tagID int64) ([]Event, *AppError) {
	rows, err := s.db.Query(`
		SELECT e.id, e.name, e.description, e.category, e.type, e.plan_start_date, e.deadline, e.original_deadline, e.delay_count, e.delay_log, e.calendar_rule, e.status, e.conclusion_notes, e.jump_targets, e.jump_reason, e.linked_paths, e.note, e.important, e.urgent, e.default_reminder, e.is_deleted, e.deleted_at, e.created_at, e.updated_at
		FROM events e JOIN event_tags et ON e.id=et.event_id JOIN tags t ON et.tag_id=t.id
		WHERE et.tag_id=? AND e.is_deleted=0 AND t.is_deleted=0`, tagID)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			continue
		}
		events = append(events, *e)
	}
	return events, nil
}

// --- Inbox Operations ---

func (s *Store) CreateInbox(msgType, content string, eventID, stageID *int64) {
	s.db.Exec("INSERT INTO inbox(type, content, related_event_id, related_stage_id, created_at) VALUES(?,?,?,?,?)",
		msgType, content, eventID, stageID, NowStr())
}

func (s *Store) ListInbox(msgType string, unreadOnly bool) ([]Inbox, *AppError) {
	query := "SELECT id, type, content, related_event_id, related_stage_id, is_read, is_deleted, deleted_at, created_at FROM inbox WHERE is_deleted=0"
	args := []any{}
	if msgType != "" {
		query += " AND type=?"
		args = append(args, msgType)
	}
	if unreadOnly {
		query += " AND is_read=0"
	}
	query += " ORDER BY created_at DESC"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	var items []Inbox
	for rows.Next() {
		var m Inbox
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
	return items, nil
}

func (s *Store) GetInbox(id int64) (*Inbox, *AppError) {
	m := &Inbox{}
	var evtID, stgID sql.NullInt64
	var delAt sql.NullString
	err := s.db.QueryRow("SELECT id, type, content, related_event_id, related_stage_id, is_read, is_deleted, deleted_at, created_at FROM inbox WHERE id=?", id).Scan(
		&m.ID, &m.Type, &m.Content, &evtID, &stgID, &m.IsRead, &m.IsDeleted, &delAt, &m.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, NotFoundf("消息 %d 不存在", id)
	}
	m.DeletedAt = delAt.String
	if m.IsDeleted == 1 {
		return nil, NotFoundf("消息 %d 不存在", id)
	}
	if evtID.Valid {
		m.RelatedEventID = &evtID.Int64
	}
	if stgID.Valid {
		m.RelatedStageID = &stgID.Int64
	}
	return m, nil
}

func (s *Store) ReadInbox(id int64) *AppError {
	_, appErr := s.GetInbox(id)
	if appErr != nil {
		return appErr
	}
	s.db.Exec("UPDATE inbox SET is_read=1 WHERE id=?", id)
	return nil
}

func (s *Store) ReadAllInbox() {
	s.db.Exec("UPDATE inbox SET is_read=1 WHERE is_read=0 AND is_deleted=0")
}

func (s *Store) ClearInbox(id int64) *AppError {
	_, appErr := s.GetInbox(id)
	if appErr != nil {
		return appErr
	}
	now := NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE id=?", now, id)
	return nil
}

func (s *Store) ClearAllInbox() {
	now := NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE is_deleted=0", now)
}

// --- Activity Log ---

func (s *Store) ListActivityLogs(filter LogFilter) ([]ActivityLog, *AppError) {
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
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	var logs []ActivityLog
	for rows.Next() {
		var l ActivityLog
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.Operation, &l.ObjectType, &l.ObjectID, &l.ChangeSummary, &l.Operator); err != nil {
			continue
		}
		logs = append(logs, l)
	}
	return logs, nil
}

func (s *Store) GetActivityLog(id int64) (*ActivityLog, *AppError) {
	l := &ActivityLog{}
	err := s.db.QueryRow("SELECT id, timestamp, operation, object_type, object_id, change_summary, operator FROM activity_logs WHERE id=?", id).Scan(
		&l.ID, &l.Timestamp, &l.Operation, &l.ObjectType, &l.ObjectID, &l.ChangeSummary, &l.Operator,
	)
	if err == sql.ErrNoRows {
		return nil, NotFoundf("日志 %d 不存在", id)
	}
	return l, nil
}

// --- Export ---

func (s *Store) ExportEventsCSV(events []Event) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "name", "category", "type", "status", "important", "urgent", "deadline", "created_at"})
	for _, e := range events {
		w.Write([]string{
			fmt.Sprintf("%d", e.ID), e.Name, string(e.Category), string(e.Type), string(e.Status),
			fmt.Sprintf("%d", e.Important), fmt.Sprintf("%d", e.Urgent), e.Deadline, e.CreatedAt,
		})
	}
	w.Flush()
	return buf.String(), nil
}

func (s *Store) ExportStagesCSV(stages []Stage) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "event_id", "name", "plan_date", "deadline", "status", "conclusion_notes"})
	for _, st := range stages {
		w.Write([]string{
			fmt.Sprintf("%d", st.ID), fmt.Sprintf("%d", st.EventID), st.Name, st.PlanDate, st.Deadline,
			string(st.Status), st.ConclusionNotes,
		})
	}
	w.Flush()
	return buf.String(), nil
}

func (s *Store) ExportLogsCSV(logs []ActivityLog) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "timestamp", "operation", "object_type", "object_id", "change_summary", "operator"})
	for _, l := range logs {
		w.Write([]string{
			fmt.Sprintf("%d", l.ID), l.Timestamp, l.Operation, l.ObjectType, l.ObjectID, l.ChangeSummary, l.Operator,
		})
	}
	w.Flush()
	return buf.String(), nil
}

func (s *Store) ExportTagsCSV(tags []Tag) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "name", "description", "color", "created_at"})
	for _, t := range tags {
		w.Write([]string{
			fmt.Sprintf("%d", t.ID), t.Name, t.Description, t.Color, t.CreatedAt,
		})
	}
	w.Flush()
	return buf.String(), nil
}

// --- Filters ---

type EventFilter struct {
	Status       string
	Category     string
	Tag          string
	Important    bool
	Urgent       bool
	From         string
	To           string
	DeadlineFrom string
	DeadlineTo   string
	PlanFrom     string
	PlanTo       string
	OverdueDays  int
	Keyword      string
}

type LogFilter struct {
	Operation  string
	ObjectType string
	ObjectID   string
	From       string
	To         string
}

// --- Dashboard ---

type TodayStage struct {
	StageID      int64    `json:"stage_id"`
	EventID      int64    `json:"event_id"`
	EventName    string   `json:"event_name"`
	StageName    string   `json:"stage_name"`
	Category     Category `json:"category"`
	Tags         []string `json:"tags"`
	Important    bool     `json:"important"`
	Urgent       bool     `json:"urgent"`
	Deadline     string   `json:"deadline"`
	PriorityMark string   `json:"priority_marker"`
	OverdueDays  int      `json:"overdue_days"`
}

type TodayData struct {
	Date    string       `json:"date"`
	Weekday string       `json:"weekday"`
	Stages  []TodayStage `json:"stages"`
	Summary struct {
		Total        int `json:"total"`
		Overdue      int `json:"overdue"`
		TodayDeadline int `json:"today_deadline"`
	} `json:"summary"`
}

func (s *Store) GetTodayData() (*TodayData, *AppError) {
	today := TodayStr()
	t, _ := time.Parse("2006-01-02", today)
	weekday := t.Format("Mon")

	data := &TodayData{Date: today, Weekday: weekday}

	rows, err := s.db.Query(`
		SELECT st.id, st.event_id, e.name, st.name, e.category, e.important, e.urgent, st.deadline,
			COALESCE(st.important, e.important), COALESCE(st.urgent, e.urgent)
		FROM stages st JOIN events e ON st.event_id=e.id
		WHERE st.is_deleted=0 AND e.is_deleted=0 AND e.status='active'
		AND (st.status='pending' OR st.status='active')
		AND (st.plan_date<=? OR st.deadline<=?)
		ORDER BY st.deadline ASC`, today, today)
	if err != nil {
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
	}
	defer rows.Close()

	for rows.Next() {
		var ts TodayStage
		var eImportant, eUrgent, sImportant, sUrgent int
		if err := rows.Scan(&ts.StageID, &ts.EventID, &ts.EventName, &ts.StageName, &ts.Category, &eImportant, &eUrgent, &ts.Deadline, &sImportant, &sUrgent); err != nil {
			continue
		}
		ts.Important = sImportant == 1
		ts.Urgent = sUrgent == 1
		ts.PriorityMark = PriorityMarker(sImportant, sUrgent)

		// Get tags
		tagRows, _ := s.db.Query("SELECT t.name FROM tags t JOIN event_tags et ON t.id=et.tag_id WHERE et.event_id=? AND t.is_deleted=0", ts.EventID)
		if tagRows != nil {
			for tagRows.Next() {
				var name string
				tagRows.Scan(&name)
				ts.Tags = append(ts.Tags, name)
			}
			tagRows.Close()
		}

		// Overdue
		if ts.Deadline < today {
			ts.OverdueDays = DaysBetween(ts.Deadline, today)
		}

		data.Stages = append(data.Stages, ts)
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

type QuadrantData struct {
	Quadrants map[string]QuadrantInfo `json:"quadrants"`
}

type QuadrantInfo struct {
	Count   int      `json:"count"`
	Preview []string `json:"preview"`
}

func (s *Store) GetQuadrantData() (*QuadrantData, *AppError) {
	data := &QuadrantData{Quadrants: map[string]QuadrantInfo{}}
	keys := []string{"important_urgent", "important_not_urgent", "not_important_urgent", "not_important_not_urgent"}
	for _, k := range keys {
		data.Quadrants[k] = QuadrantInfo{Preview: []string{}}
	}

	rows, err := s.db.Query("SELECT name, important, urgent FROM events WHERE is_deleted=0 AND status NOT IN ('completed','jumped','abandoned')")
	if err != nil {
		return data, nil
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var imp, urg int
		rows.Scan(&name, &imp, &urg)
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
		data.Quadrants[key] = info
	}
	return data, nil
}

type ProgressEvent struct {
	EventID          int64  `json:"event_id"`
	Name             string `json:"name"`
	Status           string `json:"status"`
	Deadline         string `json:"deadline"`
	TotalStages      int    `json:"total_stages"`
	CompletedStages  int    `json:"completed_stages"`
	SkippedStages    int    `json:"skipped_stages"`
	ProgressPercent  int    `json:"progress_percent"`
}

func (s *Store) GetProgressData() ([]ProgressEvent, *AppError) {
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
		return nil, &AppError{Code: ErrInternal, Message: err.Error()}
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

// GetScheduledExecuteTime returns the last execution time for a scheduled action today.
func (s *Store) GetScheduledExecuteTime(action string) string {
	today := TodayStr()
	var ts string
	s.db.QueryRow("SELECT COALESCE(MAX(timestamp),'') FROM activity_logs WHERE operation='schedule_execute' AND object_id=? AND timestamp>=?", action, today).Scan(&ts)
	return ts
}

// EnsureDir ensures the data directory exists.
func EnsureDir() {
	os.MkdirAll(ConfigDir(), 0700)
	os.MkdirAll(DataDir(), 0700)
}
