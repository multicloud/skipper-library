#!/usr/bin/env bash
# Smoke test. Usage: BASE_URL=https://myapp.example ./smoke.sh
set -euo pipefail
BASE_URL="${BASE_URL:-http://localhost:8000}"

curl -fsS --max-time 10 "$BASE_URL/healthz" | grep -q '"ok"' || { echo "FAIL healthz"; exit 1; }
created=$(curl -fsS --max-time 10 -X POST "$BASE_URL/items" \
  -H 'Content-Type: application/json' -d '{"name":"smoke","note":"hello"}') || { echo "FAIL create"; exit 1; }
id=$(printf '%s' "$created" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
[ -n "$id" ] || { echo "FAIL create: $created"; exit 1; }
curl -fsS --max-time 10 "$BASE_URL/items/$id" | grep -q '"smoke"' || { echo "FAIL read item $id"; exit 1; }
echo "OK smoke $BASE_URL (item $id)"
