package render

import (
	"fmt"
	"io"

	"github.com/fatih/color"

	"taskflow/internal/config"
)

// DaemonStatus 渲染守护进程状态信息。
// data 是来自 API 的 map[string]any 响应数据。
func DaemonStatus(w io.Writer, data map[string]any, cfg *config.Config) {
	headerColor := color.New(color.FgCyan, color.Bold)
	fmt.Fprintf(w, "═══ %s ═══\n", Sprint(headerColor, "Daemon Status"))
	fmt.Fprintln(w)

	if data == nil {
		fmt.Fprintln(w, Sprint(color.New(color.FgRed), "守护进程未运行"))
		return
	}

	running := GetBool(data, "running")
	pid := GetInt(data, "pid")
	uptime := GetString(data, "uptime")

	// 状态
	statusColor := color.New(color.FgRed)
	statusText := "未运行"
	statusIcon := "✕"
	if running {
		statusColor = color.New(color.FgGreen)
		statusText = "运行中"
		statusIcon = "▶"
	}
	fmt.Fprintf(w, "  状态:     %s %s\n", Sprint(statusColor, statusIcon), Sprint(statusColor, statusText))

	// PID
	if pid > 0 {
		fmt.Fprintf(w, "  PID:      %d\n", pid)
	}

	// 运行时间
	if uptime != "" {
		fmt.Fprintf(w, "  运行时间: %s\n", uptime)
	}

	fmt.Fprintln(w)

	// 监听地址
	if cfg != nil {
		fmt.Fprintln(w, "  监听:")
		fmt.Fprintf(w, "    UDS: %s\n", cfg.Daemon.SocketPath)
		if cfg.Daemon.HTTPEnabled {
			fmt.Fprintf(w, "    TCP: %s:%d\n", cfg.Daemon.HTTPHost, cfg.Daemon.HTTPPort)
		}
	}
}

// ConfigShow 渲染分组配置信息（4 个分区）。
func ConfigShow(w io.Writer, cfg *config.Config) {
	if cfg == nil {
		fmt.Fprintln(w, "配置未加载")
		return
	}

	headerColor := color.New(color.FgCyan, color.Bold)
	sectionColor := color.New(color.FgYellow, color.Bold)

	fmt.Fprintf(w, "═══ %s ═══\n", Sprint(headerColor, "TaskFlow 配置"))
	fmt.Fprintln(w)

	// 【用户】
	fmt.Fprintln(w, Sprint(sectionColor, "【用户】"))
	fmt.Fprintf(w, "  用户名: %s\n", cfg.User.Name)
	fmt.Fprintln(w)

	// 【调度】
	fmt.Fprintln(w, Sprint(sectionColor, "【调度】"))
	if len(cfg.TimeAliases) > 0 {
		for alias, t := range cfg.TimeAliases {
			fmt.Fprintf(w, "  %s: %s\n", alias, t)
		}
	}
	fmt.Fprintf(w, "  提醒类型: %s\n", cfg.ReminderDefaults.Type)
	fmt.Fprintf(w, "  截止提前: %s\n", cfg.ReminderDefaults.DeadlineAdvance)
	if len(cfg.ScheduledActions) > 0 {
		fmt.Fprintln(w, "  调度动作:")
		for _, sa := range cfg.ScheduledActions {
			timeInfo := sa.TimeAlias
			if sa.Cron != "" {
				timeInfo = sa.Cron
			}
			fmt.Fprintf(w, "    · %s → %s\n", sa.Action, timeInfo)
		}
	}
	fmt.Fprintln(w)

	// 【守护进程】
	fmt.Fprintln(w, Sprint(sectionColor, "【守护进程】"))
	fmt.Fprintf(w, "  Socket: %s\n", cfg.Daemon.SocketPath)
	fmt.Fprintf(w, "  HTTP:   %v\n", cfg.Daemon.HTTPEnabled)
	if cfg.Daemon.HTTPEnabled {
		fmt.Fprintf(w, "  地址:   %s:%d\n", cfg.Daemon.HTTPHost, cfg.Daemon.HTTPPort)
	}
	fmt.Fprintf(w, "  日志级别: %s\n", cfg.Daemon.LogLevel)
	fmt.Fprintln(w)

	// 【显示】
	fmt.Fprintln(w, Sprint(sectionColor, "【显示】"))
	fmt.Fprintf(w, "  颜色: %v\n", !cfg.Display.NoColor)
	fmt.Fprintf(w, "  日期格式: %s\n", cfg.Display.DateFormat)
}

// FirstRunMessage 渲染首次运行欢迎信息。
func FirstRunMessage(w io.Writer) {
	headerColor := color.New(color.FgCyan, color.Bold)
	sectionColor := color.New(color.FgYellow, color.Bold)
	hintColor := color.New(color.FgHiBlack)

	fmt.Fprintln(w)
	fmt.Fprintln(w, Sprint(headerColor, "═══ 首次运行 ═══"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, "未检测到配置文件，已使用内置默认值生成配置文件。")
	fmt.Fprintln(w)

	fmt.Fprintf(w, "配置文件位置: %s\n", config.ConfigPath())
	fmt.Fprintln(w)

	fmt.Fprintln(w, Sprint(sectionColor, "当前默认配置:"))
	fmt.Fprintln(w, "  · 用户名: default_user（记录在操作日志中的标识）")
	fmt.Fprintln(w, "  · 上班时间: 09:00（绑定早间提醒、截止预警等动作）")
	fmt.Fprintln(w, "  · 下班时间: 16:30（绑定下班前回顾等动作）")
	fmt.Fprintln(w, "  · 默认提醒: 计划日提醒（阶段计划日期当天提醒）")
	fmt.Fprintln(w, "  · 截止提前量: 1天（截止前提醒的默认提前时间）")
	fmt.Fprintln(w, "  · 调度动作: 早间提醒、下班前回顾、截止预警、超期检查、站内信汇总")
	fmt.Fprintln(w, "  · 守护进程: UDS 通信，HTTP 监听 127.0.0.1:19527")
	fmt.Fprintln(w, "  · 日志级别: info")
	fmt.Fprintln(w, "  · 颜色输出: 开启")
	fmt.Fprintln(w, "  · 日期格式: YYYY-MM-DD")
	fmt.Fprintln(w)

	fmt.Fprintln(w, Sprint(sectionColor, "修改配置:"))
	fmt.Fprintln(w, Sprint(hintColor, "  · 直接编辑配置文件"))
	fmt.Fprintln(w, Sprint(hintColor, "  · 或使用命令: taskflow config set <配置项> <值>"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, Sprint(headerColor, "═══════════════"))
	fmt.Fprintln(w)
}
