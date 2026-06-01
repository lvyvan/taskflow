package cli

import (
	"os"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/client"
	"taskflow/internal/config"
)

// Execute 是 CLI 的入口点，被 main.go 调用。
func Execute() {
	cfg, _, _ := config.LoadConfig()
	if cfg != nil {
		render.NoColor = cfg.Display.NoColor
	}
	config.EnsureDir()

	root := newRootCmd()
	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

// newRootCmd 构建根命令及其所有子命令。
func newRootCmd() *cobra.Command {
	cfg, firstRun, _ := config.LoadConfig()

	cmd := &cobra.Command{
		Use:   "taskflow",
		Short: "TaskFlow - 个人事项管理工具",
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if firstRun {
				config.PrintFirstRunMessage()
			}
			c := client.NewAPIClient(cfg)
			if err := client.EnsureDaemon(c); err != nil {
				return err
			}
			cmd.SetContext(client.WithContext(cmd.Context(), c))
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			return runShell(c)
		},
	}

	cmd.AddCommand(
		newEventCmd(),
		newStageCmd(),
		newTodayCmd(),
		newInboxCmd(),
		newTagCmd(),
		newLogCmd(),
		newExportCmd(),
		newBackupCmd(),
		newConfigCmd(),
		newDaemonCmd(),
	)
	cmd.CompletionOptions.HiddenDefaultCmd = true
	return cmd
}
