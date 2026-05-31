package cli

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/client"
	"taskflow/internal/cli/render"
	"taskflow/internal/model"
)

// newLogCmd 构建 "log" 命令及其子命令树。
func newLogCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "log",
		Short: "活动日志",
	}
	cmd.AddCommand(
		newLogListCmd(),
		newLogShowCmd(),
	)
	return cmd
}

// newLogListCmd 构建 "log list" 命令。
func newLogListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "日志列表",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			params := []string{}
			if v, _ := cmd.Flags().GetString("operation"); v != "" {
				params = append(params, "operation="+v)
			}
			if v, _ := cmd.Flags().GetString("object-type"); v != "" {
				params = append(params, "object_type="+v)
			}
			if v, _ := cmd.Flags().GetString("object-id"); v != "" {
				params = append(params, "object_id="+v)
			}
			if v, _ := cmd.Flags().GetString("from"); v != "" {
				params = append(params, "from="+v)
			}
			if v, _ := cmd.Flags().GetString("to"); v != "" {
				params = append(params, "to="+v)
			}

			path := "/api/logs"
			if len(params) > 0 {
				path += "?" + strings.Join(params, "&")
			}

			resp, err := checkResp(c.Get(path))
			if err != nil {
				return err
			}

			dataBytes, _ := json.Marshal(resp.Data)
			var logs []model.ActivityLog
			if err := json.Unmarshal(dataBytes, &logs); err != nil {
				return err
			}

			render.ActivityLogList(os.Stdout, logs)
			return nil
		},
	}
	cmd.Flags().String("operation", "", "按操作类型过滤")
	cmd.Flags().String("object-type", "", "按对象类型过滤")
	cmd.Flags().String("object-id", "", "按对象ID过滤")
	cmd.Flags().String("from", "", "起始时间")
	cmd.Flags().String("to", "", "结束时间")
	return cmd
}

// newLogShowCmd 构建 "log show" 命令。
func newLogShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "日志详情",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/logs/" + args[0]))
			if err != nil {
				return err
			}
			dataBytes, _ := json.Marshal(resp.Data)
			var log model.ActivityLog
			if err := json.Unmarshal(dataBytes, &log); err != nil {
				return err
			}
			render.ActivityLogDetail(os.Stdout, &log)
			return nil
		},
	}
}
