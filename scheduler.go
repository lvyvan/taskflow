// Package main 实现项目管理应用。
//
// scheduler.go 提供基于 cron 的调度引擎，支撑以下功能：
//   - 周期性提醒（早间待办、截止预警）
//   - 回顾报告生成（下班前回顾、每周回顾）
//   - 站内信汇总和超期检测
//   - 事件和阶段的自动状态推进
//   - 自定义 shell 命令按计划执行
//
// 所有调度动作通过 Config 配置，在 Start() 时注册到
// robfig/cron 引擎。调度器还运行每分钟一次的截止日期检查器，
// 自动激活待开始的阶段/事件，并在适当时将活跃事件转为 awaiting_completion。
package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduler 使用 cron 引擎管理调度动作。
//
// 持有数据 Store、应用 Config 的引用，
// 以及一个 robfig/cron.Cron 实例，用于在配置的时间
// 派发注册的函数。stopCh 通道用于通知优雅关闭。
type Scheduler struct {
	// cron 是底层的 robfig/cron 引擎。
	cron *cron.Cron

	// store 提供持久化数据层的访问（事件、阶段、
	// 站内信、活动日志等）。
	store *Store

	// config 持有应用配置，包括调度动作列表、
	// 自定义动作和时间别名。
	config *Config

	// stopCh 在调度器完全停止后关闭。
	stopCh chan struct{}
}

// NewScheduler 使用给定的 Store 和 Config 创建新的 Scheduler。
//
// 初始化一个空的 robfig/cron.Cron 实例（禁用秒级精度——
// 使用标准 5 字段 cron 表达式）和一个用于优雅关闭通知的停止通道。
func NewScheduler(store *Store, config *Config) *Scheduler {
	return &Scheduler{
		cron:   cron.New(),
		store:  store,
		config: config,
		stopCh: make(chan struct{}),
	}
}

// Start 启动调度器，注册所有配置的动作并启动 cron 引擎。步骤如下：
//
//  1. 遍历 Config.ScheduledActions，解析每个动作的时间
//     （将 "HH:MM" 别名转为 cron 表达式），注册对应的预定义动作
//     （如 morning_reminder、evening_review）。
//
//  2. 遍历 Config.CustomActions，解析其 cron 表达式
//     （直接来自 Cron 字段或通过 TimeAlias），注册每个
//     shell 命令的执行。
//
//  3. 注册每分钟一次的截止日期检查器（"* * * * *"），
//     调用 checkDeadlines 自动激活阶段/事件，并在适当时
//     将活跃事件转为 awaiting_completion。
//
//  4. 启动底层 cron 引擎，开始在计划时间派发注册的函数。
func (sc *Scheduler) Start() {
	// 注册所有调度动作
	for _, sa := range sc.config.ScheduledActions {
		schedule, err := sc.config.GetScheduledActionTime(sa)
		if err != nil {
			continue
		}
		action := sa.Action
		// 若需要，将时间别名（HH:MM）转为 cron 表达式
		cronExpr := schedule
		if len(schedule) == 5 && schedule[2] == ':' {
			cronExpr = TimeAliasToCron(schedule)
		}
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			continue
		}
		sc.cron.AddFunc(cronExpr, func() {
			sc.executeAction(action)
		})
	}

	// 注册自定义动作
	for _, ca := range sc.config.CustomActions {
		cronExpr := ""
		if ca.Cron != "" {
			cronExpr = ca.Cron
		} else if ca.TimeAlias != "" {
			t, err := sc.config.ResolveTimeAlias(ca.TimeAlias)
			if err == nil {
				cronExpr = TimeAliasToCron(t)
			}
		}
		if cronExpr == "" {
			continue
		}
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			continue
		}
		action := ca
		sc.cron.AddFunc(cronExpr, func() {
			sc.executeCustomAction(action)
		})
	}

	// 每分钟检查截止日期
	sc.cron.AddFunc("* * * * *", func() {
		sc.checkDeadlines()
	})

	sc.cron.Start()
}

// Stop 优雅停止调度器。停止底层 cron 引擎，
// 等待所有当前运行的任务完成，然后关闭 stopCh
// 通知关闭已完成。
func (sc *Scheduler) Stop() {
	ctx := sc.cron.Stop()
	<-ctx.Done()
	close(sc.stopCh)
}

// executeAction 按名称派发预定义的调度动作。
//
// 将动作字符串（如 "morning_reminder"、"evening_review"）
// 映射到对应的处理方法。执行后将动作记录到活动日志以供审计。
func (sc *Scheduler) executeAction(action string) {
	now := NowStr()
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
	today := TodayStr()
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
	today := TodayStr()
	// 获取今天的活动日志
	logs, _ := sc.store.ListActivityLogs(LogFilter{From: today, To: today})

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
func (sc *Scheduler) doDeadlineWarning(now, operator string) {
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	today := TodayStr()

	// 检查截止日期在 24 小时内的事件
	events, _ := sc.store.ListEvents(EventFilter{})
	for _, e := range events {
		if e.Deadline >= today && e.Deadline <= tomorrow && !IsTerminal(e.Status) {
			content := fmt.Sprintf("截止预警: 事件「%s」截止日期为 %s", e.Name, e.Deadline)
			sc.store.CreateInbox("reminder", content, &e.ID, nil)
		}
	}

	// 检查截止日期在 24 小时内的阶段
	for _, e := range events {
		if IsTerminal(e.Status) {
			continue
		}
		stages, _ := sc.store.ListStages(e.ID)
		for _, st := range stages {
			if st.Deadline != "" && st.Deadline >= today && st.Deadline <= tomorrow && !IsStageTerminal(st.Status) {
				content := fmt.Sprintf("截止预警: 阶段「%s」(事件 %s) 截止日期为 %s", st.Name, e.Name, st.Deadline)
				sc.store.CreateInbox("reminder", content, &e.ID, &st.ID)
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
	logs, _ := sc.store.ListActivityLogs(LogFilter{From: weekStart, Operation: "status_change"})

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
	items, _ := sc.store.ListInbox("", true)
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
func (sc *Scheduler) doOverdueCheck(now, operator string) {
	today := TodayStr()
	events, _ := sc.store.ListEvents(EventFilter{})
	for _, e := range events {
		if e.Deadline < today && !IsTerminal(e.Status) {
			overdueDays := DaysBetween(e.Deadline, today)
			content := fmt.Sprintf("超期提醒: 事件「%s」已超期 %d 天", e.Name, overdueDays)
			sc.store.CreateInbox("overdue", content, &e.ID, nil)
		}
	}
}

// checkDeadlines 根据日期和完成状态执行自动状态推进。
// 每分钟运行一次，处理三种情况：
//
//  1. 阶段激活：plan_date <= 今天的待开始阶段自动设为 active 状态。
//
//  2. 事件激活：plan_start_date <= 今天的待开始事件自动设为 active 状态，
//     并记录活动日志。
//
//  3. 事件 awaiting_completion 转换：检查活跃事件的两个条件：
//     a) 对 "once" 类型事件：若所有阶段已完成或已跳过，
//        事件转为 awaiting_completion 并创建站内信建议。
//     b) 若事件的 deadline <= 今天且事件至少有一个阶段，
//        事件转为 awaiting_completion。若无阶段，
//        仅发送超期通知（用户尚未开始执行）。
func (sc *Scheduler) checkDeadlines() {
	today := TodayStr()
	operator := sc.config.User.Name

	// 自动激活 plan_date 已到达的待开始阶段
	rows, _ := sc.store.db.Query("SELECT id FROM stages WHERE is_deleted=0 AND status='pending' AND plan_date<=?", today)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			sc.store.db.Exec("UPDATE stages SET status=?, updated_at=? WHERE id=?", StageActive, NowStr(), id)
		}
	}

	// 自动激活 plan_start_date 已到达的待开始事件
	rows2, _ := sc.store.db.Query("SELECT id FROM events WHERE is_deleted=0 AND status='pending' AND plan_start_date IS NOT NULL AND plan_start_date<=?", today)
	if rows2 != nil {
		defer rows2.Close()
		for rows2.Next() {
			var id int64
			rows2.Scan(&id)
			sc.store.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusActive, NowStr(), id)
			sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "pending → active (自动)", operator)
		}
	}

	// 检查应转为 awaiting_completion 的事件
	rows3, _ := sc.store.db.Query("SELECT id, type, deadline FROM events WHERE is_deleted=0 AND status='active'")
	if rows3 != nil {
		defer rows3.Close()
		for rows3.Next() {
			var id int64
			var eventType, deadline string
			rows3.Scan(&id, &eventType, &deadline)

			// 跟踪是否已转换，避免重复通知
			transitioned := false

			// 检查：所有阶段已完成（仅 once 类型）
			if eventType == string(TypeOnce) {
				var total, done, skipped int
				sc.store.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='completed' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='skipped' THEN 1 ELSE 0 END),0) FROM stages WHERE event_id=? AND is_deleted=0", id).Scan(&total, &done, &skipped)
				if total > 0 && done+skipped >= total {
					sc.store.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusAwaitingCompletion, NowStr(), id)
					sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "active → awaiting_completion", operator)
					var eventName string
					sc.store.db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName)
					sc.store.CreateInbox("suggestion", fmt.Sprintf("事件「%s」所有阶段已完成，建议确认完成", eventName), &id, nil)
					transitioned = true
				}
			}

			// 检查：截止日期已到（若上面已转换则跳过）
			// 仅在事件至少有一个阶段时标记 awaiting_completion
			// （无阶段 + 截止日期 = 用户尚未开始执行）
			if !transitioned && deadline <= today {
				var stageCount int
				sc.store.db.QueryRow("SELECT COUNT(*) FROM stages WHERE event_id=? AND is_deleted=0", id).Scan(&stageCount)
				if stageCount > 0 {
					sc.store.db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", StatusAwaitingCompletion, NowStr(), id)
					sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "active → awaiting_completion (deadline)", operator)
					var eventName string
					sc.store.db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName)
					sc.store.CreateInbox("overdue", fmt.Sprintf("事件「%s」deadline 已到达，建议确认完成", eventName), &id, nil)
				} else {
					// 无阶段但截止日期已过——仅发送超期通知
					var eventName string
					sc.store.db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName)
					overdueDays := DaysBetween(deadline, today)
					sc.store.CreateInbox("overdue", fmt.Sprintf("事件「%s」已超期 %d 天，尚未创建任何阶段", eventName, overdueDays), &id, nil)
				}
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
func (sc *Scheduler) executeCustomAction(ca CustomAction) {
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
	} else {
		sc.store.LogActivity("schedule_execute", "action", ca.Name, fmt.Sprintf("自定义动作完成: %s", ca.Name), operator)
	}
}

// TimeAliasToCron 将 "HH:MM" 格式的时间别名转换为标准 5 字段 cron 表达式。
//
// 转换提取小时和分钟部分，放入 cron 的 "分钟 小时 日 月 星期" 格式，
// 日、月和星期设为通配符（*）。
//
// 示例：
//
//	"09:00" → "0 9 * * *"   （每天 09:00）
//	"16:30" → "30 16 * * *"  （每天 16:30）
//
// 若输入不是有效的 5 字符 HH:MM 字符串，原样返回。
func TimeAliasToCron(alias string) string {
	if len(alias) == 5 && alias[2] == ':' {
		return fmt.Sprintf("%s %s * * *", alias[3:5], alias[0:2])
	}
	return alias
}

// NextCronDate 返回给定日历规则在 afterDate 之后的下一个匹配日期
// （格式为 "2006-01-02"）。
//
// 规则可以是预设名称（如 "daily"、"weekdays"、"monthly:first"）
// 或标准 cron 表达式。使用 CalendarRuleToCron 将规则转为 cron 表达式，
// 然后用 robfig/cron 的解析器计算下一个匹配时间。
//
// "monthly:last" 有特殊处理，因为无法用标准 cron 表达式表示，
// 由 nextMonthlyLast 处理。
//
// afterDate 为空时使用今天日期作为起始点。
// 规则无效或无法解析时返回空字符串。
func NextCronDate(rule, afterDate string) string {
	if afterDate == "" {
		afterDate = TodayStr()
	}

	t, err := time.Parse("2006-01-02", afterDate)
	if err != nil {
		return ""
	}

	// monthly:last 的特殊处理
	if rule == "monthly:last" {
		return nextMonthlyLast(t)
	}

	cronExpr := CalendarRuleToCron(rule)
	if cronExpr == "" {
		return ""
	}

	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(cronExpr)
	if err != nil {
		return ""
	}

	next := schedule.Next(t)
	return next.Format("2006-01-02")
}

// nextMonthlyLast 查找给定日期之后的下一个每月最后一天。
//
// 先检查当月的最后一天。若该日期仍在 'after' 之后，
// 返回该日期。否则返回下月的最后一天。
//
// 这是必需的，因为 "monthly:last" 无法用标准 cron 表示
// （最后一天在 28-31 之间变化）。
func nextMonthlyLast(after time.Time) string {
	// 从下月第一天开始，然后到月末
	year, month, _ := after.Date()
	// 先尝试当月最后一天
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local)
	if lastDay.After(after) {
		return lastDay.Format("2006-01-02")
	}
	// 下月最后一天
	lastDay = time.Date(year, month+2, 0, 0, 0, 0, 0, time.Local)
	return lastDay.Format("2006-01-02")
}

// CalendarRuleToCron 将人类可读的日历规则预设转换为标准 5 字段 cron 表达式。
//
// 支持的预设：
//
//	"daily"         → "0 0 * * *"       （每天午夜）
//	"weekdays"      → "0 0 * * 1-5"     （周一至周五）
//	"weekends"      → "0 0 * * 0,6"     （周六和周日）
//	"mon".."sun"    → "0 0 * * N"       （指定星期几）
//	"monthly:first" → "0 0 1 * *"       （每月 1 日）
//	"monthly:15"    → "0 0 15 * *"      （每月 15 日）
//	"monthly:last"  → ""（由 NextCronDate/nextMonthlyLast 特殊处理）
//	"quarterly"     → "0 0 1 1,4,7,10 *"（1、4、7、10 月的 1 日）
//	"yearly"        → "0 0 1 1 *"       （1 月 1 日）
//	"biweekly"      → "0 0 1,15 * *"    （每月 1 日和 15 日）
//
// 若规则不是已识别的预设，将其作为原始 cron 表达式验证。
// 规则既不是有效预设也不是有效 cron 表达式时返回空字符串。
func CalendarRuleToCron(rule string) string {
	presets := map[string]string{
		"daily":         "0 0 * * *",
		"weekdays":      "0 0 * * 1-5",
		"weekends":      "0 0 * * 0,6",
		"mon":           "0 0 * * 1",
		"tue":           "0 0 * * 2",
		"wed":           "0 0 * * 3",
		"thu":           "0 0 * * 4",
		"fri":           "0 0 * * 5",
		"sat":           "0 0 * * 6",
		"sun":           "0 0 * * 0",
		"monthly:first": "0 0 1 * *",
		"monthly:15":    "0 0 15 * *",
		"quarterly":     "0 0 1 1,4,7,10 *",
		"yearly":        "0 0 1 1 *",
		"biweekly":      "0 0 1,15 * *",
		// monthly:last 在 NextCronDate 中特殊处理
	}

	if v, ok := presets[rule]; ok {
		return v
	}

	// 尝试作为标准 cron 表达式解析
	if _, err := cron.ParseStandard(rule); err == nil {
		return rule
	}

	return ""
}
