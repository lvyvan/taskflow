package store

import (
	"testing"

	"taskflow/internal/model"
)

// --- CreateInbox + CRUD 测试 ---

func TestCreateInbox_Basic(t *testing.T) {
	st := setupTestDB(t)
	e := createTestEvent(t, st, "事件", model.CatWork, model.TypeOnce, 0, 0)

	st.CreateInbox("suggestion", "测试消息", &e.ID, nil)

	items, _, appErr := st.ListInbox("", false, model.Pagination{})
	if appErr != nil {
		t.Fatalf("列出收件箱失败: %v", appErr)
	}
	if len(items) != 1 {
		t.Fatalf("应有 1 条消息, 实际: %d", len(items))
	}
	if items[0].Content != "测试消息" {
		t.Errorf("内容不匹配: %s", items[0].Content)
	}
	if items[0].Type != "suggestion" {
		t.Errorf("类型不匹配: %s", items[0].Type)
	}
	if items[0].RelatedEventID == nil || *items[0].RelatedEventID != e.ID {
		t.Error("关联事件 ID 不匹配")
	}
}

func TestGetInbox_NotFound(t *testing.T) {
	st := setupTestDB(t)
	_, err := st.GetInbox(99999)
	if err == nil {
		t.Error("不存在的消息应返回错误")
	}
}

func TestReadInbox_Basic(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("test", "消息", nil, nil)

	items, _, _ := st.ListInbox("", false, model.Pagination{})
	if items[0].IsRead != 0 {
		t.Error("新消息应为未读")
	}

	st.ReadInbox(items[0].ID)

	item, _ := st.GetInbox(items[0].ID)
	if item.IsRead != 1 {
		t.Error("标记已读后应为已读")
	}
}

func TestReadAllInbox(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("test", "消息1", nil, nil)
	st.CreateInbox("test", "消息2", nil, nil)
	st.CreateInbox("test", "消息3", nil, nil)

	st.ReadAllInbox()

	items, _, _ := st.ListInbox("", true, model.Pagination{}) // 只查未读
	if len(items) != 0 {
		t.Errorf("全部已读后未读列表应为空, 实际: %d", len(items))
	}
}

func TestClearInbox_Basic(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("test", "待清除", nil, nil)

	items, _, _ := st.ListInbox("", false, model.Pagination{})
	err := st.ClearInbox(items[0].ID)
	if err != nil {
		t.Errorf("清除应成功: %v", err)
	}

	// 验证已软删除
	_, getErr := st.GetInbox(items[0].ID)
	if getErr == nil {
		t.Error("清除后 GetInbox 应返回 NotFound")
	}
}

func TestClearAllInbox(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("test", "消息1", nil, nil)
	st.CreateInbox("test", "消息2", nil, nil)

	st.ClearAllInbox()

	items, _, _ := st.ListInbox("", false, model.Pagination{})
	if len(items) != 0 {
		t.Errorf("全部清除后列表应为空, 实际: %d", len(items))
	}
}

// --- HasToday 去重测试 ---

func TestHasToday_NoMatch(t *testing.T) {
	st := setupTestDB(t)

	// 今天无匹配
	if st.HasToday("超期提醒: 事件「X」", nil, nil) {
		t.Error("无匹配时应返回 false")
	}
}

func TestHasToday_MatchToday(t *testing.T) {
	st := setupTestDB(t)

	// 创建一条消息
	st.CreateInbox("overdue", "超期提醒: 事件「测试」已超期", nil, nil)

	// 用相同前缀查询
	if !st.HasToday("超期提醒: 事件「测试」", nil, nil) {
		t.Error("今天有匹配消息时应返回 true")
	}
}

func TestHasToday_MatchWithEventID(t *testing.T) {
	st := setupTestDB(t)
	e1 := createTestEvent(t, st, "事件1", model.CatWork, model.TypeOnce, 0, 0)
	e2 := createTestEvent(t, st, "事件2", model.CatWork, model.TypeOnce, 0, 0)

	// 为 e1 创建消息
	st.CreateInbox("overdue", "超期提醒: 事件「事件1」", &e1.ID, nil)

	// 用 e1 ID 查询——应匹配
	if !st.HasToday("超期提醒", &e1.ID, nil) {
		t.Error("指定 eventID 匹配时应返回 true")
	}

	// 用 e2 ID 查询——不应匹配
	if st.HasToday("超期提醒", &e2.ID, nil) {
		t.Error("不同 eventID 不应匹配")
	}

	// 不指定 eventID——应匹配
	if !st.HasToday("超期提醒", nil, nil) {
		t.Error("不指定 eventID 时应匹配")
	}
}

func TestHasToday_PrefixMatch(t *testing.T) {
	st := setupTestDB(t)

	st.CreateInbox("test", "事件「ABC」已完成", nil, nil)

	// 前缀匹配
	if !st.HasToday("事件「ABC」", nil, nil) {
		t.Error("前缀匹配应返回 true")
	}

	// 不同前缀
	if st.HasToday("事件「XYZ」", nil, nil) {
		t.Error("不同前缀不应匹配")
	}
}

// --- ListInbox 过滤测试 ---

func TestListInbox_FilterByType(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("suggestion", "建议消息", nil, nil)
	st.CreateInbox("overdue", "超期消息", nil, nil)

	suggestions, _, _ := st.ListInbox("suggestion", false, model.Pagination{})
	if len(suggestions) != 1 {
		t.Errorf("按 suggestion 过滤应有 1 条, 实际: %d", len(suggestions))
	}

	overdue, _, _ := st.ListInbox("overdue", false, model.Pagination{})
	if len(overdue) != 1 {
		t.Errorf("按 overdue 过滤应有 1 条, 实际: %d", len(overdue))
	}
}

func TestListInbox_FilterUnread(t *testing.T) {
	st := setupTestDB(t)
	st.CreateInbox("test", "未读消息", nil, nil)
	st.CreateInbox("test", "已读消息", nil, nil)

	items, _, _ := st.ListInbox("", false, model.Pagination{})
	st.ReadInbox(items[0].ID) // 标记最新的一条为已读

	unread, _, _ := st.ListInbox("", true, model.Pagination{})
	if len(unread) != 1 {
		t.Errorf("过滤未读应有 1 条, 实际: %d", len(unread))
	}
}
