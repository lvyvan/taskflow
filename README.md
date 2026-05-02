# TaskFlow · 个人事项管理工具

> 覆盖工作、学习、运动、生活等场景的全生命周期事项管理工具，强调执行推进与回顾。完全离线运行，无外部依赖。

---

## 目录

- [一、产品概述](#一产品概述)
- [二、系统架构](#二系统架构)
- [三、安装与运行](#三安装与运行)
- [四、快速上手](#四快速上手)
- [五、CLI 命令详解](#五cli-命令详解)
- [六、REST API 详解](#六rest-api-详解)
- [七、配置管理](#七配置管理)
- [八、核心业务逻辑](#八核心业务逻辑)
- [九、调度与提醒体系](#九调度与提醒体系)
- [十、数据存储](#十数据存储)
- [十一、交互式 Shell](#十一交互式-shell)
- [十二、数据导出](#十二数据导出)
- [十三、安全注意事项](#十三安全注意事项)
- [十四、开发与测试](#十四开发与测试)
- [附录：错误码一览](#附录错误码一览)

---

## 一、产品概述

### 1.1 产品命名

- **公司**：Astraxis
- **产品**：TaskFlow

### 1.2 定位

个人事项全生命周期管理工具，覆盖工作、学习、运动、生活等场景，强调执行推进与回顾。**完全离线运行，无外部依赖**。

### 1.3 核心设计原则

| 原则 | 说明 |
|------|------|
| **阶段驱动** | "阶段"是执行的原子单位，事件由至少一个阶段构成 |
| **四象限决策** | "重要 × 紧急"二维矩阵辅助优先级判断 |
| **软提醒** | 所有提醒为站内消息，不强制打断 |
| **可追溯** | 所有数据变更记录活动日志 |
| **逻辑删除** | 所有删除均为软删除，数据保留在数据库中 |
| **自动化有限推进** | 系统可自动推进至中间态，终态必须用户手动确认 |

### 1.4 术语表

| 术语 | 定义 |
|------|------|
| **事件（Event）** | 用户关注的一件事情，拥有目标、分类、生命周期和多个阶段 |
| **阶段（Stage）** | 事件的执行单元，承载具体行动和提醒，是执行的原子单位 |
| **进展日志** | 阶段内的追加式格式化文本记录，非独立实体 |
| **站内信（Inbox）** | 系统生成的非侵入式通知消息，存储于数据库中 |
| **提醒（Reminder）** | 站内信的一种类型，由调度引擎在特定时间触发生成 |
| **软删除** | 数据标记为已删除（`is_deleted` + `deleted_at`），查询中不可见，但数据保留在数据库中 |

### 1.5 语言规范

| 层面 | 语言 | 范围 |
|------|------|------|
| 内部标识符 | 英文 | 数据库枚举值、配置键名、命令关键字、API 字段名、状态值 |
| 业务数据展示 | 英文 | 状态（`active`）、分类（`work`）、类型（`once`）等枚举值 |
| CLI 界面标题 | 英文 | 分隔线标题如 `═══ Today ═══` |
| 其他用户可见文本 | 中文 | 提示信息、帮助文本、错误信息、站内信正文 |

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
| **守护进程** | 应用服务器 + 调度器。唯一数据库连接持有者，提供 REST API，运行调度引擎 |
| **CLI** | HTTP 客户端 + 终端渲染器。解析命令 → 通过 UDS 发送 HTTP 请求 → 格式化终端输出 |
| **Web UI** | 独立项目（V1 不实现）。通过 TCP 连接 REST API |

### 2.2 通信机制

| 传输通道 | 用途 | 监听地址 |
|----------|------|----------|
| **UDS**（HTTP over Unix Socket） | CLI 通信 | `~/.astraxis/taskflow/taskflow.sock` |
| **TCP localhost**（HTTP over TCP） | Web UI 通信 | `127.0.0.1:19527`（可配置、可关闭） |

CLI 执行任何命令时，若守护进程未运行，会自动拉起（轮询 `/health` 直到就绪，超时 5 秒）。

**UDS/TCP 自动回退：** CLI 优先通过 UDS 连接守护进程。若 UDS 连接失败（如 socket 文件不存在或权限问题），自动回退到 TCP `127.0.0.1:19527`。两条通道使用同一套路由，仅传输层不同。

### 2.3 技术选型

| 项 | 选型 | 说明 |
|----|------|------|
| Go 版本 | 1.22+ | |
| SQLite 驱动 | `modernc.org/sqlite` | 纯 Go，无 CGO |
| CLI 框架 | `github.com/urfave/cli/v2` | 声明式命令定义 |
| 终端控制 | `golang.org/x/term` | 终端原始模式、窗口大小检测 |
| cron 引擎 | `github.com/robfig/cron/v3` | cron 表达式解析与调度 |
| HTTP 路由 | Go 1.22+ 标准库 `http.ServeMux` | |
| 全文搜索 | SQLite FTS5 | |
| 日志 | `log/slog`，JSON 格式输出到 stderr | |

**go.mod 依赖：**

```
module taskflow

go 1.22

require (
    github.com/urfave/cli/v2       v2.x
    github.com/robfig/cron/v3      v3.x
    golang.org/x/term               v0.x
    modernc.org/sqlite              v1.x
)
```

### 2.4 源文件组织

```
main.go         # 入口、CLI 命令定义、交互式 Shell、终端格式化、HTTP 客户端
models.go       # 数据模型、状态机、业务校验、错误类型定义
store.go        # SQLite 数据访问、schema 定义与迁移、活动日志、CSV 导出
server.go       # 双监听器（UDS+TCP）、REST API handlers、守护进程生命周期
scheduler.go    # 定时调度引擎（robfig/cron）、站内信生成、提醒
config.go       # 配置加载/保存、时间别名解析、默认值管理、PID 文件
```

---

## 三、安装与运行

### 3.1 环境要求

- Go 1.22+（推荐 1.22.5）
- Linux（amd64/arm64）或 macOS
- 无 CGO 依赖，无需安装 SQLite C 库

### 3.2 编译

```bash
# 克隆项目
git clone <repo-url> taskflow && cd taskflow

# 下载依赖
go mod tidy

# 编译
go build -o taskflow .

# 交叉编译
GOOS=linux GOARCH=arm64 go build -o taskflow-linux-arm64 .
GOOS=darwin GOARCH=arm64 go build -o taskflow-macos-arm64 .
```

### 3.3 运行

```bash
# 首次运行 — 进入交互式 Shell
./taskflow

# 单命令模式
./taskflow event list
./taskflow today

# 后台启动守护进程
./taskflow daemon start

# 前台运行守护进程（调试用）
./taskflow daemon run
```

### 3.4 首次运行

首次运行时，如果配置文件不存在，TaskFlow 会：

1. 自动创建配置目录 `~/.astraxis/taskflow/`
2. 生成默认配置文件 `taskflow_config.json`
3. 打印配置说明（含所有默认值的含义和修改方式）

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

---

## 四、快速上手

### 4.1 创建事件

```bash
# 创建一个一次性事件
./taskflow event create --name "产品需求评审" --category work --type once \
  --plan-start 2025-01-10 --deadline 2025-01-20 --important --urgent

# 创建一个循环事件（每天执行）
./taskflow event create --name "晨间运动" --category exercise --type recurring \
  --calendar-rule daily --deadline 2025-12-31
```

### 4.2 管理阶段

```bash
# 为事件创建阶段
./taskflow stage create 1 --name "需求收集" --plan-date 2025-01-10
./taskflow stage create 1 --name "方案设计" --plan-date 2025-01-12

# 完成阶段
./taskflow stage complete 1 --conclusion "需求文档已确认"

# 查看阶段列表
./taskflow stage list 1
```

### 4.3 查看待办

```bash
# 今日待办
./taskflow today

# 事件列表
./taskflow event list

# 按状态过滤
./taskflow event list --status active

# 关键词搜索
./taskflow event list 产品需求
```

### 4.4 事件生命周期

```bash
# 延期
./taskflow event extend 1 --to 2025-01-25 --reason "等待客户反馈"

# 完成（需先等待系统标记为 awaiting_completion）
./taskflow event complete 1 --conclusion "评审通过，已归档"

# 放弃
./taskflow event abandon 1 --conclusion "需求变更，不再推进"

# 跳转到新事件
./taskflow event jump 1 --to 2,3 --reason "需求拆分" --conclusion "拆分为两个独立模块"
```

---

## 五、CLI 命令详解

### 5.1 运行模式

**单命令模式**（有参数）：

```bash
./taskflow event list
./taskflow stage complete 1 --conclusion "done"
./taskflow today
```

**交互式 Shell**（无参数）：

```bash
$ ./taskflow
taskflow> event list
═══ Event List ═══
...
taskflow> exit
$
```

交互式 Shell 支持上下箭头切换历史命令（最多 1000 条），Ctrl+C 中断当前行，Ctrl+D 退出。

### 5.2 完整命令树

```
taskflow
│
├── event                           # 事件管理
│   ├── list [keyword] [filters]    # 列出/搜索事件
│   ├── show <id>                   # 事件详情
│   ├── create [params]             # 创建事件
│   ├── edit <id> [key=value...]    # 编辑事件
│   ├── delete <id>                 # 软删除事件
│   ├── status <id> <active|paused> # 非终态切换
│   ├── reopen <id> [--to <date>]   # awaiting_completion → active
│   ├── complete <id> --conclusion  # → completed（终态）
│   ├── abandon <id> --conclusion   # → abandoned（终态）
│   ├── extend <id> --to --reason   # 延期
│   ├── jump <id> --to --reason --conclusion  # → jumped（终态）
│   └── link <id> <path> [--remove] # 关联/移除路径
│
├── stage                           # 阶段管理
│   ├── list <event_id>             # 阶段列表
│   ├── show <id>                   # 阶段详情
│   ├── create <event_id> [params]  # 创建阶段
│   ├── edit <id> [key=value...]    # 编辑阶段
│   ├── delete <id>                 # 软删除阶段
│   ├── activate <id>               # pending → active
│   ├── complete <id> --conclusion  # → completed（终态）
│   ├── skip <id> --conclusion      # → skipped（终态）
│   └── log <id> <text>             # 追加进展日志
│
├── today                           # 今日待办
│
├── inbox                           # 站内信管理
│   ├── list [--type <type>] [--unread]
│   ├── show <id>
│   ├── read <id>
│   ├── read-all
│   ├── clear <id>
│   └── clear-all
│
├── tag                             # 标签管理
│   ├── list
│   ├── show <id>
│   ├── create <name> [--desc] [--color]
│   ├── edit <id> [key=value...]                          # 编辑标签
│   └── delete <id>
│
├── log                             # 活动日志
│   ├── list [--operation] [--object-type] [--object-id] [--from] [--to]
│   └── show <id>
│
├── export                          # 数据导出
│   ├── event <id> [--format md|json|csv]
│   ├── events [filters] [--format md|json|csv]
│   ├── stages <event_id> [--format md|json|csv]
│   ├── report [--from] [--to] [--format md|json]
│   ├── log [filters] [--format md|json|csv]
│   └── tags [--format md|json|csv]
│
├── config                          # 配置管理
│   ├── show
│   ├── set <key> <value>
│   └── reset --confirm
│
├── daemon                          # 守护进程管理
│   ├── run                         # 前台运行
│   ├── start                       # 后台启动
│   ├── stop
│   └── status
│
└── help [command]
```

### 5.3 event — 事件管理

#### `event list [keyword] [filters]`

列出或搜索事件。支持 FTS5 全文搜索和多维度过滤。

```bash
# 列出所有事件
./taskflow event list

# 关键词搜索（匹配 name 和 description）
./taskflow event list 产品需求

# 按状态过滤
./taskflow event list --status active

# 按分类过滤
./taskflow event list --category work

# 按标签过滤（不区分大小写）
./taskflow event list --tag product

# 仅重要事件
./taskflow event list --important

# 仅紧急事件
./taskflow event list --urgent

# 超期 7 天以上的事件
./taskflow event list --overdue 7d

# 创建时间范围
./taskflow event list --from 2025-01-01 --to 2025-01-31

# 截止日期范围
./taskflow event list --deadline-from 2025-01-15 --deadline-to 2025-01-20

# 计划开始日期范围
./taskflow event list --plan-from 2025-01-01 --plan-to 2025-01-15

# 组合过滤
./taskflow event list 产品需求 --status active --category work --important
```

**过滤器参数：**

| 参数 | 说明 |
|------|------|
| `--status <status>` | 按状态过滤（pending/active/paused/awaiting_completion/completed/jumped/abandoned） |
| `--category <category>` | 按分类过滤（work/study/exercise/life） |
| `--tag <tagname>` | 按标签名过滤（不区分大小写） |
| `--important` | 仅重要事件 |
| `--urgent` | 仅紧急事件 |
| `--from <date>` / `--to <date>` | 创建时间范围 |
| `--deadline-from <date>` / `--deadline-to <date>` | 截止日期范围 |
| `--plan-from <date>` / `--plan-to <date>` | 计划开始日期范围 |
| `--overdue <duration>` | 超期时长（如 `1d`、`7d`、`30d`） |

> **注意：** `--tag` 过滤器当前仅支持单个标签名，不支持多次指定。关键词搜索为位置参数（第一个非 flag 参数），可与所有过滤器组合使用。
>
> **已知问题：** `--from`、`--to`、`--deadline-from`、`--deadline-to`、`--plan-from`、`--plan-to`、`--sort` 这些过滤器在 CLI 中已定义但当前版本未传递给 API，实际不生效。这些过滤器可通过 REST API 直接使用。后续版本计划修复。

**默认排序：**

1. 已超期的排最前（按超期天数降序）
2. 今日截止的排第二
3. 其余按重要紧急四象限排序：`[!!]` > `[!-]` > `[-!]` > `[-]`
4. 同象限内按 deadline 升序

#### `event show <id>`

显示事件的基本详情。

```bash
./taskflow event show 1
```

输出示例：

```
═══ Event Detail ═══

名称:       产品需求评审
分类:       work
类型:       once
状态:       active
重要:       是    紧急: 是
截止日期:   2025-01-20
描述:       完成产品V2版本的需求评审工作
备注:       需邀请前端和后端负责人参加
```

> **注意：** 当前版本的 `event show` 仅展示上述基础字段。标签、关联路径、延期记录、阶段进度等详细信息可通过 `tag show`、`event list`（按标签过滤）、`stage list`、`log list` 等命令分别查看。后续版本计划增强事件详情展示。

#### `event create [params]`

创建新事件。

| 参数 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `--name` | ✅ | — | 事件标题 |
| `--desc` | — | — | 事件详细说明 |
| `--category` | — | `work` | 分类：work / study / exercise / life |
| `--type` | — | `once` | 类型：once（一次性）/ recurring（循环） |
| `--plan-start` | — | — | 计划开始日期（YYYY-MM-DD） |
| `--deadline` | — | 自动填充 | 截止日期（YYYY-MM-DD） |
| `--calendar-rule` | — | — | 日历规则（仅循环事件，见 8.5 节） |
| `--important` | — | false | 标记为重要 |
| `--urgent` | — | false | 标记为紧急 |
| `--tag` | — | — | 标签名（可多次指定，如 `--tag product --tag Q1`） |
| `--note` | — | — | 自由备注 |

> **注意：** CLI 的 `--tag` 参数可多次指定，但当前版本仅作为标记，实际标签关联需通过 API `POST /api/events` 的 `tags` 字段（传入标签 ID 数组）实现。后续版本计划完善 CLI 端的标签关联功能。

**自动行为：**
- 未提供 `--deadline` 时，以 `--plan-start` 为基准自动填充：一次性事件 +30 天，循环事件 +1 年。若 `--plan-start` 也未设置，基准为当天
- 若 `plan-start` 已到达或未设置，事件自动进入 `active` 状态；否则进入 `pending`

```bash
# 最简创建
./taskflow event create --name "周报"

# 完整创建
./taskflow event create --name "产品需求评审" --category work --type once \
  --plan-start 2025-01-10 --deadline 2025-01-20 --important --urgent \
  --desc "完成V2版本评审" --note "需邀请前后端负责人"
```

#### `event edit <id> [key=value...]`

编辑事件的基本字段。使用 `key=value` 格式。

```bash
./taskflow event edit 1 name="新名称" category=study
```

**可修改字段：** `name`、`description`、`category`、`plan_start_date`、`deadline`、`calendar_rule`、`note`、`important`、`urgent`、`default_reminder`

**不可修改字段（需使用专用命令）：** `type`、`status`、`delay_count`、`delay_log`、`original_deadline`、`jump_targets`、`jump_reason`、`conclusion_notes`

#### `event delete <id>`

软删除事件。其下属所有阶段同步软删除。

```bash
./taskflow event delete 1
```

**限制：** 被其他事件跳转关联的目标事件不允许删除。

#### `event status <id> <active|paused>`

在非终态之间切换事件状态。仅接受 `active` 和 `paused` 两个值。

```bash
./taskflow event status 1 paused   # 暂停
./taskflow event status 1 active   # 恢复
```

**通过此命令允许的转换：** `active ↔ paused`

> **注意：** 其他状态转换（如 `pending → active`、`awaiting_completion → completed` 等）由专用命令处理（`event complete`、`event abandon`、`event reopen` 等），不通过 `event status` 触发。事件进入终态后，此命令返回错误。

#### `event reopen <id> [--to <date>]`

将 `awaiting_completion` 状态的事件重新开放为 `active`。

```bash
./taskflow event reopen 1
./taskflow event reopen 1 --to 2025-12-31  # 循环事件必须提供新截止日期
```

**注意：** 循环事件必须提供 `--to` 参数（新截止日期必须晚于当前截止日期）。

#### `event complete <id> --conclusion <text>`

将事件标记为 `completed`（终态）。必须填写结局说明。

```bash
./taskflow event complete 1 --conclusion "评审通过，已归档"
```

**前置条件：** 事件必须处于 `awaiting_completion` 状态。

#### `event abandon <id> --conclusion <text>`

将事件标记为 `abandoned`（终态）。必须填写放弃原因。

```bash
./taskflow event abandon 1 --conclusion "需求变更，不再推进"
```

**允许的源状态：** `pending`、`active`、`paused`、`awaiting_completion`

#### `event extend <id> --to <date> --reason <text>`

延期事件的截止日期。

```bash
./taskflow event extend 1 --to 2025-01-25 --reason "等待客户反馈"
```

**规则：**
- 新截止日期必须晚于当前截止日期
- 首次延期时自动记录 `original_deadline`
- `delay_count` 自动 +1
- 延期说明自动追加到 `delay_log`
- 如果事件处于 `awaiting_completion`，延期后自动恢复为 `active`

#### `event jump <id> --to <ids> --reason <text> --conclusion <text>`

将事件标记为 `jumped`（终态），关联到一个或多个新事件。

```bash
./taskflow event jump 1 --to 2,3 --reason "需求拆分为两个模块" --conclusion "原需求拆分推进"
```

**规则：**
- 必须关联至少一个目标事件
- 禁止跳转环（递归检测，深度上限 50 层）
- 目标事件必须存在且未被删除
- 被跳转指向的目标事件不允许删除

#### `event link <id> <path> [--remove]`

关联或移除文件系统路径。

```bash
./taskflow event link 1 /home/user/projects/product/     # 关联
./taskflow event link 1 /home/user/projects/product/ --remove  # 移除
```

### 5.4 stage — 阶段管理

#### `stage list <event_id>`

列出事件的所有阶段。

```bash
./taskflow stage list 1
```

输出示例：

```
═══ Stages for Event 1 ═══

  [✓] 需求收集  计划: 2025-01-10
  [→] 方案设计  计划: 2025-01-12
  [ ] 评审会议  计划: 2025-01-16
```

标记说明：`✓` 已完成、`→` 进行中（active）、`⊘` 已跳过、` ` 待开始（pending）

> **注意：** `→` 标记仅在阶段状态为 `active` 时显示。

#### `stage show <id>`

显示阶段详情，包括进展日志。

```bash
./taskflow stage show 1
```

#### `stage create <event_id> [params]`

为事件创建新阶段。

| 参数 | 必填 | 说明 |
|------|------|------|
| `--plan-date` | ✅ | 期望执行日期（YYYY-MM-DD） |
| `--name` | — | 阶段名称（未设置时自动生成序号名称） |
| `--desc` | — | 阶段详细说明 |
| `--deadline` | — | 阶段截止日期 |

**自动行为：**
- 若 `plan-date` 已过或为当日，自动将状态设为 `active`
- 未设置 `name` 时，自动生成 `阶段 1`、`阶段 2`...

```bash
./taskflow stage create 1 --name "需求收集" --plan-date 2025-01-10
./taskflow stage create 1 --plan-date 2025-01-12  # 自动生成名称
```

#### `stage edit <id> [key=value...]`

编辑阶段。

```bash
./taskflow stage edit 1 name="新名称" plan-date=2025-01-15
```

**可修改字段：** `name`、`description`、`plan_date`、`deadline`、`reminder`、`important`、`urgent`

#### `stage delete <id>`

软删除阶段。

```bash
./taskflow stage delete 1
```

#### `stage activate <id>`

手动将 `pending` 阶段激活为 `active`。

```bash
./taskflow stage activate 1
```

#### `stage complete <id> --conclusion <text>`

将阶段标记为 `completed`（终态）。必须填写结局说明。

```bash
./taskflow stage complete 1 --conclusion "需求文档已确认"
```

**副作用：** 触发事件进度检查（可能自动标记事件为 `awaiting_completion`）和循环事件的下一阶段懒生成。

#### `stage skip <id> --conclusion <text>`

将阶段标记为 `skipped`（终态）。必须填写跳过原因。

```bash
./taskflow stage skip 1 --conclusion "客户取消需求，此阶段不再需要"
```

**副作用：** 同 `stage complete`。

#### `stage log <id> <text>`

追加进展日志到阶段。时间戳由系统自动填入。

```bash
./taskflow stage log 1 "完成了数据库表结构设计"
./taskflow stage log 1 "接口文档初稿完成，待评审"
```

**格式：** 每条日志格式为 `【YYYY-MM-DD HH:MM】内容`，已有内容不可修改或删除。

### 5.5 today — 今日待办

显示今日需要关注的阶段，包括：今日计划执行、今日截止、已超期。

```bash
./taskflow today
```

输出示例：

```
═══ Today · 2025-01-15 Wed ═══

  [!!] 产品需求评审
    阶段: 评审材料准备
    截止: 2025-01-15

  [!!] 学习 Rust 所有权机制
    阶段: 第3章练习
    截止: 2025-01-14（超期1天）

  [!-] 周报
    阶段: 数据汇总
    截止: 2025-01-16

─────────────────────────────
共 3 项待办  |  1 项超期  |  2 项今日截止
```

> **注意：** `today` 视图展示的是截止日期（精确到天），不含时间信息。超期天数由系统根据截止日期与当天自动计算，以 `（超期N天）` 文本显示。优先级标记使用标准四象限标记（见下方），已超期事件不会使用特殊标记。当前版本的 `today` 输出不包含分类和标签信息。

**优先级标记：**

| 标记 | 含义 |
|------|------|
| `[!!]` | 重要且紧急 |
| `[!-]` | 重要不紧急 |
| `[-!]` | 紧急不重要 |
| `[-]` | 普通（不重要不紧急） |

### 5.6 inbox — 站内信管理

#### `inbox list [--type <type>] [--unread]`

列出站内信。

```bash
./taskflow inbox list                # 全部
./taskflow inbox list --type reminder # 按类型
./taskflow inbox list --unread       # 仅未读
```

**站内信类型：** `reminder`（提醒）、`suggestion`（建议）、`overdue`（超期）、`error`（配置错误）

#### `inbox show <id>` / `inbox read <id>` / `inbox read-all` / `inbox clear <id>` / `inbox clear-all`

```bash
./taskflow inbox show 1        # 查看详情
./taskflow inbox read 1        # 标记已读
./taskflow inbox read-all      # 全部标记已读
./taskflow inbox clear 1       # 清除单条
./taskflow inbox clear-all     # 清除全部
```

### 5.7 tag — 标签管理

#### `tag list` / `tag show <id>`

```bash
./taskflow tag list             # 标签列表
./taskflow tag show 1           # 标签详情 + 关联事件列表
```

`tag show` 输出标签名称、描述，并列出所有关联的事件（名称和状态）。

#### `tag create <name> [--desc <text>] [--color <color>]`

```bash
./taskflow tag create product --desc "产品相关" --color "#FF5733"
```

**限制：** 标签名不区分大小写，最大 50 字符，不允许逗号，唯一性由应用层校验。

#### `tag edit <id> [key=value...]`

编辑标签。使用 `key=value` 格式，与 `event edit` 一致。

```bash
./taskflow tag edit 1 name=new-name color=#00FF00
```

**可修改字段：** `name`、`description`、`color`

#### `tag delete <id>`

软删除标签。标签删除后不出现在任何列表、过滤条件、事件详情的标签展示中。

```bash
./taskflow tag delete 1
```

### 5.8 log — 活动日志

#### `log list [filters]`

```bash
./taskflow log list
./taskflow log list --operation create
./taskflow log list --object-type event
./taskflow log list --object-id 1
./taskflow log list --from 2025-01-01 --to 2025-01-31
```

**操作类型：** `create`、`update`、`delete`、`status_change`、`deadline_extend`、`reminder_trigger`、`export`、`stage_generate`、`schedule_execute`

**对象类型：** `event`、`stage`、`tag`、`config`、`action`

#### `log show <id>`

```bash
./taskflow log show 1
```

### 5.9 export — 数据导出

```bash
# 导出单个事件
./taskflow export event 1 --format md

# 导出事件列表（支持过滤器）
./taskflow export events --status active --format csv

# 导出阶段
./taskflow export stages 1 --format json

# 导出聚合报告
./taskflow export report --from 2025-01-01 --to 2025-01-31 --format md

# 导出活动日志
./taskflow export log --format csv

# 导出标签
./taskflow export tags --format json
```

**格式选项：**

| 格式 | 说明 | 支持范围 |
|------|------|----------|
| `md`（默认） | Markdown，可读性强 | 全部 |
| `json` | 结构化数据 | 全部 |
| `csv` | UTF-8 with BOM，可被 Excel 直接打开 | 除 report 外 |

### 5.10 config — 配置管理

```bash
# 查看配置
./taskflow config show

# 修改单个配置项
./taskflow config set user.name "张三"
./taskflow config set daemon.log_level debug
./taskflow config set daemon.http_port 8080
./taskflow config set display.no_color true
./taskflow config set time_aliases.lunch 12:00

# 重置为默认值
./taskflow config reset --confirm
```

**CLI `config set` 支持的配置项：** `user.name`、`daemon.log_level`、`daemon.http_port`、`display.no_color`、`time_aliases.<name>`

> **注意：** 通过 REST API `PATCH /api/config` 还支持额外的配置项：`daemon.http_enabled`、`daemon.http_host`、`display.date_format`。API 修改 `http_host` 时有 localhost 安全限制。

### 5.11 daemon — 守护进程管理

```bash
# 前台运行（调试、systemd 集成）
./taskflow daemon run

# 后台启动
./taskflow daemon start

# 停止
./taskflow daemon stop

# 查看状态
./taskflow daemon status
```

**`daemon status` 输出示例：**

```
═══ Daemon Status ═══

状态:       running
PID:        12345

监听地址:
  · UDS:  /home/user/.astraxis/taskflow/taskflow.sock
  · TCP:  127.0.0.1:19527
```

**自动拉起：** CLI 执行任何命令时，若守护进程未运行，会自动后台启动并等待就绪（超时 5 秒）。

---

## 六、REST API 详解

### 6.1 通用规范

**请求格式：** JSON（`Content-Type: application/json`）

**响应格式：**

```json
// 成功
{ "code": 0, "message": "操作成功", "data": { ... } }

// 错误
{ "code": 400, "message": "事件名称不能为空", "data": null }
```

**错误码：** `code` 复用 HTTP 状态码语义。

| Code | 含义 |
|------|------|
| 0 | 成功 |
| 400 | 参数错误 |
| 404 | 资源不存在 |
| 409 | 状态冲突 |
| 500 | 内部错误 |
| 503 | 服务不可用 |

**PATCH 语义：** JSON Merge Patch（RFC 7396），仅传递需修改的字段。

### 6.2 端点清单

#### 事件

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/events?q=&status=&category=&tag=&important=&urgent=&from=&to=&deadline_from=&deadline_to=&plan_from=&plan_to=&overdue=` | 事件列表/搜索 |
| `POST` | `/api/events` | 创建事件 |
| `GET` | `/api/events/:id` | 事件详情 |
| `PATCH` | `/api/events/:id` | 编辑事件 |
| `DELETE` | `/api/events/:id` | 软删除 |
| `POST` | `/api/events/:id/status` | 非终态切换 |
| `POST` | `/api/events/:id/reopen` | reopen |
| `POST` | `/api/events/:id/complete` | 完成（终态） |
| `POST` | `/api/events/:id/abandon` | 放弃（终态） |
| `POST` | `/api/events/:id/extend` | 延期 |
| `POST` | `/api/events/:id/jump` | 跳转（终态） |
| `POST` | `/api/events/:id/links` | 关联/移除路径 |

#### 阶段

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/events/:id/stages` | 阶段列表 |
| `POST` | `/api/events/:id/stages` | 创建阶段 |
| `GET` | `/api/stages/:id` | 阶段详情 |
| `PATCH` | `/api/stages/:id` | 编辑阶段 |
| `DELETE` | `/api/stages/:id` | 软删除 |
| `POST` | `/api/stages/:id/activate` | 手动激活 |
| `POST` | `/api/stages/:id/complete` | 完成（终态） |
| `POST` | `/api/stages/:id/skip` | 跳过（终态） |
| `POST` | `/api/stages/:id/log` | 追加进展日志 |

#### 标签

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/tags` | 列表 |
| `POST` | `/api/tags` | 创建 |
| `GET` | `/api/tags/:id` | 详情（含关联事件） |
| `PATCH` | `/api/tags/:id` | 编辑 |
| `DELETE` | `/api/tags/:id` | 删除 |

#### 站内信

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/inbox?type=&unread=` | 列表 |
| `GET` | `/api/inbox/:id` | 单条详情 |
| `PATCH` | `/api/inbox/:id/read` | 标记已读 |
| `POST` | `/api/inbox/read-all` | 全部标记已读 |
| `DELETE` | `/api/inbox/:id` | 清除单条 |
| `POST` | `/api/inbox/clear-all` | 清除全部 |

#### 活动日志

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/logs?operation=&object_type=&object_id=&from=&to=` | 日志列表 |
| `GET` | `/api/logs/:id` | 单条详情 |

#### 配置

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/config` | 查看配置 |
| `PATCH` | `/api/config` | 修改配置 |

#### 导出

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/export/events/:id?format=md\|json\|csv` | 单事件导出 |
| `GET` | `/api/export/events?format=md\|json\|csv&[filters]` | 多事件导出 |
| `GET` | `/api/export/stages/:event_id?format=md\|json\|csv` | 阶段导出 |
| `GET` | `/api/export/report?format=md\|json&from=&to=` | 聚合报告 |
| `GET` | `/api/export/log?format=md\|json\|csv` | 活动日志导出 |
| `GET` | `/api/export/tags?format=md\|json\|csv` | 标签导出 |

#### 仪表盘

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/dashboard/today` | 今日待办 |
| `GET` | `/api/dashboard/quadrant` | 四象限统计 |
| `GET` | `/api/dashboard/progress` | 事件进度 |

#### 系统

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/health` | 健康检查（200 = 存活） |
| `GET` | `/api/daemon/status` | 守护进程状态 |
| `POST` | `/api/daemon/stop` | 停止守护进程 |

### 6.3 核心端点请求/响应示例

#### `POST /api/events` — 创建事件

**请求：**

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

**响应（201）：**

```json
{
  "code": 0,
  "message": "操作成功",
  "data": {
    "id": 1,
    "name": "产品需求评审",
    "status": "active",
    "deadline": "2025-01-20",
    ...
  }
}
```

#### `POST /api/events/:id/complete` — 完成事件

**请求：**

```json
{ "conclusion_notes": "评审通过，已归档" }
```

#### `POST /api/events/:id/extend` — 延期

**请求：**

```json
{ "new_deadline": "2025-01-25", "reason": "等待客户反馈" }
```

#### `POST /api/events/:id/jump` — 跳转

**请求：**

```json
{
  "target_ids": [2, 3],
  "reason": "需求拆分为两个独立模块",
  "conclusion_notes": "原需求拆分为两个独立模块分别推进"
}
```

#### `POST /api/events/:id/status` — 切换状态

**请求：**

```json
{ "status": "paused" }
```

仅允许 `active` 和 `paused` 两个值。

#### `POST /api/events/:id/reopen` — 重新开放

**请求：**

```json
{ "new_deadline": "2025-12-31" }
```

循环事件必填 `new_deadline`；一次性事件可不传。

#### `POST /api/stages/:id/complete` — 完成阶段

**请求：**

```json
{ "conclusion_notes": "评审材料已提交至共享文档" }
```

#### `POST /api/stages/:id/log` — 追加进展日志

**请求：**

```json
{ "content": "完成了数据库表结构设计" }
```

#### `POST /api/events/:id/links` — 关联路径

**请求：**

```json
{ "paths": ["/home/user/docs"], "action": "add" }
```

`action`：`add`（追加，默认）/ `remove`（移除指定路径）

### 6.4 仪表盘数据格式

#### `GET /api/dashboard/today`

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
      "deadline": "2025-01-15",
      "priority_marker": "[!!]",
      "overdue_days": 0
    }
  ],
  "summary": { "total": 3, "overdue": 1, "today_deadline": 2 }
}
```

#### `GET /api/dashboard/quadrant`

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

#### `GET /api/dashboard/progress`

返回格式为 JSON 数组（非嵌套对象）：

```json
[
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
```

---

## 七、配置管理

### 7.1 配置文件

- **格式**：JSON
- **路径**：`~/.astraxis/taskflow/taskflow_config.json`
- **权限**：0600（仅文件属主可读写）

### 7.2 完整配置结构

```json
{
  "user": {
    "name": "default_user"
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

### 7.3 配置项说明

| 路径 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `user.name` | string | `default_user` | 操作者标识（记录在活动日志中） |
| `time_aliases.*` | object | `work_start:09:00, work_end:16:30` | 时间别名映射，可在提醒和调度中引用 |
| `reminder_defaults.type` | string | `on_plan_date` | 默认提醒类型 |
| `reminder_defaults.deadline_advance` | string | `1d` | 截止前提醒提前量 |
| `scheduled_actions` | array | 见上方 | 调度动作绑定（预定义动作 + 时间） |
| `custom_actions` | array | `[]` | 自定义动作（shell 命令 + 时间） |
| `daemon.socket_path` | string | `~/.astraxis/taskflow/taskflow.sock` | UDS 路径 |
| `daemon.http_enabled` | bool | `true` | 启用 TCP 监听 |
| `daemon.http_host` | string | `127.0.0.1` | TCP 绑定地址（仅允许 localhost） |
| `daemon.http_port` | int | `19527` | TCP 端口 |
| `daemon.log_level` | string | `info` | `debug` / `info` / `warn` / `error` |
| `display.no_color` | bool | `false` | 禁用 ANSI 颜色 |
| `display.date_format` | string | `YYYY-MM-DD` | 日期格式 |

### 7.4 时间别名

时间别名将语义化名称映射到具体时间，可在调度动作和提醒配置中引用。

```json
{
  "time_aliases": {
    "work_start": "09:00",
    "work_end": "16:30",
    "lunch": "12:00"
  }
}
```

引用不存在的别名时，系统通过站内信提醒配置错误，该绑定动作静默跳过。

### 7.5 自定义动作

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
| `name` | 动作名称（必填） |
| `description` | 描述（可选） |
| `command` | shell 命令（必填） |
| `time_alias` | 绑定时间别名（与 `cron` 二选一） |
| `cron` | cron 表达式（与 `time_alias` 二选一） |
| `timeout` | 执行超时秒数（默认 30） |

**执行规则：** 超时后强制终止 + 站内信通知；执行失败同理；工作目录为数据目录。

### 7.6 优先级

```
命令行参数 > 配置文件 > 内置默认值
```

---

## 八、核心业务逻辑

### 8.1 事件状态机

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
```

**终态：** `completed`、`jumped`、`abandoned` — 不可变更。

**允许的状态转换：**

| 源状态 | 目标状态 | 触发方式 |
|--------|----------|----------|
| `pending` | `active` | plan_start_date 到达（自动）或手动 |
| `pending` | `abandoned` | 手动 |
| `active` | `paused` | 手动 |
| `active` | `awaiting_completion` | 所有阶段完成（自动）或 deadline 到达（自动） |
| `paused` | `active` | 手动 |
| `paused` | `abandoned` | 手动 |
| `awaiting_completion` | `completed` | 手动（需 conclusion_notes） |
| `awaiting_completion` | `jumped` | 手动（需 target_ids + reason + conclusion_notes） |
| `awaiting_completion` | `abandoned` | 手动（需 conclusion_notes） |
| `awaiting_completion` | `active` | 手动（reopen） |

### 8.2 阶段状态机

```
  generate ──► pending ──► active ──► completed (conclusion_notes 必填)
                  │          │
                  │          └──► skipped (conclusion_notes 必填)
                  └──► skipped (conclusion_notes 必填)
```

**终态：** `completed`、`skipped` — 不可恢复。

### 8.3 自动状态推进

| 条件 | 操作 | 目标 |
|------|------|------|
| 事件 plan_start_date 到达 | 推进 | `pending → active` |
| 阶段 plan_date 到达 | 推进 | `pending → active` |
| 一次性事件所有非跳过阶段完成 | 标记+通知 | `active → awaiting_completion` |
| 事件 deadline 到达且有阶段 | 标记+通知 | `active → awaiting_completion` |
| 循环事件上一阶段完成/跳过 | 生成下一阶段 | 按日历规则创建新 `pending` 阶段 |

### 8.4 一次性事件 vs 循环事件

| 维度 | 一次性事件 | 循环事件 |
|------|-----------|---------|
| 阶段创建 | 手动 | 懒生成：按日历规则自动创建 |
| 截止日期 | 事件级，可延期 | 系列终止日期，可延期 |
| 阶段截止日期 | 用户设定 | 日历规则派生，不可延期 |
| `awaiting_completion` 触发 | 所有阶段完成 或 deadline 到 | 仅 deadline 到 |
| `reopen` | 直接恢复 | 必须提供新 deadline |
| 暂停效果 | 暂停执行 | 暂停期间不生成新阶段 |
| 终态 | 事件结束 | 终止整个循环 |

### 8.5 日历规则

循环事件的日历规则支持两种写法：

**预设枚举：**

| 预设名 | 含义 | 对应 cron |
|--------|------|-----------|
| `daily` | 每天 | `0 0 * * *` |
| `weekdays` | 周一至周五 | `0 0 * * 1-5` |
| `weekends` | 周六日 | `0 0 * * 0,6` |
| `mon` ~ `sun` | 指定星期 | `0 0 * * <day>` |
| `biweekly` | 每两周 | `0 0 1,15 * *` |
| `monthly:first` | 每月1日 | `0 0 1 * *` |
| `monthly:15` | 每月15日 | `0 0 15 * *` |
| `monthly:last` | 每月最后一天 | 特殊处理 |
| `quarterly` | 季度首日 | `0 0 1 1,4,7,10 *` |
| `yearly` | 每年1月1日 | `0 0 1 1 *` |

**标准 cron 表达式：** 用户也可直接书写标准 5 字段 cron 表达式（由 robfig/cron 解析）。

```bash
./taskflow event create --name "周会" --type recurring --calendar-rule "0 9 * * 1"
```

### 8.6 延期机制

延期通过四个字段协同记录：

| 字段 | 说明 |
|------|------|
| `deadline` | 当前生效值，延期后更新 |
| `original_deadline` | 首次延期时写入初始值，此后不变 |
| `delay_count` | 默认 0，每次 +1 |
| `delay_log` | 格式化追加文本 |

**操作流程：**

1. 校验新 deadline > 当前 deadline
2. 首次延期时，将当前 deadline 写入 original_deadline
3. 更新 deadline
4. delay_count +1
5. 追加一行到 delay_log：`【当前日期时间】延期说明`
6. 记录活动日志

### 8.7 跳转关联

| 规则 | 说明 |
|------|------|
| 一对多 | 一个源事件可跳转至多个目标 |
| 多对一 | 多个源事件可跳转至同一目标 |
| 禁止成环 | 沿跳转链递归检查，深度上限 50 层 |
| 删除保护 | 被跳转指向的目标事件不允许删除 |
| 存在性检查 | 目标事件必须存在且未被删除 |
| 必填项 | 目标事件 + 转化原因 + 结局说明 |

### 8.8 进展日志

进展日志是阶段表中的一个文本字段，非独立实体。

**存储格式：** 每条一行，`【YYYY-MM-DD HH:MM】内容`，多条以 `\n` 分隔。

**规则：**
- 每次追加到末尾
- 已有内容不可修改或删除
- 时间戳由系统自动填入
- 非必填

### 8.9 四象限

| 象限 | 标记 | 含义 |
|------|------|------|
| 重要 + 紧急 | `[!!]` | 最高优先级 |
| 重要 + 不紧急 | `[!-]` | 需规划推进 |
| 不重要 + 紧急 | `[-!]` | 可委托或快速处理 |
| 不重要 + 不紧急 | `[-]` | 低优先级 |

---

## 九、调度与提醒体系

### 9.1 预定义调度动作

| 标识 | 说明 | 默认绑定 |
|------|------|----------|
| `morning_reminder` | 今日待办清单，高亮紧急重要和超期项 | work_start (09:00) |
| `evening_review` | 当日工作回顾报告 | work_end (16:30) |
| `deadline_warning` | 未来 24 小时内到期的阶段/事件 | work_start (09:00) |
| `weekly_review` | 本周完成情况汇总 | 未默认绑定 |
| `inbox_digest` | 未读站内信数量和摘要 | work_end (16:30) |
| `overdue_check` | 所有超期未完成的阶段/事件 | work_start (09:00) |

> **注意：** `weekly_review` 是预定义动作但未在默认配置中绑定。用户可在 `scheduled_actions` 中添加 `{"action": "weekly_review", "cron": "0 9 * * 1"}` 来启用每周一上午 9 点的周回顾。

### 9.2 提醒配置层级

```
stage.reminder > event.default_reminder > global reminder_defaults
```

| 类型 | 说明 |
|------|------|
| `silent` | 不提醒 |
| `on_plan_date` | plan_date 当天由早间提醒一并展示 |
| `deadline` | 截止前提醒（提前量可配置） |
| `daily` | 每日早间提醒中始终展示 |

### 9.3 站内信系统

| 类型 | 说明 |
|------|------|
| `reminder` | 截止前提醒、每日提醒等 |
| `suggestion` | 待确认完成建议、新阶段生成通知 |
| `overdue` | 超期未完成的阶段/事件 |
| `error` | 配置错误（时间别名未定义等） |

### 9.4 启动补偿

守护进程启动时查询当天的 `schedule_execute` 活动日志，找出已触发时间但未执行的动作，立即补发（站内信标注"（补发）"）。跨天的不补发。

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

### 10.2 数据库表

| 表名 | 说明 |
|------|------|
| `events` | 事件表 |
| `stages` | 阶段表 |
| `tags` | 标签表 |
| `event_tags` | 事件-标签关联表 |
| `inbox` | 站内信表 |
| `activity_logs` | 活动日志表（不可变） |
| `schema_version` | 数据库版本表 |
| `events_fts` | FTS5 全文搜索虚拟表 |

### 10.3 关键索引

- `events`：status, deadline, category, is_deleted, plan_start_date
- `stages`：event_id, status, plan_date, deadline, is_deleted
- `tags`：name
- `inbox`：type, is_read, is_deleted, created_at
- `activity_logs`：timestamp, operation, object_type, object_id

### 10.4 并发策略

C/S 架构下守护进程是唯一数据库访问者，无应用层并发冲突。SQLite 使用 WAL 模式，busy_timeout 5000ms。

---

## 十一、交互式 Shell

### 11.1 启动方式

```bash
# 无参数启动
./taskflow

# 进入交互式 Shell
taskflow> event list
taskflow> today
taskflow> exit
```

### 11.2 行为规范

| 场景 | 行为 |
|------|------|
| 空行 | 忽略，重新显示提示符 |
| Ctrl+C | 中断当前行输入，显示新提示符（不退出） |
| Ctrl+D | 等同于 `exit` |
| 命令出错 | 显示错误，继续等待输入 |
| EOF（管道输入结束） | 自动退出 |

> **注意：** 命令执行失败（包括连接失败）时，Shell 仅显示错误信息并继续等待下一条输入，不会因连续失败而退出。

### 11.3 命令历史

- 上下箭头切换历史命令
- 存储路径：`~/.astraxis/taskflow/history`
- 最大 1000 条，FIFO 淘汰
- 退出时写入文件，启动时加载

### 11.4 与单命令模式的区别

- 参数省略 `taskflow` 前缀
- 错误不退出 shell
- 执行完等待下一条命令

---

## 十二、数据导出

### 12.1 导出范围

| 范围 | 命令 |
|------|------|
| 单事件 | `export event <id>` |
| 多事件 | `export events [filters]` |
| 阶段 | `export stages <event_id>` |
| 聚合报告 | `export report [--from] [--to]` |
| 活动日志 | `export log [filters]` |
| 标签 | `export tags` |

### 12.2 导出格式

| 格式 | 支持范围 | 说明 |
|------|----------|------|
| Markdown（默认） | 全部 | 可读性强，适合归档 |
| JSON | 全部 | 结构化数据 |
| CSV | 除 report 外 | UTF-8 with BOM，Excel 可直接打开 |

### 12.3 聚合报告内容

`export report` 生成包含以下内容的聚合统计文档：

- 总事件数（按状态分组统计）
- 事件进度列表（每个事件的完成百分比、已完成/已跳过/总阶段数）

> **注意：** 当前版本的聚合报告为简化版，仅包含事件数按状态分组和进度数据。分类统计、四象限分布、延期分析等高级功能计划在后续版本中实现。

---

## 十三、安全注意事项

### 13.1 网络安全

- TCP 默认绑定 `127.0.0.1`，不允许外部访问
- 通过 API 修改 `http_host` 时，仅允许 localhost 地址（`127.0.0.1`、`localhost`、`::1`），其他地址被静默拒绝并记录警告日志
- UDS socket 权限为 0600，仅文件属主可连接
- CLI 优先通过 UDS 连接，UDS 失败时自动回退到 TCP localhost

### 13.2 数据安全

- 所有删除均为软删除，数据保留在数据库中
- 配置文件权限为 0600
- 数据目录权限为 0700
- 活动日志不可修改、不可删除

### 13.3 输入安全

- HTTP 请求体限制 1MB，防止 OOM 攻击
- FTS 搜索输入经过清理，防止 FTS5 语法注入
- 日期格式强制校验 YYYY-MM-DD
- SQL 查询使用参数化，防止 SQL 注入

### 13.4 进程安全

- 守护进程通过 quitCh 优雅退出，确保数据库正确关闭
- PID 文件用于检测已有进程，防止重复启动
- UDS 残留文件在启动时自动检测和清理

---

## 十四、开发与测试

### 14.1 编译

```bash
go build -o taskflow .
```

### 14.2 运行测试

```bash
# 全部测试
go test -v ./...

# 指定测试
go test -v -run TestCreateEvent

# 竞态检测
go test -race ./...

# 覆盖率
go test -cover ./...
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

### 14.3 静态分析

```bash
go vet ./...
```

### 14.4 测试文件

| 文件 | 测试内容 |
|------|----------|
| `models_test.go` | 状态机、校验、工具函数、优先级标记 |
| `scheduler_test.go` | 日历规则转换、时间别名转换、月最后一天 |
| `config_test.go` | 配置加载/保存、默认值、路径展开 |
| `store_test.go` | CRUD、状态转换、延期、软删除、标签、站内信 |
| `edge_test.go` | 边界条件、FTS 注入防护、级联删除、环检测 |

---

## 附录：错误码一览

### 资源不存在（404）

| 消息 |
|------|
| 事件 %d 不存在 |
| 阶段 %d 不存在 |
| 标签 %d 不存在 |
| 消息 %d 不存在 |
| 日志 %d 不存在 |

### 参数校验（400）

| 消息 |
|------|
| 事件名称不能为空 |
| 无效的分类: %s，可选值: work, study, exercise, life |
| 无效的类型: %s，可选值: once, recurring |
| 无效的状态: %s |
| 无效的计划开始日期格式，应为 YYYY-MM-DD |
| 无效的截止日期格式，应为 YYYY-MM-DD |
| 字段 %s 不可直接修改，请使用专用命令 |
| 跳转操作必须关联至少一个目标事件 |
| 跳转原因不能为空 |
| 跳转链过深（超过 50 层），请检查是否存在循环依赖 |
| 循环事件重新开放必须设置新的截止日期 |
| 新截止日期必须晚于当前截止日期 (%s) |
| 延期说明不能为空 |
| awaiting_completion 由系统自动触发，不可手动设置 |
| 只有 awaiting_completion 状态的事件可以重新开放 |
| 阶段只能从 pending 状态激活，当前状态: %s |
| 阶段已进入终态 %s，无法变更 |
| 事件无法从 %s 转换为 completed，请先等待系统标记为 awaiting_completion |
| 事件无法从 %s 转换为 abandoned |
| 目标事件 %d 不存在 |
| 时间别名 %s 未在配置中定义 |
| 标签名不允许包含逗号 |
| 标签名不能为空 |
| 未知配置项: %s |
| 完成阶段必须填写结局说明 |
| 跳过阶段必须填写结局说明 |
| 完成事件必须填写结局说明 |
| 放弃事件必须填写结局说明 |
| 跳转事件必须填写结局说明 |

### 状态冲突（409）

| 消息 |
|------|
| 事件无法从 %s 转换为 %s |
| 事件已进入终态 %s，无法变更 |
| 事件 %d 被其他事件跳转关联，无法删除 |
| 标签 %s 已存在 |
| 守护进程已在运行 (PID: %d) |

### 内部错误（500）

| 消息 |
|------|
| 保存配置失败 |

### 服务不可用（503）

| 消息 |
|------|
| 守护进程未运行 |

### 退出码

| 场景 | 退出码 |
|------|--------|
| 成功 | 0 |
| 业务错误 | 1 |
| 连接失败 | 2 |

---

## License

内部项目，暂无开源许可。
