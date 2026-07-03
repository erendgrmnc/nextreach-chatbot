#!/usr/bin/env sh
# Run the full test suite: Go unit tests + frontend typecheck/build.
# Usage: scripts/test.sh [--backend|--frontend|--integration]
#   --integration provisions an ephemeral Postgres container and runs the
#   go test -tags integration suite against it (always cleaned up).
set -eu

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# Go may not be on PATH in Git Bash (CLAUDE.md: default install location).
if ! command -v go >/dev/null 2>&1 && [ -d "/c/Program Files/Go/bin" ]; then
  PATH="$PATH:/c/Program Files/Go/bin"
fi

MODE="${1:-all}"
FAILED=0

TESTDB_CONTAINER="nextreach-testdb"
TESTDB_PORT="54329"
TESTDB_URL="postgres://postgres:test@localhost:${TESTDB_PORT}/nextreach_test?sslmode=disable"
TESTDB_READY_ATTEMPTS=30

run_backend() {
  echo ">> Backend: go vet + go test ./..."
  go vet ./...
  go test ./... -count=1
}

run_frontend() {
  echo ">> Frontend: typecheck + production build"
  cd frontend
  if [ ! -d node_modules ]; then
    echo ">> node_modules missing - running npm install"
    npm install --no-fund --no-audit
  fi
  npm run build
  cd "$REPO_ROOT"
}

remove_testdb() {
  docker rm -f "$TESTDB_CONTAINER" >/dev/null 2>&1 || true
}

run_integration() {
  echo ">> Integration: ephemeral Postgres + go test -tags integration"
  remove_testdb # a leftover container from an aborted run would collide
  trap remove_testdb EXIT INT TERM
  docker run -d --rm --name "$TESTDB_CONTAINER" \
    -e POSTGRES_PASSWORD=test -e POSTGRES_DB=nextreach_test \
    -p "${TESTDB_PORT}:5432" postgres:16-alpine >/dev/null

  # -h 127.0.0.1 skips initdb's socket-only bootstrap server, so readiness
  # means the real server is accepting TCP connections.
  ready=0
  attempt=0
  while [ "$attempt" -lt "$TESTDB_READY_ATTEMPTS" ]; do
    if docker exec "$TESTDB_CONTAINER" pg_isready -h 127.0.0.1 -U postgres -d nextreach_test >/dev/null 2>&1; then
      ready=1
      break
    fi
    attempt=$((attempt + 1))
    sleep 1
  done
  if [ "$ready" -ne 1 ]; then
    echo "!! test database never became ready"
    return 1
  fi

  TEST_DATABASE_URL="$TESTDB_URL" go test -tags integration -count=1 ./internal/integration/...
}

case "$MODE" in
  --backend)     run_backend ;;
  --frontend)    run_frontend ;;
  --integration) run_integration ;;
  all|*)         run_backend && run_frontend ;;
esac || FAILED=1

if [ "$FAILED" -eq 0 ]; then
  echo ">> All checks passed"
else
  echo "!! Test suite failed"
fi
exit $FAILED
