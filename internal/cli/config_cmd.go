package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/config"
)

// newConfigCmd 构建 "config" 命令及其子命令树。
func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "配置管理",
	}
	cmd.AddCommand(
		newConfigShowCmd(),
		newConfigSetCmd(),
		newConfigResetCmd(),
	)
	return cmd
}

// newConfigShowCmd 构建 "config show" 命令。
func newConfigShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "查看配置",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, firstRun, err := config.LoadConfig()
			if err != nil {
				return err
			}
			if firstRun {
				render.FirstRunMessage(os.Stdout)
				return nil
			}
			render.ConfigShow(os.Stdout, cfg)
			return nil
		},
	}
}

// newConfigSetCmd 构建 "config set" 命令。
func newConfigSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "修改配置",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]
			value := args[1]

			cfg, _, err := config.LoadConfig()
			if err != nil {
				return err
			}

			switch key {
			case "user.name":
				cfg.User.Name = value
			case "daemon.log_level":
				cfg.Daemon.LogLevel = value
			case "daemon.http_port":
				port, _ := strconv.Atoi(value)
				cfg.Daemon.HTTPPort = port
			case "display.no_color":
				cfg.Display.NoColor = value == "true"
			default:
				if strings.HasPrefix(key, "time_aliases.") {
					alias := strings.TrimPrefix(key, "time_aliases.")
					cfg.TimeAliases[alias] = value
				} else {
					return fmt.Errorf("未知配置项: %s", key)
				}
			}

			if err := config.SaveConfig(cfg); err != nil {
				return err
			}
			fmt.Println("配置已更新")
			return nil
		},
	}
}

// newConfigResetCmd 构建 "config reset" 命令。
func newConfigResetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "重置配置",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			confirm, _ := cmd.Flags().GetBool("confirm")
			if !confirm {
				return fmt.Errorf("请使用 --confirm 确认重置")
			}
			cfg := config.DefaultConfig()
			if err := config.SaveConfig(cfg); err != nil {
				return err
			}
			fmt.Println("配置已重置为默认值")
			return nil
		},
	}
	cmd.Flags().Bool("confirm", false, "确认重置")
	return cmd
}
