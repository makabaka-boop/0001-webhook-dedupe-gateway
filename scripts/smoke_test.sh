#!/usr/bin/env bash
set -euo pipefail

# Webhook 网关冒烟测试：编译、后台启动、健康检查、合法投递、幂等去重、
# 最后清理进程与临时数据。

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

PORT="${PORT:-8080}"
DB_FILE="$(mktemp -d)/smoke.db"
SERVER_PID=""
BIN="$(mktemp -d)/webhook-gateway"

cleanup() {
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$(dirname "$DB_FILE")" "$(dirname "$BIN")" 2>/dev/null || true
}
trap cleanup EXIT

echo "==> 编译服务"
CGO_ENABLED=1 go build -o "$BIN" ./cmd/server

echo "==> 启动服务 (port=$PORT)"
DB_PATH="$DB_FILE" PORT="$PORT" "$BIN" &
SERVER_PID=$!

# 等待服务就绪
for _ in $(seq 1 50); do
  if curl -sf "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
done

echo "==> 健康检查"
HEALTH="$(curl -sf "http://127.0.0.1:$PORT/healthz")"
echo "    healthz => $HEALTH"
if ! echo "$HEALTH" | grep -q '"status":"ok"'; then
  echo "FAIL: /healthz 未返回 ok" >&2
  exit 1
fi

SECRET="test-secret"
TS="$(date +%s)"
BODY='{"event_id":"smoke-1","type":"payment","amount":100}'
SIG="$(printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $NF}')"

echo "==> 投递合法签名 webhook"
RESP1="$(curl -sf -X POST "http://127.0.0.1:$PORT/webhooks/payments" \
  -H "X-Signature: $SIG" \
  -H "X-Timestamp: $TS" \
  -H "Content-Type: application/json" \
  -d "$BODY")"
echo "    首次投递 => $RESP1"
if ! echo "$RESP1" | grep -q '"status":"validated"'; then
  echo "FAIL: 首次投递未返回 validated" >&2
  exit 1
fi

echo "==> 重复投递验证去重"
RESP2="$(curl -sf -X POST "http://127.0.0.1:$PORT/webhooks/payments" \
  -H "X-Signature: $SIG" \
  -H "X-Timestamp: $TS" \
  -H "Content-Type: application/json" \
  -d "$BODY")"
echo "    重复投递 => $RESP2"
if ! echo "$RESP2" | grep -q '"status":"duplicate"'; then
  echo "FAIL: 重复投递未返回 duplicate" >&2
  exit 1
fi

echo "==> 统计看板"
STATS="$(curl -sf "http://127.0.0.1:$PORT/api/stats")"
echo "    stats => $STATS"
if ! echo "$STATS" | grep -q '"today_total"'; then
  echo "FAIL: /api/stats 未返回 today_total" >&2
  exit 1
fi

echo "==> 来源管理"
SOURCES="$(curl -sf "http://127.0.0.1:$PORT/api/sources")"
echo "    sources => $SOURCES"
if ! echo "$SOURCES" | grep -q '"payments"'; then
  echo "FAIL: /api/sources 未返回内置来源 payments" >&2
  exit 1
fi

echo "==> 新增来源并轮换密钥"
CREATE_RESP="$(curl -sf -X POST "http://127.0.0.1:$PORT/api/sources" \
  -H "Content-Type: application/json" \
  -d '{"name":"smoke-src","secret":"seed-secret","signature_algorithm":"sha512","timestamp_tolerance_seconds":60}')"
echo "    新增 => $CREATE_RESP"
SRC_ID="$(echo "$CREATE_RESP" | grep -o '"id":[0-9]*' | head -1 | cut -d: -f2)"
if [[ -z "$SRC_ID" ]]; then
  echo "FAIL: 新增来源未返回 id" >&2
  exit 1
fi
ROTATE_RESP="$(curl -sf -X POST "http://127.0.0.1:$PORT/api/sources/$SRC_ID/rotate" \
  -H "Content-Type: application/json" \
  -d '{"secret":"rotated-secret"}')"
echo "    轮换 => $ROTATE_RESP"

echo "==> 审计日志"
AUDIT="$(curl -sf "http://127.0.0.1:$PORT/api/audit")"
echo "    audit => $AUDIT"
if ! echo "$AUDIT" | grep -q '"total"'; then
  echo "FAIL: /api/audit 未返回 total" >&2
  exit 1
fi

echo "==> Prometheus 指标"
METRICS="$(curl -sf "http://127.0.0.1:$PORT/metrics")"
if ! echo "$METRICS" | grep -q 'webhook_requests_total'; then
  echo "FAIL: /metrics 未返回 webhook_requests_total" >&2
  exit 1
fi

echo "    SMOKE TEST PASSED"
