#!/usr/bin/env bash
# Smoke test: healthz, 401 without/with a wrong token, a foreign Host header, initialize, tools/list,
# hash_text, bounds, and slow_count progress arriving spread over time (streaming through any proxy).
# Usage: BASE_URL=http://localhost:8000 AGENT_TOKEN=... ./smoke.sh
# AGENT_TOKEN is the value of TOOLBOX_TOKEN (the server is closed without it).
# Needs curl and python3. The server answers SSE ("data: {...}").
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8000}"
fail() { echo "FAIL: $*" >&2; exit 1; }
[ -n "${AGENT_TOKEN:-}" ] || fail "set AGENT_TOKEN"

AUTH=(-H "Authorization: Bearer ${AGENT_TOKEN}")
HDRS=(-H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream')

# HTTP status of a tools/list call; extra curl args add the credential.
mcp_code() {
  curl -sS --max-time 20 -o /dev/null -w '%{http_code}' -X POST "$BASE_URL/mcp" "${HDRS[@]}" \
    -d '{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{}}' "$@"
}

rpc() { # method params-json id -> the last JSON-RPC message
  curl -sS --max-time 30 --fail-with-body -X POST "$BASE_URL/mcp" "${HDRS[@]}" "${AUTH[@]}" \
    -d "{\"jsonrpc\":\"2.0\",\"id\":$3,\"method\":\"$1\",\"params\":$2}" \
    | python3 -c 'import sys; print([l[5:].strip() for l in sys.stdin if l.startswith("data:")][-1])'
}

field() { python3 -c "import json,sys; d=json.load(sys.stdin); print($1)"; }

expect() { # label expected actual
  [ "$2" = "$3" ] || fail "$1: expected HTTP $2, got $3"
}

echo "1. healthz"
curl -sS --max-time 20 --fail "$BASE_URL/healthz" | grep -q '"ok"' || fail "healthz"

echo "2. /mcp: no token 401, wrong token 401, right token 200"
expect "mcp without token" 401 "$(mcp_code)"
expect "mcp with wrong token" 401 "$(mcp_code -H 'Authorization: Bearer wrong')"
expect "mcp with token" 200 "$(mcp_code "${AUTH[@]}")"

# Only meaningful against the container: a public edge routes by Host and rejects a foreign one itself.
case "$BASE_URL" in
  http://localhost:*|http://127.0.0.1:*)
    echo "3. a public Host header is accepted"
    expect "mcp with a foreign Host" 200 "$(mcp_code "${AUTH[@]}" -H 'Host: toolbox.example.com')" ;;
  *) echo "3. Host check skipped (not localhost)" ;;
esac

echo "4. initialize and tools/list"
INIT=$(rpc initialize '{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}' 1)
echo "$INIT" | field 'd["result"]["serverInfo"]["name"]' | grep -q mcp-toolbox || fail "initialize: $INIT"
TOOLS=$(rpc tools/list '{}' 2 | field '",".join(sorted(t["name"] for t in d["result"]["tools"]))')
[ "$TOOLS" = "hash_text,slow_count,time_now" ] || fail "tools: $TOOLS"

echo "5. hash_text, and slow_count refuses count 1000"
H=$(rpc tools/call '{"name":"hash_text","arguments":{"text":"abc"}}' 3 | field 'd["result"]["content"][0]["text"]')
[ "${H:0:8}" = "ba7816bf" ] || fail "hash_text: $H"
E=$(rpc tools/call '{"name":"slow_count","arguments":{"count":1000}}' 4 | field 'd["result"]["isError"]')
[ "$E" = "True" ] || fail "slow_count accepted count 1000"

echo "6. slow_count: 5 progress messages, 0.5 s apart, before the result"
curl -sSN --max-time 30 --fail-with-body -X POST "$BASE_URL/mcp" "${HDRS[@]}" "${AUTH[@]}" \
  -d '{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"slow_count","arguments":{"count":5,"delay_seconds":0.5},"_meta":{"progressToken":"smoke"}}}' \
  | python3 -c '
import json, sys, time
start = time.monotonic()
seen, result = [], None
for line in iter(sys.stdin.readline, ""):
  if not line.startswith("data:"):
    continue
  msg, at = json.loads(line[5:]), time.monotonic() - start
  if msg.get("method") == "notifications/progress":
    seen.append((msg["params"]["progress"], at))
    print("   progress %d at %.2fs" % (msg["params"]["progress"], at))
  elif "result" in msg:
    result = at
    print("   result at %.2fs" % at)
if [p for p, _ in seen] != [1, 2, 3, 4, 5] or result is None:
  sys.exit("FAIL: expected progress 1..5 and a result")
gaps = [b - a for (_, a), (_, b) in zip(seen, seen[1:])]
if min(gaps) < 0.2 or result - seen[0][1] < 1.4:
  sys.exit("FAIL: progress arrived in a burst (a proxy buffers the stream)")
'

echo "OK"
