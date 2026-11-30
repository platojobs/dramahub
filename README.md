# dramahub

DramaSwift 的配套 Go 后端。

当前处于第一里程碑：只提供可运行的架构骨架（配置、路由、中间件、日志、健康检查、优雅关停），
业务接口与数据库选型尚未确定，因此没有任何业务路由或假数据。

## 技术栈

- Go 1.27（最新稳定版）
- [Gin](https://github.com/gin-gonic/gin) HTTP 框架
- 标准库 `log/slog` 结构化日志

## 目录结构

```
.
├── cmd/
│   └── server/              # 进程入口：加载配置、信号监听、启动应用
├── internal/
│   ├── app/                 # 依赖装配与 HTTP 服务生命周期（启动/优雅关停）
│   ├── config/              # 环境变量配置解析与校验
│   ├── httpserver/          # 路由注册、/healthz 与 /readyz
│   ├── logging/             # slog 日志器构造
│   └── middleware/          # 请求日志、panic 恢复、CORS
├── Dockerfile               # 多阶段构建
├── Makefile
├── go.mod
└── go.sum
```

后续接入数据库或业务模块时的挂载位置：

- `internal/app/app.go`：创建数据库连接池等基础设施，并把就绪检查注入路由。
- `internal/httpserver/router.go`：在 `/api/v1` 下注册业务模块路由。

## 本地启动

要求 Go 1.27+。

```bash
# 直接运行（默认监听 :8080）
make run

# 或先构建再运行
make build
./bin/dramahub
```

验证：

```bash
curl -i http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/readyz
```

`/healthz` 仅表示进程存活；`/readyz` 会执行已注册的就绪检查（目前为空，接入数据库后会包含连通性检查）。
进程收到 `SIGINT` / `SIGTERM` 后停止接收新请求，并在超时时间内等待在途请求结束。

## 配置

全部通过环境变量注入，未设置时使用默认值；非法取值会让进程启动失败。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_ENV` | `development` | 运行环境标识，写入日志字段 |
| `HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `HTTP_READ_HEADER_TIMEOUT` | `5s` | 读取请求头超时 |
| `HTTP_SHUTDOWN_TIMEOUT` | `15s` | 优雅关停的最长等待时间 |
| `HTTP_CORS_ALLOWED_ORIGINS` | 空 | 允许的跨域来源，逗号分隔；`*` 表示允许任意来源 |
| `LOG_LEVEL` | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `LOG_FORMAT` | `json` | 日志格式：`json` / `text` |

示例：

```bash
APP_ENV=production HTTP_ADDR=:9000 LOG_LEVEL=debug LOG_FORMAT=text make run
```

## 常用命令

```bash
make run            # 本地运行
make build          # 构建到 bin/dramahub
make test           # 运行全部单元测试
make vet            # go vet
make lint           # go vet，并在已安装 golangci-lint 时额外执行
make fmt            # gofmt
make tidy           # go mod tidy
make docker-build   # 构建容器镜像
```

## Docker

```bash
make docker-build
docker run --rm -p 8080:8080 dramahub:latest
```

镜像为多阶段构建，运行时使用非 root 用户，并内置 `/healthz` 健康检查。
