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

host_port() {
  local service=$1 container_port=$2 value
  value="$("${compose[@]}" port "$service" "$container_port" | tail -n 1 | awk -F: '{print $NF}')"
  [[ "$value" =~ ^[0-9]+$ ]] || { echo "missing published port for $service:$container_port" >&2; exit 1; }
  printf '%s' "$value"
}

case "$action" in
  up)
    "$repo_dir/scripts/compose.sh" up "$env_file" "$project"
    "$0" health "$env_file" "$project"
    ;;
  down)
    "$repo_dir/scripts/compose.sh" down "$env_file" "$project"
    ;;
  health)
    prometheus_port="$(host_port prometheus 9090)"
    grafana_port="$(host_port grafana 3000)"
    curl --fail --silent --show-error --max-time 5 "http://127.0.0.1:$prometheus_port/-/ready" >/dev/null
    curl --fail --silent --show-error --max-time 5 "http://127.0.0.1:$grafana_port/api/health" | jq -e '.database == "ok"' >/dev/null
    targets="$(curl --fail --silent --show-error --max-time 5 "http://127.0.0.1:$prometheus_port/api/v1/targets?state=active")"
    jq -e '
      ([.data.activeTargets[] | select(.labels.job == "relayim-applications")] | length == 8) and
      ([.data.activeTargets[] | select(.labels.job == "relayim-applications") | .health] | all(. == "up")) and
      ([.data.activeTargets[] | select(.labels.job == "kafka-exporter") | .health] == ["up"]) and
      ([.data.activeTargets[] | select(.labels.job == "redis-exporter") | .health] == ["up"])
    ' <<<"$targets" >/dev/null
    printf 'RelayIM observability healthy: Prometheus=%s Grafana=%s targets=10/10\n' "$prometheus_port" "$grafana_port"
    ;;
  *)
    echo "usage: $0 {up|down|health} [env-file] [project]" >&2
    exit 2
    ;;
esac
