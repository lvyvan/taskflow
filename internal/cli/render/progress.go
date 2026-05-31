package render

import (
	"fmt"
	"strings"

	"github.com/fatih/color"
)

// ProgressBar 生成进度条字符串。
// 格式: [████████████████░░░░░░░░░░] 60% (3/5)
// 当 skipped > 0 时: [████████████████░░░░░░░░░░] 60% (2+1/5)
//
// percent: 完成百分比 (0-100)
// total: 总阶段数
// completed: 已完成阶段数
// skipped: 已跳过阶段数
func ProgressBar(percent, total, completed, skipped int) string {
	barWidth := 20
	filled := percent * barWidth / 100
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}

	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)

	// 进度条颜色
	barColor := color.New(color.FgGreen)
	if percent < 30 {
		barColor = color.New(color.FgRed)
	} else if percent < 70 {
		barColor = color.New(color.FgYellow)
	}

	coloredBar := Sprint(barColor, bar)

	// 计数显示
	countStr := ""
	if skipped > 0 {
		countStr = fmt.Sprintf("%d+%d/%d", completed, skipped, total)
	} else {
		countStr = fmt.Sprintf("%d/%d", completed, total)
	}

	return fmt.Sprintf("[%s] %d%% (%s)", coloredBar, percent, countStr)
}

// ProgressBarSimple 返回无颜色的进度条（用于不需要颜色的场景）。
func ProgressBarSimple(percent, total, completed, skipped int) string {
	barWidth := 20
	filled := percent * barWidth / 100
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}

	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)

	countStr := ""
	if skipped > 0 {
		countStr = fmt.Sprintf("%d+%d/%d", completed, skipped, total)
	} else {
		countStr = fmt.Sprintf("%d/%d", completed, total)
	}

	return fmt.Sprintf("[%s] %d%% (%s)", bar, percent, countStr)
}
