package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"taskflow/internal/config"
	"taskflow/internal/model"
)

// executeAction 按名称派发预定义的调度动作。
//
// 将动作字符串（如 "morning_reminder"、"evening_review"）
// 映射到对应的处理方法。执行后将动作记录到活动日志以供审计。
func (sc *Scheduler) executeAction(action string) {
	now := model.NowStr()
	operator := sc.config.User.Name

	switch action {
	case "morning_reminder":
		sc.doMorningReminder(now, operator)
	case "evening_review":
		sc.doEveningReview(now, operator)
	case "deadline_warning":
		sc.doDeadlineWarning(now, operator)
	case "weekly_review":
		sc.doWeeklyReview(now, operator)
	case "inbox_digest":
		sc.doInboxDigest(now, operator)
	case "overdue_check":
		sc.doOverdueCheck(now, operator)
	default:
		slog.Warn("未知的调度动作", "action", action)
	}

	sc.store.LogActivity("schedule_execute", "action", action, fmt.Sprintf("执行调度动作: %s", action), operator)
}

// doMorningReminder 生成早间待办清单并发送到站内信。
//
// 通过 GetTodayData 获取今日的活跃阶段，然后构建格式化的提醒，
// 列出每个阶段的优先级标记、事件名、阶段名、截止状态（若今日截止）
// 和超期天数（若有）。附加汇总行显示总项数、超期数和今日截止数。
// 结果存储为 "reminder" 类型的站内信。
func (sc *Scheduler) doMorningReminder(now, operator string) {
	today := model.TodayStr()
	data, err := sc.store.GetTodayData()
	if err != nil || len(data.Stages) == 0 {
		return
	}

	content := fmt.Sprintf("早间提醒 (%s):\n", today)
	for _, ts := range data.Stages {
		overdueNote := ""
		if ts.OverdueDays > 0 {
			overdueNote = fmt.Sprintf("（超期%d天）", ts.OverdueDays)
		}
		deadlineNote := ""
		if ts.Deadline == today {
			deadlineNote = "（今日截止）"
		}
		content += fmt.Sprintf("  %s %s - %s%s%s\n", ts.PriorityMark, ts.EventName, ts.StageName, deadlineNote, overdueNote)
	}

	if data.Summary.Overdue > 0 || data.Summary.TodayDeadline > 0 {
		content += fmt.Sprintf("\n共 %d 项待办 | %d 项超期 | %d 项今日截止", data.Summary.Total, data.Summary.Overdue, data.Summary.TodayDeadline)
	}

	sc.store.CreateInbox("reminder", content, nil, nil)
}

// doEveningReview 生成下班前的当日活动汇总并发送到站内信。
//
// 获取今天的活动日志，按操作类型统计：
// "create"（新增）、"status_change"（完成/跳转）和 "update"（更新）。
// 统计结果格式化为简要回顾消息，存储为 "suggestion" 类型的站内信。
func (sc *Scheduler) doEveningReview(now, operator string) {
	today := model.TodayStr()
	logs, _, _ := sc.store.ListActivityLogs(model.LogFilter{From: today, To: today})

	var created, completed, updated int
	for _, l := range logs {
		switch l.Operation {
		case "create":
			created++
		case "status_change":
			completed++
		case "update":
			updated++
		}
	}

	content := fmt.Sprintf("下班前回顾 (%s):\n  今日新增: %d\n  今日状态变更: %d\n  今日更新: %d", today, created, completed, updated)
	sc.store.CreateInbox("suggestion", content, nil, nil)
}

// doDeadlineWarning 检查截止日期在未来 24 小时内的事件和阶段，
// 并为每个发送站内信提醒。
//
// 遍历所有非终态事件，对截止日期在今天和明天之间（含）的事件
// 创建 "reminder" 站内信。同时检查每个事件的非终态阶段
// 是否有即将到来的截止日期，为这些阶段创建单独的提醒。
// 使用 store.HasToday() 去重，避免重复创建相同提醒。
func (sc *Scheduler) doDeadlineWarning(now, operator string) {
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	today := model.TodayStr()

	// 检查截止日期在 24 小时内的事件
	events, _, _ := sc.store.ListEvents(model.EventFilter{})
	for _, e := range events {
		if e.Deadline >= today && e.Deadline <= tomorrow && !model.IsTerminal(e.Status) {
			prefix := fmt.Sprintf("截止预警: 事件「%s」截止日期为 %s", e.Name, e.Deadline)
			if !sc.store.HasToday(prefix, &e.ID, nil) {
				sc.store.CreateInbox("reminder", prefix, &e.ID, nil)
			}
		}
	}

	// 检查截止日期在 24 小时内的阶段
	for _, e := range events {
		if model.IsTerminal(e.Status) {
			continue
		}
		stages, _ := sc.store.ListStages(e.ID)
		for _, st := range stages {
			if st.Deadline != "" && st.Deadline >= today && st.Deadline <= tomorrow && !model.IsStageTerminal(st.Status) {
				prefix := fmt.Sprintf("截止预警: 阶段「%s」(事件 %s) 截止日期为 %s", st.Name, e.Name, st.Deadline)
				if !sc.store.HasToday(prefix, &e.ID, &st.ID) {
					sc.store.CreateInbox("reminder", prefix, &e.ID, &st.ID)
				}
			}
		}
	}
}

// doWeeklyReview 生成每周状态变更汇总并发送到站内信。
//
// 计算本周起始日期（周日），获取该日期以来的所有
// "status_change" 活动日志，根据变更摘要文本统计完成、
// 跳转和放弃的数量。结果存储为 "suggestion" 类型的站内信。
func (sc *Scheduler) doWeeklyReview(now, operator string) {
	weekStart := time.Now().AddDate(0, 0, -int(time.Now().Weekday())).Format("2006-01-02")
	logs, _, _ := sc.store.ListActivityLogs(model.LogFilter{From: weekStart, Operation: "status_change"})

	var completed, jumped, abandoned int
	for _, l := range logs {
		if strings.Contains(l.ChangeSummary, "completed") {
			completed++
		} else if strings.Contains(l.ChangeSummary, "jumped") {
			jumped++
		} else if strings.Contains(l.ChangeSummary, "abandoned") {
			abandoned++
		}
	}

	content := fmt.Sprintf("本周回顾:\n  完成: %d\n  跳转: %d\n  放弃: %d", completed, jumped, abandoned)
	sc.store.CreateInbox("suggestion", content, nil, nil)
}

// doInboxDigest 汇总未读站内信并发送摘要通知。
//
// 列出所有未读站内信。若有未读消息，检查是否已存在
// 包含"未读站内信"的摘要消息以避免产生摘要的摘要循环。
// 若未发现先前的摘要，创建新的 "suggestion" 站内信显示未读数。
func (sc *Scheduler) doInboxDigest(now, operator string) {
	items, _, _ := sc.store.ListInbox("", true, model.Pagination{})
	if len(items) > 0 {
		// 检查是否最近已创建过摘要消息（避免反馈循环）
		for _, item := range items {
			if item.Type == "suggestion" && strings.Contains(item.Content, "未读站内信") {
				return // 已有摘要消息，跳过以避免无限循环
			}
		}
		content := fmt.Sprintf("未读站内信: %d 条", len(items))
		sc.store.CreateInbox("suggestion", content, nil, nil)
	}
}

// doOverdueCheck 检测已超过截止日期但未到达终态的事件，
// 并向站内信发送超期通知。
//
// 遍历所有事件，比较每个事件的截止日期与今天日期。
// 对截止日期已过且非终态的事件，计算超期天数
// 并创建 "overdue" 站内信。
// 使用 store.HasToday() 去重，避免重复创建相同提醒。
func (sc *Scheduler) doOverdueCheck(now, operator string) {
	today := model.TodayStr()
	events, _, _ := sc.store.ListEvents(model.EventFilter{})
	for _, e := range events {
		if e.Deadline < today && !model.IsTerminal(e.Status) {
			overdueDays := model.DaysBetween(e.Deadline, today)
			prefix := fmt.Sprintf("超期提醒: 事件「%s」已超期 %d 天", e.Name, overdueDays)
			if !sc.store.HasToday(prefix, &e.ID, nil) {
				sc.store.CreateInbox("overdue", prefix, &e.ID, nil)
			}
		}
	}
}

// executeCustomAction 运行用户定义的 shell 命令作为调度动作。
//
// 通过 "sh -c" 执行 CustomAction.Command 中指定的命令，
// 工作目录设为 store 的数据目录。应用基于 context 的超时
// （未指定时默认 30 秒）以防止进程失控。
//
// 成功时将动作记录到活动日志。失败时创建 "error" 站内信
// 包含错误详情和命令输出，并记录失败日志。
func (sc *Scheduler) executeCustomAction(ca config.CustomAction) {
	operator := sc.config.User.Name
	timeout := ca.Timeout
	if timeout <= 0 {
		timeout = 30
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", ca.Command)
	cmd.Dir = sc.store.DataDirPath()

	output, err := cmd.CombinedOutput()
	if err != nil {
		content := fmt.Sprintf("自定义动作「%s」执行失败: %v", ca.Name, err)
		if len(output) > 0 {
			content += fmt.Sprintf("\n输出: %s", string(output))
		}
		sc.store.CreateInbox("error", content, nil, nil)
		sc.store.LogActivity("schedule_execute", "action", ca.Name, fmt.Sprintf("自定义动作失败: %s", ca.Name), operator)
		slog.Error("自定义动作执行失败", "name", ca.Name, "error", err)
	} else {
		sc.store.LogActivity("schedule_execute", "action", ca.Name, fmt.Sprintf("自定义动作完成: %s", ca.Name), operator)
	}
}
