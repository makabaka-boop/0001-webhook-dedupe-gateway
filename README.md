# Webhook 网关：签名校验与幂等去重

纯后端 API + 轻量管理页的 Webhook 网关。接收外部系统的 HTTP Webhook 回调，
完成协议解析、HMAC-SHA256 签名校验、时间戳容差校验与幂等去重，将异构载荷
规范化为统一事件结构并持久化到 SQLite；失败事件进入失败队列，支持指数退避
自动重放与页面手动重放。

## 特性

- 按来源校验 HMAC-SHA256/SHA1/SHA512 签名、时间戳容差与必填字段
- `(source, event_id)` 幂等去重，重复投递返回首次结果
- 规范化载荷，统一事件结构落库
- 失败队列可配置指数退避自动重放，页面手动重放
- 投递日志与重放历史全程留痕
- 来源配置管理（增改/停用/密钥轮换）与配置变更审计日志
- 事件检索分页（来源/状态/时间范围）
- 固定窗口限流中间件与 Prometheus 指标
- SQLite 单文件持久化（WAL + busy_timeout）
- 内嵌迁移 SQL，启动幂等建表
- 优雅退出

## 核心 API

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/webhooks/{source}` | 投递 Webhook 事件 |
| GET  | `/api/events/{id}` | 查询事件全量 + 投递/重放 |
| POST | `/api/events/{id}/replay` | 手动重放失败事件 |
| GET  | `/healthz` | 健康检查 |
| GET  | `/api/events` | 事件列表（分页/筛选：source/status/from/to/page/size） |
| GET/POST | `/api/sources` | 来源列表 / 新增来源 |
| GET/PUT | `/api/sources/{id}` | 查询 / 修改来源（含停用/启用） |
| POST/PUT | `/api/sources/{id}/rotate` | 轮换密钥 |
| GET  | `/api/stats` | 统计看板 |
| GET  | `/api/audit` | 配置变更审计日志（分页） |
| GET  | `/metrics` | Prometheus 指标（文本格式） |

## 本地运行

```bash
# 依赖
go mod tidy

# 启动（默认监听 8080）
go run ./cmd/server

# 指定端口与数据库
PORT=9000 DB_PATH=./data.db go run ./cmd/server
```

管理页：<http://localhost:8080/>

## 冒烟测试

```bash
bash scripts/smoke_test.sh
```

脚本会编译、后台启动服务监听 8080、请求 `/healthz`、投递一条合法签名
webhook、重复投递验证去重，最后 trap 清理进程与临时数据。

## Docker

镜像同时兼容 `linux/arm64` 与 `linux/amd64`，并 `EXPOSE 8080`。

```bash
docker build -t webhook-gateway .
docker run -p 8080:8080 webhook-gateway
```

## 投递示例

```bash
SECRET="test-secret"
BODY='{"event_id":"evt-1","type":"payment","amount":100}'
TS=$(date +%s)
SIG=$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $NF}')

curl -X POST http://localhost:8080/webhooks/payments \
  -H "X-Signature: $SIG" \
  -H "X-Timestamp: $TS" \
  -H "Content-Type: application/json" \
  -d "$BODY"
```

默认内置一个演示来源 `payments`（密钥 `test-secret`），可在页面或 API 中新增更多来源。

## 项目结构

```
cmd/server        入口、依赖装配、优雅退出
internal/config   环境变量加载
internal/model    实体与状态常量
internal/store    SQLite 仓储（含审计、指标）
internal/verify   签名算法工厂与时间戳校验
internal/normalize 载荷规范化
internal/service  ingest/replay/source/stats/audit 业务
internal/queue    失败队列与可配置退避 worker
internal/httpserver 路由、日志与优雅退出
internal/handler  HTTP 处理与参数校验
internal/middleware 限流中间件
internal/metrics  Prometheus 指标
web               静态管理页（不计入 Go 规模）
```

## 测试

```bash
go test ./...
```

## 环境变量

- `PORT`（默认 `8080`）
- `DB_PATH`（默认 `webhook.db`）
- `RETRY_INTERVAL_SECONDS`（默认 `10`）
- `MAX_RETRIES`（默认 `5`）
- `RATE_LIMIT`（默认 `100`）
- `RATE_LIMIT_WINDOW_SECONDS`（默认 `60`）
- `BACKOFF_BASE_SECONDS`（默认 `1`）
- `BACKOFF_MAX_SECONDS`（默认 `300`）
