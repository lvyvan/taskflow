package model

import "testing"

func TestCanTransition(t *testing.T) {
	// 所有合法转换
	valid := []struct {
		from, to EventStatus
	}{
		{StatusPending, StatusActive},
		{StatusPending, StatusAbandoned},
		{StatusActive, StatusPaused},
		{StatusActive, StatusAwaitingCompletion},
		{StatusActive, StatusAbandoned},
		{StatusPaused, StatusActive},
		{StatusPaused, StatusAbandoned},
		{StatusAwaitingCompletion, StatusCompleted},
		{StatusAwaitingCompletion, StatusJumped},
		{StatusAwaitingCompletion, StatusAbandoned},
		{StatusAwaitingCompletion, StatusActive},
	}
	for _, tc := range valid {
		if !CanTransition(tc.from, tc.to) {
			t.Errorf("期望 %s -> %s 为合法转换，实际返回 false", tc.from, tc.to)
		}
	}

	// 所有非法转换
	invalid := []struct {
		from, to EventStatus
	}{
		{StatusPending, StatusCompleted},
		{StatusPending, StatusJumped},
		{StatusPending, StatusPaused},
		{StatusPending, StatusAwaitingCompletion},
		{StatusActive, StatusCompleted},
		{StatusActive, StatusJumped},
		{StatusActive, StatusPending},
		{StatusPaused, StatusCompleted},
		{StatusPaused, StatusJumped},
		{StatusPaused, StatusPending},
		{StatusPaused, StatusAwaitingCompletion},
	}
	for _, tc := range invalid {
		if CanTransition(tc.from, tc.to) {
			t.Errorf("期望 %s -> %s 为非法转换，实际返回 true", tc.from, tc.to)
		}
	}
}

func TestCanTransition_TerminalStates(t *testing.T) {
	terminals := []EventStatus{StatusCompleted, StatusJumped, StatusAbandoned}
	all := []EventStatus{
		StatusPending, StatusActive, StatusPaused, StatusAwaitingCompletion,
		StatusCompleted, StatusJumped, StatusAbandoned,
	}
	for _, from := range terminals {
		for _, to := range all {
			if CanTransition(from, to) {
				t.Errorf("终态 %s 不应允许转换到 %s", from, to)
			}
		}
	}
}

func TestIsTerminal(t *testing.T) {
	terminals := map[EventStatus]bool{
		StatusCompleted: true,
		StatusJumped:    true,
		StatusAbandoned: true,
	}
	for _, s := range []EventStatus{
		StatusPending, StatusActive, StatusPaused, StatusAwaitingCompletion,
		StatusCompleted, StatusJumped, StatusAbandoned,
	} {
		got := IsTerminal(s)
		want := terminals[s]
		if got != want {
			t.Errorf("IsTerminal(%s) = %v, 期望 %v", s, got, want)
		}
	}
}

func TestIsStageTerminal(t *testing.T) {
	if !IsStageTerminal(StageCompleted) {
		t.Error("StageCompleted 应为终态")
	}
	if !IsStageTerminal(StageSkipped) {
		t.Error("StageSkipped 应为终态")
	}
	if IsStageTerminal(StagePending) {
		t.Error("StagePending 不应为终态")
	}
	if IsStageTerminal(StageActive) {
		t.Error("StageActive 不应为终态")
	}
}
