#!/usr/bin/env sh
# Run the full test suite: Go unit tests + frontend typecheck/build.
# Usage: scripts/test.sh [--backend|--frontend]
set -eu

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# Go may not be on PATH in Git Bash (CLAUDE.md: default install location).
if ! command -v go >/dev/null 2>&1 && [ -d "/c/Program Files/Go/bin" ]; then
  PATH="$PATH:/c/Program Files/Go/bin"
fi

MODE="${1:-all}"
FAILED=0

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

case "$MODE" in
  --backend)  run_backend ;;
  --frontend) run_frontend ;;
  all|*)      run_backend && run_frontend ;;
esac || FAILED=1

if [ "$FAILED" -eq 0 ]; then
  echo ">> All checks passed"
else
  echo "!! Test suite failed"
fi
exit $FAILED
