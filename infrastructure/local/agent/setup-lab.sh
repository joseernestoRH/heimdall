#!/usr/bin/env sh
# Generate Demo Lab agent PKI and print the compose command for the agents profile.
# Does not enroll agents (one-shot tokens come from the console). Never prints private keys.
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
PKI="$ROOT/agent/pki"
BACKEND="$(CDPATH= cd -- "$ROOT/../../backend" && pwd)"

if [ ! -f "$PKI/ca.crt" ]; then
  echo "generating lab CA into $PKI"
  (cd "$BACKEND" && go run -tags demolab ./cmd/heimdall-lab-ca --dir "$PKI")
  chmod 755 "$PKI"
  # Demo Lab API/agent run as 65532; bind-mounted keys must be readable there.
  chmod 644 "$PKI"/*.key
  chmod 644 "$PKI"/*.crt
else
  echo "lab PKI already present: $PKI"
  chmod 755 "$PKI"
  chmod 644 "$PKI"/*.key "$PKI"/*.crt
fi

cat <<EOF
Demo Lab (no agents PKI required):
  docker compose --profile demo up -d --build

Private agents overlay:
  docker compose -f docker-compose.yml -f docker-compose.agents.yml \\
    --profile demo --profile agents up -d --build

Then create an agent in the console, issue a one-shot enrollment token, and set
HEIMDALL_AGENT_ENROLLMENT_TOKEN on heimdall-agent-a (or mount TOKEN_FILE).
EOF
