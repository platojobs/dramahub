# dramahub

DramaSwift 的配套 Go 后端。

当前已提供内容目录、播放签名、进度/收藏/评论/点赞同步、每日签到与金币钱包，
以及可选的邮箱账号（JWT 登录后把设备数据归集到账号）。

## 技术栈

- Go 1.27（最新稳定版）
- [Gin](https://github.com/gin-gonic/gin) HTTP 框架
- [go-sql-driver/mysql](https://github.com/go-sql-driver/mysql) MySQL 驱动
- 不引入 ORM，SQL 手写并集中在 `internal/repository`
- 标准库 `log/slog` 结构化日志
- 账号密码使用 `golang.org/x/crypto/bcrypt` 慢哈希；JWT 用标准库手写 HS256

## 目录结构

```
.
├── cmd/
│   ├── server/              # HTTP 进程入口
│   └── migrate/             # 数据库迁移命令
├── internal/
│   ├── app/                 # 依赖装配、HTTP 生命周期、数据库就绪检查
│   ├── auth/                # 账号注册登录、bcrypt、JWT 与鉴权中间件
│   ├── config/              # 环境变量配置解析与校验
│   ├── database/            # MySQL 连接池与 DSN 构造
│   ├── httpserver/          # 路由注册、/healthz 与 /readyz
│   ├── httpx/               # 统一响应结构与错误码
│   ├── logging/             # slog 日志器构造
│   ├── middleware/          # 请求日志、panic 恢复、CORS
│   ├── repository/          # 手写 SQL 与数据访问
│   └── series/              # 剧集目录 HTTP 接口
├── migrations/              # 可重复执行的 SQL 迁移文件
├── docker-compose.yml       # 本地 MySQL
├── Dockerfile               # 多阶段构建
├── Makefile
├── go.mod
└── go.sum
```

## 本地启动

要求 Go 1.27+、Docker（用于 MySQL）。

```bash
# 1. 启动 MySQL（宿主机端口 3307，避免与本机其他 MySQL 冲突）
docker compose up -d

# 2. 执行迁移（含样例数据）
make migrate

# 3. 生成样例媒体（需要 ffmpeg，仅首次）
make media

# 4. 启动服务（默认监听 :8080）
make run
```

数据库默认连接 `127.0.0.1:3307`，账号/密码/库名均为 `dramahub`。
MySQL 数据保存在 `./.data/mysql`（已加入 .gitignore）。

验证：

```bash
curl -i http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/readyz
curl -i http://127.0.0.1:8080/api/v1/series
curl -i http://127.0.0.1:8080/api/v1/series/1
curl -i http://127.0.0.1:8080/api/v1/categories
curl -i http://127.0.0.1:8080/api/v1/episodes/1/play
```

`/healthz` 仅表示进程存活；`/readyz` 会 Ping 数据库，连接失败返回 503。
进程收到 `SIGINT` / `SIGTERM` 后停止接收新请求，并在超时时间内等待在途请求结束。

## 接口

所有接口使用统一响应结构：

```json
{ "code": 0, "message": "ok", "data": {} }
```

失败响应会额外返回 `request_id`，同时响应头带 `X-Request-ID`。
请求可自带合法的 `X-Request-ID`（1-64 位字母、数字、`-`、`_`、`.`），服务端会原样透传，否则自动生成。

| 错误码 | HTTP 状态 | 含义 |
| --- | --- | --- |
| `0` | 200 | 成功 |
| `40001` | 400 | 请求参数非法 |
| `40101` | 401 | 未登录、token 无效或已过期 |
| `40301` | 403 | 分集已锁定，无法获取播放地址 |
| `40302` | 403 | 播放地址已过期 |
| `40303` | 403 | 播放签名无效 |
| `40304` | 403 | 无权操作（如删除他人评论） |
| `40401` | 404 | 资源不存在 |
| `40901` | 409 | 邮箱已注册或设备已绑定其他账号 |
| `41301` | 413 | 请求体超过上限 |
| `50001` | 500 | 服务内部错误 |

### GET /api/v1/series

分页查询剧集，按 id 倒序。

| 参数 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `page` | 否 | `1` | 页码，从 1 开始 |
| `page_size` | 否 | `20` | 每页条数，最大 100 |
| `category` | 否 | 空 | 按分类精确过滤 |
| `q` | 否 | 空 | 关键词，匹配标题或简介，最长 100 个字符 |

`q` 为包含匹配（`%keyword%`），特殊字符 `%`、`_`、`!` 会被转义，按字面量处理。
数据库使用 `utf8mb4_0900_ai_ci` 排序规则，中英文匹配均不区分大小写。

响应示例：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [
      {
        "id": 1,
        "title": "The Last Tide",
        "cover_url": "https://cdn.example.com/covers/last-tide.jpg",
        "description": "一座海边小镇隐藏着几十年前的秘密。",
        "status": "published",
        "category": "drama",
        "created_at": "2026-11-30T14:18:19.627Z",
        "updated_at": "2026-11-30T14:18:19.627Z"
      }
    ],
    "page": 1,
    "page_size": 20,
    "total": 1,
    "has_more": false
  }
}
```

`has_more` 表示当前页之后是否还有数据（`page * page_size < total`）。

关键词搜索以 `%keyword%` 形式匹配，前导通配符无法利用 B 树索引，当前在数据量较大时是全表扫描；
`category` 过滤可命中 `idx_series_category`。后续如需大规模搜索，可引入 MySQL FULLTEXT（ngram 分词）或外部搜索引擎。

### GET /api/v1/categories

返回各分类及其剧集数量，按数量倒序、分类名升序。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [
      { "category": "drama", "series_count": 2 },
      { "category": "sci-fi", "series_count": 1 }
    ]
  }
}
```

仅统计分类非空的数据，计数口径与 `GET /api/v1/series?category=xxx` 的 `total` 一致。

### GET /api/v1/series/:id

查询剧集详情，含全部分集（按集号升序）。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "id": 1,
    "title": "The Last Tide",
    "cover_url": "https://cdn.example.com/covers/last-tide.jpg",
    "description": "一座海边小镇隐藏着几十年前的秘密。",
    "status": "published",
    "category": "drama",
    "created_at": "2026-11-30T14:18:19.627Z",
    "updated_at": "2026-11-30T14:18:19.627Z",
    "episodes": [
      {
        "id": 1,
        "episode_number": 1,
        "title": "潮水回来了",
        "duration_seconds": 1420,
        "play_url": "https://cdn.example.com/videos/last-tide/1.m3u8",
        "is_locked": false,
        "created_at": "2026-11-30T14:18:19.628Z",
        "updated_at": "2026-11-30T14:18:19.628Z"
      }
    ]
  }
}
```

### GET /api/v1/episodes/:id/play

为未锁定分集签发带过期时间的播放地址。签名使用 HMAC-SHA256，消息为 `<episode_id>:<expires>`，
密钥取自 `PLAYBACK_SIGNING_SECRET`，有效期由 `PLAYBACK_URL_TTL` 控制。
返回的 `play_url` 指向本服务的媒体代理接口 `/api/v1/episodes/:id/media`，拉流时会再次校验签名与有效期，并支持 Range。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "episode_id": 1,
    "play_url": "http://127.0.0.1:8080/api/v1/episodes/1/media?expires=1764576000&sig=5f0c3e9d...",
    "expires": 1764576000,
    "expires_at": "2026-12-01T10:00:00Z",
    "signature": "5f0c3e9d2b7a4c1e8f6d0a9b3c2e1f4d5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d"
  }
}
```

锁定集（`is_locked` 为真）不返回播放地址，返回 403 与错误码 `40301`。

### GET /api/v1/episodes/:id/play/verify

校验签名与有效期，参数为 `expires` 与 `sig`（签发接口返回值）：

- 签名被篡改或参数被修改：403 / `40303`
- 已过期：403 / `40302`
- 分集已锁定：403 / `40301`
- 校验通过：200，返回 `{ "episode_id": 1, "play_url": "..." }`

### GET /media/*

提供 `MEDIA_DIR` 下的样例媒体文件，支持 `Range` 断点续传，可直接被播放器拉流。
媒体文件不纳入版本控制，本地可执行：

```bash
make media   # 用 ffmpeg 生成 10 秒测试视频到 ./media/last-tide/
```

服务启动时会创建该目录并打印绝对路径；seed 中的 `play_url` 指向 `/media/last-tide/1.mp4` 等路径。
注意：签名播放地址实际走 `/api/v1/episodes/:id/media`（会校验签名后流式返回文件），
`/media/*` 仅用于直接访问样例文件。两者都支持 `Range` 与 `HEAD`，`HEAD` 返回正确的 `Content-Length`。

### PUT /api/v1/progress

同步匿名设备的观看进度，按 `device_id + series_id` 唯一。

```json
{
  "device_id": "device-abc-123",
  "series_id": 1,
  "episode_id": 1,
  "position_sec": 42,
  "duration_sec": 1420
}
```

规则：同一设备同一剧集以服务端最后收到的一次上报为准（last-write-wins），`updated_at` 使用服务端时间，
允许用户回退进度。`device_id` 需为 8-64 位字母、数字或 `._-:`，否则返回 400/`40001`；
`position_sec` 需在 `0-duration_sec` 之间且 `duration_sec` 大于 0。

### GET /api/v1/progress?device_id=

按更新时间倒序分页返回观看历史，参数与列表接口一致（`page`、`page_size`）。
带 `Authorization: Bearer <token>` 时优先按账号读取并忽略 `device_id`，详见「账号与登录」。

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "items": [
      {
        "device_id": "device-abc-123",
        "series_id": 1,
        "episode_id": 1,
        "position_sec": 42,
        "duration_sec": 1420,
        "updated_at": "2026-12-01T08:00:00Z"
      }
    ],
    "page": 1,
    "page_size": 20,
    "total": 1,
    "has_more": false
  }
}
```

### POST /api/v1/favorites

收藏剧集，按 `device_id + series_id` 唯一。幂等：重复收藏不报错，返回同一条记录并保留首次收藏时间。

```json
{ "device_id": "device-abc-123", "series_id": 1 }
```

### DELETE /api/v1/favorites/:series_id?device_id=

取消收藏。语义与 REST 幂等一致：

- 取消成功与「本来就没有收藏」都返回 **204 No Content**（空响应）
- 剧集不存在 → 404 / `40401`
- `device_id` 缺失或非法、`series_id` 非法 → 400 / `40001`

### GET /api/v1/favorites?device_id=

按收藏时间倒序分页返回，参数与分页约定同上，返回 `items`（`device_id`、`series_id`、`created_at`）与分页元信息。
带 `Authorization: Bearer <token>` 时优先按账号读取并忽略 `device_id`。

### POST /api/v1/series/:id/comments

发表评论或一级回复。可选 `episode_id` 关联分集、`parent_id` 指向顶层评论；
回复的回复会被拒绝（不做多级嵌套）。内容去首尾空白后需为 1-500 字符，空白内容返回 400/`40001`。

```json
{ "device_id": "device-abc-123", "episode_id": 1, "parent_id": null, "content": "节奏不错" }
```

### GET /api/v1/series/:id/comments

顶层评论按时间倒序分页，每条包含 `reply_count` 与最早 3 条一级回复（`replies`）。

### DELETE /api/v1/comments/:id?device_id=

仅允许删除本人（同 `device_id`）评论，成功返回 204；他人评论返回 403/`40304`；
评论不存在返回 404/`40401`。删除顶层评论会级联删除其一级回复。

### PUT /api/v1/likes

点赞剧集或分集，`target_type` 取 `series` 或 `episode`。按 `device_id + target_type + target_id` 唯一，
重复点赞幂等，返回当前 `like_count`。

```json
{ "device_id": "device-abc-123", "target_type": "series", "target_id": 1 }
```

### DELETE /api/v1/likes?device_id=&target_type=&target_id=

取消点赞，未点赞也返回 204（幂等）；目标不存在返回 404/`40401`。

### GET /api/v1/likes/counts?target_type=&ids=1,2,3

批量查询点赞数，一次最多 100 个 id，未点赞的返回 0。剧集列表与详情响应中的 `like_count`
由同一份数据聚合得出（列表用聚合 join，详情用子查询，均非 N+1）。

### POST /api/v1/checkin

每日签到，自然日按**东八区（UTC+8）**计算。选它的理由：产品面向国内用户，签到日应与用户感知的「今天」一致；
同时用固定时区实现，不依赖容器内的 tzdata。

奖励规则：连续第 n 天奖励 `min(10 + 5*(n-1), 50)`（10/15/20/…/50），断签重置为第 1 天。
同一设备同一天只入账一次：重复签到返回 200，`already_checked_in=true`、`reward=0`、余额不变；
并发由 `checkins(device_id, checkin_date)` 唯一键 + 事务保证只入账一次。

```json
{ "device_id": "device-abc-123" }
```

### GET /api/v1/wallet?device_id=

返回金币余额与最近 30 条签到记录（日期倒序）；没有记录时余额为 0。
带 `Authorization: Bearer <token>` 时优先按账号读取并忽略 `device_id`。

## 账号与登录（可选）

账号是可选能力：不登录也能继续按 `device_id` 使用全部接口。

### POST /api/v1/auth/register

```json
{ "email": "user@example.com", "password": "secret123" }
```

- 邮箱统一转小写并全局唯一，重复注册返回 409/`40901`。
- 密码使用 bcrypt（cost 10）存储；选择 bcrypt 是因为它自带随机盐、计算成本可调、抗 GPU 暴力破解，
  且由 `golang.org/x/crypto` 直接提供，无需自研。密码要求 8-72 个字符且同时包含字母与数字。
- 注册成功返回账号信息（不含密码与 token），需再调用登录接口。

### POST /api/v1/auth/login

同一请求体，成功返回：

```json
{
  "code": 0,
  "message": "ok",
  "data": {
    "token": "<JWT>",
    "token_type": "Bearer",
    "expires_at": "2026-12-01T12:00:00Z",
    "account": { "id": 1, "email": "user@example.com", "bound_device_id": "", "created_at": "..." }
  }
}
```

- JWT 为 HS256，密钥来自 `AUTH_JWT_SECRET`（长度不少于 32 个字符），有效期由 `AUTH_JWT_TTL` 控制（默认 2 小时）。
- 邮箱不存在与密码错误统一返回 401/`40101`，避免账号枚举。
- 服务端固定校验 `alg=HS256`、`iss=dramahub` 与 `exp`，签名被篡改或过期均返回 401。

### GET /api/v1/me

请求头带 `Authorization: Bearer <token>`，返回当前账号信息；token 缺失、无效或过期返回 401/`40101`。

### POST /api/v1/auth/bind

登录后把设备已有数据归集到账号：

```json
{ "device_id": "device-abc-123" }
```

- 把该设备在 `watch_progress`、`favorites`、`wallets`、`checkins` 中的数据复制到账号内部数据键（`acct-` 前缀），
  原设备数据保留，不影响未登录读取。
- 同一设备重复绑定幂等，不会重复累加余额；设备已绑定其他账号返回 409/`40901`。
- 绑定是一次性快照合并：绑定后设备上新产生的进度/签到不会自动同步到账号（签到与写入接口仍按 `device_id`）。

### 账号优先读取规则

`GET /api/v1/progress`、`GET /api/v1/favorites`、`GET /api/v1/wallet` 遵循：

1. 带 `Authorization: Bearer <token>` 且 token 有效：按账号数据读取，忽略 `device_id`；
2. 带 token 但无效或过期：直接返回 401/`40101`，**不会**回落到设备维度；
3. 未带 token：按 `device_id` 读取，与之前行为一致。

账号模式下响应中的 `device_id` 字段为账号内部数据键（`acct-...`）。

### 已知缺口

- 不提供找回密码与邮件发送：忘记密码只能重新注册（邮箱唯一，需更换邮箱）。
- 不支持刷新 token、注销 token 或设备管理；token 到期后需重新登录。
- 评论与点赞仍只按 `device_id` 归属，绑定设备时不会迁移。

## 数据库迁移

迁移文件位于 `migrations/`，按文件名升序执行，已执行的版本记录在 `schema_migrations` 表，重复运行会自动跳过。
SQL 文件本身也使用 `IF NOT EXISTS`，可手工重复执行。

```bash
make migrate
# 或指定目录
go run ./cmd/migrate -dir migrations
```

新增迁移时追加编号文件（如 `0002_xxx.sql`）即可；当前表结构：

- `series`：标题、封面、简介、状态、分类
- `episodes`：所属剧集、集号、标题、时长、播放地址、是否锁定
- `watch_progress`：匿名设备观看进度，`device_id + series_id` 唯一
- `favorites`：匿名设备追剧收藏，`device_id + series_id` 唯一，记录首次收藏时间
- `comments`：剧集评论与一级回复（`parent_id` 指向顶层评论，不支持多级嵌套）
- `likes`：点赞记录，`device_id + target_type(series|episode) + target_id` 唯一
- `wallets` / `checkins`：金币余额与每日签到，`device_id + checkin_date` 唯一
- `accounts`：邮箱账号与 bcrypt 密码哈希，`data_key` 作为账号在业务表中的数据键，`bound_device_id` 记录已归集设备

## 配置

全部通过环境变量注入，未设置时使用默认值；非法取值会让进程启动失败。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_ENV` | `development` | 运行环境标识，写入日志字段 |
| `HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `HTTP_READ_HEADER_TIMEOUT` | `5s` | 读取请求头超时 |
| `HTTP_READ_TIMEOUT` | `15s` | 读取请求超时 |
| `HTTP_WRITE_TIMEOUT` | `30s` | 写响应超时 |
| `HTTP_IDLE_TIMEOUT` | `60s` | 空闲连接超时 |
| `HTTP_SHUTDOWN_TIMEOUT` | `15s` | 优雅关停的最长等待时间 |
| `HTTP_MAX_BODY_BYTES` | `1048576` | 请求体大小上限（字节），默认 1 MiB |
| `PLAYBACK_SIGNING_SECRET` | `dramahub-dev-secret` | 播放地址签名密钥，长度不少于 16 个字符，生产环境必须覆盖 |
| `PLAYBACK_URL_TTL` | `10m` | 播放地址有效期 |
| `AUTH_JWT_SECRET` | `dramahub-dev-jwt-secret-change-me-please` | JWT HS256 密钥，长度不少于 32 个字符，生产环境必须覆盖 |
| `AUTH_JWT_TTL` | `2h` | 登录 token 有效期 |
| `PUBLIC_BASE_URL` | `http://127.0.0.1:8080` | 对外访问地址，签名播放地址以它为前缀 |
| `MEDIA_DIR` | `./media` | 样例媒体静态目录，服务启动时自动创建并打印绝对路径 |
| `HTTP_CORS_ALLOWED_ORIGINS` | 空 | 允许的跨域来源，逗号分隔；`*` 表示允许任意来源 |
| `LOG_LEVEL` | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `LOG_FORMAT` | `json` | 日志格式：`json` / `text` |
| `DB_HOST` | `127.0.0.1` | MySQL 地址 |
| `DB_PORT` | `3307` | MySQL 端口 |
| `DB_USER` | `dramahub` | MySQL 用户 |
| `DB_PASSWORD` | `dramahub` | MySQL 密码 |
| `DB_NAME` | `dramahub` | 数据库名 |
| `DB_MAX_OPEN_CONNS` | `25` | 最大打开连接数 |
| `DB_MAX_IDLE_CONNS` | `10` | 最大空闲连接数 |
| `DB_CONN_MAX_LIFETIME` | `30m` | 连接最长存活时间 |
| `DB_CONN_MAX_IDLE_TIME` | `5m` | 连接最长空闲时间 |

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
make migrate        # 执行数据库迁移
make compose-up     # 启动本地 MySQL
make compose-down   # 停止本地 MySQL
make docker-build   # 构建容器镜像
```

## Docker

```bash
docker compose up -d   # MySQL
make docker-build
docker run --rm -p 8080:8080 dramahub:latest
```

应用镜像为多阶段构建，运行时使用非 root 用户，并内置 `/healthz` 健康检查。
