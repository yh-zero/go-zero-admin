# 从仓库根目录构建后端和前端产物。
FROM golang:1.27.3-alpine AS go-source
WORKDIR /src
ENV CGO_ENABLED=0 GOMAXPROCS=2
# 单一代理被阻断时仍允许备用镜像和直连。
ENV GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct
COPY go-zero-admin/go.mod go-zero-admin/go.sum ./
RUN go mod download
COPY go-zero-admin/application/ ./application/
COPY go-zero-admin/pkg/ ./pkg/

FROM go-source AS go-build
# 演示栈通过 Compose 服务名直连 RPC，无需 Kubernetes 服务发现。
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -tags=no_k8s -p 1 -trimpath -ldflags="-s -w" -o /out/api ./application/admin/api && \
    go build -mod=readonly -tags=no_k8s -p 1 -trimpath -ldflags="-s -w" -o /out/admin-rpc ./application/admin/rpc

FROM go-source AS file-build
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -tags=no_k8s -p 1 -trimpath -ldflags="-s -w" -o /out/file-rpc ./application/file/rpc

FROM go-source AS ai-build
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -tags=no_k8s -p 1 -trimpath -ldflags="-s -w" -o /out/ai-rpc ./application/ai/rpc

FROM go-source AS migrate-build
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -p 1 -trimpath -ldflags="-s -w" -o /out/migrate ./pkg/cmd/migrate

FROM alpine:3.24.2 AS runtime
WORKDIR /app
COPY --from=go-source /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=go-source /usr/local/go/lib/time/zoneinfo.zip /usr/share/zoneinfo.zip
ENV ZONEINFO=/usr/share/zoneinfo.zip

FROM runtime AS core
COPY --from=go-build /out/ ./

FROM runtime AS files
COPY --from=file-build /out/file-rpc ./

FROM runtime AS ai
COPY --from=ai-build /out/ai-rpc ./

FROM runtime AS migrate
COPY --from=migrate-build /out/migrate ./
ENTRYPOINT ["/app/migrate", "-f", "/app/etc/migrate.yaml"]

FROM node:24-bookworm-slim AS web-build
WORKDIR /src/go-zero-admin-react
COPY go-zero-admin-react/package.json go-zero-admin-react/pnpm-lock.yaml ./
RUN npm install --global "$(node -p 'require("./package.json").packageManager')" && \
    pnpm install --frozen-lockfile
COPY go-zero-admin-react/ ./
RUN GOMAXPROCS=2 RAYON_NUM_THREADS=2 pnpm run build

FROM nginx:1.27.5-alpine-slim AS web
# 限定演示栈进程数。1536 个并发代理请求可占用 3072 个连接，给分配不均和空闲连接留余量。
RUN sed -i -e 's/^worker_processes .*auto;/worker_processes 4;/' \
    -e 's/worker_connections[[:space:]]*[0-9]*;/worker_connections 4096;/' /etc/nginx/nginx.conf
COPY go-zero-admin/docker/quickstart/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=web-build /src/go-zero-admin-react/dist/ /usr/share/nginx/html/
