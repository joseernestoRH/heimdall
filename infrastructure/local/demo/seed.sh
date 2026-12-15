#!/bin/sh
# Idempotent Demo Lab monitor seed via Keycloak password grant + Heimdall API.
# Local credentials only. Re-runs skip monitors that already exist by name.
#
# TEST-ONLY: heimdall-seed is a public client with direct access grants so this
# script can use the password grant. The console client (heimdall-console) is
# confidential and has direct access grants disabled. Do not use heimdall-seed
# outside the local Demo Lab.
set -eu

KEYCLOAK_TOKEN_URL="${KEYCLOAK_TOKEN_URL:-http://keycloak:8080/realms/heimdall/protocol/openid-connect/token}"
API="${HEIMDALL_API:-http://heimdall-api:8080}"
CLIENT_ID="${OIDC_CLIENT_ID:-heimdall-seed}"
USER="${DEMO_SEED_USER:-alice}"
PASS="${DEMO_SEED_PASS:-alice-demo-pass}"
OWNER="${DEMO_SEED_OWNER:-owner-a}"

echo "demo-seed: waiting for Keycloak token endpoint..."
i=0
while [ "$i" -lt 60 ]; do
  if curl -sf -o /dev/null -X POST "$KEYCLOAK_TOKEN_URL" \
    -d "grant_type=password" \
    -d "client_id=$CLIENT_ID" \
    -d "username=$USER" \
    -d "password=$PASS" 2>/dev/null; then
    break
  fi
  i=$((i + 1))
  sleep 2
done

TOKEN=$(curl -sf -X POST "$KEYCLOAK_TOKEN_URL" \
  -d "grant_type=password" \
  -d "client_id=$CLIENT_ID" \
  -d "username=$USER" \
  -d "password=$PASS" | sed -n 's/.*"access_token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')

if [ -z "$TOKEN" ]; then
  echo "demo-seed: failed to obtain access token" >&2
  exit 1
fi

auth() {
  curl -sf -H "Authorization: Bearer $TOKEN" -H "X-Heimdall-Owner-Id: $OWNER" "$@"
}

echo "demo-seed: listing existing monitors..."
EXISTING=$(auth "$API/api/v1/monitors?limit=100")

ensure_monitor() {
  name="$1"
  url="$2"
  interval="${3:-15}"
  timeout="${4:-5}"
  if echo "$EXISTING" | grep -F "\"name\":\"$name\"" >/dev/null 2>&1 || \
     echo "$EXISTING" | grep -F "\"name\": \"$name\"" >/dev/null 2>&1; then
    echo "demo-seed: skip existing $name"
    return 0
  fi
  echo "demo-seed: create $name -> $url"
  auth -X POST "$API/api/v1/monitors" \
    -H "Content-Type: application/json" \
    -d "{\"name\":\"$name\",\"url\":\"$url\",\"intervalSeconds\":$interval,\"timeoutSeconds\":$timeout}" \
    >/dev/null
}

# Fixture hostnames resolve on the demo network to allowlisted 172.28.0.10:80.
# Domain minimum interval is 30s.
ensure_monitor "Demo: Payment" "http://demo-fixtures/payment/health" 30 5
ensure_monitor "Demo: Customer" "http://demo-fixtures/customer/health" 30 5
ensure_monitor "Demo: Inventory" "http://demo-fixtures/inventory/health" 30 5
ensure_monitor "Demo: Notification" "http://demo-fixtures/notification/health" 30 5
ensure_monitor "Demo: Reporting" "http://demo-fixtures/reporting/health" 30 5

# Second owner (bob) — isolation fixture.
OWNER_B_TOKEN=$(curl -sf -X POST "$KEYCLOAK_TOKEN_URL" \
  -d "grant_type=password" \
  -d "client_id=$CLIENT_ID" \
  -d "username=bob" \
  -d "password=bob-demo-pass" | sed -n 's/.*"access_token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')

if [ -n "$OWNER_B_TOKEN" ]; then
  EXISTING_B=$(curl -sf -H "Authorization: Bearer $OWNER_B_TOKEN" -H "X-Heimdall-Owner-Id: owner-b" \
    "$API/api/v1/monitors?limit=100" || echo '{"items":[]}')
  if echo "$EXISTING_B" | grep -F "Demo: Owner-B Only" >/dev/null 2>&1; then
    echo "demo-seed: skip existing Demo: Owner-B Only"
  else
    echo "demo-seed: create Demo: Owner-B Only"
    curl -sf -X POST "$API/api/v1/monitors" \
      -H "Authorization: Bearer $OWNER_B_TOKEN" \
      -H "X-Heimdall-Owner-Id: owner-b" \
      -H "Content-Type: application/json" \
      -d '{"name":"Demo: Owner-B Only","url":"http://demo-fixtures/customer/health","intervalSeconds":30,"timeoutSeconds":3}' \
      >/dev/null
  fi
fi

echo "demo-seed: done"
