package model

// Inbox 是系统生成的通知消息。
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
