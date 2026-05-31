package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/client"
	"taskflow/internal/cli/render"
	"taskflow/internal/model"
)

// newEventCmd 构建 "event" 命令及其完整的子命令树。
func newEventCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "event",
		Short: "事件管理",
	}
	cmd.AddCommand(
		newEventListCmd(),
		newEventShowCmd(),
		newEventCreateCmd(),
		newEventEditCmd(),
		newEventDeleteCmd(),
		newEventStatusCmd(),
		newEventReopenCmd(),
		newEventCompleteCmd(),
		newEventAbandonCmd(),
		newEventExtendCmd(),
		newEventJumpCmd(),
		newEventLinkCmd(),
	)
	return cmd
}

// newEventListCmd 构建 "event list" 命令。
func newEventListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [keyword]",
		Short: "列出/搜索事件",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			params := []string{}
			if v, _ := cmd.Flags().GetString("status"); v != "" {
				params = append(params, "status="+v)
			}
			if v, _ := cmd.Flags().GetString("category"); v != "" {
				params = append(params, "category="+v)
			}
			if v, _ := cmd.Flags().GetString("tag"); v != "" {
				params = append(params, "tag="+v)
			}
			if v, _ := cmd.Flags().GetBool("important"); v {
				params = append(params, "important=true")
			}
			if v, _ := cmd.Flags().GetBool("urgent"); v {
				params = append(params, "urgent=true")
			}
			if v, _ := cmd.Flags().GetString("overdue"); v != "" {
				params = append(params, "overdue="+v)
			}
			if v, _ := cmd.Flags().GetString("from"); v != "" {
				params = append(params, "from="+v)
			}
			if v, _ := cmd.Flags().GetString("to"); v != "" {
				params = append(params, "to="+v)
			}
			if v, _ := cmd.Flags().GetString("deadline-from"); v != "" {
				params = append(params, "deadline_from="+v)
			}
			if v, _ := cmd.Flags().GetString("deadline-to"); v != "" {
				params = append(params, "deadline_to="+v)
			}
			if v, _ := cmd.Flags().GetString("plan-from"); v != "" {
				params = append(params, "plan_from="+v)
			}
			if v, _ := cmd.Flags().GetString("plan-to"); v != "" {
				params = append(params, "plan_to="+v)
			}
			if v, _ := cmd.Flags().GetString("sort"); v != "" {
				params = append(params, "sort="+v)
			}
			if len(args) > 0 {
				params = append(params, "q="+args[0])
			}

			path := "/api/events"
			if len(params) > 0 {
				path += "?" + strings.Join(params, "&")
			}

			resp, err := checkResp(c.Get(path))
			if err != nil {
				return err
			}

			eventsRaw, _ := resp.Data.([]any)
			events := make([]model.Event, 0, len(eventsRaw))
			tagMap := make(map[int64][]string)
			for _, ev := range eventsRaw {
				e := ev.(map[string]any)
				var event model.Event
				event.ID = int64(render.GetInt(e, "id"))
				event.Name = render.GetString(e, "name")
				event.Category = model.Category(render.GetString(e, "category"))
				event.Type = model.EventType(render.GetString(e, "type"))
				event.Status = model.EventStatus(render.GetString(e, "status"))
				event.Deadline = render.GetString(e, "deadline")
				event.Important = render.GetInt(e, "important")
				event.Urgent = render.GetInt(e, "urgent")
				events = append(events, event)

				// Fetch tags for each event
				tagsResp, err := c.Get(fmt.Sprintf("/api/events/%d/tags", event.ID))
				if err == nil && tagsResp.Code == 0 {
					if tagsArr, ok := tagsResp.Data.([]any); ok {
						for _, tv := range tagsArr {
							tm := tv.(map[string]any)
							tagMap[event.ID] = append(tagMap[event.ID], render.GetString(tm, "name"))
						}
					}
				}
			}

			render.EventList(os.Stdout, events, tagMap)
			return nil
		},
	}

	cmd.Flags().String("status", "", "按状态过滤")
	cmd.Flags().String("category", "", "按分类过滤")
	cmd.Flags().String("tag", "", "按标签过滤")
	cmd.Flags().Bool("important", false, "仅显示重要事件")
	cmd.Flags().Bool("urgent", false, "仅显示紧急事件")
	cmd.Flags().String("overdue", "", "按逾期天数过滤")
	cmd.Flags().String("from", "", "创建时间起始")
	cmd.Flags().String("to", "", "创建时间结束")
	cmd.Flags().String("deadline-from", "", "截止日期起始")
	cmd.Flags().String("deadline-to", "", "截止日期结束")
	cmd.Flags().String("plan-from", "", "计划日期起始")
	cmd.Flags().String("plan-to", "", "计划日期结束")
	cmd.Flags().String("sort", "", "排序方式")
	return cmd
}

// newEventShowCmd 构建 "event show" 命令。
func newEventShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "事件详情",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			id := args[0]

			resp, err := checkResp(c.Get("/api/events/" + id))
			if err != nil {
				return err
			}
			eData := resp.Data.(map[string]any)

			var event model.Event
			event.ID = int64(render.GetInt(eData, "id"))
			event.Name = render.GetString(eData, "name")
			event.Description = render.GetString(eData, "description")
			event.Category = model.Category(render.GetString(eData, "category"))
			event.Type = model.EventType(render.GetString(eData, "type"))
			event.Status = model.EventStatus(render.GetString(eData, "status"))
			event.Deadline = render.GetString(eData, "deadline")
			event.OriginalDeadline = render.GetString(eData, "original_deadline")
			event.PlanStartDate = render.GetString(eData, "plan_start_date")
			event.DelayCount = render.GetInt(eData, "delay_count")
			event.DelayLog = render.GetString(eData, "delay_log")
			event.CalendarRule = render.GetString(eData, "calendar_rule")
			event.ConclusionNotes = render.GetString(eData, "conclusion_notes")
			event.JumpTargets = render.GetString(eData, "jump_targets")
			event.JumpReason = render.GetString(eData, "jump_reason")
			event.LinkedPaths = render.GetString(eData, "linked_paths")
			event.Note = render.GetString(eData, "note")
			event.Important = render.GetInt(eData, "important")
			event.Urgent = render.GetInt(eData, "urgent")
			event.CreatedAt = render.GetString(eData, "created_at")
			event.UpdatedAt = render.GetString(eData, "updated_at")

			// Fetch stages
			var stages []model.Stage
			stagesResp, err := checkResp(c.Get("/api/events/" + id + "/stages"))
			if err == nil {
				stagesRaw, _ := stagesResp.Data.([]any)
				for _, sv := range stagesRaw {
					s := sv.(map[string]any)
					stage := model.Stage{
						ID:              int64(render.GetInt(s, "id")),
						EventID:         int64(render.GetInt(s, "event_id")),
						Name:            render.GetString(s, "name"),
						Description:     render.GetString(s, "description"),
						PlanDate:        render.GetString(s, "plan_date"),
						Deadline:        render.GetString(s, "deadline"),
						Status:          model.StageStatus(render.GetString(s, "status")),
						ConclusionNotes: render.GetString(s, "conclusion_notes"),
						ProgressLog:     render.GetString(s, "progress_log"),
						Reminder:        render.GetString(s, "reminder"),
						CreatedAt:       render.GetString(s, "created_at"),
						UpdatedAt:       render.GetString(s, "updated_at"),
					}
					stages = append(stages, stage)
				}
			}

			// Fetch tags
			var tags []string
			tagsResp, err := checkResp(c.Get("/api/events/" + id + "/tags"))
			if err == nil {
				if tagsArr, ok := tagsResp.Data.([]any); ok {
					for _, tv := range tagsArr {
						tm := tv.(map[string]any)
						tags = append(tags, render.GetString(tm, "name"))
					}
				}
			}

			render.EventDetail(os.Stdout, &event, stages, tags)
			return nil
		},
	}
}

// newEventCreateCmd 构建 "event create" 命令。
func newEventCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "创建事件",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			name, _ := cmd.Flags().GetString("name")
			if name == "" {
				return fmt.Errorf("--name 是必填参数")
			}

			body := map[string]any{
				"name":      name,
				"category":  "work",
				"type":      "once",
				"important": 0,
				"urgent":    0,
			}

			if v, _ := cmd.Flags().GetString("desc"); v != "" {
				body["description"] = v
			}
			if v, _ := cmd.Flags().GetString("category"); v != "" {
				body["category"] = v
			}
			if v, _ := cmd.Flags().GetString("type"); v != "" {
				body["type"] = v
			}
			if v, _ := cmd.Flags().GetString("plan-start"); v != "" {
				body["plan_start_date"] = v
			}
			if v, _ := cmd.Flags().GetString("deadline"); v != "" {
				body["deadline"] = v
			}
			if v, _ := cmd.Flags().GetString("calendar-rule"); v != "" {
				body["calendar_rule"] = v
			}
			if v, _ := cmd.Flags().GetBool("important"); v {
				body["important"] = boolToInt(v)
			}
			if v, _ := cmd.Flags().GetBool("urgent"); v {
				body["urgent"] = boolToInt(v)
			}
			if v, _ := cmd.Flags().GetString("note"); v != "" {
				body["note"] = v
			}
			if v, _ := cmd.Flags().GetStringSlice("tag"); len(v) > 0 {
				body["tags"] = v
			}

			resp, err := checkResp(c.Post("/api/events", body))
			if err != nil {
				return err
			}
			e := resp.Data.(map[string]any)
			fmt.Printf("事件已创建 (ID: %v)\n", e["id"])
			return nil
		},
	}

	cmd.Flags().String("name", "", "事件名称 (必填)")
	cmd.MarkFlagRequired("name")
	cmd.Flags().String("desc", "", "事件描述")
	cmd.Flags().String("category", "work", "分类 (work/study/exercise/life)")
	cmd.Flags().String("type", "once", "类型 (once/recurring)")
	cmd.Flags().String("plan-start", "", "计划开始日期")
	cmd.Flags().String("deadline", "", "截止日期")
	cmd.Flags().String("calendar-rule", "", "日历规则")
	cmd.Flags().Bool("important", false, "标记为重要")
	cmd.Flags().Bool("urgent", false, "标记为紧急")
	cmd.Flags().StringSlice("tag", nil, "标签列表")
	cmd.Flags().String("note", "", "备注")
	return cmd
}

// newEventEditCmd 构建 "event edit" 命令。
func newEventEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit <id> key=value ...",
		Short: "编辑事件",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			id := args[0]
			patch := parseKeyValues(args[1:])
			_, err := checkResp(c.Patch("/api/events/"+id, patch))
			if err != nil {
				return err
			}
			fmt.Println("事件已更新")
			return nil
		},
	}
}

// newEventDeleteCmd 构建 "event delete" 命令。
func newEventDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "软删除事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Delete("/api/events/" + args[0]))
			if err != nil {
				return err
			}
			fmt.Println("事件已删除")
			return nil
		},
	}
}

// newEventStatusCmd 构建 "event status" 命令。
func newEventStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <id> <status>",
		Short: "切换事件状态",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/status", map[string]string{"status": args[1]}))
			if err != nil {
				return err
			}
			fmt.Println("状态已更新")
			return nil
		},
	}
}

// newEventReopenCmd 构建 "event reopen" 命令。
func newEventReopenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reopen <id>",
		Short: "重新开放事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			body := map[string]string{}
			if v, _ := cmd.Flags().GetString("to"); v != "" {
				body["new_deadline"] = v
			}
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/reopen", body))
			if err != nil {
				return err
			}
			fmt.Println("事件已重新开放")
			return nil
		},
	}
	cmd.Flags().String("to", "", "新截止日期")
	return cmd
}

// newEventCompleteCmd 构建 "event complete" 命令。
func newEventCompleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "complete <id>",
		Short: "完成事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			conclusion, _ := cmd.Flags().GetString("conclusion")
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/complete", map[string]string{"conclusion_notes": conclusion}))
			if err != nil {
				return err
			}
			fmt.Println("事件已完成")
			return nil
		},
	}
	cmd.Flags().String("conclusion", "", "结论 (必填)")
	cmd.MarkFlagRequired("conclusion")
	return cmd
}

// newEventAbandonCmd 构建 "event abandon" 命令。
func newEventAbandonCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "abandon <id>",
		Short: "放弃事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			conclusion, _ := cmd.Flags().GetString("conclusion")
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/abandon", map[string]string{"conclusion_notes": conclusion}))
			if err != nil {
				return err
			}
			fmt.Println("事件已放弃")
			return nil
		},
	}
	cmd.Flags().String("conclusion", "", "放弃原因 (必填)")
	cmd.MarkFlagRequired("conclusion")
	return cmd
}

// newEventExtendCmd 构建 "event extend" 命令。
func newEventExtendCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "extend <id>",
		Short: "延期",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			to, _ := cmd.Flags().GetString("to")
			reason, _ := cmd.Flags().GetString("reason")
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/extend", map[string]string{
				"new_deadline": to,
				"reason":       reason,
			}))
			if err != nil {
				return err
			}
			fmt.Println("截止日期已延期")
			return nil
		},
	}
	cmd.Flags().String("to", "", "新截止日期 (必填)")
	cmd.MarkFlagRequired("to")
	cmd.Flags().String("reason", "", "延期原因 (必填)")
	cmd.MarkFlagRequired("reason")
	return cmd
}

// newEventJumpCmd 构建 "event jump" 命令。
func newEventJumpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "jump <id>",
		Short: "跳转事件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())

			targetStr, _ := cmd.Flags().GetString("to")
			var targets []int64
			for _, s := range strings.Split(targetStr, ",") {
				if t, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
					targets = append(targets, t)
				}
			}

			reason, _ := cmd.Flags().GetString("reason")
			conclusion, _ := cmd.Flags().GetString("conclusion")

			_, err := checkResp(c.Post("/api/events/"+args[0]+"/jump", map[string]any{
				"target_ids":       targets,
				"reason":           reason,
				"conclusion_notes": conclusion,
			}))
			if err != nil {
				return err
			}
			fmt.Println("事件已跳转")
			return nil
		},
	}
	cmd.Flags().String("to", "", "目标事件ID，逗号分隔 (必填)")
	cmd.MarkFlagRequired("to")
	cmd.Flags().String("reason", "", "跳转原因 (必填)")
	cmd.MarkFlagRequired("reason")
	cmd.Flags().String("conclusion", "", "结论 (必填)")
	cmd.MarkFlagRequired("conclusion")
	return cmd
}

// newEventLinkCmd 构建 "event link" 命令。
func newEventLinkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link <id> <path>",
		Short: "关联路径",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			action := "add"
			if remove, _ := cmd.Flags().GetBool("remove"); remove {
				action = "remove"
			}
			_, err := checkResp(c.Post("/api/events/"+args[0]+"/links", map[string]any{
				"paths":  []string{args[1]},
				"action": action,
			}))
			if err != nil {
				return err
			}
			fmt.Println("关联路径已更新")
			return nil
		},
	}
	cmd.Flags().Bool("remove", false, "移除关联路径")
	return cmd
}
