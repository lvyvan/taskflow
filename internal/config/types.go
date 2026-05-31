// Package config 实现 TaskFlow 的配置管理。
// 本文件定义所有配置相关的结构体类型。
package config

// Config 表示顶层应用配置。
// 从 ~/.astraxis/taskflow/taskflow_config.json 加载，
// 控制守护进程行为、调度、显示偏好和用户身份。
type Config struct {
	// User 包含操作者身份设置。
	User UserConfig `json:"user"`

	// TimeAliases 将语义名称（如 "work_start"）映射到 HH:MM 时间。
	// 供 scheduled_actions 和提醒配置引用。
	TimeAliases map[string]string `json:"time_aliases"`

	// ReminderDefaults 持有全局默认提醒设置。
	// 可在事件或阶段级别覆盖。
	ReminderDefaults ReminderDefaults `json:"reminder_defaults"`

	// ScheduledActions 定义内置调度动作及其触发时间。
	ScheduledActions []ScheduledAction `json:"scheduled_actions"`

	// CustomActions 定义用户自定义的按计划执行的 shell 命令。
	CustomActions []CustomAction `json:"custom_actions"`

	// Daemon 包含守护进程设置（socket、HTTP、日志）。
	Daemon DaemonConfig `json:"daemon"`

	// Display 包含终端输出偏好。
	Display DisplayConfig `json:"display"`
}

// UserConfig 用于活动日志中标识操作者。
type UserConfig struct {
	// Name 是记录在活动日志中的操作者标识。
	Name string `json:"name"`
}

// ReminderDefaults 定义全局默认提醒行为。
type ReminderDefaults struct {
	// Type 是默认提醒类型："on_plan_date"、"deadline"、"daily" 或 "silent"。
	Type string `json:"type"`

	// DeadlineAdvance 是截止前提醒的提前时间（如 "1d"）。
	DeadlineAdvance string `json:"deadline_advance"`
}

// ScheduledAction 将预定义动作标识与触发时间绑定。
// 触发时间通过 TimeAlias 或 Cron 指定，二者互斥。
type ScheduledAction struct {
	// Action 是预定义动作名称（如 "morning_reminder"、"evening_review"）。
	Action string `json:"action"`

	// TimeAlias 引用 TimeAliases 映射中的键（如 "work_start"）。
	// 与 Cron 互斥。
	TimeAlias string `json:"time_alias,omitempty"`

	// Cron 是标准 5 字段 cron 表达式。
	// 与 TimeAlias 互斥。
	Cron string `json:"cron,omitempty"`
}

// CustomAction 定义用户提供的按计划执行的 shell 命令。
type CustomAction struct {
	// Name 是动作标识，显示在日志和错误消息中。
	Name string `json:"name"`

	// Description 是可选的人类可读的功能说明。
	Description string `json:"description,omitempty"`

	// Command 是要执行的 shell 命令（通过 "sh -c" 运行）。
	Command string `json:"command"`

	// TimeAlias 引用 TimeAliases 映射中的键用于调度。
	// 与 Cron 互斥。
	TimeAlias string `json:"time_alias,omitempty"`

	// Cron 是标准 5 字段 cron 表达式。
	// 与 TimeAlias 互斥。
	Cron string `json:"cron,omitempty"`

	// Timeout 是最大执行时间（秒）。为零时默认 30 秒。
	Timeout int `json:"timeout,omitempty"`
}

// DaemonConfig 包含守护进程（服务器 + 调度器）的设置。
type DaemonConfig struct {
	// SocketPath 是 CLI 与守护进程通信的 UDS 路径。支持 ~ 展开。
	SocketPath string `json:"socket_path"`

	// HTTPEnabled 控制是否启动 TCP HTTP 监听器。
	HTTPEnabled bool `json:"http_enabled"`

	// HTTPHost 是 TCP 绑定地址。安全限制为 localhost 地址。
	HTTPHost string `json:"http_host"`

	// HTTPPort 是 HTTP API 的 TCP 端口号。
	HTTPPort int `json:"http_port"`

	// LogLevel 控制守护进程日志详细程度："debug"、"info"、"warn"、"error"。
	LogLevel string `json:"log_level"`
}

// DisplayConfig 包含终端输出偏好。
type DisplayConfig struct {
	// NoColor 为 true 时禁用 CLI 输出中的 ANSI 颜色代码。
	NoColor bool `json:"no_color"`

	// DateFormat 指定日期显示格式（如 "YYYY-MM-DD"）。
	DateFormat string `json:"date_format"`
}
