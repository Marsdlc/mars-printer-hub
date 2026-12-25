# Go 版镜像，在仓库根目录构建：
#   docker build -f server/Dockerfile -t mars-printer-hub:go .
# 目前只用于试运行，发布的镜像仍由根目录的 Dockerfile 构建。
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /build/frontend
COPY frontend/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /build/server
COPY server/go.mod server/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY server/cmd/ cmd/
COPY server/internal/ internal/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /tmp/mars-printer-hub ./cmd/server

# 截图和直播移植后需要在这里加上 ffmpeg
FROM alpine:3 AS runtime
RUN apk add --no-cache ca-certificates setpriv && mkdir -p /data && chown 10001:10001 /data
WORKDIR /app
COPY --from=build /tmp/mars-printer-hub ./
COPY --from=web /build/frontend/dist/ web/
COPY backend/src/main/resources/static/filaments.json web/
COPY LICENSE THIRD_PARTY_NOTICES.md ./
COPY --chmod=755 server/entrypoint.sh ./
VOLUME ["/data"]
EXPOSE 8123
ENTRYPOINT ["/app/entrypoint.sh"]
