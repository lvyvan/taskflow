// Package main implements TaskFlow, a personal task management tool.
// This file handles application configuration: loading, saving, resolving
// time aliases, and managing filesystem paths for data, config, and runtime files.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Default configuration values used when no config file exists.
// These establish the baseline behavior for a fresh installation.
const (
	// DefaultSocketPath is the default Unix Domain Socket path for daemon communication.
	// The ~ prefix is expanded to the user's home directory at runtime.
	DefaultSocketPath = "~/.astraxis/taskflow/taskflow.sock"

	// DefaultHTTPHost is the default TCP bind address for the HTTP API.
	// Restricted to localhost for security; only 127.0.0.1, localhost, and ::1 are allowed.
	DefaultHTTPHost = "127.0.0.1"

	// DefaultHTTPPort is the default TCP port for the HTTP API.
	DefaultHTTPPort = 19527

	// DefaultLogLevel is the default logging level for the daemon.
	// Valid values: "debug", "info", "warn", "error".
	DefaultLogLevel = "info"

	// DefaultDateFormat is the default date display format.
	DefaultDateFormat = "YYYY-MM-DD"
)

// Config represents the top-level application configuration.
// It is loaded from ~/.astraxis/taskflow/taskflow_config.json and controls
// daemon behavior, scheduling, display preferences, and user identity.
type Config struct {
	// User contains operator identity settings.
	User UserConfig `json:"user"`

	// TimeAliases maps semantic names (e.g. "work_start") to HH:MM times.
	// Referenced by scheduled_actions and reminder configurations.
	TimeAliases map[string]string `json:"time_aliases"`

	// ReminderDefaults holds global default reminder settings.
	// Can be overridden per-event or per-stage.
	ReminderDefaults ReminderDefaults `json:"reminder_defaults"`

	// ScheduledActions defines the built-in scheduled actions and their trigger times.
	ScheduledActions []ScheduledAction `json:"scheduled_actions"`

	// CustomActions defines user-defined shell commands triggered on schedule.
	CustomActions []CustomAction `json:"custom_actions"`

	// Daemon contains daemon process settings (socket, HTTP, logging).
	Daemon DaemonConfig `json:"daemon"`

	// Display contains terminal output preferences.
	Display DisplayConfig `json:"display"`
}

// UserConfig identifies the operator for activity logging purposes.
type UserConfig struct {
	// Name is the operator identifier recorded in activity logs.
	Name string `json:"name"`
}

// ReminderDefaults defines global default reminder behavior.
type ReminderDefaults struct {
	// Type is the default reminder type: "on_plan_date", "deadline", "daily", or "silent".
	Type string `json:"type"`

	// DeadlineAdvance is how long before deadline to trigger reminders (e.g. "1d").
	DeadlineAdvance string `json:"deadline_advance"`
}

// ScheduledAction binds a predefined action identifier to a trigger time.
// The trigger time is specified via either TimeAlias or Cron, not both.
type ScheduledAction struct {
	// Action is the predefined action name (e.g. "morning_reminder", "evening_review").
	Action string `json:"action"`

	// TimeAlias references a key in TimeAliases map (e.g. "work_start").
	// Mutually exclusive with Cron.
	TimeAlias string `json:"time_alias,omitempty"`

	// Cron is a standard 5-field cron expression for scheduling.
	// Mutually exclusive with TimeAlias.
	Cron string `json:"cron,omitempty"`
}

// CustomAction defines a user-provided shell command executed on a schedule.
type CustomAction struct {
	// Name is the action identifier, shown in logs and error messages.
	Name string `json:"name"`

	// Description is an optional human-readable explanation of what the action does.
	Description string `json:"description,omitempty"`

	// Command is the shell command to execute (run via "sh -c").
	Command string `json:"command"`

	// TimeAlias references a key in TimeAliases map for scheduling.
	// Mutually exclusive with Cron.
	TimeAlias string `json:"time_alias,omitempty"`

	// Cron is a standard 5-field cron expression for scheduling.
	// Mutually exclusive with TimeAlias.
	Cron string `json:"cron,omitempty"`

	// Timeout is the maximum execution time in seconds. Defaults to 30 if zero.
	Timeout int `json:"timeout,omitempty"`
}

// DaemonConfig contains settings for the daemon process (server + scheduler).
type DaemonConfig struct {
	// SocketPath is the UDS path for CLI-daemon communication. Supports ~ expansion.
	SocketPath string `json:"socket_path"`

	// HTTPEnabled controls whether the TCP HTTP listener is started.
	HTTPEnabled bool `json:"http_enabled"`

	// HTTPHost is the TCP bind address. Security-restricted to localhost addresses.
	HTTPHost string `json:"http_host"`

	// HTTPPort is the TCP port number for the HTTP API.
	HTTPPort int `json:"http_port"`

	// LogLevel controls daemon log verbosity: "debug", "info", "warn", "error".
	LogLevel string `json:"log_level"`
}

// DisplayConfig contains terminal output preferences.
type DisplayConfig struct {
	// NoColor disables ANSI color codes in CLI output when true.
	NoColor bool `json:"no_color"`

	// DateFormat specifies the date display pattern (e.g. "YYYY-MM-DD").
	DateFormat string `json:"date_format"`
}

// ConfigDir returns the configuration directory path (~/.astraxis/taskflow/).
// This is the root for config files, socket, PID file, and history.
func ConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".astraxis", "taskflow")
}

// ConfigPath returns the full path to the JSON configuration file.
func ConfigPath() string {
	return filepath.Join(ConfigDir(), "taskflow_config.json")
}

// DataDir returns the data directory path where the SQLite database is stored.
func DataDir() string {
	return filepath.Join(ConfigDir(), "data")
}

// DBPath returns the full path to the SQLite database file (data.db).
func DBPath() string {
	return filepath.Join(DataDir(), "data.db")
}

// ResolvedSocketPath returns the UDS socket path with ~ expanded to the
// actual home directory. Used by the daemon to create the socket file.
func (c *Config) ResolvedSocketPath() string {
	return ExpandPath(c.Daemon.SocketPath)
}

// PIDPath returns the full path to the daemon PID file.
// Used to detect whether a daemon process is already running.
func PIDPath() string {
	return filepath.Join(ConfigDir(), "taskflow.pid")
}

// HistoryPath returns the full path to the interactive shell command history file.
func HistoryPath() string {
	return filepath.Join(ConfigDir(), "history")
}

// ExpandPath replaces a leading ~ in path p with the user's home directory.
// If p does not start with ~, it is returned unchanged.
func ExpandPath(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// DefaultConfig returns a Config populated with built-in default values.
// These defaults represent a sensible first-run configuration:
//   - User "default_user"
//   - Work hours 09:00–16:30
//   - On-plan-date reminders with 1-day deadline advance
//   - Five scheduled actions (morning reminder, evening review, deadline warning,
//     overdue check, inbox digest)
//   - Daemon on UDS + TCP localhost:19527
//   - Info-level logging, colors enabled, YYYY-MM-DD dates
func DefaultConfig() *Config {
	return &Config{
		User: UserConfig{Name: "default_user"},
		TimeAliases: map[string]string{
			"work_start": "09:00",
			"work_end":   "16:30",
		},
		ReminderDefaults: ReminderDefaults{
			Type:            "on_plan_date",
			DeadlineAdvance: "1d",
		},
		ScheduledActions: []ScheduledAction{
			{Action: "morning_reminder", TimeAlias: "work_start"},
			{Action: "evening_review", TimeAlias: "work_end"},
			{Action: "deadline_warning", TimeAlias: "work_start"},
			{Action: "overdue_check", TimeAlias: "work_start"},
			{Action: "inbox_digest", TimeAlias: "work_end"},
		},
		CustomActions: []CustomAction{},
		Daemon: DaemonConfig{
			SocketPath:  DefaultSocketPath,
			HTTPEnabled: true,
			HTTPHost:    DefaultHTTPHost,
			HTTPPort:    DefaultHTTPPort,
			LogLevel:    DefaultLogLevel,
		},
		Display: DisplayConfig{
			NoColor:    false,
			DateFormat: DefaultDateFormat,
		},
	}
}

// LoadConfig loads the configuration from the JSON config file.
// If the file does not exist, it creates a new one with default values.
//
// Returns:
//   - *Config: the loaded or newly created configuration
//   - bool: true if this was a first-run (file did not exist)
//   - error: non-nil if reading, parsing, or creating the file failed
func LoadConfig() (*Config, bool, error) {
	path := ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg := DefaultConfig()
			if err := SaveConfig(cfg); err != nil {
				return nil, false, fmt.Errorf("创建默认配置文件失败: %w", err)
			}
			return cfg, true, nil
		}
		return nil, false, fmt.Errorf("读取配置文件失败: %w", err)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, false, fmt.Errorf("解析配置文件失败: %w", err)
	}
	return cfg, false, nil
}

// SaveConfig writes the configuration to the JSON config file.
// It creates the config directory if it does not exist (permissions 0700).
// The file is written with permissions 0600 (owner read/write only).
func SaveConfig(cfg *Config) error {
	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigPath(), data, 0600)
}

// ResolveTimeAlias looks up a semantic time name (e.g. "work_start") in the
// TimeAliases map and returns the corresponding HH:MM string.
// Returns a ValidationError if the alias is not defined.
func (c *Config) ResolveTimeAlias(alias string) (string, error) {
	if t, ok := c.TimeAliases[alias]; ok {
		return t, nil
	}
	return "", ValidationErrorf("时间别名 %s 未在配置中定义", alias)
}

// GetScheduledActionTime resolves the effective trigger time for a ScheduledAction.
// If the action has a Cron expression, it is returned directly.
// If it has a TimeAlias, the alias is resolved to an HH:MM time string.
// Returns an error if neither is configured.
func (c *Config) GetScheduledActionTime(sa ScheduledAction) (string, error) {
	if sa.Cron != "" {
		return sa.Cron, nil
	}
	if sa.TimeAlias != "" {
		return c.ResolveTimeAlias(sa.TimeAlias)
	}
	return "", fmt.Errorf("调度动作 %s 未配置时间", sa.Action)
}

// PrintFirstRunMessage displays a user-friendly summary of the default
// configuration created on first run. It lists all default values and
// explains how to modify them via config file editing or CLI commands.
func PrintFirstRunMessage() {
	fmt.Println()
	fmt.Println("═══ 首次运行 ═══")
	fmt.Println()
	fmt.Println("未检测到配置文件，已使用内置默认值生成配置文件。")
	fmt.Println()
	fmt.Printf("配置文件位置: %s\n", ConfigPath())
	fmt.Println()
	fmt.Println("当前默认配置:")
	fmt.Println("  · 用户名: default_user（记录在操作日志中的标识）")
	fmt.Println("  · 上班时间: 09:00（绑定早间提醒、截止预警等动作）")
	fmt.Println("  · 下班时间: 16:30（绑定下班前回顾等动作）")
	fmt.Println("  · 默认提醒: 计划日提醒（阶段计划日期当天提醒）")
	fmt.Println("  · 截止提前量: 1天（截止前提醒的默认提前时间）")
	fmt.Println("  · 调度动作: 早间提醒、下班前回顾、截止预警、超期检查、站内信汇总")
	fmt.Println("  · 守护进程: UDS 通信，HTTP 监听 127.0.0.1:19527")
	fmt.Println("  · 日志级别: info")
	fmt.Println("  · 颜色输出: 开启")
	fmt.Println("  · 日期格式: YYYY-MM-DD")
	fmt.Println()
	fmt.Println("修改配置:")
	fmt.Println("  · 直接编辑配置文件")
	fmt.Println("  · 或使用命令: taskflow config set <配置项> <值>")
	fmt.Println()
	fmt.Println("═══════════════")
	fmt.Println()
}
