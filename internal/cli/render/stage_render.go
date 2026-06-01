package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/fatih/color"

	"taskflow/internal/model"
)

// StageList 渲染阶段列表（垂直卡片布局）。
func StageList(w io.Writer, eventID string, eventName string, stages []model.Stage) {
	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Event #%s 的阶段: %s ═══\n", eventID, Sprint(headerColor, eventName))
	fmt.Fprintln(w)

	if len(stages) == 0 {
		fmt.Fprintln(w, "暂无阶段")
		return
	}

	// 计算进度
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

	// 进度条
	fmt.Fprintf(w, "  %s\n", ProgressBar(percent, total, completed, skipped))
	fmt.Fprintln(w)

	// 阶段卡片
	for _, s := range stages {
		statusDisplay := StatusIcon(string(s.Status)) + " " + string(s.Status)
		fmt.Fprintf(w, "  #%d  %-12s %s\n", s.ID, statusDisplay, s.Name)

		// Line 2: 计划日期 + 截止日期 + 日志数
		logCount := 0
		if s.ProgressLog != "" {
			logCount = len(strings.Split(s.ProgressLog, "\n"))
		}
		fmt.Fprintf(w, "    计划: %s", s.PlanDate)
		if s.Deadline != "" {
			fmt.Fprintf(w, "  截止: %s", s.Deadline)
		}
		fmt.Fprintf(w, "  日志: %d条\n", logCount)
		fmt.Fprintln(w)
	}

	// 汇总
	pendingCount := 0
	activeCount := 0
	for _, s := range stages {
		switch s.Status {
		case model.StagePending:
			pendingCount++
		case model.StageActive:
			activeCount++
		}
	}
	summary := fmt.Sprintf("  共 %d 个 │ 已完成: %d │ 已跳过: %d │ 进行中: %d │ 待处理: %d",
		total, completed, skipped, activeCount, pendingCount)
	fmt.Fprintln(w, Sprint(color.New(color.FgHiBlack), summary))
}

// StageDetail 渲染阶段详情（垂直字段布局）。
func StageDetail(w io.Writer, s *model.Stage) {
	if s == nil {
		fmt.Fprintln(w, "阶段不存在")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ Stage #%d: %s ═══\n", s.ID, Sprint(headerColor, s.Name))
	fmt.Fprintln(w)

	// 状态
	fmt.Fprintf(w, "  状态:     %s %s\n", StatusIcon(string(s.Status)), string(s.Status))

	// 优先级
	if s.Important != nil && s.Urgent != nil {
		priority := model.PriorityMarker(*s.Important, *s.Urgent)
		fmt.Fprintf(w, "  优先级:   %s %s\n", Sprint(PriorityColor(priority), priority), priorityDesc(priority))
	} else if s.Important != nil {
		priority := model.PriorityMarker(*s.Important, 0)
		fmt.Fprintf(w, "  优先级:   %s %s\n", Sprint(PriorityColor(priority), priority), priorityDesc(priority))
	} else if s.Urgent != nil {
		priority := model.PriorityMarker(0, *s.Urgent)
		fmt.Fprintf(w, "  优先级:   %s %s\n", Sprint(PriorityColor(priority), priority), priorityDesc(priority))
	}

	// 计划日期
	fmt.Fprintf(w, "  计划日期: %s\n", s.PlanDate)

	// 截止日期
	if s.Deadline != "" {
		fmt.Fprintf(w, "  截止日期: %s\n", s.Deadline)
	}

	// 描述
	if s.Description != "" {
		fmt.Fprintf(w, "  描述:     %s\n", s.Description)
	}

	// 提醒
	if s.Reminder != "" {
		fmt.Fprintf(w, "  提醒:     %s\n", s.Reminder)
	}

	fmt.Fprintln(w)

	// 结论
	if s.ConclusionNotes != "" {
		fmt.Fprintf(w, "  结论:     %s\n", s.ConclusionNotes)
		fmt.Fprintln(w)
	}

	// 进度日志
	if s.ProgressLog != "" {
		fmt.Fprintln(w, "  ─── 进度日志 ───")
		entries := strings.Split(s.ProgressLog, "\n")
		for i, entry := range entries {
			entry = strings.TrimSpace(entry)
			if entry != "" {
				fmt.Fprintf(w, "    %d. %s\n", i+1, entry)
			}
		}
		fmt.Fprintln(w)
	}

	// 时间戳
	fmt.Fprintf(w, "  创建: %s  更新: %s\n", s.CreatedAt, s.UpdatedAt)
}
