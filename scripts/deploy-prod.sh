#!/usr/bin/env sh
# Deploy the NextReach app to Vercel production:
#   run the test suite (unit + frontend build, plus integration when Docker is up),
#   then `vercel deploy --prod`, then verify /api/health on the live URL.
# Requires the linked project (.vercel/project.json) and a logged-in Vercel CLI
# (`vercel login`); falls back to npx when the CLI is not installed.
# Usage: scripts/deploy-prod.sh [--skip-tests]

set -eu

PROD_URL="${PROD_URL:-https://nextreach-case.vercel.app}"
HEALTH_ATTEMPTS=30
HEALTH_INTERVAL_SECONDS=2

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

if command -v vercel >/dev/null 2>&1; then
  VERCEL="vercel"
else
  echo ">> Vercel CLI not found - using npx (install with: npm i -g vercel)"
  VERCEL="npx --yes vercel"
fi

if [ "${1:-}" = "--skip-tests" ]; then
  echo ">> --skip-tests: deploying without running the test suite"
else
  sh scripts/test.sh
  if docker info >/dev/null 2>&1; then
    sh scripts/test.sh --integration
  else
    echo ">> Docker not running - skipping the integration suite"
  fi
fi

if [ -n "$(git status --porcelain)" ]; then
  echo ">> WARNING: uncommitted changes in the working tree will be deployed"
fi

echo ">> Deploying to Vercel production"
DEPLOY_URL="$($VERCEL deploy --prod --yes)"
echo ">> Deployment created: $DEPLOY_URL"

printf ">> Waiting for health at %s" "$PROD_URL/api/health"
attempt=0
while [ $attempt -lt $HEALTH_ATTEMPTS ]; do
  if curl -fsS "$PROD_URL/api/health" >/dev/null 2>&1; then
    echo ""
    echo ">> Healthy: $PROD_URL"
    echo ">> Admin:   $PROD_URL/admin"
    exit 0
  fi
  attempt=$((attempt + 1))
  printf "."
  sleep "$HEALTH_INTERVAL_SECONDS"
done

echo ""
echo "!! Production did not become healthy - inspect with: vercel logs $DEPLOY_URL"
exit 1
