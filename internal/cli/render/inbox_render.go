package render

import (
	"fmt"
	"io"

	"github.com/fatih/color"

	"taskflow/internal/model"
)

// InboxList 渲染收件箱列表（垂直卡片布局）。
func InboxList(w io.Writer, items []model.Inbox) {
	if len(items) == 0 {
		fmt.Fprintln(w, "收件箱为空")
		return
	}

	unreadCount := 0
	for _, item := range items {
		// Line 1: read status icon + type
		if item.IsRead == 0 {
			fmt.Fprintf(w, "  #%d  %s %s\n", item.ID, Sprint(color.New(color.FgYellow, color.Bold), "● 未读"), item.Type)
		} else {
			fmt.Fprintf(w, "  #%d  %s %s\n", item.ID, Sprint(color.New(color.FgHiBlack), "○ 已读"), item.Type)
		}

		// Line 2: content (no truncation)
		fmt.Fprintf(w, "  %s\n", item.Content)

		// Line 3: timestamp
		fmt.Fprintf(w, "  %s\n", item.CreatedAt)

		fmt.Fprintln(w)

		if item.IsRead == 0 {
			unreadCount++
		}
	}

	// 汇总
	summaryLine := fmt.Sprintf("  共 %d 条", len(items))
	if unreadCount > 0 {
		summaryLine += fmt.Sprintf(" │ %s", Sprint(color.New(color.FgYellow, color.Bold), fmt.Sprintf("未读: %d", unreadCount)))
	}
	fmt.Fprintln(w, summaryLine)
}

// InboxDetail 渲染单条收件箱消息详情（垂直字段布局）。
func InboxDetail(w io.Writer, item *model.Inbox) {
	if item == nil {
		fmt.Fprintln(w, "消息不存在")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Inbox #%s ═══\n", Sprint(headerColor, fmt.Sprintf("%d", item.ID)))
	fmt.Fprintln(w)

	// 状态
	if item.IsRead == 0 {
		fmt.Fprintf(w, "  状态:     %s\n", Sprint(color.New(color.FgYellow, color.Bold), "● 未读"))
	} else {
		fmt.Fprintf(w, "  状态:     %s\n", Sprint(color.New(color.FgHiBlack), "○ 已读"))
	}

	// 类型
	fmt.Fprintf(w, "  类型:     %s\n", item.Type)

	// 时间
	fmt.Fprintf(w, "  时间:     %s\n", item.CreatedAt)

	// 关联事件
	if item.RelatedEventID != nil {
		fmt.Fprintf(w, "  关联事件: #%d\n", *item.RelatedEventID)
	}

	// 关联阶段
	if item.RelatedStageID != nil {
		fmt.Fprintf(w, "  关联阶段: #%d\n", *item.RelatedStageID)
	}

	fmt.Fprintln(w)

	// 内容
	fmt.Fprintf(w, "  内容:\n")
	fmt.Fprintf(w, "    %s\n", item.Content)
}
