package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/client"
	"taskflow/internal/model"
)

// newTagCmd 构建 "tag" 命令及其子命令树。
func newTagCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tag",
		Short: "标签管理",
	}
	cmd.AddCommand(
		newTagListCmd(),
		newTagShowCmd(),
		newTagCreateCmd(),
		newTagEditCmd(),
		newTagDeleteCmd(),
	)
	return cmd
}

// newTagListCmd 构建 "tag list" 命令。
func newTagListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "标签列表",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/tags"))
			if err != nil {
				return err
			}

			dataBytes, _ := json.Marshal(resp.Data)
			var tags []model.Tag
			if err := json.Unmarshal(dataBytes, &tags); err != nil {
				return err
			}

			// Fetch event counts for each tag
			eventCounts := make(map[int64]int)
			for _, tag := range tags {
				countResp, err := c.Get(fmt.Sprintf("/api/tags/%d", tag.ID))
				if err == nil && countResp.Code == 0 {
					if data, ok := countResp.Data.(map[string]any); ok {
						if events, ok := data["events"].([]any); ok {
							eventCounts[tag.ID] = len(events)
						}
					}
				}
			}

			render.TagList(os.Stdout, tags, eventCounts)
			return nil
		},
	}
}

// newTagShowCmd 构建 "tag show" 命令。
func newTagShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "标签详情",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/tags/" + args[0]))
			if err != nil {
				return err
			}

			data := resp.Data.(map[string]any)
			tagData := data["tag"].(map[string]any)
			tag := model.Tag{
				ID:          int64(render.GetInt(tagData, "id")),
				Name:        render.GetString(tagData, "name"),
				Description: render.GetString(tagData, "description"),
				Color:       render.GetString(tagData, "color"),
				CreatedAt:   render.GetString(tagData, "created_at"),
			}

			var events []model.Event
			if eventsRaw, ok := data["events"].([]any); ok {
				for _, ev := range eventsRaw {
					e := ev.(map[string]any)
					event := model.Event{
						ID:       int64(render.GetInt(e, "id")),
						Name:     render.GetString(e, "name"),
						Status:   model.EventStatus(render.GetString(e, "status")),
						Category: model.Category(render.GetString(e, "category")),
						Deadline: render.GetString(e, "deadline"),
					}
					events = append(events, event)
				}
			}

			render.TagDetail(os.Stdout, &tag, events)
			return nil
		},
	}
}

// newTagCreateCmd 构建 "tag create" 命令。
func newTagCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "创建标签",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			body := map[string]string{"name": args[0]}
			if v, _ := cmd.Flags().GetString("desc"); v != "" {
				body["description"] = v
			}
			if v, _ := cmd.Flags().GetString("color"); v != "" {
				body["color"] = v
			}

			resp, err := checkResp(c.Post("/api/tags", body))
			if err != nil {
				return err
			}
			t := resp.Data.(map[string]any)
			fmt.Printf("标签已创建 (ID: %v)\n", t["id"])
			return nil
		},
	}
	cmd.Flags().String("desc", "", "标签描述")
	cmd.Flags().String("color", "", "标签颜色")
	return cmd
}

// newTagEditCmd 构建 "tag edit" 命令。
func newTagEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit <id> key=value ...",
		Short: "编辑标签",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			id := args[0]
			patch := parseKeyValues(args[1:])
			_, err := checkResp(c.Patch("/api/tags/"+id, patch))
			if err != nil {
				return err
			}
			fmt.Println("标签已更新")
			return nil
		},
	}
}

// newTagDeleteCmd 构建 "tag delete" 命令。
func newTagDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "删除标签",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Delete("/api/tags/" + args[0]))
			if err != nil {
				return err
			}
			fmt.Println("标签已删除")
			return nil
		},
	}
}
