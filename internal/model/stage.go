package model

// StageStatus 表示阶段的生命周期状态。
type StageStatus string

const (
	StagePending   StageStatus = "pending"
	StageActive    StageStatus = "active"
	StageCompleted StageStatus = "completed"
	StageSkipped   StageStatus = "skipped"
)

// Stage 是事件的执行单元。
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
