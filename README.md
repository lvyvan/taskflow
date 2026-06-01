# TaskFlow · 个人事项管理工具

> 覆盖工作、学习、运动、生活等场景的全生命周期事项管理工具，强调执行推进与回顾。完全离线运行，无外部依赖。

---

## 目录

- [产品概述](#产品概述)
- [安装与运行](#安装与运行)
- [快速上手](#快速上手)
- [Web UI](#web-ui)
- [CLI 命令详解](#cli-命令详解)
- [交互式 Shell](#交互式-shell)
- [系统架构](#系统架构)
- [数据模型与状态机](#数据模型与状态机)
- [调度与提醒体系](#调度与提醒体系)
- [配置管理](#配置管理)
- [REST API](#rest-api)
- [数据存储](#数据存储)
- [数据导出与备份](#数据导出与备份)
- [开发指南](#开发指南)

---

## 产品概述

### 定位

个人事项全生命周期管理工具，覆盖工作、学习、运动、生活等场景，强调执行推进与回顾。**完全离线运行，无外部依赖**。

### 核心设计原则

| 原则 | 说明 |
|------|------|
| **阶段驱动** | "阶段"是执行的原子单位，事件由至少一个阶段构成 |
| **四象限决策** | "重要 × 紧急"二维矩阵辅助优先级判断 |
| **软提醒** | 所有提醒为站内消息，不强制打断 |
| **可追溯** | 所有数据变更记录活动日志 |
| **逻辑删除** | 所有删除均为软删除，数据保留在数据库中 |
| **自动化有限推进** | 系统可自动推进至中间态，终态必须用户手动确认 |

### 术语表

| 术语 | 定义 |
|------|------|
| **事件（Event）** | 用户关注的一件事情，拥有目标、分类、生命周期和多个阶段 |
| **阶段（Stage）** | 事件的执行单元，承载具体行动和提醒，是执行的原子单位 |
| **进展日志** | 阶段内的追加式格式化文本记录，非独立实体 |
| **站内信（Inbox）** | 系统生成的非侵入式通知消息，存储于数据库中 |
| **提醒（Reminder）** | 站内信的一种类型，由调度引擎在特定时间触发生成 |
| **软删除** | 数据标记为已删除（`is_deleted` + `deleted_at`），查询中不可见，但数据保留在数据库中 |

---

## 安装与运行

### 环境要求

- Go 1.22+
- Linux（amd64/arm64）或 macOS
- 无 CGO 依赖，无需安装 SQLite C 库

### 编译

```bash
git clone <repo-url> taskflow && cd taskflow
go mod tidy
go build -o taskflow ./cmd/taskflow/

# 交叉编译
GOOS=linux GOARCH=arm64 go build -o taskflow-linux-arm64 ./cmd/taskflow/
GOOS=darwin GOARCH=arm64 go build -o taskflow-macos-arm64 ./cmd/taskflow/
```

### 首次运行

```bash
./taskflow
```

首次运行时自动创建配置目录 `~/.astraxis/taskflow/` 和默认配置文件，并打印配置说明。

---

## 快速上手

### 创建事件

```bash
# 一次性事件
./taskflow event create --name "产品需求评审" --category work --type once \
  --plan-start 2025-01-10 --deadline 2025-01-20 --important --urgent

# 循环事件（每天执行）
./taskflow event create --name "晨间运动" --category exercise --type recurring \
  --calendar-rule daily --deadline 2025-12-31
```

### 管理阶段

```bash
# 创建阶段
./taskflow stage create 1 --name "需求收集" --plan-date 2025-01-10
./taskflow stage create 1 --name "方案设计" --plan-date 2025-01-12

# 完成阶段
./taskflow stage complete 1 --conclusion "需求文档已确认"

# 查看阶段列表
./taskflow stage list 1
```

### 查看待办

```bash
./taskflow today              # 今日待办
./taskflow event list         # 事件列表
./taskflow event list --status active  # 按状态过滤
./taskflow event list 产品需求          # 关键词搜索
```

### 事件生命周期

```bash
./taskflow event extend 1 --to 2025-01-25 --reason "等待客户反馈"  # 延期
./taskflow event complete 1 --conclusion "评审通过，已归档"         # 完成
./taskflow event abandon 1 --conclusion "需求变更，不再推进"        # 放弃
./taskflow event jump 1 --to 2,3 --reason "需求拆分" --conclusion "拆分推进"  # 跳转
```

---

## Web UI

TaskFlow 内置基于浏览器的 Web UI，通过 HTTP 提供完整的可视化管理界面。

### 访问方式

```bash
# 启动守护进程后，浏览器访问：
open http://127.0.0.1:19527

# 或通过 CLI 自动启动
./taskflow daemon start
```

Web UI 默认监听 `127.0.0.1:19527`，仅限本机访问。可通过配置修改端口或关闭：

```bash
./taskflow config set daemon.http_port 8080      # 修改端口
./taskflow config set daemon.http_enabled false   # 关闭 HTTP
```

### 页面功能

| 页面 | 路径 | 功能 |
|------|------|------|
| **今日待办** | `#/today` | 今日待办阶段卡片列表，逾期/截止统计，一键完成 |
| **事件列表** | `#/events` | 搜索/筛选/分页，卡片式渲染，点击进入详情 |
| **事件详情** | `#/events/:id` | 完整信息展示，编辑弹窗，阶段 CRUD，状态操作 |
| **四象限** | `#/quadrant` | 按重要/紧急分象限展示活跃事件 |
| **进度** | `#/progress` | 进行中事件进度条汇总，平均完成率 |
| **站内信** | `#/inbox` | 分页浏览，标记已读，全部已读/清空 |
| **标签** | `#/tags` | 标签 CRUD，颜色选择器 |
| **活动日志** | `#/logs` | 分页/操作类型筛选/对象类型筛选 |
| **设置** | `#/settings` | 用户/显示/服务配置，表单编辑 |

### 技术特性

- **纯原生 JS** — 无框架依赖，hash 路由 + 事件委托模式
- **嵌入式部署** — 所有 HTML/CSS/JS 资源通过 Go `//go:embed` 嵌入二进制文件
- **离线可用** — 无 CDN 依赖，无外部网络请求
- **SPA 架构** — 单页应用，前端通过 REST API 与后端通信
- **XSS 防护** — 所有用户输入通过 `escapeHtml()` 转义
- **响应式设计** — 支持桌面和移动端，移动端底部导航栏

### 界面截图

```
┌─────────────────────────────────────────────────────────┐
│  📅 今日待办  ✉️ 事件  📊 四象限  📈 进度  ⚙️ 设置     │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  ┌─────────────────────────────────────────────────┐   │
│  │ [!!] 产品需求评审                    #1          │   │
│  │ 评审材料准备                                      │   │
│  │ 截止: 2025-01-15  📝 工作                        │   │
│  │                              [✓ 完成]            │   │
│  └─────────────────────────────────────────────────┘   │
│                                                         │
│  ┌─────────────────────────────────────────────────┐   │
│  │ [!!] 学习 Rust 所有权机制             #2          │   │
│  │ 第3章练习                             逾期 1 天   │   │
│  │ 截止: 2025-01-14  📚 学习                        │   │
│  │                              [✓ 完成]            │   │
│  └─────────────────────────────────────────────────┘   │
│                                                         │
│  共 2 个待办 │ 逾期: 1 │ 今日截止: 1                   │
└─────────────────────────────────────────────────────────┘
```

### 事件详情页

```
┌─────────────────────────────────────────────────────────┐
│  ← 产品需求评审  ▶ active  #1                           │
├─────────────────────────────────────────────────────────┤
│                                                         │
│  [!!] 产品需求评审                              📝 工作 │
│                                                         │
│  类型: 一次性    计划开始: 2025-01-10                    │
│  截止日期: 2025-01-20    延期: 2 次                     │
│  创建: 2025-01-08                                        │
│                                                         │
│  product · Q1                                           │
│                                                         │
│  ┌─────────────────────────────────────────────────┐   │
│  │ 需邀请前端和后端负责人参加                        │   │
│  └─────────────────────────────────────────────────┘   │
│                                                         │
│  [编辑] [暂停] [完成] [延期] [放弃]                     │
│                                                         │
│  ─── 阶段 ───                              [+ 添加]    │
│  [██████████████░░░░░░░░] 67% (2/3)                     │
│                                                         │
│  ● completed  需求收集                    #1            │
│    计划: 2025-01-10  截止: 2025-01-12                   │
│    [编辑]                                                │
│                                                         │
│  ● completed  方案设计                    #2            │
│    计划: 2025-01-12  截止: 2025-01-15                   │
│    [编辑]                                                │
│                                                         │
│  ▶ active     评审会议                    #3            │
│    计划: 2025-01-16  截止: 2025-01-20                   │
│    [编辑] [完成] [跳过] [记录]                           │
└─────────────────────────────────────────────────────────┘
```

### 四象限页面

```
┌─────────────────────────────────────────────────────────┐
│  📊 四象限                                              │
├─────────────────────────┬───────────────────────────────┤
│  🔥 重要且紧急 (2)      │  📋 重要不紧急 (3)            │
│                         │                               │
│  ▶ 产品需求评审 #1      │  ◷ 学习 Rust #2               │
│  ▶ 服务器迁移   #5      │  ◷ 技术文档整理 #6            │
│                         │  ◷ 团队建设规划 #8            │
├─────────────────────────┼───────────────────────────────┤
│  ⏰ 紧急不重要 (1)      │  📌 不重要不紧急 (0)          │
│                         │                               │
│  ▶ 会议纪要     #3      │  无                           │
└─────────────────────────┴───────────────────────────────┘
```

---

## CLI 命令详解

### 运行模式

**单命令模式**（有参数）：
```bash
./taskflow event list --status active
./taskflow stage complete 1 --conclusion "done"
```

**交互式 Shell**（无参数）：
```bash
$ ./taskflow
taskflow> event list
taskflow> today
taskflow> exit
```

### 完整命令树

```
taskflow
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
│   ├── edit <id> [key=value...]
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
├── backup                          # 数据库备份与恢复
│   ├── export <path>               # 导出完整数据库备份
│   └── import <path>               # 从备份恢复（需先停止 daemon）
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

### event — 事件管理

#### `event list [keyword] [filters]`

列出或搜索事件。支持 FTS5 全文搜索和多维度过滤。

```bash
./taskflow event list                          # 列出所有事件
./taskflow event list 产品需求                  # 关键词搜索
./taskflow event list --status active           # 按状态过滤
./taskflow event list --category work           # 按分类过滤
./taskflow event list --tag product             # 按标签过滤
./taskflow event list --important               # 仅重要事件
./taskflow event list --urgent                  # 仅紧急事件
./taskflow event list --overdue 7d              # 超期 7 天以上
./taskflow event list 产品需求 --status active --important  # 组合过滤
```

**过滤器参数：**

| 参数 | 说明 |
|------|------|
| `--status <status>` | 按状态过滤 |
| `--category <category>` | 按分类过滤（work/study/exercise/life） |
| `--tag <tagname>` | 按标签名过滤（不区分大小写） |
| `--important` | 仅重要事件 |
| `--urgent` | 仅紧急事件 |
| `--overdue <duration>` | 超期时长（如 `1d`、`7d`、`30d`） |
| `--from <date>` / `--to <date>` | 创建时间范围 |
| `--deadline-from <date>` / `--deadline-to <date>` | 截止日期范围 |
| `--plan-from <date>` / `--plan-to <date>` | 计划开始日期范围 |

**默认排序：** 已超期优先 → 今日截止 → 四象限优先级 → 截止日期升序

**输出示例：**

```
  #1  [!!] ▶ active
  产品需求评审
  分类: work  截止: 2025-01-20  标签: product, Q1

  #2  [!-] ◷ awaiting_completion
  学习 Rust 所有权机制
  分类: study  截止: 2025-01-14  ⚠ 超期3天

  共 2 个事件 │ active: 1  awaiting: 1  │ 超期: 1
```

#### `event show <id>`

显示事件的完整详情，包括关联标签、阶段进度、延期记录、跳转信息等。

```bash
./taskflow event show 1
```

**输出示例：**

```
═══ Event #1: 产品需求评审 ═══

  状态:       ▶ active
  优先级:     [!!] 重要+紧急
  分类:       work
  类型:       once
  截止:       2025-01-20
  计划开始:   2025-01-10
  描述:       完成产品V2版本的需求评审工作
  备注:       需邀请前端和后端负责人参加
  标签:       product, Q1

  关联路径:
    · /home/user/projects/product/

  ─── 延期记录 ───
  次数: 2  原始截止: 2025-01-15
    · 【2025-01-12 10:30】等待客户反馈
    · 【2025-01-14 14:00】需求变更

  ─── 阶段进度 (3) ───
  [██████████████░░░░░░░░] 67% (2/3)

    ● completed  需求收集
      计划: 2025-01-10  截止: 2025-01-12
    ● completed  方案设计
      计划: 2025-01-12  截止: 2025-01-15
    ▶ active     评审会议
      计划: 2025-01-16  截止: 2025-01-20

  创建: 2025-01-08 09:00:00  更新: 2025-01-14 14:00:00
```

#### `event create [params]`

| 参数 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `--name` | ✅ | — | 事件标题 |
| `--desc` | — | — | 事件详细说明 |
| `--category` | — | `work` | 分类：work / study / exercise / life |
| `--type` | — | `once` | 类型：once（一次性）/ recurring（循环） |
| `--plan-start` | — | — | 计划开始日期（YYYY-MM-DD） |
| `--deadline` | — | 自动填充 | 截止日期（YYYY-MM-DD） |
| `--calendar-rule` | — | — | 日历规则（仅循环事件） |
| `--important` | — | false | 标记为重要 |
| `--urgent` | — | false | 标记为紧急 |
| `--tag` | — | — | 标签名（可多次指定） |
| `--note` | — | — | 自由备注 |

**自动行为：**
- 未提供 `--deadline` 时：一次性事件 +30 天，循环事件 +1 年
- 若 `plan-start` 已到达或未设置，事件自动进入 `active` 状态

#### `event edit <id> [key=value...]`

```bash
./taskflow event edit 1 name="新名称" category=study
```

**可修改字段：** `name`、`description`、`category`、`plan_start_date`、`deadline`、`calendar_rule`、`note`、`important`、`urgent`、`default_reminder`

#### `event extend <id> --to <date> --reason <text>`

延期事件截止日期。首次延期自动记录 `original_deadline`，`delay_count` 自动 +1。若事件处于 `awaiting_completion`，延期后自动恢复为 `active`。

#### `event jump <id> --to <ids> --reason <text> --conclusion <text>`

将事件标记为 `jumped`（终态），关联到一个或多个新事件。禁止跳转环（递归检测，深度上限 50 层）。

### stage — 阶段管理

#### `stage list <event_id>`

```bash
./taskflow stage list 1
```

**输出示例：**

```
═══ Event #1 的阶段: 产品需求评审 ═══

  [██████████████░░░░░░░░] 67% (2/3)

  #1  ● completed  需求收集
    计划: 2025-01-10  截止: 2025-01-12  日志: 3条

  #2  ● completed  方案设计
    计划: 2025-01-12  截止: 2025-01-15  日志: 5条

  #3  ▶ active     评审会议
    计划: 2025-01-16  截止: 2025-01-20  日志: 1条

  共 3 个阶段 │ completed: 2  active: 1
```

#### `stage create <event_id> [params]`

| 参数 | 必填 | 说明 |
|------|------|------|
| `--plan-date` | ✅ | 期望执行日期（YYYY-MM-DD） |
| `--name` | — | 阶段名称（未设置时自动生成序号名称） |
| `--desc` | — | 阶段详细说明 |
| `--deadline` | — | 阶段截止日期 |

#### `stage log <id> <text>`

追加进展日志到阶段。时间戳由系统自动填入，格式为 `【YYYY-MM-DD HH:MM:SS】内容`。

```bash
./taskflow stage log 1 "完成了数据库表结构设计"
```

### today — 今日待办

```bash
./taskflow today
```

**输出示例：**

```
═══ 今日视图: 2025-01-15 (Wed) ═══

  #5  [!!] ▶ active
  产品需求评审  (Event #1)
  阶段: 评审材料准备  截止: 2025-01-15

  #8  [!!] ▶ active
  学习 Rust 所有权机制  (Event #2)
  阶段: 第3章练习  截止: 2025-01-14  ⚠ 超期1天

  共 2 个 │ 待办: 2  │ 今日截止: 1  │ 超期: 1
```

### inbox — 站内信管理

```bash
./taskflow inbox list                # 全部
./taskflow inbox list --type reminder # 按类型
./taskflow inbox list --unread       # 仅未读
./taskflow inbox read 1              # 标记已读
./taskflow inbox read-all            # 全部标记已读
./taskflow inbox clear 1             # 清除单条
./taskflow inbox clear-all           # 清除全部
```

**站内信类型：** `reminder`（提醒）、`suggestion`（建议）、`overdue`（超期）、`error`（配置错误）

### tag — 标签管理

```bash
./taskflow tag list
./taskflow tag show 1
./taskflow tag create product --desc "产品相关" --color "#FF5733"
./taskflow tag edit 1 name=new-name color=#00FF00
./taskflow tag delete 1
```

### log — 活动日志

```bash
./taskflow log list
./taskflow log list --operation create
./taskflow log list --object-type event
./taskflow log list --object-id 1
./taskflow log show 1
```

### backup — 数据库备份与恢复

```bash
# 导出完整数据库备份（VACUUM INTO，独立文件无 WAL 依赖）
./taskflow backup export ~/backups/taskflow_2025-01-15.db

# 从备份恢复（需先停止 daemon）
./taskflow daemon stop
./taskflow backup import ~/backups/taskflow_2025-01-15.db
./taskflow daemon start
```

**导入流程：**
1. 验证文件为合法 SQLite 文件（文件头检查）
2. 执行 `PRAGMA integrity_check` 验证数据完整性
3. 检查 daemon 是否在运行（需先停止）
4. 自动备份当前数据库为 `data.db.bak`
5. 替换数据库文件并清理 WAL/SHM 残留
6. 若导入失败，自动恢复备份

### config — 配置管理

```bash
./taskflow config show
./taskflow config set user.name "张三"
./taskflow config set daemon.log_level debug
./taskflow config set daemon.http_port 8080
./taskflow config set display.no_color true
./taskflow config set time_aliases.lunch 12:00
./taskflow config reset --confirm
```

### daemon — 守护进程管理

```bash
./taskflow daemon run      # 前台运行（调试、systemd）
./taskflow daemon start    # 后台启动
./taskflow daemon stop     # 停止
./taskflow daemon status   # 查看状态
```

**输出示例：**

```
═══ Daemon Status ═══

  状态:     ▶ running
  PID:      12345

  监听:
    UDS: ~/.astraxis/taskflow/taskflow.sock
    TCP: 127.0.0.1:19527
```

---

## 交互式 Shell

```bash
# 无参数启动
./taskflow

taskflow> event list
taskflow> today
taskflow> exit
```

| 场景 | 行为 |
|------|------|
| 空行 | 忽略，重新显示提示符 |
| Ctrl+C | 中断当前行输入，显示新提示符（不退出） |
| Ctrl+D | 等同于 `exit` |
| 命令出错 | 显示错误，继续等待输入 |
| 上下箭头 | 浏览命令历史（最多 1000 条） |

---

## 系统架构

### 组件

| 组件 | 角色 |
|------|------|
| **守护进程** | 应用服务器 + 调度器。唯一数据库连接持有者，提供 REST API，运行调度引擎 |
| **CLI** | HTTP 客户端 + 终端渲染器。解析命令 → 通过 UDS 发送 HTTP 请求 → 格式化终端输出 |
| **Web UI** | 浏览器客户端。纯原生 JS SPA，通过 REST API 与后端通信 |

### 通信机制

| 传输通道 | 用途 | 监听地址 |
|----------|------|----------|
| **UDS**（HTTP over Unix Socket） | CLI 通信 | `~/.astraxis/taskflow/taskflow.sock` |
| **TCP localhost**（HTTP over TCP） | Web UI 通信 | `127.0.0.1:19527`（可配置、可关闭） |

CLI 执行任何命令时，若守护进程未运行，会自动拉起（轮询 `/health` 直到就绪，超时 5 秒）。

**UDS/TCP 自动回退：** CLI 优先通过 UDS 连接守护进程。若 UDS 连接失败，自动回退到 TCP `127.0.0.1:19527`。

### 架构图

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

### 数据流

```
用户输入 CLI 命令
    ↓
cli/root.go: PersistentPreRunE → ensureDaemon() → 注入 APIClient
    ↓
cli/event.go: 解析参数 → 调用 client.Get/Post/Patch/Delete
    ↓
client/client.go: doRequest() → UDS 优先, TCP 回退
    ↓
server/server.go: buildMux() 路由分发 → handler_xxx.go
    ↓
store/xxx_store.go: SQL 查询 → SQLite (WAL 模式)
    ↓
返回 APIResponse {code, message, data}
    ↓
cli/event.go: 解析响应 → 调用 render.EventList/EventDetail
    ↓
render/event_render.go: fmt.Fprintf 输出到终端
```

### Web UI 数据流

```
浏览器访问 http://127.0.0.1:19527
    ↓
web/handler.go: 静态文件服务 + SPA fallback
    ↓
index.html: 加载 api.js / app.js / pages.js
    ↓
app.js: hash 路由 → pages.xxx.render() + pages.xxx.bind()
    ↓
api.js: fetch('/api/...') → REST API
    ↓
server/handler_xxx.go → store/xxx_store.go → SQLite
    ↓
pages.js: 渲染 HTML → DOM 更新
```

### 包依赖关系

```
cmd/taskflow/main.go
    └── cli
            ├── client      (HTTP 通信)
            ├── config      (配置读取)
            └── cli/render  (展示渲染)

server
    ├── store
    ├── config
    ├── scheduler
    └── web              (Web UI 静态文件服务)

scheduler
    ├── store
    └── config

store
    └── model

model
    └── (无外部依赖，纯数据+逻辑)

web
    └── (embed 静态文件，无外部依赖)
```

---

## 数据模型与状态机

### 事件状态机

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

### 阶段状态机

```
  generate ──► pending ──► active ──► completed (conclusion_notes 必填)
                  │          │
                  │          └──► skipped (conclusion_notes 必填)
                  └──► skipped (conclusion_notes 必填)
```

**终态：** `completed`、`skipped` — 不可恢复。

### 自动状态推进

| 条件 | 操作 | 目标 |
|------|------|------|
| 事件 plan_start_date 到达 | 推进 | `pending → active` |
| 阶段 plan_date 到达 | 推进 | `pending → active` |
| 一次性事件所有非跳过阶段完成 | 标记+通知 | `active → awaiting_completion` |
| 事件 deadline 到达且有阶段 | 标记+通知 | `active → awaiting_completion` |
| 循环事件上一阶段完成/跳过 | 生成下一阶段 | 按日历规则创建新 `pending` 阶段 |

### 一次性事件 vs 循环事件

| 维度 | 一次性事件 | 循环事件 |
|------|-----------|---------|
| 阶段创建 | 手动 | 懒生成：按日历规则自动创建 |
| 截止日期 | 事件级，可延期 | 系列终止日期，可延期 |
| `awaiting_completion` 触发 | 所有阶段完成 或 deadline 到 | 仅 deadline 到 |
| `reopen` | 直接恢复 | 必须提供新 deadline |
| 暂停效果 | 暂停执行 | 暂停期间不生成新阶段 |

### 四象限

| 象限 | 标记 | 含义 |
|------|------|------|
| 重要 + 紧急 | `[!!]` | 最高优先级 |
| 重要 + 不紧急 | `[!-]` | 需规划推进 |
| 不重要 + 紧急 | `[-!]` | 可委托或快速处理 |
| 不重要 + 不紧急 | `[-]` | 低优先级 |

---

## 调度与提醒体系

### 预定义调度动作

| 标识 | 说明 | 默认绑定 |
|------|------|----------|
| `morning_reminder` | 今日待办清单，高亮紧急重要和超期项 | work_start (09:00) |
| `evening_review` | 当日工作回顾报告 | work_end (16:30) |
| `deadline_warning` | 未来 24 小时内到期的阶段/事件 | work_start (09:00) |
| `weekly_review` | 本周完成情况汇总 | 未默认绑定 |
| `inbox_digest` | 未读站内信数量和摘要 | work_end (16:30) |
| `overdue_check` | 所有超期未完成的阶段/事件 | work_start (09:00) |

### 截止日期检查器

每分钟运行一次，自动执行：

1. **阶段激活：** `plan_date <= 今天` 的 pending 阶段 → active
2. **事件激活：** `plan_start_date <= 今天` 的 pending 事件 → active
3. **自动完成标记：** 一次性事件所有阶段完成 → awaiting_completion
4. **截止标记：** deadline 到达且有阶段 → awaiting_completion

### 站内信去重

调度器在创建站内信前检查今天是否已为同一事件/阶段创建过同类型消息（`HasToday` 方法），避免重复通知。

### 提醒配置层级

```
stage.reminder > event.default_reminder > global reminder_defaults
```

| 类型 | 说明 |
|------|------|
| `silent` | 不提醒 |
| `on_plan_date` | plan_date 当天由早间提醒一并展示 |
| `deadline` | 截止前提醒（提前量可配置） |
| `daily` | 每日早间提醒中始终展示 |

---

## 配置管理

### 配置文件

- **格式**：JSON
- **路径**：`~/.astraxis/taskflow/taskflow_config.json`
- **权限**：0600（仅文件属主可读写）

### 完整配置结构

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

### 配置项说明

| 路径 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `user.name` | string | `default_user` | 操作者标识（记录在活动日志中） |
| `time_aliases.*` | object | `work_start:09:00, work_end:16:30` | 时间别名映射 |
| `reminder_defaults.type` | string | `on_plan_date` | 默认提醒类型 |
| `reminder_defaults.deadline_advance` | string | `1d` | 截止前提醒提前量 |
| `daemon.socket_path` | string | `~/.astraxis/taskflow/taskflow.sock` | UDS 路径 |
| `daemon.http_enabled` | bool | `true` | 启用 TCP 监听 |
| `daemon.http_host` | string | `127.0.0.1` | TCP 绑定地址（仅允许 localhost） |
| `daemon.http_port` | int | `19527` | TCP 端口 |
| `daemon.log_level` | string | `info` | `debug` / `info` / `warn` / `error` |
| `display.no_color` | bool | `false` | 禁用 ANSI 颜色 |
| `display.date_format` | string | `YYYY-MM-DD` | 日期格式 |

### 日历规则

循环事件的日历规则支持预设枚举和标准 cron 表达式：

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

### 自定义动作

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

### 优先级

```
命令行参数 > 配置文件 > 内置默认值
```

---

## REST API

### 通用规范

**请求格式：** JSON（`Content-Type: application/json`）

**响应格式：**

```json
{ "code": 0, "message": "操作成功", "data": { ... } }
{ "code": 400, "message": "事件名称不能为空", "data": null }
```

**错误码：** `code` 复用 HTTP 状态码语义（0=成功, 400=参数错误, 404=不存在, 409=冲突, 500=内部错误, 503=不可用）

### 端点清单（44 个）

#### 事件

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/events?q=&status=&category=&tag=&important=&urgent=&overdue=&from=&to=&deadline_from=&deadline_to=&plan_from=&plan_to=` | 事件列表/搜索 |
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
| `GET` | `/api/events/:id/tags` | 获取事件关联标签 |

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

#### 备份

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/backup/export` | 导出完整数据库备份（VACUUM INTO） |

#### 标签、站内信、活动日志、配置、导出、仪表盘

参见上方完整命令树，每个 CLI 命令对应一个 REST API 端点。

---

## 数据存储

### 存储位置

```
~/.astraxis/taskflow/
├── taskflow_config.json        # 配置文件
├── taskflow.sock               # UDS socket（运行时）
├── taskflow.pid                # PID 文件（运行时）
├── history                     # 交互式 shell 命令历史
└── data/
    ├── data.db                 # SQLite 主数据库
    ├── data.db-wal             # WAL 文件（运行时，SQLite 自动管理）
    ├── data.db-shm             # 共享内存文件（运行时，SQLite 自动管理）
    └── data.db.bak             # 导入前自动备份（仅在执行 backup import 时生成）
```

### 数据库表

| 表名 | 说明 |
|------|------|
| `events` | 事件表（24 列） |
| `stages` | 阶段表（16 列，FK → events） |
| `tags` | 标签表（7 列） |
| `event_tags` | 事件-标签关联表（复合主键） |
| `inbox` | 站内信表（9 列） |
| `activity_logs` | 活动日志表（7 列，不可变） |
| `schema_version` | 数据库版本表 |
| `events_fts` | FTS5 全文搜索虚拟表 |

### 关键索引

- `events`：status, deadline, category, is_deleted, plan_start_date
- `stages`：event_id, status, plan_date, deadline, is_deleted
- `tags`：name
- `inbox`：type, is_read, is_deleted, created_at
- `activity_logs`：timestamp, operation, object_type, object_id

**复合索引（调度器优化）：**

- `idx_stages_pending_plan`：`stages(is_deleted, status, plan_date)` — 加速截止日期检查中的阶段激活查询
- `idx_events_active_deadline`：`events(is_deleted, status, deadline)` — 加速活跃事件的截止日期查询

### 并发策略

C/S 架构下守护进程是唯一数据库访问者，无应用层并发冲突。SQLite 使用 WAL 模式，busy_timeout 5000ms。

---

## 数据导出与备份

### CSV/JSON/Markdown 导出

导出部分数据用于分享、Excel 查看等场景：

```bash
./taskflow export event 1 --format md       # 导出单个事件
./taskflow export events --status active    # 导出事件列表
./taskflow export stages 1 --format json    # 导出阶段
./taskflow export report --from 2025-01-01  # 导出报告
./taskflow export log --format csv          # 导出活动日志
./taskflow export tags --format json        # 导出标签
```

| 格式 | 说明 | 支持范围 |
|------|------|----------|
| `md`（默认） | Markdown | 全部 |
| `json` | 结构化数据 | 全部 |
| `csv` | UTF-8 with BOM | 除 report 外 |

### 完整数据库备份

使用 `VACUUM INTO` 生成独立的 SQLite 数据库文件，保留所有表、索引、触发器和数据完整性：

```bash
# 导出备份
./taskflow backup export ~/backups/taskflow_$(date +%Y%m%d).db

# 恢复备份
./taskflow daemon stop
./taskflow backup import ~/backups/taskflow_20250115.db
./taskflow daemon start
```

| 方式 | CSV/Markdown 导出 | 数据库备份 |
|------|-------------------|-----------|
| 数据完整性 | 部分（4 种实体） | 完整（所有表+索引+FTS） |
| 格式 | CSV/JSON/Markdown | SQLite .db |
| 可恢复性 | 不可直接恢复 | 直接恢复 |
| 用途 | 分享、Excel 查看 | 备份、迁移、灾难恢复 |

---

## 开发指南

### 编译与测试

```bash
go build -o taskflow ./cmd/taskflow/    # 编译
go vet ./...                            # 静态分析
go test -v ./...                        # 全部测试
go test -v -run TestCreateEvent         # 指定测试
go test -race ./...                     # 竞态检测
go test -cover ./...                    # 覆盖率
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

**测试覆盖：**

| 测试文件 | 测试数 | 覆盖内容 |
|---------|--------|---------|
| `model/transition_test.go` | 4 | 状态机全矩阵、终态锁定 |
| `model/util_test.go` | 10 | 优先级、日期差、FTS 清洗、验证函数 |
| `store/event_store_test.go` | 28 | CRUD、状态转换、跳转环检测、延期、重开 |
| `store/stage_store_test.go` | 14 | CRUD、自动进度推进、跳过、激活 |
| `store/inbox_store_test.go` | 13 | CRUD、HasToday 去重、过滤 |
| `web/handler_test.go` | 4 | 静态文件服务、SPA fallback |

共 **73 个测试用例**，覆盖 model 层状态机、store 层核心业务逻辑和 web 静态文件服务。

### 项目结构概览

| 包 | 职责 | 源文件 | 测试文件 |
|---|------|--------|---------|
| `model` | 数据模型、状态机、校验 | 9 | 2 |
| `config` | 配置加载/保存、路径管理 | 3 | — |
| `store` | SQLite 数据访问层 | 8 | 4 |
| `server` | HTTP API 服务器（44 个端点） | 11 | — |
| `scheduler` | 定时调度引擎 | 4 | — |
| `client` | HTTP 客户端（UDS+TCP 回退） | 2 | — |
| `cli` | Cobra 命令定义 | 13 | — |
| `cli/render` | 终端渲染（竖版卡片布局） | 10 | — |
| `web` | Web UI 静态文件服务（嵌入式） | 3 | 1 |

### Web UI 技术栈

| 组件 | 技术 | 说明 |
|------|------|------|
| 路由 | hash 路由 (`#/path`) | 纯原生 JS，无框架 |
| 渲染 | 字符串模板 + innerHTML | 每个页面模块提供 `render()` 和 `bind()` |
| 事件处理 | 事件委托 (`data-action`) | 集中在 `#content` 和 `#modal-root` |
| API 通信 | fetch + async/await | 封装在 `api.js`，覆盖全部 44 个端点 |
| 样式 | Open Props + 自定义 CSS | 设计令牌库，本地嵌入 |
| 安全 | escapeHtml (regex) | 转义 `& < > " '` 五个字符 |

### 关键设计决策

1. **竖版卡片布局** — 不使用表格/tabwriter，纯 `fmt.Fprintf` 逐行输出，避免 CJK 宽度和 ANSI 转义的对齐问题
2. **UDS 优先 + TCP 回退** — CLI 先尝试 Unix Socket，失败后自动回退到 TCP
3. **站内信去重** — 调度器创建消息前通过 `HasToday()` 检查是否已发送
4. **软删除** — 所有删除操作设置 `is_deleted=1` + `deleted_at`，数据不物理删除
5. **活动日志不可变** — 所有数据变更记录到 `activity_logs`，只追加不修改
6. **嵌入式 Web UI** — 所有前端资源通过 `//go:embed` 嵌入 Go 二进制，零外部依赖
7. **SPA fallback** — 非 API/静态路径均返回 `index.html`，支持前端路由

---

## License

内部项目，暂无开源许可。
