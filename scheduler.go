// Package main implements the project management application.
//
// scheduler.go provides a cron-based scheduling engine that powers:
//   - Periodic reminders (morning todo list, deadline warnings)
//   - Review generation (evening review, weekly review)
//   - Inbox digest and overdue detection
//   - Automatic status progression for events and stages
//   - Custom shell command execution on schedule
//
// All scheduled actions are configured via Config and registered into
// a robfig/cron engine during Start(). The scheduler also runs a
// per-minute deadline checker that auto-activates pending stages/events
// and transitions active events to awaiting_completion when appropriate.
package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduler manages scheduled actions using a cron engine.
//
// It holds a reference to the data Store, the application Config,
// and a robfig/cron.Cron instance that dispatches registered functions
// at their configured times. A stopCh channel is used to signal
// graceful shutdown.
type Scheduler struct {
	// cron is the underlying cron engine from robfig/cron.
	cron *cron.Cron

	// store provides access to the persistent data layer (events, stages,
	// inbox, activity logs, etc.).
	store *Store

	// config holds the application configuration, including the list of
	// scheduled actions, custom actions, and time aliases.
	config *Config

	// stopCh is closed when the scheduler has fully stopped.
	stopCh chan struct{}
}

// NewScheduler creates a new Scheduler with the given Store and Config.
//
// It initializes an empty robfig/cron.Cron instance (with second-level
// precision disabled — standard 5-field cron expressions) and a stop
// channel for graceful shutdown signaling.
func NewScheduler(store *Store, config *Config) *Scheduler {
	return &Scheduler{
		cron:   cron.New(),
		store:  store,
		config: config,
		stopCh: make(chan struct{}),
	}
}

// Start begins the scheduler by registering all configured actions and
// starting the cron engine. It performs the following steps:
//
//  1. Iterates over Config.ScheduledActions, resolves each action's time
//     (converting "HH:MM" aliases to cron expressions), and registers
//     the corresponding predefined action (e.g. morning_reminder, evening_review).
//
//  2. Iterates over Config.CustomActions, resolves their cron expressions
//     (either directly from Cron field or via TimeAlias), and registers
//     each for shell-based execution.
//
//  3. Registers a per-minute deadline checker ("* * * * *") that calls
//     checkDeadlines to auto-activate stages/events and transition
//     active events to awaiting_completion.
//
//  4. Starts the underlying cron engine, which begins dispatching
//     registered functions at their scheduled times.
func (sc *Scheduler) Start() {
	// Register all scheduled actions
	for _, sa := range sc.config.ScheduledActions {
		schedule, err := sc.config.GetScheduledActionTime(sa)
		if err != nil {
			continue
		}
		action := sa.Action
		// Convert time alias (HH:MM) to cron expression if needed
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

	// Register custom actions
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

	// Check deadline every minute
	sc.cron.AddFunc("* * * * *", func() {
		sc.checkDeadlines()
	})

	sc.cron.Start()
}

// Stop gracefully stops the scheduler. It stops the underlying cron engine,
// waits for all currently running jobs to finish, and closes the stopCh
// channel to signal that shutdown is complete.
func (sc *Scheduler) Stop() {
	ctx := sc.cron.Stop()
	<-ctx.Done()
	close(sc.stopCh)
}

// executeAction dispatches a predefined scheduled action by name.
//
// It maps the action string (e.g. "morning_reminder", "evening_review")
// to the corresponding handler method. After execution, it logs the
// action to the activity log for audit purposes.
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

// doMorningReminder generates a morning todo list and sends it to the inbox.
//
// It retrieves today's active stages via GetTodayData, then builds a
// formatted reminder listing each stage with its priority mark, event name,
// stage name, deadline status (if today), and overdue days (if any).
// A summary line is appended showing total items, overdue count, and
// today's deadline count. The result is stored as an inbox item of type
// "reminder".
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

// doEveningReview generates an end-of-day activity summary and sends it to the inbox.
//
// It fetches all activity logs for today, then counts operations by type:
// "create" (new items), "status_change" (completions/moves), and "update"
// (modifications). The counts are formatted into a brief review message
// and stored as an inbox item of type "suggestion".
func (sc *Scheduler) doEveningReview(now, operator string) {
	today := TodayStr()
	// Get today's activity logs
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

// doDeadlineWarning checks for events and stages whose deadline falls within
// the next 24 hours and sends inbox reminders for each.
//
// It iterates all non-terminal events, and for each event whose deadline
// is between today and tomorrow (inclusive), it creates a "reminder" inbox
// item. It also checks each event's non-terminal stages for upcoming
// deadlines, creating separate reminders for those as well.
func (sc *Scheduler) doDeadlineWarning(now, operator string) {
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	today := TodayStr()

	// Check events with deadline within 24h
	events, _ := sc.store.ListEvents(EventFilter{})
	for _, e := range events {
		if e.Deadline >= today && e.Deadline <= tomorrow && !IsTerminal(e.Status) {
			content := fmt.Sprintf("截止预警: 事件「%s」截止日期为 %s", e.Name, e.Deadline)
			sc.store.CreateInbox("reminder", content, &e.ID, nil)
		}
	}

	// Check stages with deadline within 24h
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

// doWeeklyReview generates a weekly status-change summary and sends it to the inbox.
//
// It calculates the start of the current week (Sunday), fetches all
// "status_change" activity logs since that date, and counts completions,
// jumps, and abandonments based on the change summary text. The result
// is stored as an inbox item of type "suggestion".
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

// doInboxDigest summarizes unread inbox items and sends a digest notification.
//
// It lists all unread inbox items. If any exist, it checks whether a
// digest message (containing "未读站内信") already exists to avoid creating
// a feedback loop of digest-of-digest messages. If no prior digest is found,
// it creates a new "suggestion" inbox item with the unread count.
func (sc *Scheduler) doInboxDigest(now, operator string) {
	items, _ := sc.store.ListInbox("", true)
	if len(items) > 0 {
		// Check if we already created a digest message recently (avoid feedback loop)
		for _, item := range items {
			if item.Type == "suggestion" && strings.Contains(item.Content, "未读站内信") {
				return // Already have a digest message, skip to avoid infinite loop
			}
		}
		content := fmt.Sprintf("未读站内信: %d 条", len(items))
		sc.store.CreateInbox("suggestion", content, nil, nil)
	}
}

// doOverdueCheck detects events that have passed their deadline without reaching
// a terminal status, and sends overdue notifications to the inbox.
//
// It iterates all events, comparing each event's deadline to today's date.
// For non-terminal events whose deadline is in the past, it calculates
// the number of overdue days and creates an "overdue" inbox item.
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

// checkDeadlines performs automatic status progression based on dates and
// completion state. It runs every minute and handles three cases:
//
//  1. Stage activation: pending stages whose plan_date <= today are
//     automatically set to active status.
//
//  2. Event activation: pending events whose plan_start_date <= today are
//     automatically set to active status, with an activity log entry.
//
//  3. Event awaiting_completion transition: active events are checked for
//     two conditions:
//     a) For "once" type events: if all stages are completed or skipped,
//        the event transitions to awaiting_completion and an inbox suggestion
//        is created.
//     b) If the event's deadline <= today and the event has at least one
//        stage, it transitions to awaiting_completion. If no stages exist,
//        only an overdue notification is sent (the user hasn't started
//        working on it yet).
func (sc *Scheduler) checkDeadlines() {
	today := TodayStr()
	operator := sc.config.User.Name

	// Auto-activate pending stages whose plan_date has reached
	rows, _ := sc.store.db.Query("SELECT id FROM stages WHERE is_deleted=0 AND status='pending' AND plan_date<=?", today)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			sc.store.db.Exec("UPDATE stages SET status=?, updated_at=? WHERE id=?", StageActive, NowStr(), id)
		}
	}

	// Auto-activate pending events whose plan_start_date has reached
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

	// Check for events that should transition to awaiting_completion
	rows3, _ := sc.store.db.Query("SELECT id, type, deadline FROM events WHERE is_deleted=0 AND status='active'")
	if rows3 != nil {
		defer rows3.Close()
		for rows3.Next() {
			var id int64
			var eventType, deadline string
			rows3.Scan(&id, &eventType, &deadline)

			// Track if already transitioned to avoid duplicate notifications
			transitioned := false

			// Check: all stages done (once-type only)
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

			// Check: deadline reached (skip if already transitioned above)
			// Only mark awaiting_completion if the event has at least one stage
			// (no stages + deadline = user hasn't started working on it yet)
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
					// No stages but deadline passed - send overdue notification only
					var eventName string
					sc.store.db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName)
					overdueDays := DaysBetween(deadline, today)
					sc.store.CreateInbox("overdue", fmt.Sprintf("事件「%s」已超期 %d 天，尚未创建任何阶段", eventName, overdueDays), &id, nil)
				}
			}
		}
	}
}

// executeCustomAction runs a user-defined shell command as a scheduled action.
//
// It executes the command specified in CustomAction.Command via "sh -c" with
// the working directory set to the store's data directory. A context-based
// timeout is applied (defaulting to 30 seconds if not specified) to prevent
// runaway processes.
//
// On success, the action is logged to the activity log. On failure, an
// "error" inbox item is created with the error details and command output,
// and the failure is logged.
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

// TimeAliasToCron converts a time alias in "HH:MM" format to a standard
// 5-field cron expression.
//
// The conversion extracts the hour and minute components and places them
// into cron's "minute hour dom month dow" format, with day-of-month,
// month, and day-of-week set to wildcard (*).
//
// Examples:
//
//	"09:00" → "0 9 * * *"   (every day at 09:00)
//	"16:30" → "30 16 * * *"  (every day at 16:30)
//
// If the input is not a valid 5-character HH:MM string, it is returned as-is.
func TimeAliasToCron(alias string) string {
	if len(alias) == 5 && alias[2] == ':' {
		return fmt.Sprintf("%s %s * * *", alias[3:5], alias[0:2])
	}
	return alias
}

// NextCronDate returns the next date (in "2006-01-02" format) matching the
// given calendar rule that falls after afterDate.
//
// The rule can be a preset name (e.g. "daily", "weekdays", "monthly:first")
// or a standard cron expression. It uses CalendarRuleToCron to convert the
// rule to a cron expression, then uses robfig/cron's parser to compute the
// next matching time.
//
// A special case is made for "monthly:last", which cannot be expressed as a
// standard cron expression and is handled by nextMonthlyLast.
//
// If afterDate is empty, today's date is used as the starting point.
// Returns an empty string if the rule is invalid or cannot be parsed.
func NextCronDate(rule, afterDate string) string {
	if afterDate == "" {
		afterDate = TodayStr()
	}

	t, err := time.Parse("2006-01-02", afterDate)
	if err != nil {
		return ""
	}

	// Special handling for monthly:last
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

// nextMonthlyLast finds the next last-day-of-month after the given date.
//
// It first checks the current month's last day. If that day is still in the
// future relative to 'after', it returns that date. Otherwise, it returns
// the last day of the next month.
//
// This is needed because "monthly:last" cannot be represented as a standard
// cron expression (last day varies between 28-31).
func nextMonthlyLast(after time.Time) string {
	// Start from the first of next month, then go to last day
	year, month, _ := after.Date()
	// Try current month's last day first
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local)
	if lastDay.After(after) {
		return lastDay.Format("2006-01-02")
	}
	// Next month's last day
	lastDay = time.Date(year, month+2, 0, 0, 0, 0, 0, time.Local)
	return lastDay.Format("2006-01-02")
}

// CalendarRuleToCron converts a human-readable calendar rule preset to a
// standard 5-field cron expression.
//
// Supported presets:
//
//	"daily"         → "0 0 * * *"       (every day at midnight)
//	"weekdays"      → "0 0 * * 1-5"     (Monday through Friday)
//	"weekends"      → "0 0 * * 0,6"     (Saturday and Sunday)
//	"mon".."sun"    → "0 0 * * N"       (specific weekday)
//	"monthly:first" → "0 0 1 * *"       (1st of every month)
//	"monthly:15"    → "0 0 15 * *"      (15th of every month)
//	"monthly:last"  → "" (handled specially by NextCronDate/nextMonthlyLast)
//	"quarterly"     → "0 0 1 1,4,7,10 *" (1st of Jan, Apr, Jul, Oct)
//	"yearly"        → "0 0 1 1 *"       (January 1st)
//	"biweekly"      → "0 0 1,15 * *"    (1st and 15th of every month)
//
// If the rule is not a recognized preset, it is validated as a raw cron
// expression. Returns an empty string if the rule is neither a valid preset
// nor a valid cron expression.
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
		// monthly:last handled specially in NextCronDate
	}

	if v, ok := presets[rule]; ok {
		return v
	}

	// Try as standard cron expression
	if _, err := cron.ParseStandard(rule); err == nil {
		return rule
	}

	return ""
}
