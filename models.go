// Package main 实现 TaskFlow 个人事项管理工具。
// 本文件定义核心数据模型、状态机、校验逻辑、
// 错误类型和应用中使用的工具函数。
package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ErrorCode 表示结构化的应用错误码。
// 其语义与 HTTP 状态码一致，用于 API 响应。
type ErrorCode int

// 应用错误码，用于 API 响应和 CLI 错误处理。
const (
	// ErrValidation (400) 表示输入参数无效。
	ErrValidation ErrorCode = 400

	// ErrNotFound (404) 表示请求的资源不存在或已被删除。
	ErrNotFound ErrorCode = 404

	// ErrConflict (409) 表示状态冲突（如无效转换、重复名称）。
	ErrConflict ErrorCode = 409

	// ErrInternal (500) 表示意外的服务端错误。
	ErrInternal ErrorCode = 500

	// ErrUnavailable (503) 表示守护进程未运行。
	ErrUnavailable ErrorCode = 503
)

// AppError 是带有机器可读代码和人类可读消息的结构化错误。
// 实现 error 接口，用于所有业务逻辑错误。
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// Error 返回错误消息字符串，实现 error 接口。
func (e *AppError) Error() string { return e.Message }

// NewAppError 创建带有给定代码和消息的新 AppError。
func NewAppError(code ErrorCode, msg string) *AppError {
	return &AppError{Code: code, Message: msg}
}

// ValidationErrorf 创建 400 校验错误，消息支持格式化。
func ValidationErrorf(format string, args ...any) *AppError {
	return &AppError{Code: ErrValidation, Message: fmt.Sprintf(format, args...)}
}

// NotFoundf 创建 404 未找到错误，消息支持格式化。
func NotFoundf(format string, args ...any) *AppError {
	return &AppError{Code: ErrNotFound, Message: fmt.Sprintf(format, args...)}
}

// Conflictf 创建 409 冲突错误，消息支持格式化。
func Conflictf(format string, args ...any) *AppError {
	return &AppError{Code: ErrConflict, Message: fmt.Sprintf(format, args...)}
}

// --- 枚举 ---

// EventStatus 表示事件的生命周期状态。
// 有效值：pending、active、paused、awaiting_completion、completed、jumped、abandoned。
type EventStatus string

// 事件状态值，表示事件的完整生命周期。
const (
	// StatusPending 表示事件已创建但 plan_start_date 尚未到达。
	StatusPending EventStatus = "pending"

	// StatusActive 表示事件正在活跃执行中。
	StatusActive EventStatus = "active"

	// StatusPaused 表示事件被用户暂时挂起。
	StatusPaused EventStatus = "paused"

	// StatusAwaitingCompletion 是中间状态：所有阶段已完成或
	// 截止日期已到，等待用户确认完成/放弃/跳转。
	StatusAwaitingCompletion EventStatus = "awaiting_completion"

	// StatusCompleted 是终态：事件成功完成。
	StatusCompleted EventStatus = "completed"

	// StatusJumped 是终态：事件被转化为一个或多个新事件。
	StatusJumped EventStatus = "jumped"

	// StatusAbandoned 是终态：事件被放弃。
	StatusAbandoned EventStatus = "abandoned"
)

// EventType 区分一次性事件和循环事件。
type EventType string

// 事件类型值。
const (
	// TypeOnce 是手动创建阶段的一次性事件。
	TypeOnce EventType = "once"

	// TypeRecurring 是基于日历规则自动生成阶段的循环事件。
	TypeRecurring EventType = "recurring"
)

// Category 按生活领域对事件分类。
type Category string

// 事件分类值。
const (
	CatWork     Category = "work"
	CatStudy    Category = "study"
	CatExercise Category = "exercise"
	CatLife     Category = "life"
)

// ValidCategories 是所有接受的分类值列表。
// 用于 CreateEvent 和 UpdateEvent 的校验。
var ValidCategories = []string{"work", "study", "exercise", "life"}

// StageStatus 表示阶段的生命周期状态。
type StageStatus string

// 阶段状态值。
const (
	// StagePending 表示阶段的 plan_date 尚未到达。
	StagePending StageStatus = "pending"

	// StageActive 表示阶段的 plan_date 已到达且正在执行中。
	StageActive StageStatus = "active"

	// StageCompleted 是终态：阶段成功完成。
	StageCompleted StageStatus = "completed"

	// StageSkipped 是终态：阶段被跳过并附带说明。
	StageSkipped StageStatus = "skipped"
)

// --- 数据模型 ---

// Event 是核心实体，表示用户的任务或目标。
// 拥有生命周期（状态），可包含多个阶段，
// 追踪截止日期、延期、跳转关系和关联文件路径。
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

// Stage 是事件的执行单元。每个阶段有计划日期、
// 可选截止日期，并追踪自己的进展日志和结论文本。
// 对于循环事件，阶段根据日历规则自动生成。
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

// Tag 是用户定义的标签，可与事件关联。
// 标签名在未删除标签中唯一（大小写不敏感）。
type Tag struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	IsDeleted   int    `json:"is_deleted"`
	DeletedAt   string `json:"deleted_at,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// Inbox 是系统生成的通知消息，存储在数据库中。
// 类型包括 "reminder"、"suggestion"、"overdue" 和 "error"。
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

// ActivityLog 是数据修改操作的不可变记录。
// 捕获变更内容、时间和操作者。活动日志不可修改或删除。
type ActivityLog struct {
	ID            int64  `json:"id"`
	Timestamp     string `json:"timestamp"`
	Operation     string `json:"operation"`
	ObjectType    string `json:"object_type"`
	ObjectID      string `json:"object_id,omitempty"`
	ChangeSummary string `json:"change_summary,omitempty"`
	Operator      string `json:"operator"`
}

// --- 状态机 ---

// validTransitions 定义允许的事件状态转换。
// 每个源状态映射到可转换到的目标状态集合。
// 不在此映射中的转换会被拒绝。终态不是此映射的键。
var validTransitions = map[EventStatus]map[EventStatus]bool{
	StatusPending:            {StatusActive: true, StatusAbandoned: true},
	StatusActive:             {StatusPaused: true, StatusAwaitingCompletion: true},
	StatusPaused:             {StatusActive: true, StatusAbandoned: true},
	StatusAwaitingCompletion: {StatusCompleted: true, StatusJumped: true, StatusAbandoned: true, StatusActive: true},
}

// terminalStates 列出最终且不可变更的事件状态。
// 事件一旦到达终态，不再允许任何转换。
var terminalStates = map[EventStatus]bool{
	StatusCompleted: true,
	StatusJumped:    true,
	StatusAbandoned: true,
}

// CanTransition 报告事件是否可以从状态 from 转换为 to。
// 若 from 是终态或该转换不在 validTransitions 中，返回 false。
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

// IsTerminal 报告状态 s 是否为终态（最终状态）。
func IsTerminal(s EventStatus) bool {
	return terminalStates[s]
}

// stageTerminalStates 列出阶段的终态。
var stageTerminalStates = map[StageStatus]bool{
	StageCompleted: true,
	StageSkipped:   true,
}

// IsStageTerminal 报告状态 s 是否为阶段终态。
func IsStageTerminal(s StageStatus) bool {
	return stageTerminalStates[s]
}

// --- 校验 ---

// ValidateCategory 检查 c 是否为有效的事件分类。
// 无效时返回 ValidationError 并列出有效选项。
func ValidateCategory(c string) error {
	for _, v := range ValidCategories {
		if c == v {
			return nil
		}
	}
	return ValidationErrorf("无效的分类: %s，可选值: work, study, exercise, life", c)
}

// ValidateEventType 检查 t 是否为有效的事件类型（"once" 或 "recurring"）。
func ValidateEventType(t string) error {
	if t != string(TypeOnce) && t != string(TypeRecurring) {
		return ValidationErrorf("无效的类型: %s，可选值: once, recurring", t)
	}
	return nil
}

// ValidateEventStatus 检查 s 是否为有效的事件状态字符串。
func ValidateEventStatus(s string) error {
	switch EventStatus(s) {
	case StatusPending, StatusActive, StatusPaused, StatusAwaitingCompletion,
		StatusCompleted, StatusJumped, StatusAbandoned:
		return nil
	}
	return ValidationErrorf("无效的状态: %s", s)
}

// --- 工具函数 ---

// NowStr 返回当前时间格式化为 "YYYY-MM-DD HH:MM:SS"。
// 用于 created_at、updated_at 和活动日志时间戳。
func NowStr() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

// TodayStr 返回今天日期格式化为 "YYYY-MM-DD"。
// 用于截止日期比较、自动激活检查和仪表盘查询。
func TodayStr() string {
	return time.Now().Format("2006-01-02")
}

// FormatLogEntry 用时间戳前缀包装内容：【YYYY-MM-DD HH:MM:SS】内容。
// 用于 progress_log 和 delay_log 条目。
func FormatLogEntry(content string) string {
	return fmt.Sprintf("【%s】%s", NowStr(), content)
}

// ParseJSONStringArray 从 s 解析 JSON 字符串数组。
// s 为空时返回 nil。解析错误时静默返回 nil。
func ParseJSONStringArray(s string) []string {
	if s == "" {
		return nil
	}
	var arr []string
	json.Unmarshal([]byte(s), &arr)
	return arr
}

// ToJSONString 将 v 序列化为紧凑 JSON 字符串。
// 出错时返回空字符串。
func ToJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// PriorityMarker 根据 important/urgent 标记返回显示标记。
//
//	[!!] = 重要 + 紧急（最高优先级）
//	[!-] = 仅重要
//	[-!] = 仅紧急
//	[-]  = 都不是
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

// DaysBetween 计算两个 "YYYY-MM-DD" 日期字符串之间的天数。
// 若任一日期字符串无法解析，返回 0。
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

// IsOverdue 报告给定截止日期是否在今天之前。
// 若截止日期字符串无法解析，返回 false。
func IsOverdue(deadline string) bool {
	t, err := time.Parse("2006-01-02", deadline)
	if err != nil {
		return false
	}
	return t.Before(time.Now().Truncate(24 * time.Hour))
}

// ParseDuration 将 "1d"、"7d"、"30d" 等持续时间字符串解析为天数。
// 仅支持 "Nd" 格式（N 天）。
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

// SanitizeFTSQuery 清理用户输入以便安全用于 SQLite FTS5 MATCH 查询。
// 去除 FTS5 特殊字符（"',():*+-~）并用双引号包裹结果用于字面短语匹配。
// 输入为空或清理后为空时返回空字符串。
func SanitizeFTSQuery(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// 移除可能导致语法错误的 FTS5 特殊字符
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
	// 用双引号包裹用于字面短语匹配
	return fmt.Sprintf(`"%s"`, s)
}
