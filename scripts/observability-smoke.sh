#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
env_file="${1:-.env}"
project="${2:-relayim}"
compose_file="$repo_dir/deploy/compose/docker-compose.yml"
if [[ "$env_file" != /* ]]; then env_file="$repo_dir/$env_file"; fi
[[ -f "$env_file" ]] || { echo "FAIL: missing $env_file" >&2; exit 1; }
compose=(docker compose --project-name "$project" --env-file "$env_file" -f "$compose_file")

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }
host_port() {
  local service=$1 container_port=$2 value
  value="$("${compose[@]}" port "$service" "$container_port" | tail -n 1 | awk -F: '{print $NF}')"
  [[ "$value" =~ ^[0-9]+$ ]] || fail "missing published port for $service:$container_port"
  printf '%s' "$value"
}

command -v curl >/dev/null || fail "curl is required"
command -v jq >/dev/null || fail "jq is required"
"$repo_dir/scripts/observability.sh" health "$env_file" "$project"
pass "Prometheus Ready, Grafana Health, and 10 scrape targets"

prometheus_port="$(host_port prometheus 9090)"
grafana_port="$(host_port grafana 3000)"
gateway_port="$(host_port relayim-gateway 8080)"
realtime_a_port="$(host_port relayim-realtime-a 8083)"
realtime_b_port="$(host_port relayim-realtime-b 8083)"
prometheus_url="http://127.0.0.1:$prometheus_port"

for target in relayim-gateway:8080 relayim-user-api:8081 relayim-user-rpc:9091 relayim-realtime-a:8083 relayim-realtime-b:8083 relayim-message-worker:8084 relayim-offline:8085 relayim-redpacket:8086; do
  first_line="$("${compose[@]}" exec -T prometheus wget -q -O - "http://$target/metrics" | sed -n '1p')"
  [[ "$first_line" == \#* ]] || fail "$target /metrics did not return Prometheus text"
done
pass "all eight application /metrics endpoints"

grafana_id="$("${compose[@]}" ps -q grafana)"
[[ -n "$grafana_id" ]] || fail "Grafana container is missing"
grafana_user="$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$grafana_id" | awk -F= '$1=="GF_SECURITY_ADMIN_USER"{print substr($0,index($0,"=")+1)}')"
grafana_password="$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$grafana_id" | awk -F= '$1=="GF_SECURITY_ADMIN_PASSWORD"{print substr($0,index($0,"=")+1)}')"
[[ -n "$grafana_user" && -n "$grafana_password" ]] || fail "Grafana admin environment is incomplete"
for uid in relayim-system-overview relayim-messaging-reliability; do
  curl -fsS -u "$grafana_user:$grafana_password" "http://127.0.0.1:$grafana_port/api/dashboards/uid/$uid" | jq -e --arg uid "$uid" '.dashboard.uid == $uid and .meta.provisioned == true' >/dev/null || fail "dashboard $uid is not provisioned"
done
pass "two Grafana dashboards provisioned"

for dashboard in "$repo_dir"/deploy/observability/grafana/dashboards/*.json; do
  while IFS= read -r expression; do
    query="$(printf '%s' "$expression" | sed -e 's/\$__rate_interval/5m/g' -e 's/\$service/.*/g' -e 's/\$node/.*/g' -e 's/\$consumer/.*/g' -e 's/\$stream/.*/g')"
    curl -fsSG "$prometheus_url/api/v1/query" --data-urlencode "query=$query" | jq -e '.status == "success" and (.error == null)' >/dev/null || fail "PromQL rejected: $expression"
  done < <(jq -r '.. | objects | .expr? // empty' "$dashboard")
done
pass "every dashboard PromQL expression accepted by Prometheus"

user_api_id="$("${compose[@]}" ps -q relayim-user-api)"
verification_file="$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/runtime"}}{{.Source}}/verification.delivery{{end}}{{end}}' "$user_api_id")"
[[ -n "$verification_file" ]] || fail "verification delivery mount is missing"
export RELAYIM_TEST_OBSERVABILITY=1
export RELAYIM_TEST_GATEWAY_URL="http://127.0.0.1:$gateway_port"
export RELAYIM_TEST_PROMETHEUS_URL="$prometheus_url"
export RELAYIM_TEST_VERIFICATION_FILE="$verification_file"
export RELAYIM_TEST_WS_ORIGIN=http://localhost:3000
export RELAYIM_TEST_WS_A="ws://127.0.0.1:$realtime_a_port/ws/chat"
export RELAYIM_TEST_WS_B="ws://127.0.0.1:$realtime_b_port/ws/chat"
export GOTOOLCHAIN=local
export GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}"
(cd "$repo_dir" && go test ./tests/observability -run TestObservabilityWebSocketAndMessageMetrics -count=1 -timeout=90s)
pass "real WebSocket connection, disconnect, message flow, and metric changes"
echo "OBSERVABILITY SMOKE PASS"
