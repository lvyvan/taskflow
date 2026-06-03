// Package cronutil 提供日历规则到 cron 表达式的转换工具。
// 被 store（循环事件阶段生成）和 scheduler（定时任务调度）共同使用。
package cronutil

import (
	"time"

	"github.com/robfig/cron/v3"
)

// NextCronDate 返回给定日历规则在 afterDate 之后的下一个匹配日期
// （格式为 "2006-01-02"）。
//
// 规则可以是预设名称（如 "daily"、"weekdays"、"monthly:first"）
// 或标准 cron 表达式。"monthly:last" 有特殊处理。
// afterDate 为空时使用今天日期。规则无效时返回空字符串。
func NextCronDate(rule, afterDate string) string {
	if afterDate == "" {
		afterDate = time.Now().Format("2006-01-02")
	}

	t, err := time.Parse("2006-01-02", afterDate)
	if err != nil {
		return ""
	}

	if rule == "monthly:last" {
		return NextMonthlyLast(t)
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

// NextMonthlyLast 查找给定日期之后的下一个每月最后一天。
func NextMonthlyLast(after time.Time) string {
	year, month, _ := after.Date()
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.Local)
	if lastDay.After(after) {
		return lastDay.Format("2006-01-02")
	}
	lastDay = time.Date(year, month+2, 0, 0, 0, 0, 0, time.Local)
	return lastDay.Format("2006-01-02")
}

// CalendarRuleToCron 将人类可读的日历规则预设转换为标准 5 字段 cron 表达式。
//
// 支持的预设：daily, weekdays, weekends, mon..sun, monthly:first,
// monthly:15, quarterly, yearly, biweekly。
// "monthly:last" 由 NextCronDate 特殊处理，此处返回空字符串。
// 若规则不是预设，尝试作为原始 cron 表达式解析。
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
	}

	if v, ok := presets[rule]; ok {
		return v
	}

	if _, err := cron.ParseStandard(rule); err == nil {
		return rule
	}

	return ""
}
