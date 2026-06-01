package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/fatih/color"

	"taskflow/internal/model"
	"taskflow/internal/store"
)

// TodayView 渲染今日视图（垂直卡片布局）。
func TodayView(w io.Writer, data *store.TodayData) {
	if data == nil {
		fmt.Fprintln(w, "无今日数据")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	weekday := data.Weekday
	fmt.Fprintf(w, "═══ 今日视图: %s (%s) ═══\n", Sprint(headerColor, data.Date), weekday)
	fmt.Fprintln(w)

	if len(data.Stages) == 0 {
		fmt.Fprintln(w, "今天没有待办事项，好好休息！")
		return
	}

	for _, item := range data.Stages {
		// Line 1: priority marker + status icon
		priority := item.PriorityMark
		if priority == "" {
			imp := 0
			urg := 0
			if item.Important {
				imp = 1
			}
			if item.Urgent {
				urg = 1
			}
			priority = model.PriorityMarker(imp, urg)
		}
		priorityColor := PriorityColor(priority)
		priorityDisplay := Sprint(priorityColor, priority)

		fmt.Fprintf(w, "  #%d  %s ▶ active\n", item.StageID, priorityDisplay)

		// Line 2: event name + event ID
		fmt.Fprintf(w, "  %s  (Event #%d)\n", item.EventName, item.EventID)

		// Line 3: stage name + deadline + optional overdue
		parts := []string{}
		if item.StageName != "" {
			parts = append(parts, fmt.Sprintf("阶段: %s", item.StageName))
		}
		if item.Deadline != "" {
			parts = append(parts, fmt.Sprintf("截止: %s", item.Deadline))
		}

		fmt.Fprintf(w, "  %s", strings.Join(parts, "  "))

		// 逾期标记
		if item.OverdueDays > 0 {
			fmt.Fprintf(w, "  %s", Sprint(color.New(color.FgRed, color.Bold), fmt.Sprintf("⚠ 超期%d天", item.OverdueDays)))
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w)
	}

	// 汇总
	summaryParts := []string{}
	summaryParts = append(summaryParts, fmt.Sprintf("待办: %d", data.Summary.Total))
	if data.Summary.TodayDeadline > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("今日截止: %d", data.Summary.TodayDeadline))
	}
	if data.Summary.Overdue > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("超期: %d", data.Summary.Overdue))
	}
	fmt.Fprintf(w, "  共 %d 个 │ %s\n", data.Summary.Total, strings.Join(summaryParts, "  │ "))
}
