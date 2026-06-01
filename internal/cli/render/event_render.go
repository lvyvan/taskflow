package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/fatih/color"

	"taskflow/internal/model"
)

// EventList 渲染事件列表（垂直卡片布局）。
func EventList(w io.Writer, events []model.Event, tagMap map[int64][]string) {
	if len(events) == 0 {
		fmt.Fprintln(w, "暂无事件")
		return
	}

	// 状态计数
	statusCount := map[string]int{
		"active":              0,
		"awaiting_completion": 0,
		"pending":             0,
		"paused":              0,
		"completed":           0,
		"jumped":              0,
		"abandoned":           0,
	}
	overdueCount := 0

	for _, e := range events {
		// Line 1: priority marker (colored) + status icon (colored) + status name
		priority := model.PriorityMarker(e.Important, e.Urgent)
		priorityColor := PriorityColor(priority)
		priorityDisplay := Sprint(priorityColor, priority)

		statusDisplay := StatusIcon(string(e.Status)) + " " + string(e.Status)

		fmt.Fprintf(w, "  #%d  %s %s\n", e.ID, priorityDisplay, statusDisplay)

		// Line 2: event name
		fmt.Fprintf(w, "  %s\n", e.Name)

		// Line 3: category + deadline + optional tags + optional overdue
		parts := []string{}
		parts = append(parts, fmt.Sprintf("分类: %s", string(e.Category)))
		if e.Deadline != "" {
			parts = append(parts, fmt.Sprintf("截止: %s", e.Deadline))
		}

		// 标签
		if tagList, ok := tagMap[e.ID]; ok && len(tagList) > 0 {
			parts = append(parts, fmt.Sprintf("标签: %s", strings.Join(tagList, ", ")))
		}

		line3 := "  " + strings.Join(parts, "  ")
		fmt.Fprint(w, line3)

		// 逾期标记（红色，追加在行尾）
		if e.Status != "completed" && e.Status != "jumped" && e.Status != "abandoned" {
			if IsOverdueLocal(e.Deadline) {
				overdueCount++
				fmt.Fprintf(w, "  %s", Sprint(color.New(color.FgRed, color.Bold), fmt.Sprintf("⚠ 超期%d天", OverdueDays(e.Deadline))))
			}
		}
		fmt.Fprintln(w)

		statusCount[string(e.Status)]++

		// 空行分隔
		fmt.Fprintln(w)
	}

	// 汇总行
	summaryParts := []string{}
	for _, s := range []string{"active", "awaiting_completion", "pending", "paused", "completed", "jumped", "abandoned"} {
		if statusCount[s] > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("%s: %d", s, statusCount[s]))
		}
	}
	summaryLine := fmt.Sprintf("  共 %d 个事件 │ %s", len(events), strings.Join(summaryParts, "  "))
	if overdueCount > 0 {
		summaryLine += fmt.Sprintf("  │ 超期: %d", overdueCount)
	}
	fmt.Fprintln(w, summaryLine)
}

// EventDetail 渲染事件详情（垂直字段布局）。
func EventDetail(w io.Writer, e *model.Event, stages []model.Stage, tags []string) {
	if e == nil {
		fmt.Fprintln(w, "事件不存在")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Event #%d: %s ═══\n", e.ID, Sprint(headerColor, e.Name))
	fmt.Fprintln(w)

	// 状态
	fmt.Fprintf(w, "  状态:       %s %s\n", StatusIcon(string(e.Status)), string(e.Status))

	// 优先级
	priority := model.PriorityMarker(e.Important, e.Urgent)
	priorityColor := PriorityColor(priority)
	priorityText := priorityDesc(priority)
	fmt.Fprintf(w, "  优先级:     %s %s\n", Sprint(priorityColor, priority), priorityText)

	// 分类、类型
	fmt.Fprintf(w, "  分类:       %s\n", string(e.Category))
	fmt.Fprintf(w, "  类型:       %s\n", string(e.Type))

	// 截止
	if e.Deadline != "" {
		fmt.Fprintf(w, "  截止:       %s\n", e.Deadline)
	}

	// 计划开始
	if e.PlanStartDate != "" {
		fmt.Fprintf(w, "  计划开始:   %s\n", e.PlanStartDate)
	}

	// 原截止日
	if e.OriginalDeadline != "" {
		fmt.Fprintf(w, "  原截止日:   %s\n", e.OriginalDeadline)
	}

	// 描述（跳过空）
	if e.Description != "" {
		fmt.Fprintf(w, "  描述:       %s\n", e.Description)
	}

	// 备注（跳过空）
	if e.Note != "" {
		fmt.Fprintf(w, "  备注:       %s\n", e.Note)
	}

	// 标签
	if len(tags) > 0 {
		fmt.Fprintf(w, "  标签:       %s\n", strings.Join(tags, ", "))
	}

	fmt.Fprintln(w)

	// 关联路径
	if e.LinkedPaths != "" {
		paths := model.ParseJSONStringArray(e.LinkedPaths)
		if len(paths) > 0 {
			fmt.Fprintln(w, "  关联路径:")
			for _, p := range paths {
				fmt.Fprintf(w, "    · %s\n", p)
			}
			fmt.Fprintln(w)
		}
	}

	// 跳转信息
	if e.Status == "jumped" || e.JumpTargets != "" {
		if e.JumpReason != "" {
			fmt.Fprintf(w, "  跳转原因:   %s\n", e.JumpReason)
		}
		if e.JumpTargets != "" {
			var targets []string
			if err := json.Unmarshal([]byte(e.JumpTargets), &targets); err == nil {
				fmt.Fprintln(w, "  跳转目标:")
				for _, t := range targets {
					fmt.Fprintf(w, "    → %s\n", t)
				}
			} else {
				fmt.Fprintf(w, "  跳转目标:   %s\n", e.JumpTargets)
			}
		}
		fmt.Fprintln(w)
	}

	// 结论
	if e.ConclusionNotes != "" {
		fmt.Fprintf(w, "  结论:       %s\n", e.ConclusionNotes)
		fmt.Fprintln(w)
	}

	// 延期记录
	if e.DelayCount > 0 {
		fmt.Fprintln(w, "  ─── 延期记录 ───")
		fmt.Fprintf(w, "  次数: %d", e.DelayCount)
		if e.OriginalDeadline != "" {
			fmt.Fprintf(w, "  原始截止: %s", e.OriginalDeadline)
		}
		fmt.Fprintln(w)
		if e.DelayLog != "" {
			entries := strings.Split(e.DelayLog, "\n")
			for _, entry := range entries {
				entry = strings.TrimSpace(entry)
				if entry != "" {
					fmt.Fprintf(w, "    · %s\n", entry)
				}
			}
		}
		fmt.Fprintln(w)
	}

	// 阶段进度
	if len(stages) > 0 {
		completed := 0
		skipped := 0
		for _, s := range stages {
			switch s.Status {
			case model.StageCompleted:
				completed++
			case model.StageSkipped:
				skipped++
			}
		}
		total := len(stages)
		percent := 0
		if total > 0 {
			percent = (completed + skipped) * 100 / total
		}

		fmt.Fprintf(w, "  ─── 阶段进度 (%d) ───\n", total)
		fmt.Fprintf(w, "  %s\n", ProgressBar(percent, total, completed, skipped))
		fmt.Fprintln(w)

		for _, s := range stages {
			statusDisplay := StatusIcon(string(s.Status)) + " " + string(s.Status)
			fmt.Fprintf(w, "    %-12s %s\n", statusDisplay, s.Name)
			fmt.Fprintf(w, "      计划: %s", s.PlanDate)
			if s.Deadline != "" {
				fmt.Fprintf(w, "  截止: %s", s.Deadline)
			}
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w)
	}

	// 时间戳
	fmt.Fprintf(w, "  创建: %s  更新: %s\n", e.CreatedAt, e.UpdatedAt)
}

// priorityDesc 返回优先级的中文描述。
func priorityDesc(marker string) string {
	switch marker {
	case "[!!]":
		return "重要+紧急"
	case "[!-]":
		return "重要"
	case "[-!]":
		return "紧急"
	default:
		return "普通"
	}
}
