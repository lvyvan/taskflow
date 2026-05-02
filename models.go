// Package main implements TaskFlow, a personal task management tool.
// This file defines the core data models, state machines, validation logic,
// error types, and utility functions used throughout the application.
package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ErrorCode represents a structured application error code.
// It mirrors HTTP status code semantics for API responses.
type ErrorCode int

// Application error codes used in API responses and CLI error handling.
const (
	// ErrValidation (400) indicates invalid input parameters.
	ErrValidation ErrorCode = 400

	// ErrNotFound (404) indicates the requested resource does not exist or is deleted.
	ErrNotFound ErrorCode = 404

	// ErrConflict (409) indicates a state conflict (e.g. invalid transition, duplicate name).
	ErrConflict ErrorCode = 409

	// ErrInternal (500) indicates an unexpected server-side error.
	ErrInternal ErrorCode = 500

	// ErrUnavailable (503) indicates the daemon is not running.
	ErrUnavailable ErrorCode = 503
)

// AppError is a structured error with a machine-readable code and human-readable message.
// It implements the error interface and is used for all business logic errors.
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// Error returns the error message string, implementing the error interface.
func (e *AppError) Error() string { return e.Message }

// NewAppError creates a new AppError with the given code and message.
func NewAppError(code ErrorCode, msg string) *AppError {
	return &AppError{Code: code, Message: msg}
}

// ValidationErrorf creates a 400 validation error with a formatted message.
func ValidationErrorf(format string, args ...any) *AppError {
	return &AppError{Code: ErrValidation, Message: fmt.Sprintf(format, args...)}
}

// NotFoundf creates a 404 not-found error with a formatted message.
func NotFoundf(format string, args ...any) *AppError {
	return &AppError{Code: ErrNotFound, Message: fmt.Sprintf(format, args...)}
}

// Conflictf creates a 409 conflict error with a formatted message.
func Conflictf(format string, args ...any) *AppError {
	return &AppError{Code: ErrConflict, Message: fmt.Sprintf(format, args...)}
}

// --- Enums ---

// EventStatus represents the lifecycle state of an event.
// Valid values: pending, active, paused, awaiting_completion, completed, jumped, abandoned.
type EventStatus string

// Event status values representing the full lifecycle of an event.
const (
	// StatusPending means the event is created but plan_start_date has not arrived.
	StatusPending EventStatus = "pending"

	// StatusActive means the event is being actively worked on.
	StatusActive EventStatus = "active"

	// StatusPaused means the event is temporarily suspended by the user.
	StatusPaused EventStatus = "paused"

	// StatusAwaitingCompletion is an intermediate state: all stages are done or
	// deadline has arrived, waiting for user to confirm completion/abandon/jump.
	StatusAwaitingCompletion EventStatus = "awaiting_completion"

	// StatusCompleted is a terminal state: event is finished successfully.
	StatusCompleted EventStatus = "completed"

	// StatusJumped is a terminal state: event was transformed into one or more new events.
	StatusJumped EventStatus = "jumped"

	// StatusAbandoned is a terminal state: event was given up on.
	StatusAbandoned EventStatus = "abandoned"
)

// EventType distinguishes one-time events from recurring ones.
type EventType string

// Event type values.
const (
	// TypeOnce is a one-time event with manually created stages.
	TypeOnce EventType = "once"

	// TypeRecurring is a recurring event with auto-generated stages based on a calendar rule.
	TypeRecurring EventType = "recurring"
)

// Category classifies events by life domain.
type Category string

// Event category values.
const (
	CatWork     Category = "work"
	CatStudy    Category = "study"
	CatExercise Category = "exercise"
	CatLife     Category = "life"
)

// ValidCategories is the list of all accepted category values.
// Used for validation in CreateEvent and UpdateEvent.
var ValidCategories = []string{"work", "study", "exercise", "life"}

// StageStatus represents the lifecycle state of a stage.
type StageStatus string

// Stage status values.
const (
	// StagePending means the stage's plan_date has not arrived yet.
	StagePending StageStatus = "pending"

	// StageActive means the stage's plan_date has arrived and it is being worked on.
	StageActive StageStatus = "active"

	// StageCompleted is a terminal state: stage finished successfully.
	StageCompleted StageStatus = "completed"

	// StageSkipped is a terminal state: stage was skipped with an explanation.
	StageSkipped StageStatus = "skipped"
)

// --- Models ---

// Event is the core entity representing a user's task or goal.
// It has a lifecycle (status), can contain multiple stages, and tracks
// deadlines, delays, jump relationships, and linked file paths.
type Event struct {
	ID               int64       `json:"id"`
	Name             string      `json:"name"`
	Description      string      `json:"description,omitempty"`
	Category         Category    `json:"category"`
	Type             EventType   `json:"type"`
	PlanStartDate    string      `json:"plan_start_date,omitempty"`
	Deadline         string      `json:"deadline"`
	OriginalDeadline string      `json:"original_deadline,omitempty"`
	DelayCount       int         `json:"delay_count"`
	DelayLog         string      `json:"delay_log,omitempty"`
	CalendarRule     string      `json:"calendar_rule,omitempty"`
	Status           EventStatus `json:"status"`
	ConclusionNotes  string      `json:"conclusion_notes,omitempty"`
	JumpTargets      string      `json:"jump_targets,omitempty"`
	JumpReason       string      `json:"jump_reason,omitempty"`
	LinkedPaths      string      `json:"linked_paths,omitempty"`
	Note             string      `json:"note,omitempty"`
	Important        int         `json:"important"`
	Urgent           int         `json:"urgent"`
	DefaultReminder  string      `json:"default_reminder,omitempty"`
	IsDeleted        int         `json:"is_deleted"`
	DeletedAt        string      `json:"deleted_at,omitempty"`
	CreatedAt        string      `json:"created_at"`
	UpdatedAt        string      `json:"updated_at"`
}

// Stage is the execution unit of an event. Each stage has a planned date,
// optional deadline, and tracks its own progress log and conclusion.
// For recurring events, stages are auto-generated based on the calendar rule.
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

// Tag is a user-defined label that can be associated with events.
// Tag names are unique (case-insensitive) among non-deleted tags.
type Tag struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	IsDeleted   int    `json:"is_deleted"`
	DeletedAt   string `json:"deleted_at,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// Inbox is a system-generated notification message stored in the database.
// Types include "reminder", "suggestion", "overdue", and "error".
type Inbox struct {
	ID             int64  `json:"id"`
	Type           string `json:"type"`
	Content        string `json:"content"`
	RelatedEventID *int64 `json:"related_event_id,omitempty"`
	RelatedStageID *int64 `json:"related_stage_id,omitempty"`
	IsRead         int    `json:"is_read"`
	IsDeleted      int    `json:"is_deleted"`
	DeletedAt      string `json:"deleted_at,omitempty"`
	CreatedAt      string `json:"created_at"`
}

// ActivityLog is an immutable record of a data modification operation.
// It captures what changed, when, and by whom. Activity logs cannot be
// modified or deleted.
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

// validTransitions defines the allowed event status transitions.
// Each source status maps to the set of target statuses it can transition to.
// Transitions not in this map are rejected. Terminal states are not keys here.
var validTransitions = map[EventStatus]map[EventStatus]bool{
	StatusPending:            {StatusActive: true, StatusAbandoned: true},
	StatusActive:             {StatusPaused: true, StatusAwaitingCompletion: true},
	StatusPaused:             {StatusActive: true, StatusAbandoned: true},
	StatusAwaitingCompletion: {StatusCompleted: true, StatusJumped: true, StatusAbandoned: true, StatusActive: true},
}

// terminalStates lists event statuses that are final and cannot be changed.
// Once an event reaches a terminal state, no further transitions are allowed.
var terminalStates = map[EventStatus]bool{
	StatusCompleted: true,
	StatusJumped:    true,
	StatusAbandoned: true,
}

// CanTransition reports whether an event can transition from status 'from' to 'to'.
// It returns false if 'from' is a terminal state or if the transition is not in validTransitions.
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

// IsTerminal reports whether status s is a terminal (final) state.
func IsTerminal(s EventStatus) bool {
	return terminalStates[s]
}

// stageTerminalStates lists stage statuses that are final.
var stageTerminalStates = map[StageStatus]bool{
	StageCompleted: true,
	StageSkipped:   true,
}

// IsStageTerminal reports whether status s is a terminal stage state.
func IsStageTerminal(s StageStatus) bool {
	return stageTerminalStates[s]
}

// --- Validation ---

// ValidateCategory checks if c is a valid event category.
// Returns a ValidationError with valid options if invalid.
func ValidateCategory(c string) error {
	for _, v := range ValidCategories {
		if c == v {
			return nil
		}
	}
	return ValidationErrorf("无效的分类: %s，可选值: work, study, exercise, life", c)
}

// ValidateEventType checks if t is a valid event type ("once" or "recurring").
func ValidateEventType(t string) error {
	if t != string(TypeOnce) && t != string(TypeRecurring) {
		return ValidationErrorf("无效的类型: %s，可选值: once, recurring", t)
	}
	return nil
}

// ValidateEventStatus checks if s is a valid event status string.
func ValidateEventStatus(s string) error {
	switch EventStatus(s) {
	case StatusPending, StatusActive, StatusPaused, StatusAwaitingCompletion,
		StatusCompleted, StatusJumped, StatusAbandoned:
		return nil
	}
	return ValidationErrorf("无效的状态: %s", s)
}

// --- Utility ---

// NowStr returns the current time formatted as "YYYY-MM-DD HH:MM:SS".
// Used for created_at, updated_at, and activity log timestamps.
func NowStr() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

// TodayStr returns today's date formatted as "YYYY-MM-DD".
// Used for deadline comparisons, auto-activation checks, and dashboard queries.
func TodayStr() string {
	return time.Now().Format("2006-01-02")
}

// FormatLogEntry wraps content with a timestamp prefix: "【YYYY-MM-DD HH:MM:SS】content".
// Used for progress_log and delay_log entries.
func FormatLogEntry(content string) string {
	return fmt.Sprintf("【%s】%s", NowStr(), content)
}

// ParseJSONStringArray parses a JSON string array from s.
// Returns nil if s is empty. Silently returns nil on parse errors.
func ParseJSONStringArray(s string) []string {
	if s == "" {
		return nil
	}
	var arr []string
	json.Unmarshal([]byte(s), &arr)
	return arr
}

// ToJSONString marshals v to a compact JSON string.
// Returns empty string on error.
func ToJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// PriorityMarker returns a display marker based on important/urgent flags.
//
//	[!!] = important + urgent (highest priority)
//	[!-] = important only
//	[-!] = urgent only
//	[-]  = neither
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

// DaysBetween calculates the number of days between two "YYYY-MM-DD" date strings.
// Returns 0 if either date string is unparseable.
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

// IsOverdue reports whether the given deadline date is before today.
// Returns false if the deadline string is unparseable.
func IsOverdue(deadline string) bool {
	t, err := time.Parse("2006-01-02", deadline)
	if err != nil {
		return false
	}
	return t.Before(time.Now().Truncate(24 * time.Hour))
}

// ParseDuration parses a duration string like "1d", "7d", "30d" into a number of days.
// Only the "Nd" format (N days) is supported.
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

// SanitizeFTSQuery cleans user input for safe use in SQLite FTS5 MATCH queries.
// It strips FTS5 special characters ("',():*+-~) and wraps the result in double
// quotes for literal phrase matching. Returns empty string if input is empty or
// becomes empty after sanitization.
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
