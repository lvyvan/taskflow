package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ErrorCode represents application error codes.
type ErrorCode int

const (
	ErrValidation  ErrorCode = 400
	ErrNotFound    ErrorCode = 404
	ErrConflict    ErrorCode = 409
	ErrInternal    ErrorCode = 500
	ErrUnavailable ErrorCode = 503
)

// AppError is a structured application error.
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e *AppError) Error() string { return e.Message }

func NewAppError(code ErrorCode, msg string) *AppError {
	return &AppError{Code: code, Message: msg}
}

func ValidationErrorf(format string, args ...any) *AppError {
	return &AppError{Code: ErrValidation, Message: fmt.Sprintf(format, args...)}
}

func NotFoundf(format string, args ...any) *AppError {
	return &AppError{Code: ErrNotFound, Message: fmt.Sprintf(format, args...)}
}

func Conflictf(format string, args ...any) *AppError {
	return &AppError{Code: ErrConflict, Message: fmt.Sprintf(format, args...)}
}

// --- Enums ---

type EventStatus string

const (
	StatusPending              EventStatus = "pending"
	StatusActive               EventStatus = "active"
	StatusPaused               EventStatus = "paused"
	StatusAwaitingCompletion   EventStatus = "awaiting_completion"
	StatusCompleted            EventStatus = "completed"
	StatusJumped               EventStatus = "jumped"
	StatusAbandoned            EventStatus = "abandoned"
)

type EventType string

const (
	TypeOnce     EventType = "once"
	TypeRecurring EventType = "recurring"
)

type Category string

const (
	CatWork     Category = "work"
	CatStudy    Category = "study"
	CatExercise Category = "exercise"
	CatLife     Category = "life"
)

var ValidCategories = []string{"work", "study", "exercise", "life"}

type StageStatus string

const (
	StagePending   StageStatus = "pending"
	StageActive    StageStatus = "active"
	StageCompleted StageStatus = "completed"
	StageSkipped   StageStatus = "skipped"
)

// --- Models ---

type Event struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Description      string     `json:"description,omitempty"`
	Category         Category   `json:"category"`
	Type             EventType  `json:"type"`
	PlanStartDate    string     `json:"plan_start_date,omitempty"`
	Deadline         string     `json:"deadline"`
	OriginalDeadline string     `json:"original_deadline,omitempty"`
	DelayCount       int        `json:"delay_count"`
	DelayLog         string     `json:"delay_log,omitempty"`
	CalendarRule     string     `json:"calendar_rule,omitempty"`
	Status           EventStatus `json:"status"`
	ConclusionNotes  string     `json:"conclusion_notes,omitempty"`
	JumpTargets      string     `json:"jump_targets,omitempty"`
	JumpReason       string     `json:"jump_reason,omitempty"`
	LinkedPaths      string     `json:"linked_paths,omitempty"`
	Note             string     `json:"note,omitempty"`
	Important        int        `json:"important"`
	Urgent           int        `json:"urgent"`
	DefaultReminder  string     `json:"default_reminder,omitempty"`
	IsDeleted        int        `json:"is_deleted"`
	DeletedAt        string     `json:"deleted_at,omitempty"`
	CreatedAt        string     `json:"created_at"`
	UpdatedAt        string     `json:"updated_at"`
}

type Stage struct {
	ID              int64       `json:"id"`
	EventID         int64       `json:"event_id"`
	Name            string      `json:"name,omitempty"`
	Description     string      `json:"description,omitempty"`
	PlanDate        string      `json:"plan_date"`
	Deadline        string      `json:"deadline,omitempty"`
	Status          StageStatus `json:"status"`
	ConclusionNotes string      `json:"conclusion_notes,omitempty"`
	ProgressLog     string      `json:"progress_log,omitempty"`
	Reminder        string      `json:"reminder,omitempty"`
	Important       *int        `json:"important,omitempty"`
	Urgent          *int        `json:"urgent,omitempty"`
	IsDeleted       int         `json:"is_deleted"`
	DeletedAt       string      `json:"deleted_at,omitempty"`
	CreatedAt       string      `json:"created_at"`
	UpdatedAt       string      `json:"updated_at"`
}

type Tag struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	IsDeleted   int    `json:"is_deleted"`
	DeletedAt   string `json:"deleted_at,omitempty"`
	CreatedAt   string `json:"created_at"`
}

type Inbox struct {
	ID              int64  `json:"id"`
	Type            string `json:"type"`
	Content         string `json:"content"`
	RelatedEventID  *int64 `json:"related_event_id,omitempty"`
	RelatedStageID  *int64 `json:"related_stage_id,omitempty"`
	IsRead          int    `json:"is_read"`
	IsDeleted       int    `json:"is_deleted"`
	DeletedAt       string `json:"deleted_at,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type ActivityLog struct {
	ID            int64  `json:"id"`
	Timestamp     string `json:"timestamp"`
	Operation     string `json:"operation"`
	ObjectType    string `json:"object_type"`
	ObjectID      string `json:"object_id,omitempty"`
	ChangeSummary string `json:"change_summary,omitempty"`
	Operator      string `json:"operator"`
}

// --- State Machine ---

// validTransitions defines allowed event status transitions.
var validTransitions = map[EventStatus]map[EventStatus]bool{
	StatusPending:            {StatusActive: true, StatusAbandoned: true},
	StatusActive:             {StatusPaused: true, StatusAwaitingCompletion: true},
	StatusPaused:             {StatusActive: true, StatusAbandoned: true},
	StatusAwaitingCompletion: {StatusCompleted: true, StatusJumped: true, StatusAbandoned: true, StatusActive: true},
}

// Terminal states that cannot be changed.
var terminalStates = map[EventStatus]bool{
	StatusCompleted: true,
	StatusJumped:    true,
	StatusAbandoned: true,
}

// CanTransition checks if an event status transition is valid.
func CanTransition(from, to EventStatus) bool {
	if terminalStates[from] {
		return false
	}
	targets, ok := validTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

// IsTerminal checks if a status is terminal.
func IsTerminal(s EventStatus) bool {
	return terminalStates[s]
}

// Stage terminal states.
var stageTerminalStates = map[StageStatus]bool{
	StageCompleted: true,
	StageSkipped:   true,
}

func IsStageTerminal(s StageStatus) bool {
	return stageTerminalStates[s]
}

// --- Validation ---

func ValidateCategory(c string) error {
	for _, v := range ValidCategories {
		if c == v {
			return nil
		}
	}
	return ValidationErrorf("无效的分类: %s，可选值: work, study, exercise, life", c)
}

func ValidateEventType(t string) error {
	if t != string(TypeOnce) && t != string(TypeRecurring) {
		return ValidationErrorf("无效的类型: %s，可选值: once, recurring", t)
	}
	return nil
}

func ValidateEventStatus(s string) error {
	switch EventStatus(s) {
	case StatusPending, StatusActive, StatusPaused, StatusAwaitingCompletion,
		StatusCompleted, StatusJumped, StatusAbandoned:
		return nil
	}
	return ValidationErrorf("无效的状态: %s", s)
}

// --- Utility ---

func NowStr() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func TodayStr() string {
	return time.Now().Format("2006-01-02")
}

func FormatLogEntry(content string) string {
	return fmt.Sprintf("【%s】%s", NowStr(), content)
}

func ParseJSONStringArray(s string) []string {
	if s == "" {
		return nil
	}
	var arr []string
	json.Unmarshal([]byte(s), &arr)
	return arr
}

func ToJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// PriorityMarker returns the priority marker for display.
func PriorityMarker(important, urgent int) string {
	if important == 1 && urgent == 1 {
		return "[!!]"
	}
	if important == 1 && urgent == 0 {
		return "[!-]"
	}
	if important == 0 && urgent == 1 {
		return "[-!]"
	}
	return "[-]"
}

// DaysBetween calculates days between two date strings.
func DaysBetween(a, b string) int {
	ta, err := time.Parse("2006-01-02", a)
	if err != nil {
		return 0
	}
	tb, err := time.Parse("2006-01-02", b)
	if err != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// IsOverdue checks if a deadline is past today.
func IsOverdue(deadline string) bool {
	t, err := time.Parse("2006-01-02", deadline)
	if err != nil {
		return false
	}
	return t.Before(time.Now().Truncate(24 * time.Hour))
}

// ParseDuration parses duration strings like "1d", "7d", "30d".
func ParseDuration(s string) (int, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		var d int
		_, err := fmt.Sscanf(s, "%dd", &d)
		if err != nil {
			return 0, fmt.Errorf("invalid duration: %s", s)
		}
		return d, nil
	}
	return 0, fmt.Errorf("invalid duration format: %s (expected Nd, e.g. 7d)", s)
}

// SanitizeFTSQuery cleans user input for SQLite FTS5 MATCH queries.
// Removes special FTS operators and wraps in quotes for safe literal matching.
func SanitizeFTSQuery(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Remove FTS5 special characters that could cause syntax errors
	replacer := strings.NewReplacer(
		"\"", "",
		"'", "",
		"(", "",
		")", "",
		"*", "",
		":", "",
		"+", "",
		"-", "",
		"~", "",
	)
	s = replacer.Replace(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Wrap in double quotes for literal phrase matching
	return fmt.Sprintf(`"%s"`, s)
}
