# Contributing to Heimdall

Thank you for considering a contribution.

## Development workflow
1. Read the [product vision](docs/product/vision.md), [feature specification](specs/001-http-monitoring/spec.md), and [engineering constitution](.specify/constitution.md).
2. Open or link an issue describing the intended change.
3. Create a focused feature branch.
4. Add tests that cover the behavior and failure cases.
5. Open a pull request including scope, verification steps, and any security considerations.

## Local backend checks

Run these from the `backend/` directory:

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
go run ./cmd/heimdall
```

The draft API in `docs/api/openapi.yaml` is not live. The current process exposes `/health/live` and `/health/ready` only.

## Important
Please don't assume monitor CRUD, probes, or DynamoDB persistence exist yet. Use local synthetic fixtures only; do not point the service at customer systems.

## Security
Do not disclose vulnerabilities in public issues. Until a private reporting process is established, avoid sharing exploit details or secrets in the repository.
