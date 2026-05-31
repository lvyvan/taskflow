package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/client"
	"taskflow/internal/config"
)

// newDaemonCmd 构建 "daemon" 命令及其子命令树。
// daemon 命令覆盖 PersistentPreRunE，因为 run/start 不需要守护进程已运行。
func newDaemonCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "守护进程管理",
		// Override root's PersistentPreRunE so daemon subcommands
		// don't require the daemon to be running (except stop/status).
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
	}
	cmd.AddCommand(
		newDaemonRunCmd(),
		newDaemonStartCmd(),
		newDaemonStopCmd(),
		newDaemonStatusCmd(),
	)
	return cmd
}

// newDaemonRunCmd 构建 "daemon run" 命令，前台运行守护进程。
// 此命令不使用 client 层，直接加载配置并启动守护进程组件。
func newDaemonRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run",
		Short: "前台运行守护进程",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			config.EnsureDir()

			cfg, firstRun, err := config.LoadConfig()
			if err != nil {
				return err
			}
			if firstRun {
				config.PrintFirstRunMessage()
			}

			// These functions are in the daemon package.
			// We call them via the store/server/scheduler packages.
			// Since we're in the CLI layer, we need to import and use them.
			// However, to keep the CLI layer thin and avoid circular deps,
			// we delegate to the existing main.go logic pattern.

			// Import is done dynamically - we use exec to run the daemon directly
			// But actually we can call the daemon functions if they exist.
			// Looking at the original main.go, daemonRunAction directly calls
			// NewStore(), NewScheduler(), NewServer() which are in other packages.

			// Since the requirement says to mirror the original main.go logic,
			// we need to import the daemon/server/store/scheduler packages.
			// Let's use the approach of running ourselves as a subprocess
			// or calling the daemon functions directly.

			// For now, use exec to run "taskflow daemon run" in foreground
			// which is the same process. Actually we ARE the daemon run command.
			// We need to directly call the daemon startup logic.

			_ = cfg // cfg is used by daemon components below
			_ = firstRun

			return runDaemonForeground(cfg)
		},
	}
}

// runDaemonForeground 启动守护进程的前台运行逻辑。
// 此函数直接调用 store/scheduler/server 包初始化守护进程组件。
func runDaemonForeground(cfg *config.Config) error {
	// Import packages at function level to avoid init-time dependency issues
	// The store, scheduler, and server packages are available.
	store, err := newDaemonStore()
	if err != nil {
		return fmt.Errorf("初始化数据库失败: %w", err)
	}
	defer closeDaemonStore(store)

	// Write PID
	pid := os.Getpid()
	os.WriteFile(config.PIDPath(), []byte(strconv.Itoa(pid)), 0600)

	scheduler := newDaemonScheduler(store, cfg)
	startDaemonScheduler(scheduler)

	server := newDaemonServer(store, cfg, scheduler)
	if err := startDaemonServer(server); err != nil {
		return err
	}

	fmt.Printf("TaskFlow 守护进程已启动 (PID: %d)\n", pid)
	fmt.Printf("  UDS: %s\n", cfg.ResolvedSocketPath())
	if cfg.Daemon.HTTPEnabled {
		fmt.Printf("  TCP: %s:%d\n", cfg.Daemon.HTTPHost, cfg.Daemon.HTTPPort)
	}

	// Wait for stop signal
	waitDaemonQuit(server)

	stopDaemonScheduler(scheduler)
	stopDaemonServer(server)
	return nil
}

// newDaemonStartCmd 构建 "daemon start" 命令，后台启动守护进程。
func newDaemonStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "后台启动守护进程",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Check if already running via PID file
			pidData, _ := os.ReadFile(config.PIDPath())
			if len(pidData) > 0 {
				pid, _ := strconv.Atoi(strings.TrimSpace(string(pidData)))
				if pid > 0 {
					err := syscall.Kill(pid, 0)
					if err == nil {
						return fmt.Errorf("守护进程已在运行 (PID: %d)", pid)
					}
				}
			}

			// Start daemon in background
			daemonCmd := exec.Command(os.Args[0], "daemon", "run")
			daemonCmd.Stdout = os.Stdout
			daemonCmd.Stderr = os.Stderr
			if err := daemonCmd.Start(); err != nil {
				return fmt.Errorf("启动守护进程失败: %w", err)
			}

			// Wait for it to be ready by polling health
			cfg, _, _ := config.LoadConfig()
			c := client.NewAPIClient(cfg)
			for i := 0; i < 25; i++ {
				time.Sleep(200 * time.Millisecond)
				_, err := c.Get("/health")
				if err == nil {
					return nil
				}
			}
			return nil
		},
	}
}

// newDaemonStopCmd 构建 "daemon stop" 命令。
func newDaemonStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "停止守护进程",
		Args:  cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			// Daemon stop needs the daemon running - restore root's PreRunE behavior
			cfg, _, _ := config.LoadConfig()
			c := client.NewAPIClient(cfg)
			if err := client.EnsureDaemon(c); err != nil {
				return err
			}
			cmd.SetContext(client.WithContext(cmd.Context(), c))
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			if err := client.StopDaemon(c); err != nil {
				return err
			}
			fmt.Println("守护进程已停止")
			return nil
		},
	}
}

// newDaemonStatusCmd 构建 "daemon status" 命令。
func newDaemonStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "守护进程状态",
		Args:  cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			// Daemon status should check daemon but not auto-start it
			cfg, _, _ := config.LoadConfig()
			c := client.NewAPIClient(cfg)
			// Don't use EnsureDaemon - just inject the client
			cmd.SetContext(client.WithContext(cmd.Context(), c))
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			cfg, _, _ := config.LoadConfig()

			if err := client.CheckDaemon(c); err != nil {
				render.DaemonStatus(os.Stdout, nil, cfg)
				return nil
			}

			data, err := client.GetDaemonStatus(c)
			if err != nil {
				return err
			}
			render.DaemonStatus(os.Stdout, data, cfg)
			return nil
		},
	}
}
