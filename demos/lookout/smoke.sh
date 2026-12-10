#!/usr/bin/env bash
# Smoke test: healthz, the page, at least one URL up and one down, clean shown URLs,
# no way to add a URL by HTTP, method check, security headers.
# Usage: BASE_URL=http://localhost:8000 ./smoke.sh   (or ./smoke.sh BASE_URL)
# EXPECT_UP and EXPECT_DOWN (default 1) are the least counts. Needs curl and python3.
# It needs no internet itself. The default compose URLs give one up and one down.
set -euo pipefail

BASE_URL="${1:-${BASE_URL:-http://localhost:8000}}"
EXPECT_UP="${EXPECT_UP:-1}"
EXPECT_DOWN="${EXPECT_DOWN:-1}"
fail() { echo "FAIL: $*" >&2; exit 1; }

code() { curl -sS --max-time 20 -o /dev/null -w '%{http_code}' "$@"; }
expect() { [ "$2" = "$3" ] || fail "$1: expected HTTP $2, got $3"; }

# Prints "<up> <down> <pending> <total>" for /api/status; fails on a shown URL with userinfo,
# query or fragment.
status_summary() {
  curl -sS --max-time 20 --fail "$BASE_URL/api/status${1:-}" | python3 -c '
import json, sys, urllib.parse
t = json.load(sys.stdin)["targets"]
for x in t:
  u = urllib.parse.urlsplit(x["url"])
  if u.scheme not in ("http", "https") or "@" in u.netloc or "?" in x["url"] or "#" in x["url"]:
    sys.exit("shown URL is not clean: entry %d" % t.index(x))
s = [x["state"] for x in t]
print(s.count("up"), s.count("down"), s.count("pending"), len(s))'
}

echo "1. healthz"
curl -sS --max-time 20 --fail "$BASE_URL/healthz" | grep -q '"ok"' || fail "healthz"

echo "2. the page has the list"
curl -sS --max-time 20 --fail "$BASE_URL/" | grep -q 'id="targets"' || fail "page without list marker"

echo "3. at least $EXPECT_UP up and $EXPECT_DOWN down (retry up to 60 s)"
UP=0 DOWN=0 PENDING=0 TOTAL=0
for i in $(seq 1 60); do
  if SUMMARY=$(status_summary); then
    read -r UP DOWN PENDING TOTAL <<<"$SUMMARY"
    [ "$PENDING" -eq 0 ] && [ "$UP" -ge "$EXPECT_UP" ] && [ "$DOWN" -ge "$EXPECT_DOWN" ] && break
  fi
  sleep 1
done
[ "$PENDING" -eq 0 ] && [ "$UP" -ge "$EXPECT_UP" ] && [ "$DOWN" -ge "$EXPECT_DOWN" ] ||
  fail "up=$UP down=$DOWN pending=$PENDING total=$TOTAL"
echo "   up=$UP down=$DOWN total=$TOTAL"

echo "4. a request cannot add a URL"
SUMMARY=$(status_summary '?url=http://added.invalid') || fail "status with a query"
[ "${SUMMARY##* }" = "$TOTAL" ] || fail "the URL count changed"
expect "POST /api/status" 405 "$(code -X POST -d 'url=http://added.invalid' "$BASE_URL/api/status")"

echo "5. HEAD works, POST on / gives 405"
expect "HEAD /" 200 "$(code -I "$BASE_URL/")"
expect "POST /" 405 "$(code -X POST "$BASE_URL/")"

echo "6. security headers"
HDRS=$(curl -sS --max-time 20 --fail -D - -o /dev/null "$BASE_URL/api/status" | tr -d '\r' | tr 'A-Z' 'a-z')
for h in 'content-security-policy: default-src' 'x-content-type-options: nosniff' 'referrer-policy: no-referrer' 'cache-control: no-store'; do
  echo "$HDRS" | grep -q "^$h" || fail "header missing: $h"
done
for d in "frame-ancestors 'none'" "base-uri 'none'" "form-action 'none'"; do
  echo "$HDRS" | grep -q "^content-security-policy: .*$d" || fail "CSP misses: $d"
done

echo "OK"
