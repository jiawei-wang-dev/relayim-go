#!/usr/bin/env bash
set -Eeuo pipefail
# Report locations, never expanded commands (which may contain credentials).
trap 'printf "e2e: assertion/command failed at line %s\n" "$LINENO" >&2' ERR

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run_dir="$(mktemp -d /tmp/relayim-full-e2e.XXXXXX)"
runtime_dir="$run_dir/runtime"
env_file="$run_dir/compose.env"
project="relayim-full-e2e-$RANDOM-$RANDOM"
mysql_port=13306 redis_port=16379 kafka_port=19092 etcd_port=12379 minio_port=19000 minio_console_port=19001
gateway_port=18080 user_api_port=18081 user_rpc_port=18082 realtime_a_port=18083 message_port=18084 offline_port=18085 redpacket_port=18086 realtime_b_port=18087
prometheus_port=19090 grafana_port=13000 canal_port=11111
port_offset="${RELAYIM_E2E_PORT_OFFSET:-0}"
[[ "$port_offset" =~ ^[0-9]+$ && ${#port_offset} -le 5 ]] && ((10#$port_offset<=30000)) || { echo 'invalid E2E port offset' >&2; exit 1; }
for port_name in mysql_port redis_port kafka_port etcd_port minio_port minio_console_port gateway_port user_api_port user_rpc_port realtime_a_port message_port offline_port redpacket_port realtime_b_port prometheus_port grafana_port canal_port; do
  printf -v "$port_name" '%d' "$(( ${!port_name} + 10#$port_offset ))"
done
gateway_url="http://127.0.0.1:$gateway_port"
mkdir -p "$runtime_dir"; chmod 777 "$runtime_dir"

cleanup() {
  status=$?
  if [[ $status -ne 0 ]]; then
    docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" -f "$repo_dir/deploy/compose/docker-compose.e2e.yml" ps >&2 2>/dev/null || true
    docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" -f "$repo_dir/deploy/compose/docker-compose.e2e.yml" logs --tail=80 >&2 2>/dev/null || true
  fi
  docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" -f "$repo_dir/deploy/compose/docker-compose.e2e.yml" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf "$run_dir"
  return "$status"
}
trap cleanup EXIT INT TERM

mysql_password="$(openssl rand -hex 16)" redis_password="$(openssl rand -hex 16)" canal_password="$(openssl rand -hex 16)"
minio_access="e2e$(openssl rand -hex 6)" minio_secret="$(openssl rand -hex 20)" jwt_secret="$(openssl rand -hex 32)" identity_secret="$(openssl rand -hex 32)" verification_pepper="$(openssl rand -hex 32)"
grafana_password="$(openssl rand -hex 20)"
printf '%s\n' \
  RELAYIM_ENVIRONMENT=test \
  "RELAYIM_RUNTIME_DIR=$runtime_dir" \
  RELAYIM_MYSQL_DATABASE=relayim RELAYIM_MYSQL_USER=relayim \
  "RELAYIM_MYSQL_PASSWORD=$mysql_password" "RELAYIM_MYSQL_ROOT_PASSWORD=$mysql_password" "RELAYIM_CANAL_PASSWORD=$canal_password" \
  "RELAYIM_MYSQL_PORT=$mysql_port" "RELAYIM_REDIS_PORT=$redis_port" "RELAYIM_KAFKA_PORT=$kafka_port" "RELAYIM_ETCD_PORT=$etcd_port" \
  "RELAYIM_CANAL_PORT=$canal_port" \
  "RELAYIM_REDIS_PASSWORD=$redis_password" RELAYIM_REDIS_NAMESPACE=relayim-full-e2e \
  "RELAYIM_MINIO_PORT=$minio_port" "RELAYIM_MINIO_CONSOLE_PORT=$minio_console_port" \
  "RELAYIM_MINIO_ACCESS_KEY=$minio_access" "RELAYIM_MINIO_SECRET_KEY=$minio_secret" RELAYIM_MINIO_BUCKET=relayim "RELAYIM_MINIO_PUBLIC_URL=http://localhost:$minio_port" \
  "RELAYIM_JWT_SIGNING_KEY=$jwt_secret" "RELAYIM_INTERNAL_IDENTITY_SECRET=$identity_secret" "RELAYIM_VERIFICATION_PEPPER=$verification_pepper" \
  RELAYIM_CORS_ALLOWED_ORIGINS=http://localhost:3000 RELAYIM_REALTIME_ALLOWED_ORIGINS=http://localhost:3000 \
  "RELAYIM_GATEWAY_PORT=$gateway_port" "RELAYIM_USER_PORT=$user_api_port" "RELAYIM_USER_RPC_PORT=$user_rpc_port" \
  "RELAYIM_REALTIME_A_PORT=$realtime_a_port" "RELAYIM_MESSAGE_WORKER_PORT=$message_port" "RELAYIM_OFFLINE_PORT=$offline_port" "RELAYIM_REDPACKET_PORT=$redpacket_port" "RELAYIM_REALTIME_B_PORT=$realtime_b_port" \
  "RELAYIM_PROMETHEUS_PORT=$prometheus_port" "RELAYIM_GRAFANA_PORT=$grafana_port" "RELAYIM_GRAFANA_ADMIN_PASSWORD=$grafana_password" \
  "RELAYIM_REALTIME_A_PUBLIC_WS_URL=ws://localhost:$realtime_a_port/ws/chat" "RELAYIM_REALTIME_B_PUBLIC_WS_URL=ws://localhost:$realtime_b_port/ws/chat" \
  RELAYIM_REDPACKET_VALID_FOR=6s RELAYIM_REDPACKET_STATE_TTL=90s RELAYIM_REDPACKET_CLAIM_RETENTION=30s RELAYIM_REDPACKET_PROCESSING_TIMEOUT=10s RELAYIM_REDPACKET_EXPIRATION_LOCK_TTL=5s RELAYIM_REDPACKET_EXPIRATION_INTERVAL=500ms >"$env_file"
chmod 600 "$env_file"
compose=(docker compose --project-name "$project" --env-file "$env_file" -f "$repo_dir/deploy/compose/docker-compose.yml" -f "$repo_dir/deploy/compose/docker-compose.e2e.yml")
export COMPOSE_PARALLEL_LIMIT="${COMPOSE_PARALLEL_LIMIT:-1}"
node --input-type=module -e 'import net from "node:net";for(const value of process.argv.slice(1)){await new Promise((resolve,reject)=>{const server=net.createServer();server.once("error",()=>reject(new Error("E2E port occupied: "+value)));server.listen(Number(value),"0.0.0.0",()=>server.close(resolve));});}' \
  "$mysql_port" "$redis_port" "$kafka_port" "$etcd_port" "$minio_port" "$minio_console_port" "$gateway_port" "$user_api_port" "$user_rpc_port" "$realtime_a_port" "$message_port" "$offline_port" "$redpacket_port" "$realtime_b_port" "$prometheus_port" "$grafana_port" "$canal_port"

for build_service in minio minio-init migration relayim-user-rpc relayim-user-api relayim-offline relayim-redpacket relayim-message-worker relayim-realtime-a relayim-gateway; do
  "${compose[@]}" build "$build_service"
done
"${compose[@]}" up -d --no-build --wait
wait_http() {
  endpoint=$1
  for _ in $(seq 1 30); do
    curl -fsS --max-time 3 "$endpoint" >/dev/null 2>&1 && return 0
    sleep .5
  done
  echo "HTTP readiness failed: $endpoint" >&2
  return 1
}
for endpoint in "$gateway_port" "$user_api_port" "$realtime_a_port" "$message_port" "$offline_port" "$redpacket_port" "$realtime_b_port"; do wait_http "http://127.0.0.1:$endpoint/readyz"; done
echo 'e2e: runtime ready'
[[ "$("${compose[@]}" ps --services --filter status=running | wc -l | tr -d ' ')" -ge 13 ]]
topics="$("${compose[@]}" exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:9092 --list --exclude-internal | sort)"
[[ "$topics" == $'message-topic\nnotification-topic\nredpacket-claimed-topic' ]] || { echo "e2e: business Kafka topic set mismatch" >&2; false; }
for init_service in mysql-init migration kafka-init minio-init; do
  init_id="$("${compose[@]}" ps -q -a "$init_service")"
  [[ -n "$init_id" && "$(docker inspect -f '{{.State.ExitCode}}' "$init_id")" == 0 ]]
done
echo 'e2e: initialization verified'

register() {
  local label="$1" account code=""
  account="full-${label}-$(date +%s)-$RANDOM@example.com"
  curl -fsS "$gateway_url/api/user/sendCaptcha?purpose=register&account=$account" >/dev/null || return 1
  # FileSender deliberately creates a 0600 file. Linux host/container UIDs
  # differ; read as the app user inside the container, never weaken its mode.
  for _ in $(seq 1 40); do
    code="$("${compose[@]}" exec -T relayim-user-api awk -F'|' -v account="$account" '$1==account&&$2=="register"{v=$3}END{print v}' /runtime/verification.delivery 2>/dev/null || true)"
    [[ "$code" =~ ^[0-9]{6}$ ]] && break
    sleep .2
  done
  [[ "$code" =~ ^[0-9]{6}$ ]] || { echo 'e2e: test verification delivery unavailable' >&2; return 1; }
  curl -fsS "$gateway_url/api/user/register" -H 'Content-Type: application/json' -d "{\"account\":\"$account\",\"password\":\"Relay1234\",\"confirmPassword\":\"Relay1234\",\"code\":\"$code\",\"nickname\":\"Full $label\"}" | jq -er --arg account "$account" '[.data.userId,.data.token,.data.refreshToken,$account]|@tsv'
}
registered_a="$(register a)"
registered_b="$(register b)"
registered_c="$(register c)"
IFS=$'\t' read -r user_a token_a refresh_a account_a <<<"$registered_a"
IFS=$'\t' read -r user_b token_b refresh_b account_b <<<"$registered_b"
IFS=$'\t' read -r user_c token_c refresh_c account_c <<<"$registered_c"
echo 'e2e: users registered'
login="$(curl -fsS "$gateway_url/api/user/loginPassword" -H 'Content-Type: application/json' -d "{\"account\":\"$account_a\",\"password\":\"Relay1234\"}")"
[[ "$(jq -er '.data.userId' <<<"$login")" == "$user_a" ]]; token_a="$(jq -er '.data.token' <<<"$login")"; refresh_a="$(jq -er '.data.refreshToken' <<<"$login")"
echo 'e2e: password login verified'
rotated="$(curl -fsS "$gateway_url/api/user/auth/refresh" -H 'Content-Type: application/json' -d "{\"refreshToken\":\"$refresh_a\"}")"; token_a="$(jq -er '.data.token' <<<"$rotated")"; refresh_a="$(jq -er '.data.refreshToken' <<<"$rotated")"
[[ "$(curl -sS -o /dev/null -w '%{http_code}' "$gateway_url/api/user/balance/$user_b" -H "Authorization: Bearer $token_a")" == 403 ]]
echo 'e2e: refresh and identity enforcement verified'
avatar="$(curl -fsS "$gateway_url/api/user/uploadUrl?fileName=avatar.png&fileSize=8" -H "Authorization: Bearer $token_a")"
upload_url="$(jq -er '.data.uploadUrl' <<<"$avatar")"; download_url="$(jq -er '.data.downloadUrl' <<<"$avatar")"
echo 'e2e: avatar presign verified'
printf '\211PNG\r\n\032\n' | curl -fsS --connect-to "minio:9000:127.0.0.1:$minio_port" -X PUT --data-binary @- "$upload_url" >/dev/null
echo 'e2e: avatar upload verified'
[[ "$(curl -sS -o /dev/null -w '%{http_code}' -I "$download_url")" == 403 ]]
echo 'e2e: authentication and object storage verified'

curl -fsS "$gateway_url/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{"msg":"full e2e"}' >/dev/null
curl -fsS "$gateway_url/api/contact/$user_b/application/1" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"receiveuserIds\":[\"$user_a\"]}" >/dev/null
single_session="$(curl -fsS "$gateway_url/api/contact/$user_a/friend/$user_b" -H "Authorization: Bearer $token_a" | jq -er '.data.sessionId')"
echo 'e2e: friendship verified'
curl -fsS "$gateway_url/api/contact/$user_a/block/$user_b" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d '{}' >/dev/null
curl -fsS -X DELETE "$gateway_url/api/contact/$user_a/block/$user_b" -H "Authorization: Bearer $token_a" >/dev/null
echo 'e2e: block lifecycle verified'
group_session="$(curl -fsS "$gateway_url/api/group" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"creatorId\":$user_a,\"memberIds\":[$user_b]}" | jq -er '.data.sessionId')"
echo 'e2e: group created'
curl -fsS "$gateway_url/api/group/invite" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"inviterId\":$user_a,\"inviteeIds\":[$user_c]}" | jq -e --argjson id "$user_c" '.data.successIds == [$id]' >/dev/null
echo 'e2e: group invite verified'
curl -fsS "$gateway_url/api/group/kick" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":\"$group_session\",\"operatorId\":$user_a,\"memberIds\":[$user_c]}" | jq -e --arg id "$user_c" '.data.successIds == [$id]' >/dev/null
echo 'e2e: group kick verified'
curl -fsS "$gateway_url/api/group/invite" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"inviterId\":$user_a,\"inviteeIds\":[$user_c]}" | jq -e --argjson id "$user_c" '.data.successIds == [$id]' >/dev/null
curl -fsS "$gateway_url/api/group/$group_session/members" -H "Authorization: Bearer $token_c" | jq -e '.data.items|length == 3' >/dev/null
echo 'e2e: social flows verified'

# These accounts are independent of the protocol/failure fixtures below:
# browser logins rotate sessions and must not revoke their tokens.
registered_browser_a="$(register browser-a)"
registered_browser_b="$(register browser-b)"
registered_browser_c="$(register browser-c)"
IFS=$'\t' read -r browser_user_a browser_token_a browser_refresh_a browser_account_a <<<"$registered_browser_a"
IFS=$'\t' read -r browser_user_b browser_token_b browser_refresh_b browser_account_b <<<"$registered_browser_b"
IFS=$'\t' read -r browser_user_c browser_token_c browser_refresh_c browser_account_c <<<"$registered_browser_c"
RELAYIM_BROWSER_ACCOUNT_A="$browser_account_a" RELAYIM_BROWSER_ACCOUNT_B="$browser_account_b" RELAYIM_BROWSER_ACCOUNT_C="$browser_account_c" \
RELAYIM_BROWSER_PASSWORD=Relay1234 RELAYIM_FRONTEND_GATEWAY="$gateway_url" \
RELAYIM_BROWSER_COMPOSE_PROJECT="$project" RELAYIM_BROWSER_COMPOSE_ENV_FILE="$env_file" \
RELAYIM_FRONTEND_AVATAR_CONNECT="http://127.0.0.1:$minio_port" \
RELAYIM_BROWSER_WS_A="ws://127.0.0.1:$realtime_a_port/ws/chat" RELAYIM_BROWSER_WS_B="ws://127.0.0.1:$realtime_b_port/ws/chat" \
node "$repo_dir/scripts/browser-backend-e2e.mjs"
echo 'e2e: real browser social, messaging, receipts and durable state verified'

export GOTOOLCHAIN=local RELAYIM_TEST_PHASE6=1 RELAYIM_TEST_WS_ORIGIN=http://localhost:3000 RELAYIM_TEST_WS_A="ws://127.0.0.1:$realtime_a_port/ws/chat" RELAYIM_TEST_WS_B="ws://127.0.0.1:$realtime_b_port/ws/chat"
export RELAYIM_TEST_TOKEN_A="$token_a" RELAYIM_TEST_TOKEN_B="$token_b" RELAYIM_TEST_TOKEN_C="$token_c" RELAYIM_TEST_USER_A="$user_a" RELAYIM_TEST_USER_B="$user_b" RELAYIM_TEST_SINGLE_SESSION="$single_session" RELAYIM_TEST_GROUP_SESSION="$group_session" RELAYIM_TEST_KAFKA_BROKER="127.0.0.1:$kafka_port"
export RELAYIM_TEST_GATEWAY_URL="$gateway_url"
export RELAYIM_REDIS_ADDR="127.0.0.1:$redis_port" RELAYIM_REDIS_PASSWORD="$redis_password" RELAYIM_REDIS_NAMESPACE=relayim-full-e2e RELAYIM_MYSQL_DSN="relayim:${mysql_password}@tcp(127.0.0.1:$mysql_port)/relayim?parseTime=true&loc=UTC"
(cd "$repo_dir" && go test ./tests/messaging -run Phase6 -count=1 -timeout=90s)

mysql_scalar() { "${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -Nse "$1" 2>/dev/null; }
wait_sql() {
  local query="$1" expected="$2" wait_seconds="${3:-30}" value="" sql_deadline
  sql_deadline=$((SECONDS+wait_seconds))
  while ((SECONDS<sql_deadline)); do
    value="$(mysql_scalar "$query")"
    [[ "$value" == "$expected" ]] && return
    sleep .2
  done
  echo "SQL wait failed after ${wait_seconds}s: $query => $value" >&2
  return 1
}
offline_id="$(mysql_scalar "SELECT message_id FROM message WHERE sender_id=$user_a AND client_message_id='single-offline'")"
pull_file="$(mktemp)"; pull_status="$(curl -sS -o "$pull_file" -w '%{http_code}' "$gateway_url/api/offline/messages" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"sessionId\":$single_session}")"; pull="$(<"$pull_file")"; rm -f "$pull_file"; [[ "$pull_status" == 200 ]] || { echo "offline pull failed: HTTP $pull_status $pull" >&2; false; }; [[ "$(jq --argjson id "$offline_id" '[.data.messages[]|select(.messageId==$id)]|length' <<<"$pull")" == 1 ]]
pull_file="$(mktemp)"; pull_status="$(curl -sS -o "$pull_file" -w '%{http_code}' "$gateway_url/api/offline/messages" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"sessionId\":$single_session}")"; pull_again="$(<"$pull_file")"; rm -f "$pull_file"; [[ "$pull_status" == 200 ]] || { echo "repeated offline pull failed: HTTP $pull_status $pull_again" >&2; false; }; [[ "$(jq '.data.messages|length' <<<"$pull_again")" -ge 1 ]]
ack_file="$(mktemp)"; ack_status="$(curl -sS -o "$ack_file" -w '%{http_code}' "$gateway_url/api/offline/messages/ack" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"sessionId\":$single_session,\"lastAckMessageId\":$offline_id}")"; ack_body="$(<"$ack_file")"; rm -f "$ack_file"; [[ "$ack_status" == 200 ]] || { echo "offline ACK failed: HTTP $ack_status $ack_body sessionId=$single_session lastAckMessageId=$offline_id" >&2; false; }
cold_id=$((offline_id-1000000)); "${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "INSERT INTO message(message_id,sender_id,session_id,type,content,session_type,created_time,updated_time) VALUES($cold_id,$user_a,$single_session,1,'cold-boundary',0,UTC_TIMESTAMP(3)-INTERVAL 8 DAY,UTC_TIMESTAMP(3))" >/dev/null 2>&1
history_file="$(mktemp)"; history_status="$(curl -sS -o "$history_file" -w '%{http_code}' "$gateway_url/api/offline/historical/messages" -H "Authorization: Bearer $token_b" -H 'Content-Type: application/json' -d "{\"sessionId\":$single_session,\"beforeCreatedTime\":\"2099-01-01T00:00:00Z\",\"beforeMessageId\":9223372036854775807,\"limit\":100}")"; history="$(<"$history_file")"; rm -f "$history_file"; [[ "$history_status" == 200 ]] || { echo "offline history failed: HTTP $history_status $history" >&2; false; }; [[ "$(jq --argjson id "$cold_id" '[.data[]|select(.messageId==$id)]|length' <<<"$history")" == 1 ]]
notification_file="$(mktemp)"; notification_status="$(curl -sS -o "$notification_file" -w '%{http_code}' "$gateway_url/api/offline/notification/$user_a/unread" -H "Authorization: Bearer $token_a")"; notification_body="$(<"$notification_file")"; rm -f "$notification_file"; [[ "$notification_status" == 200 ]] || { echo "notification pull failed: HTTP $notification_status $notification_body" >&2; false; }; notification_id="$(jq -er '.data[0].notificationId' <<<"$notification_body")"
mark_file="$(mktemp)"; mark_status="$(curl -sS -o "$mark_file" -w '%{http_code}' -X POST "$gateway_url/api/offline/notification/$user_a/read/$notification_id" -H "Authorization: Bearer $token_a")"; mark_body="$(<"$mark_file")"; rm -f "$mark_file"; [[ "$mark_status" == 200 ]] || { echo "notification mark failed: HTTP $mark_status $mark_body" >&2; false; }
for _ in $(seq 1 60); do hot="$("${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli ZCARD "relayim-full-e2e:offline:session:$single_session:ids" 2>/dev/null | tr -d '\r')"; [[ "$hot" -ge 1 ]] && break; sleep .5; done; [[ "$hot" -ge 1 ]]

"${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "UPDATE user_balance SET balance=1000 WHERE user_id=$user_a" >/dev/null 2>&1
send_packet() { id=$1 kind=$2 amount=$3 count=$4; curl -fsS "$gateway_url/api/chat/redPacket/send" -H "Authorization: Bearer $token_a" -H 'Content-Type: application/json' -d "{\"sessionId\":$group_session,\"sessionType\":1,\"clientMessageId\":\"$id\",\"body\":{\"redPacketType\":$kind,\"totalAmount\":\"$amount\",\"totalCount\":$count}}" | jq -er '.data.redPacketId'; }
receive_packet() { token=$1 packet=$2; curl -fsS "$gateway_url/api/chat/redPacket/receive" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' -d "{\"redPacketId\":$packet}" | jq -e '.code == 0' >/dev/null; }
wait_packet_pool() { packet=$1 expected=$2; for _ in $(seq 1 100); do pool="$("${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli LLEN "relayim-full-e2e:redpacket:$packet:pool" 2>/dev/null | tr -d '\r')"; [[ "$pool" == "$expected" ]] && return; sleep .2; done; echo "red packet pool wait failed: $packet => $pool" >&2; return 1; }
normal="$(send_packet full-normal 0 0.06 2)"; wait_packet_pool "$normal" 2; receive_packet "$token_b" "$normal" & normal_b=$!; receive_packet "$token_c" "$normal" & normal_c=$!; wait "$normal_b"; wait "$normal_c"; wait_sql "SELECT CONCAT(status,':',received_amount) FROM red_packet WHERE red_packet_id=$normal" "1:6"
lucky="$(send_packet full-lucky 1 0.05 2)"; wait_packet_pool "$lucky" 2; receive_packet "$token_b" "$lucky" & lucky_b=$!; receive_packet "$token_c" "$lucky" & lucky_c=$!; wait "$lucky_b"; wait "$lucky_c"; wait_sql "SELECT CONCAT(status,':',received_amount) FROM red_packet WHERE red_packet_id=$lucky" "1:5"
expired="$(send_packet full-expire 0 0.04 2)"; wait_sql "SELECT CONCAT(status,':',refunded_amount) FROM red_packet WHERE red_packet_id=$expired" "2:4"; [[ "$(mysql_scalar "SELECT COUNT(*) FROM balance_log WHERE user_id=$user_a AND type=12 AND related_id=$expired")" == 1 ]]
echo 'e2e: red packet settlement and refund verified'

# Failure recovery: no false WS success while Kafka is down. Inject durable
# records at the persistence boundary, then verify the real runners publish and
# complete them after broker recovery.
replay_packet="$(send_packet full-replay 0 0.02 1)"; wait_packet_pool "$replay_packet" 1
receive_packet "$token_b" "$replay_packet"
wait_sql "SELECT CONCAT(status,':',received_amount) FROM red_packet WHERE red_packet_id=$replay_packet" "1:2"
"${compose[@]}" stop kafka >/dev/null
"${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "INSERT INTO red_packet_claim_failure(claim_id,red_packet_id,receiver_id,amount,received_at,event_version,original_stream_id,retry_reason,retry_count,status) SELECT CAST(red_packet_receive_id AS CHAR),red_packet_id,receiver_id,amount,received_at,1,CONCAT('e2e-',red_packet_receive_id),'E2E_KAFKA_OUTAGE',1,0 FROM red_packet_receive WHERE red_packet_id=$replay_packet; UPDATE outbox_event SET status=0,retry_count=0,next_retry_at=UTC_TIMESTAMP(3),published_time=NULL WHERE aggregate_id='$replay_packet';" >/dev/null 2>&1
[[ "$(mysql_scalar "SELECT COUNT(*) FROM red_packet_claim_failure WHERE red_packet_id=$replay_packet AND status=0")" == 1 ]]
[[ "$(mysql_scalar "SELECT status FROM outbox_event WHERE aggregate_id='$replay_packet'")" == 0 ]]
export RELAYIM_TEST_PHASE9_KAFKA_OUTAGE=1
(cd "$repo_dir" && go test ./tests/messaging -run Phase9KafkaOutage -count=1 -timeout=30s)
unset RELAYIM_TEST_PHASE9_KAFKA_OUTAGE
"${compose[@]}" start kafka >/dev/null
for _ in $(seq 1 90); do [[ "$(docker inspect -f '{{.State.Health.Status}}' "$("${compose[@]}" ps -q kafka)")" == healthy ]] && break; sleep 1; done
"${compose[@]}" up -d --wait relayim-redpacket >/dev/null
# Recovery must allow the configured bounded exponential retry (up to 64s).
wait_sql "SELECT status FROM outbox_event WHERE aggregate_id='$replay_packet'" 1 90
wait_sql "SELECT COUNT(*) FROM red_packet_claim_failure WHERE red_packet_id=$replay_packet AND status=1" 1 90
echo 'e2e: Kafka outage recovery verified'

"${compose[@]}" restart canal >/dev/null; canal_id="$("${compose[@]}" ps -q canal)"; for _ in $(seq 1 60); do [[ "$(docker inspect -f '{{.State.Health.Status}}' "$canal_id")" == healthy ]] && break; sleep 1; done
canal_message_id=$((offline_id+1000000)); "${compose[@]}" exec -T mysql mysql -urelayim -p"$mysql_password" relayim -e "INSERT INTO message(message_id,sender_id,session_id,type,content,session_type,created_time,updated_time) VALUES($canal_message_id,$user_a,$single_session,1,'canal-restart-catchup',0,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))" >/dev/null 2>&1
for _ in $(seq 1 60); do cached="$("${compose[@]}" exec -T -e REDISCLI_AUTH="$redis_password" redis redis-cli ZSCORE "relayim-full-e2e:offline:session:$single_session:ids" "$canal_message_id" 2>/dev/null | tr -d '\r')"; [[ -n "$cached" ]] && break; sleep .5; done; [[ -n "$cached" ]]
echo 'e2e: Canal restart catch-up verified'
"${compose[@]}" restart relayim-offline relayim-realtime-b relayim-redpacket >/dev/null
for endpoint in "$offline_port" "$redpacket_port" "$realtime_b_port"; do for _ in $(seq 1 60); do curl -fsS --max-time 2 "http://127.0.0.1:$endpoint/readyz" >/dev/null 2>&1 && break; sleep 1; done; curl -fsS "http://127.0.0.1:$endpoint/readyz" >/dev/null; done
echo 'e2e: service restart recovery verified'

# Dependency outages must surface through Compose health and recover without
# duplicate money/message effects.
wait_docker_health() {
  local service="$1" expected="$2" health_deadline health_state="unknown" process_state="unknown" container_id
  health_deadline=$((SECONDS+${3:-60}))
  container_id="$("${compose[@]}" ps -q -a "$service")"
  [[ -n "$container_id" ]] || { echo "e2e: missing health target $service" >&2; return 1; }
  while ((SECONDS<health_deadline)); do
    read -r process_state health_state <<<"$(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$container_id")"
    [[ "$process_state" == running && "$health_state" == "$expected" ]] && return
    sleep 1
  done
  echo "e2e: Docker health transition timed out: $service expected=$expected actual=$process_state/$health_state" >&2
  return 1
}
recover_apps() {
  # Dependencies are explicitly restored first. Do not make Compose fail fast
  # on stale unhealthy states while restart-on-failure is still backing off.
  # A batch of explicitly selected services can still enforce dependencies
  # between those services even with --no-deps. Restore in dependency order.
  for service in "$@"; do
    "${compose[@]}" up -d --no-deps "$service" >/dev/null
    wait_docker_health "$service" healthy 180
  done
}
wait_docker_health relayim-gateway healthy
"${compose[@]}" stop redis >/dev/null
wait_docker_health relayim-gateway unhealthy
"${compose[@]}" start redis >/dev/null
wait_docker_health redis healthy
recover_apps relayim-user-rpc relayim-user-api relayim-offline relayim-redpacket relayim-message-worker relayim-realtime-a relayim-realtime-b relayim-gateway
echo 'e2e: Redis outage recovery verified'
wait_docker_health relayim-user-api healthy
"${compose[@]}" stop mysql >/dev/null
wait_docker_health relayim-user-api unhealthy
"${compose[@]}" start mysql >/dev/null
wait_docker_health mysql healthy
recover_apps canal relayim-user-rpc relayim-user-api relayim-offline relayim-redpacket relayim-message-worker relayim-realtime-a relayim-realtime-b relayim-gateway
[[ "$(mysql_scalar "SELECT COUNT(*) FROM message WHERE sender_id=$user_a AND client_message_id='single-once'")" == 1 ]]
[[ "$(mysql_scalar "SELECT COUNT(*) FROM balance_log WHERE user_id=$user_a AND type=12 AND related_id=$expired")" == 1 ]]
echo 'e2e: MySQL outage recovery verified'

export RELAYIM_TEST_PHASE9_SESSION_REVOCATION=1
(cd "$repo_dir" && go test ./tests/messaging -run Phase9LogoutRejectsEstablishedSocket -count=1 -timeout=30s)
unset RELAYIM_TEST_PHASE9_SESSION_REVOCATION
[[ "$(mysql_scalar "SELECT COUNT(*) FROM message WHERE sender_id=$user_a AND client_message_id='after-logout-rejected'")" == 0 ]]
echo 'e2e: logout revoked established WebSocket verified'
[[ "$(curl -sS -o /dev/null -w '%{http_code}' "$gateway_url/api/user/balance/$user_a" -H "Authorization: Bearer $token_a")" == 401 ]]
if "${compose[@]}" logs --no-color | rg -n "$token_a|$token_b|$token_c|$refresh_a|$mysql_password|$redis_password|$minio_secret|$jwt_secret" >/dev/null; then echo 'secret found in Compose logs' >&2; exit 1; fi
for _ in $(seq 1 30); do
  target_count="$(curl -fsS "http://127.0.0.1:$prometheus_port/api/v1/targets?state=active" | jq '[.data.activeTargets[] | select(.health=="up")]|length')"
  [[ "$target_count" == 10 ]] && break
  sleep 1
done
[[ "$target_count" == 10 ]]
prom_value() {
  curl -fsSG "http://127.0.0.1:$prometheus_port/api/v1/query" --data-urlencode "query=$1" | jq -er '(.data.result[0].value[1] // "0") | tonumber'
}
for query in \
  'sum(relayim_message_received_total)' \
  'sum(relayim_message_publish_total)' \
  'sum(relayim_message_store_total)' \
  'sum(relayim_message_route_total)' \
  'sum(relayim_message_delivery_duration_seconds_count)' \
  'sum(relayim_offline_pull_total)' \
  'sum(relayim_offline_ack_total)' \
  'sum(relayim_redpacket_create_total)' \
  'sum(relayim_redpacket_claim_total)' \
  'sum(relayim_redpacket_settlement_total)' \
  'sum(relayim_redpacket_refund_total)' \
  'sum(relayim_redpacket_replay_total)'; do
  value="$(prom_value "max_over_time(($query)[10m:])")"
  awk -v value="$value" 'BEGIN {exit !(value > 0)}' || { echo "observability metric remained zero: $query" >&2; exit 1; }
done
grafana_auth="admin:$grafana_password"
curl -fsS -u "$grafana_auth" "http://127.0.0.1:$grafana_port/api/dashboards/uid/relayim-system-overview" | jq -e '.dashboard.title == "System Overview"' >/dev/null
curl -fsS -u "$grafana_auth" "http://127.0.0.1:$grafana_port/api/dashboards/uid/relayim-messaging-reliability" | jq -e '.dashboard.title == "Messaging and Reliability"' >/dev/null
echo 'e2e: observability metrics and dashboards verified'
"${compose[@]}" stop --timeout 15 relayim-gateway relayim-realtime-a relayim-realtime-b relayim-message-worker relayim-offline relayim-redpacket relayim-user-api relayim-user-rpc >/dev/null
echo 'full-system e2e passed'
