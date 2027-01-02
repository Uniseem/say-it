#!/usr/bin/env bash
set -euo pipefail

# Use a disposable project and volume on the dedicated image runner.
export COMPOSE_PROJECT_NAME="sayit-check-${GITHUB_RUN_ID:-$$}"
export SAYIT_PORT=27864
trap 'docker compose down -v --remove-orphans || true' EXIT
docker compose config --quiet
docker compose up -d --pull never --wait --wait-timeout 90
docker compose port server 27863 | grep -Fx "127.0.0.1:$SAYIT_PORT"
docker compose exec -T server sh -ec '
  test "$(id -u)" = 10001
  test -w /data
  test -s /etc/ssl/certs/ca-certificates.crt
  ./codex --version
  wget -qO- http://127.0.0.1:27863/api/status | grep -q "\"deployment\":\"compose\""
  wget -qO- http://127.0.0.1:27863/ | grep -q "<html"
  password=$(cat /proc/sys/kernel/random/uuid)
  wget -qO- --header="Content-Type: application/json" --post-data="{\"Setup\":true,\"Password\":\"$password\"}" http://127.0.0.1:27863/api/login | grep -q "\"token\""
'
docker compose down
docker compose up -d --pull never --wait --wait-timeout 90
docker compose exec -T server wget -qO- http://127.0.0.1:27863/api/status | grep -q '"setup":false'
echo 'PASS: imported image, Compose, custom port, CLI runtime and persistent setup'
