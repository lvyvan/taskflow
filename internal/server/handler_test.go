package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"taskflow/internal/config"
	"taskflow/internal/store"
)

// setupTestServer 创建用于测试的 Server 实例。
func setupTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := store.NewStoreWithPath(dbPath)
	if err != nil {
		t.Fatalf("创建测试数据库失败: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := config.DefaultConfig()
	srv := NewServer(st, cfg, nil)
	return srv, st
}

// doRequest 构造 HTTP 请求并返回响应。
func doRequest(srv *Server, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.buildMux().ServeHTTP(w, req)
	return w
}

// parseResp 解析 API 响应。
func parseResp(t *testing.T, w *httptest.ResponseRecorder) APIResponse {
	t.Helper()
	var resp APIResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	return resp
}

func TestHandleHealth(t *testing.T) {
	srv, _ := setupTestServer(t)
	w := doRequest(srv, "GET", "/health", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
	resp := parseResp(t, w)
	if resp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d", resp.Code)
	}
}

func TestHandleCreateEvent(t *testing.T) {
	srv, _ := setupTestServer(t)

	body := map[string]any{
		"name":     "测试事件",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	}
	w := doRequest(srv, "POST", "/api/events", body)
	if w.Code != 201 {
		t.Errorf("期望 201，实际 %d", w.Code)
	}
	resp := parseResp(t, w)
	if resp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d: %s", resp.Code, resp.Message)
	}
}

func TestHandleCreateEvent_EmptyName(t *testing.T) {
	srv, _ := setupTestServer(t)

	body := map[string]any{
		"name":     "",
		"category": "work",
		"type":     "once",
	}
	w := doRequest(srv, "POST", "/api/events", body)
	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d", w.Code)
	}
}

func TestHandleCreateEvent_InvalidJSON(t *testing.T) {
	srv, _ := setupTestServer(t)

	req := httptest.NewRequest("POST", "/api/events", bytes.NewBufferString("invalid"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.buildMux().ServeHTTP(w, req)
	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d", w.Code)
	}
}

func TestHandleListEvents(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建一个事件
	doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "事件1",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})

	w := doRequest(srv, "GET", "/api/events", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
	resp := parseResp(t, w)
	if resp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d", resp.Code)
	}
}

func TestHandleGetEvent(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建事件
	createResp := doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "详情测试",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})
	var created APIResponse
	json.NewDecoder(createResp.Body).Decode(&created)
	eventData := created.Data.(map[string]any)
	eventID := int64(eventData["id"].(float64))

	// 获取详情
	w := doRequest(srv, "GET", "/api/events/1", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 不存在的 ID
	w = doRequest(srv, "GET", "/api/events/9999", nil)
	if w.Code != 404 {
		t.Errorf("期望 404，实际 %d", w.Code)
	}

	// 无效 ID
	w = doRequest(srv, "GET", "/api/events/abc", nil)
	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d", w.Code)
	}
	_ = eventID
}

func TestHandleCreateAndGetStage(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建事件
	doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "阶段测试事件",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})

	// 创建阶段
	w := doRequest(srv, "POST", "/api/events/1/stages", map[string]any{
		"name":      "阶段1",
		"plan_date": "2026-06-01",
	})
	if w.Code != 201 {
		t.Errorf("期望 201，实际 %d", w.Code)
	}

	// 获取阶段
	w = doRequest(srv, "GET", "/api/stages/1", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 列出事件的阶段
	w = doRequest(srv, "GET", "/api/events/1/stages", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
}

func TestHandleCreateTag(t *testing.T) {
	srv, _ := setupTestServer(t)

	body := map[string]any{
		"name":        "测试标签",
		"description": "描述",
		"color":       "#ff0000",
	}
	w := doRequest(srv, "POST", "/api/tags", body)
	if w.Code != 201 {
		t.Errorf("期望 201，实际 %d", w.Code)
	}
	resp := parseResp(t, w)
	if resp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d: %s", resp.Code, resp.Message)
	}
}

func TestHandleListTags(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建标签
	doRequest(srv, "POST", "/api/tags", map[string]any{
		"name": "标签1",
	})

	w := doRequest(srv, "GET", "/api/tags", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
}

func TestHandleInbox(t *testing.T) {
	srv, st := setupTestServer(t)

	// 通过 store 直接创建站内信（handler 没有创建 inbox 的端点）
	st.CreateInbox("test", "测试消息", nil, nil)

	// 列出
	w := doRequest(srv, "GET", "/api/inbox", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 获取
	w = doRequest(srv, "GET", "/api/inbox/1", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 标记已读
	w = doRequest(srv, "PATCH", "/api/inbox/1/read", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
}

func TestHandleConfig(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 获取配置
	w := doRequest(srv, "GET", "/api/config", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 更新配置
	w = doRequest(srv, "PATCH", "/api/config", map[string]any{
		"user.name": "new_user",
	})
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleConfig_InvalidLogLevel(t *testing.T) {
	srv, _ := setupTestServer(t)

	w := doRequest(srv, "PATCH", "/api/config", map[string]any{
		"daemon.log_level": "invalid",
	})
	if w.Code != 400 {
		t.Errorf("期望 400，实际 %d", w.Code)
	}
}

func TestHandleEventStatus(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建事件（自动变为 active）
	doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "状态测试",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})

	// 暂停
	w := doRequest(srv, "POST", "/api/events/1/status", map[string]any{
		"status": "paused",
	})
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 无效转换（paused → completed 应该失败）
	w = doRequest(srv, "POST", "/api/events/1/status", map[string]any{
		"status": "completed",
	})
	if w.Code != 409 {
		t.Errorf("期望 409，实际 %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleDeleteEvent(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建事件
	doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "删除测试",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})

	// 删除
	w := doRequest(srv, "DELETE", "/api/events/1", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// 确认已删除
	w = doRequest(srv, "GET", "/api/events/1", nil)
	if w.Code != 404 {
		t.Errorf("期望 404，实际 %d", w.Code)
	}
}

func TestHandleExportEvents(t *testing.T) {
	srv, _ := setupTestServer(t)

	// 创建事件
	doRequest(srv, "POST", "/api/events", map[string]any{
		"name":     "导出测试",
		"category": "work",
		"type":     "once",
		"deadline": "2026-12-31",
	})

	// JSON 导出
	w := doRequest(srv, "GET", "/api/export/events?format=json", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// CSV 导出
	w = doRequest(srv, "GET", "/api/export/events?format=csv", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// Markdown 导出
	w = doRequest(srv, "GET", "/api/export/events?format=md", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
}

func TestHandleDashboard(t *testing.T) {
	srv, _ := setupTestServer(t)

	// today
	w := doRequest(srv, "GET", "/api/dashboard/today", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// quadrant
	w = doRequest(srv, "GET", "/api/dashboard/quadrant", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}

	// progress
	w = doRequest(srv, "GET", "/api/dashboard/progress", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
}

func TestHandleDaemonStatus(t *testing.T) {
	srv, _ := setupTestServer(t)

	w := doRequest(srv, "GET", "/api/daemon/status", nil)
	if w.Code != 200 {
		t.Errorf("期望 200，实际 %d", w.Code)
	}
	resp := parseResp(t, w)
	if resp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d", resp.Code)
	}
}
