// Package main 是事件管理系统的入口包。
//
// store.go 是数据访问层（DAL），封装了所有与 SQLite 数据库的交互逻辑，
// 包括事件生命周期管理、阶段追踪、标签分类、收件箱通知、活动审计、
// 数据导出和仪表盘聚合。
//
// 技术特性：
//   - SQLite WAL 模式 + 5000ms 忙等待超时，优化并发读写
//   - FTS5 全文搜索，支持事件名称和描述的模糊匹配
//   - 全操作审计日志，所有变更记录到 activity_logs 表
//   - 软删除策略，数据不物理删除，便于恢复和审计
package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	// modernc.org/sqlite: 纯 Go 实现的 SQLite 驱动，无需 CGO 编译
	_ "modernc.org/sqlite"
)

// Store 是数据存储的核心结构体，封装了数据库连接和数据目录路径。
//
// Store 是整个持久化层的唯一入口，应用启动时通过 NewStore 创建，
// 关闭时调用 Close 释放连接。db 持有底层连接池，dataDir 缓存数据目录路径。
type Store struct {
	db      *sql.DB // SQLite 数据库连接池
	dataDir string  // 应用数据目录绝对路径
}

// DataDirPath 返回此 Store 实例使用的数据目录路径。
func (s *Store) DataDirPath() string { return s.dataDir }

// NewStore 创建并初始化一个新的 Store 实例。
//
// 初始化流程：
//  1. 获取并创建数据目录（权限 0700，仅所有者可访问）
//  2. 打开 SQLite 连接，启用 WAL 模式和 5000ms 忙等待超时
//  3. 执行 migrate 创建表、索引、FTS5 虚拟表和触发器
//  4. 迁移失败时先关闭连接再返回错误，避免连接泄漏
func NewStore() (*Store, error) {
	dir := DataDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	// _journal_mode=WAL: 预写日志模式，允许读写并发
	// _busy_timeout=5000: 数据库锁定时最多等待 5000ms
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

// Close 关闭底层数据库连接池，应在应用退出时调用。
func (s *Store) Close() error { return s.db.Close() }

// --- 数据库 Schema 与迁移 ---

// migrate 执行数据库 schema 迁移，幂等创建所有表、索引、FTS5 虚拟表和触发器。
//
// 使用 CREATE IF NOT EXISTS 语句，可安全重复调用。
//
// # 表结构设计
//
// 【events】核心事件表，存储事件完整生命周期信息：
//   - 基本信息：name、description、category、type（once/recurring）
//   - 时间管理：plan_start_date、deadline、original_deadline（首次延期时保存）
//   - 延期追踪：delay_count、delay_log（带时间戳的延期原因记录）
//   - 循环规则：calendar_rule（cron 表达式，用于自动生成下一阶段）
//   - 状态流转：status（pending→active→paused→awaiting_completion→completed/jumped/abandoned）
//   - 跳转机制：jump_targets（JSON 数组）、jump_reason
//   - 结局记录：conclusion_notes（完成/放弃/跳转时填写）
//   - 关联路径：linked_paths（JSON 数组，外部文件或 URL）
//   - 优先级：important、urgent，用于四象限分类
//   - 软删除：is_deleted、deleted_at
//
// 【stages】阶段表，事件的子任务，通过 event_id 外键关联：
//   - 独立状态：pending/active/completed/skipped
//   - 优先级：important/urgent 为 NULLABLE，NULL 表示继承父事件优先级
//   - 进展记录：progress_log（追加式带时间戳日志）
//
// 【tags】标签表，支持事件多标签分类，标签名不含逗号（CSV 兼容）。
//
// 【event_tags】事件-标签多对多关联表，复合主键 (event_id, tag_id)。
//
// 【inbox】收件箱表，存储系统自动生成的通知（suggestion/reminder/alert）。
//
// 【activity_logs】活动日志表，只追加的审计追踪，记录所有数据变更。
//
// 【schema_version】Schema 版本表，当前版本 1，支持未来增量迁移。
//
// # 索引策略
//
// 覆盖所有高频查询的过滤和排序字段：
//   - events: status、deadline、category、is_deleted、plan_start_date
//   - stages: event_id、status、plan_date、deadline、is_deleted
//   - tags: name（唯一性检查和大小写不敏感匹配）
//   - inbox: type、is_read、is_deleted、created_at
//   - activity_logs: timestamp、operation、object_type、object_id
//
// # FTS5 全文搜索
//
// events_fts 虚拟表对 events.name 和 events.description 建立全文索引，
// 通过三个触发器（INSERT/DELETE/UPDATE）自动与 events 表保持同步。
// 查询时使用 MATCH 操作符，支持中英文模糊匹配。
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

	// 创建索引，覆盖高频查询的过滤和排序字段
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

	// FTS5 全文搜索虚拟表，content 模式下索引与 events 表自动关联
	_, err = s.db.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS events_fts USING fts5(name, description, content='events', content_rowid='id')`)
	if err != nil {
		return err
	}

	// FTS5 同步触发器：events 表增删改时自动维护全文索引
	//   - events_ai: INSERT 后添加索引
	//   - events_ad: DELETE 后移除索引（使用 FTS5 的 delete 命令）
	//   - events_au: UPDATE 后先删旧索引再添新索引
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
		s.db.Exec(trg)
	}

	// 首次迁移时插入 schema 版本记录，为未来增量迁移提供基础
	var ver int
	s.db.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_version").Scan(&ver)
	if ver == 0 {
		s.db.Exec("INSERT INTO schema_version(version, applied_at) VALUES(1, ?)", NowStr())
	}

	return nil
}

// --- 活动日志 ---

// LogActivity 记录一条活动日志，用于操作审计和变更追踪。
//
// 日志记录采用"尽力而为"策略：INSERT 失败时静默忽略，不阻塞主操作。
// 所有数据变更方法（Create/Update/Delete/StatusChange 等）均调用此方法。
//
// 参数：
//   - operation: 操作类型（create/update/delete/status_change/deadline_extend/stage_generate）
//   - objectType: 对象类型（event/stage/tag）
//   - objectID: 对象 ID（字符串形式）
//   - summary: 人类可读的变更描述
//   - operator: 操作者标识
func (s *Store) LogActivity(operation, objectType, objectID, summary, operator string) {
	s.db.Exec(
		"INSERT INTO activity_logs(timestamp, operation, object_type, object_id, change_summary, operator) VALUES(?,?,?,?,?,?)",
		NowStr(), operation, objectType, objectID, summary, operator,
	)
}

// --- 事件操作 ---

// CreateEvent 创建新事件并可选关联标签。
//
// 验证规则：
//   - 事件名称不能为空（去除首尾空格后检查）
//   - Category 和 Type 必须是预定义的有效值
//
// 默认值处理：
//   - 截止日期：未指定时，一次性事件默认 30 天后，循环事件默认 1 年后
//   - 状态：根据 plan_start_date 自动分配——已到达或为空则 active，否则 pending
//   - 客户端传入的 status 值会被忽略
//
// 标签关联使用 INSERT OR IGNORE 避免主键冲突。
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

	// 未指定截止日期时，根据类型自动计算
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

	// 根据计划开始日期自动分配状态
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

	for _, tid := range tagIDs {
		s.db.Exec("INSERT OR IGNORE INTO event_tags(event_id, tag_id) VALUES(?,?)", id, tid)
	}

	s.LogActivity("create", "event", fmt.Sprintf("%d", id), fmt.Sprintf("创建事件: %s", e.Name), operator)
	return e, nil
}

// scanEvent 将数据库行扫描为 Event 结构体。
//
// 接受 *sql.Row 或 *sql.Rows，使用 sql.NullString 处理 NULL 值，
// 扫描完成后 NULL 转为空字符串。24 个字段严格对应 SELECT 列顺序。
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

// GetEvent 根据 ID 查询单个事件。
//
// 软删除（is_deleted=1）的事件视为不存在，返回 NotFound。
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

// ListEvents 根据过滤条件查询事件列表，返回所有符合条件的非删除事件。
//
// 采用"基础查询 + 动态追加条件"模式，所有非零字段之间是 AND 关系。
//
// 支持的过滤条件：
//   - 精确匹配：Status、Category
//   - 布尔过滤：Important、Urgent
//   - 时间范围：From/To（创建时间）、DeadlineFrom/DeadlineTo、PlanFrom/PlanTo
//   - 标签过滤：Tag（大小写不敏感，通过子查询关联）
//   - 逾期过滤：OverdueDays（排除终态事件）
//   - 全文搜索：Keyword（FTS5 MATCH，特殊字符已清理）
//
// 排序规则（三级）：
//  1. 逾期优先（deadline < 今天）
//  2. 优先级象限（重要+紧急 > 重要 > 紧急 > 其他）
//  3. 截止日期升序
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

	// 标签过滤：通过子查询关联 event_tags 和 tags，大小写不敏感
	if filter.Tag != "" {
		query += " AND id IN (SELECT et.event_id FROM event_tags et JOIN tags t ON et.tag_id=t.id WHERE LOWER(t.name)=LOWER(?) AND t.is_deleted=0)"
		args = append(args, filter.Tag)
	}

	// 逾期过滤：deadline < (今天 - N天)，排除终态事件
	if filter.OverdueDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -filter.OverdueDays).Format("2006-01-02")
		query += " AND deadline<? AND status NOT IN ('completed','jumped','abandoned')"
		args = append(args, cutoff)
	}

	// 全文搜索：SanitizeFTSQuery 清理特殊字符防止 MATCH 语法错误
	if filter.Keyword != "" {
		sanitized := SanitizeFTSQuery(filter.Keyword)
		if sanitized != "" {
			query += " AND id IN (SELECT rowid FROM events_fts WHERE events_fts MATCH ?)"
			args = append(args, sanitized)
		}
	}

	// 三级排序：逾期优先 → 优先级象限 → 截止日期升序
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

// UpdateEvent 对事件的部分字段进行更新（PATCH 语义）。
//
// 允许修改的字段：name、description、category、plan_start_date、deadline、
// calendar_rule、note、important、urgent、default_reminder。
//
// 禁止直接修改的字段（必须通过专用命令）：
//   - type（创建后不可变）
//   - status（通过 ChangeEventStatus 等）
//   - delay_count/delay_log/original_deadline（通过 ExtendDeadline）
//   - jump_targets/jump_reason（通过 JumpEvent）
//   - conclusion_notes（通过 CompleteEvent/AbandonEvent/JumpEvent）
//
// 自动激活：若 plan_start_date 更新为 <= 今天且当前为 pending，自动提升为 active。
func (s *Store) UpdateEvent(id int64, patch map[string]any, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	// 检查禁止直接修改的字段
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

	// 自动激活：plan_start_date 已到达且事件处于 pending 状态
	if psd, ok := patch["plan_start_date"]; ok {
		if psdStr, ok := psd.(string); ok && psdStr <= TodayStr() && e.Status == StatusPending {
			s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, NowStr(), id)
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

// DeleteEvent 软删除事件及其所有关联阶段。
//
// 删除前检查该事件是否被其他事件的 jump_targets 引用，若存在引用则拒绝删除。
// 引用检查使用四种精确 JSON 数组匹配模式（唯一元素/开头/结尾/中间），
// 避免 LIKE 的部分匹配问题（如 ID 1 错误匹配 10、21）。
//
// 软删除设置 is_deleted=1 和 deleted_at，数据不物理删除，可恢复且保留审计。
func (s *Store) DeleteEvent(id int64, operator string) *AppError {
	e, appErr := s.GetEvent(id)
	if appErr != nil {
		return appErr
	}

	// 精确 JSON 数组匹配，避免 LIKE 的部分匹配问题
	var count int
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
	// 级联软删除关联阶段
	if _, err := s.db.Exec("UPDATE stages SET is_deleted=1, deleted_at=?, updated_at=? WHERE event_id=? AND is_deleted=0", now, now, id); err != nil {
		return &AppError{Code: ErrInternal, Message: fmt.Sprintf("删除关联阶段失败: %v", err)}
	}

	s.LogActivity("delete", "event", fmt.Sprintf("%d", id), fmt.Sprintf("删除事件: %s", e.Name), operator)
	return nil
}

// ChangeEventStatus 变更事件状态，实现有限状态机流转。
//
// 状态定义：
//   - pending: 待开始（计划日期未到）
//   - active: 活跃
//   - paused: 暂停
//   - awaiting_completion: 等待确认完成（系统自动触发）
//   - completed/jumped/abandoned: 终态
//
// 限制：
//   - 终态事件不可变更
//   - awaiting_completion 不可手动设置
//   - 转换必须通过 CanTransition 验证
//
// 典型流转：pending→active→awaiting_completion→completed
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

// CompleteEvent 将事件标记为"已完成"，需要提供结局说明。
//
// 采用两步确认机制：事件必须先由系统自动标记为 awaiting_completion
//（见 checkEventProgress），用户确认后才变为 completed。
// 这确保用户有机会在最终确认前审查所有阶段的完成情况。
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

// AbandonEvent 将事件标记为"已放弃"，需要提供放弃原因。
//
// 允许的源状态：pending、active、paused、awaiting_completion。
// 放弃后事件进入终态，不可再变更（除非通过 ReopenEvent 重新开放）。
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

// ReopenEvent 将 awaiting_completion 状态的事件重新开放为 active。
//
// 循环事件重新开放时必须指定新截止日期（需明确新的时间范围）。
// 一次性事件截止日期可选，若提供则必须晚于当前截止日期。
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

	s.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "awaiting_completion → active", operator)
	return nil
}

// ExtendDeadline 延长事件截止日期，需要提供延期原因。
//
// 延期追踪机制：
//   - 递增 delay_count
//   - 在 delay_log 追加带时间戳的延期记录
//   - 首次延期时保存当前截止日期到 original_deadline（后续不再覆盖）
//
// 状态联动：若事件处于 awaiting_completion，延期后自动重新激活为 active。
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

	// 首次延期保存原始截止日期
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

	// awaiting_completion 状态下延期，自动重新激活
	if e.Status == StatusAwaitingCompletion {
		s.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, now, id)
	}

	s.LogActivity("deadline_extend", "event", fmt.Sprintf("%d", id), fmt.Sprintf("deadline: %s → %s, 原因: %s", e.Deadline, newDeadline, reason), operator)
	return nil
}

// JumpEvent 将事件标记为"已跳转"，记录跳转目标和原因。
//
// 跳转表示工作流分支：当前事件被一个或多个目标事件取代。
// 目标 ID 以 JSON 数组存储在 jump_targets 字段。
//
// 验证规则：
//   - 至少一个目标事件 ID
//   - 跳转原因和结局说明不能为空
//   - 源事件不能处于终态
//   - 通过 checkJumpCycle 检测循环依赖（DFS，最大 50 层）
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

// checkJumpCycle 通过 DFS 检测跳转图中的循环依赖。
//
// 遍历逻辑：
//  1. 深度超过 50 层则报错（防止无限递归）
//  2. 目标 ID 等于源 ID 则检测到循环
//  3. 目标事件必须存在且未被删除
//  4. 递归检查目标事件的跳转目标
func (s *Store) checkJumpCycle(sourceID int64, targets []int64, depth int) *AppError {
	if depth >= 50 {
		return ValidationErrorf("跳转链过深（超过 50 层），请检查是否存在循环依赖")
	}
	for _, tid := range targets {
		if tid == sourceID {
			return ValidationErrorf("检测到循环跳转：事件 %d 的跳转目标包含自身", sourceID)
		}
		var exists int
		s.db.QueryRow("SELECT COUNT(*) FROM events WHERE id=? AND is_deleted=0", tid).Scan(&exists)
		if exists == 0 {
			return NotFoundf("目标事件 %d 不存在", tid)
		}
		// 递归检查目标事件的跳转目标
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
//
// linked_paths 存储 JSON 字符串数组，支持两种操作：
//   - "add"（默认）：追加路径，自动去重
//   - "remove"：移除匹配的路径（差集方式）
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
	s.LogActivity("update", "event", fmt.Sprintf("%d", id), "更新关联路径", operator)
	return nil
}

// --- 阶段操作 ---

// CreateStage 为指定事件创建新阶段。
//
// 前置条件：父事件必须存在且未被删除。
//
// 自动行为：
//   - 状态：未指定时根据 plan_date 自动分配（已到达→active，未到→pending）
//   - 名称：未指定时自动生成"阶段 N"（N = 已有阶段数 + 1）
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

	// 根据计划日期自动分配状态
	if st.Status == "" {
		if st.PlanDate <= TodayStr() {
			st.Status = StageActive
		} else {
			st.Status = StagePending
		}
	}

	// 自动生成默认名称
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

// scanStage 将数据库行扫描为 Stage 结构体。
//
// 使用 sql.NullString/NullInt64 处理 NULL 值。
// important/urgent 使用 *int 指针：nil 表示 NULL（继承父事件），0/1 表示明确覆盖。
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

// GetStage 根据 ID 查询单个阶段，软删除的阶段视为不存在。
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

// ListStages 查询指定事件的所有非删除阶段，按 ID 升序排列（即创建顺序）。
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

// UpdateStage 对阶段的部分字段进行更新（PATCH 语义）。
//
// 允许修改：name、description、plan_date、deadline、reminder、important、urgent。
// 禁止直接修改：status（通过专用方法）、conclusion_notes、progress_log。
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

// DeleteStage 软删除阶段。
//
// 注意：阶段删除不触发 checkEventProgress，因为剩余阶段数可能仍未达到全部完成条件。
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

// ActivateStage 将阶段从 pending 手动激活为 active，用于提前开始执行。
// 仅 pending 状态的阶段可激活。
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
	s.LogActivity("status_change", "stage", fmt.Sprintf("%d", id), "pending → active", operator)
	return nil
}

// CompleteStage 将阶段标记为"已完成"，需要提供结局说明。
//
// 完成后触发两个自动检查：
//   - checkEventProgress：若所有阶段完成/跳过，将事件提升为 awaiting_completion
//   - tryGenerateNextStage：循环事件自动生成下一阶段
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

	s.checkEventProgress(st.EventID, operator)
	s.tryGenerateNextStage(st.EventID, operator)
	return nil
}

// SkipStage 将阶段标记为"已跳过"，需要提供跳过原因。
//
// 跳过在进度计算中等同于完成（completed + skipped = 已处理），
// 不会阻塞事件的自动完成流程。完成后同样触发 checkEventProgress 和 tryGenerateNextStage。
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

// AppendProgressLog 向阶段的进展日志追加一条带时间戳的记录。
//
// 日志格式：[2024-01-15 10:30] 日志内容，多条记录以换行分隔。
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
	s.LogActivity("update", "stage", fmt.Sprintf("%d", stageID), "追加进展日志", operator)
	return nil
}

// --- 自动状态流转 ---

// checkEventProgress 检查一次性事件的所有阶段是否都已完成或跳过，
// 若是则将事件自动提升为 awaiting_completion，并在收件箱创建建议消息。
//
// 仅对 active 状态的一次性事件生效。循环事件的阶段是动态生成的，
// 不存在"全部完成"的概念。
func (s *Store) checkEventProgress(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Status != StatusActive {
		return
	}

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

// tryGenerateNextStage 为循环事件自动生成下一个阶段。
//
// 生成条件：事件类型为 recurring、有 calendar_rule、处于 active 状态。
//
// 生成逻辑：
//  1. 查找最近已完成/已跳过阶段的计划日期
//  2. 根据 cron 表达式计算下一个执行日期
//  3. 验证新日期不超过截止日期且不重复
//  4. 创建新阶段（deadline 默认等于 plan_date）
func (s *Store) tryGenerateNextStage(eventID int64, operator string) {
	e, appErr := s.GetEvent(eventID)
	if appErr != nil || e.Type != TypeRecurring || e.CalendarRule == "" {
		return
	}
	if e.Status != StatusActive {
		return
	}

	var lastPlanDate string
	s.db.QueryRow("SELECT COALESCE(MAX(plan_date),'') FROM stages WHERE event_id=? AND is_deleted=0 AND status IN ('completed','skipped')", eventID).Scan(&lastPlanDate)

	nextDate := NextCronDate(e.CalendarRule, lastPlanDate)
	if nextDate == "" || nextDate > e.Deadline {
		return
	}

	// 去重检查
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

// --- 标签操作 ---

// CreateTag 创建新标签。
//
// 验证规则：名称非空、不含逗号、在未删除标签中唯一（大小写不敏感）。
func (s *Store) CreateTag(name, desc, color string) (*Tag, *AppError) {
	if name == "" {
		return nil, ValidationErrorf("标签名不能为空")
	}
	if strings.Contains(name, ",") {
		return nil, ValidationErrorf("标签名不允许包含逗号")
	}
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

// GetTag 根据 ID 查询单个标签，软删除的标签视为不存在。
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

// ListTags 返回所有未删除的标签，按 ID 升序排列。
// 不返回 deleted_at 字段，如需完整信息请使用 GetTag。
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

// UpdateTag 选择性更新标签的名称、描述和/或颜色。
//
// 使用 *string 指针区分"未提供"（nil）和"空值"，允许客户端只发送需修改的字段。
// 名称修改时验证不含逗号且唯一（排除自身）。仅实际变更时记录日志。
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

// DeleteTag 软删除标签。
//
// 不移除 event_tags 中的关联记录，历史关联关系被保留。
// 被删除的标签不再出现在 ListTags 和过滤选项中，
// 但通过 GetTagEvents 仍可查询到与之关联的事件。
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

// GetTagEvents 查询与指定标签关联的所有未删除事件。
//
// 通过三表关联（events→event_tags→tags）查询，过滤已删除的事件和标签。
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

// --- 收件箱操作 ---

// CreateInbox 在收件箱中创建系统通知消息。
//
// 消息类型：suggestion（建议）、reminder（提醒）、alert（警告）。
// eventID 和 stageID 为可选的关联 ID（nil 表示不关联）。
func (s *Store) CreateInbox(msgType, content string, eventID, stageID *int64) {
	s.db.Exec("INSERT INTO inbox(type, content, related_event_id, related_stage_id, created_at) VALUES(?,?,?,?,?)",
		msgType, content, eventID, stageID, NowStr())
}

// ListInbox 根据过滤条件查询收件箱消息，按创建时间降序排列。
//
// 过滤条件（AND 关系）：
//   - msgType：消息类型（空则不过滤）
//   - unreadOnly：是否只返回未读消息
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

// GetInbox 根据 ID 查询单条收件箱消息，软删除的消息视为不存在。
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

// ReadInbox 将单条消息标记为已读。
func (s *Store) ReadInbox(id int64) *AppError {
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
func (s *Store) ClearInbox(id int64) *AppError {
	_, appErr := s.GetInbox(id)
	if appErr != nil {
		return appErr
	}
	now := NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE id=?", now, id)
	return nil
}

// ClearAllInbox 批量软删除所有消息（清空收件箱）。
func (s *Store) ClearAllInbox() {
	now := NowStr()
	s.db.Exec("UPDATE inbox SET is_deleted=1, deleted_at=? WHERE is_deleted=0", now)
}

// --- 活动日志查询 ---

// ListActivityLogs 根据过滤条件查询活动日志，按时间戳降序排列。
//
// 过滤条件（AND 关系）：
//   - Operation：操作类型（create/update/delete/status_change 等）
//   - ObjectType：对象类型（event/stage/tag）
//   - ObjectID：对象 ID
//   - From/To：时间戳范围（To 自动扩展到当天 23:59:59）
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

// GetActivityLog 根据 ID 查询单条活动日志。
// 活动日志不会被软删除，仅需检查 ErrNoRows。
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

// --- 数据导出 ---

// ExportEventsCSV 将事件列表导出为 CSV 字符串。
//
// 输出为 UTF-8 编码，带 BOM 前缀确保 Excel 兼容。
// 表头：id, name, category, type, status, important, urgent, deadline, created_at。
func (s *Store) ExportEventsCSV(events []Event) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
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

// ExportStagesCSV 将阶段列表导出为 CSV 字符串。
//
// 输出为 UTF-8 编码，带 BOM 前缀。
// 表头：id, event_id, name, plan_date, deadline, status, conclusion_notes。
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

// ExportLogsCSV 将活动日志列表导出为 CSV 字符串。
//
// 输出为 UTF-8 编码，带 BOM 前缀。
// 表头：id, timestamp, operation, object_type, object_id, change_summary, operator。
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

// ExportTagsCSV 将标签列表导出为 CSV 字符串。
//
// 输出为 UTF-8 编码，带 BOM 前缀。
// 表头：id, name, description, color, created_at。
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

// --- 过滤器结构体 ---

// EventFilter 定义事件列表查询的过滤条件。
//
// 所有字段零值表示"不过滤"，非零字段之间是 AND 关系。
// 字段直接映射到数据库列或派生条件。
type EventFilter struct {
	Status       string // 事件状态精确匹配
	Category     string // 事件分类精确匹配
	Tag          string // 标签名过滤（大小写不敏感）
	Important    bool   // 只返回重要事件
	Urgent       bool   // 只返回紧急事件
	From         string // 创建时间范围开始（YYYY-MM-DD）
	To           string // 创建时间范围结束（YYYY-MM-DD）
	DeadlineFrom string // 截止日期范围开始（YYYY-MM-DD）
	DeadlineTo   string // 截止日期范围结束（YYYY-MM-DD）
	PlanFrom     string // 计划开始日期范围开始（YYYY-MM-DD）
	PlanTo       string // 计划开始日期范围结束（YYYY-MM-DD）
	OverdueDays  int    // 逾期天数阈值（>0 生效）
	Keyword      string // 全文搜索关键词（FTS5 MATCH）
}

// LogFilter 定义活动日志查询的过滤条件。
//
// 所有字段零值表示"不过滤"，非零字段之间是 AND 关系。
type LogFilter struct {
	Operation  string // 操作类型精确匹配
	ObjectType string // 对象类型精确匹配
	ObjectID   string // 对象 ID 精确匹配
	From       string // 时间戳范围开始（YYYY-MM-DD）
	To         string // 时间戳范围结束（YYYY-MM-DD）
}

// --- 仪表盘 ---

// TodayStage 表示"今日视图"中的单个阶段条目。
//
// 合并阶段数据与父事件元数据，优先级使用 COALESCE 实现继承：
// 阶段有明确设置时使用阶段值，否则继承父事件值。
type TodayStage struct {
	StageID      int64    `json:"stage_id"`        // 阶段 ID
	EventID      int64    `json:"event_id"`        // 父事件 ID
	EventName    string   `json:"event_name"`      // 父事件名称
	StageName    string   `json:"stage_name"`      // 阶段名称
	Category     Category `json:"category"`        // 父事件分类
	Tags         []string `json:"tags"`            // 关联标签名称列表
	Important    bool     `json:"important"`        // 是否重要（合并后）
	Urgent       bool     `json:"urgent"`           // 是否紧急（合并后）
	Deadline     string   `json:"deadline"`         // 阶段截止日期
	PriorityMark string   `json:"priority_marker"`  // 优先级象限标记
	OverdueDays  int      `json:"overdue_days"`     // 逾期天数（0 = 未逾期）
}

// TodayData 包含"今日视图"仪表盘的完整响应。
type TodayData struct {
	Date    string       `json:"date"`    // 今天日期（YYYY-MM-DD）
	Weekday string       `json:"weekday"` // 星期几缩写
	Stages  []TodayStage `json:"stages"`  // 今日待办和逾期阶段
	Summary struct {
		Total         int `json:"total"`          // 阶段总数
		Overdue       int `json:"overdue"`        // 逾期阶段数
		TodayDeadline int `json:"today_deadline"` // 今天截止的阶段数
	} `json:"summary"`
}

// GetTodayData 获取"今日视图"仪表盘数据。
//
// 查询属于活跃事件、状态为 pending/active、且计划日期或截止日期 <= 今天的阶段。
// 每个阶段解析优先级（COALESCE 继承）、获取标签、计算逾期天数。
// 按截止日期升序排列。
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

		tagRows, _ := s.db.Query("SELECT t.name FROM tags t JOIN event_tags et ON t.id=et.tag_id WHERE et.event_id=? AND t.is_deleted=0", ts.EventID)
		if tagRows != nil {
			for tagRows.Next() {
				var name string
				tagRows.Scan(&name)
				ts.Tags = append(ts.Tags, name)
			}
			tagRows.Close()
		}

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

// QuadrantData 包含四象限矩阵（艾森豪威尔矩阵）的仪表盘数据。
//
// 四象限按重要性和紧急性划分：
//   - important_urgent: 立即处理
//   - important_not_urgent: 计划处理
//   - not_important_urgent: 委托他人
//   - not_important_not_urgent: 考虑放弃
type QuadrantData struct {
	Quadrants map[string]QuadrantInfo `json:"quadrants"`
}

// QuadrantInfo 表示单个象限的统计信息。
type QuadrantInfo struct {
	Count   int      `json:"count"`   // 事件数量
	Preview []string `json:"preview"` // 预览事件名称（最多 3 个）
}

// GetQuadrantData 获取四象限矩阵数据。
//
// 查询所有未删除且非终态的事件，按 important/urgent 分配到四个象限。
// 每个象限统计数量并保留最多 3 个事件名称预览。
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

// ProgressEvent 表示单个事件的进度摘要。
//
// 通过 LEFT JOIN 子查询聚合阶段数据，进度 = (已完成+已跳过)/总数 × 100。
// 无阶段时进度为 0。
type ProgressEvent struct {
	EventID         int64  `json:"event_id"`          // 事件 ID
	Name            string `json:"name"`              // 事件名称
	Status          string `json:"status"`            // 事件状态
	Deadline        string `json:"deadline"`          // 截止日期
	TotalStages     int    `json:"total_stages"`      // 阶段总数
	CompletedStages int    `json:"completed_stages"`  // 已完成数
	SkippedStages   int    `json:"skipped_stages"`    // 已跳过数
	ProgressPercent int    `json:"progress_percent"`  // 进度百分比（0-100）
}

// GetProgressData 获取所有非终态事件的进度摘要。
//
// 使用 LEFT JOIN 子查询按 event_id 聚合阶段统计，
// COALESCE 处理无阶段事件的 NULL 值。按截止日期升序排列。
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

// GetScheduledExecuteTime 查询指定定时任务今天最后一次执行的时间戳。
//
// 用于调度器防重复执行：检查该任务今天是否已执行过。
// 未执行过返回空字符串。
func (s *Store) GetScheduledExecuteTime(action string) string {
	today := TodayStr()
	var ts string
	s.db.QueryRow("SELECT COALESCE(MAX(timestamp),'') FROM activity_logs WHERE operation='schedule_execute' AND object_id=? AND timestamp>=?", action, today).Scan(&ts)
	return ts
}

// EnsureDir 确保应用的配置目录和数据目录存在。
// 使用 0700 权限（仅所有者可访问），在应用启动时调用。
func EnsureDir() {
	os.MkdirAll(ConfigDir(), 0700)
	os.MkdirAll(DataDir(), 0700)
}
