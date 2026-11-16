# syntax=docker/dockerfile:1.7
FROM golang:1.24.10-alpine3.22 AS builder
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY common ./common
COPY service ./service
COPY cmd ./cmd
ARG SERVICE
RUN --mount=type=cache,target=/root/.cache/go-build test -n "$SERVICE" && go build -trimpath -ldflags="-s -w -buildid=" -o "/out/relayim-${SERVICE}" "./cmd/relayim-${SERVICE}"

FROM alpine:3.22.1 AS runtime
RUN apk add --no-cache ca-certificates curl tzdata netcat-openbsd \
    && addgroup -S relayim \
    && adduser -S -D -H -G relayim relayim
# BusyBox nc can exit 0 on DNS failure; readiness must fail closed.
RUN if nc -z -w 1 relayim-healthcheck.invalid 1; then exit 1; fi
ARG SERVICE
COPY --from=builder --chown=relayim:relayim "/out/relayim-${SERVICE}" "/usr/local/bin/relayim-${SERVICE}"
USER relayim:relayim
EXPOSE 8080
