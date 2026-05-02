package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultSocketPath = "~/.astraxis/taskflow/taskflow.sock"
	DefaultHTTPHost   = "127.0.0.1"
	DefaultHTTPPort   = 19527
	DefaultLogLevel   = "info"
	DefaultDateFormat = "YYYY-MM-DD"
)

// Config represents the application configuration.
type Config struct {
	User             UserConfig         `json:"user"`
	TimeAliases      map[string]string  `json:"time_aliases"`
	ReminderDefaults ReminderDefaults   `json:"reminder_defaults"`
	ScheduledActions []ScheduledAction  `json:"scheduled_actions"`
	CustomActions    []CustomAction     `json:"custom_actions"`
	Daemon           DaemonConfig       `json:"daemon"`
	Display          DisplayConfig      `json:"display"`
}

type UserConfig struct {
	Name string `json:"name"`
}

type ReminderDefaults struct {
	Type            string `json:"type"`
	DeadlineAdvance string `json:"deadline_advance"`
}

type ScheduledAction struct {
	Action    string `json:"action"`
	TimeAlias string `json:"time_alias,omitempty"`
	Cron      string `json:"cron,omitempty"`
}

type CustomAction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Command     string `json:"command"`
	TimeAlias   string `json:"time_alias,omitempty"`
	Cron        string `json:"cron,omitempty"`
	Timeout     int    `json:"timeout,omitempty"`
}

type DaemonConfig struct {
	SocketPath  string `json:"socket_path"`
	HTTPEnabled bool   `json:"http_enabled"`
	HTTPHost    string `json:"http_host"`
	HTTPPort    int    `json:"http_port"`
	LogLevel    string `json:"log_level"`
}

type DisplayConfig struct {
	NoColor    bool   `json:"no_color"`
	DateFormat string `json:"date_format"`
}

// ConfigDir returns the configuration directory path.
func ConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".astraxis", "taskflow")
}

// ConfigPath returns the config file path.
func ConfigPath() string {
	return filepath.Join(ConfigDir(), "taskflow_config.json")
}

// DataDir returns the data directory path.
func DataDir() string {
	return filepath.Join(ConfigDir(), "data")
}

// DBPath returns the database file path.
func DBPath() string {
	return filepath.Join(DataDir(), "data.db")
}

// SocketPath returns the UDS socket path with ~ expanded.
func (c *Config) ResolvedSocketPath() string {
	return ExpandPath(c.Daemon.SocketPath)
}

// PIDPath returns the PID file path.
func PIDPath() string {
	return filepath.Join(ConfigDir(), "taskflow.pid")
}

// HistoryPath returns the history file path.
func HistoryPath() string {
	return filepath.Join(ConfigDir(), "history")
}

// ExpandPath expands ~ to home directory.
func ExpandPath(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// DefaultConfig returns the default configuration.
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

// LoadConfig loads configuration from file, creating default if not exists.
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

// SaveConfig saves configuration to file.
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

// ResolveTimeAlias resolves a time alias to actual time string.
func (c *Config) ResolveTimeAlias(alias string) (string, error) {
	if t, ok := c.TimeAliases[alias]; ok {
		return t, nil
	}
	return "", ValidationErrorf("时间别名 %s 未在配置中定义", alias)
}

// GetScheduledActionTime returns the resolved time for a scheduled action.
func (c *Config) GetScheduledActionTime(sa ScheduledAction) (string, error) {
	if sa.Cron != "" {
		return sa.Cron, nil
	}
	if sa.TimeAlias != "" {
		return c.ResolveTimeAlias(sa.TimeAlias)
	}
	return "", fmt.Errorf("调度动作 %s 未配置时间", sa.Action)
}

// PrintFirstRunMessage prints the first-run configuration message.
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
