#!/usr/bin/env bash
# Smoke test for n8n. Usage: ./smoke.sh https://<host>
# Waits up to WAIT_SECONDS (default 240) for readiness, which needs the database.
set -euo pipefail

BASE_URL="${1:-${BASE_URL:-}}"
if [ -z "$BASE_URL" ]; then
  echo "usage: $0 BASE_URL" >&2
  exit 2
fi
BASE_URL="${BASE_URL%/}"
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

code() { curl -s -o /dev/null --max-time 10 -w '%{http_code}' "$1" || true; }

deadline=$((SECONDS + ${WAIT_SECONDS:-240}))
until [ "$(code "$BASE_URL/healthz/readiness")" = "200" ]; do
  [ "$SECONDS" -lt "$deadline" ] || fail "/healthz/readiness did not return 200"
  sleep 3
done
pass "/healthz/readiness -> 200 (database connected and migrated)"

[ "$(code "$BASE_URL/healthz")" = "200" ] || fail "/healthz"
pass "/healthz -> 200"

settings="$(curl -sS --fail --max-time 10 "$BASE_URL/rest/settings")" || fail "/rest/settings"
grep -q '"showSetupOnFirstLoad":false' <<<"$settings" || fail "no owner account: anyone with the URL can claim it"
pass "the owner account exists"
echo "ALL PASS"
