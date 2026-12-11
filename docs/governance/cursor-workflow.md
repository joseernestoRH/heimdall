# Working on Heimdall in Cursor

The source of truth is the GitHub repository, accepted specs, ADRs and reviewed PRs. ChatGPT acts as Product Owner and technical-review partner; José writes and verifies implementation in Cursor.

## Initial setup

```bash
git clone https://github.com/joseernestoRH/heimdall.git
cd heimdall
git fetch origin
git checkout main
git pull --ff-only
```

For a new issue after the foundation PR is merged:

```bash
git checkout -b feat/<issue-number>-<short-name>
```

## Cursor task prompt template

> Implement GitHub issue #N for Heimdall. Read the feature spec, engineering constitution, relevant ADRs and architecture overview **before coding**. Use Go hexagonal architecture: domain/application must not import database or AWS SDK types. Work only on this issue's scope. Add tests (including negative cases). Do not use real customer URLs or credentials. Do not claim tests pass unless executed. Show the diff, test commands/results and any unanswered design questions.

## Before opening a PR

```bash
git status
git diff --check
# Once Go code exists:
go test ./...
go test -race ./...
```

Run Go commands in the Go module directory when `go.mod` is present. Run frontend checks in its own package directory once initialized. Do not assume these commands currently work: no runnable backend/frontend has been committed yet.

Use the PR template and ask ChatGPT to review the exact PR URL. Keep changes focused, avoid mixing feature delivery with unrelated refactors, and implement agreed review feedback.

## Confidentiality

Only authorized generic implementation belongs in public GitHub. Keep customer-specific manifests, credentials, architecture diagrams, endpoints and code in customer-approved private systems.
