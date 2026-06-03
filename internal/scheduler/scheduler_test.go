package scheduler

import "testing"

func TestTimeAliasToCron(t *testing.T) {
	tests := []struct {
		alias string
		want  string
	}{
		{"09:00", "00 09 * * *"},
		{"16:30", "30 16 * * *"},
		{"00:00", "00 00 * * *"},
		{"23:59", "59 23 * * *"},
		{"invalid", "invalid"}, // 不是 HH:MM 格式，原样返回
		{"1:30", "1:30"},       // 长度不对，原样返回
		{"0900", "0900"},       // 缺少冒号，原样返回
	}
	for _, tt := range tests {
		got := TimeAliasToCron(tt.alias)
		if got != tt.want {
			t.Errorf("TimeAliasToCron(%q) = %q, want %q", tt.alias, got, tt.want)
		}
	}
}
