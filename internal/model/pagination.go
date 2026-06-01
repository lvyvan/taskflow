package model

// Pagination 请求分页参数。
type Pagination struct {
	Page     int `json:"page"`      // 从 1 开始
	PageSize int `json:"page_size"` // 默认 20，最大 100
}

// PageResult 分页响应包装。
type PageResult struct {
	Data       any `json:"data"`
	Total      int `json:"total"`
	Page       int `json:"page"`
	PageSize   int `json:"page_size"`
	TotalPages int `json:"total_pages"`
}

// Offset 计算 SQL OFFSET 值。
func (p *Pagination) Offset() int {
	return (p.Page - 1) * p.PageSize
}

// IsEmpty 报告是否未指定分页（零值表示不分页，返回全部数据）。
func (p *Pagination) IsEmpty() bool {
	return p.Page == 0 && p.PageSize == 0
}

// Normalize 规范化分页参数，设置默认值和上下限。
func (p *Pagination) Normalize() {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

// NewPageResult 创建分页响应。
func NewPageResult(data any, total, page, pageSize int) PageResult {
	totalPages := total / pageSize
	if total%pageSize > 0 {
		totalPages++
	}
	if total == 0 {
		totalPages = 0
	}
	return PageResult{
		Data:       data,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}
}
