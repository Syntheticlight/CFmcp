# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/CFmcp ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -u 10001 cfmcp && \
    mkdir -p /workspace /data && \
    chown -R cfmcp:cfmcp /workspace /data
COPY --from=builder /out/CFmcp /usr/local/bin/CFmcp
USER cfmcp
WORKDIR /data
ENV HOST=0.0.0.0 PORT=2232 WORKSPACE_PATH=/workspace PERMISSION_MODE=full
EXPOSE 2232
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:${PORT}/health || exit 1
ENTRYPOINT ["/usr/local/bin/CFmcp"]
