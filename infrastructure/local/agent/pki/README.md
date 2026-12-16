# Demo Lab agent PKI

Ephemeral material for T011 private agents. **Not production PKI.**

Generate once (refuses overwrite):

```bash
cd backend
go run -tags demolab ./cmd/heimdall-lab-ca --dir ../infrastructure/local/agent/pki
chmod 700 ../infrastructure/local/agent/pki
chmod 600 ../infrastructure/local/agent/pki/*.key
chmod 644 ../infrastructure/local/agent/pki/*.crt
```

Writes `ca.crt`, `ca.key`, `server.crt`, `server.key` with server SANs
`api`, `agent-api`, `localhost`, `127.0.0.1`.

Then:

```bash
cd infrastructure/local
docker compose --profile demo --profile agents up -d --build
```

Private keys under this directory are gitignored.
