#!/usr/bin/env bash
# kind 검증 클러스터에 OSI Platform 을 올린다 (저장소 루트에서 실행).
#   kind create cluster --name osi-verify --config deploy/k8s/overlays/kind/kind-config.yaml
#   deploy/k8s/overlays/kind/deploy.sh            # 이미지 빌드·로드 → 비밀값 → 의존 서비스 → 마이그레이션 → 서버·웹
#   deploy/k8s/overlays/kind/deploy.sh --no-build # 이미지를 다시 만들지 않는다
# 접속: kubectl -n osi-platform port-forward svc/osi-server 8000:8000 & port-forward svc/osi-web 3000:3000
set -euo pipefail

CLUSTER=${CLUSTER:-osi-verify}
CTX="kind-$CLUSTER"
TAG=k8s-verify
OVERLAY=deploy/k8s/overlays/kind
k() { kubectl --context "$CTX" "$@"; }

BUILT=false
if [ "${1:-}" != "--no-build" ]; then
  BUILT=true
  docker build -q -f deploy/docker/server.Dockerfile -t "osi-platform/server:$TAG" .
  # 웹은 port-forward 한 API(localhost:8000)를 부른다 (compose 와 같다)
  docker build -q -f deploy/docker/web.Dockerfile --build-arg VITE_API_BASE_URL=http://localhost:8000/api \
    -t "osi-platform/web:$TAG" apps/web
fi
# 직접 빌드한 이미지만 넣는다 (레지스트리에 올리지 않는다). 공개 이미지(MySQL 등)는 노드가 받는다:
# 멀티 플랫폼 이미지는 kind load 가 다른 플랫폼 레이어를 찾다 실패한다.
for image in "osi-platform/server:$TAG" "osi-platform/web:$TAG"; do
  kind load docker-image --name "$CLUSTER" "$image" >/dev/null
done

# 네임스페이스를 먼저 만들고 비밀값을 넣는다. 값은 클러스터 안에서만 만든다 (출력·파일에 남기지 않는다).
k apply -f deploy/k8s/base/namespaces.yaml >/dev/null
if ! k -n osi-platform get secret osi-server-secrets >/dev/null 2>&1; then
  {
    docker run --rm "osi-platform/server:$TAG" osi gen-secrets | grep -v '^#'
    cat <<'EOF'
WS_RABBITMQ_USER=osi
WS_RABBITMQ_PASSWORD=osi-dev-only
EXEC_RABBITMQ_USER=osi
EXEC_RABBITMQ_PASSWORD=osi-dev-only
RABBITMQ_USER=osi
RABBITMQ_PASSWORD=osi-dev-only
GATEWAY_REDIS_URL=redis://redis.osi-deps.svc:6379
AUTH_REDIS_URL=redis://redis.osi-deps.svc:6379
WS_REDIS_URL=redis://redis.osi-deps.svc:6379/0
EXEC_REDIS_URL=redis://redis.osi-deps.svc:6379/0
STATE_REDIS_URL=redis://redis.osi-deps.svc:6379/0
AWS_ACCESS_KEY_ID=test
AWS_SECRET_ACCESS_KEY=test
EOF
  } | k -n osi-platform create secret generic osi-server-secrets --from-env-file=/dev/stdin >/dev/null
fi

# 의존 서비스 → moto 에 상태 버킷·잠금 테이블 → 마이그레이션 → 나머지 (kubectl 은 훅이 없어 순서를 직접 지킨다)
k apply -f deploy/k8s/overlays/kind/deps.yaml >/dev/null
for d in mysql redis rabbitmq moto; do k -n osi-deps rollout status "deploy/$d" --timeout=300s >/dev/null; done
k -n osi-deps run moto-bootstrap --rm -i --restart=Never --quiet --image=motoserver/moto:5.0.28 \
  --image-pull-policy=IfNotPresent \
  --env=AWS_ENDPOINT_URL=http://moto.osi-deps.svc:5000 --env=AWS_ACCESS_KEY_ID=test \
  --env=AWS_SECRET_ACCESS_KEY=test --env=AWS_DEFAULT_REGION=ap-northeast-2 --command -- python -c '
import boto3
s3 = boto3.client("s3")
if "osi-platform-state" not in [b["Name"] for b in s3.list_buckets()["Buckets"]]:
    s3.create_bucket(Bucket="osi-platform-state", CreateBucketConfiguration={"LocationConstraint": "ap-northeast-2"})
ddb = boto3.client("dynamodb")
if "osi-platform-locks" not in ddb.list_tables()["TableNames"]:
    ddb.create_table(TableName="osi-platform-locks", BillingMode="PAY_PER_REQUEST",
                     AttributeDefinitions=[{"AttributeName": "LockID", "AttributeType": "S"}],
                     KeySchema=[{"AttributeName": "LockID", "KeyType": "HASH"}])
print("moto 준비")
'

# 마이그레이션 Job 과 그것이 쓰는 설정(ServiceAccount·ConfigMap)만 먼저 (Job 은 바뀌면 다시 만들어야 한다)
k -n osi-platform delete job osi-db-upgrade --ignore-not-found --wait >/dev/null
k apply -k "$OVERLAY" -l 'app.kubernetes.io/component in (server-config,db-upgrade)' >/dev/null
k -n osi-platform wait --for=condition=complete job/osi-db-upgrade --timeout=300s
k apply -k "$OVERLAY" >/dev/null
# 같은 태그로 다시 빌드하면 spec 이 그대로라 교체가 일어나지 않는다. 한 대씩 새 이미지로 바꾼다 (maxUnavailable 0).
if $BUILT; then
  for d in osi-server osi-web; do k -n osi-platform rollout restart "deploy/$d" >/dev/null; done
fi
for d in osi-server osi-web; do k -n osi-platform rollout status "deploy/$d" --timeout=900s; done
