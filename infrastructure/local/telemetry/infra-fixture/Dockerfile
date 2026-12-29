# Local infrastructure demo fixture (T015).
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod *.go ./
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /out/infra-fixture .

FROM debian:bookworm-slim
COPY --from=build /out/infra-fixture /usr/local/bin/infra-fixture
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/infra-fixture"]
