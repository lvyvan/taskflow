package store

import (
	"testing"

	"taskflow/internal/model"
)

// --- CreateEvent 测试 ---

func TestCreateEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := &model.Event{
		Name:     "测试事件",
		Category: model.CatWork,
		Type:     model.TypeOnce,
	}
	created, appErr := st.CreateEvent(e, nil, "test")
	if appErr != nil {
		t.Fatalf("创建事件失败: %v", appErr)
	}
	if created.ID == 0 {
		t.Error("创建后 ID 不应为 0")
	}
	if created.Name != "测试事件" {
		t.Errorf("名称不匹配: %s", created.Name)
	}
	if created.Status != model.StatusActive {
		t.Errorf("无 plan_start_date 时状态应为 active, 实际: %s", created.Status)
	}
}

func TestCreateEvent_AutoDeadline(t *testing.T) {
	st := setupTestDB(t)

	// once 类型：无 deadline 时自动 +30 天
	e1 := &model.Event{Name: "once事件", Category: model.CatWork, Type: model.TypeOnce}
	c1, _ := st.CreateEvent(e1, nil, "test")
	if c1.Deadline == "" {
		t.Error("once 事件应自动分配 deadline")
	}

	// recurring 类型：无 deadline 时自动 +1 年
	e2 := &model.Event{Name: "recurring事件", Category: model.CatWork, Type: model.TypeRecurring}
	c2, _ := st.CreateEvent(e2, nil, "test")
	if c2.Deadline == "" {
		t.Error("recurring 事件应自动分配 deadline")
	}
}

func TestCreateEvent_FuturePlanDate(t *testing.T) {
	st := setupTestDB(t)
	e := &model.Event{
		Name:          "未来事件",
		Category:      model.CatWork,
		Type:          model.TypeOnce,
		PlanStartDate: "2099-12-31",
	}
	created, appErr := st.CreateEvent(e, nil, "test")
	if appErr != nil {
		t.Fatalf("创建事件失败: %v", appErr)
	}
	if created.Status != model.StatusPending {
		t.Errorf("未来 plan_start_date 应为 pending, 实际: %s", created.Status)
	}
}

func TestCreateEvent_ValidationErrors(t *testing.T) {
	st := setupTestDB(t)

	// 空名称
	_, err := st.CreateEvent(&model.Event{Name: "", Category: model.CatWork, Type: model.TypeOnce}, nil, "test")
	if err == nil {
		t.Error("空名称应返回错误")
	}

	// 无效分类
	_, err = st.CreateEvent(&model.Event{Name: "test", Category: "invalid", Type: model.TypeOnce}, nil, "test")
	if err == nil {
		t.Error("无效分类应返回错误")
	}

	// 无效类型
	_, err = st.CreateEvent(&model.Event{Name: "test", Category: model.CatWork, Type: "invalid"}, nil, "test")
	if err == nil {
		t.Error("无效类型应返回错误")
	}
}

// --- GetEvent 测试 ---

func TestGetEvent_NotFound(t *testing.T) {
	st := setupTestDB(t)
	_, err := st.GetEvent(99999)
	if err == nil {
		t.Error("不存在的事件应返回错误")
	}
	if err.Code != model.ErrNotFound {
		t.Errorf("应返回 NotFound 错误, 实际: %v", err)
	}
}

func TestGetEvent_SoftDeleted(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "待删除", model.CatWork, model.TypeOnce, 0, 0)
	st.DeleteEvent(e.ID, "test")
	_, err := st.GetEvent(e.ID)
	if err == nil {
		t.Error("软删除的事件应返回 NotFound")
	}
}

// --- ChangeEventStatus 测试 ---

func TestChangeEventStatus_ValidTransitions(t *testing.T) {
	st := setupTestDB(t)

	// pending -> active
	e := createTestEvent(t, st, "pending事件", model.CatWork, model.TypeOnce, 0, 0)
	// 手动设为 pending（因为 CreateEvent 会自动设为 active）
	st.db.Exec("UPDATE events SET status='pending' WHERE id=?", e.ID)

	err := st.ChangeEventStatus(e.ID, model.StatusActive, "test")
	if err != nil {
		t.Errorf("pending -> active 应成功: %v", err)
	}

	// active -> paused
	err = st.ChangeEventStatus(e.ID, model.StatusPaused, "test")
	if err != nil {
		t.Errorf("active -> paused 应成功: %v", err)
	}

	// paused -> active
	err = st.ChangeEventStatus(e.ID, model.StatusActive, "test")
	if err != nil {
		t.Errorf("paused -> active 应成功: %v", err)
	}
	// 注意: active -> awaiting_completion 由系统自动触发，不可手动设置（见 BlockAwaitingCompletion 测试）
}

func TestChangeEventStatus_InvalidTransitions(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "active事件", model.CatWork, model.TypeOnce, 0, 0)
	// 状态已是 active

	// active -> pending（非法）
	err := st.ChangeEventStatus(e.ID, model.StatusPending, "test")
	if err == nil {
		t.Error("active -> pending 应失败")
	}

	// active -> completed（非法）
	err = st.ChangeEventStatus(e.ID, model.StatusCompleted, "test")
	if err == nil {
		t.Error("active -> completed 应失败")
	}
}

func TestChangeEventStatus_TerminalState(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "终态事件", model.CatWork, model.TypeOnce, 0, 0)

	// active -> awaiting_completion -> completed
	st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")
	st.CompleteEvent(e.ID, "完成", "test")

	// 终态不能变更
	err := st.ChangeEventStatus(e.ID, model.StatusActive, "test")
	if err == nil {
		t.Error("终态事件不应允许状态变更")
	}
}

func TestChangeEventStatus_BlockAwaitingCompletion(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "手动设awaiting", model.CatWork, model.TypeOnce, 0, 0)

	// 手动设置 awaiting_completion 应被拒绝
	err := st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")
	if err == nil {
		t.Error("手动设置 awaiting_completion 应被拒绝")
	}
}

// --- JumpEvent + 跳转环检测 ---

func TestJumpEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "源事件", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "目标事件", model.CatWork, model.TypeOnce, 0, 0)

	// 先转到 awaiting_completion
	st.ChangeEventStatus(e1.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e1.ID, []int64{e2.ID}, "测试跳转", "跳转结论", "test")
	if err != nil {
		t.Errorf("跳转应成功: %v", err)
	}

	// 验证状态
	got, _ := st.GetEvent(e1.ID)
	if got.Status != model.StatusJumped {
		t.Errorf("跳转后状态应为 jumped, 实际: %s", got.Status)
	}
}

func TestJumpEvent_SelfJump(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "自跳事件", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e.ID, []int64{e.ID}, "自跳", "结论", "test")
	if err == nil {
		t.Error("自跳应被拒绝")
	}
}

func TestJumpEvent_SimpleCycle(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "事件A", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "事件B", model.CatWork, model.TypeOnce, 0, 0)

	// e2 跳转到 e1
	st.ChangeEventStatus(e2.ID, model.StatusAwaitingCompletion, "test")
	st.JumpEvent(e2.ID, []int64{e1.ID}, "B跳A", "结论", "test")

	// e1 试图跳转到 e2（形成环）
	st.ChangeEventStatus(e1.ID, model.StatusAwaitingCompletion, "test")
	err := st.JumpEvent(e1.ID, []int64{e2.ID}, "A跳B", "结论", "test")
	if err == nil {
		t.Error("简单环 A->B->A 应被检测并拒绝")
	}
}

func TestJumpEvent_EmptyTargets(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "空目标", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e.ID, []int64{}, "原因", "结论", "test")
	if err == nil {
		t.Error("空 targets 应被拒绝")
	}
}

func TestJumpEvent_EmptyReason(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "事件1", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "事件2", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e1.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e1.ID, []int64{e2.ID}, "", "结论", "test")
	if err == nil {
		t.Error("空 reason 应被拒绝")
	}
}

func TestJumpEvent_EmptyConclusion(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "事件1", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "事件2", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e1.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e1.ID, []int64{e2.ID}, "原因", "", "test")
	if err == nil {
		t.Error("空 conclusion 应被拒绝")
	}
}

func TestJumpEvent_NonexistentTarget(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")

	err := st.JumpEvent(e.ID, []int64{99999}, "原因", "结论", "test")
	if err == nil {
		t.Error("不存在的目标应被拒绝")
	}
}

func TestJumpEvent_TerminalState(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "已放弃事件", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "目标", model.CatWork, model.TypeOnce, 0, 0)
	// 使用 abandon 进入终态（可以从 active 直接 abandon）
	st.AbandonEvent(e1.ID, "放弃", "test")

	err := st.JumpEvent(e1.ID, []int64{e2.ID}, "原因", "结论", "test")
	if err == nil {
		t.Error("终态事件跳转应被拒绝")
	}
}

// --- DeleteEvent ---

func TestDeleteEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "待删除", model.CatWork, model.TypeOnce, 0, 0)

	err := st.DeleteEvent(e.ID, "test")
	if err != nil {
		t.Errorf("删除应成功: %v", err)
	}

	// 验证已软删除
	_, getErr := st.GetEvent(e.ID)
	if getErr == nil {
		t.Error("删除后 GetEvent 应返回 NotFound")
	}
}

func TestDeleteEvent_JumpReferenced(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "被引用", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "引用者", model.CatWork, model.TypeOnce, 0, 0)

	// e2 跳转到 e1
	st.ChangeEventStatus(e2.ID, model.StatusAwaitingCompletion, "test")
	st.JumpEvent(e2.ID, []int64{e1.ID}, "跳转", "结论", "test")

	// 尝试删除 e1（应被拒绝，因为 e2 的 jump_targets 引用了 e1）
	err := st.DeleteEvent(e1.ID, "test")
	if err == nil {
		t.Error("被跳转关联的事件不应被删除")
	}
}

func TestDeleteEvent_NotFound(t *testing.T) {
	st := setupTestDB(t)
	err := st.DeleteEvent(99999, "test")
	if err == nil {
		t.Error("删除不存在的事件应返回错误")
	}
}

// --- AbandonEvent ---

func TestAbandonEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "待放弃", model.CatWork, model.TypeOnce, 0, 0)

	err := st.AbandonEvent(e.ID, "放弃原因", "test")
	if err != nil {
		t.Errorf("放弃应成功: %v", err)
	}

	got, _ := st.GetEvent(e.ID)
	if got.Status != model.StatusAbandoned {
		t.Errorf("放弃后状态应为 abandoned, 实际: %s", got.Status)
	}
}

func TestAbandonEvent_EmptyConclusion(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	err := st.AbandonEvent(e.ID, "", "test")
	if err == nil {
		t.Error("空 conclusion 应被拒绝")
	}
}

func TestAbandonEvent_TerminalState(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	st.AbandonEvent(e.ID, "放弃", "test")

	err := st.AbandonEvent(e.ID, "再次放弃", "test")
	if err == nil {
		t.Error("终态事件不应被再次放弃")
	}
}

// --- CompleteEvent ---

func TestCompleteEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "待完成", model.CatWork, model.TypeOnce, 0, 0)

	// 通过完成所有阶段自动转到 awaiting_completion
	s1 := createTestStage(t, st, e.ID, "阶段1", model.TodayStr())
	st.CompleteStage(s1.ID, "完成", "test")

	err := st.CompleteEvent(e.ID, "完成结论", "test")
	if err != nil {
		t.Errorf("完成应成功: %v", err)
	}

	got, _ := st.GetEvent(e.ID)
	if got.Status != model.StatusCompleted {
		t.Errorf("完成后状态应为 completed, 实际: %s", got.Status)
	}
	if got.ConclusionNotes != "完成结论" {
		t.Errorf("结论不匹配: %s", got.ConclusionNotes)
	}
}

func TestCompleteEvent_EmptyConclusion(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	st.ChangeEventStatus(e.ID, model.StatusAwaitingCompletion, "test")

	err := st.CompleteEvent(e.ID, "", "test")
	if err == nil {
		t.Error("空 conclusion 应被拒绝")
	}
}

func TestCompleteEvent_WrongStatus(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "active事件", model.CatWork, model.TypeOnce, 0, 0)
	// 状态是 active，不是 awaiting_completion

	err := st.CompleteEvent(e.ID, "结论", "test")
	if err == nil {
		t.Error("非 awaiting_completion 状态不应能完成")
	}
}

// --- ExtendDeadline ---

func TestExtendDeadline_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "延期事件", model.CatWork, model.TypeOnce, 0, 0)

	err := st.ExtendDeadline(e.ID, "2099-12-31", "需要更多时间", "test")
	if err != nil {
		t.Errorf("延期应成功: %v", err)
	}

	got, _ := st.GetEvent(e.ID)
	if got.Deadline != "2099-12-31" {
		t.Errorf("deadline 应更新为 2099-12-31, 实际: %s", got.Deadline)
	}
	if got.DelayCount != 1 {
		t.Errorf("延期次数应为 1, 实际: %d", got.DelayCount)
	}
	if got.OriginalDeadline == "" {
		t.Error("首次延期应记录 original_deadline")
	}
}

func TestExtendDeadline_EarlierDate(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	err := st.ExtendDeadline(e.ID, "2020-01-01", "原因", "test")
	if err == nil {
		t.Error("新 deadline 早于当前应被拒绝")
	}
}

func TestExtendDeadline_EmptyReason(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	err := st.ExtendDeadline(e.ID, "2099-12-31", "", "test")
	if err == nil {
		t.Error("空 reason 应被拒绝")
	}
}

// --- ReopenEvent ---

func TestReopenEvent_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "待重开", model.CatWork, model.TypeOnce, 0, 0)
	// 通过完成所有阶段自动转到 awaiting_completion
	s1 := createTestStage(t, st, e.ID, "阶段1", model.TodayStr())
	st.CompleteStage(s1.ID, "完成", "test")

	err := st.ReopenEvent(e.ID, "2099-12-31", "test")
	if err != nil {
		t.Errorf("重开应成功: %v", err)
	}

	got, _ := st.GetEvent(e.ID)
	if got.Status != model.StatusActive {
		t.Errorf("重开后状态应为 active, 实际: %s", got.Status)
	}
}

func TestReopenEvent_WrongStatus(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "active事件", model.CatWork, model.TypeOnce, 0, 0)

	err := st.ReopenEvent(e.ID, "2099-12-31", "test")
	if err == nil {
		t.Error("非 awaiting_completion 状态不应能重开")
	}
}
