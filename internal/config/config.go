package config

import (
	"encoding/json"
	"fmt"
	"os"
)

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
// 返回对应的 HH:MM 字符串。若别名未定义，返回错误。
func (c *Config) ResolveTimeAlias(alias string) (string, error) {
	if t, ok := c.TimeAliases[alias]; ok {
		return t, nil
	}
	return "", fmt.Errorf("时间别名 %s 未在配置中定义", alias)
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
