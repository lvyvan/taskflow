// Package client 提供 TaskFlow CLI 与守护进程之间的 HTTP 通信层。
// 采用 Unix Domain Socket (UDS) 优先、TCP 回退策略。
// 当 UDS 连接失败时（如守护进程仅监听 TCP 端口），自动回退到默认 TCP 连接。
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"taskflow/internal/config"
)

// sockTimeout 是通过 Unix Domain Socket 连接守护进程时的拨号超时时间。
const sockTimeout = 5 * time.Second

// APIResponse 与服务端的 JSON 响应信封结构一致。
// Code 为 0 表示成功；非零表示错误。
type APIResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// APIClient 负责与 TaskFlow 守护进程通信。
// 内部维护 UDS socket 路径和 TCP 回退地址。
type APIClient struct {
	httpClient *http.Client
	socketPath string
	baseURL    string // 用于 UDS 请求的占位符 URL，始终为 "http://localhost"
	host       string // TCP 回退用的主机地址
	port       int    // TCP 回退用的端口
}

// NewAPIClient 创建一个基于给定配置的 APIClient。
// socket 路径从配置解析；若为空则使用 config.DefaultSocketPath。
func NewAPIClient(cfg *config.Config) *APIClient {
	sockPath := config.DefaultSocketPath
	host := config.DefaultHTTPHost
	port := config.DefaultHTTPPort

	if cfg != nil {
		if cfg.Daemon.SocketPath != "" {
			sockPath = cfg.Daemon.SocketPath
		}
		if cfg.Daemon.HTTPHost != "" {
			host = cfg.Daemon.HTTPHost
		}
		if cfg.Daemon.HTTPPort > 0 {
			port = cfg.Daemon.HTTPPort
		}
	}

	return &APIClient{
		httpClient: &http.Client{Timeout: 10 * time.Second},
		socketPath: config.ExpandPath(sockPath),
		baseURL:    "http://localhost",
		host:       host,
		port:       port,
	}
}

// doRequest 是核心请求方法。先尝试 UDS 传输；失败后回退到 TCP。
// UDS 请求使用 baseURL（主机名无关紧要，由自定义 Transport 路由到 socket 文件）。
// TCP 回退使用 host:port 拼接的完整 URL，默认 httpTransport 连接。
func (c *APIClient) doRequest(method, path string, body any) (*APIResponse, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("序列化请求体失败: %w", err)
		}
		reader = strings.NewReader(string(data))
	}

	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	// UDS 优先
	udsClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return net.DialTimeout("unix", c.socketPath, sockTimeout)
			},
		},
	}

	resp, err := udsClient.Do(req)
	if err != nil {
		// TCP 回退：使用 host:port 拼接完整 URL
		tcpClient := &http.Client{Timeout: 10 * time.Second}
		req.URL.Scheme = "http"
		req.URL.Host = fmt.Sprintf("%s:%d", c.host, c.port)
		resp, err = tcpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连接守护进程失败: %w", err)
		}
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}
	return &apiResp, nil
}

// Get 发送 GET 请求到指定路径。
func (c *APIClient) Get(path string) (*APIResponse, error) {
	return c.doRequest("GET", path, nil)
}

// Post 发送 POST 请求到指定路径，body 作为 JSON 请求体。
func (c *APIClient) Post(path string, body any) (*APIResponse, error) {
	return c.doRequest("POST", path, body)
}

// Patch 发送 PATCH 请求到指定路径，body 作为 JSON 请求体。
func (c *APIClient) Patch(path string, body any) (*APIResponse, error) {
	return c.doRequest("PATCH", path, body)
}

// Delete 发送 DELETE 请求到指定路径。
func (c *APIClient) Delete(path string) (*APIResponse, error) {
	return c.doRequest("DELETE", path, nil)
}

// RawGet 获取原始响应字节（用于导出端点），超时时间为 30 秒。
// 与 doRequest 不同，不解析 JSON，直接返回原始 body。
// 同样采用 UDS 优先 + TCP 回退策略。
func (c *APIClient) RawGet(path string) ([]byte, error) {
	udsClient := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return net.DialTimeout("unix", c.socketPath, sockTimeout)
			},
		},
	}

	resp, err := udsClient.Get(c.baseURL + path)
	if err != nil {
		// TCP 回退
		tcpClient := &http.Client{Timeout: 30 * time.Second}
		tcpURL := fmt.Sprintf("http://%s:%d%s", c.host, c.port, path)
		resp, err = tcpClient.Get(tcpURL)
		if err != nil {
			return nil, fmt.Errorf("连接守护进程失败: %w", err)
		}
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// --- Context injection for cobra/cli commands ---

type contextKey struct{}

// WithContext 将 APIClient 注入到 context.Context 中。
func WithContext(ctx context.Context, c *APIClient) context.Context {
	return context.WithValue(ctx, contextKey{}, c)
}

// FromContext 从 context.Context 中提取 APIClient。
// 若未注入，返回 nil。
func FromContext(ctx context.Context) *APIClient {
	c, _ := ctx.Value(contextKey{}).(*APIClient)
	return c
}
