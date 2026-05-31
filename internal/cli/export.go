package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/client"
)

// newExportCmd 构建 "export" 命令及其子命令树。
func newExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export",
		Short: "数据导出",
	}
	cmd.AddCommand(
		newExportEventCmd(),
		newExportEventsCmd(),
		newExportStagesCmd(),
		newExportReportCmd(),
		newExportLogCmd(),
		newExportTagsCmd(),
	)
	return cmd
}

// newExportEventCmd 构建 "export event" 命令。
func newExportEventCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "event <id>",
		Short: "导出单个事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			body, err := c.RawGet(fmt.Sprintf("/api/export/events/%s?format=%s", args[0], format))
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式 (md/json)")
	return cmd
}

// newExportEventsCmd 构建 "export events" 命令。
func newExportEventsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events",
		Short: "导出事件列表",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			params := []string{"format=" + format}
			if v, _ := cmd.Flags().GetString("status"); v != "" {
				params = append(params, "status="+v)
			}
			if v, _ := cmd.Flags().GetString("category"); v != "" {
				params = append(params, "category="+v)
			}
			body, err := c.RawGet("/api/export/events?" + strings.Join(params, "&"))
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式")
	cmd.Flags().String("status", "", "按状态过滤")
	cmd.Flags().String("category", "", "按分类过滤")
	return cmd
}

// newExportStagesCmd 构建 "export stages" 命令。
func newExportStagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stages <event_id>",
		Short: "导出阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			body, err := c.RawGet(fmt.Sprintf("/api/export/stages/%s?format=%s", args[0], format))
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式")
	return cmd
}

// newExportReportCmd 构建 "export report" 命令。
func newExportReportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "report",
		Short: "导出报告",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			params := []string{"format=" + format}
			if v, _ := cmd.Flags().GetString("from"); v != "" {
				params = append(params, "from="+v)
			}
			if v, _ := cmd.Flags().GetString("to"); v != "" {
				params = append(params, "to="+v)
			}
			body, err := c.RawGet("/api/export/report?" + strings.Join(params, "&"))
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式")
	cmd.Flags().String("from", "", "起始日期")
	cmd.Flags().String("to", "", "结束日期")
	return cmd
}

// newExportLogCmd 构建 "export log" 命令。
func newExportLogCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log",
		Short: "导出活动日志",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			body, err := c.RawGet("/api/export/log?format=" + format)
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式")
	return cmd
}

// newExportTagsCmd 构建 "export tags" 命令。
func newExportTagsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tags",
		Short: "导出标签",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			format, _ := cmd.Flags().GetString("format")
			body, err := c.RawGet("/api/export/tags?format=" + format)
			if err != nil {
				return err
			}
			os.Stdout.Write(body)
			return nil
		},
	}
	cmd.Flags().String("format", "md", "导出格式")
	return cmd
}
