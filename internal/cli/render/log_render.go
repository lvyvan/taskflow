package render

import (
	"fmt"
	"io"

	"github.com/fatih/color"

	"taskflow/internal/model"
)

// ActivityLogList 渲染活动日志列表（垂直卡片布局）。
func ActivityLogList(w io.Writer, logs []model.ActivityLog) {
	if len(logs) == 0 {
		fmt.Fprintln(w, "暂无活动日志")
		return
	}

	for _, l := range logs {
		// Line 1: operation (colored) + object type + object ID
		opColor := operationColor(l.Operation)
		opDisplay := Sprint(opColor, l.Operation)

		object := l.ObjectType
		if l.ObjectID != "" {
			object += "  #" + l.ObjectID
		}

		fmt.Fprintf(w, "  [Log #%d]  %-12s %s\n", l.ID, opDisplay, object)

		// Line 2: change summary
		if l.ChangeSummary != "" {
			fmt.Fprintf(w, "  %s\n", l.ChangeSummary)
		}

		// Line 3: timestamp + operator
		fmt.Fprintf(w, "  %s  by %s\n", l.Timestamp, l.Operator)

		fmt.Fprintln(w)
	}

	// 汇总
	fmt.Fprintf(w, "  共 %d 条日志\n", len(logs))
}

// ActivityLogDetail 渲染单条活动日志详情（垂直字段布局）。
func ActivityLogDetail(w io.Writer, log *model.ActivityLog) {
	if log == nil {
		fmt.Fprintln(w, "日志不存在")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Log #%s ═══\n", Sprint(headerColor, fmt.Sprintf("%d", log.ID)))
	fmt.Fprintln(w)

	// 时间
	fmt.Fprintf(w, "  时间:   %s\n", log.Timestamp)

	// 操作
	fmt.Fprintf(w, "  操作:   %s\n", Sprint(operationColor(log.Operation), log.Operation))

	// 对象
	object := log.ObjectType
	if log.ObjectID != "" {
		object += "#" + log.ObjectID
	}
	fmt.Fprintf(w, "  对象:   %s\n", object)

	// 操作者
	fmt.Fprintf(w, "  操作者: %s\n", log.Operator)

	fmt.Fprintln(w)

	// 变更摘要
	if log.ChangeSummary != "" {
		fmt.Fprintf(w, "  变更摘要:\n")
		fmt.Fprintf(w, "    %s\n", log.ChangeSummary)
	}
}

// operationColor 根据操作类型返回对应颜色。
func operationColor(op string) *color.Color {
	switch op {
	case "create":
		return color.New(color.FgGreen)
	case "update":
		return color.New(color.FgYellow)
	case "delete", "abandon":
		return color.New(color.FgRed)
	case "transition":
		return color.New(color.FgCyan)
	case "delay":
		return color.New(color.FgMagenta)
	default:
		return color.New(color.FgWhite)
	}
}
