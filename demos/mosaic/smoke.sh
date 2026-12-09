#!/usr/bin/env bash
# Smoke test: healthz, the page, 24 tiles with a pod and a colour, tile id bounds, method check,
# security headers, the number of distinct pods, and optionally the palette name.
# Usage: BASE_URL=http://localhost:8000 [EXPECT_PODS=2] [EXPECT_PALETTE=sunset] ./smoke.sh
# EXPECT_PODS defaults to 1: one container (standalone mode) passes. Needs curl and python3.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8000}"
EXPECT_PODS="${EXPECT_PODS:-1}"
EXPECT_PALETTE="${EXPECT_PALETTE:-}"
fail() { echo "FAIL: $*" >&2; exit 1; }

code() { curl -sS --max-time 20 -o /dev/null -w '%{http_code}' "$@"; }
expect() { [ "$2" = "$3" ] || fail "$1: expected HTTP $2, got $3"; }

# Prints "<pods> <palette>" for /api/tiles after checking the 24 tiles; fails on a bad tile.
tiles_summary() {
  curl -sS --max-time 20 --fail "$BASE_URL/api/tiles" | python3 -c '
import json, sys
d = json.load(sys.stdin)
t = d["tiles"]
if [x["id"] for x in t] != list(range(24)):
  sys.exit("tile ids are not 0..23")
for x in t:
  if not x["ok"] or not isinstance(x["pod"], str) or not x["pod"] or not x["colour"].startswith("#"):
    sys.exit("bad tile: %r" % (x,))
print(len(set(x["pod"] for x in t)), d["palette"])'
}

echo "1. healthz"
curl -sS --max-time 20 --fail "$BASE_URL/healthz" | grep -q '"ok"' || fail "healthz"

echo "2. the page has the grid"
curl -sS --max-time 20 --fail "$BASE_URL/" | grep -q 'id="mosaic-grid"' || fail "page without grid marker"

echo "3. /api/tiles: 24 tiles, each with a pod and a colour"
SUMMARY=$(tiles_summary) || fail "tiles"
echo "   pods and palette: $SUMMARY"

echo "4. a tile id outside 0..23 gives 400"
expect "log of tile 99" 400 "$(code "$BASE_URL/api/tiles/99/log")"

echo "5. POST on / gives 405"
expect "POST /" 405 "$(code -X POST "$BASE_URL/")"

echo "6. security headers"
HDRS=$(curl -sS --max-time 20 --fail -D - -o /dev/null "$BASE_URL/api/tiles" | tr -d '\r' | tr 'A-Z' 'a-z')
for h in 'content-security-policy: default-src' 'x-content-type-options: nosniff' 'referrer-policy: no-referrer' 'cache-control: no-store'; do
  echo "$HDRS" | grep -q "^$h" || fail "header missing: $h"
done

echo "7. at least $EXPECT_PODS distinct pod(s) (retry up to 30 s)"
for i in $(seq 1 30); do
  SUMMARY=$(tiles_summary) || fail "tiles"
  [ "${SUMMARY%% *}" -ge "$EXPECT_PODS" ] && break
  sleep 1
done
[ "${SUMMARY%% *}" -ge "$EXPECT_PODS" ] || fail "only ${SUMMARY%% *} pod(s), expected $EXPECT_PODS"
echo "   $SUMMARY"

if [ -n "$EXPECT_PALETTE" ]; then
  echo "8. palette is $EXPECT_PALETTE"
  [ "${SUMMARY#* }" = "$EXPECT_PALETTE" ] || fail "palette is ${SUMMARY#* }, expected $EXPECT_PALETTE"
else
  echo "8. palette check skipped (EXPECT_PALETTE not set)"
fi

echo "OK"
