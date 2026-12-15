FROM golang:1.22-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY main.go ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/demo-webhook .

FROM debian:bookworm-slim
RUN groupadd --system --gid 65532 nonroot \
    && useradd --system --uid 65532 --gid nonroot --home /nonexistent --shell /usr/sbin/nologin nonroot
COPY --from=build /out/demo-webhook /usr/local/bin/demo-webhook
USER nonroot
EXPOSE 80
ENTRYPOINT ["/usr/local/bin/demo-webhook"]
