#!/usr/bin/env bash
# Smoke test: healthz, MCP initialize + tools/list + request_approval, approve via REST, check_approval.
# Usage: BASE_URL=http://localhost:8000 [DESK_TOKEN=...] ./smoke.sh
# Needs curl and python3. The server answers JSON (json_response=True); an SSE body ("data: {...}") is also handled.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8000}"
fail() { echo "FAIL: $*" >&2; exit 1; }

AUTH=()
COOKIE=()
if [ -n "${DESK_TOKEN:-}" ]; then
  AUTH=(-H "Authorization: Bearer ${DESK_TOKEN}")
  COOKIE=(-H "Cookie: desk_token=${DESK_TOKEN}")
fi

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
    ${AUTH[@]+"${AUTH[@]}"} \
    -d "{\"jsonrpc\":\"2.0\",\"id\":$3,\"method\":\"$1\",\"params\":$2}" | parse
}

field() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }

echo "1. healthz"
curl -sS --fail "$BASE_URL/healthz" | grep -q '"ok"' || fail "healthz"

echo "2. initialize"
INIT=$(rpc initialize '{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}' 1)
echo "$INIT" | field 'd["result"]["serverInfo"]["name"]' | grep -q approval-desk || fail "initialize: $INIT"

echo "3. tools/list"
TOOLS=$(rpc tools/list '{}' 2 | field '",".join(sorted(t["name"] for t in d["result"]["tools"]))')
[ "$TOOLS" = "check_approval,list_approvals,request_approval" ] || fail "tools: $TOOLS"

echo "4. request_approval"
REQ=$(rpc tools/call '{"name":"request_approval","arguments":{"title":"smoke: delete nothing","detail":"smoke test"}}' 3)
ID=$(echo "$REQ" | field 'json.loads(d["result"]["content"][0]["text"])["id"]')
[ -n "$ID" ] || fail "no id: $REQ"

echo "5. status is pending"
ST=$(rpc tools/call "{\"name\":\"check_approval\",\"arguments\":{\"id\":\"$ID\"}}" 4 | field 'json.loads(d["result"]["content"][0]["text"])["status"]')
[ "$ST" = "pending" ] || fail "expected pending, got $ST"

echo "6. approve via POST /decide"
curl -sS --fail-with-body -X POST "$BASE_URL/decide/$ID" ${COOKIE[@]+"${COOKIE[@]}"} -d 'decision=approved' >/dev/null || fail "decide"

echo "7. check_approval returns approved"
ST=$(rpc tools/call "{\"name\":\"check_approval\",\"arguments\":{\"id\":\"$ID\"}}" 5 | field 'json.loads(d["result"]["content"][0]["text"])["status"]')
[ "$ST" = "approved" ] || fail "expected approved, got $ST"

echo "OK"
