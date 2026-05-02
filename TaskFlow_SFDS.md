# TaskFlow · 个人事项管理工具 · 软件功能设计说明书

---

## 一、产品概述

### 1.1 产品命名

公司：**Astraxis**。产品：**TaskFlow**。

### 1.2 定位

个人事项全生命周期管理工具，覆盖工作、学习、运动、生活等场景，强调执行推进与回顾。完全离线运行，无外部依赖。

### 1.3 交付范围

跨平台（Linux arm64/x86_64、macOS）命令行工具。采用客户端/服务端架构——守护进程作为应用服务器和调度器，CLI 作为 HTTP 客户端通过 UDS 与守护进程通信。REST API 层为 Web UI 扩展预留（未来 Web UI 可覆盖 Windows 用户）。

### 1.4 设计原则

| 原则 | 说明 |
|------|------|
| 阶段驱动 | "阶段"是执行的原子单位，事件由至少一个阶段构成 |
| 四象限决策 | "重要 × 紧急"二维矩阵辅助优先级判断 |
| 软提醒 | 所有提醒为站内消息，不强制打断 |
| 可追溯 | 所有数据变更记录活动日志 |
| 逻辑删除 | 所有删除均为软删除，应用层行为与硬删除一致（见 1.5） |
| 自动化有限推进 | 系统可自动推进至中间态，终态必须用户手动确认 |
| 单一数据所有者 | 守护进程是数据库的唯一访问者 |

### 1.5 术语表

| 术语 | 定义 |
|------|------|
| 事件（Event） | 用户关注的一件事情，拥有目标、分类、生命周期和多个阶段 |
| 阶段（Stage） | 事件的执行单元，承载具体行动和提醒，是执行的原子单位 |
| 进展日志 | 阶段内的追加式格式化文本记录，非独立实体 |
| 站内信（Inbox） | 系统生成的非侵入式通知消息，存储于数据库中 |
| 提醒（Reminder） | 站内信的一种类型，由调度引擎在特定时间触发生成 |
| 软删除 | 数据标记为已删除（`is_deleted` + `deleted_at`），在所有查询、列表、过滤、搜索、统计中均不可见，详情查询返回 404，但数据保留在数据库中 |

### 1.6 语言规范
 
语言分三层管理：

| 层面 | 语言 | 范围 |
|------|------|------|
| 内部标识符 | 英文 | 数据库枚举值、配置键名、命令关键字、API 字段名、状态值、分类值、类型值 |
| 业务数据展示 | 英文 | 命令输出和 API 响应中的状态（`active`）、分类（`work`）、类型（`once`）等枚举值直接以英文展示 |
| CLI 界面标题 | 英文 | 分隔线标题如 `═══ Today ═══`、`═══ Event Detail ═══` 等，作为界面品牌标识 |
| 其他用户可见文本 | 中文 | 提示信息、帮助文本、错误信息、站内信正文、导出中的描述性文字 |

**示例**：

```
═══ Today · 2025-01-15 Wed ═══

[!!] 产品需求评审
  阶段: 评审材料准备
  截止: 今日 17:30
  分类: work    标签: #product #Q1

共 3 项待办  |  1 项超期  |  2 项今日截止
```

### 1.7 ID 生成策略

所有实体使用 SQLite `INTEGER PRIMARY KEY AUTOINCREMENT`，各表独立计数。CLI 中直接输入数字，子命令隐含表名区分（`event show 1` vs `stage show 1`）。标签 ID 对用户可见（可通过 `taskflow tag show 1` 查看详情），但 `--tag` 过滤器接受标签名（不区分大小写），用户无需记住标签 ID。

---

## 二、系统架构

### 2.1 架构概览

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

| 组件 | 角色 |
|------|------|
| 守护进程 | 应用服务器 + 调度器。唯一数据库连接持有者，提供 REST API，运行调度引擎 |
| CLI | HTTP 客户端 + 终端渲染器。解析命令 → 通过 UDS 发送 HTTP 请求 → 将 JSON 响应格式化为终端输出 |
| Web UI | 独立项目（V1 不实现）。通过 TCP 连接 REST API |

### 2.2 通信机制——HTTP over UDS

HTTP 是应用层协议，UDS（Unix Domain Socket）是传输层通道。HTTP 请求通过 UDS 传输，类似 Docker CLI 通过 `/var/run/docker.sock` 与 Docker daemon 通信。

| 传输通道 | 用途 | 监听地址 |
|----------|------|----------|
| UDS（HTTP over Unix Socket） | CLI 通信 | `~/.astraxis/taskflow/taskflow.sock` |
| TCP localhost（HTTP over TCP） | Web UI 通信 | `127.0.0.1:19527`（可配置、可关闭） |

两条通道使用同一套路由，仅传输层不同。Linux 和 macOS 均原生支持 UDS，无需回退机制。

### 2.3 CLI 行为流程

**单命令模式**（有参数）：

```
解析参数 → 连接 UDS（失败则自动拉起守护进程，轮询 /health 直到就绪，超时 5 秒）
→ 发送 HTTP 请求 → 接收 JSON → 格式化终端输出 → 退出
```

**交互式 Shell**（无参数）：见第七章 7.1 节。

CLI 完全不接触数据库文件。

### 2.4 源文件划分（6 个）

```
main.go       # 入口、CLI 命令定义（urfave/cli）、交互式 Shell、终端格式化、HTTP 客户端
models.go     # 数据模型、状态机、业务校验、错误类型定义
store.go      # SQLite 数据访问、schema 定义与迁移、活动日志、CSV 导出
server.go     # 双监听器（UDS+TCP）、REST API handlers、守护进程生命周期
scheduler.go  # 定时调度引擎（robfig/cron）、站内信生成、提醒
config.go     # 配置加载/保存、时间别名解析、默认值管理、PID 文件
```

### 2.5 技术选型

| 项 | 选型 | 说明 |
|----|------|------|
| Go 版本 | 1.22+ | |
| SQLite 驱动 | `modernc.org/sqlite` | 纯 Go，无 CGO |
| CLI 框架 | `github.com/urfave/cli/v2` | 声明式命令定义、参数解析、帮助文本自动生成 |
| 终端控制 | `golang.org/x/term` | Go 官方扩展库，终端原始模式、窗口大小检测 |
| cron 引擎 | `github.com/robfig/cron/v3` | cron 表达式解析与调度，Go 社区事实标准 |
| HTTP 路由 | Go 1.22+ 标准库 `http.ServeMux` | |
| 全文搜索 | SQLite FTS5 | |
| 日志 | `log/slog`，JSON 格式输出到 stderr | |

**依赖关系**：

```
main.go
  ├── urfave/cli/v2      (命令定义和解析)
  ├── golang.org/x/term  (Shell 终端模式、窗口宽度检测)
  └── config.go

models.go
  └── (仅标准库)

store.go
  └── modernc.org/sqlite

server.go
  └── (仅标准库 net/http)

scheduler.go
  ├── robfig/cron/v3     (定时调度)
  └── models.go

config.go
  └── (仅标准库)
```

### 2.6 触发机制分类

系统中存在两种独立的触发机制，必须严格区分：

| 机制 | 触发方式 | 驱动位置 | 说明 |
|------|----------|----------|------|
| **定时调度** | 时间到达 | scheduler.go（cron 引擎） | 早间提醒、下班回顾、截止预警、自定义动作等 |
| **事件驱动** | 状态变更 | store 层（变更操作中直接调用） | 阶段懒生成、自动状态推进（pending→active、active→awaiting_completion） |

阶段懒生成**不由** cron 引擎触发，而是在 store 层的 `completeStage()` 和 `skipStage()` 方法中直接调用。cron 引擎仅负责定时任务。

---

## 三、核心业务模型

### 3.1 事件（Event）

| 属性 | 类型 | 必填 | 说明 |
|------|------|------|------|
| id | INTEGER PK | — | 自增整数 |
| name | TEXT | 是 | 事件标题 |
| description | TEXT | 否 | 事件的详细说明 |
| category | TEXT | 是 | `work` / `study` / `exercise` / `life`，可扩展 |
| type | TEXT | 是 | `once` / `recurring`，创建后不可变更 |
| plan_start_date | TEXT | 否 | 未设置时创建后直接进入 `active` |
| deadline | TEXT | 是 | 当前截止日期。可省略，服务端自动填充默认值（见 8.1 节） |
| original_deadline | TEXT | 否 | 首次延期时自动写入，此后不变 |
| delay_count | INTEGER | — | 默认 0，每次延期 +1 |
| delay_log | TEXT | 否 | 格式化追加文本（见 3.4） |
| calendar_rule | TEXT | 仅循环 | cron 表达式或预设枚举名（见 3.6） |
| status | TEXT | — | 见第四章 |
| conclusion_notes | TEXT | 终态必填 | 事件结局说明。`completed` → 完成总结，`abandoned` → 放弃原因，`jumped` → 转化说明 |
| jump_targets | TEXT | 否 | 跳转目标 ID（JSON 整数数组） |
| jump_reason | TEXT | 否 | 跳转时填写 |
| linked_paths | TEXT | 否 | 关联路径（JSON 字符串数组） |
| note | TEXT | 否 | 自由补充备注，任何时候可编辑 |
| important | INTEGER | 是 | 默认 0 |
| urgent | INTEGER | 是 | 默认 0 |
| default_reminder | TEXT | 否 | 默认提醒配置（JSON） |
| is_deleted | INTEGER | — | 软删除标记 |
| deleted_at | TEXT | — | 删除时间 |
| created_at | TEXT | — | 创建时间 |
| updated_at | TEXT | — | 更新时间 |

**三个文本字段的语义边界**：

| 字段 | 用途 | 何时填写 | 是否可修改 |
|------|------|----------|-----------|
| `description` | 事件的详细说明 | 创建时或编辑时 | 随时可修改 |
| `note` | 自由补充备注 | 任何时候 | 随时可修改 |
| `conclusion_notes` | 事件结局说明 | 进入终态时（必填） | 终态后不可修改 |

**不可通过 `event edit` 修改的字段**：`type`、`status`、`delay_count`、`delay_log`、`original_deadline`、`jump_targets`、`jump_reason`、`conclusion_notes`。请求中包含这些字段时返回 400 错误："字段 %s 不可直接修改，请使用专用命令"。`conclusion_notes` 通过 `event complete`、`event abandon`、`event jump` 命令设置。

**默认截止日期**：用户未显式提供时，服务端自动填充：

- 一次性事件：`plan_start_date + 30天`（无 plan_start_date 时基准为当天）
- 循环事件：`plan_start_date + 1年`

CLI 端在自动填充时会在终端提示使用的默认值。

**类型不可变更**：`once` 和 `recurring` 之间不允许切换。

**关键行为**：

- 若设了 plan_start_date 且已到达，系统自动从 `pending` 推进为 `active`（事件驱动，在 store 层创建事件时检查）。
- 所有非跳过阶段完成，或 deadline 到达且未延期 → 标记为 `awaiting_completion` + 站内信（事件驱动，在 store 层完成/跳过阶段时检查）。
- 事件软删除时，其下属所有阶段同步软删除。

### 3.2 阶段（Stage）

| 属性 | 类型 | 必填 | 说明 |
|------|------|------|------|
| id | INTEGER PK | — | 自增整数 |
| event_id | INTEGER FK | — | 所属事件 |
| name | TEXT | 否 | 未设置时自动生成序号名称 |
| description | TEXT | 否 | 阶段的详细说明 |
| plan_date | TEXT | 是 | 期望执行日期 |
| deadline | TEXT | 否 | 阶段截止日期；循环事件中由日历规则派生，不可延期 |
| status | TEXT | — | `pending` / `active` / `completed` / `skipped` |
| conclusion_notes | TEXT | 终态必填 | `completed` → 完成备注，`skipped` → 跳过原因 |
| progress_log | TEXT | 否 | 追加式格式化文本（见 3.3） |
| reminder | TEXT | 否 | 提醒配置（JSON），继承事件默认值，可覆盖 |
| important | INTEGER | 否 | NULL = 继承事件值，可覆盖 |
| urgent | INTEGER | 否 | NULL = 继承事件值，可覆盖 |
| is_deleted | INTEGER | — | 软删除标记 |
| deleted_at | TEXT | — | 删除时间 |
| created_at | TEXT | — | 创建时间 |
| updated_at | TEXT | — | 更新时间 |

**关键行为**：

- 阶段截止日期不可延期，需延长时间则新增阶段。
- `important` / `urgent` 为 NULL 时继承事件值，设置后不再跟随事件变更。
- 创建阶段时，若 plan_date 已过或为当日，自动将状态设为 `active`。
- 阶段完成或跳过时（事件驱动），store 层自动检查是否需要触发阶段懒生成或自动状态推进。

### 3.3 进展日志（Progress Log）

进展日志是阶段表中的一个文本字段，非独立数据表。

**存储格式**：每条一行，`【YYYY-MM-DD HH:MM】内容`，多条以 `\n` 分隔。

**展示格式**（输出时加行号）：

```
进展日志:
  1. 2025-03-10 09:00  完成了数据库表结构设计
  2. 2025-03-10 14:00  接口文档初稿完成，待评审
```

**规则**：每次追加到末尾，已有内容不可修改或删除；时间戳由系统自动填入；非必填。

### 3.4 延期机制

延期通过事件上的四个字段协同记录：

| 字段 | 说明 |
|------|------|
| deadline | 当前生效值，延期后更新 |
| original_deadline | 首次延期时写入初始值，此后不变 |
| delay_count | 默认 0，每次 +1 |
| delay_log | 格式化追加文本（同进展日志格式） |

**操作流程**：

```
输入：新截止日期（必须晚于当前 deadline）+ 延期说明（必填）
→ 系统自动：
  1. 校验新 deadline > 当前 deadline，否则拒绝
  2. 首次延期（count=0）时，将当前 deadline 写入 original_deadline
  3. 更新 deadline
  4. delay_count +1
  5. 追加一行到 delay_log：【当前日期时间】延期说明
  6. 记录活动日志
```

**规则**：延期仅适用于事件级截止日期；循环事件 deadline 延期后，阶段生成继续按日历规则进行，直到新 deadline 到达。

### 3.5 跳转关联

事件终态为 `jumped` 时，关联一个或多个新事件。

| 规则 | 说明 |
|------|------|
| 一对多 | 一个源事件可跳转至多个目标 |
| 多对一 | 多个源事件可跳转至同一目标 |
| 禁止成环 | 沿跳转链递归检查，深度上限 50 层。超过返回错误："跳转链过深（超过 50 层），请检查是否存在循环依赖" |
| 删除保护 | 被跳转指向的目标事件不允许删除，需先解除指向关系 |
| 必填项 | 跳转时须关联至少一个目标事件、填写转化原因（`jump_reason`）、填写结局说明（`conclusion_notes`） |

### 3.6 日历规则

循环事件的日历规则支持两种写法：预设枚举名或标准 5 字段 cron 表达式。底层统一由 `robfig/cron/v3` 引擎解析和调度。

**预设枚举**（存储时保留枚举名，调度时转换为 cron 表达式）：

| 预设名 | 含义 | 对应 cron |
|--------|------|-----------|
| `daily` | 每天 | `0 0 * * *` |
| `weekdays` | 周一至周五 | `0 0 * * 1-5` |
| `weekends` | 周六日 | `0 0 * * 0,6` |
| `mon` ~ `sun` | 指定星期（逗号可组合） | `0 0 * * <day>` |
| `biweekly` | 每两周 | 以创建日为基准偏移 |
| `monthly:first` | 每月1日 | `0 0 1 * *` |
| `monthly:15` | 每月15日 | `0 0 15 * *` |
| `monthly:last` | 每月最后一天 | 特殊处理（见下方） |
| `quarterly` | 季度首日 | `0 0 1 1,4,7,10 *` |
| `yearly` | 每年1月1日 | `0 0 1 1 *` |

用户也可直接书写标准 5 字段 cron 表达式（由 robfig/cron 解析）。配置错误时报错并给出合法值提示。

**`monthly:last` 特殊处理**：robfig/cron 不原生支持 `L` 语法。当 calendar_rule 为 `monthly:last` 时，调度引擎在每月 1 日计算当月最后一天，动态生成对应的匹配逻辑。

### 3.7 标签（Tag）

| 属性 | 类型 | 必填 | 说明 |
|------|------|------|------|
| id | INTEGER PK | — | 自增整数，用户可见（可通过 `tag show <id>` 查看） |
| name | TEXT | 是 | 不区分大小写，最大 50 字符，不允许逗号。唯一性由应用层校验（仅校验未删除记录） |
| description | TEXT | 否 | 标签含义和适用范围 |
| color | TEXT | 否 | 如 `#FF5733`；未设置时使用默认色 |
| is_deleted | INTEGER | — | 软删除标记 |
| deleted_at | TEXT | — | 删除时间 |
| created_at | TEXT | — | 创建时间 |

**管理操作**：创建、编辑（name/description/color）、删除（软删除）、列表（含关联事件数量）、详情（含关联事件列表）。

**删除语义**：标签软删除后不出现在任何列表、过滤条件、事件详情的标签展示中。`event_tags` 中的关联记录保留，JOIN 查询时过滤。标签名可被新标签复用。

### 3.8 活动日志（Activity Log）

| 属性 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK | 自增整数 |
| timestamp | TEXT | 精确时间，自动记录 |
| operation | TEXT | `create` / `update` / `delete` / `status_change` / `deadline_extend` / `reminder_trigger` / `export` / `stage_generate` / `schedule_execute` |
| object_type | TEXT | `event` / `stage` / `tag` / `config` / `action` |
| object_id | TEXT | 涉及对象标识 |
| change_summary | TEXT | 人类可读描述，含变更前后关键值 |
| operator | TEXT | 来自配置文件，未配置时使用 `default_user` |

**规则**：创建后不可修改、不可删除；支持按时间范围、操作类型、对象类型/ID 组合查询；支持导出为 JSON、Markdown、CSV；V1 不设保留上限。

**启动补偿追踪**：每次调度动作执行时记录 `schedule_execute` 类型的活动日志。守护进程启动补偿时通过查询该日志判断当天哪些动作已执行，仅补发未执行的。

---

## 四、状态流转规则

### 4.1 事件状态

| 状态 | 说明 |
|------|------|
| `pending` | 已创建但 plan_start_date 未到 |
| `active` | 正在推进 |
| `paused` | 主动暂停，可恢复 |
| `awaiting_completion` | 所有阶段已完成，或 deadline 已到且未延期。由系统自动触发，不可手动设置 |
| `completed` | 终态，通过 `event complete` 确认，须填写 `conclusion_notes` |
| `jumped` | 终态，通过 `event jump` 操作，须填写 `conclusion_notes` + `jump_reason` + 目标事件 |
| `abandoned` | 终态，通过 `event abandon` 操作，须填写 `conclusion_notes` |

### 4.2 一次性事件状态流转

```
  create ──► pending ──► active ◄── reopen
               │          │  ▲
               ▼          │  │
           abandoned       │  │
                           ▼  │
                        paused ──► abandoned

                  active
                    │ all stages done / deadline reached
                    ▼
            awaiting_completion
              ├──► completed  (event complete --conclusion)
              ├──► jumped     (event jump --to --reason --conclusion)
              ├──► abandoned  (event abandon --conclusion)
              └──► active     (event reopen)

  非终态之间（active ↔ paused）通过 event status <id> active/paused 切换。
  终态（completed / jumped / abandoned）只能通过专用命令到达。
  awaiting_completion 由系统自动触发，不可手动设置。
```

### 4.3 循环事件差异

| 维度 | 一次性事件 | 循环事件 |
|------|-----------|---------|
| `awaiting_completion` 触发 | 所有非跳过阶段完成，或 deadline 到 | 仅系列 deadline 到达时 |
| 进入 `awaiting_completion` 后 | — | 停止生成新阶段 |
| deadline 延期后 | — | 阶段生成继续，直到新 deadline 到 |
| `reopen` | 直接恢复为 `active` | **必须提供新 deadline**（`--to` 必填），校验 > 当前 deadline → 更新 → 恢复 `active` → 恢复阶段生成 |
| 进入终态效果 | 事件结束 | 终止整个循环 |
| 暂停效果 | 暂停执行 | 暂停期间不生成新阶段 |
| 恢复后 | 恢复执行 | 取日历规则下一个未到达的匹配日期 |

### 4.4 阶段状态流转

```
  generate ──► pending ──► active ──► completed (conclusion_notes 必填)
                  │          │
                  │          └──► skipped (conclusion_notes 必填，记录跳过原因)
                  └──► skipped (conclusion_notes 必填)
```

| 转换 | 触发 |
|------|------|
| pending → active | plan_date 到达时自动推进（事件驱动） |
| pending → completed | 手动（conclusion_notes 必填） |
| pending → skipped | 手动（conclusion_notes 必填） |
| active → completed | 手动（conclusion_notes 必填） |
| active → skipped | 手动（conclusion_notes 必填） |

阶段无暂停状态。`completed` 和 `skipped` 为终态，不可恢复。

### 4.5 自动状态推进汇总

| 条件 | 操作 | 目标 | 触发位置 |
|------|------|------|----------|
| 事件 plan_start_date 到达 | 推进 | pending → active | store 层（创建/编辑事件时检查） |
| 阶段 plan_date 到达 | 推进 | pending → active | store 层（创建阶段时检查） |
| 一次性事件所有非跳过阶段完成 | 标记+通知 | active → awaiting_completion | store 层（完成/跳过阶段时检查） |
| 事件 deadline 到达且未延期 | 标记+通知 | active → awaiting_completion | scheduler.go（定时扫描） |
| 循环事件系列 deadline 到且未延期 | 标记+通知 | active → awaiting_completion，停止生成新阶段 | scheduler.go（定时扫描） |
| 循环事件上一阶段 completed/skipped | 生成下一阶段 | 按日历规则创建新 pending 阶段 | store 层（完成/跳过阶段时直接调用） |

所有自动操作均记录活动日志。

### 4.6 恢复规则

| 源状态 | 目标 | 命令 | 说明 |
|--------|------|------|------|
| paused | active | `event status <id> active` | 恢复执行 |
| awaiting_completion | active | `event reopen <id>` | 一次性事件直接恢复；循环事件须提供 `--to` 新 deadline |

---

## 五、提醒与调度体系

### 5.1 时间别名

在配置文件中定义别名到时间的映射，可在提醒、计划日期、调度绑定中引用。

```json
{ "time_aliases": { "work_start": "09:00", "work_end": "16:30", "lunch": "12:00" } }
```

引用不存在的别名时，系统通过站内信提醒配置错误，该绑定动作静默跳过。内置默认：`work_start` = `"09:00"`，`work_end` = `"16:30"`。

### 5.2 调度动作

以下调度动作均由 scheduler.go 中的 cron 引擎**定时触发**，与 store 层的事件驱动机制独立。

#### 预定义动作

| 标识 | 说明 |
|------|------|
| `morning_reminder` | 今日待办清单，高亮紧急重要和超期项 |
| `evening_review` | 当日工作回顾报告 |
| `deadline_warning` | 未来 24 小时内到期的阶段/事件 |
| `weekly_review` | 本周完成情况汇总 |
| `inbox_digest` | 未读站内信数量和摘要 |
| `overdue_check` | 所有超期未完成的阶段/事件 |

每个动作绑定时间别名或 cron 表达式：

```json
{
  "scheduled_actions": [
    { "action": "morning_reminder", "time_alias": "work_start" },
    { "action": "evening_review", "time_alias": "work_end" },
    { "action": "weekly_review", "cron": "0 9 * * 1" }
  ]
}
```

#### 自定义动作

```json
{
  "custom_actions": [
    {
      "name": "daily_backup",
      "description": "每日备份数据库",
      "command": "cp ~/.astraxis/taskflow/data/data.db ~/.astraxis/taskflow/data/data.db.bak",
      "time_alias": "work_end",
      "timeout": 30
    }
  ]
}
```

| 字段 | 说明 |
|------|------|
| name | 动作名称（必填） |
| description | 描述（可选） |
| command | shell 命令（必填） |
| time_alias | 绑定时间别名（与 cron 二选一） |
| cron | cron 表达式（与 time_alias 二选一） |
| timeout | 执行超时秒数（默认 30） |

**执行规则**：超时后强制终止 + 站内信通知；执行失败同理；工作目录默认为数据目录；每次执行记录 `schedule_execute` 活动日志。

### 5.3 提醒配置层级

```
stage.reminder > event.default_reminder > global reminder_defaults
```

| 类型 | 说明 |
|------|------|
| `silent` | 不提醒 |
| `on_plan_date` | plan_date 当天由早间提醒一并展示 |
| `deadline` | 截止前提醒（提前量可配置） |
| `daily` | 每日早间提醒中始终展示 |

全局默认：`type` = `on_plan_date`，`deadline_advance` = `1d`。任何层级可显式设为 `silent` 关闭。

### 5.4 早间提醒

绑定 `morning_reminder` 触发。展示：今日计划执行、今日截止、已超期、今日截止事件。

| 标记 | 含义 |
|------|------|
| `[!!]` | 重要且紧急 |
| `[!-]` | 重要不紧急 |
| `[-!]` | 紧急不重要 |
| `[*]` | 已超期 |
| `[-]` | 普通 |

### 5.5 下班前回顾

绑定 `evening_review` 触发（默认 16:30）。展示今日新增、今日推进、今日完成、今日未推进。未配置 `work_end` 且无绑定动作时，该功能不生效。

### 5.6 站内信系统

| 类型 | 说明 |
|------|------|
| `reminder` | 截止前提醒、每日提醒等 |
| `suggestion` | 待确认完成建议、新阶段生成通知 |
| `overdue` | 超期未完成的阶段/事件 |
| `error` | 配置错误（时间别名未定义等） |

规则：可关联到具体事件/阶段；支持查看、标记已读、清除单条或全部；已清除的消息软删除。

---

## 六、守护进程

### 6.1 职责

HTTP 服务（UDS + TCP）、数据库管理（唯一连接持有者）、定时调度引擎（robfig/cron 驱动）、提醒系统、启动补偿（通过 `schedule_execute` 活动日志追踪）、健康检查（`/health`）、PID 管理。

注意：阶段懒生成和自动状态推进由 store 层在状态变更时直接触发，不经过守护进程的调度引擎。

### 6.2 生命周期

| 操作 | 命令 | 行为 |
|------|------|------|
| 前台运行 | `taskflow daemon run` | 前台阻塞运行，开启 UDS + TCP 监听。可用于调试、systemd 集成、直接查看日志输出 |
| 后台启动 | `taskflow daemon start` | 后台启动守护进程（内部调用 `taskflow daemon run`，父进程退出） |
| 停止 | `taskflow daemon stop` | 优雅停止（见 6.2.1） |
| 状态 | `taskflow daemon status` | 展示运行状态、监听地址、调度动作列表 |

#### 6.2.1 优雅停止流程

```
1. 停止接受新请求
2. 等待当前请求完成（超时 10 秒）
3. 若有正在执行的自定义动作，发送取消信号并等待完成（最长 min(action.timeout, 30) 秒）
4. 关闭数据库
5. 清理 socket / PID 文件
6. 退出
```

总超时上限 45 秒。CLI `taskflow daemon stop` 显示进度提示。

### 6.3 自动拉起

CLI 执行任何命令时，若守护进程未运行：

```
$ taskflow event list
守护进程未运行，正在启动...
守护进程已启动 ✓

═══ Event List ═══
...
```

流程：连接 UDS 失败 → 后台 `taskflow daemon start` → 轮询 `/health` 直到 200（超时 5 秒）→ 重试原始命令。

### 6.4 UDS 文件生命周期

| 场景 | 处理 |
|------|------|
| 正常退出 | 自动清理 socket 文件 |
| 异常退出 | 启动时检测残留 socket → 尝试连接 → 连接失败则删除残留 |
| 已有活跃进程 | 连接成功，提示"已在运行"，不重复启动 |
| 权限 | 创建后设置仅文件属主可连接 |

守护进程定期（每 5 分钟）检查 socket 和 PID 文件一致性，发现异常时记录日志并尝试恢复。

### 6.5 调度引擎

基于 `robfig/cron/v3` 实现。每分钟检查一次当前时间是否匹配任何调度动作。所有定时调度动作（预定义 + 自定义）由同一引擎驱动。触发执行记录 `schedule_execute` 活动日志。

### 6.6 启动补偿

启动时查询 activity_logs 中当天的 `schedule_execute` 记录，找出已触发时间但未执行的动作，立即补发（站内信标注"（补发）"）。跨天的不补发。

---

## 七、CLI 命令体系

### 7.1 运行模式

**单命令模式**（有参数时）：

```bash
$ taskflow event list
$ taskflow today
$ taskflow stage complete 1 --conclusion "done"
```

**交互式 Shell**（无参数时）：

```bash
$ taskflow
taskflow> event list
═══ Event List ═══
...
taskflow> exit
$
```

基于 `urfave/cli/v2` 定义命令树，参数解析和帮助文本自动生成。基于 `golang.org/x/term` 实现终端原始模式，支持上下箭头切换历史命令。

#### 交互式 Shell 行为规范

| 场景 | 行为 |
|------|------|
| 空行 | 忽略，重新显示提示符 |
| Ctrl+C | 中断当前行输入，显示新提示符（不退出） |
| Ctrl+D | 等同于 `exit` |
| 命令出错 | 显示错误，继续等待输入 |
| 连续 3 次连接失败 | 提示"守护进程连接异常，请检查 daemon 状态"，继续等待 |
| EOF（管道输入结束） | 自动退出 |

**提示符**：`taskflow> `（无颜色、无动态信息）。

**命令历史**：

- 上下箭头切换历史命令（通过 `golang.org/x/term` 终端原始模式实现）
- 存储路径：`~/.astraxis/taskflow/history`
- 最大 1000 条，FIFO 淘汰
- 退出时写入文件，启动时加载
- 格式：纯文本，每行一条命令

**退出命令**：`exit` / `quit` / `Ctrl+D`，退出码 0。

**与单命令模式的区别**：参数省略 `taskflow` 前缀；错误不退出 shell；执行完等待下一条命令。

**终端宽度检测**：通过 `golang.org/x/term` 获取终端宽度，用于自适应列宽对齐。检测失败时回退到默认 80 列。

### 7.2 命令树

基于 `urfave/cli/v2` 声明式定义。以下为用户视角的完整命令树：

```
taskflow
│
├── event
│   ├── list [<keyword>] [filters]                  # 列出/搜索事件（含 FTS5 关键词搜索）
│   ├── show <id>                                   # 事件详情
│   ├── create [params]                             # 创建事件
│   ├── edit <id> [params]                          # 编辑事件
│   ├── delete <id>                                 # 软删除
│   ├── status <id> <active|paused>                 # 非终态切换
│   ├── reopen <id> [--to <date>]                   # awaiting → active（循环事件 --to 必填）
│   ├── complete <id> --conclusion <text>           # → completed（终态）
│   ├── abandon <id> --conclusion <text>            # → abandoned（终态）
│   ├── extend <id> --to <date> --reason <text>     # 延期
│   ├── jump <id> --to <ids> --reason <text> --conclusion <text>  # → jumped（终态）
│   └── link <id> <path> [--remove]                 # 关联/移除路径
│
├── stage
│   ├── list <event_id> [filters]                   # 阶段列表
│   ├── show <id>                                   # 阶段详情
│   ├── create <event_id> [params]                  # 创建阶段
│   ├── edit <id> [params]                          # 编辑阶段
│   ├── delete <id>                                 # 软删除
│   ├── activate <id>                               # pending → active
│   ├── complete <id> --conclusion <text>           # → completed（终态）
│   ├── skip <id> --conclusion <text>               # → skipped（终态，记录跳过原因）
│   └── log <id> <text>                             # 追加进展日志
│
├── today                                           # 今日待办
│
├── inbox
│   ├── list [--type <type>] [--unread]             # 站内信列表
│   ├── show <id>                                   # 单条详情
│   ├── read <id>                                   # 标记已读
│   ├── read-all                                    # 全部标记已读
│   ├── clear <id>                                  # 清除单条
│   └── clear-all                                   # 清除全部
│
├── tag
│   ├── list                                        # 标签列表
│   ├── show <id>                                   # 标签详情 + 关联事件
│   ├── create <name> [--desc text] [--color color]
│   ├── edit <id> [--name name] [--desc text] [--color color]
│   └── delete <id>
│
├── log                                             # 活动日志
│   ├── list [--operation <op>] [--object-type <type>]
│       [--object-id <id>] [--from <date>] [--to <date>]
│   └── show <id>
│
├── export
│   ├── event <id> [--format md|json|csv]
│   ├── events [filters] [--format md|json|csv]
│   ├── stages <event_id> [--format md|json|csv]
│   ├── report [--from <date>] [--to <date>] [filters] [--format md|json]
│   ├── log [filters] [--format md|json|csv]
│   └── tags [--format md|json|csv]
│
├── config
│   ├── show                                        # 查看合并后的完整配置
│   ├── set <key> <value>                           # 修改单个配置项
│   └── reset --confirm                             # 重置整个配置文件为默认值
│
├── daemon
│   ├── run                                         # 前台运行（调试、systemd）
│   ├── start                                       # 后台启动
│   ├── stop
│   └── status
│
└── help [command]                                  # 自动生成
```

**关于 `event list` 的关键词搜索**：当提供 `<keyword>` 位置参数时，使用 SQLite FTS5 进行全文搜索（匹配事件的 name 和 description）。关键词搜索可与所有过滤器组合使用。

```bash
taskflow event list                          # 全部事件
taskflow event list --status active          # 按状态过滤
taskflow event list 产品需求                 # 关键词搜索
taskflow event list 产品需求 --status active # 搜索 + 过滤
taskflow event list --overdue 7d             # 超期 7 天以上的事件
```

### 7.3 通用参数

**过滤器**：

| 参数 | 过滤字段 | 说明 |
|------|----------|------|
| `--status <status>` | status | 按状态 |
| `--category <category>` | category | 按分类 |
| `--tag <tagname>` | tag 关联 | 按标签名过滤（不区分大小写，可多次） |
| `--important` | important | 仅重要 |
| `--urgent` | urgent | 仅紧急 |
| `--from <date>` / `--to <date>` | created_at | 创建时间范围 |
| `--deadline-from <date>` / `--deadline-to <date>` | deadline | 截止日期范围 |
| `--plan-from <date>` / `--plan-to <date>` | plan_start_date | 计划开始日期范围 |
| `--overdue <duration>` | 计算字段 | 超期时长（如 `1d`、`7d`） |

阶段列表的 `--from`/`--to` 默认过滤 `plan_date`，`--deadline-from`/`--deadline-to` 过滤阶段 deadline。

**输出控制**：

| 参数 | 说明 |
|------|------|
| `--no-color` | 禁用 ANSI 颜色 |
| `--format md` | Markdown |
| `--format json` | API 原始 JSON |
| `--format csv` | CSV（UTF-8 with BOM） |

### 7.4 默认排序规则

事件列表（`event list` 和 `today`）默认采用多级排序：

```
1. 已超期的排最前（按超期天数降序）
2. 今日截止的排第二
3. 其余按重要紧急四象限排序：[!!] > [!-] > [-!] > [-]
4. 同象限内按 deadline 升序
```

用户可通过 `--sort` 参数覆盖默认排序。

### 7.5 输出示例

#### `taskflow today`

```
═══ Today · 2025-01-15 Wed ═══

[!!] 产品需求评审
  阶段: 评审材料准备
  截止: 今日 17:30
  分类: work  标签: #product #Q1

[*] 学习 Rust 所有权机制
  阶段: 第3章练习
  截止: 昨日（超期1天）
  分类: study  标签: #rust

[!-] 周报
  阶段: 数据汇总
  截止: 明日
  分类: work

─────────────────────────────
共 3 项待办  |  1 项超期  |  2 项今日截止
```

#### `taskflow event show <id>`

```
═══ Event Detail ═══

名称:       产品需求评审
分类:       work
类型:       once
状态:       active
重要:       是    紧急: 是
标签:       #product #Q1
关联路径:   /home/user/projects/product/

描述:       完成产品V2版本的需求评审工作
备注:       需邀请前端和后端负责人参加

截止日期:   2025-01-20
原始截止:   2025-01-15
延期次数:   2 次
延期日志:
  1. 2025-01-12 15:00  等待客户反馈，延期3天
  2. 2025-01-14 10:30  评审人员时间冲突，延期2天

阶段进度:   [████████████████░░░░░░░░] 60% (3/5)

阶段列表:
  1. [✓] 需求收集          完成于 01-05
  2. [✓] 方案设计          完成于 01-08
  3. [✓] 材料准备          完成于 01-12
  4. [→] 评审会议          计划 01-16  截止 01-18
  5. [ ] 评审结论整理      计划 01-19  截止 01-20
```

#### `taskflow stage show <id>`

```
═══ Stage Detail ═══

名称:       材料准备
所属事件:   产品需求评审
状态:       completed
重要:       是    紧急: 是
计划日期:   2025-01-10
截止日期:   2025-01-12

描述:       准备评审会议所需的全部材料
结局说明:   评审材料已提交至共享文档

进展日志:
  1. 2025-01-10 09:30  开始整理需求文档
  2. 2025-01-11 14:00  需求文档初稿完成
  3. 2025-01-12 10:15  补充了竞品分析章节
  4. 2025-01-12 16:00  全部材料已上传共享文档
```

#### `taskflow daemon status`

```
═══ Daemon Status ═══

状态:       running
启动时间:   2025-01-15 08:55:00
下次检查:   2025-01-15 09:31:00

监听地址:
  · UDS:  ~/.astraxis/taskflow/taskflow.sock
  · TCP:  127.0.0.1:19527

已注册调度动作:
  · morning_reminder    →  work_start (09:00)
  · evening_review      →  work_end (16:30)
  · deadline_warning    →  work_start (09:00)
  · weekly_review       →  cron: 0 9 * * 1
  · inbox_digest        →  work_end (16:30)
  · overdue_check       →  work_start (09:00)
```

#### `taskflow inbox list`

```
═══ Inbox ═══

[unread] [reminder]     2025-01-15 09:00  周报所有阶段已完成，建议确认完成
[unread] [overdue]      2025-01-15 09:00  阶段"第3章练习"已超期1天
[read]   [suggestion]   2025-01-14 18:00  新阶段"评审会议"已自动生成

─────────────────────────────
共 3 条  |  2 条未读
```

#### `taskflow log list`

```
═══ Activity Log ═══

2025-01-15 09:00:12  [stage_generate]   stage   12  自动生成阶段"评审会议"
2025-01-14 18:30:45  [status_change]    event    3  active → awaiting_completion
2025-01-14 16:00:00  [update]           stage   11  结局说明: 全部材料已上传共享文档
2025-01-14 15:30:00  [deadline_extend]  event    1  deadline: 01-18 → 01-20, +2天
```

---

## 八、REST API

### 8.1 通用规范

**请求格式**：JSON（`Content-Type: application/json`）。

**响应格式**：

```json
// 成功
{ "code": 0, "message": "操作成功", "data": { ... } }

// 错误
{ "code": 400, "message": "事件名称不能为空", "data": null }
```

**错误码**：`code` 复用 HTTP 状态码语义（400 参数错误、404 不存在、409 状态冲突、500 内部错误、503 服务不可用）。`message` 为中文。

**PATCH 语义**：JSON Merge Patch（RFC 7396），仅传递需修改的字段。请求中包含不可修改的字段时返回 400 错误："字段 %s 不可直接修改，请使用专用命令"。

**deadline 缺省处理**：`events.deadline` 在请求中可省略，服务端自动填充默认值（一次性事件：plan_start_date + 30天；循环事件：plan_start_date + 1年；无 plan_start_date 时基准为当天）。

**参数命名**：API 查询参数统一使用 snake_case（`deadline_from`、`deadline_to`、`plan_from`、`plan_to`、`object_type`、`object_id` 等）。

### 8.2 端点清单

#### 事件

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/events?q=&status=&category=&tag=&important=&urgent=&from=&to=&deadline_from=&deadline_to=&plan_from=&plan_to=&overdue=` | 事件列表/搜索 |
| POST | `/api/events` | 创建事件 |
| GET | `/api/events/:id` | 事件详情 |
| PATCH | `/api/events/:id` | 编辑事件 |
| DELETE | `/api/events/:id` | 软删除 |
| POST | `/api/events/:id/status` | 非终态切换（active ↔ paused） |
| POST | `/api/events/:id/reopen` | reopen（循环事件需 new_deadline） |
| POST | `/api/events/:id/complete` | complete（终态） |
| POST | `/api/events/:id/abandon` | abandon（终态） |
| POST | `/api/events/:id/extend` | 延期 |
| POST | `/api/events/:id/jump` | jumped（终态） |
| POST | `/api/events/:id/links` | 关联/移除路径 |

#### 阶段

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/events/:id/stages` | 阶段列表 |
| POST | `/api/events/:id/stages` | 创建阶段 |
| GET | `/api/stages/:id` | 阶段详情 |
| PATCH | `/api/stages/:id` | 编辑阶段 |
| DELETE | `/api/stages/:id` | 软删除 |
| POST | `/api/stages/:id/activate` | 手动激活 |
| POST | `/api/stages/:id/complete` | 完成（conclusion_notes 必填） |
| POST | `/api/stages/:id/skip` | 跳过（conclusion_notes 必填） |
| POST | `/api/stages/:id/log` | 追加进展日志 |

#### 标签

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/tags` | 列表 |
| POST | `/api/tags` | 创建 |
| GET | `/api/tags/:id` | 详情（含关联事件） |
| PATCH | `/api/tags/:id` | 编辑 |
| DELETE | `/api/tags/:id` | 删除 |

#### 站内信

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/inbox?type=&unread=` | 列表 |
| GET | `/api/inbox/:id` | 单条详情 |
| PATCH | `/api/inbox/:id/read` | 标记已读 |
| POST | `/api/inbox/read-all` | 全部标记已读 |
| DELETE | `/api/inbox/:id` | 清除单条 |
| POST | `/api/inbox/clear-all` | 清除全部 |

#### 活动日志

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/logs?operation=&object_type=&object_id=&from=&to=` | 日志列表 |
| GET | `/api/logs/:id` | 单条详情 |

#### 配置

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/config` | 查看（合并默认值后） |
| PATCH | `/api/config` | 部分修改 |

#### 导出

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/export/events/:id?format=md\|json\|csv` | 单事件 |
| GET | `/api/export/events?format=md\|json\|csv&[filters]` | 多事件 |
| GET | `/api/export/stages/:event_id?format=md\|json\|csv` | 阶段 |
| GET | `/api/export/report?format=md\|json&from=&to=&[filters]` | 聚合报告 |
| GET | `/api/export/log?format=md\|json\|csv&[filters]` | 活动日志 |
| GET | `/api/export/tags?format=md\|json\|csv` | 标签 |

#### 仪表盘（供 Web UI）

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/dashboard/today` | 今日待办 |
| GET | `/api/dashboard/quadrant` | 四象限统计 |
| GET | `/api/dashboard/progress` | 事件进度 |

#### 系统

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/health` | 健康检查（200 = 存活） |
| GET | `/api/daemon/status` | 守护进程状态 |
| POST | `/api/daemon/stop` | 停止守护进程 |

### 8.3 核心端点请求格式

**POST /api/events**：

```json
{
  "name": "产品需求评审",
  "description": "完成产品V2版本的需求评审工作",
  "category": "work",
  "type": "once",
  "plan_start_date": "2025-01-10",
  "deadline": "2025-01-20",
  "important": true,
  "urgent": true,
  "tags": [1, 2],
  "default_reminder": { "type": "on_plan_date" },
  "note": "需邀请前端和后端负责人参加"
}
```

**POST /api/events/:id/complete**：

```json
{ "conclusion_notes": "评审通过，已归档" }
```

**POST /api/events/:id/abandon**：

```json
{ "conclusion_notes": "需求变更，不再推进" }
```

**POST /api/events/:id/extend**：

```json
{ "new_deadline": "2025-01-25", "reason": "等待客户反馈" }
```

**POST /api/events/:id/jump**：

```json
{ "target_ids": [2, 3], "reason": "需求拆分为两个独立模块", "conclusion_notes": "原需求拆分为两个独立模块分别推进" }
```

**POST /api/events/:id/status**：

```json
{ "status": "active" }
```

仅允许 `active` 和 `paused` 两个值。

**POST /api/events/:id/reopen**：

```json
{ "new_deadline": "2025-12-31" }
```

循环事件必填 `new_deadline`；一次性事件可不传。

**POST /api/stages/:id/complete**：

```json
{ "conclusion_notes": "评审材料已提交至共享文档" }
```

**POST /api/stages/:id/skip**：

```json
{ "conclusion_notes": "客户取消需求，此阶段不再需要" }
```

**POST /api/stages/:id/log**：

```json
{ "content": "完成了数据库表结构设计" }
```

**POST /api/events/:id/links**：

```json
{ "paths": ["/home/user/docs"], "action": "add" }
```

`action`：`add`（追加，默认）/ `remove`（移除指定路径）。

### 8.4 仪表盘数据格式

**GET /api/dashboard/today**：

```json
{
  "date": "2025-01-15",
  "weekday": "Wed",
  "stages": [
    {
      "stage_id": 12,
      "event_id": 1,
      "event_name": "产品需求评审",
      "stage_name": "评审材料准备",
      "category": "work",
      "tags": ["product", "Q1"],
      "important": true,
      "urgent": true,
      "deadline": "2025-01-15T17:30:00",
      "priority_marker": "!!",
      "overdue_days": 0
    }
  ],
  "summary": { "total": 3, "overdue": 1, "today_deadline": 2 }
}
```

**GET /api/dashboard/quadrant**：

```json
{
  "quadrants": {
    "important_urgent": { "count": 2, "preview": ["产品需求评审", "紧急修复"] },
    "important_not_urgent": { "count": 1, "preview": ["学习Rust"] },
    "not_important_urgent": { "count": 0, "preview": [] },
    "not_important_not_urgent": { "count": 0, "preview": [] }
  }
}
```

**GET /api/dashboard/progress**：

```json
{
  "events": [
    {
      "event_id": 1,
      "name": "产品需求评审",
      "status": "active",
      "deadline": "2025-01-20",
      "total_stages": 5,
      "completed_stages": 3,
      "skipped_stages": 0,
      "progress_percent": 60
    }
  ]
}
```

---

## 九、配置管理

### 9.1 配置文件

- **格式**：JSON
- **路径**：`~/.astraxis/taskflow/taskflow_config.json`
- 唯一配置文件，全局使用。

### 9.2 完整结构

```json
{
  "user": {
    "name": "张三"
  },
  "time_aliases": {
    "work_start": "09:00",
    "work_end": "16:30"
  },
  "reminder_defaults": {
    "type": "on_plan_date",
    "deadline_advance": "1d"
  },
  "scheduled_actions": [
    { "action": "morning_reminder", "time_alias": "work_start" },
    { "action": "evening_review", "time_alias": "work_end" },
    { "action": "deadline_warning", "time_alias": "work_start" },
    { "action": "overdue_check", "time_alias": "work_start" },
    { "action": "inbox_digest", "time_alias": "work_end" }
  ],
  "custom_actions": [],
  "daemon": {
    "socket_path": "~/.astraxis/taskflow/taskflow.sock",
    "http_enabled": true,
    "http_host": "127.0.0.1",
    "http_port": 19527,
    "log_level": "info"
  },
  "display": {
    "no_color": false,
    "date_format": "YYYY-MM-DD"
  }
}
```

### 9.3 配置项说明

| 路径 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `user.name` | string | `default_user` | 操作者标识 |
| `time_aliases.*` | object | `work_start:09:00, work_end:16:30` | 时间别名映射 |
| `reminder_defaults.type` | string | `on_plan_date` | 默认提醒类型 |
| `reminder_defaults.deadline_advance` | string | `1d` | 截止前提醒提前量 |
| `scheduled_actions` | array | 见上方 | 调度动作绑定 |
| `custom_actions` | array | `[]` | 自定义动作 |
| `daemon.socket_path` | string | `~/.astraxis/taskflow/taskflow.sock` | UDS 路径 |
| `daemon.http_enabled` | bool | `true` | 启用 HTTP 监听 |
| `daemon.http_host` | string | `127.0.0.1` | HTTP 绑定地址 |
| `daemon.http_port` | int | `19527` | HTTP 端口 |
| `daemon.log_level` | string | `info` | `debug` / `info` / `warn` / `error` |
| `display.no_color` | bool | `false` | 禁用颜色 |
| `display.date_format` | string | `YYYY-MM-DD` | 日期格式 |

### 9.4 首次运行

配置文件不存在时：终端输出提示（含文件路径、所有默认配置项的含义和用途、修改方式）→ 自动生成默认配置文件 → 继续执行用户命令。

```
═══ 首次运行 ═══

未检测到配置文件，已使用内置默认值生成配置文件。

配置文件位置: ~/.astraxis/taskflow/taskflow_config.json

当前默认配置:
  · 用户名: default_user（记录在操作日志中的标识）
  · 上班时间: 09:00（绑定早间提醒、截止预警等动作）
  · 下班时间: 16:30（绑定下班前回顾等动作）
  · 默认提醒: 计划日提醒（阶段计划日期当天提醒）
  · 截止提前量: 1天（截止前提醒的默认提前时间）
  · 调度动作: 早间提醒、下班前回顾、截止预警、超期检查、站内信汇总
  · 守护进程: UDS 通信，HTTP 监听 127.0.0.1:19527
  · 日志级别: info
  · 颜色输出: 开启
  · 日期格式: YYYY-MM-DD

修改配置:
  · 直接编辑配置文件
  · 或使用命令: taskflow config set <配置项> <值>

═══════════════
```

### 9.5 优先级

```
命令行参数 > 配置文件 > 内置默认值
```

命令行参数仅当次生效。配置文件修改后，下次命令执行或守护进程下次检查时生效。

### 9.6 配置重置

`taskflow config reset --confirm` 将整个配置文件重置为内置默认值，需显式确认。不支持单个配置项的重置——需要修改单个值使用 `taskflow config set <key> <value>`。

---

## 十、数据存储

### 10.1 存储位置

```
~/.astraxis/taskflow/
├── taskflow_config.json        # 配置文件
├── taskflow.sock               # UDS socket（运行时）
├── taskflow.pid                # PID 文件（运行时）
├── history                     # 交互式 shell 命令历史
└── data/
    ├── data.db                 # SQLite 主数据库
    ├── data.db-wal             # WAL 日志（SQLite 自动生成）
    └── data.db-shm             # 共享内存索引（SQLite 自动生成）
```

`data.db-wal` 和 `data.db-shm` 由 SQLite 自动管理，用户无需干预。

### 10.2 数据库表结构

**events**：

| 字段 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK AUTOINCREMENT | |
| name | TEXT NOT NULL | |
| description | TEXT | 事件详细说明 |
| category | TEXT NOT NULL | |
| type | TEXT NOT NULL | 创建后不可变更 |
| plan_start_date | TEXT | |
| deadline | TEXT NOT NULL | 可省略，服务端自动填充 |
| original_deadline | TEXT | |
| delay_count | INTEGER DEFAULT 0 | |
| delay_log | TEXT | |
| calendar_rule | TEXT | |
| status | TEXT NOT NULL | |
| conclusion_notes | TEXT | 终态必填：completed/abandoned/jumped 时 |
| jump_targets | TEXT | JSON 整数数组 |
| jump_reason | TEXT | |
| linked_paths | TEXT | JSON 字符串数组 |
| note | TEXT | 自由备注 |
| important | INTEGER DEFAULT 0 | |
| urgent | INTEGER DEFAULT 0 | |
| default_reminder | TEXT | JSON |
| is_deleted | INTEGER DEFAULT 0 | |
| deleted_at | TEXT | |
| created_at | TEXT NOT NULL | |
| updated_at | TEXT NOT NULL | |

**stages**：

| 字段 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK AUTOINCREMENT | |
| event_id | INTEGER NOT NULL FK | |
| name | TEXT | |
| description | TEXT | 阶段详细说明 |
| plan_date | TEXT NOT NULL | |
| deadline | TEXT | |
| status | TEXT NOT NULL | |
| conclusion_notes | TEXT | 终态必填：completed → 完成备注，skipped → 跳过原因 |
| progress_log | TEXT | |
| reminder | TEXT | JSON |
| important | INTEGER | NULL = 继承事件 |
| urgent | INTEGER | NULL = 继承事件 |
| is_deleted | INTEGER DEFAULT 0 | |
| deleted_at | TEXT | |
| created_at | TEXT NOT NULL | |
| updated_at | TEXT NOT NULL | |

**tags**：

| 字段 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK AUTOINCREMENT | |
| name | TEXT NOT NULL | 唯一性由应用层校验（仅校验 is_deleted=0） |
| description | TEXT | |
| color | TEXT | |
| is_deleted | INTEGER DEFAULT 0 | |
| deleted_at | TEXT | |
| created_at | TEXT NOT NULL | |

**event_tags**：

| 字段 | 类型 | 说明 |
|------|------|------|
| event_id | INTEGER FK | |
| tag_id | INTEGER FK | |
| PRIMARY KEY | (event_id, tag_id) | |

**inbox**：

| 字段 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK AUTOINCREMENT | |
| type | TEXT NOT NULL | |
| content | TEXT NOT NULL | |
| related_event_id | INTEGER FK | 可空 |
| related_stage_id | INTEGER FK | 可空 |
| is_read | INTEGER DEFAULT 0 | |
| is_deleted | INTEGER DEFAULT 0 | |
| deleted_at | TEXT | |
| created_at | TEXT NOT NULL | |

**activity_logs**：

| 字段 | 类型 | 说明 |
|------|------|------|
| id | INTEGER PK AUTOINCREMENT | |
| timestamp | TEXT NOT NULL | |
| operation | TEXT NOT NULL | 含 `schedule_execute` |
| object_type | TEXT NOT NULL | 含 `action` |
| object_id | TEXT | |
| change_summary | TEXT | |
| operator | TEXT NOT NULL | |

**schema_version**：

| 字段 | 类型 | 说明 |
|------|------|------|
| version | INTEGER NOT NULL | |
| applied_at | TEXT NOT NULL | |

**关键索引**：

- events：status, deadline, category, is_deleted, plan_start_date
- stages：event_id, status, plan_date, deadline, is_deleted
- tags：name（非唯一普通索引）
- inbox：type, is_read, is_deleted, created_at
- activity_logs：timestamp, operation, object_type, object_id
- event_tags：event_id, tag_id

**全文搜索**：events 表的 name 和 description 使用 SQLite FTS5 建立全文索引。

### 10.3 设计决策

| 决策 | 说明 |
|------|------|
| 单一数据库文件 | 所有数据存储于同一 SQLite 文件 |
| WAL 模式 | 启用 Write-Ahead Logging |
| 单一连接 | 守护进程独占，无并发冲突 |
| 软删除 | `is_deleted` + `deleted_at`，应用层行为与硬删除一致 |
| 日志不可变 | activity_logs 创建后不可修改、不可删除 |

### 10.4 并发策略

C/S 架构下守护进程是唯一数据库访问者，无应用层并发控制需求。守护进程内部有序处理 HTTP 请求的数据库操作。

### 10.5 迁移策略

| 要素 | 说明 |
|------|------|
| 版本表 | `schema_version` 记录当前版本号 |
| 启动检查 | 守护进程启动时检查版本一致性 |
| 自动迁移 | 按序执行增量迁移脚本（仅 UP） |
| 备份 | 迁移前自动备份为 `data.db.bak.<version>` |

---

## 十一、数据展示与导出

### 11.1 进度计算

```
progress = (completed_stages + skipped_stages) / total_stages × 100%
```

终端展示：`[████████████████░░░░░░░░] 60% (3/5)`

- 满格：`█`（U+2588），空格：`░`（U+2591）
- 总宽度 24 字符（含括号），百分比 + 分数同时显示

### 11.2 四象限

CLI 通过前缀标记体现（`[!!]` `[!-]` `[-!]` `[*]` `[-]`）。Web UI 通过 `/api/dashboard/quadrant` 获取数据自行可视化。

### 11.3 导出

**范围**：

| 范围 | 命令 |
|------|------|
| 单事件 | `export event <id>` |
| 多事件 | `export events [filters]` |
| 阶段 | `export stages <event_id>` |
| 聚合报告 | `export report [--from] [--to] [filters]` |
| 活动日志 | `export log [filters]` |
| 标签 | `export tags` |

**格式**：

| 格式 | 支持范围 | 说明 |
|------|----------|------|
| Markdown（默认） | 全部导出命令 | 可读性强，适合归档和报告素材 |
| JSON | 全部导出命令 | 结构化数据，供 API/AI 消费 |
| CSV | 除 report 外 | UTF-8 with BOM，可被 Excel 直接打开 |

`export report` 仅支持 Markdown 和 JSON 格式（聚合统计不适合 CSV 表格结构）。需要事件明细列表的用户使用 `export events --format csv`。

默认排除已软删除记录；活动日志导出不受软删除影响；导出操作本身记录活动日志。

**CSV 示例**：

```csv
id,name,category,type,status,important,urgent,deadline,created_at
1,产品需求评审,work,once,active,1,1,2025-01-20,2025-01-05
2,学习Rust所有权,study,recurring,active,0,0,2025-02-01,2025-01-10
```

### 11.4 导出报告内容定义

`export report` 生成聚合统计文档，与 `export events`（原始数据导出）有本质区别。

**时间范围语义**：`--from`/`--to` 按事件的"活跃时间窗口"过滤——即事件的 `created_at` ≤ `--to` 且（`deadline` ≥ `--from` 或状态为终态且状态变更在时间范围内）。默认为本月（自然月）。

**报告结构**（Markdown 格式）：

```markdown
═══ TaskFlow 工作报告 ═══
时间范围: 2025-01-01 ~ 2025-01-31
生成时间: 2025-02-01 09:00:00

─── 概览 ───────────────────────

总事件数:     25    (active: 12, completed: 8, jumped: 2, abandoned: 1, pending: 2)
总阶段数:     68    (completed: 52, skipped: 3, active: 5, pending: 8)
完成率:       76.5%
延期事件:     4     (平均延期 2.3 天)

─── 分类统计 ─────────────────────

work     | 15 事件 | 完成率 80%  | 平均周期 12.3 天
study    |  5 事件 | 完成率 60%  | 平均周期 21.0 天
exercise |  3 事件 | 完成率 67%  | 循环
life     |  2 事件 | 完成率 50%  | 平均周期 5.0 天

─── 四象限分布 ────────────────────

重要且紧急:   3 事件 (12%)
重要不紧急:   5 事件 (20%)
紧急不重要:   4 事件 (16%)
普通:        13 事件 (52%)

─── 延期分析 ─────────────────────

延期事件: 4
  · 产品需求评审: 延期 2 次, 共 5 天
  · 学习 Rust:    延期 1 次, 共 3 天
  · ...

─── 完成事件列表 ──────────────────

  1. [completed] 周报             完成于 01-15  分类: work
  2. [completed] 数据库优化       完成于 01-20  分类: work
  ...

─── 活跃事件列表 ──────────────────

  1. [active] 产品需求评审        进度: 60% (3/5)  截止: 01-20
  2. [active] 学习 Rust           进度: 40% (2/5)  截止: 02-01
  ...

─── 超期事件 ─────────────────────

  1. [active] 学习 Rust 所有权    超期 5 天  截止: 01-10
  ...
```

JSON 格式输出结构化统计数据（不含 Markdown 排版）。

---

## 十二、非功能性要求

| 维度 | 要求 |
|------|------|
| 跨平台 | Linux（arm64/x86_64）、macOS |
| 依赖 | Go 标准库 + `modernc.org/sqlite` + `urfave/cli/v2` + `golang.org/x/term` + `robfig/cron/v3` |
| 性能 | API 响应 < 100ms，守护进程启动 < 2 秒 |
| 安全 | 数据文件权限为用户私有；TCP 默认 `127.0.0.1`；socket 仅属主可连接 |
| 源文件 | 服务端不超过 6 个 Go 源文件 |
| 终端兼容 | ANSI 颜色 + `--no-color` 纯文本降级；终端宽度自适应（通过 `golang.org/x/term`） |

---

## 附录 A：一次性事件 vs 循环事件差异对照表

| 维度 | 一次性事件 | 循环事件 |
|------|-----------|---------|
| 阶段创建 | 手动 | 懒生成：按日历规则时间点自动创建 |
| 截止日期 | 事件级，必填，可延期 | 系列终止日期，必填，可延期 |
| 阶段截止日期 | 用户设定 | 日历规则派生，不可延期 |
| `awaiting_completion` 触发 | 所有非跳过阶段完成 或 deadline 到 | 仅系列 deadline 到 |
| `awaiting_completion` 后 | — | 停止生成新阶段 |
| deadline 延期后 | — | 阶段生成继续，直到新 deadline 到 |
| `reopen` | 直接恢复 `active` | 必须提供新 deadline，校验 > 当前 deadline |
| 暂停 | 暂停执行 | 暂停期间不生成新阶段 |
| 恢复 | 恢复执行 | 取日历规则下一个未到达的匹配日期 |
| 终态 | 事件结束 | 终止整个循环 |
| 类型变更 | 不可变更 | 不可变更 |

## 附录 B：阶段懒生成日期推导规则

阶段懒生成由 store 层在 `completeStage()` / `skipStage()` 中直接触发（事件驱动），不经过 cron 引擎。

**正常生成场景**（上一阶段完成/跳过后的常规生成）：

1. **首次生成**：plan_date = max(event.plan_start_date, today)，deadline = plan_date。
2. **后续生成**：使用 cron 库的 `Schedule.Next(prevPlanDate)` 计算上一阶段 plan_date 之后的下一个匹配日期。
3. **不受实际完成日期影响**：plan_date 由日历规则固定，与上一阶段何时实际完成无关。
4. **截止日期**：默认 = plan_date。
5. **跳过**：按相同规则生成下一阶段，不补偿被跳过的周期。

**恢复生成场景**（reopen 或 resume from paused 后的恢复生成）：

6. **使用 `Schedule.Next(time.Now())`**：确保生成的阶段 plan_date 在当前日期之后，避免生成已过期的阶段。

## 附录 C：非配置类运行时默认值

配置类默认值见第九章 9.3 节。以下为运行时行为默认值：

| 项 | 默认值 | 说明 |
|----|--------|------|
| 调度检查间隔 | 1 分钟 | cron 引擎轮询周期 |
| 启动补偿窗口 | 当天 | 仅补偿当天错过的动作 |
| CLI 自动拉起超时 | 5 秒 | 等待守护进程就绪 |
| 自定义动作超时 | 30 秒 | 命令执行超时 |
| 优雅停止总超时 | 45 秒 | 含等待自定义动作完成 |
| UDS 一致性检查 | 5 分钟 | 守护进程自检周期 |
| Shell 历史上限 | 1000 条 | 交互式 shell 历史记录 |
| 跳转环检测深度 | 50 层 | 递归检查上限 |
| 一次性事件默认 deadline | plan_start + 30天 | 用户未提供时 |
| 循环事件默认 deadline | plan_start + 1年 | 用户未提供时 |
| 默认终端宽度 | 80 列 | 终端宽度检测失败时的回退值 |

## 附录 D：错误处理规范

### 错误类型

```go
type ErrorCode int

const (
    ErrValidation  ErrorCode = 400
    ErrNotFound    ErrorCode = 404
    ErrConflict    ErrorCode = 409
    ErrInternal    ErrorCode = 500
    ErrUnavailable ErrorCode = 503
)
```

### 错误消息（按类别分组）

**资源不存在（404）**：

| 消息 |
|------|
| "事件 %d 不存在" |
| "阶段 %d 不存在" |
| "标签 %d 不存在" |
| "消息 %d 不存在" |

**参数校验（400）**：

| 消息 |
|------|
| "事件名称不能为空" |
| "无效的分类: %s，可选值: work, study, exercise, life" |
| "字段 %s 不可直接修改，请使用专用命令" |
| "跳转操作必须关联至少一个目标事件" |
| "跳转链过深（超过 50 层），请检查是否存在循环依赖" |
| "循环事件重新开放必须设置新的截止日期" |
| "新截止日期必须晚于当前截止日期 (%s)" |
| "终态操作请使用专用命令: taskflow event complete/abandon/jump" |
| "awaiting_completion 由系统自动触发，不可手动设置" |
| "无效的 cron 表达式: %s。格式: 分 时 日 月 周" |
| "时间别名 %s 未在配置中定义" |
| "标签名不允许包含逗号" |
| "跳过阶段必须填写结局说明" |
| "完成阶段必须填写结局说明" |
| "完成事件必须填写结局说明" |
| "放弃事件必须填写结局说明" |
| "跳转事件必须填写结局说明" |

**状态冲突（409）**：

| 消息 |
|------|
| "事件无法从 %s 转换为 %s" |
| "事件已进入终态 %s，无法变更" |
| "标签 %s 已存在" |
| "守护进程已在运行 (PID: %d)" |

**服务不可用（503）**：

| 消息 |
|------|
| "守护进程未运行" |

### 错误传播链

```
store.go / models.go 返回 AppError
  → server.go handler 捕获，写入 JSON: { "code": 4xx, "message": "...", "data": null }
    → main.go CLI 收到响应
      → code == 0: 正常渲染 data
      → code != 0: 输出错误信息，退出码 1
```

**CLI 退出码**：

| 场景 | 退出码 |
|------|--------|
| 成功 | 0 |
| 业务错误 | 1 |
| 连接失败（守护进程未运行且拉起失败） | 2 |

## 附录 E：终端格式化规范

### 颜色方案（ANSI 色码）

| 语义 | 色码 | 用途 |
|------|------|------|
| 重要且紧急 | `\033[1;31m` 粗体红 | `[!!]` |
| 重要不紧急 | `\033[1;33m` 粗体黄 | `[!-]` |
| 紧急不重要 | `\033[0;33m` 黄 | `[-!]` |
| 已超期 | `\033[1;35m` 粗体品红 | `[*]` |
| 普通 | `\033[0;37m` 白 | `[-]` |
| 已完成 | `\033[0;32m` 绿 | `[✓]` |
| 进行中 | `\033[0;36m` 青 | `[→]` |
| 已跳过 | `\033[0;90m` 暗灰 | `[⊘]` |
| 标题 | `\033[1;37m` 粗体白 | `═══` |
| 标签 | `\033[0;34m` 蓝 | `#tag` |
| 状态值 | `\033[0;36m` 青 | `active` 等 |
| 错误 | `\033[1;31m` 粗体红 | 错误提示 |
| 成功 | `\033[0;32m` 绿 | 成功提示 |
| 重置 | `\033[0m` | 每段着色后 |

`--no-color` 时所有 ANSI 序列不输出。通过 `golang.org/x/term` 检测终端是否支持颜色，不支持时自动禁用。

### 列宽与对齐

| 内容 | 对齐 | 截断 |
|------|------|------|
| 事件名称 | 左对齐 | 超 40 字符截断加 `...` |
| 日期 | 左对齐固定宽度 | 不截断 |
| 状态/分类值 | 左对齐 | 不截断 |
| 标签 | 左对齐空格分隔 | 超终端宽度换行缩进 |
| 进度条 | 24 字符固定 | `[████████████████░░░░░░░░] 60% (3/5)` |
| 数字 | 右对齐 | — |

通过 `golang.org/x/term` 获取终端宽度用于自适应对齐。检测失败时回退到 80 列。

## 附录 F：日志级别策略

使用 `log/slog`，JSON 格式输出到 stderr。

| 级别 | 场景 | 示例 |
|------|------|------|
| DEBUG | 默认关闭 | SQL 执行、请求参数、cron 匹配、配置加载 |
| INFO | 默认开启 | 守护进程启停、调度执行、阶段自动生成、配置重载 |
| WARN | 不影响功能 | 别名未定义（静默跳过）、启动补偿补发 |
| ERROR | 功能受损 | 数据库失败、自定义动作超时/失败、socket 异常 |

CLI 端不输出日志。守护进程日志可重定向：

```bash
taskflow daemon run 2>> ~/.astraxis/taskflow/taskflow.log
```

通过 `daemon.log_level` 控制级别。

## 附录 G：待后续版本考虑的功能

| 功能 | 说明 |
|------|------|
| Tab 补全 | 交互式 shell 的命令和参数自动补全（urfave/cli 原生支持） |
| 节假日日历集成 | 自动跳过法定节假日 |
| 数据导入 | 从 JSON/CSV 导入 |
| Web UI | 基于 REST API（已就绪） |
| AI 报告生成 | 基于活动日志的季度/年度总结 |
| 多设备同步 | 数据库同步机制 |
| 阶段模板 | 预定义常用阶段组合 |
| API 认证 | TCP 通道的 token 认证 |
| Excel 导出 | 引入第三方库支持 .xlsx 格式 |
| Windows 支持 | 通过 Web UI 覆盖 Windows 用户 |