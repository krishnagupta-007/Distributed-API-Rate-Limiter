FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /rate-limiter ./cmd/server

FROM alpine:3.20
RUN adduser -D -H app
USER app
COPY --from=build /rate-limiter /rate-limiter
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 CMD wget -q --spider http://127.0.0.1:8080/health || exit 1
ENTRYPOINT ["/rate-limiter"]
