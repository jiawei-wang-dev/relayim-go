#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run_dir="$(mktemp -d /tmp/relayim-phase6-e2e.XXXXXX)"
compose_project="relayim-phase6-e2e"
env_file="$run_dir/compose.env"
delivery_file="$run_dir/verification.delivery"
user_log="$run_dir/user.log"
rpc_log="$run_dir/rpc.log"
gateway_log="$run_dir/gateway.log"
worker_log="$run_dir/worker.log"
offline_log="$run_dir/offline.log"
realtime_a_log="$run_dir/realtime-a.log"
realtime_b_log="$run_dir/realtime-b.log"
user_pid="" rpc_pid="" gateway_pid="" worker_pid="" offline_pid="" realtime_a_pid="" realtime_b_pid=""

cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then
    for log in "$user_log" "$rpc_log" "$gateway_log" "$worker_log" "$offline_log" "$realtime_a_log" "$realtime_b_log"; do
      [[ -f "$log" ]] && { echo "$(basename "$log") tail:" >&2; tail -40 "$log" >&2; }
    done
  fi
  for pid in "$realtime_b_pid" "$realtime_a_pid" "$worker_pid" "$offline_pid" "$gateway_pid" "$rpc_pid" "$user_pid"; do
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

docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" up -d --wait mysql redis etcd minio kafka canal >/dev/null
docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --create --if-not-exists --topic message-topic --partitions 3 --replication-factor 1 >/dev/null
docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --create --if-not-exists --topic notification-topic --partitions 3 --replication-factor 1 >/dev/null

export GOTOOLCHAIN=local GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}" RELAYIM_ENVIRONMENT=test
export RELAYIM_MYSQL_DSN="relayim:${mysql_password}@tcp(127.0.0.1:13306)/relayim?parseTime=true&loc=UTC&charset=utf8mb4"
export RELAYIM_REDIS_ADDR=127.0.0.1:16379 RELAYIM_REDIS_PASSWORD="$redis_password" RELAYIM_REDIS_NAMESPACE=relayim-phase6-e2e RELAYIM_ETCD_ENDPOINTS=127.0.0.1:12379
export RELAYIM_KAFKA_BROKERS=127.0.0.1:9092
export RELAYIM_JWT_SIGNING_KEY="$jwt_secret" RELAYIM_INTERNAL_IDENTITY_SECRET="$identity_secret" RELAYIM_VERIFICATION_PEPPER="$verification_pepper" RELAYIM_TEST_VERIFICATION_FILE="$delivery_file"
export RELAYIM_SNOWFLAKE_WORKER_ID=0 RELAYIM_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID=1 RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_MINIO_ENDPOINT=127.0.0.1:19000 RELAYIM_MINIO_ACCESS_KEY="$minio_access" RELAYIM_MINIO_SECRET_KEY="$minio_secret" RELAYIM_MINIO_PUBLIC_URL=http://127.0.0.1:19000
export RELAYIM_USER_LISTEN_ADDR=127.0.0.1:18081 RELAYIM_USER_ADVERTISE_ADDR=127.0.0.1:18081 RELAYIM_USER_RPC_LISTEN_ADDR=127.0.0.1:18082 RELAYIM_USER_RPC_ADVERTISE_ADDR=127.0.0.1:18082 RELAYIM_USER_RPC_ADDR=127.0.0.1:18082 RELAYIM_GATEWAY_LISTEN_ADDR=127.0.0.1:18080 RELAYIM_CORS_ALLOWED_ORIGINS=http://localhost:3000
export RELAYIM_MESSAGE_WORKER_LISTEN_ADDR=127.0.0.1:18084 RELAYIM_MESSAGE_WORKER_SNOWFLAKE_WORKER_ID=4 RELAYIM_MESSAGE_WORKER_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_OFFLINE_LISTEN_ADDR=127.0.0.1:18086 RELAYIM_OFFLINE_ADVERTISE_ADDR=127.0.0.1:18086 RELAYIM_OFFLINE_SNOWFLAKE_WORKER_ID=5 RELAYIM_OFFLINE_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_CANAL_ADDR=127.0.0.1 RELAYIM_CANAL_PORT=11111 RELAYIM_CANAL_DESTINATION=relayim RELAYIM_CANAL_SCHEMA=relayim
export RELAYIM_REALTIME_ALLOWED_ORIGINS=http://localhost:3000 RELAYIM_REALTIME_WRITE_WAIT=1s RELAYIM_REALTIME_PONG_WAIT=30s RELAYIM_REALTIME_PING_PERIOD=10s RELAYIM_REALTIME_ROUTE_LEASE_TTL=40s RELAYIM_REALTIME_ROUTE_RENEW=12s RELAYIM_REALTIME_RPC_TIMEOUT=2s RELAYIM_MESSAGE_PUBLISH_TIMEOUT=3s RELAYIM_MESSAGE_PUBLISH_LOCK_TTL=8s RELAYIM_DELIVERY_READ_BLOCK=100ms RELAYIM_DELIVERY_CLAIM_IDLE=1s

(cd "$repo_dir" && go run ./cmd/relayim-migrate -dir migrations >/dev/null)
(cd "$repo_dir" && go build -o "$run_dir/user" ./cmd/relayim-user-api && go build -o "$run_dir/rpc" ./cmd/relayim-user-rpc && go build -o "$run_dir/gateway" ./cmd/relayim-gateway && go build -o "$run_dir/realtime" ./cmd/relayim-realtime && go build -o "$run_dir/worker" ./cmd/relayim-message-worker && go build -o "$run_dir/offline" ./cmd/relayim-offline)

"$run_dir/user" >"$user_log" 2>&1 & user_pid=$!
"$run_dir/rpc" >"$rpc_log" 2>&1 & rpc_pid=$!
"$run_dir/offline" >"$offline_log" 2>&1 & offline_pid=$!
"$run_dir/gateway" >"$gateway_log" 2>&1 & gateway_pid=$!
for _ in $(seq 1 60); do
  if curl -fsS http://127.0.0.1:18080/readyz >/dev/null 2>&1 && nc -z 127.0.0.1 18082 >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS http://127.0.0.1:18080/readyz >/dev/null
nc -z 127.0.0.1 18082 >/dev/null
"$run_dir/worker" >"$worker_log" 2>&1 & worker_pid=$!
env RELAYIM_REALTIME_LISTEN_ADDR=127.0.0.1:18083 RELAYIM_REALTIME_ADVERTISE_ADDR=127.0.0.1:18083 RELAYIM_REALTIME_PUBLIC_WS_URL=ws://127.0.0.1:18083/ws/chat RELAYIM_REALTIME_NODE_ID=node-a RELAYIM_REALTIME_SNOWFLAKE_WORKER_ID=2 RELAYIM_REALTIME_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_DELIVERY_CONSUMER_NAME=node-a-e2e "$run_dir/realtime" >"$realtime_a_log" 2>&1 & realtime_a_pid=$!
env RELAYIM_REALTIME_LISTEN_ADDR=127.0.0.1:18085 RELAYIM_REALTIME_ADVERTISE_ADDR=127.0.0.1:18085 RELAYIM_REALTIME_PUBLIC_WS_URL=ws://127.0.0.1:18085/ws/chat RELAYIM_REALTIME_NODE_ID=node-b RELAYIM_REALTIME_SNOWFLAKE_WORKER_ID=3 RELAYIM_REALTIME_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_DELIVERY_CONSUMER_NAME=node-b-e2e "$run_dir/realtime" >"$realtime_b_log" 2>&1 & realtime_b_pid=$!

for _ in $(seq 1 90); do
  if curl -fsS http://127.0.0.1:18080/readyz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:18083/readyz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:18085/readyz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:18084/readyz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:18086/readyz >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS http://127.0.0.1:18080/readyz >/dev/null
curl -fsS http://127.0.0.1:18083/readyz >/dev/null
curl -fsS http://127.0.0.1:18085/readyz >/dev/null
curl -fsS http://127.0.0.1:18084/readyz >/dev/null
curl -fsS http://127.0.0.1:18086/readyz >/dev/null

register_user() {
  local label="$1" account code response
  account="phase6-${label}-$(date +%s)-$RANDOM@example.com"
  curl -fsS "http://127.0.0.1:18080/api/user/sendCaptcha?purpose=register&account=$account" >/dev/null
  for _ in $(seq 1 30); do
    code="$(awk -F'|' -v account="$account" '$1==account&&$2=="register"{value=$3}END{print value}' "$delivery_file" 2>/dev/null || true)"
    [[ ${#code} -eq 6 ]] && break
    sleep .2
  done
  [[ ${#code} -eq 6 ]]
  response="$(curl -fsS http://127.0.0.1:18080/api/user/register -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\",\"confirmPassword\":\"Relay1234\",\"code\":\"$code\",\"nickname\":\"Messaging $label\"}")"
  jq -er '[.data.userId,.data.token]|@tsv' <<<"$response"
}

IFS=$'\t' read -r user_a token_a <<<"$(register_user a)"
IFS=$'\t' read -r user_b token_b <<<"$(register_user b)"
IFS=$'\t' read -r user_c token_c <<<"$(register_user c)"
curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{"msg":"messaging"}' >/dev/null
curl -fsS "http://127.0.0.1:18080/api/contact/$user_b/application/1" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"receiveuserIds\":[\"$user_a\"]}" >/dev/null
single_session="$(curl -fsS "http://127.0.0.1:18080/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" | jq -er '.data.sessionId')"
group_session="$(curl -fsS http://127.0.0.1:18080/api/group -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"creatorId\":$user_a,\"memberIds\":[$user_b,$user_c]}" | jq -er '.data.sessionId')"

export RELAYIM_TEST_PHASE6=1 RELAYIM_TEST_WS_ORIGIN=http://localhost:3000 RELAYIM_TEST_WS_A=ws://127.0.0.1:18083/ws/chat RELAYIM_TEST_WS_B=ws://127.0.0.1:18085/ws/chat
export RELAYIM_TEST_TOKEN_A="$token_a" RELAYIM_TEST_TOKEN_B="$token_b" RELAYIM_TEST_TOKEN_C="$token_c" RELAYIM_TEST_USER_A="$user_a" RELAYIM_TEST_USER_B="$user_b" RELAYIM_TEST_SINGLE_SESSION="$single_session" RELAYIM_TEST_GROUP_SESSION="$group_session" RELAYIM_TEST_KAFKA_BROKER=127.0.0.1:9092
(cd "$repo_dir" && go test ./tests/messaging -run Phase6 -count=1 -timeout=60s)

store_group="$(docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T kafka /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server 127.0.0.1:9092 --list | grep -c '^relayim-message-store-v1$')"
route_group="$(docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T kafka /opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server 127.0.0.1:9092 --list | grep -c '^relayim-message-route-v1$')"
[[ "$store_group" == 1 && "$route_group" == 1 ]]

kill -TERM "$realtime_b_pid" "$realtime_a_pid" "$worker_pid" "$offline_pid"
wait "$realtime_b_pid"; realtime_b_pid=""
wait "$realtime_a_pid"; realtime_a_pid=""
wait "$worker_pid"; worker_pid=""
wait "$offline_pid"; offline_pid=""
sleep .3
route_count="$(docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli --scan --pattern 'relayim-phase6-e2e:ws:user:*' | wc -l | tr -d ' ')"
[[ "$route_count" == 0 ]]
registration_count="$(docker compose --project-name "$compose_project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" exec -T etcd etcdctl --endpoints=http://127.0.0.1:2379 get /relayim/services/realtime --prefix --keys-only | sed '/^$/d' | wc -l | tr -d ' ')"
[[ "$registration_count" == 0 ]]
kill -TERM "$gateway_pid" "$rpc_pid" "$user_pid"
wait "$gateway_pid"; gateway_pid=""
wait "$rpc_pid"; rpc_pid=""
wait "$user_pid"; user_pid=""

if rg -n "$token_a|$token_b|$token_c|$mysql_password|$redis_password|$minio_secret|$jwt_secret" "$user_log" "$rpc_log" "$gateway_log" "$worker_log" "$offline_log" "$realtime_a_log" "$realtime_b_log" >/dev/null; then
  echo "sensitive value found in logs" >&2
  exit 1
fi
if rg -n 'phase6-once|ordered-[0-9]|phase6-group|phase6-offline' "$worker_log" "$offline_log" "$realtime_a_log" "$realtime_b_log" >/dev/null; then
  echo "complete message content found in message-path logs" >&2
  exit 1
fi
echo "phase 6 e2e passed"
