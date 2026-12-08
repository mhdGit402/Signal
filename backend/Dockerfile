# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/signal ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -S signal \
    && adduser -S -G signal signal
WORKDIR /app
COPY --from=build /out/signal /app/signal
USER signal
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=6 \
    CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null || exit 1
ENTRYPOINT ["/app/signal"]
