FROM golang:1.22-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/demo-fixtures .

FROM debian:bookworm-slim
RUN groupadd --system --gid 65532 nonroot \
    && useradd --system --uid 65532 --gid nonroot --home /nonexistent --shell /usr/sbin/nologin nonroot
COPY --from=build /out/demo-fixtures /usr/local/bin/demo-fixtures
USER nonroot
EXPOSE 80
# Control plane binds 127.0.0.1:9090 inside the container (not published publicly).
ENTRYPOINT ["/usr/local/bin/demo-fixtures"]
