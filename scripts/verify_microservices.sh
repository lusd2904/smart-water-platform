#!/usr/bin/env bash
set -euo pipefail
root_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root_dir"
cleanup() {
  rm -rf backend/.microservice-bin
}
trap cleanup EXIT INT TERM

docker compose -f docker-compose.microservices.yml config --quiet
if [[ "${1:-}" == "--smoke" ]]; then
  (
    cd backend
    go test ./internal/micro ./internal/microboot ./cmd/gateway
    mkdir -p .microservice-bin
    go build -o .microservice-bin/sw-gateway ./cmd/gateway
    for svc in auth-work supply cis wwtp drainage hydro rural eam-scm hse-env finance-proj dataplatform ai-public; do
      go build -o ".microservice-bin/sw-svc-$svc" "./cmd/svc-$svc"
    done
  )
fi
