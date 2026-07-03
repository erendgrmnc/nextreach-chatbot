#!/usr/bin/env sh
# Deploy the NextReach app to local Docker Desktop:
#   Postgres 16 container + app container (built from Dockerfile.vercel).
# Idempotent - re-running replaces the app container and keeps the DB volume.
# Usage: scripts/deploy-local.sh [--fresh]   (--fresh drops the DB volume too)

set -eu

NETWORK="nextreach-net"
DB_CONTAINER="nextreach-db"
DB_VOLUME="nextreach-pgdata"
APP_CONTAINER="nextreach-app"
APP_IMAGE="nextreach-app:local"
HEALTH_ATTEMPTS=30

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# Optional .env: exports LLM_API_KEY etc. into the app container's env flags.
# Loaded before defaults so .env values win over them.
if [ -f .env ]; then
  echo ">> Loading .env"
  set -a
  . ./.env
  set +a
fi

APP_PORT="${APP_PORT:-8080}"
POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-nextreach-local}"
ADMIN_TOKEN="${ADMIN_TOKEN:-dev-admin-token}"
HEALTH_URL="http://localhost:${APP_PORT}/api/health"

if [ "${1:-}" = "--fresh" ]; then
  echo ">> --fresh: removing database volume"
  docker rm -f "$DB_CONTAINER" >/dev/null 2>&1 || true
  docker volume rm "$DB_VOLUME" >/dev/null 2>&1 || true
fi

echo ">> Building app image ($APP_IMAGE)"
docker build -f Dockerfile.vercel -t "$APP_IMAGE" .

echo ">> Ensuring network ($NETWORK)"
docker network inspect "$NETWORK" >/dev/null 2>&1 || docker network create "$NETWORK" >/dev/null

if ! docker ps --format '{{.Names}}' | grep -q "^${DB_CONTAINER}$"; then
  echo ">> Starting Postgres ($DB_CONTAINER)"
  docker rm -f "$DB_CONTAINER" >/dev/null 2>&1 || true
  docker run -d --name "$DB_CONTAINER" --network "$NETWORK" \
    -e POSTGRES_PASSWORD="$POSTGRES_PASSWORD" \
    -e POSTGRES_DB=nextreach \
    -v "$DB_VOLUME":/var/lib/postgresql/data \
    postgres:16-alpine >/dev/null
else
  echo ">> Postgres already running"
fi

echo ">> Starting app ($APP_CONTAINER) on port $APP_PORT"
docker rm -f "$APP_CONTAINER" >/dev/null 2>&1 || true
docker run -d --name "$APP_CONTAINER" --network "$NETWORK" \
  -p "$APP_PORT":8080 \
  -e PORT=8080 \
  -e DATABASE_URL="postgres://postgres:${POSTGRES_PASSWORD}@${DB_CONTAINER}:5432/nextreach?sslmode=disable" \
  -e ADMIN_TOKEN="$ADMIN_TOKEN" \
  ${LLM_API_KEY:+-e LLM_API_KEY="$LLM_API_KEY"} \
  ${LLM_BASE_URL:+-e LLM_BASE_URL="$LLM_BASE_URL"} \
  ${LLM_MODEL:+-e LLM_MODEL="$LLM_MODEL"} \
  ${LLM_REASONING_FORMAT:+-e LLM_REASONING_FORMAT="$LLM_REASONING_FORMAT"} \
  "$APP_IMAGE" >/dev/null

printf ">> Waiting for health"
attempt=0
while [ $attempt -lt $HEALTH_ATTEMPTS ]; do
  if curl -fsS "$HEALTH_URL" >/dev/null 2>&1; then
    echo ""
    echo ">> Healthy: $HEALTH_URL"
    echo ">> App:    http://localhost:${APP_PORT}"
    echo ">> Admin:  http://localhost:${APP_PORT}/admin  (token: $ADMIN_TOKEN)"
    [ -z "${LLM_API_KEY:-}" ] && echo ">> LLM_API_KEY unset - running with the keyless mock adapter"
    exit 0
  fi
  attempt=$((attempt + 1))
  printf "."
  sleep 2
done

echo ""
echo "!! App did not become healthy - recent logs:"
docker logs --tail 40 "$APP_CONTAINER"
exit 1
