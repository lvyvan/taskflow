package model

// validTransitions 定义允许的事件状态转换。
var validTransitions = map[EventStatus]map[EventStatus]bool{
	StatusPending:            {StatusActive: true, StatusAbandoned: true},
	StatusActive:             {StatusPaused: true, StatusAwaitingCompletion: true, StatusAbandoned: true},
	StatusPaused:             {StatusActive: true, StatusAbandoned: true},
	StatusAwaitingCompletion: {StatusCompleted: true, StatusJumped: true, StatusAbandoned: true, StatusActive: true},
}

// terminalStates 列出最终且不可变更的事件状态。
var terminalStates = map[EventStatus]bool{
	StatusCompleted: true,
	StatusJumped:    true,
	StatusAbandoned: true,
}

// stageTerminalStates 列出阶段的终态。
var stageTerminalStates = map[StageStatus]bool{
	StageCompleted: true,
	StageSkipped:   true,
}

// CanTransition 报告事件是否可以从状态 from 转换为 to。
func CanTransition(from, to EventStatus) bool {
	if terminalStates[from] {
		return false
	}
	targets, ok := validTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

// IsTerminal 报告状态 s 是否为终态。
func IsTerminal(s EventStatus) bool {
	return terminalStates[s]
}

// IsStageTerminal 报告状态 s 是否为阶段终态。
func IsStageTerminal(s StageStatus) bool {
	return stageTerminalStates[s]
}
