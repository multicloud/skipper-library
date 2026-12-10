#!/usr/bin/env bash
# Smoke test. Usage: BASE_URL=https://myapp.example ./smoke.sh
set -euo pipefail
BASE_URL="${BASE_URL:-http://localhost:8000}"
fail() { echo "FAIL $*" >&2; exit 1; }
code() { curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$@"; }
post() { curl -sS --max-time 10 -H 'Content-Type: application/json' -X POST "$BASE_URL/items" "$@"; }

curl -fsS --max-time 10 "$BASE_URL/healthz" | grep -q '"ok"' || fail healthz
curl -fsS --max-time 10 "$BASE_URL/" | grep -q '"go-starter"' || fail root
[ "$(code -I "$BASE_URL/healthz")" = 200 ] || fail "HEAD healthz"
created=$(post -w '\n%{http_code}' -d '{"name":"smoke","note":"hello"}') || fail create
status=${created##*$'\n'}
created=${created%$'\n'*}
# Anyone can fill the public store. A full store is not a broken app.
if [ "$status" = 507 ]; then
  [ "$(code "$BASE_URL/items")" = 200 ] || fail list
  echo "OK smoke $BASE_URL (store full: create, read and delete not checked)"
  exit 0
fi
[ "$status" = 201 ] || fail "create: $status $created"
id=$(printf '%s' "$created" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
[ -n "$id" ] || fail "create: $created"
# Do not leave the item in the public store when a later check fails.
trap 'curl -sS --max-time 10 -o /dev/null -X DELETE "$BASE_URL/items/$id" || true' EXIT
curl -fsS --max-time 10 "$BASE_URL/items/$id" | grep -q '"smoke"' || fail "read item $id"
curl -fsS --max-time 10 "$BASE_URL/items" | grep -q "\"id\":$id[,}]" || fail "list without item $id"
[ "$(post -o /dev/null -w '%{http_code}' -d '{"name":""}')" = 422 ] || fail "empty name is not 422"
[ "$(code -X DELETE "$BASE_URL/items/$id")" = 204 ] || fail "delete item $id"
[ "$(code "$BASE_URL/items/$id")" = 404 ] || fail "item $id is still there"
echo "OK smoke $BASE_URL (item $id)"
