# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

TaskFlow is a personal task management tool covering work, study, exercise, and life scenarios. It emphasizes execution tracking and review, runs fully offline with no external dependencies. The project is by Astraxis.

## Build & Test Commands

```bash
# Build
go build -o taskflow ./cmd/taskflow/

# Cross-compile
GOOS=linux GOARCH=arm64 go build -o taskflow-linux-arm64 ./cmd/taskflow/
GOOS=darwin GOARCH=arm64 go build -o taskflow-macos-arm64 ./cmd/taskflow/

# Run all tests
go test -v ./...

# Run specific test
go test -v -run TestCreateEvent

# Race detection
go test -race ./...

# Coverage
go test -cover ./...
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out

# Static analysis
go vet ./...
```

## Running the Application

```bash
# Interactive shell (REPL)
./taskflow

# Single command mode
./taskflow event list
./taskflow today

# Daemon management
./taskflow daemon run      # foreground (debug/systemd)
./taskflow daemon start    # background
./taskflow daemon stop
./taskflow daemon status
```

CLI auto-starts the daemon if it's not running (polls /health, 5s timeout).

## Architecture

**Client-server architecture with daemon process.** The daemon is the sole database owner and exposes REST APIs. The CLI is an HTTP client + terminal renderer.

```
┌──────────┐  UDS     ┌──────────────────────────┐  SQLite  ┌──────────┐
│   CLI    │═════════→│       守护进程            │────────→│  data.db │
│ (客户端) │══════════│  HTTP 服务 + 调度引擎     │         └──────────┘
└──────────┘          └──────────────────────────┘
                              ↑
┌──────────┐  TCP             │
│  Web UI  │══════════════════╝
└──────────┘  127.0.0.1:19527
```

**Communication channels:**
- **UDS** (HTTP over Unix Socket): `~/.astraxis/taskflow/taskflow.sock` — primary for CLI
- **TCP localhost**: `127.0.0.1:19527` — for Web UI (configurable, can be disabled)
- CLI auto-fallback: UDS → TCP if socket unavailable

**Tech stack:** Go 1.22+, `modernc.org/sqlite` (pure Go, no CGO), `spf13/cobra` (CLI), `robfig/cron/v3` (scheduling), `fatih/color` (terminal colors), `golang.org/x/term` (raw terminal), Go 1.22+ stdlib `http.ServeMux`, SQLite FTS5 for full-text search, `log/slog` JSON to stderr.

## Package Structure

```
cmd/taskflow/main.go              ← Entry point, calls cli.Execute()
internal/
  model/                          ← Data models, state machines, validation (zero dependencies)
    error.go                        AppError, ErrorCode, factory functions
    event.go                        Event struct, Status/Type/Category enums
    stage.go                        Stage struct, StageStatus enum
    tag.go                          Tag struct
    inbox.go                        Inbox struct
    activity_log.go                 ActivityLog struct
    transition.go                   State machine (validTransitions, CanTransition, IsTerminal)
    filter.go                       EventFilter, LogFilter
    util.go                         NowStr, TodayStr, PriorityMarker, DaysBetween, SanitizeFTSQuery
  config/                         ← Configuration management
    types.go                        Config, DaemonConfig, ScheduledAction, etc.
    path.go                         ConfigDir, DataDir, DBPath, ExpandPath, EnsureDir
    config.go                       DefaultConfig, LoadConfig, SaveConfig
  store/                          ← SQLite data access layer
    store.go                        Store struct, NewStore, migrate (schema + indexes + FTS5)
    event_store.go                  Event CRUD + lifecycle (13 methods)
    stage_store.go                  Stage CRUD + lifecycle (9 methods) + auto-progress checks
    tag_store.go                    Tag CRUD + GetEventTags (new)
    inbox_store.go                  Inbox CRUD + HasToday (dedup)
    log_store.go                    Activity logging + queries
    dashboard_store.go              TodayData, QuadrantData, ProgressData
    export_store.go                 CSV export (4 methods)
  server/                         ← HTTP API server
    server.go                       Server struct, Start/Stop, buildMux (43 routes)
    response.go                     APIResponse envelope, helpers
    handler_event.go                13 event handlers
    handler_stage.go                9 stage handlers
    handler_tag.go                  5 tag handlers
    handler_inbox.go                6 inbox handlers
    handler_log.go                  2 log handlers
    handler_config.go               2 config handlers
    handler_export.go               6 export handlers
    handler_dashboard.go            3 dashboard handlers
  scheduler/                      ← Cron-based scheduling engine
    scheduler.go                    Scheduler struct, Start/Stop
    actions.go                      6 predefined actions + custom action executor
    deadline_checker.go             Auto-activate + awaiting_completion transitions
    cron_helper.go                  TimeAliasToCron, CalendarRuleToCron, NextCronDate
  client/                         ← HTTP client (CLI → daemon)
    client.go                       APIClient, UDS+TCP fallback, context injection
    daemon.go                       EnsureDaemon, CheckDaemon, StopDaemon
  cli/                            ← Cobra command definitions
    root.go                         Execute(), rootCmd, PersistentPreRunE
    event.go                        12 event subcommands
    stage.go                        9 stage subcommands
    today.go                        today command
    inbox.go                        6 inbox subcommands
    tag.go                          5 tag subcommands
    log.go                          2 log subcommands
    export.go                       6 export subcommands
    config_cmd.go                   3 config subcommands
    daemon_cmd.go                   4 daemon subcommands
    daemon_bridge.go                Store/Scheduler/Server lifecycle wrappers
    shell.go                        Interactive REPL (raw + line fallback)
    helper.go                       checkResp, parseKeyValues, boolToInt
    render/                       ← Terminal rendering (vertical card layout)
      color.go                      StatusIcon, PriorityColor, Sprint, safe type assertions
      table.go                      CJK width utils, OverdueDays, FormatReadStatus
      progress.go                   ProgressBar [████░░] 60% (3/5)
      event_render.go               EventList (card), EventDetail (vertical fields)
      stage_render.go               StageList, StageDetail
      today_render.go               TodayView
      inbox_render.go               InboxList, InboxDetail
      tag_render.go                 TagList, TagDetail
      log_render.go                 ActivityLogList, ActivityLogDetail
      daemon_render.go              DaemonStatus, ConfigShow, FirstRunMessage
```

## Core Domain Concepts

**Event** → has multiple **Stages** (execution units). Events have a lifecycle state machine:

```
pending → active → awaiting_completion → completed/jumped/abandoned
              ↕
            paused
```

- Terminal states: `completed`, `jumped`, `abandoned` — cannot be changed
- `awaiting_completion` is auto-triggered when all stages done or deadline reached
- Stages have their own state machine: `pending → active → completed/skipped`
- All deletes are **soft deletes** (is_deleted + deleted_at)
- All changes are logged to **activity_logs** (immutable audit trail)

**Event types:** `once` (one-time) vs `recurring` (calendar-rule based, lazy stage generation)

**Four-quadrant priority:** `[!!]` important+urgent, `[!-]` important, `[-!]` urgent, `[-]` normal

## Key Implementation Patterns

**Error handling:** Uses `AppError` struct with HTTP-semantic codes (400/404/409/500/503). Factory functions: `ValidationErrorf`, `NotFoundf`, `Conflictf`.

**Database:** SQLite WAL mode, 5000ms busy timeout. Schema migration via `CREATE IF NOT EXISTS`. Nullable fields use `sql.NullString`/`sql.NullInt64`.

**API responses:** Standard envelope `{code, message, data}`. Code 0 = success, non-zero = error (mirrors HTTP status semantics).

**Rendering:** Vertical card layout — no tables, no tabwriter, no column alignment. Pure `fmt.Fprintf` line-by-line output. Colors only for status icons and priority markers.

**Config path:** `~/.astraxis/taskflow/taskflow_config.json` (0600 permissions). Data at `~/.astraxis/taskflow/data/data.db`.

**Language convention:** Internal identifiers (enums, config keys, command keywords, API fields) in English. User-facing text (prompts, help, errors, inbox messages) in Chinese.

## Data Directory Structure

```
~/.astraxis/taskflow/
├── taskflow_config.json
├── taskflow.sock          # UDS (runtime)
├── taskflow.pid           # PID file (runtime)
├── history                # Shell command history
└── data/
    └── data.db            # SQLite main database
```
