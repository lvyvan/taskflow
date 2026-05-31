package render

import (
	"fmt"
	"strings"
	"time"

	"github.com/fatih/color"
)

// runeWidth 计算字符串的显示宽度（CJK 字符算 2 个宽度单位）。
func runeWidth(s string) int {
	w := 0
	for _, r := range s {
		if isCJK(r) {
			w += 2
		} else {
			w += 1
		}
	}
	return w
}

// isCJK 判断 rune 是否为 CJK 字符（占用 2 个终端列）。
func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || // CJK Unified Ideographs
		(r >= 0x3000 && r <= 0x303F) || // CJK Symbols and Punctuation
		(r >= 0xFF00 && r <= 0xFFEF) || // Halfwidth and Fullwidth Forms
		(r >= 0x3400 && r <= 0x4DBF) || // CJK Unified Ideographs Extension A
		(r >= 0x2E80 && r <= 0x2EFF) || // CJK Radicals Supplement
		(r >= 0xF900 && r <= 0xFAFF) || // CJK Compatibility Ideographs
		(r >= 0xFE30 && r <= 0xFE4F) // CJK Compatibility Forms
}

// TruncateByRune 按 rune 截断字符串到指定显示宽度，超出部分用 suffix 替代。
func TruncateByRune(s string, maxWidth int, suffix string) string {
	if runeWidth(s) <= maxWidth {
		return s
	}
	suffixWidth := runeWidth(suffix)
	targetWidth := maxWidth - suffixWidth
	if targetWidth < 0 {
		targetWidth = 0
	}

	var buf strings.Builder
	currentWidth := 0
	for _, r := range s {
		w := 1
		if isCJK(r) {
			w = 2
		}
		if currentWidth+w > targetWidth {
			break
		}
		buf.WriteRune(r)
		currentWidth += w
	}
	buf.WriteString(suffix)
	return buf.String()
}

// FormatReadStatus 返回已读/未读状态的显示文本。
func FormatReadStatus(isRead int) string {
	if isRead == 1 {
		return Sprint(color.New(color.FgHiBlack), "已读")
	}
	return Sprint(color.New(color.FgYellow, color.Bold), "未读")
}

// IsOverdueLocal 检查截止日期是否已过。
func IsOverdueLocal(deadline string) bool {
	if deadline == "" {
		return false
	}
	today := time.Now().Format("2006-01-02")
	return deadline < today
}

// FormatOverdue 如果截止日期已过期，返回警告文本。
func FormatOverdue(deadline string) string {
	if deadline == "" {
		return ""
	}
	if IsOverdueLocal(deadline) {
		return Sprint(color.New(color.FgRed, color.Bold), "已逾期")
	}
	return ""
}

// OverdueDays 计算截止日期已逾期的天数，未逾期返回 0。
func OverdueDays(deadline string) int {
	if deadline == "" {
		return 0
	}
	t, err := time.Parse("2006-01-02", deadline)
	if err != nil {
		return 0
	}
	days := int(time.Since(t).Hours() / 24)
	if days < 0 {
		return 0
	}
	return days
}

// FormatOverdueDays 如果已逾期，返回带天数的警告文本，否则返回空字符串。
func FormatOverdueDays(deadline string) string {
	days := OverdueDays(deadline)
	if days > 0 {
		return Sprint(color.New(color.FgRed, color.Bold), fmt.Sprintf("⚠ 超期%d天", days))
	}
	return ""
}
