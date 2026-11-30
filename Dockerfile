# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS builder

WORKDIR /src

ENV CGO_ENABLED=0 GOOS=linux

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/dramahub ./cmd/server

FROM alpine:3 AS runtime

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

WORKDIR /app

COPY --from=builder /out/dramahub /app/dramahub

USER app

EXPOSE 8080

ENV HTTP_ADDR=:8080 \
    APP_ENV=production \
    LOG_FORMAT=json \
    LOG_LEVEL=info

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/dramahub"]
