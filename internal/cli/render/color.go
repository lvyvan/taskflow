package render

import (
	"fmt"

	"github.com/fatih/color"
)

// NoColor 是全局颜色开关，由 cli/root.go 在启动时设置。
// 为 true 时所有颜色输出被禁用（Sprint 返回纯文本）。
var NoColor bool

// StatusIcon 返回状态对应的彩色 Unicode 图标。
func StatusIcon(status string) string {
	switch status {
	case "active":
		return Sprint(color.New(color.FgGreen), "▶")
	case "awaiting_completion":
		return Sprint(color.New(color.FgCyan), "◷")
	case "pending":
		return Sprint(color.New(color.FgHiBlack), "○")
	case "paused":
		return Sprint(color.New(color.FgYellow), "‖")
	case "completed":
		return Sprint(color.New(color.FgGreen, color.Bold), "●")
	case "jumped":
		return Sprint(color.New(color.FgMagenta), "↗")
	case "abandoned":
		return Sprint(color.New(color.FgRed), "✕")
	case "skipped":
		return Sprint(color.New(color.FgYellow), "⊘")
	default:
		return Sprint(color.New(color.FgHiBlack), "○")
	}
}

// StatusColor 返回状态对应的颜色对象。
func StatusColor(status string) *color.Color {
	switch status {
	case "active":
		return color.New(color.FgGreen)
	case "awaiting_completion":
		return color.New(color.FgCyan)
	case "pending":
		return color.New(color.FgHiBlack)
	case "paused":
		return color.New(color.FgYellow)
	case "completed":
		return color.New(color.FgGreen, color.Bold)
	case "jumped":
		return color.New(color.FgMagenta)
	case "abandoned":
		return color.New(color.FgRed)
	case "skipped":
		return color.New(color.FgYellow)
	default:
		return color.New(color.FgHiBlack)
	}
}

// PriorityColor 返回优先级标记对应的颜色对象。
// [!!] = 重要+紧急(红), [!-] = 重要(黄), [-!] = 紧急(青), [-] = 默认(灰)
func PriorityColor(marker string) *color.Color {
	switch marker {
	case "[!!]":
		return color.New(color.FgRed, color.Bold)
	case "[!-]":
		return color.New(color.FgYellow)
	case "[-!]":
		return color.New(color.FgCyan)
	default:
		return color.New(color.FgHiBlack)
	}
}

// Sprint 条件性地应用颜色。当 NoColor 为 true 时返回纯文本。
func Sprint(c *color.Color, a ...any) string {
	if NoColor {
		return fmt.Sprint(a...)
	}
	return c.Sprint(a...)
}

// GetString 从 map[string]any 中安全提取字符串值。
// 类型断言失败时返回空字符串。
func GetString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

// GetFloat 从 map[string]any 中安全提取 float64 值。
// 支持 float64 和 int 类型的自动转换。
func GetFloat(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return val
	case int:
		return float64(val)
	case int64:
		return float64(val)
	default:
		return 0
	}
}

// GetInt 从 map[string]any 中安全提取 int 值。
// 支持 float64、int、int64 类型的自动转换。
func GetInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case int64:
		return int(val)
	default:
		return 0
	}
}

// GetBool 从 map[string]any 中安全提取 bool 值。
func GetBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	v, ok := m[key]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		return false
	}
	return b
}
