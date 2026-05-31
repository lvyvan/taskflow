package scheduler

import (
	"fmt"
	"time"

	"github.com/robfig/cron/v3"
)

// TimeAliasToCron 将 "HH:MM" 格式的时间别名转换为标准 5 字段 cron 表达式。
//
// 转换提取小时和分钟部分，放入 cron 的 "分钟 小时 日 月 星期" 格式，
// 日、月和星期设为通配符（*）。
//
// 示例：
//
//	"09:00" -> "0 9 * * *"   （每天 09:00）
//	"16:30" -> "30 16 * * *"  （每天 16:30）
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
		afterDate = time.Now().Format("2006-01-02")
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
//	"daily"         -> "0 0 * * *"       （每天午夜）
//	"weekdays"      -> "0 0 * * 1-5"     （周一至周五）
//	"weekends"      -> "0 0 * * 0,6"     （周六和周日）
//	"mon".."sun"    -> "0 0 * * N"       （指定星期几）
//	"monthly:first" -> "0 0 1 * *"       （每月 1 日）
//	"monthly:15"    -> "0 0 15 * *"      （每月 15 日）
//	"monthly:last"  -> ""（由 NextCronDate/nextMonthlyLast 特殊处理）
//	"quarterly"     -> "0 0 1 1,4,7,10 *"（1、4、7、10 月的 1 日）
//	"yearly"        -> "0 0 1 1 *"       （1 月 1 日）
//	"biweekly"      -> "0 0 1,15 * *"    （每月 1 日和 15 日）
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
