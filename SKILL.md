# Skill: Go Project — Full Lifecycle (Install → Code → Test → Build)

> **通用技能文件**：适用于任何纯 Go 标准库 + 少量第三方依赖的项目。
> 覆盖从零开始的环境搭建、项目初始化、编码、测试、编译、代码审计全流程。

---

## 1. 环境安装

### 1.1 确认系统架构

```bash
uname -m    # x86_64 → amd64, aarch64 → arm64
uname -s    # Linux / Darwin
```

### 1.2 获取并安装 Go

```bash
# 获取最新版本号
VERSION=$(curl -s 'https://golang.google.cn/dl/?mode=json' | grep -o '"version":"go[^"]*"' | head -1 | cut -d'"' -f4)
PLATFORM="linux-amd64"  # 根据实际调整

# 下载安装
cd /tmp
curl -sL -o "${VERSION}.${PLATFORM}.tar.gz" \
  "https://golang.google.cn/dl/${VERSION}.${PLATFORM}.tar.gz"
sudo rm -rf /usr/local/go
sudo tar -C /usr/local -xzf "${VERSION}.${PLATFORM}.tar.gz"
rm -f "${VERSION}.${PLATFORM}.tar.gz"

# 配置 PATH（永久生效）
echo 'export PATH=/usr/local/go/bin:$PATH' >> ~/.bashrc
source ~/.bashrc

# 设置国内代理（中国大陆必须）
go env -w GOPROXY=https://goproxy.cn,direct
```

### 1.3 验证

```bash
go version     # go version go1.26.2 linux/amd64
go env GOPROXY # https://goproxy.cn,direct
```

---

## 2. 项目初始化

### 2.1 创建项目结构

```bash
mkdir -p myproject && cd myproject
go mod init <module-name>
```

### 2.2 标准项目结构

```
myproject/
├── go.mod
├── go.sum           # go mod tidy 自动生成
├── main.go          # 入口
├── models.go        # 数据模型
├── store.go         # 数据访问层
├── server.go        # HTTP 服务
├── config.go        # 配置管理
├── *_test.go        # 测试文件（每个源文件对应一个）
└── integration_test.go  # 集成测试
```

### 2.3 添加依赖

```bash
# 自动下载依赖并更新 go.sum
go mod tidy

# 手动添加特定依赖
go get github.com/urfave/cli/v2
go get modernc.org/sqlite
```

---

## 3. 编码规范

### 3.1 源文件组织

| 文件 | 职责 |
|------|------|
| `main.go` | 入口、CLI 定义、命令行参数解析 |
| `models.go` | 数据结构、枚举、状态机、校验函数、工具函数 |
| `config.go` | 配置加载/保存、默认值、路径管理 |
| `store.go` | 数据库操作、schema 定义、迁移、CRUD |
| `server.go` | HTTP 路由、handlers、中间件 |
| `scheduler.go` | 定时任务、调度引擎 |

### 3.2 错误处理模式

```go
// 定义应用错误类型
type AppError struct {
    Code    int    `json:"code"`
    Message string `json:"message"`
}

func (e *AppError) Error() string { return e.Message }

// 工厂函数
func ValidationErrorf(format string, args ...any) *AppError {
    return &AppError{Code: 400, Message: fmt.Sprintf(format, args...)}
}

func NotFoundf(format string, args ...any) *AppError {
    return &AppError{Code: 404, Message: fmt.Sprintf(format, args...)}
}
```

### 3.3 数据库 NULL 处理

```go
// 使用 sql.NullString 处理可空字段
func scanEvent(row interface{ Scan(dest ...any) error }) (*Event, error) {
    e := &Event{}
    var desc, deadline sql.NullString  // 可空字段
    err := row.Scan(&e.ID, &e.Name, &desc, &deadline, ...)
    if err != nil {
        return nil, err
    }
    e.Description = desc.String
    e.Deadline = deadline.String
    return e, nil
}
```

### 3.4 HTTP Handler 模式

```go
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
    var req CreateRequest
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        writeJSON(w, 400, apiError(400, "请求格式错误"))
        return
    }
    result, appErr := s.store.Create(req)
    if appErr != nil {
        writeJSON(w, appErr.Code, apiError(appErr.Code, appErr.Message))
        return
    }
    writeJSON(w, 201, apiOK(result))
}
```

---

## 4. 测试策略

### 4.1 测试文件组织

每个源文件对应一个测试文件：

| 源文件 | 测试文件 | 测试内容 |
|--------|----------|----------|
| `models.go` | `models_test.go` | 状态机、校验、工具函数 |
| `config.go` | `config_test.go` | 配置加载/保存、默认值 |
| `store.go` | `store_test.go` | 数据库 CRUD、业务逻辑 |
| `server.go` | `server_test.go` | HTTP handlers (httptest) |
| `scheduler.go` | `scheduler_test.go` | 调度逻辑、定时任务 |
| — | `integration_test.go` | 二进制端到端测试 |

### 4.2 测试辅助函数

```go
// Store 测试：使用临时目录隔离
func setupTestStore(t *testing.T) *Store {
    t.Helper()
    tmpDir := t.TempDir()
    os.Setenv("HOME", tmpDir)
    EnsureDir()
    store, err := NewStore()
    if err != nil {
        t.Fatalf("NewStore error: %v", err)
    }
    t.Cleanup(func() { store.Close() })
    return store
}

// Server 测试：使用 httptest
func setupTestServer(t *testing.T) (*Server, *Store) {
    t.Helper()
    store := setupTestStore(t)
    cfg := DefaultConfig()
    scheduler := NewScheduler(store, cfg)
    server := NewServer(store, cfg, scheduler)
    return server, store
}

func doReq(server *Server, method, path string, body any) *httptest.ResponseRecorder {
    var buf bytes.Buffer
    if body != nil {
        json.NewEncoder(&buf).Encode(body)
    }
    req := httptest.NewRequest(method, path, &buf)
    req.Header.Set("Content-Type", "application/json")
    w := httptest.NewRecorder()
    server.buildMux().ServeHTTP(w, req)
    return w
}
```

### 4.3 集成测试模式

```go
var cachedBin string

func buildBinary(t *testing.T) string {
    t.Helper()
    if cachedBin != "" {
        if _, err := os.Stat(cachedBin); err == nil {
            return cachedBin
        }
    }
    bin := filepath.Join(os.TempDir(), "test_bin")
    cmd := exec.Command("go", "build", "-o", bin, ".")
    if out, err := cmd.CombinedOutput(); err != nil {
        t.Fatalf("Build failed: %v\n%s", err, out)
    }
    cachedBin = bin
    return bin
}

func runBin(bin, home string, args ...string) (string, int) {
    cmd := exec.Command(bin, args...)
    cmd.Env = append(os.Environ(), "HOME="+home)
    done := make(chan struct{})
    var out []byte
    go func() {
        out, _ = cmd.CombinedOutput()
        close(done)
    }()
    select {
    case <-done:
        code := 0
        if cmd.ProcessState != nil {
            code = cmd.ProcessState.ExitCode()
        }
        return string(out), code
    case <-time.After(8 * time.Second):
        cmd.Process.Kill()
        return string(out), -1
    }
}
```

### 4.4 测试分类与命名

```go
// 单元测试：Test<函数名>
func TestPriorityMarker(t *testing.T) { ... }
func TestCanTransition(t *testing.T) { ... }

// 集成测试：TestBinary<功能>
func TestBinaryHelp(t *testing.T) { ... }
func TestBinaryEventList(t *testing.T) { ... }

// 边界测试：Test<函数名>EdgeCases
func TestDaysBetweenEdgeCases(t *testing.T) { ... }

// 表驱动测试
func TestCalendarRuleToCron(t *testing.T) {
    tests := []struct {
        rule string
        want string
    }{
        {"daily", "0 0 * * *"},
        {"weekdays", "0 0 * * 1-5"},
    }
    for _, tt := range tests {
        got := CalendarRuleToCron(tt.rule)
        if got != tt.want {
            t.Errorf("CalendarRuleToCron(%q) = %q, want %q", tt.rule, got, tt.want)
        }
    }
}
```

---

## 5. 编译与运行

### 5.1 本地编译

```bash
go build -o <output-name> .
```

### 5.2 交叉编译

```bash
GOOS=linux GOARCH=amd64 go build -o app-linux .
GOOS=darwin GOARCH=arm64 go build -o app-macos .
```

### 5.3 运行测试

```bash
# 全部测试
go test -v ./...

# 指定测试
go test -v -run TestCreateEvent

# 覆盖率
go test -cover ./...
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out

# 竞态检测
go test -race ./...

# 超时控制
go test -timeout 120s ./...
```

### 5.4 静态分析

```bash
go vet ./...           # 内置检查器
go build ./...         # 编译检查
```

---

## 6. 代码审计清单

### 6.1 规格符合性

- [ ] 所有 API 端点与规格文档一致
- [ ] 状态机转换规则完整覆盖
- [ ] 错误码和错误消息与规格匹配
- [ ] 默认值处理符合规格
- [ ] 软删除行为正确（查询不可见，详情返回 404）

### 6.2 逻辑正确性

- [ ] NULL 字段使用 `sql.NullString` / `sql.NullInt64` 处理
- [ ] 状态转换前检查终态
- [ ] 必填字段校验
- [ ] 循环引用检测（如跳转环检测）
- [ ] 默认值自动填充

### 6.3 代码质量

- [ ] 无未使用的导入和变量
- [ ] 无死代码（未调用的函数）
- [ ] 错误不被静默忽略（关键操作）
- [ ] 使用标准库替代自定义实现（如 `strings.Contains`）
- [ ] 数据库操作使用参数化查询（防 SQL 注入）

### 6.4 安全性

- [ ] 输入验证（长度、格式、范围）
- [ ] 软删除保护（跳转关联的事件不可删除）
- [ ] 文件权限（配置 0600，数据目录 0700）
- [ ] 网络监听限制（默认 127.0.0.1）

---

## 7. 常见问题

| 问题 | 解决 |
|------|------|
| `go: cannot find main module` | 运行 `go mod init <name>` |
| `cannot find module providing package` | 运行 `go mod tidy` |
| `dial tcp ... i/o timeout` | 设置 `go env -w GOPROXY=https://goproxy.cn,direct` |
| `converting NULL to string is unsupported` | 使用 `sql.NullString` 替代 `string` |
| `fmt.Fprintln arg list ends with redundant newline` | 拆分 `Fprintln(w, "text"); Fprintln(w)` |
| 测试中 `os.Setenv("HOME", ...)` 影响其他测试 | 使用 `t.TempDir()` + `t.Cleanup()` |
| 集成测试 daemon 启动超时 | 增加等待时间，使用轮询 + 超时模式 |

---

## 8. 完整流程速查

```bash
# 1. 安装 Go
curl -sL https://golang.google.cn/dl/go1.26.2.linux-amd64.tar.gz | sudo tar -C /usr/local -xzf-
echo 'export PATH=/usr/local/go/bin:$PATH' >> ~/.bashrc && source ~/.bashrc
go env -w GOPROXY=https://goproxy.cn,direct

# 2. 初始化项目
mkdir project && cd project && go mod init myproject

# 3. 编码（创建 .go 文件）

# 4. 添加依赖
go mod tidy

# 5. 静态检查
go vet ./...

# 6. 编译
go build -o app .

# 7. 测试
go test -v -race -cover ./...

# 8. 运行
./app --help
```
