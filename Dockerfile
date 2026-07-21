# syntax=docker/dockerfile:1.7
FROM golang:1.24.10-alpine3.22 AS builder
ARG SERVICE
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY common ./common
COPY service ./service
COPY cmd ./cmd
RUN test -n "$SERVICE" && go build -trimpath -ldflags="-s -w -buildid=" -o "/out/relayim-${SERVICE}" "./cmd/relayim-${SERVICE}"

FROM alpine:3.22.1 AS runtime
ARG SERVICE
RUN apk add --no-cache ca-certificates curl tzdata \
    && addgroup -S relayim \
    && adduser -S -D -H -G relayim relayim
COPY --from=builder --chown=relayim:relayim "/out/relayim-${SERVICE}" "/usr/local/bin/relayim-${SERVICE}"
USER relayim:relayim
EXPOSE 8080
