package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"taskflow/internal/client"
	"taskflow/internal/cli/render"
	"taskflow/internal/model"
)

// newStageCmd 构建 "stage" 命令及其子命令树。
func newStageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stage",
		Short: "阶段管理",
	}
	cmd.AddCommand(
		newStageListCmd(),
		newStageShowCmd(),
		newStageCreateCmd(),
		newStageEditCmd(),
		newStageDeleteCmd(),
		newStageActivateCmd(),
		newStageCompleteCmd(),
		newStageSkipCmd(),
		newStageLogCmd(),
	)
	return cmd
}

// newStageListCmd 构建 "stage list" 命令。
func newStageListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list <event_id>",
		Short: "阶段列表",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			eventID := args[0]

			// Fetch event name
			eventName := eventID
			eventResp, err := checkResp(c.Get("/api/events/" + eventID))
			if err == nil {
				eData := eventResp.Data.(map[string]any)
				eventName = render.GetString(eData, "name")
			}

			// Fetch stages
			resp, err := checkResp(c.Get("/api/events/" + eventID + "/stages"))
			if err != nil {
				return err
			}

			stagesRaw, _ := resp.Data.([]any)
			var stages []model.Stage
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

			render.StageList(os.Stdout, eventID, eventName, stages)
			return nil
		},
	}
}

// newStageShowCmd 构建 "stage show" 命令。
func newStageShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "阶段详情",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/stages/" + args[0]))
			if err != nil {
				return err
			}
			s := resp.Data.(map[string]any)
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
			render.StageDetail(os.Stdout, &stage)
			return nil
		},
	}
}

// newStageCreateCmd 构建 "stage create" 命令。
func newStageCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <event_id>",
		Short: "创建阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			planDate, _ := cmd.Flags().GetString("plan-date")

			body := map[string]any{
				"plan_date": planDate,
			}
			if v, _ := cmd.Flags().GetString("name"); v != "" {
				body["name"] = v
			}
			if v, _ := cmd.Flags().GetString("desc"); v != "" {
				body["description"] = v
			}
			if v, _ := cmd.Flags().GetString("deadline"); v != "" {
				body["deadline"] = v
			}

			resp, err := checkResp(c.Post("/api/events/"+args[0]+"/stages", body))
			if err != nil {
				return err
			}
			s := resp.Data.(map[string]any)
			fmt.Printf("阶段已创建 (ID: %v)\n", s["id"])
			return nil
		},
	}
	cmd.Flags().String("plan-date", "", "计划日期 (必填)")
	cmd.MarkFlagRequired("plan-date")
	cmd.Flags().String("name", "", "阶段名称")
	cmd.Flags().String("desc", "", "阶段描述")
	cmd.Flags().String("deadline", "", "截止日期")
	return cmd
}

// newStageEditCmd 构建 "stage edit" 命令。
func newStageEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "edit <id> key=value ...",
		Short: "编辑阶段",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			id := args[0]
			patch := parseKeyValues(args[1:])
			_, err := checkResp(c.Patch("/api/stages/"+id, patch))
			if err != nil {
				return err
			}
			fmt.Println("阶段已更新")
			return nil
		},
	}
}

// newStageDeleteCmd 构建 "stage delete" 命令。
func newStageDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "删除阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Delete("/api/stages/" + args[0]))
			if err != nil {
				return err
			}
			fmt.Println("阶段已删除")
			return nil
		},
	}
}

// newStageActivateCmd 构建 "stage activate" 命令。
func newStageActivateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "activate <id>",
		Short: "激活阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			_, err := checkResp(c.Post("/api/stages/"+args[0]+"/activate", nil))
			if err != nil {
				return err
			}
			fmt.Println("阶段已激活")
			return nil
		},
	}
}

// newStageCompleteCmd 构建 "stage complete" 命令。
func newStageCompleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "complete <id>",
		Short: "完成阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			conclusion, _ := cmd.Flags().GetString("conclusion")
			_, err := checkResp(c.Post("/api/stages/"+args[0]+"/complete", map[string]string{"conclusion_notes": conclusion}))
			if err != nil {
				return err
			}
			fmt.Println("阶段已完成")
			return nil
		},
	}
	cmd.Flags().String("conclusion", "", "结论 (必填)")
	cmd.MarkFlagRequired("conclusion")
	return cmd
}

// newStageSkipCmd 构建 "stage skip" 命令。
func newStageSkipCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skip <id>",
		Short: "跳过阶段",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			conclusion, _ := cmd.Flags().GetString("conclusion")
			_, err := checkResp(c.Post("/api/stages/"+args[0]+"/skip", map[string]string{"conclusion_notes": conclusion}))
			if err != nil {
				return err
			}
			fmt.Println("阶段已跳过")
			return nil
		},
	}
	cmd.Flags().String("conclusion", "", "跳过原因 (必填)")
	cmd.MarkFlagRequired("conclusion")
	return cmd
}

// newStageLogCmd 构建 "stage log" 命令。
func newStageLogCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "log <id> <text...>",
		Short: "追加进展日志",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			id := args[0]
			content := strings.Join(args[1:], " ")
			_, err := checkResp(c.Post("/api/stages/"+id+"/log", map[string]string{"content": content}))
			if err != nil {
				return err
			}
			fmt.Println("进展日志已追加")
			return nil
		},
	}
}
