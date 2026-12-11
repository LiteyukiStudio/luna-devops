# 构建前端静态资源，供 API 镜像在 embed_web 模式下内嵌 SPA。
FROM node:24.22.2-alpine AS web-build

WORKDIR /src

ARG VITE_APP_COMMIT_SHA=dev

# 固定 pnpm 版本，与 web/package.json 声明保持一致。
RUN npm install -g pnpm@11.1.0

# 先复制依赖清单以复用 Docker layer cache，再复制完整前端源码。
COPY packages/ai-interaction-card-contract ./packages/ai-interaction-card-contract
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./web/
RUN pnpm --dir web install --frozen-lockfile

COPY web/ ./web/
COPY openapi/openapi.yaml ./openapi/openapi.yaml
RUN pnpm --dir web build

# 构建期从 Outline 公开分享集合拉取最新文档快照，供 Go API (MCP) 离线内嵌检索。
FROM node:24.22.2-alpine AS docs-fetch

WORKDIR /src

ARG OUTLINE_DOCS_SHARE_URL=https://docs.liteyuki.org/s/ed4af933-2ca6-49a8-a2d6-9a4ab245392f
COPY scripts/fetch-outline-docs.mjs ./scripts/fetch-outline-docs.mjs
RUN OUTLINE_DOCS_SHARE_URL="${OUTLINE_DOCS_SHARE_URL}" node ./scripts/fetch-outline-docs.mjs --out /src/docs/snapshot/outline.json

# 准备 Go 源码和依赖缓存，后续普通构建与内嵌前端构建共用该阶段。
FROM golang:1.26.12-alpine AS source

WORKDIR /src

# 先下载 Go module 依赖，减少业务代码变更导致的重复下载。
COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=docs-fetch /src/docs/snapshot/outline.json ./docs/snapshot/outline.json

# 构建指定命令入口，默认 TARGET=api；worker 可通过 build-arg 复用。
FROM source AS build

ARG TARGET=api
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/${TARGET}

# 数据卷迁移 Job 与 Worker 使用同一版本镜像，但以独立入口执行。
# 使用 BuildKit 目标平台参数，确保多架构 Worker 镜像中的辅助二进制架构一致。
FROM source AS build-volume-transfer

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/luna-volume-transfer ./cmd/volume-transfer

# 构建内嵌前端静态资源的 API 二进制，用于完整平台部署镜像。
FROM source AS build-embed-web

COPY --from=web-build /src/web/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -tags=embed_web -ldflags="-s -w" -o /out/app ./cmd/api

# API 完整部署运行镜像：包含 embed_web 构建产物，可直接提供前端 SPA。
FROM alpine:3.22 AS runtime-embed-web

ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}

# 安装运行期所需证书、git 和 docker CLI，并创建非 root 用户运行应用。
RUN apk add --no-cache ca-certificates docker-cli git && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=build-embed-web /out/app /app/app

USER app
EXPOSE 8080

ENTRYPOINT ["/app/app"]

# 普通运行镜像：用于 api / worker 等不需要内嵌前端的目标。
FROM alpine:3.22 AS runtime

ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}

# 保持与 embed_web runtime 相同的基础运行环境，降低不同镜像目标的差异。
RUN apk add --no-cache ca-certificates docker-cli git && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=build /out/app /app/app

USER app
EXPOSE 8080

ENTRYPOINT ["/app/app"]

# Worker 运行镜像同时交付数据卷迁移入口，供 Kubernetes Job 覆盖默认 ENTRYPOINT 后执行。
FROM runtime AS runtime-worker

COPY --from=build-volume-transfer --chmod=0755 /out/luna-volume-transfer /usr/local/bin/luna-volume-transfer

# 在构建阶段验证非 root Worker 用户可以执行迁移入口。
RUN test -x /usr/local/bin/luna-volume-transfer

# Gateway Traffic Probe 运行镜像：只需要证书和独立 9090 健康/指标端口。
FROM alpine:3.22 AS runtime-probe

ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}

RUN apk add --no-cache ca-certificates && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=build /out/app /app/app

USER app
EXPOSE 9090

ENTRYPOINT ["/app/app"]
