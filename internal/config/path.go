package config

import (
	"os"
	"path/filepath"
	"strings"
)

// 无配置文件时使用的默认值，建立全新安装的基准行为。
const (
	// DefaultSocketPath 是守护进程通信使用的默认 Unix Domain Socket 路径。
	// 运行时 ~ 前缀会扩展为用户主目录。
	DefaultSocketPath = "~/.astraxis/taskflow/taskflow.sock"

	// DefaultHTTPHost 是 HTTP API 的默认 TCP 绑定地址。
	// 仅允许 localhost 以确保安全，只接受 127.0.0.1、localhost 和 ::1。
	DefaultHTTPHost = "127.0.0.1"

	// DefaultHTTPPort 是 HTTP API 的默认 TCP 端口。
	DefaultHTTPPort = 19527

	// DefaultLogLevel 是守护进程的默认日志级别。
	// 有效值："debug"、"info"、"warn"、"error"。
	DefaultLogLevel = "info"

	// DefaultDateFormat 是默认的日期显示格式。
	DefaultDateFormat = "YYYY-MM-DD"
)

// ConfigDir 返回配置目录路径（~/.astraxis/taskflow/）。
// 这是配置文件、socket、PID 文件和历史记录的根目录。
func ConfigDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".astraxis", "taskflow")
}

// ConfigPath 返回 JSON 配置文件的完整路径。
func ConfigPath() string {
	return filepath.Join(ConfigDir(), "taskflow_config.json")
}

// DataDir 返回存储 SQLite 数据库的数据目录路径。
func DataDir() string {
	return filepath.Join(ConfigDir(), "data")
}

// DBPath 返回 SQLite 数据库文件的完整路径（data.db）。
func DBPath() string {
	return filepath.Join(DataDir(), "data.db")
}

// PIDPath 返回守护进程 PID 文件的完整路径。
// 用于检测守护进程是否已在运行。
func PIDPath() string {
	return filepath.Join(ConfigDir(), "taskflow.pid")
}

// HistoryPath 返回交互式 shell 命令历史文件的完整路径。
func HistoryPath() string {
	return filepath.Join(ConfigDir(), "history")
}

// ExpandPath 将路径 p 中的前导 ~ 替换为用户主目录。
// 若 p 不以 ~ 开头，则原样返回。
func ExpandPath(p string) string {
	if strings.HasPrefix(p, "~") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[1:])
	}
	return p
}

// EnsureDir 创建配置目录和数据目录（权限 0700）。
// 若目录已存在则不报错。
func EnsureDir() {
	os.MkdirAll(ConfigDir(), 0700)
	os.MkdirAll(DataDir(), 0700)
}

// ResolvedSocketPath 返回 UDS socket 路径，~ 已展开为实际主目录。
// 供守护进程创建 socket 文件时使用。
func (c *Config) ResolvedSocketPath() string {
	return ExpandPath(c.Daemon.SocketPath)
}
