#!/usr/bin/env bash
# 서비스를 실제 MySQL·Valkey·RabbitMQ·moto 위에 띄워 통합 시험(이 디렉터리)을 돌린다. CI parity 작업과 로컬에서 같은 것을 쓴다.
#
#   AWS_ENDPOINT_URL=http://127.0.0.1:15000 STATE_REDIS_URL=redis://127.0.0.1:16379/0 \
#     PARITY_MYSQL_HOST=127.0.0.1 PARITY_MYSQL_PORT=13306 \
#     PARITY_RABBITMQ_HOST=127.0.0.1 PARITY_RABBITMQ_PORT=15673 EXEC_OPA_BINARY_PATH=<opa> apps/server/itest/run.sh <osi 바이너리>
#
# 실행 파일 옆(.ci-bin)에 osi-itest-fakes·itest.test·migrate.test·cli.test 를 미리 빌드해 둔다 (CI parity 잡의 빌드 단계).
# moto 의 잠금 테이블·상태 버킷은 여기서 만든다. MySQL 은 비어 있어도 된다 (osi db upgrade 를 여기서 돌린다, root/password).
# RabbitMQ 계정은 parity/parity (guest 는 루프백에서만 붙는다).
# OSI_ITEST_ARGS 로 시험을 고른다 (예: OSI_ITEST_ARGS=-test.run=TestLock).
set -euo pipefail
go_bin=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
bin=$(dirname "$go_bin")
cd "$(dirname "$0")/.."

export AWS_ACCESS_KEY_ID=${AWS_ACCESS_KEY_ID:-test} AWS_SECRET_ACCESS_KEY=${AWS_SECRET_ACCESS_KEY:-test}
export AWS_DEFAULT_REGION=ap-northeast-2 LOCK_AWS_REGION=ap-northeast-2 STATE_S3_REGION=ap-northeast-2
# 프로필은 이 파일들만 본다 (실행하는 사람의 ~/.aws 를 읽지 않는다). workspace 연결 시험의 local 모드가 parity 프로필을 쓴다
aws_files=$(mktemp -d)
printf '[profile parity]\naws_access_key_id = parityprofile\naws_secret_access_key = parityprofile\n' > "$aws_files/config"
: > "$aws_files/credentials"
export AWS_CONFIG_FILE=$aws_files/config AWS_SHARED_CREDENTIALS_FILE=$aws_files/credentials
for _ in $(seq 30); do curl -fs -o /dev/null "${AWS_ENDPOINT_URL:?moto 주소 (AWS_ENDPOINT_URL)}/moto-api/" && break; sleep 2; done
"$bin/osi-itest-fakes" -seed-aws "$AWS_ENDPOINT_URL"
# 운영(osi.aws.env)과 같은 인증 경로: 서비스 토큰 → AssumeRoleWithWebIdentity → AssumeRole. moto STS 는 토큰을 검사하지 않는다.
fake=http://127.0.0.1:18006
for p in LOCK STATE; do
  export "${p}_AUTH_MODE=assume_role" "${p}_AUTH_SERVICE_URL=$fake" \
    "${p}_OIDC_ROLE_ARN=arn:aws:iam::123456789012:role/OsiPlatformHub" \
    "${p}_ASSUME_ROLE_ARN=arn:aws:iam::123456789012:role/OsiPlatformService"
done
export STATE_WORKSPACE_SERVICE_URL=$fake STATE_REDIS_URL=${STATE_REDIS_URL:?Valkey 주소 (redis://…)}
# MySQL 쓰는 서비스: 로컬 기준(TLS 없음)
export OSI_ENV=local
mysql_host=${PARITY_MYSQL_HOST:?MySQL 주소} mysql_port=${PARITY_MYSQL_PORT:-3306}
export WS_MYSQL_HOST=$mysql_host WS_MYSQL_PORT=$mysql_port WS_MYSQL_PASSWORD=password
export SECRET_MYSQL_HOST=$mysql_host SECRET_MYSQL_PORT=$mysql_port SECRET_MYSQL_PASSWORD=password \
  SECRET_ENCRYPTION_KEY=00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff
# migration: 가짜 TFC·workspace·state 를 본다 (env 접두사 없음)
export TFC_BASE_URL=$fake/tfc WORKSPACE_SERVICE_URL=$fake STATE_MANAGER_URL=$fake \
  ENCRYPTION_KEY=MDAxMTIyMzM0NDU1NjY3Nzg4OTlhYWJiY2NkZGVlZmY= \
  RABBITMQ_HOST=${PARITY_RABBITMQ_HOST:?RabbitMQ 주소} RABBITMQ_PORT=${PARITY_RABBITMQ_PORT:-5672} \
  RABBITMQ_USER=parity RABBITMQ_PASSWORD=parity RABBITMQ_QUEUE_NAME=parity-migration-go
# auth: Google 은 가짜 서비스로 (OSI_PARITY_GOOGLE_URL, 운영에서는 거부)
export AUTH_MYSQL_HOST=$mysql_host AUTH_MYSQL_PORT=$mysql_port AUTH_MYSQL_PASSWORD=password AUTH_REDIS_URL=$STATE_REDIS_URL \
  AUTH_JWT_SECRET=parity-jwt-signing-key-0123456789abcdef AUTH_OIDC_KEY_ENCRYPTION_SECRET=parity-oidc-key-0123456789abcdef-xyz \
  AUTH_OIDC_ISSUER_URL=http://127.0.0.1:8000 OSI_PARITY_GOOGLE_URL=$fake
# gateway: 모든 백엔드를 가짜 백엔드(18020, 받은 요청을 돌려준다)로
backend=http://127.0.0.1:18020
for s in STATE_MANAGER LOCK_MANAGER EXECUTION_ENGINE SECRET_MANAGER WORKSPACE_SERVICE AUTH_SERVICE MIGRATION_SERVICE; do
  export "GATEWAY_${s}_URL=$backend"
done
export GATEWAY_JWT_SECRET=$AUTH_JWT_SECRET GATEWAY_REDIS_URL=$STATE_REDIS_URL GATEWAY_CORS_ORIGINS=http://localhost:3000 \
  GATEWAY_GITHUB_WEBHOOK_SECRET=parity-webhook-secret GATEWAY_GATEWAY_BASE_URL=http://gateway.example
# execution: 닿지 않는 Docker 주소로 띄운다 (런타임 호출이 실패해 저장된 로그로 답한다). 정책 검증은 실제 opa
export EXEC_MYSQL_HOST=$mysql_host EXEC_MYSQL_PORT=$mysql_port EXEC_MYSQL_PASSWORD=password EXEC_REDIS_URL=$STATE_REDIS_URL \
  EXEC_RABBITMQ_HOST=$RABBITMQ_HOST EXEC_RABBITMQ_PORT=$RABBITMQ_PORT EXEC_RABBITMQ_USER=parity EXEC_RABBITMQ_PASSWORD=parity \
  EXEC_DOCKER_HOST=unix:///nonexistent/docker.sock EXEC_WORKSPACE_SERVICE_URL=$fake EXEC_LOCK_MANAGER_URL=$fake \
  EXEC_STATE_MANAGER_URL=$fake EXEC_SECRET_MANAGER_URL=$fake EXEC_OIDC_PROVIDER_URL=$fake \
  EXEC_OPA_BINARY_PATH=${EXEC_OPA_BINARY_PATH:?opa 바이너리 경로 (EXEC_OPA_BINARY_PATH)}
"$EXEC_OPA_BINARY_PATH" version >/dev/null
# workspace: 팀 인가를 켠다 (꺼져 있으면 판정이 모두 열림이다). 다른 서비스는 가짜로
export WS_REDIS_URL=$STATE_REDIS_URL WS_RABBITMQ_HOST=$RABBITMQ_HOST WS_RABBITMQ_PORT=$RABBITMQ_PORT WS_RABBITMQ_USER=parity \
  WS_RABBITMQ_PASSWORD=parity WS_TEAM_ENFORCEMENT_ENABLED=true WS_LOCK_MANAGER_URL=$fake WS_STATE_MANAGER_URL=$fake \
  WS_AUTH_SERVICE_URL=$fake WS_EXECUTION_ENGINE_URL=$fake \
  WS_ENCRYPTION_KEY=AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8= WS_GITHUB_API_URL=$fake/github \
  WS_REQUEUE_AFTER_SECONDS=1800

# 스키마: 빈 DB 면 기준선, 다시 돌려도 그대로. 기준선·동시 실행·CLI(db·admin create·redact-plans)는 시험 바이너리가
# 같은 MySQL 의 새 데이터베이스로 본다
"$go_bin" db upgrade && "$go_bin" db upgrade && "$go_bin" db current
for t in migrate cli; do
  (cd internal/$t && OSI_TEST_MYSQL=$mysql_host:$mysql_port "$bin/$t.test" -test.count=1)
done

logs=$(mktemp -d)
pids=()
trap 'kill "${pids[@]}" 2>/dev/null || true' EXIT
"$bin/osi-itest-fakes" -services 127.0.0.1:18006 -backend 127.0.0.1:18020 >"$logs/fake.log" 2>&1 &
pids+=($!)
# 서비스 8개를 한 프로세스로 (운영과 같은 800x). gateway 는 8000 이 아니라 8090: 로컬에서는 실서비스 lb 가 8000 을 쓴다
OSI_HOST=127.0.0.1 OSI_PORT=8090 "$go_bin" serve >"$logs/go.log" 2>&1 &
pids+=($!)
# 팀 접근 강제 모드별 gateway (8030+): 강제·fail_closed, 강제·fail_open, shadow. 33 은 백엔드에 닿지 않는 gateway
team_gateways=(30:"GATEWAY_TEAM_ENFORCEMENT_ENABLED=true GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE=fail_closed"
  31:"GATEWAY_TEAM_ENFORCEMENT_ENABLED=true GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE=fail_open"
  32:"GATEWAY_TEAM_ENFORCEMENT_SHADOW_MODE=true"
  33:"GATEWAY_STATE_MANAGER_URL=http://127.0.0.1:1 GATEWAY_LOCK_MANAGER_URL=http://127.0.0.1:1 GATEWAY_EXECUTION_ENGINE_URL=http://127.0.0.1:1 GATEWAY_WORKSPACE_SERVICE_URL=http://127.0.0.1:1")
for t in "${team_gateways[@]}"; do
  n=${t%%:*}
  # shellcheck disable=SC2086
  env ${t#*:} OSI_SERVICES=gateway OSI_HOST=127.0.0.1 OSI_PORT=80$n "$go_bin" serve >"$logs/go-gateway-$n.log" 2>&1 &
  pids+=($!)
done

for url in $fake/calls $backend/health http://127.0.0.1:8001/health http://127.0.0.1:8002/health http://127.0.0.1:8003/health \
  http://127.0.0.1:8004/health http://127.0.0.1:8005/health http://127.0.0.1:8006/health http://127.0.0.1:8007/health \
  http://127.0.0.1:8090/health http://127.0.0.1:8030/health http://127.0.0.1:8031/health http://127.0.0.1:8032/health \
  http://127.0.0.1:8033/health; do
  for _ in $(seq 60); do curl -fs -o /dev/null "$url" && break; sleep 1; done
  curl -fs -o /dev/null "$url" || { echo "뜨지 않았다: $url"; tail -n 40 "$logs"/*.log; exit 1; }
done

(cd itest && OSI_ITEST_FAKE=$fake OSI_ITEST_REDIS=$STATE_REDIS_URL OSI_ITEST_MYSQL=$mysql_host:$mysql_port \
  OSI_ITEST_LOCK=http://127.0.0.1:8002 OSI_ITEST_STATE=http://127.0.0.1:8001 OSI_ITEST_SECRET=http://127.0.0.1:8004 \
  OSI_ITEST_MIGRATION=http://127.0.0.1:8007 OSI_ITEST_MIGRATION_QUEUE=$RABBITMQ_QUEUE_NAME \
  OSI_ITEST_EXECUTION=http://127.0.0.1:8003 OSI_ITEST_WORKSPACE=http://127.0.0.1:8005 \
  OSI_ITEST_AUTH=http://127.0.0.1:8006 OSI_ITEST_AUTH_JWT_SECRET=$AUTH_JWT_SECRET \
  OSI_ITEST_GATEWAY=http://127.0.0.1:8090 OSI_ITEST_BACKEND=$backend OSI_ITEST_GATEWAY_30=http://127.0.0.1:8030 \
  OSI_ITEST_GATEWAY_31=http://127.0.0.1:8031 OSI_ITEST_GATEWAY_32=http://127.0.0.1:8032 OSI_ITEST_GATEWAY_33=http://127.0.0.1:8033 \
  OSI_ITEST_AMQP=amqp://parity:parity@$RABBITMQ_HOST:$RABBITMQ_PORT/ \
  "$bin/itest.test" -test.count=1 -test.timeout=30m ${OSI_ITEST_ARGS:-}) || { tail -n 40 "$logs"/go*.log; exit 1; }
