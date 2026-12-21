#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
PIDS=""
cleanup() {
  local status=$?
  trap - EXIT INT TERM
  if (( status != 0 )); then
    for log in "$TMP_DIR"/*.log; do
      if [[ -f "$log" ]]; then echo "--- $(basename "$log") ---" >&2; tail -n 30 "$log" >&2; fi
    done
  fi
  for pid in $PIDS; do kill "$pid" 2>/dev/null || true; done
  for pid in $PIDS; do wait "$pid" 2>/dev/null || true; done
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$ROOT"
echo '检查 Docker Compose 配置…'
docker compose -f docker-compose.microservices.yml config --quiet
BACKEND="$ROOT/backend"
for target in gateway svc-auth-work svc-supply svc-drainage; do
  echo "编译目标：$target …"
  (cd "$BACKEND" && go build -o "$TMP_DIR/$target" "./cmd/$target")
done
JWT_SECRET='T63-05-live-smoke-secret-2026-strong-enough'
DB_FILE="$TMP_DIR/live-smoke.sqlite"
start_service() {
  local name="$1" port="$2"
  (cd "$BACKEND" && env SW_DB_DRIVER=sqlite SW_DSN="$DB_FILE" SW_JWT_SECRET="$JWT_SECRET" SW_SEED_DEMO=false SW_CACHE_DRIVER=memory SW_SVC_ADDR=":$port" "$TMP_DIR/$name") >"$TMP_DIR/$name.log" 2>&1 &
  PIDS="$PIDS $!"
}
start_gateway() {
  (cd "$BACKEND" && env SW_GATEWAY_ADDR=:28080 \
    SW_GW_SVC_AUTH_WORK=http://127.0.0.1:28101 \
    SW_GW_SVC_SUPPLY=http://127.0.0.1:28102 \
    SW_GW_SVC_DRAINAGE=http://127.0.0.1:28105 \
    "$TMP_DIR/gateway") >"$TMP_DIR/gateway.log" 2>&1 &
  PIDS="$PIDS $!"
}
echo '启动真实微服务进程…'
start_service svc-auth-work 28101
start_service svc-supply 28102
start_service svc-drainage 28105
start_gateway
wait_http() {
  local url="$1" name="$2" attempts=0
  while (( attempts < 60 )); do
    if curl --silent --show-error --output /dev/null --fail "$url" 2>/dev/null; then echo "$name 就绪：$url"; return 0; fi
    sleep 1
    ((attempts+=1))
  done
  echo "$name 未在 60 秒内就绪" >&2
  return 1
}
wait_http http://127.0.0.1:28101/readyz svc-auth-work
wait_http http://127.0.0.1:28102/readyz svc-supply
wait_http http://127.0.0.1:28105/readyz svc-drainage
wait_http http://127.0.0.1:28080/healthz gateway
echo '验证网关拓扑包含 13 个微服务…'
TOPOLOGY="$TMP_DIR/topology.json"
curl --silent --show-error --fail http://127.0.0.1:28080/api/gateway/services -o "$TOPOLOGY"
python3 - "$TOPOLOGY" <<'PY'
import json, sys
with open(sys.argv[1], encoding='utf-8') as f:
    payload = json.load(f)
services = payload.get('services', [])
assert len(services) == 13, f"拓扑服务数量应为 13，实际 {len(services)}"
print(f"拓扑断言通过：{len(services)} 个微服务")
PY
http_code() { curl --silent --show-error --output /dev/null --write-out '%{http_code}' "$1" || true; }
GATEWAY_STATUS="$(http_code 'http://127.0.0.1:28080/api/biz/supply-plant/plant-logs')"
[[ "$GATEWAY_STATUS" == 401 ]] || { echo "经网关供水路径应返回 401，实际 $GATEWAY_STATUS" >&2; exit 1; }
echo '网关供水路由通过：未登录返回 401，已成功转发'
STATUS="$(http_code 'http://127.0.0.1:28105/api/biz/supply-plant/plant-logs')"
[[ "$STATUS" == 404 ]] || { echo "排水服务错误接受供水路径：HTTP $STATUS" >&2; exit 1; }
STATUS="$(http_code 'http://127.0.0.1:28102/api/biz/drainage-maint/records')"
[[ "$STATUS" == 404 ]] || { echo "供水服务错误接受排水路径：HTTP $STATUS" >&2; exit 1; }
STATUS="$(http_code 'http://127.0.0.1:28102/api/biz/t41-drainage/qa')"
[[ "$STATUS" == 404 ]] || { echo "供水服务错误接受 T41 排水路径：HTTP $STATUS" >&2; exit 1; }
echo '跨域隔离通过：错投供水/排水路径均返回 404'
echo '真实微服务联调冒烟全部通过（4 个进程、13 服务拓扑、网关转发、跨域隔离）。'
