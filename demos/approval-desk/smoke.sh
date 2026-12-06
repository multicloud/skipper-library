#!/usr/bin/env bash
# Smoke test: healthz, credential separation, MCP initialize + tools/list + request_approval,
# login, approve as the human, check_approval.
# Usage: BASE_URL=http://localhost:8000 AGENT_TOKEN=... APPROVER_TOKEN=... ./smoke.sh
# AGENT_TOKEN is the value of DESK_AGENT_TOKEN, APPROVER_TOKEN of DESK_APPROVER_TOKEN (the desk is closed without them).
# Needs curl and python3. The server answers JSON (json_response=True); an SSE body ("data: {...}") is also handled.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8000}"
fail() { echo "FAIL: $*" >&2; exit 1; }
[ -n "${AGENT_TOKEN:-}" ] && [ -n "${APPROVER_TOKEN:-}" ] || fail "set AGENT_TOKEN and APPROVER_TOKEN"

JAR="$(mktemp)"
trap 'rm -f "$JAR"' EXIT

AUTH=(-H "Authorization: Bearer ${AGENT_TOKEN}")

# HTTP status of a request; the body is dropped.
code() { curl -sS -o /dev/null -w '%{http_code}' "$@"; }
mcp_code() { # extra curl args: the tools/list call with whatever credential the caller adds
  code -X POST "$BASE_URL/mcp" -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    -d '{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{}}' "$@"
}

# Extract the JSON-RPC message from a body that is either plain JSON or SSE.
parse() {
  python3 -c '
import json, sys
raw = sys.stdin.read()
fmt = "json"
if raw.lstrip().startswith(("event:", "data:")):
  fmt = "sse"
  raw = "\n".join(l[5:].strip() for l in raw.splitlines() if l.startswith("data:"))
msg = json.loads(raw)
sys.stderr.write("observed format: %s\n" % fmt)
print(json.dumps(msg))
'
}

rpc() { # method params-json id
  curl -sS --fail-with-body -X POST "$BASE_URL/mcp" \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    "${AUTH[@]}" \
    -d "{\"jsonrpc\":\"2.0\",\"id\":$3,\"method\":\"$1\",\"params\":$2}" | parse
}

field() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }

expect() { # label expected actual
  [ "$2" = "$3" ] || fail "$1: expected HTTP $2, got $3"
}

echo "1. healthz"
curl -sS --fail "$BASE_URL/healthz" | grep -q '"ok"' || fail "healthz"

echo "2. /mcp: no token 401, approver token 401, agent token works"
expect "mcp without token" 401 "$(mcp_code)"
expect "mcp with approver token" 401 "$(mcp_code -H "Authorization: Bearer ${APPROVER_TOKEN}")"
expect "mcp with agent token" 200 "$(mcp_code "${AUTH[@]}")"

echo "3. initialize"
INIT=$(rpc initialize '{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}' 1)
echo "$INIT" | field 'd["result"]["serverInfo"]["name"]' | grep -q approval-desk || fail "initialize: $INIT"

echo "4. tools/list"
TOOLS=$(rpc tools/list '{}' 2 | field '",".join(sorted(t["name"] for t in d["result"]["tools"]))')
[ "$TOOLS" = "check_approval,list_approvals,request_approval" ] || fail "tools: $TOOLS"

echo "5. request_approval"
REQ=$(rpc tools/call '{"name":"request_approval","arguments":{"title":"smoke: delete nothing","detail":"smoke test"}}' 3)
ID=$(echo "$REQ" | field 'json.loads(d["result"]["content"][0]["text"])["id"]')
[ -n "$ID" ] || fail "no id: $REQ"

echo "6. status is pending"
ST=$(rpc tools/call "{\"name\":\"check_approval\",\"arguments\":{\"id\":\"$ID\"}}" 4 | field 'json.loads(d["result"]["content"][0]["text"])["status"]')
[ "$ST" = "pending" ] || fail "expected pending, got $ST"

echo "7. the agent token cannot decide or read the human routes (Bearer and cookie)"
expect "decide with agent Bearer" 401 "$(code -X POST "$BASE_URL/decide/$ID" "${AUTH[@]}" -d 'decision=approved')"
expect "decide with agent cookie" 401 "$(code -X POST "$BASE_URL/decide/$ID" -H "Cookie: desk_approver=${AGENT_TOKEN}" -d 'decision=approved')"
expect "api/approvals with agent Bearer" 401 "$(code "$BASE_URL/api/approvals" "${AUTH[@]}")"
expect "api/approvals with agent cookie" 401 "$(code "$BASE_URL/api/approvals" -H "Cookie: desk_approver=${AGENT_TOKEN}")"
expect "decide without credential" 401 "$(code -X POST "$BASE_URL/decide/$ID" -d 'decision=approved')"

echo "8. page: no cookie 401, wrong login 401, login 303 with cookie (a token never goes in a URL: it would reach access logs)"
expect "page without cookie" 401 "$(code "$BASE_URL/")"
expect "login with wrong token" 401 "$(printf 'wrong' | code -X POST "$BASE_URL/login" --data-urlencode 'token@-')"
expect "login with agent token" 401 "$(printf '%s' "$AGENT_TOKEN" | code -X POST "$BASE_URL/login" --data-urlencode 'token@-')"
expect "login" 303 "$(printf '%s' "$APPROVER_TOKEN" | code -X POST "$BASE_URL/login" -c "$JAR" --data-urlencode 'token@-')"
expect "page with cookie" 200 "$(code "$BASE_URL/" -b "$JAR")"
expect "approver cookie on /mcp" 401 "$(mcp_code -b "$JAR")"

echo "9. approve through the login cookie"
curl -sS --fail-with-body -X POST "$BASE_URL/decide/$ID" -b "$JAR" -d 'decision=approved' >/dev/null || fail "decide"

echo "10. check_approval returns approved"
ST=$(rpc tools/call "{\"name\":\"check_approval\",\"arguments\":{\"id\":\"$ID\"}}" 5 | field 'json.loads(d["result"]["content"][0]["text"])["status"]')
[ "$ST" = "approved" ] || fail "expected approved, got $ST"

echo "OK"
