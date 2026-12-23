# Stage 1: Build static Go binary
FROM golang:1.24-alpine AS builder
WORKDIR /src

COPY go.mod ./
COPY main.go ./
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/dashboard .

# Stage 2: Minimal runtime image with CA certs (for HTTPS webhooks) & timezone data
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 10001 appuser

COPY --from=builder /out/dashboard /usr/local/bin/dashboard

USER appuser
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/dashboard"]
