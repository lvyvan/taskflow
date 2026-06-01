package web

import (
	"io"
	"net/http/httptest"
	"testing"
)

func TestHandlerRoot(t *testing.T) {
	handler := Handler("/api")

	tests := []struct {
		path     string
		wantCode int
	}{
		{"/", 200},
		{"/css/style.css", 200},
		{"/js/api.js", 200},
		{"/js/app.js", 200},
		{"/js/pages.js", 200},
		{"/api/events", 404},
		{"/events/123", 200}, // SPA fallback
	}

	for _, tt := range tests {
		req := httptest.NewRequest("GET", tt.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		body, _ := io.ReadAll(w.Body)
		if w.Code != tt.wantCode {
			t.Errorf("GET %s → %d, want %d", tt.path, w.Code, tt.wantCode)
			continue
		}
		t.Logf("GET %s → %d (%d bytes)", tt.path, w.Code, len(body))
	}
}
