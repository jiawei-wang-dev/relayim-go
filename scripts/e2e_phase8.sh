#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run_dir="$(mktemp -d /tmp/relayim-phase8-e2e.XXXXXX)"
project=relayim-phase8-e2e
env_file="$run_dir/compose.env"
delivery_file="$run_dir/verification.delivery"
user_log="$run_dir/user.log" rpc_log="$run_dir/rpc.log" offline_log="$run_dir/offline.log" redpacket_log="$run_dir/redpacket.log" gateway_log="$run_dir/gateway.log"
user_pid="" rpc_pid="" offline_pid="" redpacket_pid="" gateway_pid=""

cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then
    for log in "$user_log" "$rpc_log" "$offline_log" "$redpacket_log" "$gateway_log"; do
      [[ -f "$log" ]] && tail -80 "$log" >&2 || true
    done
  fi
  for pid in "$gateway_pid" "$redpacket_pid" "$offline_pid" "$rpc_pid" "$user_pid"; do
    if [[ -n "$pid" ]]; then kill -TERM "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  done
  docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$run_dir"
  return "$status"
}
trap cleanup EXIT INT TERM

mysql_password="$(openssl rand -hex 16)" redis_password="$(openssl rand -hex 16)" minio_access="e2e$(openssl rand -hex 6)" minio_secret="$(openssl rand -hex 20)"
jwt_secret="$(openssl rand -hex 32)" identity_secret="$(openssl rand -hex 32)" verification_pepper="$(openssl rand -hex 32)"
printf '%s\n' "RELAYIM_MYSQL_ROOT_PASSWORD=$mysql_password" "RELAYIM_MYSQL_PASSWORD=$mysql_password" RELAYIM_MYSQL_DATABASE=relayim RELAYIM_MYSQL_USER=relayim RELAYIM_MYSQL_PORT=13308 "RELAYIM_REDIS_PASSWORD=$redis_password" RELAYIM_REDIS_PORT=16381 RELAYIM_ETCD_PORT=12381 "RELAYIM_MINIO_ACCESS_KEY=$minio_access" "RELAYIM_MINIO_SECRET_KEY=$minio_secret" RELAYIM_MINIO_PORT=19004 RELAYIM_MINIO_CONSOLE_PORT=19005 RELAYIM_CANAL_PORT=11113 >"$env_file"
chmod 600 "$env_file"
compose=(docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml")
"${compose[@]}" up -d --wait mysql redis etcd minio kafka canal >/dev/null
for topic in message-topic notification-topic redpacket-claimed-topic; do
  "${compose[@]}" exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --create --if-not-exists --topic "$topic" --partitions 3 --replication-factor 1 >/dev/null
done

export GOTOOLCHAIN=local GOCACHE="${GOCACHE:-/tmp/relayim-go-cache}" RELAYIM_ENVIRONMENT=test
export RELAYIM_MYSQL_DSN="relayim:${mysql_password}@tcp(127.0.0.1:13308)/relayim?parseTime=true&loc=UTC&charset=utf8mb4" RELAYIM_REDIS_ADDR=127.0.0.1:16381 RELAYIM_REDIS_PASSWORD="$redis_password" RELAYIM_REDIS_NAMESPACE=relayim-phase8-e2e RELAYIM_ETCD_ENDPOINTS=127.0.0.1:12381 RELAYIM_KAFKA_BROKERS=127.0.0.1:9092
export RELAYIM_JWT_SIGNING_KEY="$jwt_secret" RELAYIM_INTERNAL_IDENTITY_SECRET="$identity_secret" RELAYIM_VERIFICATION_PEPPER="$verification_pepper" RELAYIM_TEST_VERIFICATION_FILE="$delivery_file"
export RELAYIM_SNOWFLAKE_WORKER_ID=0 RELAYIM_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_USER_RPC_SNOWFLAKE_WORKER_ID=1 RELAYIM_USER_RPC_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_OFFLINE_SNOWFLAKE_WORKER_ID=4 RELAYIM_OFFLINE_SNOWFLAKE_DATACENTER_ID=0 RELAYIM_REDPACKET_SNOWFLAKE_WORKER_ID=5 RELAYIM_REDPACKET_SNOWFLAKE_DATACENTER_ID=0
export RELAYIM_MINIO_ENDPOINT=127.0.0.1:19004 RELAYIM_MINIO_ACCESS_KEY="$minio_access" RELAYIM_MINIO_SECRET_KEY="$minio_secret" RELAYIM_MINIO_PUBLIC_URL=http://127.0.0.1:19004
export RELAYIM_USER_LISTEN_ADDR=127.0.0.1:18281 RELAYIM_USER_ADVERTISE_ADDR=127.0.0.1:18281 RELAYIM_USER_RPC_LISTEN_ADDR=127.0.0.1:18282 RELAYIM_USER_RPC_ADVERTISE_ADDR=127.0.0.1:18282 RELAYIM_USER_RPC_ADDR=127.0.0.1:18282 RELAYIM_GATEWAY_LISTEN_ADDR=127.0.0.1:18280 RELAYIM_OFFLINE_LISTEN_ADDR=127.0.0.1:18285 RELAYIM_OFFLINE_ADVERTISE_ADDR=127.0.0.1:18285 RELAYIM_REDPACKET_LISTEN_ADDR=127.0.0.1:18286 RELAYIM_REDPACKET_ADVERTISE_ADDR=127.0.0.1:18286 RELAYIM_REDPACKET_NODE_ID=phase8-node-a RELAYIM_CORS_ALLOWED_ORIGINS=http://localhost:3000
export RELAYIM_CANAL_ADDR=127.0.0.1 RELAYIM_CANAL_PORT=11113 RELAYIM_CANAL_DESTINATION=relayim RELAYIM_CANAL_SCHEMA=relayim RELAYIM_CANAL_SOCKET_TIMEOUT=2s RELAYIM_CANAL_IDLE_TIMEOUT=10s RELAYIM_CANAL_MIN_BACKOFF=100ms RELAYIM_CANAL_MAX_BACKOFF=2s
export RELAYIM_REDPACKET_VALID_FOR=30s RELAYIM_REDPACKET_STATE_TTL=40s RELAYIM_REDPACKET_CLAIM_RETENTION=20s RELAYIM_REDPACKET_RUNNER_INTERVAL=100ms RELAYIM_REDPACKET_OUTBOX_CLAIM_TTL=2s RELAYIM_REDPACKET_STREAM_READ_BLOCK=100ms RELAYIM_REDPACKET_STREAM_CLAIM_IDLE=500ms RELAYIM_REDPACKET_RELAY_MAX_DELIVERIES=10 RELAYIM_REDPACKET_EXPIRATION_INTERVAL=200ms RELAYIM_REDPACKET_EXPIRATION_LOCK_TTL=2s RELAYIM_REDPACKET_PROCESSING_TIMEOUT=4s RELAYIM_REDPACKET_BATCH_SIZE=20

(cd "$repo_dir" && go run ./cmd/relayim-migrate -dir migrations >/dev/null)
(cd "$repo_dir" && go build -o "$run_dir/user" ./cmd/relayim-user-api && go build -o "$run_dir/rpc" ./cmd/relayim-user-rpc && go build -o "$run_dir/offline" ./cmd/relayim-offline && go build -o "$run_dir/redpacket" ./cmd/relayim-redpacket && go build -o "$run_dir/gateway" ./cmd/relayim-gateway)
"$run_dir/user" >"$user_log" 2>&1 & user_pid=$!
"$run_dir/rpc" >"$rpc_log" 2>&1 & rpc_pid=$!
for _ in $(seq 1 60); do nc -z 127.0.0.1 18282 >/dev/null 2>&1 && break; sleep .5; done
nc -z 127.0.0.1 18282
"$run_dir/offline" >"$offline_log" 2>&1 & offline_pid=$!
start_redpacket() { "$run_dir/redpacket" >>"$redpacket_log" 2>&1 & redpacket_pid=$!; }
start_redpacket
"$run_dir/gateway" >"$gateway_log" 2>&1 & gateway_pid=$!
wait_ready() { for _ in $(seq 1 90); do if curl -fsS http://127.0.0.1:18286/readyz >/dev/null 2>&1 && curl -fsS http://127.0.0.1:18280/readyz >/dev/null 2>&1; then return; fi; sleep 1; done; return 1; }
wait_ready

register() {
  label=$1 account="phase8-${label}-$(date +%s)-$RANDOM@example.com"
  curl -fsS "http://127.0.0.1:18280/api/user/sendCaptcha?purpose=register&account=$account" >/dev/null
  for _ in $(seq 1 30); do code="$(awk -F'|' -v account="$account" '$1==account&&$2=="register"{v=$3}END{print v}' "$delivery_file" 2>/dev/null || true)"; [[ ${#code} -eq 6 ]] && break; sleep .2; done
  curl -fsS http://127.0.0.1:18280/api/user/register -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\",\"confirmPassword\":\"Relay1234\",\"code\":\"$code\",\"nickname\":\"RedPacket $label\"}" | jq -er '[.data.userId,.data.token]|@tsv'
}
IFS=$'\t' read -r user_a token_a <<<"$(register a)"; IFS=$'\t' read -r user_b token_b <<<"$(register b)"; IFS=$'\t' read -r user_c token_c <<<"$(register c)"; IFS=$'\t' read -r user_d token_d <<<"$(register d)"
group_session="$(curl -fsS http://127.0.0.1:18280/api/group -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"creatorId\":$user_a,\"memberIds\":[$user_b,$user_c,$user_d]}" | jq -er '.data.sessionId')"
"${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "UPDATE user_balance SET balance=1000 WHERE user_id=$user_a" >/dev/null 2>&1

send_packet() {
  request_id=$1 amount=$2 count=$3
  curl -fsS http://127.0.0.1:18280/api/chat/redPacket/send -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"senderId\":$user_d,\"sessionId\":$group_session,\"sessionType\":1,\"clientMessageId\":\"$request_id\",\"body\":{\"redPacketType\":0,\"totalAmount\":\"$amount\",\"totalCount\":$count,\"redPacketWrapperText\":\"phase8\"}}"
}
receive_packet() { token=$1 forged=$2 packet=$3; curl -fsS http://127.0.0.1:18280/api/chat/redPacket/receive -H "Authorization: Bearer $token" -H 'Content-Type: application/json' -d "{\"userId\":$forged,\"redPacketId\":$packet}"; }
mysql_scalar() { "${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -Nse "$1" 2>/dev/null; }
wait_sql() { query=$1 expected=$2; for _ in $(seq 1 100); do value="$(mysql_scalar "$query")"; [[ "$value" == "$expected" ]] && return; sleep .2; done; echo "SQL wait failed: $query => $value, want $expected" >&2; return 1; }

# Concurrent conditional debits cannot drive a ten-cent balance negative.
"${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "UPDATE user_balance SET balance=10 WHERE user_id=$user_a" >/dev/null 2>&1
curl -sS -o "$run_dir/concurrent-one.json" -w '%{http_code}' http://127.0.0.1:18280/api/chat/redPacket/send -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"sessionType\":1,\"clientMessageId\":\"phase8-debit-one\",\"body\":{\"redPacketType\":0,\"totalAmount\":\"0.07\",\"totalCount\":1}}" >"$run_dir/concurrent-one.status" & debit_one_pid=$!
curl -sS -o "$run_dir/concurrent-two.json" -w '%{http_code}' http://127.0.0.1:18280/api/chat/redPacket/send -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"sessionType\":1,\"clientMessageId\":\"phase8-debit-two\",\"body\":{\"redPacketType\":0,\"totalAmount\":\"0.07\",\"totalCount\":1}}" >"$run_dir/concurrent-two.status" & debit_two_pid=$!
wait "$debit_one_pid"; wait "$debit_two_pid"
statuses="$(sort "$run_dir"/concurrent-*.status | tr '\n' ':')"; [[ "$statuses" == "200:409:" ]]
winner_file="$(rg -l '"code":0' "$run_dir"/concurrent-*.json)"; debit_packet="$(jq -er '.data.redPacketId' "$winner_file")"
[[ "$(mysql_scalar "SELECT balance FROM user_balance WHERE user_id=$user_a")" == 3 ]]
receive_packet "$token_b" "$user_a" "$debit_packet" >/dev/null
wait_sql "SELECT status FROM red_packet WHERE red_packet_id=$debit_packet" 1
"${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "UPDATE user_balance SET balance=1000 WHERE user_id=$user_a; UPDATE user_balance SET balance=0 WHERE user_id IN ($user_b,$user_c,$user_d)" >/dev/null 2>&1

# Publisher outage: the financial transaction commits, Outbox remains pending, and recovery publishes later.
"${compose[@]}" stop kafka >/dev/null
first="$(send_packet phase8-normal 0.06 3)"; packet_one="$(jq -er '.data.redPacketId' <<<"$first")"; [[ "$(mysql_scalar "SELECT CONCAT(balance,':',(SELECT status FROM outbox_event WHERE aggregate_id='$packet_one')) FROM user_balance WHERE user_id=$user_a")" == "994:0" ]]
repeat="$(send_packet phase8-normal 0.06 3)"; [[ "$(jq -er '.data.redPacketId' <<<"$repeat")" == "$packet_one" ]]; [[ "$(mysql_scalar "SELECT COUNT(*) FROM balance_log WHERE user_id=$user_a AND type=10 AND related_id=$packet_one")" == 1 ]]
"${compose[@]}" start kafka >/dev/null
for _ in $(seq 1 60); do "${compose[@]}" exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:9092 --list >/dev/null 2>&1 && break; sleep 1; done
sleep 2
if ! kill -0 "$redpacket_pid" 2>/dev/null; then
  wait "$redpacket_pid" || true; redpacket_pid=""
  start_redpacket; wait_ready
fi
wait_sql "SELECT status FROM outbox_event WHERE aggregate_id='$packet_one'" 1

# Authenticated identities win over forged body IDs; stopping the service after Lua exercises Stream/Kafka/consumer restart recovery.
receive_packet "$token_b" "$user_d" "$packet_one" | jq -e '.data.status == 0' >/dev/null
kill -TERM "$redpacket_pid"; wait "$redpacket_pid" || true; redpacket_pid=""
start_redpacket; wait_ready
receive_packet "$token_c" "$user_a" "$packet_one" >/dev/null & claim_c=$!
receive_packet "$token_d" "$user_a" "$packet_one" >/dev/null & claim_d=$!
wait "$claim_c"; wait "$claim_d"
wait_sql "SELECT CONCAT(received_count,':',received_amount,':',status) FROM red_packet WHERE red_packet_id=$packet_one" "3:6:1"
[[ "$(mysql_scalar "SELECT CONCAT(COUNT(*),':',SUM(amount)) FROM red_packet_receive WHERE red_packet_id=$packet_one")" == "3:6" ]]
balance_before="$(mysql_scalar "SELECT balance FROM user_balance WHERE user_id=$user_b")"; receive_packet "$token_b" "$user_a" "$packet_one" | jq -e '.data.status == 0 and .data.amount == "0.02"' >/dev/null; sleep .5; [[ "$(mysql_scalar "SELECT balance FROM user_balance WHERE user_id=$user_b")" == "$balance_before" ]]

# Expiration interruption: move due work to a stale processing entry while the owner is down; Reaper must restore it and refund once.
kill -TERM "$redpacket_pid"; wait "$redpacket_pid" || true; redpacket_pid=""
export RELAYIM_REDPACKET_VALID_FOR=5s
start_redpacket; wait_ready
second="$(send_packet phase8-expire 0.05 2)"; packet_two="$(jq -er '.data.redPacketId' <<<"$second")"
for _ in $(seq 1 60); do pool="$("${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli LLEN "relayim-phase8-e2e:redpacket:$packet_two:pool" 2>/dev/null | tr -d '\r')"; [[ "$pool" == 2 ]] && break; sleep .2; done; [[ "$pool" == 2 ]]
kill -TERM "$redpacket_pid"; wait "$redpacket_pid" || true; redpacket_pid=""
sleep 9
stale_score="$(($(date +%s)*1000-1000))"
"${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli EVAL "redis.call('ZREM',KEYS[1],ARGV[1]); return redis.call('ZADD',KEYS[2],ARGV[2],ARGV[1])" 2 "relayim-phase8-e2e:redpacket:expire" "relayim-phase8-e2e:redpacket:expire:processing" "$packet_two" "$stale_score" >/dev/null
start_redpacket; wait_ready
wait_sql "SELECT CONCAT(status,':',refunded_amount) FROM red_packet WHERE red_packet_id=$packet_two" "2:5"
[[ "$(mysql_scalar "SELECT COUNT(*) FROM balance_log WHERE user_id=$user_a AND type=12 AND related_id=$packet_two")" == 1 ]]
sleep 1
[[ "$(mysql_scalar "SELECT CONCAT(balance,':',(SELECT SUM(balance) FROM user_balance WHERE user_id IN ($user_b,$user_c,$user_d))) FROM user_balance WHERE user_id=$user_a")" == "994:6" ]]

# Financial and stream invariants: no over-allocation, no duplicate effects, no stranded work.
[[ "$(mysql_scalar "SELECT COUNT(*) FROM red_packet WHERE received_amount+refunded_amount<>total_amount AND status IN (1,2)")" == 0 ]]
[[ "$("${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli ZCARD relayim-phase8-e2e:redpacket:expire:processing 2>/dev/null | tr -d '\r')" == 0 ]]
if rg -n "$token_a|$token_b|$token_c|$token_d|$mysql_password|$redis_password|$minio_secret|$jwt_secret" "$user_log" "$rpc_log" "$offline_log" "$redpacket_log" "$gateway_log" >/dev/null; then echo 'secret found in logs' >&2; exit 1; fi
echo 'phase 8 e2e passed'
