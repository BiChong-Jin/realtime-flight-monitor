# ── Stage 1: Build ────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Download dependencies first (maximises layer cache reuse)
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -ldflags="-s -w" -o /flight-monitor .

# ── Stage 2: Runtime ──────────────────────────────────────────────────────────
FROM alpine:3.19

# ca-certificates: required for HTTPS calls to api.adsb.lol
# wget: used by the docker-compose healthcheck
RUN apk add --no-cache ca-certificates wget

RUN addgroup -S app && adduser -S app -G app

WORKDIR /app
COPY --from=builder /flight-monitor .

USER app

EXPOSE 8080
ENTRYPOINT ["/app/flight-monitor"]
