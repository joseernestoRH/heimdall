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
    go build -tags "${HEIMDALL_BUILD_TAGS}" -trimpath -ldflags="-s -w" -o /out/heimdall ./cmd/heimdall

FROM debian:bookworm-slim AS runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 65532 nonroot \
    && useradd --system --uid 65532 --gid nonroot --home /nonexistent --shell /usr/sbin/nologin nonroot

COPY --from=build /out/heimdall /usr/local/bin/heimdall

USER nonroot

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=15s --retries=3 \
    CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/health/live"]

ENTRYPOINT ["/usr/local/bin/heimdall"]
