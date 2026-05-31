package cli

import (
	"fmt"
	"strings"

	"taskflow/internal/client"
)

// checkResp 检查 API 响应是否成功（Code == 0），失败时返回错误。
func checkResp(resp *client.APIResponse, err error) (*client.APIResponse, error) {
	if err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%s", resp.Message)
	}
	return resp, nil
}

// parseKeyValues 将 key=value 格式的参数解析为 map。
func parseKeyValues(args []string) map[string]any {
	m := make(map[string]any)
	for _, arg := range args {
		parts := strings.SplitN(arg, "=", 2)
		if len(parts) == 2 {
			m[parts[0]] = parts[1]
		}
	}
	return m
}

// boolToInt 将 bool 转换为 int（true=1, false=0）。
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
