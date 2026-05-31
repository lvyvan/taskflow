// Package scheduler 提供基于 cron 的调度引擎，支撑以下功能：
//   - 周期性提醒（早间待办、截止预警）
//   - 回顾报告生成（下班前回顾、每周回顾）
//   - 站内信汇总和超期检测
//   - 事件和阶段的自动状态推进
//   - 自定义 shell 命令按计划执行
//
// 所有调度动作通过 Config 配置，在 Start() 时注册到
// robfig/cron 引擎。调度器还运行每分钟一次的截止日期检查器，
// 自动激活待开始的阶段/事件，并在适当时将活跃事件转为 awaiting_completion。
package scheduler

import (
	"log/slog"

	"github.com/robfig/cron/v3"

	"taskflow/internal/config"
	"taskflow/internal/store"
)

// Scheduler 使用 cron 引擎管理调度动作。
//
// 持有数据 Store、应用 Config 的引用，
// 以及一个 robfig/cron.Cron 实例，用于在配置的时间
// 派发注册的函数。stopCh 通道用于通知优雅关闭。
type Scheduler struct {
	// cron 是底层的 robfig/cron 引擎。
	cron *cron.Cron

	// store 提供持久化数据层的访问（事件、阶段、
	// 站内信、活动日志等）。
	store *store.Store

	// config 持有应用配置，包括调度动作列表、
	// 自定义动作和时间别名。
	config *config.Config

	// stopCh 在调度器完全停止后关闭。
	stopCh chan struct{}
}

// NewScheduler 使用给定的 Store 和 Config 创建新的 Scheduler。
//
// 初始化一个空的 robfig/cron.Cron 实例（禁用秒级精度——
// 使用标准 5 字段 cron 表达式）和一个用于优雅关闭通知的停止通道。
func NewScheduler(st *store.Store, cfg *config.Config) *Scheduler {
	return &Scheduler{
		cron:   cron.New(),
		store:  st,
		config: cfg,
		stopCh: make(chan struct{}),
	}
}

// Start 启动调度器，注册所有配置的动作并启动 cron 引擎。步骤如下：
//
//  1. 遍历 Config.ScheduledActions，解析每个动作的时间
//     （将 "HH:MM" 别名转为 cron 表达式），注册对应的预定义动作
//     （如 morning_reminder、evening_review）。
//
//  2. 遍历 Config.CustomActions，解析其 cron 表达式
//     （直接来自 Cron 字段或通过 TimeAlias），注册每个
//     shell 命令的执行。
//
//  3. 注册每分钟一次的截止日期检查器（"* * * * *"），
//     调用 checkDeadlines 自动激活阶段/事件，并在适当时
//     将活跃事件转为 awaiting_completion。
//
//  4. 启动底层 cron 引擎，开始在计划时间派发注册的函数。
func (sc *Scheduler) Start() {
	// 注册所有调度动作
	for _, sa := range sc.config.ScheduledActions {
		schedule, err := sc.config.GetScheduledActionTime(sa)
		if err != nil {
			slog.Warn("跳过调度动作: 无法解析时间", "action", sa.Action, "error", err)
			continue
		}
		action := sa.Action
		// 若需要，将时间别名（HH:MM）转为 cron 表达式
		cronExpr := schedule
		if len(schedule) == 5 && schedule[2] == ':' {
			cronExpr = TimeAliasToCron(schedule)
		}
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			slog.Warn("跳过调度动作: 无效 cron 表达式", "action", sa.Action, "cron", cronExpr, "error", err)
			continue
		}
		sc.cron.AddFunc(cronExpr, func() {
			sc.executeAction(action)
		})
		slog.Info("注册调度动作", "action", action, "cron", cronExpr)
	}

	// 注册自定义动作
	for _, ca := range sc.config.CustomActions {
		cronExpr := ""
		if ca.Cron != "" {
			cronExpr = ca.Cron
		} else if ca.TimeAlias != "" {
			t, err := sc.config.ResolveTimeAlias(ca.TimeAlias)
			if err == nil {
				cronExpr = TimeAliasToCron(t)
			}
		}
		if cronExpr == "" {
			slog.Warn("跳过自定义动作: 未配置有效时间", "name", ca.Name)
			continue
		}
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			slog.Warn("跳过自定义动作: 无效 cron 表达式", "name", ca.Name, "cron", cronExpr, "error", err)
			continue
		}
		action := ca
		sc.cron.AddFunc(cronExpr, func() {
			sc.executeCustomAction(action)
		})
		slog.Info("注册自定义动作", "name", ca.Name, "cron", cronExpr)
	}

	// 每分钟检查截止日期
	sc.cron.AddFunc("* * * * *", func() {
		sc.checkDeadlines()
	})

	sc.cron.Start()
	slog.Info("调度器已启动")
}

// Stop 优雅停止调度器。停止底层 cron 引擎，
// 等待所有当前运行的任务完成，然后关闭 stopCh
// 通知关闭已完成。
func (sc *Scheduler) Stop() {
	ctx := sc.cron.Stop()
	<-ctx.Done()
	close(sc.stopCh)
	slog.Info("调度器已停止")
}
