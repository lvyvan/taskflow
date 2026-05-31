package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// NowStr 返回当前时间格式化为 "YYYY-MM-DD HH:MM:SS"。
func NowStr() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

// TodayStr 返回今天日期格式化为 "YYYY-MM-DD"。
func TodayStr() string {
	return time.Now().Format("2006-01-02")
}

// FormatLogEntry 用时间戳前缀包装内容：【YYYY-MM-DD HH:MM:SS】内容。
func FormatLogEntry(content string) string {
	return fmt.Sprintf("【%s】%s", NowStr(), content)
}

// ParseJSONStringArray 从 s 解析 JSON 字符串数组。
func ParseJSONStringArray(s string) []string {
	if s == "" {
		return nil
	}
	var arr []string
	json.Unmarshal([]byte(s), &arr)
	return arr
}

// ToJSONString 将 v 序列化为紧凑 JSON 字符串。
func ToJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// PriorityMarker 根据 important/urgent 标记返回显示标记。
func PriorityMarker(important, urgent int) string {
	if important == 1 && urgent == 1 {
		return "[!!]"
	}
	if important == 1 && urgent == 0 {
		return "[!-]"
	}
	if important == 0 && urgent == 1 {
		return "[-!]"
	}
	return "[-]"
}

// DaysBetween 计算两个 "YYYY-MM-DD" 日期字符串之间的天数。
func DaysBetween(a, b string) int {
	ta, err := time.Parse("2006-01-02", a)
	if err != nil {
		return 0
	}
	tb, err := time.Parse("2006-01-02", b)
	if err != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// IsOverdue 报告给定截止日期是否在今天之前。
func IsOverdue(deadline string) bool {
	t, err := time.Parse("2006-01-02", deadline)
	if err != nil {
		return false
	}
	return t.Before(time.Now().Truncate(24 * time.Hour))
}

// ParseDuration 将 "1d"、"7d"、"30d" 等持续时间字符串解析为天数。
func ParseDuration(s string) (int, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		var d int
		_, err := fmt.Sscanf(s, "%dd", &d)
		if err != nil {
			return 0, fmt.Errorf("invalid duration: %s", s)
		}
		return d, nil
	}
	return 0, fmt.Errorf("invalid duration format: %s (expected Nd, e.g. 7d)", s)
}

// SanitizeFTSQuery 清理用户输入以便安全用于 SQLite FTS5 MATCH 查询。
func SanitizeFTSQuery(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"\"", "", "'", "", "(", "", ")", "", "*", "", ":", "", "+", "", "-", "", "~", "",
	)
	s = replacer.Replace(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return fmt.Sprintf(`"%s"`, s)
}
