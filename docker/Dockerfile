# syntax=docker/dockerfile:1
#
# Builds the adSpy poller and web server for local development.
# The build context is the repository root:
#   docker compose -f docker/docker-compose.yml build

ARG GO_VERSION=1.27.5

# Svelte frontend, embedded into the web server binary below.
FROM oven/bun:1 AS frontend
WORKDIR /src/web/frontend
COPY web/frontend/package.json web/frontend/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/frontend/ ./
RUN bun run build

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=frontend /src/web/frontend/dist ./web/frontend/dist
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -o /out/adspy-poller ./cmd/poller && \
    go build -o /out/adspy-web ./cmd/web

FROM alpine:3 AS runtime
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 adspy
WORKDIR /app
USER adspy

FROM runtime AS poller
COPY --from=build /out/adspy-poller /usr/local/bin/adspy-poller
ENTRYPOINT ["adspy-poller"]

FROM runtime AS web
COPY --from=build /out/adspy-web /usr/local/bin/adspy-web
# Listen on every interface of the container, so that its port can be published.
ENV WEB_LISTEN_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["adspy-web"]
