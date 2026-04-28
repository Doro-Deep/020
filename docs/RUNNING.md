# 分布式文件分片上传存储系统 - 本地运行教程

## 一、环境准备

### 1.1 安装Go环境

本系统需要 Go 1.21 或更高版本。

**Windows 安装:**
1. 访问 https://go.dev/dl/ 下载 Windows 版本的 Go 安装包
2. 运行安装程序，默认安装到 `C:\Go`
3. 安装完成后，打开新的命令行窗口验证安装：

```powershell
go version
```

如果显示类似 `go version go1.21.0 windows/amd64` 的输出，说明安装成功。

**配置 GOPATH (可选):**
```powershell
# 查看当前GOPATH
go env GOPATH

# 如果需要修改，可以设置环境变量
setx GOPATH "D:\go"
```

### 1.2 安装Git (可选)

如果需要使用版本控制，安装 Git：
1. 访问 https://git-scm.com/download/win 下载
2. 运行安装程序，保持默认选项即可

---

## 二、获取项目代码

### 2.1 创建项目目录

```powershell
# 创建项目目录
mkdir D:\ai_code\020
cd D:\ai_code\020
```

### 2.2 初始化Go模块 (如果使用现有代码)

项目已包含 `go.mod` 文件，无需重新初始化。如果是新项目：

```powershell
go mod init distributed-file-storage
```

---

## 三、安装依赖

### 3.1 下载依赖包

在项目根目录下执行：

```powershell
go mod tidy
```

这会自动下载 `go.mod` 中指定的所有依赖包。

### 3.2 依赖说明

项目使用的主要依赖：

| 依赖包 | 版本 | 用途 |
|--------|------|------|
| gin-gonic/gin | v1.9.1 | HTTP Web框架 |
| google/uuid | v1.5.0 | UUID生成 |
| robfig/cron/v3 | v3.0.1 | 定时任务 |
| spf13/viper | v1.18.2 | 配置管理 |
| gorm.io/gorm | v1.25.5 | ORM框架 |
| gorm.io/driver/sqlite | v1.5.4 | SQLite驱动 |
| golang-jwt/jwt/v4 | - | JWT认证 |

### 3.3 手动安装依赖 (如果go mod tidy失败)

```powershell
# 手动安装各个依赖
go get github.com/gin-gonic/gin@v1.9.1
go get github.com/google/uuid@v1.5.0
go get github.com/robfig/cron/v3@v3.0.1
go get github.com/spf13/viper@v1.18.2
go get gorm.io/gorm@v1.25.5
go get gorm.io/driver/sqlite@v1.5.4
go get github.com/golang-jwt/jwt/v4@latest
go get golang.org/x/crypto@latest
go get golang.org/x/time@latest
```

---

## 四、配置说明

### 4.1 配置文件位置

配置文件位于 `configs/config.yaml`，项目会自动查找以下位置的配置文件：
1. 当前目录 `./config.yaml`
2. 配置目录 `./configs/config.yaml`
3. 系统目录 `/etc/distributed-storage/config.yaml`

也可以通过命令行参数指定：
```powershell
go run cmd/server/main.go -config=./configs/config.yaml
```

### 4.2 主要配置项说明

```yaml
# 服务器配置
server:
  host: "0.0.0.0"      # 监听地址，0.0.0.0表示监听所有网卡
  port: 8080             # 监听端口
  read_timeout: "30s"    # 读取超时
  write_timeout: "30s"   # 写入超时
  max_body_size: 104857600  # 最大请求体大小 100MB

# 存储配置
storage:
  base_path: "./data"        # 基础存储目录
  chunk_path: "./data/chunks" # 分片存储目录
  file_path: "./data/files"   # 文件存储目录
  temp_path: "./data/temp"    # 临时文件目录
  chunk_size: 5242880         # 分片大小 5MB
  max_concurrent_chunks: 5     # 最大并发上传分片数

# 数据库配置
database:
  type: "sqlite"              # 数据库类型，支持 sqlite、mysql
  dsn: "./data/storage.db"    # SQLite数据库文件路径
  # MySQL配置示例:
  # type: "mysql"
  # dsn: "user:password@tcp(127.0.0.1:3306)/dbname?charset=utf8mb4&parseTime=True&loc=Local"

# 权限配置
auth:
  jwt_secret: "your-secret-key-change-in-production-please"  # JWT密钥，生产环境必须修改
  token_expire: "24h"          # Token过期时间
  admin_password: "admin123"   # 默认管理员密码

# 生命周期管理
lifecycle:
  enable_cleanup: true          # 是否启用自动清理
  cleanup_cron: "0 3 * * *"     # 清理任务执行时间（每天凌晨3点）
  temp_file_expire: "24h"       # 临时文件过期时间
  chunk_expire: "168h"          # 上传中断的分片过期时间（7天）

# 限速配置
rate_limit:
  enable_upload_limit: false     # 是否启用上传限速
  enable_download_limit: false   # 是否启用下载限速
  upload_speed_limit: 0          # 上传速度限制（字节/秒），0表示不限制
  download_speed_limit: 0        # 下载速度限制（字节/秒）
  burst_limit: 10485760          # 突发流量限制 10MB
```

### 4.3 生产环境配置建议

**重要：生产环境必须修改以下配置：**

1. **JWT密钥**
```yaml
auth:
  jwt_secret: "your-very-long-and-random-secret-key-here-at-least-32-characters"
```

2. **管理员密码**
```yaml
auth:
  admin_password: "your-strong-password-here"
```

3. **使用MySQL数据库**
```yaml
database:
  type: "mysql"
  dsn: "username:password@tcp(localhost:3306)/file_storage?charset=utf8mb4&parseTime=True&loc=Local"
```

---

## 五、运行项目

### 5.1 开发模式运行

```powershell
# 进入项目目录
cd D:\ai_code\020

# 直接运行
go run cmd/server/main.go
```

### 5.2 编译运行

```powershell
# 编译为可执行文件
go build -o server.exe cmd/server/main.go

# 运行
.\server.exe

# 指定配置文件运行
.\server.exe -config=.\configs\config.yaml
```

### 5.3 预期输出

启动成功后，控制台会显示类似以下内容：

```
2026/04/28 10:00:00 Starting Distributed File Storage System...
2026/04/28 10:00:00 Config initialized successfully
2026/04/28 10:00:00 Database initialized successfully
2026/04/28 10:00:00 Default admin user created (username: admin, password: admin123)
2026/04/28 10:00:00 Lifecycle service started with cron: 0 3 * * *
2026/04/28 10:00:00 Server is running on http://0.0.0.0:8080
2026/04/28 10:00:00 Distributed File Storage System started successfully!
2026/04/28 10:00:00 Default admin user: admin / admin123
```

### 5.4 验证服务是否正常

打开浏览器访问：
```
http://localhost:8080/health
```

正常返回：
```json
{
  "code": 200,
  "status": "ok",
  "version": "1.0.0"
}
```

---

## 六、API 使用示例

### 6.1 使用 curl 测试 API

**Windows PowerShell 注意：** PowerShell 中使用 curl 需要注意转义，推荐使用 Invoke-WebRequest 或 Postman。

### 6.2 用户认证

#### 1. 登录获取 Token

**请求:**
```powershell
# 使用 PowerShell
$body = @{
    username = "admin"
    password = "admin123"
} | ConvertTo-Json

Invoke-WebRequest -Uri "http://localhost:8080/api/auth/login" -Method POST -Body $body -ContentType "application/json"
```

**响应:**
```json
{
  "code": 200,
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIs...",
    "user": {
      "id": 1,
      "username": "admin",
      "role": "admin",
      "is_active": true
    }
  },
  "message": "登录成功"
}
```

#### 2. 用户注册

**请求:**
```powershell
$body = @{
    username = "testuser"
    password = "test123456"
    email = "test@example.com"
} | ConvertTo-Json

Invoke-WebRequest -Uri "http://localhost:8080/api/auth/register" -Method POST -Body $body -ContentType "application/json"
```

### 6.3 文件上传流程

文件上传分为三个步骤：
1. 初始化上传（获取 file_uuid 和 session_id）
2. 上传分片（可并发上传）
3. 完成上传（合并分片并校验）

#### 步骤1: 初始化上传

**请求:**
```powershell
$token = "your_jwt_token_here"

$body = @{
    file_name = "large_file.zip"
    file_size = 15728640  # 15MB
    file_hash = ""         # 可选，文件完整哈希用于去重
    expire_hours = 168     # 可选，过期时间（小时）
} | ConvertTo-Json

$headers = @{
    "Authorization" = "Bearer $token"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/init" -Method POST -Body $body -ContentType "application/json" -Headers $headers
```

**响应:**
```json
{
  "code": 200,
  "data": {
    "file_uuid": "550e8400-e29b-41d4-a716-446655440000",
    "session_id": "123e4567-e89b-12d3-a456-426614174000",
    "total_chunks": 3,
    "chunk_size": 5242880,
    "is_duplicate": false,
    "uploaded_chunks": 0
  },
  "message": "上传初始化成功"
}
```

#### 步骤2: 上传分片

假设有一个15MB的文件，会被分成3个分片（每个5MB）。

**上传第一个分片:**
```powershell
$headers = @{
    "Authorization" = "Bearer $token"
}

$form = @{
    file_uuid = "550e8400-e29b-41d4-a716-446655440000"
    chunk_index = "0"
    chunk_data = Get-Item -Path "C:\path\to\chunk_0.part"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/chunk" -Method POST -Form $form -Headers $headers
```

**使用 session_id 上传（支持断点续传）:**
```powershell
$form = @{
    session_id = "123e4567-e89b-12d3-a456-426614174000"
    chunk_index = "1"
    chunk_data = Get-Item -Path "C:\path\to\chunk_1.part"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/chunk" -Method POST -Form $form -Headers $headers
```

#### 步骤3: 完成上传

所有分片上传完成后，调用此接口合并分片。

**请求:**
```powershell
$form = @{
    file_uuid = "550e8400-e29b-41d4-a716-446655440000"
}

# 或使用 session_id
$form = @{
    session_id = "123e4567-e89b-12d3-a456-426614174000"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/complete" -Method POST -Form $form -Headers $headers
```

**响应:**
```json
{
  "code": 200,
  "data": {
    "file_uuid": "550e8400-e29b-41d4-a716-446655440000",
    "file_name": "large_file.zip",
    "file_size": 15728640,
    "file_hash": "a1b2c3d4e5f6...",
    "status": "completed",
    "download_url": "/api/files/download/550e8400-e29b-41d4-a716-446655440000"
  },
  "message": "文件上传完成"
}
```

### 6.4 断点续传

如果上传中断，可以使用 session_id 恢复上传。

#### 1. 查询上传进度

```powershell
$headers = @{
    "Authorization" = "Bearer $token"
}

# 使用 session_id 查询
Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/progress?session_id=123e4567-e89b-12d3-a456-426614174000" -Method GET -Headers $headers

# 或使用 file_uuid 查询
Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/progress?file_uuid=550e8400-e29b-41d4-a716-446655440000" -Method GET -Headers $headers
```

#### 2. 恢复上传

```powershell
# 查询需要重传的分片
Invoke-WebRequest -Uri "http://localhost:8080/api/files/upload/resume?session_id=123e4567-e89b-12d3-a456-426614174000" -Method GET -Headers $headers
```

**响应:**
```json
{
  "code": 200,
  "data": {
    "session_id": "123e4567-e89b-12d3-a456-426614174000",
    "uploaded_chunks": 2,
    "missing_chunks": 1,
    "uploaded_indices": [0, 1],
    "missing_indices": [2]
  },
  "message": "可以继续上传"
}
```

根据 `missing_indices` 只上传缺失的分片即可。

### 6.5 文件下载

#### 1. 私有文件下载（需要登录）

```powershell
$headers = @{
    "Authorization" = "Bearer $token"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/download/550e8400-e29b-41d4-a716-446655440000" -Method GET -Headers $headers -OutFile "downloaded_file.zip"
```

#### 2. 公开文件下载（无需登录）

如果文件被设置为公开，可以直接下载：

```powershell
Invoke-WebRequest -Uri "http://localhost:8080/api/files/download/550e8400-e29b-41d4-a716-446655440000" -Method GET -OutFile "downloaded_file.zip"
```

#### 3. 断点下载（HTTP Range）

支持 HTTP Range 请求，可以实现断点下载：

```powershell
# 只下载文件的前1000字节
$headers = @{
    "Range" = "bytes=0-999"
    "Authorization" = "Bearer $token"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/files/download/550e8400-e29b-41d4-a716-446655440000" -Method GET -Headers $headers -OutFile "partial_file.bin"
```

### 6.6 文件管理

#### 1. 获取文件列表

```powershell
$headers = @{
    "Authorization" = "Bearer $token"
}

# 获取第1页，每页20条
Invoke-WebRequest -Uri "http://localhost:8080/api/files?page=1&page_size=20" -Method GET -Headers $headers
```

#### 2. 设置文件公开/私有

```powershell
$body = @{
    is_public = $true
} | ConvertTo-Json

Invoke-WebRequest -Uri "http://localhost:8080/api/files/550e8400-e29b-41d4-a716-446655440000/public" -Method PUT -Body $body -ContentType "application/json" -Headers $headers
```

#### 3. 删除文件

```powershell
Invoke-WebRequest -Uri "http://localhost:8080/api/files/550e8400-e29b-41d4-a716-446655440000" -Method DELETE -Headers $headers
```

### 6.7 管理员功能

#### 1. 获取系统统计

```powershell
$headers = @{
    "Authorization" = "Bearer $admin_token"
}

Invoke-WebRequest -Uri "http://localhost:8080/api/admin/stats" -Method GET -Headers $headers
```

**响应:**
```json
{
  "code": 200,
  "data": {
    "total_users": 10,
    "total_files": 156,
    "total_storage": 10737418240,
    "total_storage_formatted": "10.0 GB",
    "timestamp": "2026-04-28T10:00:00Z"
  }
}
```

#### 2. 手动触发清理任务

```powershell
Invoke-WebRequest -Uri "http://localhost:8080/api/admin/cleanup" -Method POST -Headers $headers
```

#### 3. 获取用户列表

```powershell
Invoke-WebRequest -Uri "http://localhost:8080/api/admin/users?page=1&page_size=20" -Method GET -Headers $headers
```

---

## 七、使用 Postman 测试

### 7.1 导入 API 集合

可以创建 Postman 集合来测试所有 API：

1. 打开 Postman
2. 创建新 Collection，命名为 "Distributed File Storage"
3. 添加以下请求：

### 7.2 配置环境变量

在 Postman 中设置环境变量：
- `base_url`: `http://localhost:8080`
- `token`: 登录后获取的 JWT Token
- `admin_token`: 管理员 Token

### 7.3 测试脚本示例

**登录后自动保存 Token：**

在登录请求的 "Tests" 标签中添加：

```javascript
var jsonData = pm.response.json();
if (jsonData.code === 200 && jsonData.data.token) {
    pm.environment.set("token", jsonData.data.token);
    console.log("Token saved:", jsonData.data.token);
}
```

**在其他请求中使用 Token：**

在请求 Headers 中添加：
- Key: `Authorization`
- Value: `Bearer {{token}}`

---

## 八、常见问题排查

### 8.1 启动问题

**问题1: 端口被占用**
```
listen tcp :8080: bind: address already in use
```

**解决:**
```powershell
# 查看端口占用
netstat -ano | findstr :8080

# 结束占用进程（替换 PID 为实际进程ID）
taskkill /PID <PID> /F

# 或修改配置文件中的端口
```

**问题2: 数据库连接失败**
```
failed to connect database: ...
```

**解决:**
- 检查 SQLite 数据库文件路径是否有权限
- 如果使用 MySQL，检查 MySQL 服务是否启动
- 检查数据库连接字符串配置

### 8.2 上传问题

**问题1: 上传大文件失败**

**可能原因:**
- 请求体大小限制
- 磁盘空间不足
- 分片大小配置问题

**解决:**
```yaml
# 增加 max_body_size 配置
server:
  max_body_size: 536870912  # 512MB
```

**问题2: 分片合并失败**

**检查:**
- 所有分片是否都已上传
- 分片文件是否完整
- 磁盘空间是否充足

### 8.3 权限问题

**问题1: Token 无效**

**可能原因:**
- Token 已过期
- Token 格式错误
- JWT 密钥不匹配

**解决:**
- 重新登录获取新 Token
- 检查 Authorization 头格式是否为 `Bearer <token>`

**问题2: 无权限访问文件**

**检查:**
- 文件是否为私有
- 当前用户是否是文件所有者
- 是否使用了正确的 Token

### 8.4 性能问题

**问题: 上传/下载速度慢**

**可能原因:**
- 启用了限速配置
- 磁盘 I/O 瓶颈
- 网络问题

**检查配置:**
```yaml
rate_limit:
  enable_upload_limit: false    # 检查是否启用了限速
  enable_download_limit: false
```

---

## 九、开发调试

### 9.1 启用调试模式

修改 `main.go` 或设置环境变量：

```powershell
# 设置 Gin 为调试模式
set GIN_MODE=debug

# 运行
go run cmd/server/main.go
```

### 9.2 查看数据库内容

项目使用 SQLite 数据库，可以使用以下工具查看：

1. **SQLite Studio** (推荐)
   - 下载地址: https://sqlitestudio.pl/
   - 打开 `./data/storage.db` 文件

2. **DB Browser for SQLite**
   - 下载地址: https://sqlitebrowser.org/

3. **命令行查看**
   ```powershell
   # 安装 sqlite3 命令行工具后
   sqlite3 ./data/storage.db
   .tables
   SELECT * FROM users;
   ```

### 9.3 查看存储目录结构

上传文件后，查看 `./data` 目录：

```powershell
# 查看目录结构
tree /F data

# 示例输出:
# data/
# ├── chunks/
# │   └── 550e8400-e29b-41d4-a716-446655440000/
# │       ├── 550e8400-e29b-41d4-a716-446655440000_0.part
# │       └── 550e8400-e29b-41d4-a716-446655440000_1.part
# ├── files/
# │   └── 550e8400-e29b-41d4-a716-446655440000.zip
# ├── temp/
# └── storage.db
```

---

## 十、项目文件结构说明

```
D:\ai_code\020\
├── cmd/
│   └── server/
│       └── main.go              # 程序入口
├── configs/
│   └── config.yaml              # 配置文件示例
├── docs/
│   ├── DEPLOYMENT.md            # 部署设计文档
│   └── RUNNING.md               # 运行教程（本文件）
├── internal/
│   ├── api/
│   │   ├── handlers.go          # API处理器
│   │   ├── middleware.go        # 中间件
│   │   └── router.go            # 路由配置
│   ├── config/
│   │   └── config.go            # 配置管理
│   ├── model/
│   │   ├── models.go            # 数据模型
│   │   └── database.go          # 数据库初始化
│   └── service/
│       ├── auth_service.go      # 认证服务
│       ├── lifecycle_service.go # 生命周期管理服务
│       ├── rate_limit_service.go # 限速服务
│       ├── storage_service.go   # 存储服务
│       └── upload_service.go    # 上传服务
├── pkg/
│   └── utils/
│       └── hash.go              # 工具函数
├── data/                         # 运行时生成的数据目录
│   ├── chunks/                  # 分片存储
│   ├── files/                   # 文件存储
│   ├── temp/                    # 临时文件
│   └── storage.db               # SQLite数据库
├── go.mod                        # Go模块定义
├── go.sum                        # 依赖校验
├── .gitignore
├── LICENSE
└── README.md
```

---

## 十一、下一步扩展

### 11.1 添加前端界面

可以开发 Web 前端或桌面客户端：

1. **Web 前端**
   - 使用 Vue.js / React / Angular
   - 实现文件选择、分片上传、进度显示

2. **命令行工具**
   - 使用 cobra 库开发 CLI 工具
   - 支持 `upload`, `download`, `list` 等命令

### 11.2 添加测试用例

```powershell
# 运行测试
go test ./...

# 运行带覆盖率的测试
go test -cover ./...
```

### 11.3 Docker 容器化

创建 `Dockerfile`：

```dockerfile
FROM golang:1.21-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o server ./cmd/server/main.go

FROM alpine:latest

WORKDIR /app
COPY --from=builder /app/server .
COPY --from=builder /app/configs ./configs

RUN mkdir -p /app/data/chunks /app/data/files /app/data/temp

EXPOSE 8080

CMD ["./server", "-config", "./configs/config.yaml"]
```

---

## 十二、API 完整列表

### 认证接口
| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | /api/auth/login | 用户登录 | 否 |
| POST | /api/auth/register | 用户注册 | 否 |
| GET | /api/user/me | 获取当前用户信息 | 是 |

### 文件上传接口
| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| POST | /api/files/upload/init | 初始化上传 | 是 |
| POST | /api/files/upload/chunk | 上传分片 | 是 |
| GET | /api/files/upload/progress | 获取上传进度 | 是 |
| GET | /api/files/upload/resume | 恢复上传 | 是 |
| POST | /api/files/upload/complete | 完成上传 | 是 |

### 文件管理接口
| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| GET | /api/files | 获取文件列表 | 是 |
| GET | /api/files/download/:uuid | 下载文件 | 可选 |
| DELETE | /api/files/:uuid | 删除文件 | 是 |
| PUT | /api/files/:uuid/public | 设置公开/私有 | 是 |

### 管理员接口
| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| GET | /api/admin/users | 获取用户列表 | 是（管理员） |
| PUT | /api/admin/users/:id/status | 更新用户状态 | 是（管理员） |
| PUT | /api/admin/users/:id/role | 更新用户角色 | 是（管理员） |
| GET | /api/admin/stats | 获取系统统计 | 是（管理员） |
| POST | /api/admin/cleanup | 触发清理任务 | 是（管理员） |

### 系统接口
| 方法 | 路径 | 说明 | 认证 |
|------|------|------|------|
| GET | /health | 健康检查 | 否 |

---

*文档版本: 1.0*
*更新日期: 2026-04-28*
