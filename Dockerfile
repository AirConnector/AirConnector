# syntax=docker/dockerfile:1.7

ARG NODE_VERSION=22
ARG GO_VERSION=1.22

# -----------------------------------------------------------------------------
# Frontend: build the Vue application on the native build platform.
# -----------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS web-builder

WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci --no-audit --no-fund

COPY web/ ./
RUN npm run build

# -----------------------------------------------------------------------------
# Backend: cross-compile a fully static Go binary for the target platform.
# -----------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS go-builder

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
COPY --from=web-builder /src/webdist ./webdist

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out \
    && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
       go build -trimpath \
         -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildTime=${BUILD_TIME}" \
         -o /out/airconnector .

# -----------------------------------------------------------------------------
# Runtime: a small, non-root image with persistent SQLite storage.
# -----------------------------------------------------------------------------
FROM alpine:3.21

LABEL org.opencontainers.image.title="AirConnector" \
      org.opencontainers.image.description="Lightweight WebSSH and SFTP manager" \
      org.opencontainers.image.source="https://github.com/AirConnector/AirConnector"

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 airconnector \
    && adduser -S -D -H -u 10001 -G airconnector airconnector \
    && mkdir -p /data \
    && chown -R airconnector:airconnector /data

COPY --from=go-builder /out/airconnector /usr/local/bin/airconnector

WORKDIR /app
ENV APP_LISTEN_ADDR=:8080 \
    APP_DB_PATH=/data/webssh.db \
    APP_TRUSTED_PROXIES= \
    APP_PTY_GRACE_SECONDS=120 \
    APP_PTY_BUFFER_KB=512 \
    APP_SSH_RECONNECT_TIMEOUT_SECONDS=300 \
    TZ=UTC

EXPOSE 8080
VOLUME ["/data"]

USER airconnector

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/api/health"]

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/airconnector"]
