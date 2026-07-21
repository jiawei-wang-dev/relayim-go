#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run_dir="$(mktemp -d /tmp/relayim-phase4-e2e.XXXXXX)"
compose_project="relayim-phase4-e2e"
env_file="$run_dir/compose.env"
delivery_file="$run_dir/verification.delivery"
user_log="$run_dir/user.log"
gateway_log="$run_dir/gateway.log"
rpc_log="$run_dir/rpc.log"
user_pid=""
gateway_pid=""
rpc_pid=""

cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then
    for log in "$user_log" "$gateway_log" "$rpc_log"; do
      [[ -f "$log" ]] && { echo "$(basename "$log") tail:" >&2; tail -30 "$log" >&2; }
    done
  fi
  for pid in "$gateway_pid" "$rpc_pid" "$user_pid"; do
    if [[ -n "$pid" ]]; then kill -TERM "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  done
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

docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" up -d --wait mysql redis etcd minio >/dev/null

export GOTOOLCHAIN=local
export GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}"
export RELAYIM_ENVIRONMENT=test
export RELAYIM_MYSQL_DSN="relayim:${mysql_password}@tcp(127.0.0.1:13306)/relayim?parseTime=true&loc=UTC&charset=utf8mb4"
export RELAYIM_REDIS_ADDR=127.0.0.1:16379
export RELAYIM_REDIS_PASSWORD="$redis_password"
export RELAYIM_REDIS_NAMESPACE=relayim-phase4-e2e
export RELAYIM_ETCD_ENDPOINTS=127.0.0.1:12379
export RELAYIM_JWT_SIGNING_KEY="$jwt_secret"
export RELAYIM_INTERNAL_IDENTITY_SECRET="$identity_secret"
export RELAYIM_VERIFICATION_PEPPER="$verification_pepper"
export RELAYIM_TEST_VERIFICATION_FILE="$delivery_file"
export RELAYIM_SNOWFLAKE_WORKER_ID=0
export RELAYIM_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID=1
export RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_MINIO_ENDPOINT=127.0.0.1:19000
export RELAYIM_MINIO_ACCESS_KEY="$minio_access"
export RELAYIM_MINIO_SECRET_KEY="$minio_secret"
export RELAYIM_MINIO_PUBLIC_URL=http://127.0.0.1:19000
export RELAYIM_USER_LISTEN_ADDR=127.0.0.1:18081
export RELAYIM_USER_ADVERTISE_ADDR=127.0.0.1:18081
export RELAYIM_USER_RPC_LISTEN_ADDR=127.0.0.1:18082
export RELAYIM_USER_RPC_ADVERTISE_ADDR=127.0.0.1:18082
export RELAYIM_GATEWAY_LISTEN_ADDR=127.0.0.1:18080
export RELAYIM_CORS_ALLOWED_ORIGINS=http://localhost:3000

(cd "$repo_dir" && go run ./cmd/relayim-migrate -dir migrations >/dev/null)
(cd "$repo_dir" && RELAYIM_TEST_MYSQL_ADMIN_DSN="root:${mysql_password}@tcp(127.0.0.1:13306)/?parseTime=true&loc=UTC" go test ./tests/schema -run TestMySQL8MigrationIntegration -count=1)
(cd "$repo_dir" && go build -o "$run_dir/relayim-user-api" ./cmd/relayim-user-api && go build -o "$run_dir/relayim-user-rpc" ./cmd/relayim-user-rpc && go build -o "$run_dir/relayim-gateway" ./cmd/relayim-gateway)
"$run_dir/relayim-user-api" >"$user_log" 2>&1 & user_pid=$!
"$run_dir/relayim-user-rpc" >"$rpc_log" 2>&1 & rpc_pid=$!
"$run_dir/relayim-gateway" >"$gateway_log" 2>&1 & gateway_pid=$!

for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/readyz >/dev/null 2>&1 && nc -z 127.0.0.1 18082 >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS http://127.0.0.1:18080/readyz >/dev/null
nc -z 127.0.0.1 18082

register_user() {
  local label="$1" account response code
  account="phase4-${label}-$(date +%s%N)@example.com"
  curl -fsS "http://127.0.0.1:18080/api/user/sendCaptcha?purpose=register&account=$account" >/dev/null
  for _ in $(seq 1 30); do
    code="$(awk -F'|' -v account="$account" '$1==account && $2=="register" {value=$3} END {print value}' "$delivery_file" 2>/dev/null || true)"
    [[ ${#code} -eq 6 ]] && break
    sleep 0.2
  done

  if [[ ${#code} -ne 6 ]]; then
    echo "verification code was not delivered for user $label" >&2
    return 1
  fi
  response="$(curl -sS http://127.0.0.1:18080/api/user/register -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\",\"confirmPassword\":\"Relay1234\",\"code\":\"$code\",\"nickname\":\"Phase Four $label\"}")"
  if [[ "$(jq -er '.code' <<<"$response")" != 0 ]]; then
    echo "registration failed for user $label with code $(jq -er '.code' <<<"$response")" >&2
    return 1
  fi
  jq -er '[.data.userId,.data.token] | @tsv' <<<"$response"
}

IFS=$'\t' read -r user_a token_a <<<"$(register_user a)"
IFS=$'\t' read -r user_b token_b <<<"$(register_user b)"
IFS=$'\t' read -r user_c token_c <<<"$(register_user c)"

echo "phase4 e2e: friend request"
curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{"msg":"phase4 concurrent request one"}' >/dev/null & request_pid_one=$!
curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{"msg":"phase4 concurrent request two"}' >/dev/null & request_pid_two=$!
wait "$request_pid_one"
wait "$request_pid_two"
echo "phase4 e2e: application list and acceptance"
curl -fsS "http://127.0.0.1:18080/api/contact/$user_b/apply" -H "Authorization: Bearer $token_b" | jq -e --argjson sender "$user_a" '.data.items[0].senderId == $sender' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/contact/$user_b/application/1" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"receiveuserIds\":[\"$user_a\"]}" >/dev/null & accept_pid_one=$!
curl -fsS "http://127.0.0.1:18080/api/contact/$user_b/application/1" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"receiveuserIds\":[\"$user_a\"]}" >/dev/null & accept_pid_two=$!
wait "$accept_pid_one"
wait "$accept_pid_two"
single_session="$(curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" | jq -er '.data.sessionId')"
[[ -n "$single_session" ]]

# Repeating acceptance must reuse the unique single-session pair.
curl -fsS "http://127.0.0.1:18080/api/contact/$user_b/application/1" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"receiveuserIds\":[\"$user_a\"]}" | jq -e --arg session "$single_session" '.data[0].sessionId == ($session|tonumber)' >/dev/null

group_response="$(curl -fsS http://127.0.0.1:18080/api/group -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"creatorId\":$user_a,\"memberIds\":[$user_b]}")"
group_session="$(jq -er '.data.sessionId' <<<"$group_response")"
curl -fsS "http://127.0.0.1:18080/api/group/$group_session/members" -H "Authorization: Bearer $token_b" | jq -e '.data.items | length == 2' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/group/$group_session/count" -H "Authorization: Bearer $token_a" | jq -e '.data.memberCount == 2' >/dev/null

# A member cannot impersonate the owner or kick the owner.
status="$(curl -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/group/kick -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"sessionId\":\"$group_session\",\"operatorId\":$user_a,\"memberIds\":[$user_a]}")"
[[ "$status" == 403 ]]
curl -fsS http://127.0.0.1:18080/api/group/invite -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"inviterId\":$user_a,\"inviteeIds\":[$user_c]}" | jq -e --argjson id "$user_c" '.data.successIds == [$id]' >/dev/null
curl -fsS http://127.0.0.1:18080/api/group/kick -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":\"$group_session\",\"operatorId\":$user_a,\"memberIds\":[$user_c]}" | jq -e '.code == 0' >/dev/null

export RELAYIM_TEST_USER_RPC_ADDR=127.0.0.1:18082
export RELAYIM_TEST_USER_A_ID="$user_a"
export RELAYIM_TEST_USER_B_ID="$user_b"
export RELAYIM_TEST_SINGLE_SESSION_ID="$single_session"
export RELAYIM_TEST_GROUP_SESSION_ID="$group_session"
(cd "$repo_dir" && go test ./tests/social -run TestPhase4UserRPCIntegration -count=1)

sql="SELECT CONCAT((SELECT COUNT(*) FROM single_session_pair WHERE user_low_id=LEAST($user_a,$user_b) AND user_high_id=GREATEST($user_a,$user_b)),':',(SELECT COUNT(*) FROM user_session WHERE session_id=$single_session AND status=0),':',(SELECT COUNT(*) FROM system_notification WHERE message_id='social.friend.accepted.$user_b.$user_a'))"
invariants="$(docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T -e MYSQL_PWD="$mysql_password" mysql mysql -urelayim -Nse "$sql" relayim)"
[[ "$invariants" == "1:2:1" ]]

curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/block/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{}' | jq -e '.data == true' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/block/$user_b" -X DELETE -H "Authorization: Bearer $token_a" | jq -e '.data == true' >/dev/null

kill -TERM "$gateway_pid" "$rpc_pid" "$user_pid"
wait "$gateway_pid"; gateway_pid=""
wait "$rpc_pid"; rpc_pid=""
wait "$user_pid"; user_pid=""
if rg -n "$token_a|$token_b|$token_c|$mysql_password|$redis_password|$minio_secret|$jwt_secret" "$user_log" "$gateway_log" "$rpc_log" >/dev/null; then
  echo "sensitive value found in service logs" >&2
  exit 1
fi
echo "phase 4 e2e passed"
