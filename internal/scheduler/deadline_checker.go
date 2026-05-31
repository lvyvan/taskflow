package scheduler

import (
	"fmt"
	"log/slog"

	"taskflow/internal/model"
)

// checkDeadlines 根据日期和完成状态执行自动状态推进。
// 每分钟运行一次，处理三种情况：
//
//  1. 阶段激活：plan_date <= 今天的待开始阶段自动设为 active 状态。
//
//  2. 事件激活：plan_start_date <= 今天的待开始事件自动设为 active 状态，
//     并记录活动日志。
//
//  3. 事件 awaiting_completion 转换：检查活跃事件的两个条件：
//     a) 对 "once" 类型事件：若所有阶段已完成或已跳过，
//        事件转为 awaiting_completion 并创建站内信建议。
//     b) 若事件的 deadline <= 今天且事件至少有一个阶段，
//        事件转为 awaiting_completion。若无阶段，
//        仅发送超期通知（用户尚未开始执行）。
//
// 所有站内信创建前使用 store.HasToday() 去重，避免重复消息。
func (sc *Scheduler) checkDeadlines() {
	today := model.TodayStr()
	operator := sc.config.User.Name
	db := sc.store.DB()

	// ---- 1. 自动激活 plan_date 已到达的待开始阶段 ----
	rows, err := db.Query("SELECT id FROM stages WHERE is_deleted=0 AND status='pending' AND plan_date<=?", today)
	if err != nil {
		slog.Warn("截止检查: 查询待激活阶段失败", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			slog.Warn("截止检查: 扫描阶段 ID 失败", "error", err)
			continue
		}
		if _, err := db.Exec("UPDATE stages SET status=?, updated_at=? WHERE id=?", model.StageActive, model.NowStr(), id); err != nil {
			slog.Warn("截止检查: 激活阶段失败", "stage_id", id, "error", err)
		}
	}

	// ---- 2. 自动激活 plan_start_date 已到达的待开始事件 ----
	rows2, err := db.Query("SELECT id FROM events WHERE is_deleted=0 AND status='pending' AND plan_start_date IS NOT NULL AND plan_start_date<=?", today)
	if err != nil {
		slog.Warn("截止检查: 查询待激活事件失败", "error", err)
		return
	}
	defer rows2.Close()

	for rows2.Next() {
		var id int64
		if err := rows2.Scan(&id); err != nil {
			slog.Warn("截止检查: 扫描事件 ID 失败", "error", err)
			continue
		}
		if _, err := db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusActive, model.NowStr(), id); err != nil {
			slog.Warn("截止检查: 激活事件失败", "event_id", id, "error", err)
			continue
		}
		sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "pending -> active (自动)", operator)
	}

	// ---- 3. 检查应转为 awaiting_completion 的事件 ----
	rows3, err := db.Query("SELECT id, type, deadline FROM events WHERE is_deleted=0 AND status='active'")
	if err != nil {
		slog.Warn("截止检查: 查询活跃事件失败", "error", err)
		return
	}
	defer rows3.Close()

	for rows3.Next() {
		var id int64
		var eventType, deadline string
		if err := rows3.Scan(&id, &eventType, &deadline); err != nil {
			slog.Warn("截止检查: 扫描活跃事件失败", "error", err)
			continue
		}

		// 跟踪是否已转换，避免重复通知
		transitioned := false

		// 检查：所有阶段已完成（仅 once 类型）
		if eventType == string(model.TypeOnce) {
			var total, done, skipped int
			err := db.QueryRow(
				"SELECT COUNT(*), COALESCE(SUM(CASE WHEN status='completed' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='skipped' THEN 1 ELSE 0 END),0) FROM stages WHERE event_id=? AND is_deleted=0", id,
			).Scan(&total, &done, &skipped)
			if err != nil {
				slog.Warn("截止检查: 查询事件阶段统计失败", "event_id", id, "error", err)
				continue
			}
			if total > 0 && done+skipped >= total {
				if _, err := db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusAwaitingCompletion, model.NowStr(), id); err != nil {
					slog.Warn("截止检查: 更新事件状态失败", "event_id", id, "error", err)
					continue
				}
				sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "active -> awaiting_completion", operator)

				var eventName string
				if err := db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName); err != nil {
					slog.Warn("截止检查: 查询事件名称失败", "event_id", id, "error", err)
				} else {
					msg := fmt.Sprintf("事件「%s」所有阶段已完成，建议确认完成", eventName)
					if !sc.store.HasToday(msg, &id, nil) {
						sc.store.CreateInbox("suggestion", msg, &id, nil)
					}
				}
				transitioned = true
			}
		}

		// 检查：截止日期已到（若上面已转换则跳过）
		// 仅在事件至少有一个阶段时标记 awaiting_completion
		// （无阶段 + 截止日期 = 用户尚未开始执行）
		if !transitioned && deadline <= today {
			var stageCount int
			if err := db.QueryRow("SELECT COUNT(*) FROM stages WHERE event_id=? AND is_deleted=0", id).Scan(&stageCount); err != nil {
				slog.Warn("截止检查: 查询事件阶段数失败", "event_id", id, "error", err)
				continue
			}
			if stageCount > 0 {
				if _, err := db.Exec("UPDATE events SET status=?, updated_at=? WHERE id=?", model.StatusAwaitingCompletion, model.NowStr(), id); err != nil {
					slog.Warn("截止检查: 更新事件状态失败", "event_id", id, "error", err)
					continue
				}
				sc.store.LogActivity("status_change", "event", fmt.Sprintf("%d", id), "active -> awaiting_completion (deadline)", operator)

				var eventName string
				if err := db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName); err != nil {
					slog.Warn("截止检查: 查询事件名称失败", "event_id", id, "error", err)
				} else {
					msg := fmt.Sprintf("事件「%s」deadline 已到达，建议确认完成", eventName)
					if !sc.store.HasToday(msg, &id, nil) {
						sc.store.CreateInbox("overdue", msg, &id, nil)
					}
				}
			} else {
				// 无阶段但截止日期已过——仅发送超期通知
				var eventName string
				if err := db.QueryRow("SELECT name FROM events WHERE id=?", id).Scan(&eventName); err != nil {
					slog.Warn("截止检查: 查询事件名称失败", "event_id", id, "error", err)
					continue
				}
				overdueDays := model.DaysBetween(deadline, today)
				msg := fmt.Sprintf("事件「%s」已超期 %d 天，尚未创建任何阶段", eventName, overdueDays)
				if !sc.store.HasToday(msg, &id, nil) {
					sc.store.CreateInbox("overdue", msg, &id, nil)
				}
			}
		}
	}
}
