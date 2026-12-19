# OSI Platform

[English README](README.md)

Owen Self Infra — 자체 인프라를 배포·운영하기 위한 self-hosted OSI 플랫폼.
OpenTofu / Terraform 코드(HCL)를 그대로 쓰고(실행은 OpenTofu), Plan → 정책 검사 → 승인 → Apply 흐름을 한 곳에서 다룬다.
Terraform Cloud 호환 API를 제공해 `tofu login` 으로 CLI에서도 쓸 수 있다.
서버를 여러 대 두는 것을 전제로 만들었다 (한 대씩 교체해도 서비스가 이어진다).

> **베타 (`v0.x`): 로컬·kind 에서만 검증했다.** 로컬 Docker Compose(서버 2대·웹 2대·nginx, 실제 AWS 계정)와 kind(쿠버네티스 1.34)에서
> 돌려 봤다. 운영(AWS EKS·RDS·ElastiCache·Amazon MQ)은 설계·문서까지이고 **EKS 는 검증하지 않았다**. 공개 이미지를 배포하지 않으므로
> **이미지는 직접 빌드한다** (`deploy/docker/build-images.sh`).

- [공개된 OpenTofu 플랫폼과 비교](docs/comparison.md) · [도구 선택과 근거](docs/tool-choices.md) · [의존성 라이선스](docs/licenses.md)
- [로컬과 운영(AWS) 환경](docs/environments.md) · [쿠버네티스 배포](docs/deployment-k8s.md) · [Helm 차트](deploy/helm/osi-platform/README.md)
- [DB 마이그레이션 규칙](docs/database-migrations.md) · [Run 의 상태·잠금 접근 범위](docs/state-lock-access.md)
- [보안 정책 (취약점 신고)](SECURITY.md) · [기여 안내](CONTRIBUTING.md)

## 구성

```
apps/
  server/        Go 백엔드, 바이너리 `osi` 하나 (gateway, auth, workspace, execution, state, lock, secret, migration)
  web/           React 웹
deploy/
  compose/       로컬 실행 (MySQL, Valkey, RabbitMQ, moto + 서버 2대·lb·웹)
  docker/        서버·웹 이미지
  helm/          Helm 차트 (쿠버네티스 1.34 이상)
  k8s/           kustomize 매니페스트 (kind 검증·EKS 설계)
docs/            설계·운영 문서
policies/        OPA 샘플 정책 (Rego)
```

## 로컬 실행

필요한 것: Docker, Go 1.27, Node 20 (웹 개발).

```bash
cp deploy/compose/osi.env.example deploy/compose/osi.env   # 비밀값은 `go run ./cmd/osi gen-secrets`(apps/server) 로 만들어 채운다
mkdir -p ~/.local/share/osi-platform/{mysql,redis,rabbitmq} # 데이터 디렉터리 (OSI_DATA_DIR 로 바꿀 수 있다)
docker compose -f deploy/compose/docker-compose.yml up -d  # 의존 서비스

cd apps/server
set -a && . ../../deploy/compose/osi.env && set +a
go build -o osi ./cmd/osi
./osi db upgrade                                           # DB 스키마 (서버는 스키마를 바꾸지 않는다)
./osi serve                                                # http://127.0.0.1:8000
```

스키마 변경 규칙과 배포 순서는 [docs/database-migrations.md](docs/database-migrations.md).
로컬과 운영(AWS)의 차이와 운영 필수 설정은 [docs/environments.md](docs/environments.md).

암호 재료(JWT 시크릿, 암호화 키)가 기본값이거나 형식이 틀리면 `osi serve` 는 시작하지 않고 무엇이 문제인지 출력한다.

웹 개발 서버는 `cd apps/web && npm ci && npm run dev`.

MySQL·Valkey(Redis 호환)·RabbitMQ 데이터는 호스트의 `OSI_DATA_DIR`(기본 `~/.local/share/osi-platform`)에 둔다. 컨테이너를 지우거나
`docker compose down -v`, Docker VM 을 초기화해도 남는다. 디렉터리가 없으면 compose 가 시작하지 않는다 (빈 DB 로 뜨지 않게).
named volume 을 쓰던 설치본은 `deploy/compose/move-data-to-host.sh` 로 옮긴다 (서버는 내리지 않는다, [environments.md](docs/environments.md) 「로컬 데이터」).

운영과 같은 구성(여러 대)으로 확인하려면 컨테이너로 띄운다. 서버 2대·웹 2대 앞에 lb(nginx)가 127.0.0.1:8000(API)·3000(웹)을 연다.

```bash
docker compose -f deploy/compose/docker-compose.yml --profile app up -d --build   # 웹 http://127.0.0.1:3000
docker compose -f deploy/compose/docker-compose.yml exec server-1 \
  osi admin create --username <이름> --email <메일>                                  # 첫 관리자 (비밀번호를 묻는다)
docker compose -f deploy/compose/docker-compose.yml restart server-1             # 한 대씩 재시작해도 서비스는 계속된다
```

새 버전으로 바꿀 때 (무중단): `deploy/compose/rolling-deploy.sh` (실제 AWS 모드면 `OSI_COMPOSE_EXTRA=docker-compose.aws.yml`).
빌드 → 마이그레이션(옛 서버는 계속 동작) → server-1·server-2·web-1·web-2 를 한 대씩 바꾼다. 바꿀 인스턴스를 lb 에서
먼저 빼고(nginx reload, 진행 중 요청은 그대로 끝난다), 새 인스턴스가 healthy 가 되면 다시 넣는다. healthy 가 아니면 뺀 채로 멈춘다.
교체하는 동안 lb 의 API·웹을 계속 불러 실패가 하나라도 있으면 실패로 끝낸다. lb 자신은 한 대라(호스트 포트를 연다)
이미지·설정이 바뀔 때만 다시 만들고, 그때 잠깐 끊긴다 (실측 0.6~2초, VM 부하에 따라).

서버는 종료 신호를 받으면 바로 내리지 않고 드레인한다: 새 Run 을 받지 않고 `/health` 는 503,
진행 중인 Run 을 `OSI_DRAIN_SECONDS`(기본 300초)까지 기다린다. 인스턴스가 죽으면 그 인스턴스가 돌리던 Run 은
다른 인스턴스가 1~2분 안에 실패 처리하고 잠금을 푼다.

첫 관리자는 직접 만든다 (기본 계정은 없다). 첫 로그인 때 OTP 를 설정한다.

```bash
./osi admin create --username owen --email owen@example.com   # 비밀번호를 묻는다 (--generate 로 자동 생성)
```

## 테스트

```bash
cd apps/server && go vet ./... && go test -race ./...   # 서버 단위 시험
# 통합 시험(실제 MySQL·Valkey·RabbitMQ·moto): apps/server/itest/run.sh 머리말
cd apps/web && npm test                      # 웹
```

## 쿠버네티스

```bash
docker build -f deploy/docker/server.Dockerfile -t <레지스트리>/osi-platform/server:<버전> .
docker build -f deploy/docker/web.Dockerfile -t <레지스트리>/osi-platform/web:<버전> apps/web
kubectl create namespace osi-platform
kubectl -n osi-platform create secret generic osi-server-secrets --from-env-file=osi.env
helm install osi-platform deploy/helm/osi-platform -n osi-platform -f my-values.yaml
```

필요한 바깥 서비스(MySQL·Redis·RabbitMQ·S3)와 값은 [차트 README](deploy/helm/osi-platform/README.md).
이미지는 공개 레지스트리에 올리지 않으므로 직접 빌드한다.

## 라이선스

[Apache-2.0](LICENSE). OpenTofu(MPL-2.0)는 Run 마다 공식 이미지를 받아 실행하고 저장소·이미지에 넣지 않는다.
의존성 점검 결과는 [docs/licenses.md](docs/licenses.md).
