package store

import (
	"testing"

	"taskflow/internal/model"
)

// --- CreateStage 测试 ---

func TestCreateStage_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "测试事件", model.CatWork, model.TypeOnce, 0, 0)

	stage := &model.Stage{
		Name:     "需求收集",
		PlanDate: model.TodayStr(),
	}
	created, appErr := st.CreateStage(e.ID, stage, "test")
	if appErr != nil {
		t.Fatalf("创建阶段失败: %v", appErr)
	}
	if created.ID == 0 {
		t.Error("创建后 ID 不应为 0")
	}
	if created.EventID != e.ID {
		t.Errorf("EventID 不匹配: %d vs %d", created.EventID, e.ID)
	}
	if created.Status != model.StageActive {
		t.Errorf("今日 plan_date 应为 active, 实际: %s", created.Status)
	}
}

func TestCreateStage_FuturePlanDate(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	stage := &model.Stage{Name: "未来阶段", PlanDate: "2099-12-31"}
	created, _ := st.CreateStage(e.ID, stage, "test")
	if created.Status != model.StagePending {
		t.Errorf("未来 plan_date 应为 pending, 实际: %s", created.Status)
	}
}

func TestCreateStage_AutoName(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	// 不指定名称
	s1, _ := st.CreateStage(e.ID, &model.Stage{PlanDate: model.TodayStr()}, "test")
	s2, _ := st.CreateStage(e.ID, &model.Stage{PlanDate: model.TodayStr()}, "test")

	if s1.Name != "阶段 1" {
		t.Errorf("第一个阶段名称应为 '阶段 1', 实际: %s", s1.Name)
	}
	if s2.Name != "阶段 2" {
		t.Errorf("第二个阶段名称应为 '阶段 2', 实际: %s", s2.Name)
	}
}

func TestCreateStage_NonexistentEvent(t *testing.T) {
	st := setupTestDB(t)
	_, err := st.CreateStage(99999, &model.Stage{PlanDate: model.TodayStr()}, "test")
	if err == nil {
		t.Error("为不存在的事件创建阶段应返回错误")
	}
}

// --- CompleteStage + 自动进度推进 ---

func TestCompleteStage_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段1", model.TodayStr())

	err := st.CompleteStage(s.ID, "完成结论", "test")
	if err != nil {
		t.Errorf("完成阶段应成功: %v", err)
	}

	got, _ := st.GetStage(s.ID)
	if got.Status != model.StageCompleted {
		t.Errorf("完成后状态应为 completed, 实际: %s", got.Status)
	}
}

func TestCompleteStage_EmptyConclusion(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段", model.TodayStr())

	err := st.CompleteStage(s.ID, "", "test")
	if err == nil {
		t.Error("空 conclusion 应被拒绝")
	}
}

func TestCompleteStage_TerminalState(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段", model.TodayStr())

	st.CompleteStage(s.ID, "完成", "test")
	err := st.CompleteStage(s.ID, "再次完成", "test")
	if err == nil {
		t.Error("已完成的阶段不应被再次完成")
	}
}

func TestCompleteStage_AutoProgressToAwaiting(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "once事件", model.CatWork, model.TypeOnce, 0, 0)
	// 创建两个阶段
	s1 := createTestStage(t, st, e.ID, "阶段1", model.TodayStr())
	s2 := createTestStage(t, st, e.ID, "阶段2", model.TodayStr())

	// 完成第一个——事件状态不应变
	st.CompleteStage(s1.ID, "完成", "test")
	ev1, _ := st.GetEvent(e.ID)
	if ev1.Status != model.StatusActive {
		t.Errorf("部分完成时事件应保持 active, 实际: %s", ev1.Status)
	}

	// 完成第二个——事件应自动转为 awaiting_completion
	st.CompleteStage(s2.ID, "完成", "test")
	ev2, _ := st.GetEvent(e.ID)
	if ev2.Status != model.StatusAwaitingCompletion {
		t.Errorf("全部完成时事件应转为 awaiting_completion, 实际: %s", ev2.Status)
	}
}

// --- SkipStage ---

func TestSkipStage_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段", model.TodayStr())

	err := st.SkipStage(s.ID, "跳过原因", "test")
	if err != nil {
		t.Errorf("跳过阶段应成功: %v", err)
	}

	got, _ := st.GetStage(s.ID)
	if got.Status != model.StageSkipped {
		t.Errorf("跳过后状态应为 skipped, 实际: %s", got.Status)
	}
}

func TestSkipStage_AutoProgressToAwaiting(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "once事件", model.CatWork, model.TypeOnce, 0, 0)
	s1 := createTestStage(t, st, e.ID, "阶段1", model.TodayStr())
	s2 := createTestStage(t, st, e.ID, "阶段2", model.TodayStr())

	// 完成一个，跳过一个
	st.CompleteStage(s1.ID, "完成", "test")
	st.SkipStage(s2.ID, "跳过", "test")

	ev, _ := st.GetEvent(e.ID)
	if ev.Status != model.StatusAwaitingCompletion {
		t.Errorf("完成+跳过后事件应转为 awaiting_completion, 实际: %s", ev.Status)
	}
}

// --- ActivateStage ---

func TestActivateStage_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	// 创建一个未来日期的阶段（状态为 pending）
	s := createTestStage(t, st, e.ID, "未来阶段", "2099-12-31")

	err := st.ActivateStage(s.ID, "test")
	if err != nil {
		t.Errorf("激活 pending 阶段应成功: %v", err)
	}

	got, _ := st.GetStage(s.ID)
	if got.Status != model.StageActive {
		t.Errorf("激活后状态应为 active, 实际: %s", got.Status)
	}
}

func TestActivateStage_NotPending(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段", model.TodayStr())
	// 状态已是 active

	err := st.ActivateStage(s.ID, "test")
	if err == nil {
		t.Error("非 pending 阶段不应被激活")
	}
}

// --- AppendProgressLog ---

func TestAppendProgressLog(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)
	s := createTestStage(t, st, e.ID, "阶段", model.TodayStr())

	st.AppendProgressLog(s.ID, "第一条日志", "test")
	st.AppendProgressLog(s.ID, "第二条日志", "test")

	got, _ := st.GetStage(s.ID)
	if got.ProgressLog == "" {
		t.Error("进度日志不应为空")
	}
}
