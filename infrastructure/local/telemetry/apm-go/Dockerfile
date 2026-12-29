# Local APM demo service (synthetic telemetry only).
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /out/apm-go .

FROM debian:bookworm-slim
COPY --from=build /out/apm-go /usr/local/bin/apm-go
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/apm-go"]
