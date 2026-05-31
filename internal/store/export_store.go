package store

import (
	"encoding/csv"
	"fmt"
	"strings"

	"taskflow/internal/model"
)

// ExportEventsCSV 将事件列表导出为 CSV 字符串。
// 输出为 UTF-8 编码，带 BOM 前缀确保 Excel 兼容。
func (s *Store) ExportEventsCSV(events []model.Event) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "name", "category", "type", "status", "important", "urgent", "deadline", "created_at"})
	for _, e := range events {
		w.Write([]string{
			fmt.Sprintf("%d", e.ID), e.Name, string(e.Category), string(e.Type), string(e.Status),
			fmt.Sprintf("%d", e.Important), fmt.Sprintf("%d", e.Urgent), e.Deadline, e.CreatedAt,
		})
	}
	w.Flush()
	return buf.String(), nil
}

// ExportStagesCSV 将阶段列表导出为 CSV 字符串。
func (s *Store) ExportStagesCSV(stages []model.Stage) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "event_id", "name", "plan_date", "deadline", "status", "conclusion_notes"})
	for _, st := range stages {
		w.Write([]string{
			fmt.Sprintf("%d", st.ID), fmt.Sprintf("%d", st.EventID), st.Name, st.PlanDate, st.Deadline,
			string(st.Status), st.ConclusionNotes,
		})
	}
	w.Flush()
	return buf.String(), nil
}

// ExportLogsCSV 将活动日志列表导出为 CSV 字符串。
func (s *Store) ExportLogsCSV(logs []model.ActivityLog) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "timestamp", "operation", "object_type", "object_id", "change_summary", "operator"})
	for _, l := range logs {
		w.Write([]string{
			fmt.Sprintf("%d", l.ID), l.Timestamp, l.Operation, l.ObjectType, l.ObjectID, l.ChangeSummary, l.Operator,
		})
	}
	w.Flush()
	return buf.String(), nil
}

// ExportTagsCSV 将标签列表导出为 CSV 字符串。
func (s *Store) ExportTagsCSV(tags []model.Tag) (string, error) {
	var buf strings.Builder
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "name", "description", "color", "created_at"})
	for _, t := range tags {
		w.Write([]string{
			fmt.Sprintf("%d", t.ID), t.Name, t.Description, t.Color, t.CreatedAt,
		})
	}
	w.Flush()
	return buf.String(), nil
}
