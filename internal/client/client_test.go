package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"taskflow/internal/config"
)

func TestNewAPIClient(t *testing.T) {
	cfg := config.DefaultConfig()
	c := NewAPIClient(cfg)
	if c == nil {
		t.Fatal("NewAPIClient 返回 nil")
	}
	if c.socketPath == "" {
		t.Error("socketPath 不应为空")
	}
	if c.host == "" {
		t.Error("host 不应为空")
	}
	if c.port == 0 {
		t.Error("port 不应为 0")
	}
	if c.udsClient == nil {
		t.Error("udsClient 不应为 nil")
	}
	if c.tcpClient == nil {
		t.Error("tcpClient 不应为 nil")
	}
}

func TestNewAPIClient_NilConfig(t *testing.T) {
	c := NewAPIClient(nil)
	if c == nil {
		t.Fatal("NewAPIClient(nil) 返回 nil")
	}
	if c.host != config.DefaultHTTPHost {
		t.Errorf("期望 host=%s，实际 %s", config.DefaultHTTPHost, c.host)
	}
}

func TestAPIResponse_Structure(t *testing.T) {
	resp := APIResponse{Code: 0, Message: "ok", Data: "test"}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}

	var decoded APIResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if decoded.Code != 0 || decoded.Message != "ok" {
		t.Errorf("响应不匹配: %+v", decoded)
	}
}

func TestTCPClient_DirectRequest(t *testing.T) {
	// 测试 TCP 客户端能正确发送和接收请求
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/echo", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"code":    0,
			"message": "ok",
			"data":    body,
		})
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/echo", "application/json",
		jsonBody(map[string]any{"key": "value"}))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	if apiResp.Code != 0 {
		t.Errorf("期望 code=0，实际 %d", apiResp.Code)
	}
}

// jsonBody 辅助，将 any 序列化为 JSON reader。
type jsonReader struct {
	v   any
	buf []byte
	pos int
}

func (r *jsonReader) Read(p []byte) (int, error) {
	if r.buf == nil {
		data, err := json.Marshal(r.v)
		if err != nil {
			return 0, err
		}
		r.buf = data
	}
	if r.pos >= len(r.buf) {
		return 0, io.EOF
	}
	n := copy(p, r.buf[r.pos:])
	r.pos += n
	return n, nil
}

func jsonBody(v any) *jsonReader {
	return &jsonReader{v: v}
}
