# Webhook 网关：签名校验与幂等去重（评测说明）

本项目是一个纯 Go 后端服务 + 轻量静态管理页（`web/` 目录为原生 HTML/JS/CSS，
无 `package.json`、无需 npm 构建）。接收外部系统的 HTTP Webhook 回调，完成协议
解析、HMAC-SHA256/SHA1/SHA512 签名校验、时间戳容差校验与 `(source, event_id)`
幂等去重，将异构载荷规范化为统一事件结构并持久化到 SQLite；失败事件进入失败
队列，支持指数退避自动重放与页面手动重放。

应用入口：`cmd/server/main.go`，模块名 `webhook-gateway`（Go 1.22）。

## 依赖说明

- 唯一第三方依赖为 `github.com/mattn/go-sqlite3`，使用 cgo，构建需要 C 工具链
  （镜像内已通过 `apt-get install gcc libc6-dev` 安装）。
- `web/` 目录是纯静态前端，不需要 Node.js/npm。

## 标准命令

```bash
# 编译（全部包，含入口与所有 internal 子包）
go build ./...

# 测试（含 handler/service/verify/queue/metrics 等单元测试）
go test ./...

# 运行（默认监听 8080，SQLite 落地到 webhook.db）
go run ./cmd/server

# 指定端口与数据库路径
PORT=9000 DB_PATH=./data.db go run ./cmd/server
```

启动后可访问：

- 管理页：<http://localhost:8080/>
- 健康检查：`GET /healthz`
- Prometheus 指标：`GET /metrics`

## 主要 API

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/webhooks/{source}` | 投递 Webhook 事件 |
| GET  | `/api/events/{id}` | 查询事件全量 + 投递/重放 |
| POST | `/api/events/{id}/replay` | 手动重放失败事件 |
| GET  | `/healthz` | 健康检查 |
| GET  | `/api/events` | 事件列表（分页/筛选） |
| GET/POST | `/api/sources` | 来源列表 / 新增来源 |
| GET/PUT | `/api/sources/{id}` | 查询 / 修改来源 |
| POST | `/api/sources/{id}/rotate` | 轮换密钥 |
| GET  | `/api/stats` | 统计看板 |
| GET  | `/api/audit` | 配置变更审计日志 |
| GET  | `/metrics` | Prometheus 指标 |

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

默认内置演示来源 `payments`（密钥 `test-secret`）。

## 环境变量

- `PORT`（默认 `8080`）
- `DB_PATH`（默认 `webhook.db`）
- `RETRY_INTERVAL_SECONDS`（默认 `10`）
- `MAX_RETRIES`（默认 `5`）
- `RATE_LIMIT`（默认 `100`）
- `RATE_LIMIT_WINDOW_SECONDS`（默认 `60`）
- `BACKOFF_BASE_SECONDS`（默认 `1`）
- `BACKOFF_MAX_SECONDS`（默认 `300`）

## 构建与验证镜像

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh webhook-gateway            # 默认 linux/amd64
./build_benzhi_docker.sh webhook-gateway linux/arm64  # M 系列芯片
docker run -it webhook-gateway:latest               # 进入 bash
```

容器内验证：

```bash
go version        # go1.22.x
go build ./...    # 应无 downloading ... 字样（依赖已离线）
go test ./...
```
