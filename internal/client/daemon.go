package client

import (
	"fmt"
	"os"
	"os/exec"
	"time"
)

// EnsureDaemon 确保守护进程正在运行。
// 先通过 /health 端点探测；若不可达，则以子进程方式执行 "taskflow daemon start"
// 启动守护进程，然后以 200ms 间隔轮询健康检查，最多等待 5 秒（25 次重试）。
// 守护进程就绪后返回 nil；超时则返回错误（修复：原 main.go 中 daemonStartAction 超时时返回 nil）。
func EnsureDaemon(c *APIClient) error {
	_, err := c.Get("/health")
	if err == nil {
		return nil
	}

	fmt.Println("守护进程未运行，正在启动...")
	cmd := exec.Command(os.Args[0], "daemon", "start")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动守护进程失败: %w", err)
	}

	// 轮询健康检查
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		_, err := c.Get("/health")
		if err == nil {
			fmt.Println("守护进程已启动")
			return nil
		}
	}
	return fmt.Errorf("守护进程启动超时")
}

// CheckDaemon 检查守护进程是否正在运行，但不自动拉起。
// 用于 daemon status 等只需查询状态的命令。
func CheckDaemon(c *APIClient) error {
	_, err := c.Get("/health")
	if err != nil {
		return fmt.Errorf("守护进程未运行")
	}
	return nil
}

// StopDaemon 向守护进程发送停止指令（POST /api/daemon/stop）。
func StopDaemon(c *APIClient) error {
	resp, err := c.Post("/api/daemon/stop", nil)
	if err != nil {
		return fmt.Errorf("连接守护进程失败")
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	return nil
}

// GetDaemonStatus 请求 /api/daemon/status 获取守护进程运行状态。
// 返回包含 status、pid 等字段的 map。
func GetDaemonStatus(c *APIClient) (map[string]any, error) {
	resp, err := c.Get("/api/daemon/status")
	if err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%s", resp.Message)
	}
	data, ok := resp.Data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("响应数据格式异常")
	}
	return data, nil
}
