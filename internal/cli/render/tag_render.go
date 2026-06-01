package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/fatih/color"

	"taskflow/internal/model"
)

// TagList 渲染标签列表（垂直卡片布局）。
func TagList(w io.Writer, tags []model.Tag, eventCounts map[int64]int) {
	if len(tags) == 0 {
		fmt.Fprintln(w, "暂无标签")
		return
	}

	for _, tag := range tags {
		count := 0
		if c, ok := eventCounts[tag.ID]; ok {
			count = c
		}

		// Line 1: ID + tag name
		fmt.Fprintf(w, "  #%d  %s\n", tag.ID, tag.Name)

		// Line 2: description + color + event count (only if has extra info)
		hasDesc := tag.Description != ""
		hasColor := tag.Color != ""

		if hasDesc || hasColor {
			parts := []string{}
			if hasDesc {
				parts = append(parts, fmt.Sprintf("描述: %s", tag.Description))
			}
			if hasColor {
				parts = append(parts, fmt.Sprintf("颜色: %s", Sprint(tagColorByName(tag.Color), tag.Color)))
			}
			parts = append(parts, fmt.Sprintf("关联事件: %d", count))
			fmt.Fprintf(w, "  %s\n", strings.Join(parts, "  "))
		} else {
			fmt.Fprintf(w, "  关联事件: %d\n", count)
		}

		fmt.Fprintln(w)
	}

	// 汇总
	fmt.Fprintf(w, "  共 %d 个标签\n", len(tags))
}

// TagDetail 渲染标签详情及关联事件列表（垂直字段布局）。
func TagDetail(w io.Writer, tag *model.Tag, events []model.Event) {
	if tag == nil {
		fmt.Fprintln(w, "标签不存在")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Tag #%d: %s ═══\n", tag.ID, Sprint(headerColor, tag.Name))
	fmt.Fprintln(w)

	// 描述
	if tag.Description != "" {
		fmt.Fprintf(w, "  描述:     %s\n", tag.Description)
	}

	// 颜色
	if tag.Color != "" {
		fmt.Fprintf(w, "  颜色:     %s\n", Sprint(tagColorByName(tag.Color), tag.Color))
	}

	// 创建时间
	fmt.Fprintf(w, "  创建时间: %s\n", tag.CreatedAt)

	// 关联事件数
	fmt.Fprintf(w, "  关联事件: %d\n", len(events))

	fmt.Fprintln(w)

	// 关联事件列表
	if len(events) > 0 {
		fmt.Fprintf(w, "  ─── 关联事件 (%d) ───\n", len(events))
		for _, e := range events {
			statusDisplay := StatusIcon(string(e.Status)) + " " + string(e.Status)
			fmt.Fprintf(w, "    %-12s %s\n", statusDisplay, e.Name)
			fmt.Fprintf(w, "      分类: %s  截止: %s\n", string(e.Category), e.Deadline)
			fmt.Fprintln(w)
		}
	}
}

// tagColorByName 根据颜色名称返回对应的 color 对象。
func tagColorByName(name string) *color.Color {
	switch name {
	case "red":
		return color.New(color.FgRed)
	case "green":
		return color.New(color.FgGreen)
	case "yellow":
		return color.New(color.FgYellow)
	case "blue":
		return color.New(color.FgBlue)
	case "magenta":
		return color.New(color.FgMagenta)
	case "cyan":
		return color.New(color.FgCyan)
	case "white":
		return color.New(color.FgWhite)
	default:
		return color.New(color.FgWhite)
	}
}
