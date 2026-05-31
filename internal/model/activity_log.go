package model

// ActivityLog 是数据修改操作的不可变记录。
type ActivityLog struct {
	ID            int64  `json:"id"`
	Timestamp     string `json:"timestamp"`
	Operation     string `json:"operation"`
	ObjectType    string `json:"object_type"`
	ObjectID      string `json:"object_id,omitempty"`
	ChangeSummary string `json:"change_summary,omitempty"`
	Operator      string `json:"operator"`
}
