package model

// EventFilter 定义事件列表查询的过滤条件。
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
	Pagination   Pagination
}

// LogFilter 定义活动日志查询的过滤条件。
type LogFilter struct {
	Operation  string
	ObjectType string
	ObjectID   string
	From       string
	To         string
	Pagination Pagination
}
