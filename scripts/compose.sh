#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
action="${1:-}"
env_file="${2:-.env}"
project="${3:-relayim}"
compose_file="$repo_dir/deploy/compose/docker-compose.yml"

if [[ "$env_file" != /* ]]; then env_file="$repo_dir/$env_file"; fi
if [[ ! -f "$env_file" ]]; then
  echo "missing $env_file; copy .env.example and replace every CHANGE_ME value" >&2
  exit 1
fi
compose=(docker compose --project-name "$project" --env-file "$env_file" -f "$compose_file")
export COMPOSE_PARALLEL_LIMIT="${COMPOSE_PARALLEL_LIMIT:-1}"

case "$action" in
  bootstrap)
    command -v docker >/dev/null
    command -v curl >/dev/null
    mkdir -p "$repo_dir/.runtime"
    # The service containers run as non-root users. Allow them to create the
    # local-only verification delivery file without allowing directory reads.
    chmod 733 "$repo_dir/.runtime"
    "${compose[@]}" config --quiet
    ;;
  up)
    "$0" bootstrap "$env_file" "$project"
    for service in minio minio-init migration relayim-user-rpc relayim-user-api relayim-offline relayim-redpacket relayim-message-worker relayim-realtime-a relayim-gateway; do
      "${compose[@]}" build "$service"
    done
    "${compose[@]}" up -d --no-build --wait
    ;;
  down)
    "${compose[@]}" down --remove-orphans
    ;;
  reset)
    echo "WARNING: removing only Docker resources in Compose project '$project', including its local volumes." >&2
    "${compose[@]}" down --volumes --remove-orphans
    ;;
  logs)
    "${compose[@]}" logs --tail=200
    ;;
  health)
    for target in relayim-gateway:8080 relayim-user-api:8081 relayim-realtime-a:8083 relayim-message-worker:8084 relayim-offline:8085 relayim-redpacket:8086 relayim-realtime-b:8083; do
      service="${target%:*}"
      container_port="${target##*:}"
      host_port="$("${compose[@]}" port "$service" "$container_port" | tail -n 1 | awk -F: '{print $NF}')"
      [[ "$host_port" =~ ^[0-9]+$ ]] || { echo "missing published port for $service:$container_port" >&2; exit 1; }
      curl --fail --silent --show-error --max-time 3 "http://127.0.0.1:$host_port/readyz" >/dev/null
    done
    "${compose[@]}" ps --status running
    ;;
  *)
    echo "usage: $0 {bootstrap|up|down|reset|logs|health} [env-file] [project]" >&2
    exit 2
    ;;
esac
