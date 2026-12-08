## 项目介绍

一个基于 Go 语言、Gin 框架和 GORM 构建的轻量级 BBS（论坛/广场）项目。  
学习 Go 语法、Gin 基础、GORM 之后，用来检验学习成果的实战练习。

**在线访问：** [https://5iyeji.xyz/](https://5iyeji.xyz/)

## 项目目标

- 将 Go 语法、Gin 路由与中间件、GORM 数据库操作串联起来
- 实现具备用户体系和帖子管理的简易 BBS
- 熟悉分层架构（Handler → Service → Repository）与模块化组装
- 掌握 JWT 认证、密码加密、统一响应、业务异常等常见能力

## 技术栈

| 技术 | 用途 |
|---|---|
| Go 1.26+ | 后端主语言 |
| Gin | Web 框架，路由与中间件 |
| GORM + MySQL | ORM 与数据持久化 |
| 双 Redis + go-redis | 持久安全状态与可淘汰业务缓存分层（必需依赖） |
| JWT | 带独立 JTI 的登录认证 |
| bcrypt | 密码哈希 |
| 标准库 log + channel | 异步日志落盘 |

## 项目结构

```text
my-bbs/
├── .github/workflows/ci.yml    # PR / main 的后端、前端检查与发布包构建
├── cmd/main.go                 # 入口：配置、日志、DB、优雅启停
├── config/.env                 # 本地配置（不入库）
├── internal/
│   ├── config/                 # 配置加载
│   ├── database/               # DB 初始化与迁移
│   ├── redisstore/             # Redis 配置、连接池与生命周期
│   ├── cache/                  # Redis LRU 公开内容、作者资料和互动计数缓存
│   ├── authsession/            # Token 撤销的 Redis 语义
│   ├── logger/                 # 异步日志
│   ├── model/                  # User / Invitation / Message / Post / Comment / PostLike
│   ├── repository/             # Repository Port 接口与通用错误
│   │   └── gormrepo/           # GORM Repository Adapter
│   ├── service/                # 业务逻辑，只依赖必要的抽象契约
│   ├── handler/                # HTTP 处理
│   │   ├── httprequest/        # 独立请求模型、严格 JSON 绑定与验证错误转换
│   │   └── httpresponse/       # 独立对外响应模型及边界转换
│   ├── middleware/             # Auth / OptionalAuth / 日志 / Recovery / ErrorHandler
│   ├── modules/                # 模块 DI + 路由注册（user/message/post/comment/like/search）
│   └── router/                 # 路由组装
├── pkg/
│   ├── bizerr/                 # 业务异常
│   ├── response/               # 统一响应
│   ├── jwt/                    # jwt加解密
│   └── bcrypt/                 # 密码加解密
├── web/                        # React + TypeScript 前端
├── logs/                       # 日志目录（gitignore）
└── readme.md
```

## 核心功能

### 用户
- ✅ 邀请注册（6 位字母数字邀请码，单次使用；账号记录注册来源）
- ✅ 登录用户注册满 7 天，或曾成功发布过帖子后可生成邀请码；明文仅在创建响应中展示一次
- ✅ 用户名唯一索引，密码 bcrypt
- ✅ 登录（返回带独立 JTI 的 JWT）
- ✅ 登录用户使用原密码修改自己的密码；成功后全部既有 JWT 立即失效并要求重新登录
- ✅ 管理员账号由 `ADMIN_USERNAMES` 配置（逗号分隔，仅授权已有账号）
- ✅ 管理员可在用户主页禁言、解除禁言普通用户。密码重置仅通过管理员 API 提供
- ✅ 禁言账号仍可登录、退出、查询、浏览、修改密码和提交留言申诉；其他业务写操作统一禁用
- ✅ 当前用户资料 `GET /user/me`
- ✅ 修改昵称 / 个人介绍
- ✅ 使用 HTTPS 图片链接设置头像（每 24 小时最多修改一次，清空恢复默认头像）
- ✅ 退出（服务端撤销当前 Token，不影响同一用户的其他会话）

### 帖子
- ✅ 发布、修改、删除（作者可删除自己的帖子，管理员可删除任意帖子）
- ✅ 广场列表（仅 `visible=1`，分页）
- ✅ 详情（仅公开帖；私密帖请走个人主页；含点赞/评论数与 `is_liked`）
- ✅ 个人主页帖子列表（分页）
- ✅ 设置可见性（0 仅自己 / 1 所有人）
- ✅ 管理员可将公开帖子置顶 1 天、1 周、1 个月（30 天）或永久，并可提前取消
- ✅ 今日最热榜单（昨日与今日的公开帖子，固定 Top 10）

### 互动
- ✅ 评论（发表、逐层回复、引用跳转、作者删除、复制链接定位到上下文）
- ✅ 点赞 / 取消点赞（幂等目标状态；返回 `liked` + `like_count`）
- ✅ 用户留言（提交 / 查看自己的历史；管理员查看全部）
- ✅ 在「消息 → 回复我的」查看谁评论了我的帖子、谁回复了我的评论。楼内回复只提醒被回复的评论作者，自己的操作不提醒自己。点开未读通知即可定位到对应评论，禁言用户也可以阅读通知。

### 工程能力
- ✅ 统一响应 `{code,message,data}` + `bizerr`
- ✅ 独立 HTTP Response，避免直接序列化 GORM / Service 对象
- ✅ 独立 HTTP Request：限制 body、拒绝未知字段/多 JSON、统一 400/413/415
- ✅ 统一错误生命周期：Handler 上报、中间件记录原始 cause、安全响应
- ✅ `X-Request-ID` 生成/透传，关联请求日志和错误日志
- ✅ Repository Port 与 GORM Adapter 分离，Service 只依赖 Repository 契约
- ✅ 分页 `pageNo/pageSize/hasMore`（无限下拉，不做 total count）
- ✅ 异步日志（控制台 + `logs/日期.log`）
- ✅ 优雅启停（SIGINT/SIGTERM）
- ✅ 请求 `context.Context` 全链路传递与数据库取消
- ✅ HTTP 超时、数据库连接池与启动连通性检查
- ✅ 前端 API 统一 20 秒超时，并区分网络失败、超时和主动取消
- ✅ 登录会话原子提交、退出优先清理本地凭据，关键前端契约纳入 CI 测试
- ✅ 存活检查 `/livez`、仅本机可访问的 MySQL + Persist Redis 就绪检查 `/readyz`
- ✅ 登录、注册、读接口和写接口的分级限流（429 + `Retry-After`）
- ✅ JWT 当前 Token 撤销（Redis 记录保留到 Token 原始过期时间）
- ✅ 统一模型字段：`create_time` / `update_time` / `deleted`

## 统一响应示例

成功：

```json
{ "code": 0, "message": "ok", "data": { "token": "..." } }
```

失败：

```json
{ "code": 40105, "message": "用户名或密码错误" }
```

每个响应都包含 `X-Request-ID` Header。客户端可以在反馈服务端错误时提供该值，
用于关联请求日志。带 JSON body 的接口仅接受 `application/json`，请求体上限为 1 MiB。

## 快速开始

### 方式 A：Docker（推荐，最容易复现）

前提：已安装 Docker Desktop。执行：

```bash
docker compose up --build -d
```

这会启动 MySQL、两个相互隔离的 Redis 实例和应用。Compose 显式设置
`DB_AUTO_MIGRATE=true`，仅在本地开发栈中由应用自动建表。`redis-persist` 开启
AOF（`appendfsync everysec`）并复用 `redis_data` volume，持久化尚未过期的 Token
撤销记录；`redis-lru` 不落盘，在 Redis 数据内存达到 256MB 后按近似 LRU 淘汰 Key。
服务启动后访问 `http://localhost:8080`。查看应用日志：

```bash
docker compose logs -f app
```

停止服务但保留 MySQL 和 Persist Redis 数据：

```bash
docker compose down
```

> `docker-compose.yml` 中的 MySQL/Redis 密码和 JWT 密钥仅供本地开发；部署到公网前必须替换。

### 方式 B：本地运行

前提：Go 1.26+、本地 MySQL 8+、两个 Redis 7+ 实例，且已创建数据库 `my_bbs`。
MySQL、Persist Redis 和 LRU Redis 都是启动必需依赖：任一连接检查失败，应用都会
拒绝启动。

### 1. 安装依赖

```bash
go mod tidy
```

### 2. 配置

```bash
cp config/.env.example config/.env
```

编辑 `config/.env`（将数据库密码、两个 Redis 密码和 `JWT_SECRET` 替换为自己的值）：

```bash
DB_DSN="root:密码@tcp(127.0.0.1:3306)/my_bbs?charset=utf8mb4&parseTime=True&loc=Local"
DB_AUTO_MIGRATE="true"
DB_MAX_OPEN_CONNS="25"
DB_MAX_IDLE_CONNS="10"
DB_CONN_MAX_LIFETIME="30m"
DB_CONN_MAX_IDLE_TIME="5m"
APP_MODE="debug"
APP_PORT="8080"
LOG_DIR="logs"
JWT_SECRET="换成一段足够长的随机密钥"
ADMIN_USERNAMES="admin"
HTTP_READ_HEADER_TIMEOUT="5s"
HTTP_READ_TIMEOUT="10s"
HTTP_WRITE_TIMEOUT="15s"
HTTP_IDLE_TIMEOUT="60s"
HTTP_SHUTDOWN_TIMEOUT="10s"
HEALTH_CHECK_TIMEOUT="2s"
SEARCH_TIMEOUT="1s"
RATE_LIMIT_MAX_ENTRIES="20000"
RATE_LIMIT_IDLE_TTL="15m"
RATE_LIMIT_LOGIN_REQUESTS="10"
RATE_LIMIT_LOGIN_WINDOW="1m"
RATE_LIMIT_LOGIN_BURST="5"
RATE_LIMIT_REGISTER_REQUESTS="3"
RATE_LIMIT_REGISTER_WINDOW="1m"
RATE_LIMIT_REGISTER_BURST="2"
RATE_LIMIT_SEARCH_REQUESTS="60"
RATE_LIMIT_SEARCH_WINDOW="1m"
RATE_LIMIT_SEARCH_BURST="15"
RATE_LIMIT_WRITE_REQUESTS="30"
RATE_LIMIT_WRITE_WINDOW="1m"
RATE_LIMIT_WRITE_BURST="10"
RATE_LIMIT_READ_REQUESTS="600"
RATE_LIMIT_READ_WINDOW="1m"
RATE_LIMIT_READ_BURST="120"
REDIS_PERSIST_ADDR="127.0.0.1:6379"
REDIS_PERSIST_PASS=""
REDIS_LRU_ADDR="127.0.0.1:6380"
REDIS_LRU_PASS=""
```

`ADMIN_USERNAMES` 从环境变量读取管理员账号名，多个账号使用英文逗号分隔，例如
`ADMIN_USERNAMES="admin,moderator"`。应用只给数据库中已经存在且用户名精确匹配的账号
授权，不会创建账号、修改密码或增加数据库角色字段。用户名仍使用原有唯一性校验，重复
注册返回 409。请先确认账号已经存在，再把用户名加入配置；配置为空或账号不存在时应用
拒绝启动，修改名单后需重启服务才能生效。

直接运行应用时会读取 `config/.env`；使用 Docker Compose 时，请在仓库根目录的 `.env`
或部署平台环境变量中设置同名配置。

#### 双 Redis 缓存分层

Redis 的 `maxmemory` 和淘汰策略作用于整个实例，不能给同一实例中的不同数据库或
不同 Key 分别设置策略，因此本项目使用两个独立实例：

- **Persist Redis**（默认 `localhost:6379`）：`maxmemory-policy noeviction`、AOF
  `appendfsync everysec`。本地 Compose 使用 `maxmemory 0`；生产环境也可以在容量评估后
  设置上限，但到达上限时必须拒绝新写入，不能淘汰旧 Key。它用来保存不能被提前丢弃的
  安全状态。Token 撤销记录只写入此实例；如果记录被 LRU 淘汰，已经退出的 JWT 可能
  重新有效。
- **LRU Redis**（默认 `localhost:6380`）：`maxmemory 256mb`、
  `maxmemory-policy allkeys-lru`、`maxmemory-samples 10`，并关闭 RDB、AOF 和持久卷。
  达到上限后 Redis 会优先淘汰最久未使用的 Key。Redis LRU 是采样近似算法，不保证
  每次都选中全局绝对最旧的 Key。下表是各类数据写入后的最长保留时间，命中不会续期。

| 公开读接口或数据 | 默认有效期 | 数据变动后怎样更新 |
| --- | --- | --- |
| 帖子详情正文、标题和作者 | 1 小时 | 编辑、删帖、显隐或置顶变更使该帖详情失效。更新作者资料也会刷新含作者的详情。点赞和评论单独计数。 |
| 广场分页、作者公开帖子、搜索结果 | 30 秒 | 帖子和作者资料变更时失效。搜索按规范化关键词、资源类型和分页区分，缓存帖子摘要。 |
| 今日热榜 | 30 秒 | 按站点自然日区分，帖子、点赞或评论变化时重新排名。 |
| 评论分页、指定楼层及其前后窗口 | 30 秒 | 按帖子、页码或游标区分，增删评论仅刷新对应帖的评论窗口。命中时校验帖子及评论是否仍可见，引用的原文按批复核。 |
| 公开作者主页、评论作者资料 | 30 秒 | 修改资料、头像或禁言状态时失效。 |
| 帖子点赞数、评论数 | 30 秒 | 各自按帖子存储，互动写入后更新或清除对应计数。 |

同一进程内对同一个公开内容键的并发回源会合并。广场、热榜、搜索和作者帖子列表命中时批量复核帖子的公开状态，广场还检查置顶到期。公开详情命中时按主键复核帖子。登录读者的 `is_liked` 按当前账号读取，私密帖详情逐次校验作者身份。登录态首页的 `GET /api/user/me` 复用本次鉴权读出的账号，响应带有 `Cache-Control: private, no-store`。会话撤销、写权限、私人留言和管理接口保持各自的鉴权路径。

浏览器在当前标签页保留已加载的广场分页、榜单和滚动位置。从详情后退或点击「回到广场」
可继续原来的阅读。主动重新进入广场时，超过 5 分钟会重新加载；刷新页面也会重新获取数据。

这里的 **`256mb` 按 Redis 语义等于 256 MiB（268,435,456 字节）**，是 Redis 用于
`maxmemory` 判定的数据内存，不是 Redis 进程 RSS 的硬上限；
连接、复制缓冲区、分配器碎片等仍会增加进程实际内存。Compose 中 Persist 的
`maxmemory 0` 表示 Redis 不设置内存上限，不代表服务器内存无限；生产环境必须监控
内存、拒绝写入次数、磁盘和 AOF。
Key 的 TTL 到期属于业务语义上的过期，不属于内存压力淘汰；例如 Token 撤销记录仍会
在对应 JWT 原始过期时间到达后自动删除。

应用启动时会通过 Redis `INFO` 核对两个实例的 `run_id`、实际内存策略和 AOF 状态：
两个 `run_id` 必须不同，Persist 必须是 `noeviction` 且启用 AOF，LRU 必须是 256MB、
`allkeys-lru` 且关闭 AOF。配置接反、不同地址实际指向同一进程或策略漂移都会拒绝启动。
启动部署时两个实例都必须可用；应用运行后，LRU 单次读写最多等待 100ms，失败按未命中
回源数据库且不影响业务响应，`/readyz` 只把数据库和 Persist Redis 作为硬依赖。互动写入
成功后会更新或删除对应计数 Key，缓存失效失败也不会回滚已成功的数据库事务。

新配置优先使用 `REDIS_PERSIST_ADDR` / `REDIS_PERSIST_PASS` 和
`REDIS_LRU_ADDR` / `REDIS_LRU_PASS`。为平滑升级，未提供 Persist 新变量时，应用仍会
将旧的 `REDIS_ADDR` / `REDIS_PASS` 作为 Persist 配置回退；LRU 使用自己的新变量，且
两个地址不能相同。

时长配置使用 Go `time.ParseDuration` 格式，例如 `500ms`、`10s`、`5m`。

限流使用进程内有界令牌桶：登录为每 IP 每分钟持续 10 次、突发 5 次；注册为
每 IP 每分钟持续 3 次、突发 2 次；搜索为每 IP 每分钟持续 60 次、突发 15 次；
写接口优先按已签名用户计数，每分钟持续 30 次、突发 10 次；普通读接口按 IP
每分钟持续 600 次、突发 120 次。超过额度
统一返回 HTTP 429、业务码 `42900`，并附带 `Retry-After`。`REQUESTS/WINDOW`
表示令牌补充速率，`BURST` 表示可立即使用的令牌上限。

应用只信任来自 `127.0.0.0/8` 或 `::1` 本机反向代理写入的 `X-Real-IP`；公网
直连请求携带的同名 Header 会被忽略。若反向代理不在本机，需要先调整代码中的
可信代理边界，不能直接信任任意代理地址。进程内限流不跨应用实例共享，多实例
部署仍需在 Nginx、网关或共享存储层增加全局限流。

生产 Redis、Nginx、systemd、TLS 和密钥配置仅在服务器维护，不提交到本仓库或发布包。
上线双 Redis 版本前，应先在服务器创建并验证两个独立实例，再更新应用环境变量；仓库
中的 `docker-compose.yml` 只用于本地开发和验证。

`DB_AUTO_MIGRATE` 在 `debug` 模式默认开启，在 `release` 模式默认关闭。生产环境由
发布流程执行 [`scripts/full_ddl.sql`](scripts/full_ddl.sql)，不要同时启用 AutoMigrate。
若表仍是旧字段（`created_at` 等），开发环境可删表后重启重建；生产环境必须使用
经过备份和演练的一次性迁移，不能把字段重命名混入每次发布都会执行的脚本。

### 邮箱注册和首次绑定

注册需要可用邀请码和五分钟邮箱验证码。老账号可继续登录，在「我的 → 账号安全」输入当前密码后补绑。注册与补绑共用邮件额度。

生产启用前需要同时配置发信身份和预算。缺少任一项时，新用户无法完成注册，已有账号仍可登录。

1. 为服务进程配置 `MAIL_SENDER=noreply@mail.5iyeji.xyz` 及独立随机的 `MAIL_VERIFICATION_KEY`（至少 32 字节，各实例相同，重启时保留）。该密钥用于验证码和限流标识的 HMAC；轮换会使有效验证码和原有邮箱/IP 的限流标识发生变化。
2. 给 ECS 实例绑定允许 `dm:SingleSendMail` 的 RAM 角色，或通过服务端的 `ALIBABA_CLOUD_ACCESS_KEY_ID`、`ALIBABA_CLOUD_ACCESS_KEY_SECRET` 使用专用 RAM 身份。Go SDK 使用默认凭据链，固定连接新加坡地域。凭据只放在服务器环境中。
3. 在阿里云核对当日及累计剩余免费额度，扣除计划人工测试和其他应用的份额，再分配论坛可以独占的额度。以下为首次分配的 SQL 模板，请将占位符替换为实际数值。

   ```sql
   INSERT INTO email_send_budgets (id, total_remaining, budget_date, daily_limit)
   VALUES (1, <论坛可用的累计余额>, '<北京时间 YYYY-MM-DD>', <首日可用额度，最多100>);
   ```

   开发环境自动迁移会先建一条零余额记录；已有记录通过 UPDATE 调整。重新对账时先暂停发信，等待在途请求结束并核实服务商受理结果。`daily_limit` 为对账日总上限，包含论坛当日已占用的封数。后续按北京时间每日最多 100 封，累计余额不自动补充。超时且结果未知会保留占用，明确拒收才返还预算。
4. 配置生效后，通过老账号「账号安全」向自有邮箱发送验证码，并在五分钟内完成绑定。这一步消耗真实发信额度。

### 数据库结构发布

`scripts/full_ddl.sql` 同时包含完整建表语句和已知的增量补齐语句，并设计为可在
MariaDB 10.3 上重复执行。CI 会在与当前生产一致的 MariaDB 10.3.28 临时实例中验证
空库执行、再次执行、从旧结构
升级以及升级后再次执行。正式发布包会记录 SQL 的 SHA-256，服务器在切换新版本前
校验并执行它；执行失败时不会激活新应用版本。

这个自动脚本只允许向后兼容的扩展：新增表、新增可空列、新增带确定默认值的
非空列和新增索引。`DROP`、`TRUNCATE`、`RENAME`、缩窄类型、将已有列改为
`NOT NULL` 等破坏性 DDL 必须使用独立的维护脚本，在备份、恢复演练和维护窗口中人工执行。
MariaDB 的 DDL 可能隐式提交，
所以应用版本回滚不会撤销已经成功执行的数据库变更。

文件前部的完整建表语句作为已经审计的线上基线保留，不再因后续功能重写。以后新增
表、字段或索引时，直接在文件末尾按发布顺序追加可重复执行的 `CREATE TABLE IF NOT
EXISTS` 或 `ALTER TABLE ... ADD ... IF NOT EXISTS`；已经发布过的增量语句不得删除或
改写。

数据库迁移账号和密码只保存在服务器的 root-only 配置中，不进入 GitHub、发布包
或应用 `.env`。生产应用账号应仅保留业务所需的 DML 权限。

### 3. 运行

```bash
go run cmd/main.go
```

服务监听 `http://localhost:{APP_PORT}`。`Ctrl+C` 触发优雅关闭。

也可使用 Makefile：

```bash
make run       # 本地启动
make test      # 运行测试
make vet       # 静态检查
make up        # Docker 启动
make down      # 停止 Docker 服务
```

### 测试原则

- 以公开函数、接口和 HTTP 行为为测试边界，优先使用 `xxx_test` 外部测试包。
- 不以覆盖每个私有函数为目标；私有实现重构不应迫使契约测试跟着修改。
- 数据库 Adapter 的行为通过 Repository 公开接口验证；MySQL 专属错误码应由真实 MySQL 集成测试覆盖，而不是直接调用私有错误转换函数。
- 本项目统一将测试放在 `tests/`，按被测层或包分目录，并使用 `xxx_test` 外部测试包验证公开契约。

### 持续集成与发布包

`.github/workflows/ci.yml` 在 Pull Request 和 `main` 更新时分别执行后端测试、
`go vet`、真实 Redis 的淘汰/AOF 策略测试、Linux/amd64 编译，以及前端类型检查和
生产构建。`Backend` 与 `Frontend` 是分支保护使用的稳定检查名称。

只有可信的 `main` 运行会继续执行 `Package`：它不会重新构建，而是把同一次
运行中已经通过检查的后端二进制、前端构建产物和已验证的 `full_ddl.sql` 组合成与
完整 Git commit SHA 绑定的不可变发布包。发布包不含 `.env`、数据库数据、Redis
数据、Nginx、systemd、数据库凭据或 TLS 密钥，也不包含服务器上的部署脚本或
配置文件。

### Redis 生命周期封装

`internal/redisstore` 只扩展配置、连接池、启动 `PING` 和幂等关闭，不重复包装
go-redis 的各类命令。`*redisstore.Client` 本身实现 `redis.UniversalClient`，可以直接
调用 String、Hash、List、Set、ZSet、Stream、Lua、Pipeline、订阅等完整 API。
向 Service 注入时，构造参数使用更窄的官方 `redis.Cmdable`，避免把 `Close` 纳入
Service 的依赖契约。

```go
startupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
defer cancel()

redisStores, err := redisstore.OpenStores(
	startupCtx,
	redisstore.StoresConfig{
		Persist: redisstore.Config{Addr: cfg.RedisPersistAddr, Password: cfg.RedisPersistPass},
		LRU:     redisstore.Config{Addr: cfg.RedisLRUAddr, Password: cfg.RedisLRUPass},
	},
)
if err != nil {
	return err
}
defer redisStores.Close()

persistRedis := redisStores.Persist
lruRedis := redisStores.LRU
```

向业务层接入 Redis 时按数据性质显式选择实例。Token 撤销使用 `persistRedis`。
帖子、热榜、搜索、点赞、评论和公开用户资料共享由 `lruRedis` 创建的 `PostCountCache`。

```go
type PersistentStateService struct {
	redis redis.Cmdable
}

func NewPersistentStateService(persistRedis redis.Cmdable) *PersistentStateService {
	return &PersistentStateService{redis: persistRedis}
}

postCountCache := cache.NewPostCountCache(lruRedis)
```

依赖链为 `main → redisstore.OpenStores/Close → cache/module → service`；两个客户端均由
`main` 通过 `OpenStores` 创建、核验角色并统一幂等关闭。任一实例连接或启动角色检查
失败都会清理已打开的连接并拒绝启动。Service 不创建或关闭连接。Persist Redis 注入
Token 撤销 Service 和认证中间件。LRU Redis 缓存可重建的帖子与互动数据，
运行期 `/readyz` 检查数据库和 Persist Redis。

#### Token 撤销

Persist Redis 当前用于 Token 撤销。登录生成的 JWT 包含独立 JTI；
`POST /api/logout` 会将当前 JTI 写入 `mybbs:v1:auth:revoked:{jti}`，
TTL 等于 Token 剩余有效期。当前 Token 立即失效，其他登录会话不受影响。
Persist Redis 不可用时认证请求返回 503；旧版本签发的无 JTI Token 需重新登录。

## 接口一览

| 方法 | 路径 | 认证 | 说明 |
|---|---|---|---|
| GET | `/livez` | 否 | 进程存活检查，不访问外部依赖 |
| GET | `/readyz` | 仅本机 | 服务就绪检查，限定时间内检查 MySQL 和 Persist Redis；公网统一隐藏为 404 |
| POST | `/api/register/email-code` | 否 | 校验用户名、邀请码和邮箱，申请注册验证码 |
| POST | `/api/register` | 否 | 使用邀请码、验证编号及邮箱验证码完成注册 |
| POST | `/api/login` | 否 | 登录，返回带独立 JTI 的 Token |
| POST | `/api/logout` | 是 | 立即撤销当前 Token |
| POST | `/api/user/password` | 是 | 使用原密码修改自己的密码；禁言账号也可使用，成功后全部既有 JWT 失效 |
| POST | `/api/user/email/code` | 是 | 用当前密码申请首次绑定邮箱的验证码 |
| POST | `/api/user/email/bind` | 是 | 用验证编号和邮箱验证码完成绑定 |
| POST | `/api/invitations` | 是 | 注册满 7 天或曾成功发布过帖子后，生成一个单次使用邀请码；帖子后续转私密或删除不收回资格 |
| GET | `/api/user/me` | 是 | 当前登录用户资料 |
| POST | `/api/user/profile` | 是 | 修改昵称/介绍 |
| POST | `/api/user/avatar` | 是 | 修改头像 HTTPS 链接；每 24 小时最多一次，空链接恢复默认头像 |
| GET | `/api/search` | 否 | 搜索用户和公开帖子，支持 `q`/`scope`/`pageNo`/`pageSize` |
| GET | `/api/posts` | 否 | 广场（公开帖，支持 `pageNo`/`pageSize`） |
| GET | `/api/posts/hot` | 否 | 今日最热榜单（最多 10 篇） |
| GET | `/api/posts/:id` | 可选 | 详情（仅公开帖；带 Token 时返回 `is_liked`） |
| POST | `/api/posts/create` | 是 | 发帖 |
| POST | `/api/posts/update/:id` | 是 | 修改（作者） |
| POST | `/api/posts/del/:id` | 是 | 删除（作者或管理员） |
| POST | `/api/posts/pin/:id` | 管理员 | 兼容旧客户端：置顶公开帖子 1 天 |
| POST | `/api/posts/pin/:id/duration` | 管理员 | 选择置顶期限；JSON `duration` 支持 `day` / `week` / `month`（30 天）/ `permanent` |
| POST | `/api/posts/unpin/:id` | 管理员 | 提前取消置顶 |
| POST | `/api/posts/visible/:id` | 是 | 设置可见性 |
| POST | `/api/users/:id/mute` | 管理员 | 禁言普通用户 |
| POST | `/api/users/:id/unmute` | 管理员 | 解除普通用户禁言 |
| POST | `/api/users/:id/reset-password` | 管理员 | 将普通用户密码重置为其用户名；管理员账号不可重置 |
| POST | `/api/messages` | 是 | 向管理员提交留言；禁言账号也可用于申诉 |
| GET | `/api/messages` | 是 | 分页查看当前用户自己的历史留言 |
| GET | `/api/admin/messages` | 管理员 | 分页查看全部用户留言 |
| GET | `/api/notifications/replies` | 是 | 当前用户收到的通知，按通知 ID 倒序。`kind` 为 `post_comment`（评论了我的帖子）或 `comment_reply`（回复了我的评论）。可传 `before` 和 `pageSize` |
| GET | `/api/notifications/unread-count` | 是 | 仍可查看的未读评论和回复通知总数 |
| PUT | `/api/notifications/:id/read` | 是 | 将自己的回复通知标为已读，支持重复调用 |
| POST | `/api/user/posts` | 是 | 我的帖子（支持 `pageNo`/`pageSize`） |
| GET | `/api/posts/:id/comments` | 否 | 评论列表（公开帖，分页） |
| GET | `/api/posts/:id/comments/context` | 否 | 定位到一条公开评论，或从当前窗口向前、向后续读 |
| POST | `/api/posts/:id/comments/create` | 是 | 发表评论或回复同帖的某层评论，返回已保存的评论 |
| POST | `/api/comments/del/:id` | 是 | 删除评论（评论作者） |
| PUT | `/api/posts/:id/like` | 是 | 确保当前用户已点赞（幂等） |
| DELETE | `/api/posts/:id/like` | 是 | 确保当前用户未点赞（幂等） |

点赞接口使用目标状态语义：重复 `PUT` 或重复 `DELETE` 均不会反转当前状态；旧的
`POST /api/posts/:id/like` 已移除并返回 `405 Method Not Allowed`。

认证 Header：`Authorization: Bearer <token>`

健康检查成功返回 `200 {"status":"ok"}`；MySQL 或 Persist Redis 不可用或检查超时，
`/readyz` 返回 `503 {"status":"unavailable"}`。LRU Redis 用于可回源的互动计数缓存，
运行期故障按缓存未命中处理，因此不纳入 `/readyz`。`/readyz` 只接受 loopback 客户端；
通过本机 Nginx 转发的公网请求仍按真实客户端 IP 判断并返回 404。生产监控应直接请求
`http://127.0.0.1:{APP_PORT}/readyz`。

退出当前会话：

```bash
curl -X POST http://localhost:8080/api/logout \
  -H 'Authorization: Bearer <token>'
```

分页查询（广场 / 我的帖子）：

```text
GET  /api/posts?pageNo=1&pageSize=10
POST /api/user/posts?pageNo=1&pageSize=10
```

响应 `data`：

```json
{
  "list": [],
  "pageNo": 1,
  "pageSize": 10,
  "hasMore": true
}
```

默认 `pageNo=1`，`pageSize=10`，`pageSize` 上限 50；分页起始位置（`(pageNo-1)*pageSize`）上限为 5000。非正整数、非数字或超过上限返回 400。
客户端根据 `hasMore` 决定是否继续下拉加载，无需 total；到达允许的最深分页时，
即使本页刚好填满也会返回 `hasMore=false`，不会引导客户端请求必然被拒绝的下一页。
帖子列表项只返回标题、作者、可见性和互动计数等摘要字段，不返回 `content`；需要正文时调用 `GET /api/posts/:id`。
广场会把尚未到期的置顶帖排在普通帖子之前；列表和详情通过 `is_pinned`、
`pinned_until` 和 `is_permanent` 表示当前置顶状态。限时置顶到期后统一返回
`false`、`null`、`false`；永久置顶可由管理员主动取消。

禁言是只读限制，不是封号：密码正确时仍可登录，既有 Token 也可继续用于读取
`/api/user/me`、`/api/user/posts`、`/api/messages` 和公开内容，并可正常退出。留言是
禁言用户的申诉通道，因此仍可调用 `POST /api/messages`；修改密码属于账号安全操作，
禁言用户也可调用 `POST /api/user/password`。其他业务写接口统一返回
`40303`，包括帖子发布/修改/删除/可见性/置顶、评论、点赞、邀请码、头像和资料修改，
以及管理员操作。

自助修改密码提交 `{ "old_password": "原密码", "new_password": "新密码" }`。密码按原样
比较，不自动去除首尾空格；新密码必须为 6～64 个字符且 UTF-8 编码不超过 72 字节，
并且不能与原密码相同。修改成功不签发替代 Token，而是递增用户会话版本，使该账号
此前签发的全部 JWT（包括发起修改的当前 Token）立即失效，用户需要使用新密码重新登录。

留言提交 body 为 `{ "content": "..." }`，去除首尾空白后必须为 1～2000 个字符。
用户只能按时间倒序查看自己的留言；只有配置中的活动管理员可分页查看全部留言。

管理员重置密码是临时人工恢复能力：目标用户的新密码会变为公开用户名，重置会递增
用户会话版本，使此前签发的 JWT 全部失效。由于用户名本身公开，它仍不应作为长期
生产级账号恢复方案；上线环境应继续演进为高熵一次性凭据和首次登录强制改密。

今日最热从应用本地时区的昨日 00:00 到明日 00:00 之间发布的公开帖子中选取，
服务端按 `评论数 × 0.600 + 点赞数 × 0.400` 计算三位小数热度。排序依次为热度、
评论数、发布时间和帖子 ID 降序；最多返回 10 篇，不使用更早的帖子补位，空榜返回
`list: []`。前端展示榜单顺序及评论、点赞数量，不展示热度数值。

全局搜索：

```text
GET /api/search?q=Go&scope=all&pageNo=1&pageSize=10
```

`q` 去除并合并空白后为 2～50 个字符；`scope` 支持 `all`（默认）、`users`、
`posts`。搜索分页大小上限为 20、起始位置上限为 1000。响应将用户和公开帖子
放在两个独立分页对象中；私密帖、软删除记录和帖子完整正文不会返回。搜索查询
超过 `SEARCH_TIMEOUT` 时返回 503，超过独立搜索额度时返回 429。

设置可见性 body：

```json
{ "visible": 0 }
```

更新帖子 body（部分更新，至少传一个字段；未传字段保持不变）：

```json
{ "title": "新标题" }
```

`title` 或 `content` 不能是空字符串或仅空白字符。

帖子详情 `data`：

```json
{
  "post": { "id": 1, "title": "...", "user": { "id": 1, "username": "..." } },
  "like_count": 3,
  "comment_count": 5,
  "is_liked": false
}
```

发表评论 body：

```json
{ "content": "说得对" }
```

回复同帖的某层评论时，加上目标评论 ID。例如：

```json
{ "content": "我在手机上也遇到了", "reply_to_comment_id": 456 }
```

成功响应的 `data` 与评论列表中的单条记录结构一致。顶层评论的 `reply_to` 为 `null`。回复的 `reply_to` 包含 `id`、`deleted`、`user` 和最多 80 个字符的 `excerpt`。删除原评论后，已有回复保留，引用变成 `{"id":456,"deleted":true,"user":null,"excerpt":""}`。回复目标必须属于同一公开帖且仍可见。列表和定位接口都能返回父评论摘要，无需拉取整串讨论。

评论分享链接使用 `/post/123#comment-456`。详情页调用
`GET /api/posts/123/comments/context?commentId=456`，一次读取目标和前后各最多 10 条评论。
`data.list` 按创建时间和 ID 升序，`data.before` 和 `data.after` 是可选的续读游标。
将对应游标作为 `before` 或 `after` 传给同一接口，可沿该方向再读取最多 20 条。
每次仅传 `commentId`、`before`、`after` 中的一个。合并续读结果时仅更新本次方向的游标；
该游标为 `null` 表示已到尽头。目标评论删除或不属于指定公开帖时，普通帖子链接仍可打开。

点赞与取消点赞响应 `data`：

```json
{ "liked": true, "like_count": 4 }
```

## 后续计划

- ☑ 公开浏览 LRU 缓存，覆盖详情、广场、热榜、评论、搜索、作者和互动计数
- □ 用线上慢查询和接口耗时复核缓存收益
- □ 提高边界场景测试覆盖率
- □ OpenAPI / Swagger

## 反馈

欢迎交流学习心得；发现问题可提 Issue / PR。  
本项目主要用于个人学习，不计划直接用于生产环境。
