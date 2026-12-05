ARG GO_IMAGE=golang:1.26-alpine
ARG RUNTIME_IMAGE=alpine:3.23
FROM ${GO_IMAGE} AS build
ENV GOMAXPROCS=2
RUN apk add --no-cache gcc musl-dev
WORKDIR /src
COPY server-go/go.mod server-go/go.sum ./
RUN go mod download
COPY server-go/ ./
ARG VERSION
RUN CGO_ENABLED=1 go build -p 2 -tags osusergo,netgo -trimpath -ldflags="-s -w -X main.version=${VERSION} -linkmode external -extldflags -static" -o /out/ledger ./cmd/ledger
FROM scratch AS release
COPY --from=build /out/ledger /bin/ledger
COPY web /web
COPY deploy/linux /deploy
COPY docs/deployment.md /DEPLOYMENT.md
FROM ${RUNTIME_IMAGE}
RUN apk add --no-cache ca-certificates tzdata && addgroup -S ledger && adduser -S -G ledger ledger && mkdir /data && chown ledger:ledger /data
COPY --from=build /out/ledger /usr/local/bin/ledger
COPY web /app/web
USER ledger
ENV LEDGER_DB_PATH=/data/ledger.sqlite3 LEDGER_WEB_DIR=/app/web LEDGER_LISTEN=0.0.0.0:8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 CMD ["/usr/local/bin/ledger", "healthcheck", "--url", "http://127.0.0.1:8080/readyz"]
CMD ["/usr/local/bin/ledger"]
