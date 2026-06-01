package store

import (
	"path/filepath"
	"testing"

	"taskflow/internal/model"
)

// setupTestDB 创建一个临时的内存 SQLite 数据库用于测试。
func setupTestDB(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := NewStoreWithPath(dbPath)
	if err != nil {
		t.Fatalf("创建测试数据库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// createTestEvent 创建一个测试事件并返回。
func createTestEvent(t *testing.T, st *Store, name string, category model.Category, eventType model.EventType, important, urgent int) *model.Event {
	t.Helper()
	e := &model.Event{
		Name:      name,
		Category:  category,
		Type:      eventType,
		Important: important,
		Urgent:    urgent,
	}
	created, appErr := st.CreateEvent(e, nil, "test")
	if appErr != nil {
		t.Fatalf("创建测试事件失败: %v", appErr)
	}
	return created
}

// createTestStage 创建一个测试阶段并返回。
func createTestStage(t *testing.T, st *Store, eventID int64, name, planDate string) *model.Stage {
	t.Helper()
	stage := &model.Stage{
		Name:     name,
		PlanDate: planDate,
	}
	created, appErr := st.CreateStage(eventID, stage, "test")
	if appErr != nil {
		t.Fatalf("创建测试阶段失败: %v", appErr)
	}
	return created
}
