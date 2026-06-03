// Package client 提供 TaskFlow CLI 与守护进程之间的 HTTP 通信层。
// 采用 Unix Domain Socket (UDS) 优先、TCP 回退策略。
// 当 UDS 连接失败时（如守护进程仅监听 TCP 端口），自动回退到默认 TCP 连接。
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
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
// udsClient 和 tcpClient 在 NewAPIClient 中一次性创建并缓存，
// 避免每次请求重建 Transport 的开销。
type APIClient struct {
	udsClient  *http.Client // UDS 传输客户端（缓存，复用连接）
	tcpClient  *http.Client // TCP 回退客户端（缓存）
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
		udsClient: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
					return net.DialTimeout("unix", config.ExpandPath(sockPath), sockTimeout)
				},
			},
		},
		tcpClient:  &http.Client{Timeout: 10 * time.Second},
		socketPath: config.ExpandPath(sockPath),
		baseURL:    "http://localhost",
		host:       host,
		port:       port,
	}
}

// doRequest 是核心请求方法。先尝试 UDS 传输；失败后回退到 TCP。
// UDS 请求使用 baseURL（主机名无关紧要，由自定义 Transport 路由到 socket 文件）。
// TCP 回退使用 host:port 拼接的完整 URL，默认 httpTransport 连接。
// body 序列化为 []byte 缓存，确保 UDS 失败后 TCP 重试仍能发送完整请求体。
func (c *APIClient) doRequest(method, path string, body any) (*APIResponse, error) {
	var bodyBytes []byte
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("序列化请求体失败: %w", err)
		}
		bodyBytes = data
	}

	// UDS 优先：每次创建新 request，body 可重复读取
	udsReq, err := http.NewRequest(method, c.baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	if body != nil {
		udsReq.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.udsClient.Do(udsReq)
	if err != nil {
		// TCP 回退：创建新 request（UDS 的 body 已被消费）
		tcpURL := fmt.Sprintf("http://%s:%d%s", c.host, c.port, path)
		tcpReq, err := http.NewRequest(method, tcpURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, err
		}
		if body != nil {
			tcpReq.Header.Set("Content-Type", "application/json")
		}
		resp, err = c.tcpClient.Do(tcpReq)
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
// 同样采用 UDS 优先 + TCP 回退策略。使用缓存的客户端。
func (c *APIClient) RawGet(path string) ([]byte, error) {
	resp, err := c.udsClient.Get(c.baseURL + path)
	if err != nil {
		// TCP 回退
		tcpURL := fmt.Sprintf("http://%s:%d%s", c.host, c.port, path)
		resp, err = c.tcpClient.Get(tcpURL)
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
