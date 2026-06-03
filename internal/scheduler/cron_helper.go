package scheduler

import (
	"fmt"

	"taskflow/internal/cronutil"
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

// NextCronDate 委托给 cronutil.NextCronDate。详见 cronutil 包文档。
func NextCronDate(rule, afterDate string) string {
	return cronutil.NextCronDate(rule, afterDate)
}

// CalendarRuleToCron 委托给 cronutil.CalendarRuleToCron。详见 cronutil 包文档。
func CalendarRuleToCron(rule string) string {
	return cronutil.CalendarRuleToCron(rule)
}
