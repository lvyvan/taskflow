package model

// EventStatus 表示事件的生命周期状态。
type EventStatus string

const (
	StatusPending            EventStatus = "pending"
	StatusActive             EventStatus = "active"
	StatusPaused             EventStatus = "paused"
	StatusAwaitingCompletion EventStatus = "awaiting_completion"
	StatusCompleted          EventStatus = "completed"
	StatusJumped             EventStatus = "jumped"
	StatusAbandoned          EventStatus = "abandoned"
)

// EventType 区分一次性事件和循环事件。
type EventType string

const (
	TypeOnce      EventType = "once"
	TypeRecurring EventType = "recurring"
)

// Category 按生活领域对事件分类。
type Category string

const (
	CatWork     Category = "work"
	CatStudy    Category = "study"
	CatExercise Category = "exercise"
	CatLife     Category = "life"
)

// ValidCategories 是所有接受的分类值列表。
var ValidCategories = []string{"work", "study", "exercise", "life"}

// Event 是核心实体，表示用户的任务或目标。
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
	Tags             []string    `json:"tags,omitempty"`
	IsDeleted        int         `json:"is_deleted"`
	DeletedAt        string      `json:"deleted_at,omitempty"`
	CreatedAt        string      `json:"created_at"`
	UpdatedAt        string      `json:"updated_at"`
}

// ValidateCategory 检查 c 是否为有效的事件分类。
func ValidateCategory(c string) error {
	for _, v := range ValidCategories {
		if c == v {
			return nil
		}
	}
	return ValidationErrorf("无效的分类: %s，可选值: work, study, exercise, life", c)
}

// ValidateEventType 检查 t 是否为有效的事件类型。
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
