# OSI Platform Helm 차트

쿠버네티스 **1.34 이상** (`Chart.yaml` 의 `kubeVersion`, 낮으면 helm 이 설치를 거부한다).

설치하는 것:

| 리소스 | 내용 |
|---|---|
| 서버 Deployment (기본 2대) | `osi serve` — gateway(8000)와 내부 서비스. `maxUnavailable: 0`, 종료 때 드레인(진행 중 Run 을 최대 300초 기다림), PDB `minAvailable: 1` |
| 웹 Deployment (기본 2대) | 정적 파일(nginx 비특권 3000). API 는 같은 호스트의 `/api` |
| 마이그레이션 Job | `osi db upgrade`, pre-install·pre-upgrade 훅 (Argo CD 는 PreSync 로 다룬다). 서버보다 먼저 돈다 |
| Run 네임스페이스 (`osi-runs`) | Run Job 이 도는 곳. Pod Security `restricted`, 서버에 이 네임스페이스 안의 권한만(Role), Run Pod 는 클러스터 안·사설 대역·노드 메타데이터에 못 나가고 인터넷 443 만 |
| NetworkPolicy | 플랫폼 네임스페이스는 8000·3000 으로만 들어온다 |
| Ingress (선택) | `/api`·`/.well-known`·`/health`·`/app/settings/tokens` → 서버, 나머지 → 웹 |

## 먼저 준비할 것

차트는 바깥 서비스와 비밀값을 만들지 않는다.

- MySQL 8, Redis, RabbitMQ, S3 상태 버킷(+ 플랫폼 잠금용 DynamoDB 테이블). 운영(`OSI_ENV=production`, 기본)은
  MySQL TLS·`rediss://`·RabbitMQ TLS·https OIDC issuer 를 요구하고, 아니면 서버가 시작을 거부한다
  ([docs/environments.md](../../../docs/environments.md) 「운영 필수 설정」).
- 이미지: 공개 레지스트리에 올리지 않는다. 직접 빌드해 자기 레지스트리에 둔다.

  ```bash
  docker build -f deploy/docker/server.Dockerfile -t <레지스트리>/osi-platform/server:<버전> .
  docker build -f deploy/docker/web.Dockerfile -t <레지스트리>/osi-platform/web:<버전> apps/web
  ```

- 플랫폼 네임스페이스와 Pod Security 라벨 (Run 네임스페이스는 차트가 만든다):

  ```bash
  kubectl create namespace osi-platform
  kubectl label namespace osi-platform pod-security.kubernetes.io/enforce=restricted
  ```

### 비밀값

서버·마이그레이션은 `secrets.existingSecret` 의 Secret 을 `envFrom` 으로 읽는다. 차트는 비밀값을 values 로 받지 않는다.

```bash
docker run --rm <레지스트리>/osi-platform/server:<버전> osi gen-secrets > osi.env   # JWT·암호화 키
# DB·MQ 비밀번호, Redis URL(rediss://:<토큰>@...) 등을 더한다 (deploy/compose/osi.env.example 참고)
kubectl -n osi-platform create secret generic osi-server-secrets --from-env-file=osi.env
```

운영은 External Secrets 같은 것으로 같은 이름의 Secret 을 만든다 ([deploy/k8s/overlays/eks](../../k8s/overlays/eks)).

## 설치

```yaml
# my-values.yaml
image:
  server: {repository: <레지스트리>/osi-platform/server, tag: "<버전>"}
  web: {repository: <레지스트리>/osi-platform/web, tag: "<버전>"}
secrets:
  existingSecret: osi-server-secrets
config:                       # 비밀이 아닌 설정 (환경 변수 이름 그대로)
  AUTH_MYSQL_HOST: mysql.example.internal
  WS_MYSQL_HOST: mysql.example.internal
  EXEC_MYSQL_HOST: mysql.example.internal
  SECRET_MYSQL_HOST: mysql.example.internal
  WS_RABBITMQ_HOST: mq.example.internal
  EXEC_RABBITMQ_HOST: mq.example.internal
  RABBITMQ_HOST: mq.example.internal
  STATE_S3_BUCKET: my-osi-state
  AUTH_OIDC_ISSUER_URL: https://osi.example.com
serviceAccount:
  annotations:                # EKS IRSA (플랫폼 자신의 S3·DynamoDB·STS 권한)
    eks.amazonaws.com/role-arn: arn:aws:iam::111122223333:role/osi-platform-server
ingress:
  enabled: true
  className: alb
  host: osi.example.com
```

```bash
helm install osi-platform deploy/helm/osi-platform -n osi-platform -f my-values.yaml
kubectl -n osi-platform exec -it deploy/osi-platform-server -- osi admin create --username <이름> --email <메일>
```

## 업그레이드와 무중단

```bash
helm upgrade osi-platform deploy/helm/osi-platform -n osi-platform -f my-values.yaml --set image.server.tag=<새 버전> --set image.web.tag=<새 버전>
```

1. 마이그레이션 훅이 먼저 돈다. 실패하면 helm 이 멈추고 서버는 바뀌지 않는다 (옛 서버는 계속 동작). 마이그레이션은
   옛 서버를 깨지 않게 만든다 ([docs/database-migrations.md](../../../docs/database-migrations.md)).
2. 서버를 한 대씩 바꾼다: 새 Pod 가 ready 가 된 뒤 옛 Pod 를 내린다. 옛 Pod 는 `/health` 503 으로 Service 에서 빠지고
   진행 중 Run 을 `server.drainSeconds`(300초)까지 기다린다.
3. 설정(`config`)이 바뀌면 Pod 템플릿의 checksum 이 바뀌어 다시 만든다.

Pod 가 죽거나 노드가 사라지면 그 Pod 가 돌리던 Run 은 다른 서버가 생존 신호가 끊긴 것을 확인한 뒤 실패 처리하고 잠금을 푼다.

## 지우기

`helm uninstall` 은 Run 네임스페이스를 지우지 않는다 (`helm.sh/resource-policy: keep`, 진행 중 Run 보호).
마이그레이션 훅 Job·훅 ConfigMap 도 남는다 (Helm 은 훅 리소스를 릴리스로 관리하지 않는다. 실패한 Job 의 로그를 다음
업그레이드 전까지 보려고 지우지 않게 했다). 다 끝난 뒤:

```bash
kubectl -n osi-platform delete job,configmap -l app.kubernetes.io/instance=osi-platform
kubectl delete namespace osi-runs
```

## kind 에서 해 보기

의존 서비스는 kustomize 오버레이의 것을 그대로 쓴다.

```bash
kind create cluster --name osi-helm --image kindest/node:v1.34.11
docker build -f deploy/docker/server.Dockerfile -t osi-platform/server:chart-verify .
docker build -f deploy/docker/web.Dockerfile -t osi-platform/web:chart-verify apps/web
kind load docker-image --name osi-helm osi-platform/server:chart-verify osi-platform/web:chart-verify
kubectl apply -f deploy/k8s/overlays/kind/deps.yaml          # MySQL·Redis·RabbitMQ·moto (osi-deps)
kubectl create namespace osi-platform
# 비밀값·moto 버킷: deploy/k8s/overlays/kind/deploy.sh 의 같은 부분
helm install osi-platform deploy/helm/osi-platform -n osi-platform -f deploy/helm/osi-platform/examples/values-kind.yaml
```

## 값

전체 목록과 설명은 [values.yaml](values.yaml).
