FROM golang:1.21-alpine AS builder

WORKDIR /app

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Build both binaries
COPY . .
RUN CGO_ENABLED=1 go build -o /out/gateway ./cmd/gateway
RUN CGO_ENABLED=1 go build -o /out/admin ./cmd/admin

# ------------------------------------------------------------------
FROM alpine:3.19

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

COPY --from=builder /out/gateway /app/gateway
COPY --from=builder /out/admin   /app/admin

EXPOSE 8000 8080 9090

ENTRYPOINT ["/app/gateway"]
