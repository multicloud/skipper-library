#!/usr/bin/env bash
# Smoke test for the gateway. Usage:
#   KEY=... ./smoke.sh https://<host> [KEY]
#   ./smoke.sh http://localhost:3000 local-test-key
# BASE_URL and KEY may also come from the environment. Prefer the environment
# for KEY (an argument shows in the process list). The key is never printed.
# EXPECT_TOOL (default search_modules) is a tool name that must be listed.
set -euo pipefail

BASE_URL="${1:-${BASE_URL:-}}"
KEY="${2:-${KEY:-}}"
EXPECT_TOOL="${EXPECT_TOOL:-search_modules}"
if [ -z "$BASE_URL" ] || [ -z "$KEY" ]; then
  echo "usage: [KEY=...] $0 BASE_URL [KEY]" >&2
  exit 2
fi
URL="${BASE_URL%/}/mcp"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

# post BODY AUTH_KEY SESSION_ID -> prints the HTTP status; writes $TMP/hdr and $TMP/body.
# The key goes to curl through stdin (-K -), not through argv.
post() {
  local body="$1" auth="$2" sid="$3"
  {
    echo 'header = "Content-Type: application/json"'
    echo 'header = "Accept: application/json, text/event-stream"'
    if [ -n "$auth" ]; then
      printf 'header = "Authorization: Bearer %s"\n' "$auth"
    fi
    if [ -n "$sid" ]; then
      printf 'header = "Mcp-Session-Id: %s"\n' "$sid"
    fi
  } | curl -sS -K - --max-time 30 -X POST "$URL" \
    -D "$TMP/hdr" -o "$TMP/body" -w '%{http_code}' --data "$body"
}

# Print the JSON payload of the last response. Handles JSON and SSE (data: lines).
payload() {
  if grep -qi '^content-type:.*text/event-stream' "$TMP/hdr"; then
    sed -n 's/^data: *//p' "$TMP/body" | tr -d '\r'
  else
    cat "$TMP/body"
  fi
}

INIT='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}'
INITED='{"jsonrpc":"2.0","method":"notifications/initialized"}'
LIST='{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'

# 1. No key.
code="$(post "$INIT" "" "")"
case "$code" in 401|403) pass "no key -> $code" ;; *) fail "no key -> $code (want 401 or 403)" ;; esac

# 2. Wrong key.
code="$(post "$INIT" "wrong-key-$$" "")"
case "$code" in 401|403) pass "wrong key -> $code" ;; *) fail "wrong key -> $code (want 401 or 403)" ;; esac

# 3. Right key: initialize, initialized, tools/list.
code="$(post "$INIT" "$KEY" "")"
[ "$code" = "200" ] || fail "initialize with key -> $code (want 200)"
payload > "$TMP/init.json"
grep -q '"result"' "$TMP/init.json" || fail "initialize response has no result"
SID="$(grep -i '^mcp-session-id:' "$TMP/hdr" | head -n1 | cut -d: -f2- | tr -d ' \r\n' || true)"
pass "initialize with key (session id: ${SID:-none, stateless})"

code="$(post "$INITED" "$KEY" "$SID")"
case "$code" in 200|202|204) ;; *) fail "notifications/initialized -> $code" ;; esac

code="$(post "$LIST" "$KEY" "$SID")"
[ "$code" = "200" ] || fail "tools/list -> $code (want 200)"
payload > "$TMP/list.json"
grep -q "$EXPECT_TOOL" "$TMP/list.json" \
  || fail "tools/list does not contain '$EXPECT_TOOL'; first bytes: $(head -c 300 "$TMP/list.json")"
pass "tools/list contains '$EXPECT_TOOL'"

# Best effort: end the session.
if [ -n "$SID" ]; then
  {
    printf 'header = "Authorization: Bearer %s"\n' "$KEY"
    printf 'header = "Mcp-Session-Id: %s"\n' "$SID"
  } | curl -sS -K - --max-time 10 -X DELETE "$URL" -o /dev/null || true
fi
echo "ALL PASS"
