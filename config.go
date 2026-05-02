// Package main 实现 TaskFlow 个人事项管理工具。
// 本文件负责应用配置的加载、保存、时间别名解析，
// 以及数据目录、配置文件和运行时文件的路径管理。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 无配置文件时使用的默认值，建立全新安装的基准行为。
const (
	// DefaultSocketPath 是守护进程通信使用的默认 Unix Domain Socket 路径。
	// 运行时 ~ 前缀会扩展为用户主目录。
	DefaultSocketPath = "~/.astraxis/taskflow/taskflow.sock"

	// DefaultHTTPHost 是 HTTP API 的默认 TCP 绑定地址。
	// 仅允许 localhost 以确保安全，只接受 127.0.0.1、localhost 和 ::1。
	DefaultHTTPHost = "127.0.0.1"

	// DefaultHTTPPort 是 HTTP API 的默认 TCP 端口。
	DefaultHTTPPort = 19527

	// DefaultLogLevel 是守护进程的默认日志级别。
	// 有效值："debug"、"info"、"warn"、"error"。
	DefaultLogLevel = "info"

	// DefaultDateFormat 是默认的日期显示格式。
	DefaultDateFormat = "YYYY-MM-DD"
)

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

// ConfigDir 返回配置目录路径（~/.astraxis/taskflow/）。
// 这是配置文件、socket、PID 文件和历史记录的根目录。
func ConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".astraxis", "taskflow")
}

// ConfigPath 返回 JSON 配置文件的完整路径。
func ConfigPath() string {
	return filepath.Join(ConfigDir(), "taskflow_config.json")
}

// DataDir 返回存储 SQLite 数据库的数据目录路径。
func DataDir() string {
	return filepath.Join(ConfigDir(), "data")
}

// DBPath 返回 SQLite 数据库文件的完整路径（data.db）。
func DBPath() string {
	return filepath.Join(DataDir(), "data.db")
}

// ResolvedSocketPath 返回 UDS socket 路径，~ 已展开为实际主目录。
// 供守护进程创建 socket 文件时使用。
func (c *Config) ResolvedSocketPath() string {
	return ExpandPath(c.Daemon.SocketPath)
}

// PIDPath 返回守护进程 PID 文件的完整路径。
// 用于检测守护进程是否已在运行。
func PIDPath() string {
	return filepath.Join(ConfigDir(), "taskflow.pid")
}

// HistoryPath 返回交互式 shell 命令历史文件的完整路径。
func HistoryPath() string {
	return filepath.Join(ConfigDir(), "history")
}

// ExpandPath 将路径 p 中的前导 ~ 替换为用户主目录。
// 若 p 不以 ~ 开头，则原样返回。
func ExpandPath(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// DefaultConfig 返回填充了内置默认值的 Config。
// 这些默认值代表合理的首次运行配置：
//   - 用户名 "default_user"
//   - 工作时间 09:00–16:30
//   - 计划日提醒，截止提前 1 天
//   - 五个调度动作（早间提醒、下班前回顾、截止预警、超期检查、站内信汇总）
//   - 守护进程 UDS + TCP localhost:19527
//   - info 级日志，颜色开启，YYYY-MM-DD 日期格式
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

// LoadConfig 从 JSON 配置文件加载配置。
// 若文件不存在，使用默认值创建新配置文件。
//
// 返回值：
//   - *Config：加载的或新创建的配置
//   - bool：true 表示首次运行（文件不存在）
//   - error：读取、解析或创建文件失败时非 nil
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

// SaveConfig 将配置写入 JSON 配置文件。
// 若配置目录不存在则创建（权限 0700）。
// 文件以权限 0600 写入（仅所有者可读写）。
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

// ResolveTimeAlias 在 TimeAliases 映射中查找语义时间名称（如 "work_start"），
// 返回对应的 HH:MM 字符串。若别名未定义，返回 ValidationError。
func (c *Config) ResolveTimeAlias(alias string) (string, error) {
	if t, ok := c.TimeAliases[alias]; ok {
		return t, nil
	}
	return "", ValidationErrorf("时间别名 %s 未在配置中定义", alias)
}

// GetScheduledActionTime 解析 ScheduledAction 的有效触发时间。
// 若动作有 Cron 表达式，直接返回。
// 若有 TimeAlias，将别名解析为 HH:MM 时间字符串。
// 两者均未配置时返回错误。
func (c *Config) GetScheduledActionTime(sa ScheduledAction) (string, error) {
	if sa.Cron != "" {
		return sa.Cron, nil
	}
	if sa.TimeAlias != "" {
		return c.ResolveTimeAlias(sa.TimeAlias)
	}
	return "", fmt.Errorf("调度动作 %s 未配置时间", sa.Action)
}

// PrintFirstRunMessage 显示首次运行创建的默认配置的用户友好摘要。
// 列出所有默认值并说明如何通过配置文件编辑或 CLI 命令修改。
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
