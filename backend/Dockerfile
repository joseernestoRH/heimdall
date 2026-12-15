# Multi-stage build for the Heimdall API + single scheduler process.
# Build with context = backend/ (go.mod lives there).
# The image healthcheck calls /health/live on port 8080 and assumes
# HEIMDALL_HTTP_ADDR=:8080 (the process default).

FROM golang:1.26-bookworm AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Production image: no demolab tag — fixture allowlist constructors are stubs.
ARG HEIMDALL_BUILD_TAGS=
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -tags "${HEIMDALL_BUILD_TAGS}" -trimpath -ldflags="-s -w" -o /out/heimdall ./cmd/heimdall \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -tags "${HEIMDALL_BUILD_TAGS}" -trimpath -ldflags="-s -w" -o /out/heimdall-migrate-incident-owners ./cmd/heimdall-migrate-incident-owners \
 && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -tags "${HEIMDALL_BUILD_TAGS}" -trimpath -ldflags="-s -w" -o /out/heimdall-reconcile-monitor-quota ./cmd/heimdall-reconcile-monitor-quota \
 && chmod 755 /out/heimdall /out/heimdall-migrate-incident-owners /out/heimdall-reconcile-monitor-quota

FROM debian:bookworm-slim AS runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 65532 nonroot \
    && useradd --system --uid 65532 --gid nonroot --home /nonexistent --shell /usr/sbin/nologin nonroot

COPY --from=build /out/heimdall /usr/local/bin/heimdall
COPY --from=build /out/heimdall-migrate-incident-owners /heimdall-migrate-incident-owners
COPY --from=build /out/heimdall-reconcile-monitor-quota /heimdall-reconcile-monitor-quota

USER nonroot

EXPOSE 8080

# Liveness stays /health/live. /health/ready is 503 while
# HEIMDALL_MIGRATION_REQUIRED=true and the migration marker is absent;
# probing ready here would kill the container during that gate.
HEALTHCHECK --interval=30s --timeout=3s --start-period=15s --retries=3 \
    CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/health/live"]

ENTRYPOINT ["/usr/local/bin/heimdall"]

# One-shot migration job (same binaries, different entrypoint):
#   docker build --target migrate -t heimdall-migrate .
FROM runtime AS migrate
ENTRYPOINT ["/heimdall-migrate-incident-owners"]

# One-shot quota counter rebuild:
#   docker build --target reconcile-quota -t heimdall-reconcile-quota .
FROM runtime AS reconcile-quota
ENTRYPOINT ["/heimdall-reconcile-monitor-quota"]

# Default image remains the API. Keep this stage last.
FROM runtime
ENTRYPOINT ["/usr/local/bin/heimdall"]
