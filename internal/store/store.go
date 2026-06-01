// Package store 是 TaskFlow 的数据访问层（DAL），封装了所有与 SQLite 数据库的交互逻辑。
//
// 包括事件生命周期管理、阶段追踪、标签分类、收件箱通知、活动审计、数据导出和仪表盘聚合。
//
// 技术特性：
//   - SQLite WAL 模式 + 5000ms 忙等待超时，优化并发读写
//   - FTS5 全文搜索，支持事件名称和描述的模糊匹配
//   - 全操作审计日志，所有变更记录到 activity_logs 表
//   - 软删除策略，数据不物理删除，便于恢复和审计
package store

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	cron "github.com/robfig/cron/v3"
	_ "modernc.org/sqlite"

	"taskflow/internal/model"
)

// Store 是数据存储的核心结构体，封装了数据库连接和数据目录路径。
type Store struct {
	db      *sql.DB
	dataDir string
}

// DataDir 返回存储 SQLite 数据库的数据目录路径。
func DataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".astraxis", "taskflow", "data")
}

// DataDirPath 返回此 Store 实例使用的数据目录路径。
func (s *Store) DataDirPath() string { return s.dataDir }

// DB 返回底层数据库连接，供调度器的截止日期检查器执行直接 SQL 查询。
func (s *Store) DB() *sql.DB { return s.db }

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

	dbPath := filepath.Join(dir, "data.db")
	db, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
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

// NewStoreWithPath 使用指定的数据库文件路径创建 Store（供测试使用）。
func NewStoreWithPath(dbPath string) (*Store, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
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

// --- 数据库 Schema 与迁移 ---

// migrate 执行数据库 schema 迁移，幂等创建所有表、索引、FTS5 虚拟表和触发器。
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
		// 复合索引：优化调度器的截止日期检查查询
		`CREATE INDEX IF NOT EXISTS idx_stages_pending_plan ON stages(is_deleted, status, plan_date)`,
		`CREATE INDEX IF NOT EXISTS idx_events_active_deadline ON events(is_deleted, status, deadline)`,
	}
	for _, idx := range indexes {
		if _, err := s.db.Exec(idx); err != nil {
			return err
		}
	}

	_, err = s.db.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS events_fts USING fts5(name, description, content='events', content_rowid='id')`)
	if err != nil {
		return err
	}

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
		if _, err := s.db.Exec(trg); err != nil {
			slog.Warn("创建 FTS5 触发器失败（非致命）", "error", err)
		}
	}

	var ver int
	s.db.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_version").Scan(&ver)
	if ver == 0 {
		s.db.Exec("INSERT INTO schema_version(version, applied_at) VALUES(1, ?)", model.NowStr())
	}

	return nil
}

// --- Cron 调度辅助函数 ---

// nextCronDate 计算给定 cron 规则在 afterDate 之后的下一个执行日期。
func nextCronDate(rule, afterDate string) string {
	if afterDate == "" {
		afterDate = model.TodayStr()
	}

	t, err := time.Parse("2006-01-02", afterDate)
	if err != nil {
		return ""
	}

	if rule == "monthly:last" {
		return nextMonthlyLast(t)
	}

	cronExpr := calendarRuleToCron(rule)
	if cronExpr == "" {
		return ""
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(cronExpr)
	if err != nil {
		return ""
	}

	next := schedule.Next(t)
	return next.Format("2006-01-02")
}

// calendarRuleToCron 将预设日历规则转换为标准 cron 表达式。
func calendarRuleToCron(rule string) string {
	presets := map[string]string{
		"daily":         "0 0 * * *",
		"weekdays":      "0 0 * * 1-5",
		"weekends":      "0 0 * * 0,6",
		"mon":           "0 0 * * 1",
		"tue":           "0 0 * * 2",
		"wed":           "0 0 * * 3",
		"thu":           "0 0 * * 4",
		"fri":           "0 0 * * 5",
		"sat":           "0 0 * * 6",
		"sun":           "0 0 * * 0",
		"monthly:first": "0 0 1 * *",
		"monthly:15":    "0 0 15 * *",
		"quarterly":     "0 0 1 1,4,7,10 *",
		"yearly":        "0 0 1 1 *",
		"biweekly":      "0 0 1,15 * *",
	}

	if v, ok := presets[rule]; ok {
		return v
	}

	if _, err := cron.ParseStandard(rule); err == nil {
		return rule
	}

	return ""
}

// nextMonthlyLast 查找给定日期之后的下一个每月最后一天。
func nextMonthlyLast(after time.Time) string {
	year, month, _ := after.Date()
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local)
	if lastDay.After(after) {
		return lastDay.Format("2006-01-02")
	}
	lastDay = time.Date(year, month+2, 0, 0, 0, 0, 0, time.Local)
	return lastDay.Format("2006-01-02")
}
