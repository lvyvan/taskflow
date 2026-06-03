package config

import (
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.User.Name != "default_user" {
		t.Errorf("期望用户名 default_user，实际 %s", cfg.User.Name)
	}
	if cfg.Daemon.HTTPPort != DefaultHTTPPort {
		t.Errorf("期望端口 %d，实际 %d", DefaultHTTPPort, cfg.Daemon.HTTPPort)
	}
	if cfg.Daemon.LogLevel != DefaultLogLevel {
		t.Errorf("期望日志级别 %s，实际 %s", DefaultLogLevel, cfg.Daemon.LogLevel)
	}
	if len(cfg.ScheduledActions) == 0 {
		t.Error("默认调度动作不应为空")
	}
	if len(cfg.TimeAliases) == 0 {
		t.Error("默认时间别名不应为空")
	}
}

func TestResolveTimeAlias(t *testing.T) {
	cfg := DefaultConfig()

	tests := []struct {
		alias   string
		want    string
		wantErr bool
	}{
		{"work_start", "09:00", false},
		{"work_end", "16:30", false},
		{"nonexistent", "", true},
	}
	for _, tt := range tests {
		got, err := cfg.ResolveTimeAlias(tt.alias)
		if (err != nil) != tt.wantErr {
			t.Errorf("ResolveTimeAlias(%s) error = %v, wantErr %v", tt.alias, err, tt.wantErr)
		}
		if got != tt.want {
			t.Errorf("ResolveTimeAlias(%s) = %s, want %s", tt.alias, got, tt.want)
		}
	}
}

func TestGetScheduledActionTime(t *testing.T) {
	cfg := DefaultConfig()

	// 通过 TimeAlias
	sa := ScheduledAction{Action: "test", TimeAlias: "work_start"}
	time, err := cfg.GetScheduledActionTime(sa)
	if err != nil {
		t.Fatalf("GetScheduledActionTime 通过 TimeAlias 失败: %v", err)
	}
	if time != "09:00" {
		t.Errorf("期望 09:00，实际 %s", time)
	}

	// 通过 Cron
	sa2 := ScheduledAction{Action: "test2", Cron: "*/5 * * * *"}
	time2, err := cfg.GetScheduledActionTime(sa2)
	if err != nil {
		t.Fatalf("GetScheduledActionTime 通过 Cron 失败: %v", err)
	}
	if time2 != "*/5 * * * *" {
		t.Errorf("期望 */5 * * * *，实际 %s", time2)
	}

	// 无配置
	sa3 := ScheduledAction{Action: "test3"}
	_, err = cfg.GetScheduledActionTime(sa3)
	if err == nil {
		t.Error("无配置时应返回错误")
	}
}

func TestLoadConfig_FirstRun(t *testing.T) {
	// LoadConfig 使用固定路径 ConfigPath()，无法在测试中隔离
	// 验证 LoadConfig 返回非 nil 配置即可
	cfg, firstRun, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig 失败: %v", err)
	}
	if cfg == nil {
		t.Fatal("LoadConfig 返回 nil 配置")
	}
	// firstRun 取决于配置文件是否已存在，不做断言
	_ = firstRun
}

func TestExpandPath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"/absolute/path", "/absolute/path"},
		{"~/relative", ""},
	}
	for _, tt := range tests {
		got := ExpandPath(tt.input)
		if tt.input == "/absolute/path" && got != "/absolute/path" {
			t.Errorf("ExpandPath(%s) = %s, want %s", tt.input, got, tt.want)
		}
	}
}

func TestEnsureDir(t *testing.T) {
	// 不应 panic
	EnsureDir()
}

func TestConfigPaths(t *testing.T) {
	// 验证路径函数不返回空
	if ConfigPath() == "" {
		t.Error("ConfigPath 不应为空")
	}
	if ConfigDir() == "" {
		t.Error("ConfigDir 不应为空")
	}
	if PIDPath() == "" {
		t.Error("PIDPath 不应为空")
	}
	if HistoryPath() == "" {
		t.Error("HistoryPath 不应为空")
	}
}
