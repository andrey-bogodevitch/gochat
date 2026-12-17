# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gochat ./cmd/gochat

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 gochat \
    && adduser -S -D -H -u 10001 -G gochat -s /sbin/nologin gochat \
    && mkdir -p /app/data \
    && chown -R gochat:gochat /app
WORKDIR /app
COPY --from=build --chown=gochat:gochat /out/gochat ./gochat
COPY --chown=gochat:gochat config.yaml ./config.yaml
COPY --from=web --chown=gochat:gochat /src/web/dist ./web/dist
USER gochat
EXPOSE 8080
VOLUME ["/app/data"]
ENTRYPOINT ["/app/gochat"]
