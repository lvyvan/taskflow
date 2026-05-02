// Package main 提供 TaskFlow 命令行客户端，用于与 TaskFlow 守护进程交互，
// 管理个人事项（事件、阶段、标签、站内信等）。客户端优先通过 Unix Domain Socket (UDS)
// 与守护进程通信，不可用时自动回退到 TCP 连接。当守护进程未运行时，客户端会自动拉起它。
//
// 支持两种交互模式：
//   - 子命令模式：taskflow event list --status active
//   - 交互式 Shell：直接运行 taskflow 进入 REPL
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"
	"golang.org/x/term"
)

// sockTimeout 是通过 Unix Domain Socket 连接守护进程时的拨号超时时间。
const sockTimeout = 5 * time.Second

// main 是程序入口。初始化 CLI 应用，注册所有子命令（event、stage、today、inbox、tag、log、export、config、daemon），
// 并将无子命令时的默认行为设为启动交互式 Shell。
func main() {
	app := &cli.App{
		Name:  "taskflow",
		Usage: "TaskFlow · 个人事项管理工具",
		Action: func(c *cli.Context) error {
			return runShell()
		},
		Commands: []*cli.Command{
			eventCmd(),
			stageCmd(),
			todayCmd(),
			inboxCmd(),
			tagCmd(),
			logCmd(),
			exportCmd(),
			configCmd(),
			daemonCmd(),
		},
	}

	if err := app.Run(os.Args); err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

// --- HTTP Client ---

// apiURL 将 API 路径拼接为完整的 localhost URL。实际的连接目标由 http.Transport
// 通过 UDS 或 TCP 决定，此处的 hostname 仅作为占位符使用。
func apiURL(path string) string {
	return "http://localhost" + path
}

// apiRequest 向守护进程发送 HTTP 请求并解析 JSON 响应。采用 UDS 优先 + TCP 回退策略：
// 先尝试通过 Unix Domain Socket 连接；若失败（守护进程仅监听 TCP 端口），
// 则移除自定义 Transport 回退到默认的 TCP localhost 连接。
//
// 参数 method 为 HTTP 方法（GET/POST/PATCH/DELETE），path 为 API 路径，
// body 为请求体（nil 表示无请求体）。返回的 APIResponse 包含业务层 code 和 data。
func apiRequest(method, path string, body any) (*APIResponse, error) {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = strings.NewReader(string(data))
	}

	req, err := http.NewRequest(method, apiURL(path), reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	// Try UDS first
	client := &http.Client{Timeout: 10 * time.Second}
	transport := &http.Transport{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return net.DialTimeout("unix", mustResolveSocketPath(), sockTimeout)
		},
	}
	client.Transport = transport

	resp, err := client.Do(req)
	if err != nil {
		// Fallback to TCP
		client.Transport = nil
		resp, err = client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连接守护进程失败: %w", err)
		}
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	json.NewDecoder(resp.Body).Decode(&apiResp)
	return &apiResp, nil
}

// mustResolveSocketPath 返回守护进程的 Unix Domain Socket 文件路径。
// 优先从配置文件读取；若配置加载失败，则使用默认路径 DefaultSocketPath。
func mustResolveSocketPath() string {
	cfg, _, _ := LoadConfig()
	if cfg != nil {
		return cfg.ResolvedSocketPath()
	}
	return ExpandPath(DefaultSocketPath)
}

// ensureDaemon 确保守护进程正在运行。先通过 /health 端点探测；若不可达，
// 则以子进程方式执行 "taskflow daemon start" 命令启动守护进程，
// 然后以 200ms 间隔轮询健康检查，最多等待 5 秒（25 次）。
// 守护进程就绪后返回 nil；超时则返回错误。
func ensureDaemon() error {
	_, err := apiRequest("GET", "/health", nil)
	if err == nil {
		return nil
	}

	fmt.Println("守护进程未运行，正在启动...")
	cmd := exec.Command(os.Args[0], "daemon", "start")
	cmd.Start()

	// Poll health
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		_, err := apiRequest("GET", "/health", nil)
		if err == nil {
			fmt.Println("守护进程已启动 ✓")
			return nil
		}
	}
	return fmt.Errorf("守护进程启动超时")
}

// checkDaemon 检查守护进程是否正在运行，但不自动拉起。
// 用于 daemon status 等只需查询状态的命令。
func checkDaemon() error {
	_, err := apiRequest("GET", "/health", nil)
	if err != nil {
		return fmt.Errorf("守护进程未运行")
	}
	return nil
}

// apiGet 发送 GET 请求到指定路径。
func apiGet(path string) (*APIResponse, error) {
	return apiRequest("GET", path, nil)
}

// apiPost 发送 POST 请求到指定路径，body 作为 JSON 请求体。
func apiPost(path string, body any) (*APIResponse, error) {
	return apiRequest("POST", path, body)
}

// apiPatch 发送 PATCH 请求到指定路径，body 作为 JSON 请求体。
func apiPatch(path string, body any) (*APIResponse, error) {
	return apiRequest("PATCH", path, body)
}

// apiDelete 发送 DELETE 请求到指定路径。
func apiDelete(path string) (*APIResponse, error) {
	return apiRequest("DELETE", path, nil)
}

// requireID 从 CLI 上下文获取第一个位置参数作为 ID，缺失时返回错误。
func requireID(c *cli.Context) (string, error) {
	id := c.Args().First()
	if id == "" {
		return "", fmt.Errorf("请指定 ID（用法: %s）", c.Command.Usage)
	}
	return id, nil
}

// checkResp 检查 API 响应是否成功（Code == 0），失败时返回错误。
func checkResp(resp *APIResponse, err error) (*APIResponse, error) {
	if err != nil {
		return nil, err
	}
	if resp.Code != 0 {
		return nil, fmt.Errorf("%s", resp.Message)
	}
	return resp, nil
}

// requireArgN 获取第 n 个位置参数（0-indexed），缺失时返回错误。
func requireArgN(c *cli.Context, n int, name string) (string, error) {
	if c.NArg() <= n {
		return "", fmt.Errorf("缺少参数: %s", name)
	}
	return c.Args().Get(n), nil
}

// --- Event Commands ---

// eventCmd 构建 "event" 命令及其完整的子命令树，包括：
// list（搜索/过滤）、show（详情）、create（创建）、edit（编辑）、delete（软删除）、
// status（切换状态）、reopen（重新开放）、complete（完成）、abandon（放弃）、
// extend（延期）、jump（跳转到其他事件）、link（关联文件路径）。
func eventCmd() *cli.Command {
	return &cli.Command{
		Name:  "event",
		Usage: "事件管理",
		Subcommands: []*cli.Command{
			{Name: "list", Usage: "列出/搜索事件", Action: eventListAction, Flags: eventFilterFlags()},
			{Name: "show", Usage: "事件详情", Action: eventShowAction},
			{Name: "create", Usage: "创建事件", Action: eventCreateAction, Flags: eventCreateFlags()},
			{Name: "edit", Usage: "编辑事件", Action: eventEditAction},
			{Name: "delete", Usage: "软删除事件", Action: eventDeleteAction},
			{Name: "status", Usage: "切换事件状态", Action: eventStatusAction},
			{Name: "reopen", Usage: "重新开放事件", Action: eventReopenAction, Flags: []cli.Flag{&cli.StringFlag{Name: "to", Usage: "新截止日期"}}},
			{Name: "complete", Usage: "完成事件", Action: eventCompleteAction, Flags: []cli.Flag{&cli.StringFlag{Name: "conclusion", Required: true}}},
			{Name: "abandon", Usage: "放弃事件", Action: eventAbandonAction, Flags: []cli.Flag{&cli.StringFlag{Name: "conclusion", Required: true}}},
			{Name: "extend", Usage: "延期", Action: eventExtendAction, Flags: []cli.Flag{&cli.StringFlag{Name: "to", Required: true}, &cli.StringFlag{Name: "reason", Required: true}}},
			{Name: "jump", Usage: "跳转事件", Action: eventJumpAction, Flags: []cli.Flag{&cli.StringFlag{Name: "to", Required: true}, &cli.StringFlag{Name: "reason", Required: true}, &cli.StringFlag{Name: "conclusion", Required: true}}},
			{Name: "link", Usage: "关联路径", Action: eventLinkAction, Flags: []cli.Flag{&cli.BoolFlag{Name: "remove"}}},
		},
	}
}

// eventFilterFlags 返回事件列表命令支持的过滤标志集合，
// 包括 status、category、tag、important、urgent、日期范围（from/to、deadline-from/deadline-to、plan-from/plan-to）、
// overdue 过滤和 sort 排序方式。
func eventFilterFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "status"},
		&cli.StringFlag{Name: "category"},
		&cli.StringFlag{Name: "tag"},
		&cli.BoolFlag{Name: "important"},
		&cli.BoolFlag{Name: "urgent"},
		&cli.StringFlag{Name: "from"},
		&cli.StringFlag{Name: "to"},
		&cli.StringFlag{Name: "deadline-from"},
		&cli.StringFlag{Name: "deadline-to"},
		&cli.StringFlag{Name: "plan-from"},
		&cli.StringFlag{Name: "plan-to"},
		&cli.StringFlag{Name: "overdue"},
		&cli.StringFlag{Name: "sort"},
	}
}

// eventCreateFlags 返回创建事件命令支持的标志集合，
// 包括 name（必填）、desc、category（默认 work）、type（默认 once）、
// plan-start、deadline、calendar-rule、important、urgent、tag 和 note。
func eventCreateFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "name", Required: true},
		&cli.StringFlag{Name: "desc"},
		&cli.StringFlag{Name: "category", Value: "work"},
		&cli.StringFlag{Name: "type", Value: "once"},
		&cli.StringFlag{Name: "plan-start"},
		&cli.StringFlag{Name: "deadline"},
		&cli.StringFlag{Name: "calendar-rule"},
		&cli.BoolFlag{Name: "important"},
		&cli.BoolFlag{Name: "urgent"},
		&cli.StringSliceFlag{Name: "tag"},
		&cli.StringFlag{Name: "note"},
	}
}

// eventListAction 处理 "event list" 命令。根据命令行标志构建查询参数
//（status、category、tag、important、urgent、overdue、from/to、deadline-from/deadline-to、
// plan-from/plan-to），第一个位置参数作为关键词搜索（q）。
// 请求 /api/events 端点，以表格形式输出事件列表，每行包含 ID、优先级标记、状态、名称和截止日期。
func eventListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := []string{}
	if c.String("status") != "" {
		params = append(params, "status="+c.String("status"))
	}
	if c.String("category") != "" {
		params = append(params, "category="+c.String("category"))
	}
	if c.String("tag") != "" {
		params = append(params, "tag="+c.String("tag"))
	}
	if c.Bool("important") {
		params = append(params, "important=true")
	}
	if c.Bool("urgent") {
		params = append(params, "urgent=true")
	}
	if c.String("overdue") != "" {
		params = append(params, "overdue="+c.String("overdue"))
	}
	if c.String("from") != "" {
		params = append(params, "from="+c.String("from"))
	}
	if c.String("to") != "" {
		params = append(params, "to="+c.String("to"))
	}
	if c.String("deadline-from") != "" {
		params = append(params, "deadline_from="+c.String("deadline-from"))
	}
	if c.String("deadline-to") != "" {
		params = append(params, "deadline_to="+c.String("deadline-to"))
	}
	if c.String("plan-from") != "" {
		params = append(params, "plan_from="+c.String("plan-from"))
	}
	if c.String("plan-to") != "" {
		params = append(params, "plan_to="+c.String("plan-to"))
	}
	// 关键词是第一个位置参数
	if c.NArg() > 0 {
		params = append(params, "q="+c.Args().First())
	}

	path := "/api/events"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}

	resp, err := checkResp(apiGet(path))
	if err != nil {
		return err
	}

	events, _ := resp.Data.([]any)
	fmt.Println("═══ Event List ═══")
	fmt.Println()
	if len(events) == 0 {
		fmt.Println("暂无事件")
		return nil
	}
	for _, ev := range events {
		e := ev.(map[string]any)
		id := int64(e["id"].(float64))
		status := e["status"].(string)
		name := e["name"].(string)
		deadline := e["deadline"].(string)
		imp := int(e["important"].(float64))
		urg := int(e["urgent"].(float64))
		marker := PriorityMarker(imp, urg)
		fmt.Printf("  [%d] %s [%s] %s  截止: %s\n", id, marker, status, name, deadline)
	}
	fmt.Printf("\n共 %d 个事件\n", len(events))
	return nil
}

// eventShowAction 处理 "event show" 命令。根据第一个位置参数（事件 ID）
// 请求 /api/events/{id} 端点，以详细格式输出事件的所有字段，
// 包括 ID、名称、分类、类型、状态、优先级、日期、延期记录、关联路径、标签和阶段进度。
func eventShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/events/" + id))
	if err != nil {
		return err
	}

	e := resp.Data.(map[string]any)
	fmt.Println("═══ Event Detail ═══")
	fmt.Println()
	fmt.Printf("ID:         %v\n", e["id"])
	fmt.Printf("名称:       %v\n", e["name"])
	fmt.Printf("分类:       %v\n", e["category"])
	fmt.Printf("类型:       %v\n", e["type"])
	fmt.Printf("状态:       %v\n", e["status"])
	imp := "否"
	if int(e["important"].(float64)) == 1 {
		imp = "是"
	}
	urg := "否"
	if int(e["urgent"].(float64)) == 1 {
		urg = "是"
	}
	fmt.Printf("重要:       %s    紧急: %s\n", imp, urg)
	fmt.Printf("截止日期:   %v\n", e["deadline"])
	if e["plan_start_date"] != nil && e["plan_start_date"].(string) != "" {
		fmt.Printf("计划开始:   %v\n", e["plan_start_date"])
	}
	if e["description"] != nil && e["description"].(string) != "" {
		fmt.Printf("描述:       %v\n", e["description"])
	}
	if e["note"] != nil && e["note"].(string) != "" {
		fmt.Printf("备注:       %v\n", e["note"])
	}

	// 延期记录
	if dc, ok := e["delay_count"].(float64); ok && dc > 0 {
		fmt.Printf("\n─── 延期记录 ───\n")
		fmt.Printf("延期次数:   %.0f\n", dc)
		if e["original_deadline"] != nil && e["original_deadline"].(string) != "" {
			fmt.Printf("原始截止:   %v\n", e["original_deadline"])
		}
		if e["delay_log"] != nil && e["delay_log"].(string) != "" {
			fmt.Printf("延期日志:\n")
			for _, line := range strings.Split(e["delay_log"].(string), "\n") {
				fmt.Printf("  %s\n", line)
			}
		}
	}

	// 跳转信息
	if e["jump_targets"] != nil && e["jump_targets"].(string) != "" {
		fmt.Printf("\n─── 跳转信息 ───\n")
		fmt.Printf("跳转目标:   %v\n", e["jump_targets"])
		if e["jump_reason"] != nil && e["jump_reason"].(string) != "" {
			fmt.Printf("跳转原因:   %v\n", e["jump_reason"])
		}
	}

	// 结局说明
	if e["conclusion_notes"] != nil && e["conclusion_notes"].(string) != "" {
		fmt.Printf("\n结局说明:   %v\n", e["conclusion_notes"])
	}

	// 关联路径
	if e["linked_paths"] != nil && e["linked_paths"].(string) != "" && e["linked_paths"].(string) != "[]" {
		fmt.Printf("\n关联路径:   %v\n", e["linked_paths"])
	}

	// 日历规则
	if e["calendar_rule"] != nil && e["calendar_rule"].(string) != "" {
		fmt.Printf("日历规则:   %v\n", e["calendar_rule"])
	}

	fmt.Printf("\n创建时间:   %v\n", e["created_at"])
	fmt.Printf("更新时间:   %v\n", e["updated_at"])

	// 阶段进度摘要
	stagesResp, err := checkResp(apiGet("/api/events/" + id + "/stages"))
	if err == nil {
		stages, _ := stagesResp.Data.([]any)
		if len(stages) > 0 {
			fmt.Printf("\n─── 阶段进度 (%d 个) ───\n", len(stages))
			for _, sv := range stages {
				s := sv.(map[string]any)
				sid := int64(s["id"].(float64))
				sStatus := s["status"].(string)
				mark := " "
				switch sStatus {
				case "completed":
					mark = "✓"
				case "skipped":
					mark = "⊘"
				case "active":
					mark = "→"
				case "pending":
					mark = "○"
				}
				sName := ""
				if s["name"] != nil {
					sName = s["name"].(string)
				}
				fmt.Printf("  [%d] %s %s  计划: %v\n", sid, mark, sName, s["plan_date"])
			}
		}
	}

	// 关联标签
	tagsResp, err := checkResp(apiGet("/api/events/" + id + "/stages"))
	_ = tagsResp
	// 标签通过 tag list + event 过滤查看，此处不重复请求

	return nil
}

// eventCreateAction 处理 "event create" 命令。将 CLI 标志映射为 API 请求体字段
//（如 --plan-start → plan_start_date），然后 POST 到 /api/events。
// category 默认 "work"，type 默认 "once"；tag 标志暂不转换为 ID。
func eventCreateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	body := map[string]any{
		"name":      c.String("name"),
		"category":  c.String("category"),
		"type":      c.String("type"),
		"important": c.Bool("important"),
		"urgent":    c.Bool("urgent"),
	}
	if c.String("desc") != "" {
		body["description"] = c.String("desc")
	}
	if c.String("plan-start") != "" {
		body["plan_start_date"] = c.String("plan-start")
	}
	if c.String("deadline") != "" {
		body["deadline"] = c.String("deadline")
	}
	if c.String("calendar-rule") != "" {
		body["calendar_rule"] = c.String("calendar-rule")
	}
	if c.String("note") != "" {
		body["note"] = c.String("note")
	}
	if c.StringSlice("tag") != nil {
		// Convert tag names to IDs would require lookup, skip for now
	}

	resp, err := apiPost("/api/events", body)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	e := resp.Data.(map[string]any)
	fmt.Printf("事件已创建 ✓ (ID: %v)\n", e["id"])
	return nil
}

// eventEditAction 处理 "event edit" 命令。第一个位置参数为事件 ID，
// 后续参数以 key=value 格式解析为补丁字段（如 name=新名称 deadline=2025-12-31），
// 然后 PATCH 到 /api/events/{id}。
func eventEditAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	if id == "" {
		return fmt.Errorf("请指定事件 ID")
	}
	// Parse remaining args as key=value pairs
	patch := map[string]any{}
	for i := 1; i < c.NArg(); i++ {
		parts := strings.SplitN(c.Args().Get(i), "=", 2)
		if len(parts) == 2 {
			patch[parts[0]] = parts[1]
		}
	}
	resp, err := apiPatch("/api/events/"+id, patch)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已更新 ✓")
	return nil
}

// eventDeleteAction 处理 "event delete" 命令。根据第一个位置参数（事件 ID）
// 发送 DELETE 请求到 /api/events/{id}，执行软删除。
func eventDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiDelete("/api/events/" + id))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("事件已删除 ✓")
	return nil
}

// eventStatusAction 处理 "event status" 命令。需要两个位置参数：<id> 和 <active|paused>，
// 将目标状态 POST 到 /api/events/{id}/status 端点。
func eventStatusAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireArgN(c, 0, "事件 ID")
	if err != nil {
		return err
	}
	status, err := requireArgN(c, 1, "目标状态 (active|paused)")
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/status", map[string]string{"status": status}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("状态已更新 ✓")
	return nil
}

// eventReopenAction 处理 "event reopen" 命令。将已完成或已放弃的事件重新开放。
// 可选 --to 标志指定新的截止日期，POST 到 /api/events/{id}/reopen。
func eventReopenAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	body := map[string]string{}
	if c.String("to") != "" {
		body["new_deadline"] = c.String("to")
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/reopen", body))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("事件已重新开放 ✓")
	return nil
}

// eventCompleteAction 处理 "event complete" 命令。标记事件为已完成，
// --conclusion 标志（必填）提供结论文本，POST 到 /api/events/{id}/complete。
func eventCompleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/complete", map[string]string{"conclusion_notes": c.String("conclusion")}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("事件已完成 ✓")
	return nil
}

// eventAbandonAction 处理 "event abandon" 命令。标记事件为已放弃，
// --conclusion 标志（必填）提供放弃原因，POST 到 /api/events/{id}/abandon。
func eventAbandonAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/abandon", map[string]string{"conclusion_notes": c.String("conclusion")}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("事件已放弃 ✓")
	return nil
}

// eventExtendAction 处理 "event extend" 命令。延长事件截止日期，
// --to（必填）为新截止日期，--reason（必填）为延期原因，
// POST 到 /api/events/{id}/extend。
func eventExtendAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/extend", map[string]string{"new_deadline": c.String("to"), "reason": c.String("reason")}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("截止日期已延期 ✓")
	return nil
}

// eventJumpAction 处理 "event jump" 命令。将事件跳转到一个或多个目标事件。
// --to 标志接受逗号分隔的目标事件 ID 列表（如 "1,2,3"），
// 内部解析为 int64 切片后 POST 到 /api/events/{id}/jump。
// 还需要 --reason 和 --conclusion 标志。
func eventJumpAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	targetStr := c.String("to")
	targets := []int64{}
	for _, s := range strings.Split(targetStr, ",") {
		if t, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			targets = append(targets, t)
		}
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/jump", map[string]any{
		"target_ids":       targets,
		"reason":           c.String("reason"),
		"conclusion_notes": c.String("conclusion"),
	}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("事件已跳转 ✓")
	return nil
}

// eventLinkAction 处理 "event link" 命令。为事件关联或移除文件路径。
// 第一个位置参数为事件 ID，第二个为文件路径。
// 使用 --remove 标志切换为移除操作（默认为添加），POST 到 /api/events/{id}/links。
func eventLinkAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	path, err := requireArgN(c, 1, "文件路径")
	if err != nil {
		return err
	}
	action := "add"
	if c.Bool("remove") {
		action = "remove"
	}
	resp, err := checkResp(apiPost("/api/events/"+id+"/links", map[string]any{"paths": []string{path}, "action": action}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("关联路径已更新 ✓")
	return nil
}

// --- Stage Commands ---

// stageCmd 构建 "stage" 命令及其子命令树，用于管理事件下的阶段。
// 子命令包括：list（阶段列表）、show（详情）、create（创建）、edit（编辑）、
// delete（删除）、activate（激活）、complete（完成）、skip（跳过）、log（追加进展日志）。
func stageCmd() *cli.Command {
	return &cli.Command{
		Name:  "stage",
		Usage: "阶段管理",
		Subcommands: []*cli.Command{
			{Name: "list", Usage: "阶段列表", Action: stageListAction},
			{Name: "show", Usage: "阶段详情", Action: stageShowAction},
			{Name: "create", Usage: "创建阶段", Action: stageCreateAction, Flags: []cli.Flag{&cli.StringFlag{Name: "name"}, &cli.StringFlag{Name: "desc"}, &cli.StringFlag{Name: "plan-date", Required: true}, &cli.StringFlag{Name: "deadline"}}},
			{Name: "edit", Usage: "编辑阶段", Action: stageEditAction},
			{Name: "delete", Usage: "删除阶段", Action: stageDeleteAction},
			{Name: "activate", Usage: "激活阶段", Action: stageActivateAction},
			{Name: "complete", Usage: "完成阶段", Action: stageCompleteAction, Flags: []cli.Flag{&cli.StringFlag{Name: "conclusion", Required: true}}},
			{Name: "skip", Usage: "跳过阶段", Action: stageSkipAction, Flags: []cli.Flag{&cli.StringFlag{Name: "conclusion", Required: true}}},
			{Name: "log", Usage: "追加进展日志", Action: stageLogAction},
		},
	}
}

// stageListAction 处理 "stage list" 命令。第一个位置参数为事件 ID，
// 请求 /api/events/{id}/stages 获取该事件的所有阶段。
// 使用状态标记：✓（completed）、⊘（skipped）、→（active）、○（pending）。
// 每行包含阶段 ID、状态标记、名称和计划日期。
func stageListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	eventID, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/events/" + eventID + "/stages"))
	if err != nil {
		return err
	}

	stages, _ := resp.Data.([]any)
	fmt.Printf("═══ Stages for Event %s ═══\n\n", eventID)
	if len(stages) == 0 {
		fmt.Println("暂无阶段")
		return nil
	}
	for _, sv := range stages {
		s := sv.(map[string]any)
		id := int64(s["id"].(float64))
		status := s["status"].(string)
		mark := " "
		switch status {
		case "completed":
			mark = "✓"
		case "skipped":
			mark = "⊘"
		case "active":
			mark = "→"
		case "pending":
			mark = "○"
		}
		name := ""
		if s["name"] != nil {
			name = s["name"].(string)
		}
		deadline := ""
		if s["deadline"] != nil && s["deadline"].(string) != "" {
			deadline = fmt.Sprintf("  截止: %v", s["deadline"])
		}
		fmt.Printf("  [%d] %s %s  计划: %v%s\n", id, mark, name, s["plan_date"], deadline)
	}
	return nil
}

// stageShowAction 处理 "stage show" 命令。根据第一个位置参数（阶段 ID）
// 请求 /api/stages/{id}，输出阶段的详细信息，包括 ID、名称、状态、计划日期、
// 截止日期、优先级、结论文本和进展日志（逐行编号显示）。
func stageShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/stages/" + id))
	if err != nil {
		return err
	}
	s := resp.Data.(map[string]any)
	fmt.Println("═══ Stage Detail ═══")
	fmt.Println()
	fmt.Printf("ID:         %v\n", s["id"])
	fmt.Printf("事件ID:     %v\n", s["event_id"])
	fmt.Printf("名称:       %v\n", s["name"])
	fmt.Printf("状态:       %v\n", s["status"])
	fmt.Printf("计划日期:   %v\n", s["plan_date"])
	if s["deadline"] != nil && s["deadline"].(string) != "" {
		fmt.Printf("截止日期:   %v\n", s["deadline"])
	}
	// 优先级
	if s["important"] != nil {
		imp := "否"
		if int(s["important"].(float64)) == 1 {
			imp = "是"
		}
		urg := "否"
		if int(s["urgent"].(float64)) == 1 {
			urg = "是"
		}
		fmt.Printf("重要:       %s    紧急: %s\n", imp, urg)
	}
	if s["description"] != nil && s["description"].(string) != "" {
		fmt.Printf("描述:       %v\n", s["description"])
	}
	if s["conclusion_notes"] != nil && s["conclusion_notes"].(string) != "" {
		fmt.Printf("结局说明:   %v\n", s["conclusion_notes"])
	}
	if s["reminder"] != nil && s["reminder"].(string) != "" {
		fmt.Printf("提醒配置:   %v\n", s["reminder"])
	}
	if s["progress_log"] != nil && s["progress_log"].(string) != "" {
		fmt.Println("\n进展日志:")
		lines := strings.Split(s["progress_log"].(string), "\n")
		for i, line := range lines {
			fmt.Printf("  %d. %s\n", i+1, line)
		}
	}
	fmt.Printf("\n创建时间:   %v\n", s["created_at"])
	fmt.Printf("更新时间:   %v\n", s["updated_at"])
	return nil
}

// stageCreateAction 处理 "stage create" 命令。第一个位置参数为父事件 ID，
// --plan-date（必填）为计划日期，可选 --name、--desc、--deadline。
// POST 到 /api/events/{id}/stages 创建新阶段。
func stageCreateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	eventID, err := requireID(c)
	if err != nil {
		return err
	}
	body := map[string]any{
		"plan_date": c.String("plan-date"),
	}
	if c.String("name") != "" {
		body["name"] = c.String("name")
	}
	if c.String("desc") != "" {
		body["description"] = c.String("desc")
	}
	if c.String("deadline") != "" {
		body["deadline"] = c.String("deadline")
	}
	resp, err := checkResp(apiPost("/api/events/"+eventID+"/stages", body))
	if err != nil {
		return err
	}
	s := resp.Data.(map[string]any)
	fmt.Printf("阶段已创建 ✓ (ID: %v)\n", s["id"])
	return nil
}

// stageEditAction 处理 "stage edit" 命令。第一个位置参数为阶段 ID，
// 后续参数以 key=value 格式解析为补丁字段，PATCH 到 /api/stages/{id}。
func stageEditAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	patch := map[string]any{}
	for i := 1; i < c.NArg(); i++ {
		parts := strings.SplitN(c.Args().Get(i), "=", 2)
		if len(parts) == 2 {
			patch[parts[0]] = parts[1]
		}
	}
	resp, err := checkResp(apiPatch("/api/stages/"+id, patch))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("阶段已更新 ✓")
	return nil
}

// stageDeleteAction 处理 "stage delete" 命令。根据第一个位置参数（阶段 ID）
// 发送 DELETE 请求到 /api/stages/{id}。
func stageDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiDelete("/api/stages/" + id))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("阶段已删除 ✓")
	return nil
}

// stageActivateAction 处理 "stage activate" 命令。根据第一个位置参数（阶段 ID）
// 发送 POST 请求到 /api/stages/{id}/activate，将阶段设为激活状态。
func stageActivateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/stages/"+id+"/activate", nil))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("阶段已激活 ✓")
	return nil
}

// stageCompleteAction 处理 "stage complete" 命令。标记阶段为已完成，
// --conclusion（必填）提供结论文本，POST 到 /api/stages/{id}/complete。
func stageCompleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/stages/"+id+"/complete", map[string]string{"conclusion_notes": c.String("conclusion")}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("阶段已完成 ✓")
	return nil
}

// stageSkipAction 处理 "stage skip" 命令。标记阶段为已跳过，
// --conclusion（必填）提供跳过原因，POST 到 /api/stages/{id}/skip。
func stageSkipAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/stages/"+id+"/skip", map[string]string{"conclusion_notes": c.String("conclusion")}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("阶段已跳过 ✓")
	return nil
}

// stageLogAction 处理 "stage log" 命令。第一个位置参数为阶段 ID，
// 后续所有位置参数用空格拼接为日志内容，POST 到 /api/stages/{id}/log
// 追加进展日志条目。
func stageLogAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	content := strings.Join(c.Args().Tail(), " ")
	resp, err := checkResp(apiPost("/api/stages/"+id+"/log", map[string]string{"content": content}))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("进展日志已追加 ✓")
	return nil
}

// --- Today Command ---

// todayCmd 构建 "today" 命令，显示今日待办事项汇总。
func todayCmd() *cli.Command {
	return &cli.Command{
		Name:   "today",
		Usage:  "今日待办",
		Action: todayAction,
	}
}

// todayAction 处理 "today" 命令。请求 /api/dashboard/today 获取今日待办数据，
// 以格式化方式输出：标题行显示日期和星期，每条待办显示优先级标记、事件名、
// 阶段名、截止日期和超期天数；底部汇总行显示总待办数、超期数和今日截止数。
func todayAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	resp, err := apiGet("/api/dashboard/today")
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}

	data := resp.Data.(map[string]any)
	date := data["date"].(string)
	weekday := data["weekday"].(string)
	fmt.Printf("═══ Today · %s %s ═══\n\n", date, weekday)

	stages, _ := data["stages"].([]any)
	if len(stages) == 0 {
		fmt.Println("今日无待办事项")
		return nil
	}

	for _, sv := range stages {
		s := sv.(map[string]any)
		marker := s["priority_marker"].(string)
		eventName := s["event_name"].(string)
		stageName := s["stage_name"].(string)
		deadline := s["deadline"].(string)

		overdueStr := ""
		if od, ok := s["overdue_days"].(float64); ok && od > 0 {
			overdueStr = fmt.Sprintf("（超期%.0f天）", od)
		}
		fmt.Printf("  %s %s\n", marker, eventName)
		fmt.Printf("    阶段: %s\n", stageName)
		fmt.Printf("    截止: %s%s\n", deadline, overdueStr)
		fmt.Println()
	}

	summary := data["summary"].(map[string]any)
	fmt.Printf("─────────────────────────────\n")
	fmt.Printf("共 %v 项待办  |  %v 项超期  |  %v 项今日截止\n", summary["total"], summary["overdue"], summary["today_deadline"])
	return nil
}

// --- Inbox Commands ---

// inboxCmd 构建 "inbox" 命令及其子命令树，用于管理站内信。
// 子命令包括：list（列表，支持 --type 和 --unread 过滤）、show（详情）、
// read（标记单条已读）、read-all（全部标记已读）、clear（清除单条）、clear-all（清除全部）。
func inboxCmd() *cli.Command {
	return &cli.Command{
		Name:  "inbox",
		Usage: "站内信管理",
		Subcommands: []*cli.Command{
			{Name: "list", Usage: "站内信列表", Action: inboxListAction, Flags: []cli.Flag{&cli.StringFlag{Name: "type"}, &cli.BoolFlag{Name: "unread"}}},
			{Name: "show", Usage: "单条详情", Action: inboxShowAction},
			{Name: "read", Usage: "标记已读", Action: inboxReadAction},
			{Name: "read-all", Usage: "全部标记已读", Action: inboxReadAllAction},
			{Name: "clear", Usage: "清除单条", Action: inboxClearAction},
			{Name: "clear-all", Usage: "清除全部", Action: inboxClearAllAction},
		},
	}
}

// inboxListAction 处理 "inbox list" 命令。支持 --type 按类型过滤和 --unread 仅显示未读。
// 请求 /api/inbox 端点，输出每条站内信的 ID、已读状态、类型、时间和内容，
// 底部汇总总数和未读数。
func inboxListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := []string{}
	if c.String("type") != "" {
		params = append(params, "type="+c.String("type"))
	}
	if c.Bool("unread") {
		params = append(params, "unread=true")
	}
	path := "/api/inbox"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}
	resp, err := checkResp(apiGet(path))
	if err != nil {
		return err
	}

	items, _ := resp.Data.([]any)
	fmt.Println("═══ Inbox ═══")
	fmt.Println()
	var unread int
	for _, iv := range items {
		m := iv.(map[string]any)
		id := int64(m["id"].(float64))
		readMark := "已读"
		if int(m["is_read"].(float64)) == 0 {
			readMark = "未读"
			unread++
		}
		content := m["content"].(string)
		if len(content) > 60 {
			content = content[:60] + "..."
		}
		fmt.Printf("  [%d] [%s] [%s]  %s  %s\n", id, readMark, m["type"], m["created_at"], content)
	}
	fmt.Printf("\n─────────────────────────────\n")
	fmt.Printf("共 %d 条  |  %d 条未读\n", len(items), unread)
	return nil
}

// inboxShowAction 处理 "inbox show" 命令。根据第一个位置参数（消息 ID）
// 请求 /api/inbox/{id}，输出消息的完整详情。
func inboxShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/inbox/" + id))
	if err != nil {
		return err
	}
	m := resp.Data.(map[string]any)
	fmt.Printf("ID:       %v\n", m["id"])
	fmt.Printf("类型:     %v\n", m["type"])
	fmt.Printf("时间:     %v\n", m["created_at"])
	if m["related_event_id"] != nil {
		fmt.Printf("关联事件: %v\n", m["related_event_id"])
	}
	if m["related_stage_id"] != nil {
		fmt.Printf("关联阶段: %v\n", m["related_stage_id"])
	}
	fmt.Printf("内容:\n  %v\n", m["content"])
	return nil
}

// inboxReadAction 处理 "inbox read" 命令。根据第一个位置参数（消息 ID）
// 发送 PATCH 请求到 /api/inbox/{id}/read，标记单条消息为已读。
func inboxReadAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiPatch("/api/inbox/"+id+"/read", nil))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("已标记已读 ✓")
	return nil
}

// inboxReadAllAction 处理 "inbox read-all" 命令。POST 到 /api/inbox/read-all，
// 将所有站内信标记为已读。
func inboxReadAllAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/inbox/read-all", nil))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("全部已标记已读 ✓")
	return nil
}

// inboxClearAction 处理 "inbox clear" 命令。根据第一个位置参数（消息 ID）
// 发送 DELETE 请求到 /api/inbox/{id}，清除单条消息。
func inboxClearAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiDelete("/api/inbox/" + id))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("已清除 ✓")
	return nil
}

// inboxClearAllAction 处理 "inbox clear-all" 命令。POST 到 /api/inbox/clear-all，
// 清除所有站内信。
func inboxClearAllAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	resp, err := checkResp(apiPost("/api/inbox/clear-all", nil))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("全部已清除 ✓")
	return nil
}

// --- Tag Commands ---

// tagCmd 构建 "tag" 命令及其子命令树，用于管理标签。
// 子命令包括：list（列表）、show（详情及关联事件）、create（创建，支持 --desc 和 --color）、
// edit（编辑，key=value 格式）、delete（删除）。
func tagCmd() *cli.Command {
	return &cli.Command{
		Name:  "tag",
		Usage: "标签管理",
		Subcommands: []*cli.Command{
			{Name: "list", Usage: "标签列表", Action: tagListAction},
			{Name: "show", Usage: "标签详情", Action: tagShowAction},
			{Name: "create", Usage: "创建标签", Action: tagCreateAction, Flags: []cli.Flag{&cli.StringFlag{Name: "desc"}, &cli.StringFlag{Name: "color"}}},
			{Name: "edit", Usage: "编辑标签", Action: tagEditAction},
			{Name: "delete", Usage: "删除标签", Action: tagDeleteAction},
		},
	}
}

// tagListAction 处理 "tag list" 命令。请求 /api/tags 获取所有标签，
// 输出每个标签的 ID、名称和描述（如有）。
func tagListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/tags"))
	if err != nil {
		return err
	}
	tags, _ := resp.Data.([]any)
	fmt.Println("═══ Tags ═══")
	fmt.Println()
	if len(tags) == 0 {
		fmt.Println("暂无标签")
		return nil
	}
	for _, tv := range tags {
		t := tv.(map[string]any)
		id := int64(t["id"].(float64))
		fmt.Printf("  [%d] %v", id, t["name"])
		if t["description"] != nil && t["description"].(string) != "" {
			fmt.Printf(" - %v", t["description"])
		}
		fmt.Println()
	}
	return nil
}

// tagShowAction 处理 "tag show" 命令。根据第一个位置参数（标签 ID）
// 请求 /api/tags/{id}，输出标签名称、描述及其关联的所有事件列表。
func tagShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/tags/" + id))
	if err != nil {
		return err
	}
	data := resp.Data.(map[string]any)
	tag := data["tag"].(map[string]any)
	events := data["events"].([]any)
	fmt.Printf("标签: %v\n描述: %v\n\n关联事件:\n", tag["name"], tag["description"])
	if len(events) == 0 {
		fmt.Println("  （无关联事件）")
	}
	for _, ev := range events {
		e := ev.(map[string]any)
		eid := int64(e["id"].(float64))
		fmt.Printf("  [%d] %v (%v)\n", eid, e["name"], e["status"])
	}
	return nil
}

// tagCreateAction 处理 "tag create" 命令。第一个位置参数为标签名称，
// 可选 --desc（描述）和 --color（颜色），POST 到 /api/tags 创建标签。
func tagCreateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	name := c.Args().First()
	body := map[string]string{"name": name}
	if c.String("desc") != "" {
		body["description"] = c.String("desc")
	}
	if c.String("color") != "" {
		body["color"] = c.String("color")
	}
	resp, err := apiPost("/api/tags", body)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	t := resp.Data.(map[string]any)
	fmt.Printf("标签已创建 ✓ (ID: %v)\n", t["id"])
	return nil
}

// tagEditAction 处理 "tag edit" 命令。第一个位置参数为标签 ID，
// 后续参数以 key=value 格式解析为补丁字段，PATCH 到 /api/tags/{id}。
func tagEditAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	patch := map[string]any{}
	for i := 1; i < c.NArg(); i++ {
		parts := strings.SplitN(c.Args().Get(i), "=", 2)
		if len(parts) == 2 {
			patch[parts[0]] = parts[1]
		}
	}
	resp, err := checkResp(apiPatch("/api/tags/"+id, patch))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("标签已更新 ✓")
	return nil
}

// tagDeleteAction 处理 "tag delete" 命令。根据第一个位置参数（标签 ID）
// 发送 DELETE 请求到 /api/tags/{id}。
func tagDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiDelete("/api/tags/" + id))
	if err != nil {
		return err
	}
	_ = resp
	fmt.Println("标签已删除 ✓")
	return nil
}

// --- Log Commands ---

// logCmd 构建 "log" 命令及其子命令树，用于查看活动日志。
// 子命令包括：list（日志列表，支持按 operation、object-type、object-id 和日期范围过滤）、
// show（单条日志详情）。
func logCmd() *cli.Command {
	return &cli.Command{
		Name:  "log",
		Usage: "活动日志",
		Subcommands: []*cli.Command{
			{Name: "list", Usage: "日志列表", Action: logListAction, Flags: []cli.Flag{
				&cli.StringFlag{Name: "operation"},
				&cli.StringFlag{Name: "object-type"},
				&cli.StringFlag{Name: "object-id"},
				&cli.StringFlag{Name: "from"},
				&cli.StringFlag{Name: "to"},
			}},
			{Name: "show", Usage: "日志详情", Action: logShowAction},
		},
	}
}

// logListAction 处理 "log list" 命令。根据命令行标志构建查询参数
//（operation、object_type、object_id、from、to），请求 /api/logs 端点。
// 每行输出日志 ID、时间戳、操作类型、对象类型/ID 和变更摘要。
func logListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := []string{}
	if c.String("operation") != "" {
		params = append(params, "operation="+c.String("operation"))
	}
	if c.String("object-type") != "" {
		params = append(params, "object_type="+c.String("object-type"))
	}
	if c.String("object-id") != "" {
		params = append(params, "object_id="+c.String("object-id"))
	}
	if c.String("from") != "" {
		params = append(params, "from="+c.String("from"))
	}
	if c.String("to") != "" {
		params = append(params, "to="+c.String("to"))
	}
	path := "/api/logs"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}
	resp, err := checkResp(apiGet(path))
	if err != nil {
		return err
	}

	logs, _ := resp.Data.([]any)
	fmt.Println("═══ Activity Log ═══")
	fmt.Println()
	if len(logs) == 0 {
		fmt.Println("暂无日志")
		return nil
	}
	for _, lv := range logs {
		l := lv.(map[string]any)
		id := int64(l["id"].(float64))
		fmt.Printf("  [%d] %s  [%s]  %s %s  %s\n", id, l["timestamp"], l["operation"], l["object_type"], l["object_id"], l["change_summary"])
	}
	return nil
}

// logShowAction 处理 "log show" 命令。根据第一个位置参数（日志 ID）
// 请求 /api/logs/{id}，输出日志的完整详情：时间、操作、对象、摘要和操作者。
func logShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id, err := requireID(c)
	if err != nil {
		return err
	}
	resp, err := checkResp(apiGet("/api/logs/" + id))
	if err != nil {
		return err
	}
	l := resp.Data.(map[string]any)
	fmt.Printf("ID:       %v\n", l["id"])
	fmt.Printf("时间:     %v\n", l["timestamp"])
	fmt.Printf("操作:     %v\n", l["operation"])
	fmt.Printf("对象:     %v %v\n", l["object_type"], l["object_id"])
	fmt.Printf("摘要:     %v\n", l["change_summary"])
	fmt.Printf("操作者:   %v\n", l["operator"])
	return nil
}

// --- Export Commands ---

// exportCmd 构建 "export" 命令及其子命令树，用于将数据导出为可读格式（默认 Markdown）。
// 子命令包括：event（单个事件）、events（事件列表，支持 status/category 过滤）、
// stages（事件阶段）、report（报告，支持日期范围）、log（活动日志）、tags（标签列表）。
func exportCmd() *cli.Command {
	return &cli.Command{
		Name:  "export",
		Usage: "数据导出",
		Subcommands: []*cli.Command{
			{Name: "event", Usage: "导出单个事件", Action: exportEventAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}}},
			{Name: "events", Usage: "导出事件列表", Action: exportEventsAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}, &cli.StringFlag{Name: "status"}, &cli.StringFlag{Name: "category"}}},
			{Name: "stages", Usage: "导出阶段", Action: exportStagesAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}}},
			{Name: "report", Usage: "导出报告", Action: exportReportAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}, &cli.StringFlag{Name: "from"}, &cli.StringFlag{Name: "to"}}},
			{Name: "log", Usage: "导出活动日志", Action: exportLogAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}}},
			{Name: "tags", Usage: "导出标签", Action: exportTagsAction, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "md"}}},
		},
	}
}

// exportEventAction 处理 "export event" 命令。根据第一个位置参数（事件 ID）和 --format 标志，
// 通过 rawGet 获取导出内容并直接输出到 stdout。
func exportEventAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	format := c.String("format")
	body, err := rawGet(fmt.Sprintf("/api/export/events/%s?format=%s", id, format))
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// exportEventsAction 处理 "export events" 命令。支持 --format、--status、--category 过滤，
// 通过 rawGet 获取导出内容并直接输出到 stdout。
func exportEventsAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := []string{"format=" + c.String("format")}
	if c.String("status") != "" {
		params = append(params, "status="+c.String("status"))
	}
	if c.String("category") != "" {
		params = append(params, "category="+c.String("category"))
	}
	body, err := rawGet("/api/export/events?" + strings.Join(params, "&"))
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// exportStagesAction 处理 "export stages" 命令。根据第一个位置参数（事件 ID）和 --format 标志，
// 通过 rawGet 获取该事件所有阶段的导出内容并输出到 stdout。
func exportStagesAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	eventID := c.Args().First()
	format := c.String("format")
	body, err := rawGet(fmt.Sprintf("/api/export/stages/%s?format=%s", eventID, format))
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// exportReportAction 处理 "export report" 命令。支持 --format 和日期范围过滤（--from、--to），
// 通过 rawGet 获取报告导出内容并输出到 stdout。
func exportReportAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	params := []string{"format=" + c.String("format")}
	if c.String("from") != "" {
		params = append(params, "from="+c.String("from"))
	}
	if c.String("to") != "" {
		params = append(params, "to="+c.String("to"))
	}
	body, err := rawGet("/api/export/report?" + strings.Join(params, "&"))
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// exportLogAction 处理 "export log" 命令。根据 --format 标志，
// 通过 rawGet 获取活动日志的导出内容并输出到 stdout。
func exportLogAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	format := c.String("format")
	body, err := rawGet("/api/export/log?format=" + format)
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// exportTagsAction 处理 "export tags" 命令。根据 --format 标志，
// 通过 rawGet 获取标签列表的导出内容并输出到 stdout。
func exportTagsAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	format := c.String("format")
	body, err := rawGet("/api/export/tags?format=" + format)
	if err != nil {
		return err
	}
	fmt.Print(string(body))
	return nil
}

// rawGet 从守护进程获取原始响应内容（字节），用于导出端点。
// 与 apiRequest 不同，rawGet 不解析 JSON，直接返回原始 body。
// 同样采用 UDS 优先 + TCP 回退策略，超时时间为 30 秒（导出内容可能较大）。
func rawGet(path string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			return net.DialTimeout("unix", mustResolveSocketPath(), sockTimeout)
		},
	}
	client.Transport = transport

	resp, err := client.Get("http://localhost" + path)
	if err != nil {
		// Fallback to TCP
		client.Transport = nil
		resp, err = client.Get("http://localhost" + path)
		if err != nil {
			return nil, fmt.Errorf("连接守护进程失败: %w", err)
		}
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// --- Config Commands ---

// configCmd 构建 "config" 命令及其子命令树，用于管理 TaskFlow 配置。
// 子命令包括：show（查看当前配置）、set（修改单个配置项）、reset（重置为默认值，需 --confirm）。
func configCmd() *cli.Command {
	return &cli.Command{
		Name:  "config",
		Usage: "配置管理",
		Subcommands: []*cli.Command{
			{Name: "show", Usage: "查看配置", Action: configShowAction},
			{Name: "set", Usage: "修改配置", Action: configSetAction},
			{Name: "reset", Usage: "重置配置", Action: configResetAction, Flags: []cli.Flag{&cli.BoolFlag{Name: "confirm"}}},
		},
	}
}

// configShowAction 处理 "config show" 命令。加载配置文件，若为首次运行则显示欢迎信息；
// 否则以缩进 JSON 格式输出当前配置。
func configShowAction(c *cli.Context) error {
	cfg, firstRun, err := LoadConfig()
	if err != nil {
		return err
	}
	if firstRun {
		PrintFirstRunMessage()
		return nil
	}
	data, _ := json.MarshalIndent(cfg, "", "  ")
	fmt.Println(string(data))
	return nil
}

// configSetAction 处理 "config set" 命令。需要两个位置参数：<key> <value>。
// 支持的 key 包括：user.name、daemon.log_level、daemon.http_port、display.no_color，
// 以及 time_aliases.<alias> 格式的自定义时间别名。修改后保存到配置文件。
func configSetAction(c *cli.Context) error {
	if c.NArg() < 2 {
		return fmt.Errorf("用法: taskflow config set <key> <value>")
	}
	key := c.Args().Get(0)
	value := c.Args().Get(1)

	cfg, _, err := LoadConfig()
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
		// Check if it's a time alias
		if strings.HasPrefix(key, "time_aliases.") {
			alias := strings.TrimPrefix(key, "time_aliases.")
			cfg.TimeAliases[alias] = value
		} else {
			return fmt.Errorf("未知配置项: %s", key)
		}
	}

	if err := SaveConfig(cfg); err != nil {
		return err
	}
	fmt.Println("配置已更新 ✓")
	return nil
}

// configResetAction 处理 "config reset" 命令。必须提供 --confirm 标志确认操作。
// 将配置重置为 DefaultConfig() 并保存。
func configResetAction(c *cli.Context) error {
	if !c.Bool("confirm") {
		return fmt.Errorf("请使用 --confirm 确认重置")
	}
	cfg := DefaultConfig()
	if err := SaveConfig(cfg); err != nil {
		return err
	}
	fmt.Println("配置已重置为默认值 ✓")
	return nil
}

// --- Daemon Commands ---

// daemonCmd 构建 "daemon" 命令及其子命令树，用于管理 TaskFlow 守护进程。
// 子命令包括：run（前台运行）、start（后台启动）、stop（停止）、status（查看状态）。
func daemonCmd() *cli.Command {
	return &cli.Command{
		Name:  "daemon",
		Usage: "守护进程管理",
		Subcommands: []*cli.Command{
			{Name: "run", Usage: "前台运行", Action: daemonRunAction},
			{Name: "start", Usage: "后台启动", Action: daemonStartAction},
			{Name: "stop", Usage: "停止守护进程", Action: daemonStopAction},
			{Name: "status", Usage: "守护进程状态", Action: daemonStatusAction},
		},
	}
}

// daemonRunAction 处理 "daemon run" 命令，在前台运行守护进程。
// 流程：1) 确保数据目录存在；2) 加载配置（首次运行显示欢迎信息）；
// 3) 初始化数据库 Store；4) 写入 PID 文件；5) 启动定时调度器 Scheduler；
// 6) 启动 HTTP Server（UDS + 可选 TCP）；7) 阻塞等待停止信号（来自 /api/daemon/stop 或 OS 信号）；
// 8) 收到信号后依次停止调度器和服务器。
func daemonRunAction(c *cli.Context) error {
	EnsureDir()

	cfg, firstRun, err := LoadConfig()
	if err != nil {
		return err
	}
	if firstRun {
		PrintFirstRunMessage()
	}

	store, err := NewStore()
	if err != nil {
		return fmt.Errorf("初始化数据库失败: %w", err)
	}
	defer store.Close()

	// Write PID
	pid := strconv.Itoa(os.Getpid())
	os.WriteFile(PIDPath(), []byte(pid), 0600)

	scheduler := NewScheduler(store, cfg)
	scheduler.Start()

	server := NewServer(store, cfg, scheduler)
	if err := server.Start(); err != nil {
		return err
	}

	fmt.Printf("TaskFlow 守护进程已启动 (PID: %s)\n", pid)
	fmt.Printf("  UDS: %s\n", cfg.ResolvedSocketPath())
	if cfg.Daemon.HTTPEnabled {
		fmt.Printf("  TCP: %s:%d\n", cfg.Daemon.HTTPHost, cfg.Daemon.HTTPPort)
	}

	// Wait for stop signal (from /api/daemon/stop or OS signal)
	<-server.QuitChan()

	scheduler.Stop()
	server.Stop()
	return nil
}

// daemonStartAction 处理 "daemon start" 命令，在后台启动守护进程。
// 先检查 PID 文件判断是否已有实例运行（通过 kill(pid, 0) 探测进程存活）；
// 若未运行，则以子进程方式执行 "taskflow daemon run"，然后以 200ms 间隔
// 轮询 /health 端点等待就绪，最多重试 25 次（约 5 秒）。
func daemonStartAction(c *cli.Context) error {
	// Check if already running
	pidData, _ := os.ReadFile(PIDPath())
	if len(pidData) > 0 {
		pid, _ := strconv.Atoi(strings.TrimSpace(string(pidData)))
		if pid > 0 {
			err := syscall.Kill(pid, 0)
			if err == nil {
				return fmt.Errorf("守护进程已在运行 (PID: %d)", pid)
			}
		}
	}

	// Start daemon in background
	cmd := exec.Command(os.Args[0], "daemon", "run")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动守护进程失败: %w", err)
	}

	// Wait for it to be ready
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		_, err := apiRequest("GET", "/health", nil)
		if err == nil {
			return nil
		}
	}
	return nil
}

// daemonStopAction 处理 "daemon stop" 命令。向守护进程的 /api/daemon/stop 端点
// 发送 POST 请求，通知其优雅退出。
func daemonStopAction(c *cli.Context) error {
	resp, err := apiPost("/api/daemon/stop", nil)
	if err != nil {
		return fmt.Errorf("连接守护进程失败")
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("守护进程已停止 ✓")
	return nil
}

// daemonStatusAction 处理 "daemon status" 命令。请求 /api/daemon/status 获取守护进程状态，
// 输出运行状态、PID 以及监听地址（UDS 和可选 TCP）。
// 不会自动拉起守护进程——若未运行，直接报告"未运行"。
func daemonStatusAction(c *cli.Context) error {
	if err := checkDaemon(); err != nil {
		fmt.Println("═══ Daemon Status ═══")
		fmt.Println()
		fmt.Println("状态: 未运行")
		return nil
	}
	resp, err := apiGet("/api/daemon/status")
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	data := resp.Data.(map[string]any)
	fmt.Println("═══ Daemon Status ═══")
	fmt.Println()
	fmt.Printf("状态:       %v\n", data["status"])
	fmt.Printf("PID:        %v\n", data["pid"])
	cfg, _, _ := LoadConfig()
	if cfg != nil {
		fmt.Printf("\n监听地址:\n")
		fmt.Printf("  · UDS:  %s\n", cfg.ResolvedSocketPath())
		if cfg.Daemon.HTTPEnabled {
			fmt.Printf("  · TCP:  %s:%d\n", cfg.Daemon.HTTPHost, cfg.Daemon.HTTPPort)
		}
	}
	return nil
}

// --- Interactive Shell ---

// runShell 启动交互式 REPL Shell。流程：
// 1) 确保守护进程运行；2) 加载命令历史；3) 将终端切换到 raw 模式以支持
// 逐字符读取和方向键处理；4) 进入主循环，处理以下按键：
//   - Ctrl+C：清空当前行
//   - Ctrl+D：退出 Shell
//   - Enter：执行当前行命令（通过 buildShellApp 构建临时 CLI 应用运行）
//   - 方向键上/下：浏览命令历史
//   - Backspace：删除最后一个字符
//   - 其他字符：追加到当前行
//
// 若终端不支持 raw 模式，自动回退到 runLineShell。
func runShell() error {
	if err := ensureDaemon(); err != nil {
		return err
	}

	// Load history
	history := loadHistory()
	historyIdx := len(history)

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		// Fallback to line-based shell
		return runLineShell()
	}
	defer term.Restore(fd, oldState)

	fmt.Print("taskflow> ")

	var line []rune
	for {
		b := make([]byte, 1)
		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			break
		}

		ch := b[0]

		switch {
		case ch == 3: // Ctrl+C
			fmt.Print("\r\ntaskflow> ")
			line = nil
		case ch == 4: // Ctrl+D
			fmt.Println("exit")
			saveHistory(history)
			return nil
		case ch == 13 || ch == 10: // Enter
			fmt.Println()
			cmd := strings.TrimSpace(string(line))
			if cmd == "" {
				fmt.Print("taskflow> ")
				line = nil
				continue
			}
			if cmd == "exit" || cmd == "quit" {
				saveHistory(history)
				return nil
			}
			history = append(history, cmd)
			if len(history) > 1000 {
				history = history[1:]
			}
			historyIdx = len(history)

			// Execute command
			args := append([]string{"taskflow"}, splitArgs(cmd)...)
			app := buildShellApp()
			if err := app.Run(args); err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			}
			fmt.Print("taskflow> ")
			line = nil
		case ch == 27: // Escape sequence (arrow keys)
			os.Stdin.Read(b) // skip [
			os.Stdin.Read(b)
			switch b[0] {
			case 'A': // Up
				if historyIdx > 0 {
					historyIdx--
					line = []rune(history[historyIdx])
					fmt.Print("\r\033[K")
					fmt.Printf("taskflow> %s", string(line))
				}
			case 'B': // Down
				if historyIdx < len(history)-1 {
					historyIdx++
					line = []rune(history[historyIdx])
				} else {
					historyIdx = len(history)
					line = nil
				}
				fmt.Print("\r\033[K")
				fmt.Printf("taskflow> %s", string(line))
			}
		case ch == 127: // Backspace
			if len(line) > 0 {
				line = line[:len(line)-1]
				fmt.Print("\r\033[K")
				fmt.Printf("taskflow> %s", string(line))
			}
		default:
			line = append(line, rune(ch))
			fmt.Print(string(ch))
		}
	}

	saveHistory(history)
	return nil
}

// buildShellApp 为交互式 Shell 构建一个临时的 cli.App 实例。
// 注册所有子命令（event、stage、today、inbox、tag、log、export、config、daemon），
// 并隐藏内置帮助命令（HideHelp: true），因为 Shell 模式下用户直接输入子命令。
func buildShellApp() *cli.App {
	return &cli.App{
		Name:   "taskflow",
		HideHelp: true,
		Commands: []*cli.Command{
			eventCmd(),
			stageCmd(),
			todayCmd(),
			inboxCmd(),
			tagCmd(),
			logCmd(),
			exportCmd(),
			configCmd(),
			daemonCmd(),
		},
	}
}

// splitArgs 将命令行字符串按空格分割为参数切片，同时正确处理双引号包围的参数。
// 引号内的空格不会作为分隔符，引号本身会被移除。
// 例如: `event edit 1 name="hello world"` → ["event", "edit", "1", "name=hello world"]
func splitArgs(s string) []string {
	var args []string
	var current strings.Builder
	inQuote := false
	for _, ch := range s {
		switch {
		case ch == '"':
			inQuote = !inQuote
		case ch == ' ' && !inQuote:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

// runLineShell 是 runShell 的回退模式，当终端不支持 raw 模式时使用。
// 基于 bufio.Scanner 逐行读取输入，不支持方向键历史导航，
// 但保留了命令历史的加载和保存功能。
func runLineShell() error {
	scanner := bufio.NewScanner(os.Stdin)
	history := loadHistory()

	fmt.Print("taskflow> ")
	for scanner.Scan() {
		cmd := strings.TrimSpace(scanner.Text())
		if cmd == "" {
			fmt.Print("taskflow> ")
			continue
		}
		if cmd == "exit" || cmd == "quit" {
			saveHistory(history)
			return nil
		}

		history = append(history, cmd)

		args := append([]string{"taskflow"}, splitArgs(cmd)...)
		app := buildShellApp()
		if err := app.Run(args); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		}
		fmt.Print("taskflow> ")
	}

	saveHistory(history)
	return nil
}

// loadHistory 从 HistoryPath() 读取命令历史文件，按行分割为字符串切片。
// 若历史记录超过 1000 条，只保留最近 1000 条。
func loadHistory() []string {
	data, err := os.ReadFile(HistoryPath())
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > 1000 {
		lines = lines[len(lines)-1000:]
	}
	return lines
}

// saveHistory 将命令历史写入 HistoryPath() 文件，每行一条历史命令。
// 若历史记录超过 1000 条，只保存最近 1000 条。自动创建配置目录（如不存在）。
func saveHistory(history []string) {
	if len(history) > 1000 {
		history = history[len(history)-1000:]
	}
	os.MkdirAll(ConfigDir(), 0700)
	os.WriteFile(HistoryPath(), []byte(strings.Join(history, "\n")), 0600)
}
