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

const sockTimeout = 5 * time.Second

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

func apiURL(path string) string {
	return "http://localhost" + path
}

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

func mustResolveSocketPath() string {
	cfg, _, _ := LoadConfig()
	if cfg != nil {
		return cfg.ResolvedSocketPath()
	}
	return ExpandPath(DefaultSocketPath)
}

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

func apiGet(path string) (*APIResponse, error) {
	return apiRequest("GET", path, nil)
}

func apiPost(path string, body any) (*APIResponse, error) {
	return apiRequest("POST", path, body)
}

func apiPatch(path string, body any) (*APIResponse, error) {
	return apiRequest("PATCH", path, body)
}

func apiDelete(path string) (*APIResponse, error) {
	return apiRequest("DELETE", path, nil)
}

// --- Event Commands ---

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
	// Keyword is the first positional arg
	if c.NArg() > 0 {
		params = append(params, "q="+c.Args().First())
	}

	path := "/api/events"
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}

	resp, err := apiGet(path)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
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
		status := e["status"].(string)
		name := e["name"].(string)
		deadline := e["deadline"].(string)
		imp := int(e["important"].(float64))
		urg := int(e["urgent"].(float64))
		marker := PriorityMarker(imp, urg)
		fmt.Printf("  %s [%s] %s  截止: %s\n", marker, status, name, deadline)
	}
	fmt.Printf("\n共 %d 个事件\n", len(events))
	return nil
}

func eventShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiGet("/api/events/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}

	e := resp.Data.(map[string]any)
	fmt.Println("═══ Event Detail ═══")
	fmt.Println()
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
	if e["description"] != nil && e["description"].(string) != "" {
		fmt.Printf("描述:       %v\n", e["description"])
	}
	if e["note"] != nil && e["note"].(string) != "" {
		fmt.Printf("备注:       %v\n", e["note"])
	}
	return nil
}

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

func eventDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiDelete("/api/events/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已删除 ✓")
	return nil
}

func eventStatusAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	if c.NArg() < 2 {
		return fmt.Errorf("用法: taskflow event status <id> <active|paused>")
	}
	id := c.Args().Get(0)
	status := c.Args().Get(1)
	resp, err := apiPost("/api/events/"+id+"/status", map[string]string{"status": status})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("状态已更新 ✓")
	return nil
}

func eventReopenAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	body := map[string]string{}
	if c.String("to") != "" {
		body["new_deadline"] = c.String("to")
	}
	resp, err := apiPost("/api/events/"+id+"/reopen", body)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已重新开放 ✓")
	return nil
}

func eventCompleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/events/"+id+"/complete", map[string]string{"conclusion_notes": c.String("conclusion")})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已完成 ✓")
	return nil
}

func eventAbandonAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/events/"+id+"/abandon", map[string]string{"conclusion_notes": c.String("conclusion")})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已放弃 ✓")
	return nil
}

func eventExtendAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/events/"+id+"/extend", map[string]string{"new_deadline": c.String("to"), "reason": c.String("reason")})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("截止日期已延期 ✓")
	return nil
}

func eventJumpAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	targetStr := c.String("to")
	targets := []int64{}
	for _, s := range strings.Split(targetStr, ",") {
		if t, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			targets = append(targets, t)
		}
	}
	resp, err := apiPost("/api/events/"+id+"/jump", map[string]any{
		"target_ids":       targets,
		"reason":           c.String("reason"),
		"conclusion_notes": c.String("conclusion"),
	})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("事件已跳转 ✓")
	return nil
}

func eventLinkAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	path := c.Args().Get(1)
	action := "add"
	if c.Bool("remove") {
		action = "remove"
	}
	resp, err := apiPost("/api/events/"+id+"/links", map[string]any{"paths": []string{path}, "action": action})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("关联路径已更新 ✓")
	return nil
}

// --- Stage Commands ---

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

func stageListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	eventID := c.Args().First()
	resp, err := apiGet("/api/events/" + eventID + "/stages")
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}

	stages, _ := resp.Data.([]any)
	fmt.Printf("═══ Stages for Event %s ═══\n\n", eventID)
	if len(stages) == 0 {
		fmt.Println("暂无阶段")
		return nil
	}
	for _, sv := range stages {
		s := sv.(map[string]any)
		status := s["status"].(string)
		mark := " "
		switch status {
		case "completed":
			mark = "✓"
		case "skipped":
			mark = "⊘"
		case "active":
			mark = "→"
		}
		name := ""
		if s["name"] != nil {
			name = s["name"].(string)
		}
		fmt.Printf("  [%s] %s  计划: %v\n", mark, name, s["plan_date"])
	}
	return nil
}

func stageShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiGet("/api/stages/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	s := resp.Data.(map[string]any)
	fmt.Println("═══ Stage Detail ═══")
	fmt.Println()
	fmt.Printf("名称:       %v\n", s["name"])
	fmt.Printf("状态:       %v\n", s["status"])
	fmt.Printf("计划日期:   %v\n", s["plan_date"])
	if s["deadline"] != nil {
		fmt.Printf("截止日期:   %v\n", s["deadline"])
	}
	if s["conclusion_notes"] != nil && s["conclusion_notes"].(string) != "" {
		fmt.Printf("结局说明:   %v\n", s["conclusion_notes"])
	}
	if s["progress_log"] != nil && s["progress_log"].(string) != "" {
		fmt.Println("\n进展日志:")
		lines := strings.Split(s["progress_log"].(string), "\n")
		for i, line := range lines {
			fmt.Printf("  %d. %s\n", i+1, line)
		}
	}
	return nil
}

func stageCreateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	eventID := c.Args().First()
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
	resp, err := apiPost("/api/events/"+eventID+"/stages", body)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	s := resp.Data.(map[string]any)
	fmt.Printf("阶段已创建 ✓ (ID: %v)\n", s["id"])
	return nil
}

func stageEditAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	patch := map[string]any{}
	for i := 1; i < c.NArg(); i++ {
		parts := strings.SplitN(c.Args().Get(i), "=", 2)
		if len(parts) == 2 {
			patch[parts[0]] = parts[1]
		}
	}
	resp, err := apiPatch("/api/stages/"+id, patch)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("阶段已更新 ✓")
	return nil
}

func stageDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiDelete("/api/stages/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("阶段已删除 ✓")
	return nil
}

func stageActivateAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/stages/"+id+"/activate", nil)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("阶段已激活 ✓")
	return nil
}

func stageCompleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/stages/"+id+"/complete", map[string]string{"conclusion_notes": c.String("conclusion")})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("阶段已完成 ✓")
	return nil
}

func stageSkipAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPost("/api/stages/"+id+"/skip", map[string]string{"conclusion_notes": c.String("conclusion")})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("阶段已跳过 ✓")
	return nil
}

func stageLogAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	content := strings.Join(c.Args().Tail(), " ")
	resp, err := apiPost("/api/stages/"+id+"/log", map[string]string{"content": content})
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("进展日志已追加 ✓")
	return nil
}

// --- Today Command ---

func todayCmd() *cli.Command {
	return &cli.Command{
		Name:   "today",
		Usage:  "今日待办",
		Action: todayAction,
	}
}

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
	resp, err := apiGet(path)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}

	items, _ := resp.Data.([]any)
	fmt.Println("═══ Inbox ═══")
	fmt.Println()
	var unread int
	for _, iv := range items {
		m := iv.(map[string]any)
		readMark := "read"
		if int(m["is_read"].(float64)) == 0 {
			readMark = "unread"
			unread++
		}
		fmt.Printf("  [%s] [%s]  %s  %s\n", readMark, m["type"], m["created_at"], m["content"])
	}
	fmt.Printf("\n─────────────────────────────\n")
	fmt.Printf("共 %d 条  |  %d 条未读\n", len(items), unread)
	return nil
}

func inboxShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiGet("/api/inbox/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	m := resp.Data.(map[string]any)
	fmt.Printf("类型: %v\n时间: %v\n内容: %v\n", m["type"], m["created_at"], m["content"])
	return nil
}

func inboxReadAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiPatch("/api/inbox/"+id+"/read", nil)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("已标记已读 ✓")
	return nil
}

func inboxReadAllAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	apiPost("/api/inbox/read-all", nil)
	fmt.Println("全部已标记已读 ✓")
	return nil
}

func inboxClearAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	apiDelete("/api/inbox/" + id)
	fmt.Println("已清除 ✓")
	return nil
}

func inboxClearAllAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	apiPost("/api/inbox/clear-all", nil)
	fmt.Println("全部已清除 ✓")
	return nil
}

// --- Tag Commands ---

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

func tagListAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	resp, err := apiGet("/api/tags")
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	tags, _ := resp.Data.([]any)
	fmt.Println("═══ Tags ═══")
	fmt.Println()
	for _, tv := range tags {
		t := tv.(map[string]any)
		fmt.Printf("  [%v] %v", t["id"], t["name"])
		if t["description"] != nil && t["description"].(string) != "" {
			fmt.Printf(" - %v", t["description"])
		}
		fmt.Println()
	}
	return nil
}

func tagShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiGet("/api/tags/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	data := resp.Data.(map[string]any)
	tag := data["tag"].(map[string]any)
	events := data["events"].([]any)
	fmt.Printf("标签: %v\n描述: %v\n\n关联事件:\n", tag["name"], tag["description"])
	for _, ev := range events {
		e := ev.(map[string]any)
		fmt.Printf("  - %v (%v)\n", e["name"], e["status"])
	}
	return nil
}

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

func tagEditAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	patch := map[string]any{}
	for i := 1; i < c.NArg(); i++ {
		parts := strings.SplitN(c.Args().Get(i), "=", 2)
		if len(parts) == 2 {
			patch[parts[0]] = parts[1]
		}
	}
	resp, _ := apiPatch("/api/tags/"+id, patch)
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	fmt.Println("标签已更新 ✓")
	return nil
}

func tagDeleteAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	apiDelete("/api/tags/" + id)
	fmt.Println("标签已删除 ✓")
	return nil
}

// --- Log Commands ---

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
	resp, err := apiGet(path)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}

	logs, _ := resp.Data.([]any)
	fmt.Println("═══ Activity Log ═══")
	fmt.Println()
	for _, lv := range logs {
		l := lv.(map[string]any)
		fmt.Printf("  %s  [%s]  %s %s  %s\n", l["timestamp"], l["operation"], l["object_type"], l["object_id"], l["change_summary"])
	}
	return nil
}

func logShowAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
	}
	id := c.Args().First()
	resp, err := apiGet("/api/logs/" + id)
	if err != nil {
		return err
	}
	if resp.Code != 0 {
		return fmt.Errorf("%s", resp.Message)
	}
	l := resp.Data.(map[string]any)
	fmt.Printf("时间:     %v\n操作:     %v\n对象:     %v %v\n摘要:     %v\n操作者:   %v\n", l["timestamp"], l["operation"], l["object_type"], l["object_id"], l["change_summary"], l["operator"])
	return nil
}

// --- Export Commands ---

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

// rawGet fetches raw content from the server (for export endpoints).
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

func daemonStatusAction(c *cli.Context) error {
	if err := ensureDaemon(); err != nil {
		return err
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

func saveHistory(history []string) {
	if len(history) > 1000 {
		history = history[len(history)-1000:]
	}
	os.MkdirAll(ConfigDir(), 0700)
	os.WriteFile(HistoryPath(), []byte(strings.Join(history, "\n")), 0600)
}
