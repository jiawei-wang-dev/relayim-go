#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run_dir="$(mktemp -d /tmp/relayim-phase3-e2e.XXXXXX)"
compose_project="relayim-phase3-e2e"
env_file="$run_dir/compose.env"
delivery_file="$run_dir/verification.delivery"
user_log="$run_dir/user.log"
gateway_log="$run_dir/gateway.log"
user_pid=""
gateway_pid=""

cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then
    [[ -f "$user_log" ]] && { echo "User API log tail:" >&2; tail -20 "$user_log" >&2; }
    [[ -f "$gateway_log" ]] && { echo "Gateway log tail:" >&2; tail -20 "$gateway_log" >&2; }
  fi
  if [[ -n "$gateway_pid" ]]; then kill -TERM "$gateway_pid" 2>/dev/null || true; wait "$gateway_pid" 2>/dev/null || true; fi
  if [[ -n "$user_pid" ]]; then kill -TERM "$user_pid" 2>/dev/null || true; wait "$user_pid" 2>/dev/null || true; fi
  docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$run_dir"
	return "$status"
}
trap cleanup EXIT INT TERM

mysql_password="$(openssl rand -hex 16)"
redis_password="$(openssl rand -hex 16)"
minio_access="e2e$(openssl rand -hex 6)"
minio_secret="$(openssl rand -hex 20)"
jwt_secret="$(openssl rand -hex 32)"
identity_secret="$(openssl rand -hex 32)"
verification_pepper="$(openssl rand -hex 32)"

printf '%s\n' \
  "RELAYIM_MYSQL_ROOT_PASSWORD=$mysql_password" \
  "RELAYIM_MYSQL_PASSWORD=$mysql_password" \
  "RELAYIM_MYSQL_DATABASE=relayim" \
  "RELAYIM_MYSQL_USER=relayim" \
  "RELAYIM_MYSQL_PORT=13306" \
  "RELAYIM_REDIS_PASSWORD=$redis_password" \
  "RELAYIM_REDIS_PORT=16379" \
  "RELAYIM_ETCD_PORT=12379" \
  "RELAYIM_MINIO_ACCESS_KEY=$minio_access" \
  "RELAYIM_MINIO_SECRET_KEY=$minio_secret" \
  "RELAYIM_MINIO_PORT=19000" \
  "RELAYIM_MINIO_CONSOLE_PORT=19001" >"$env_file"
chmod 600 "$env_file"

docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" down --volumes --remove-orphans >/dev/null 2>&1 || true
docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" up -d --wait mysql redis etcd minio >/dev/null

export GOTOOLCHAIN=local
export GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}"
export RELAYIM_ENVIRONMENT=test
export RELAYIM_MYSQL_DSN="relayim:${mysql_password}@tcp(127.0.0.1:13306)/relayim?parseTime=true&loc=UTC&charset=utf8mb4"
export RELAYIM_REDIS_ADDR=127.0.0.1:16379
export RELAYIM_REDIS_PASSWORD="$redis_password"
export RELAYIM_REDIS_NAMESPACE=relayim-e2e
export RELAYIM_ETCD_ENDPOINTS=127.0.0.1:12379
export RELAYIM_JWT_SIGNING_KEY="$jwt_secret"
export RELAYIM_INTERNAL_IDENTITY_SECRET="$identity_secret"
export RELAYIM_VERIFICATION_PEPPER="$verification_pepper"
export RELAYIM_TEST_VERIFICATION_FILE="$delivery_file"
export RELAYIM_SNOWFLAKE_WORKER_ID=0
export RELAYIM_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_MINIO_ENDPOINT=127.0.0.1:19000
export RELAYIM_MINIO_ACCESS_KEY="$minio_access"
export RELAYIM_MINIO_SECRET_KEY="$minio_secret"
export RELAYIM_MINIO_PUBLIC_URL=http://127.0.0.1:19000
export RELAYIM_USER_LISTEN_ADDR=127.0.0.1:18081
export RELAYIM_USER_ADVERTISE_ADDR=127.0.0.1:18081
export RELAYIM_GATEWAY_LISTEN_ADDR=127.0.0.1:18080
export RELAYIM_CORS_ALLOWED_ORIGINS=http://localhost:3000

(cd "$repo_dir" && go run ./cmd/relayim-migrate -dir migrations >/dev/null)
(cd "$repo_dir" && go build -o "$run_dir/relayim-user-api" ./cmd/relayim-user-api && go build -o "$run_dir/relayim-gateway" ./cmd/relayim-gateway)
"$run_dir/relayim-user-api" >"$user_log" 2>&1 & user_pid=$!
"$run_dir/relayim-gateway" >"$gateway_log" 2>&1 & gateway_pid=$!

for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/readyz >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS http://127.0.0.1:18080/readyz >/dev/null

account="phase3-$(date +%s)@example.com"
curl -fsS "http://127.0.0.1:18080/api/user/sendCaptcha?purpose=register&account=$account" >/dev/null
for _ in $(seq 1 20); do [[ -s "$delivery_file" ]] && break; sleep 0.2; done
code="$(awk -F'|' -v account="$account" '$1==account && $2=="register" {value=$3} END {print value}' "$delivery_file")"
[[ ${#code} -eq 6 ]]

register_response="$(curl -fsS http://127.0.0.1:18080/api/user/register -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\",\"confirmPassword\":\"Relay1234\",\"code\":\"$code\",\"nickname\":\"Phase Three\"}")"
access_token="$(jq -er '.data.token' <<<"$register_response")"
refresh_token="$(jq -er '.data.refreshToken' <<<"$register_response")"
user_id="$(jq -er '.data.userId' <<<"$register_response")"

login_response="$(curl -fsS http://127.0.0.1:18080/api/user/loginPassword -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\"}")"
access_token="$(jq -er '.data.token' <<<"$login_response")"
refresh_token="$(jq -er '.data.refreshToken' <<<"$login_response")"

profile="$(curl -fsS http://127.0.0.1:18080/api/user/getUserInfo -H "Authorization: Bearer $access_token" -H 'X-User-Id: 999999')"
[[ "$(jq -er '.data.userId' <<<"$profile")" == "$user_id" ]]

rotated="$(curl -fsS http://127.0.0.1:18080/api/user/auth/refresh -H 'Content-Type: application/json' -d "{\"refreshToken\":\"$refresh_token\"}")"
new_access="$(jq -er '.data.token' <<<"$rotated")"
new_refresh="$(jq -er '.data.refreshToken' <<<"$rotated")"
replay_status="$(curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/user/auth/refresh -H 'Content-Type: application/json' -d "{\"refreshToken\":\"$refresh_token\"}")"
[[ "$replay_status" == 401 ]]

curl -fsS "http://127.0.0.1:18080/api/user/balance/$user_id" -H "Authorization: Bearer $new_access" | jq -e '.data.balance == 0' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/user/balanceDetail/$user_id?pageSize=20" -H "Authorization: Bearer $new_access" | jq -e '.code == 0' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/user/uploadUrl?fileName=avatar.png&fileSize=128" -H "Authorization: Bearer $new_access" | jq -e '.data.uploadUrl | length > 0' >/dev/null
curl -fsS http://127.0.0.1:18080/api/user/logout -H "Authorization: Bearer $new_access" -H 'Content-Type: application/json' -d '{}' >/dev/null
[[ "$(curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/user/getUserInfo -H "Authorization: Bearer $new_access")" == 401 ]]
[[ "$(curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/user/auth/refresh -H 'Content-Type: application/json' -d "{\"refreshToken\":\"$new_refresh\"}")" == 401 ]]

kill -TERM "$gateway_pid" "$user_pid"
wait "$gateway_pid"; gateway_pid=""
wait "$user_pid"; user_pid=""
if rg -n "$access_token|$refresh_token|$new_access|$new_refresh|$code|$mysql_password|$redis_password|$minio_secret|$jwt_secret" "$user_log" "$gateway_log" >/dev/null; then
  echo "sensitive value found in service logs" >&2
  exit 1
fi
echo "phase 3 e2e passed"
