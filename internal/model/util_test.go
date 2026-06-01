package model

import (
	"strings"
	"testing"
)

func TestPriorityMarker(t *testing.T) {
	tests := []struct {
		important, urgent int
		want              string
	}{
		{1, 1, "[!!]"},
		{1, 0, "[!-]"},
		{0, 1, "[-!]"},
		{0, 0, "[-]"},
	}
	for _, tc := range tests {
		got := PriorityMarker(tc.important, tc.urgent)
		if got != tc.want {
			t.Errorf("PriorityMarker(%d, %d) = %q, 期望 %q", tc.important, tc.urgent, got, tc.want)
		}
	}
}

func TestDaysBetween(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"2025-01-01", "2025-01-02", 1},
		{"2025-01-01", "2025-01-01", 0},
		{"2025-01-01", "2025-02-01", 31},
		{"2025-12-31", "2026-01-01", 1},
		{"invalid", "2025-01-01", 0},
		{"2025-01-01", "invalid", 0},
	}
	for _, tc := range tests {
		got := DaysBetween(tc.a, tc.b)
		if got != tc.want {
			t.Errorf("DaysBetween(%q, %q) = %d, 期望 %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSanitizeFTSQuery(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", `"hello"`},
		{`hello "world"`, `"hello world"`},
		{`test (parentheses)`, `"test parentheses"`},
		{`star*plus+minus-tilde~colon:`, `"starplusminustildecolon"`},
		{"  spaces  ", `"spaces"`},
		{"", ""},
		{`"'()*+-:~`, ""},
	}
	for _, tc := range tests {
		got := SanitizeFTSQuery(tc.input)
		if got != tc.want {
			t.Errorf("SanitizeFTSQuery(%q) = %q, 期望 %q", tc.input, got, tc.want)
		}
	}
}

func TestParseJSONStringArray(t *testing.T) {
	// 空字符串
	if arr := ParseJSONStringArray(""); arr != nil {
		t.Errorf("空字符串应返回 nil, 实际返回 %v", arr)
	}

	// 正常 JSON
	arr := ParseJSONStringArray(`["a","b","c"]`)
	if len(arr) != 3 || arr[0] != "a" || arr[1] != "b" || arr[2] != "c" {
		t.Errorf("解析结果不符合预期: %v", arr)
	}

	// 无效 JSON
	arr = ParseJSONStringArray("not json")
	if arr != nil {
		t.Errorf("无效 JSON 应返回 nil, 实际返回 %v", arr)
	}
}

func TestFormatLogEntry(t *testing.T) {
	entry := FormatLogEntry("测试内容")
	// 验证格式：【timestamp】内容
	if len(entry) < 5 || !strings.HasPrefix(entry, "【") {
		t.Errorf("格式不符合预期: %q", entry)
	}
	// 验证包含内容
	if !strings.Contains(entry, "测试内容") {
		t.Errorf("应包含 '测试内容': %q", entry)
	}
}


func TestParseDuration(t *testing.T) {
	tests := []struct {
		input string
		days  int
		err   bool
	}{
		{"1d", 1, false},
		{"7d", 7, false},
		{"30d", 30, false},
		{"0d", 0, false},
		{"abc", 0, true},
		{"7", 0, true},
		{"", 0, true},
	}
	for _, tc := range tests {
		days, err := ParseDuration(tc.input)
		if tc.err && err == nil {
			t.Errorf("ParseDuration(%q) 应返回错误", tc.input)
		}
		if !tc.err && err != nil {
			t.Errorf("ParseDuration(%q) 不应返回错误: %v", tc.input, err)
		}
		if days != tc.days {
			t.Errorf("ParseDuration(%q) = %d, 期望 %d", tc.input, days, tc.days)
		}
	}
}

func TestToJSONString(t *testing.T) {
	s := ToJSONString([]string{"a", "b"})
	if s != `["a","b"]` {
		t.Errorf("ToJSONString = %q, 期望 [\"a\",\"b\"]", s)
	}

	s = ToJSONString(nil)
	if s != "null" {
		t.Errorf("ToJSONString(nil) = %q, 期望 null", s)
	}
}

func TestValidateCategory(t *testing.T) {
	valid := []string{"work", "study", "exercise", "life"}
	for _, c := range valid {
		if err := ValidateCategory(c); err != nil {
			t.Errorf("ValidateCategory(%q) 应通过: %v", c, err)
		}
	}
	if err := ValidateCategory("invalid"); err == nil {
		t.Error("ValidateCategory(\"invalid\") 应返回错误")
	}
}

func TestValidateEventType(t *testing.T) {
	if err := ValidateEventType("once"); err != nil {
		t.Errorf("ValidateEventType(\"once\") 应通过: %v", err)
	}
	if err := ValidateEventType("recurring"); err != nil {
		t.Errorf("ValidateEventType(\"recurring\") 应通过: %v", err)
	}
	if err := ValidateEventType("invalid"); err == nil {
		t.Error("ValidateEventType(\"invalid\") 应返回错误")
	}
}

func TestValidateEventStatus(t *testing.T) {
	valid := []string{"pending", "active", "paused", "awaiting_completion", "completed", "jumped", "abandoned"}
	for _, s := range valid {
		if err := ValidateEventStatus(s); err != nil {
			t.Errorf("ValidateEventStatus(%q) 应通过: %v", s, err)
		}
	}
	if err := ValidateEventStatus("invalid"); err == nil {
		t.Error("ValidateEventStatus(\"invalid\") 应返回错误")
	}
}
