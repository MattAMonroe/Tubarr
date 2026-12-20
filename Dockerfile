# syntax=docker/dockerfile:1

FROM node:22-alpine AS client
WORKDIR /build
COPY react-client/package.json react-client/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY react-client/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=client /build/dist ./internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tubarr ./cmd/tubarr

FROM alpine:3.21
# yt-dlp comes from pip, not apk: Alpine's package lags releases and old
# versions silently return empty listings for some YouTube playlists.
# The tubarr user runs as uid 1000 / gid 999 to match host-side user
# mappings. The ffmpeg dependency chain claims gid 999 for the "ping"
# group, which is dropped so the gid can be reused.
RUN apk add --no-cache python3 py3-pip ffmpeg tzdata ca-certificates \
    && pip3 install --no-cache-dir --break-system-packages yt-dlp \
    && { delgroup ping 2>/dev/null || true; } \
    && addgroup -g 999 tubarr \
    && adduser -D -u 1000 -G tubarr tubarr \
    && mkdir -p /data /config /db \
    && chown -R 1000:999 /data /config /db
COPY --from=server /tubarr /usr/local/bin/tubarr
USER tubarr
WORKDIR /app
# The sqlite database (/db) and downloads (/data) live on separate
# volumes so neither has to be backed up or moved with the other.
VOLUME ["/data", "/config", "/db"]
ENV TUBARR_DATABASE_DRIVER=sqlite \
    TUBARR_DATABASE_DSN=/db/tubarr.db \
    TUBARR_DOWNLOADS_DIR=/data/downloads \
    TUBARR_APP_PORT=8080
EXPOSE 8080
ENTRYPOINT ["tubarr"]
CMD ["-config", "/config/config.yaml"]
