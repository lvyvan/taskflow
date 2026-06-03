package cronutil

import (
	"testing"
	"time"
)

func TestCalendarRuleToCron(t *testing.T) {
	tests := []struct {
		rule string
		want string
	}{
		{"daily", "0 0 * * *"},
		{"weekdays", "0 0 * * 1-5"},
		{"weekends", "0 0 * * 0,6"},
		{"mon", "0 0 * * 1"},
		{"tue", "0 0 * * 2"},
		{"wed", "0 0 * * 3"},
		{"thu", "0 0 * * 4"},
		{"fri", "0 0 * * 5"},
		{"sat", "0 0 * * 6"},
		{"sun", "0 0 * * 0"},
		{"monthly:first", "0 0 1 * *"},
		{"monthly:15", "0 0 15 * *"},
		{"quarterly", "0 0 1 1,4,7,10 *"},
		{"yearly", "0 0 1 1 *"},
		{"biweekly", "0 0 1,15 * *"},
		{"monthly:last", ""}, // 特殊处理，返回空
		{"invalid_rule", ""},
		{"*/5 * * * *", "*/5 * * * *"}, // 原始 cron 表达式
	}
	for _, tt := range tests {
		got := CalendarRuleToCron(tt.rule)
		if got != tt.want {
			t.Errorf("CalendarRuleToCron(%q) = %q, want %q", tt.rule, got, tt.want)
		}
	}
}

func TestNextCronDate(t *testing.T) {
	tests := []struct {
		rule      string
		afterDate string
		wantEmpty bool
	}{
		{"daily", "2026-06-01", false},
		{"weekdays", "2026-06-01", false},
		{"monthly:first", "2026-06-15", false},
		{"monthly:15", "2026-06-01", false},
		{"monthly:last", "2026-06-01", false},
		{"yearly", "2026-06-01", false},
		{"invalid_rule", "2026-06-01", true},
		{"daily", "bad-date", true},
	}
	for _, tt := range tests {
		got := NextCronDate(tt.rule, tt.afterDate)
		if tt.wantEmpty && got != "" {
			t.Errorf("NextCronDate(%q, %q) = %q, 期望空", tt.rule, tt.afterDate, got)
		}
		if !tt.wantEmpty && got == "" {
			t.Errorf("NextCronDate(%q, %q) 返回空，期望非空", tt.rule, tt.afterDate)
		}
	}
}

func TestNextCronDate_EmptyAfterDate(t *testing.T) {
	// 空 afterDate 应使用今天
	got := NextCronDate("daily", "")
	if got == "" {
		t.Error("NextCronDate('daily', '') 不应返回空")
	}
}

func TestNextMonthlyLast(t *testing.T) {
	tests := []struct {
		after time.Time
		want  string
	}{
		{time.Date(2026, 6, 1, 0, 0, 0, 0, time.Local), "2026-06-30"},
		{time.Date(2026, 6, 30, 0, 0, 0, 0, time.Local), "2026-07-31"},
		{time.Date(2026, 1, 15, 0, 0, 0, 0, time.Local), "2026-01-31"},
		{time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local), "2026-02-28"},
	}
	for _, tt := range tests {
		got := NextMonthlyLast(tt.after)
		if got != tt.want {
			t.Errorf("NextMonthlyLast(%v) = %s, want %s", tt.after, got, tt.want)
		}
	}
}
