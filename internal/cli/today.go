package cli

import (
	"encoding/json"
	"os"

	"github.com/spf13/cobra"

	"taskflow/internal/cli/render"
	"taskflow/internal/client"
	"taskflow/internal/store"
)

// newTodayCmd 构建 "today" 命令。
func newTodayCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "today",
		Short: "今日待办",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			resp, err := checkResp(c.Get("/api/dashboard/today"))
			if err != nil {
				return err
			}

			// Re-marshal/unmarshal to get typed TodayData
			dataBytes, _ := json.Marshal(resp.Data)
			var todayData store.TodayData
			if err := json.Unmarshal(dataBytes, &todayData); err != nil {
				return err
			}

			render.TodayView(os.Stdout, &todayData)
			return nil
		},
	}
}
