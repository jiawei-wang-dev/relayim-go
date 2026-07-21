#!/bin/sh
set -eu

: "${RELAYIM_MYSQL_DSN:?RELAYIM_MYSQL_DSN is required}"

GOTOOLCHAIN=local GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}" \
  go run ./cmd/relayim-migrate -dir migrations "$@"
