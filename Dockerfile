# Stage 1: Build single pure-Go static binary
FROM golang:1.27-bookworm AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/nkb-sop-server ./cmd/server

# Stage 2: Minimal runtime with headless Chromium + fonts + Asia/Manila timezone
FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    chromium \
    curl \
    fonts-dejavu-core \
    fonts-liberation \
    tzdata \
    && rm -rf /var/lib/apt/lists/*

ENV TZ=Asia/Manila
ENV SOP_ADDR=:4000
ENV SOP_DATA_DIR=/app/data
ENV SOP_BROWSER_PATH=/usr/bin/chromium
ENV SOP_SECURE_COOKIE=true

WORKDIR /app
COPY --from=builder /out/nkb-sop-server /app/nkb-sop-server
RUN mkdir -p /app/data/storage/signatures /app/data/storage/avatars /app/data/storage/uploads /app/data/storage/pdfs /app/data/storage/forms

EXPOSE 4000

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS http://127.0.0.1:4000/login >/dev/null || exit 1

ENTRYPOINT ["/app/nkb-sop-server"]
