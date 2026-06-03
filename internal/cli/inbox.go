package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/client"
	"taskflow/internal/model"
)

// newInboxCmd 构建 "inbox" 命令及其子命令树。
func newInboxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "站内信管理",
	}
	cmd.AddCommand(
		newInboxListCmd(),
		newInboxShowCmd(),
		newInboxReadCmd(),
		newInboxReadAllCmd(),
		newInboxClearCmd(),
		newInboxClearAllCmd(),
	)
	return cmd
}

// newInboxListCmd 构建 "inbox list" 命令。
func newInboxListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "站内信列表",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			params := []string{}
			if v, _ := cmd.Flags().GetString("type"); v != "" {
				params = append(params, "type="+v)
			}
			if v, _ := cmd.Flags().GetBool("unread"); v {
				params = append(params, "unread=true")
			}

			path := "/api/inbox"
			if len(params) > 0 {
				path += "?" + strings.Join(params, "&")
			}

			resp, err := checkResp(c.Get(path))
			if err != nil {
				return err
			}

			dataBytes, _ := json.Marshal(resp.Data)
			var items []model.Inbox
			if err := json.Unmarshal(dataBytes, &items); err != nil {
				return err
			}

			render.InboxList(os.Stdout, items)
			return nil
		},
	}
	cmd.Flags().String("type", "", "按类型过滤")
	cmd.Flags().Bool("unread", false, "仅显示未读")
	return cmd
}

// newInboxShowCmd 构建 "inbox show" 命令。
func newInboxShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "单条详情",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/inbox/" + args[0]))
			if err != nil {
				return err
			}
			dataBytes, _ := json.Marshal(resp.Data)
			var item model.Inbox
			if err := json.Unmarshal(dataBytes, &item); err != nil {
				return err
			}
			render.InboxDetail(os.Stdout, &item)
			return nil
		},
	}
}

// newInboxReadCmd 构建 "inbox read" 命令。
func newInboxReadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "read <id>",
		Short: "标记已读",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Patch("/api/inbox/"+args[0]+"/read", nil))
			if err != nil {
				return err
			}
			fmt.Println("已标记已读")
			return nil
		},
	}
}

// newInboxReadAllCmd 构建 "inbox read-all" 命令。
func newInboxReadAllCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "read-all",
		Short: "全部标记已读",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Post("/api/inbox/read-all", nil))
			if err != nil {
				return err
			}
			fmt.Println("全部已标记已读")
			return nil
		},
	}
}

// newInboxClearCmd 构建 "inbox clear" 命令。
func newInboxClearCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear <id>",
		Short: "清除单条",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Delete("/api/inbox/" + args[0]))
			if err != nil {
				return err
			}
			fmt.Println("已清除")
			return nil
		},
	}
}

// newInboxClearAllCmd 构建 "inbox clear-all" 命令。
func newInboxClearAllCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "clear-all",
		Short: "清除全部",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Post("/api/inbox/clear-all", nil))
			if err != nil {
				return err
			}
			fmt.Println("全部已清除")
			return nil
		},
	}
}
