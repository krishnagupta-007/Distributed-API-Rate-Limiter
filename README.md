# Distributed API Rate Limiter

A distributed HTTP rate limiter built with **Go**, **Gin**, **Redis**, and atomic **Lua scripts**. Multiple application instances share the same rate-limit state through Redis.

## Features

- Token Bucket and exact Sliding Window algorithms.
- Atomic read/decide/write operations using Redis Lua scripts.
- Redis server time, avoiding application-instance clock skew.
- Per-identity limits using an authenticated `api_key_id` in Gin context, falling back to client IP.
- Standard `RateLimit-*` headers and `Retry-After` on rejected requests.
- Docker Compose deployment and graceful HTTP shutdown.

## Requirements

- Go 1.23+
- Redis 7+
- Docker Compose (optional)

## Run locally

Start Redis, then run the API:

```bash
docker compose up -d redis
go mod download
go run ./cmd/server
```

Or start the complete stack:

```bash
docker compose up --build
```

The API listens on `:8080`.

## Configuration

| Variable | Default | Description |
|---|---:|---|
| `PORT` | `8080` | HTTP listen port |
| `REDIS_ADDR` | `localhost:6379` | Redis host and port |
| `RATE_LIMIT_ALGORITHM` | `token_bucket` | `token_bucket` or `sliding_window` |
| `RATE_LIMIT` | `10` | Request capacity / window limit |
| `RATE_WINDOW_SECONDS` | `60` | Refill/window duration in seconds |
| `GIN_MODE` | `release` | Gin mode |

## Try it

```bash
curl -i http://localhost:8080/health
curl -i http://localhost:8080/api/resource
```

Repeat the resource request until the configured limit is reached. A rejected request returns HTTP `429` and a `Retry-After` header.

## Identity and authentication

The limiter reads the authenticated identity from Gin context key `api_key_id`. An authentication middleware should validate credentials and set this value before the rate limiter runs. If no authenticated identity is present, the limiter uses Gin's client IP.

Do **not** use a raw client-supplied `X-API-Key` header as a trusted identity. If the service is behind a reverse proxy, configure Gin's trusted proxies correctly so client IP extraction cannot be spoofed.

## Algorithms

- **Token Bucket:** starts full, refills continuously at `limit / window`, and permits bursts up to `limit`.
- **Sliding Window:** stores request timestamps in a Redis sorted set and counts events inside the rolling window.

Both algorithms execute atomically in Redis and use Redis server time.

## Tests

```bash
go test ./...
go test -race ./...
```

Redis integration tests can be run by setting `REDIS_TEST_ADDR` to a disposable Redis instance, for example `localhost:6379`.

## Production considerations

Before exposing this service publicly, add an authentication/key-management layer, TLS at the ingress, Redis authentication and network isolation, explicit trusted-proxy configuration, metrics, load tests, and operational alerts. Redis availability is currently fail-closed: protected requests receive HTTP 503 if Redis is unavailable.
