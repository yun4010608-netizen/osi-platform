# 실행 환경: 로컬과 운영(AWS)

`OSI_ENV` 로 나눈다.

- `production` (기본): AWS 관리형 서비스를 전제로 엄격하게 점검한다. 운영에 올리면서 값을 빠뜨려도 이쪽으로 돈다.
- `local`: compose·kind·호스트 실행. `deploy/compose/osi.env` 와 compose 가 이 값을 둔다.

서버(`osi serve`)는 시작하기 전에 환경에 맞춰 설정을 점검하고, 운영 기준에 어긋나면 시작하지 않는다.

## 구성 요소

| 항목 | 로컬 | 운영 (AWS) |
|---|---|---|
| 서버 | compose 서버 2대 + nginx lb, 또는 호스트 `osi serve` | EKS Deployment (레플리카 2개 이상), ALB Ingress |
| 서버 안 서비스 | 같음: Go 서버 `osi serve` 한 프로세스가 서비스 8개(gateway·auth·workspace·execution·state·lock·secret·migration)를 각자의 루프백 포트로 열고, 밖으로는 gateway 만 연다. 인스턴스를 늘려 수평 확장한다 | 같음 |
| MySQL | compose `osi-platform/mysql:8.4.13` (공식 8.4 LTS 에서 gosu·MySQL Shell 을 뺀 이미지), TLS 없음 | RDS/Aurora MySQL 8, TLS 인증서 확인 (`verify_identity`) |
| Redis 프로토콜 저장소 | compose Valkey 9.1 (BSD-3-Clause) | ElastiCache, 전송 중 암호화 (`rediss://`) |
| RabbitMQ | compose `rabbitmq:3.13` 평문 | Amazon MQ (amqps 5671) |
| S3·DynamoDB | moto (`AWS_ENDPOINT_URL`) | 실제 S3·DynamoDB |
| 플랫폼 자신의 AWS 권한 | moto 가짜 키 | IRSA 또는 EKS Pod Identity (기본 자격증명 체인) |
| Run 실행 | docker 소켓 (`EXEC_RUNTIME_MODE=docker`) | k8s Job (`EXEC_RUNTIME_MODE=k8s`), 서버 서비스 계정에 Job·Pod·exec 권한 |
| Run 의 대상 계정 권한 | moto STS (토큰을 검증하지 않음) | 플랫폼 OIDC 토큰으로 `AssumeRoleWithWebIdentity`. issuer 는 플랫폼 공개 https 주소 |
| 시크릿 값 | `local` 백엔드 (MySQL 에 암호화) | `aws`(Secrets Manager) 또는 `vault` 권장 |
| 비밀값 주입 | `osi.env` (git 제외) | k8s Secret (tf-owen-ops 또는 External Secrets) |
| 스키마 | compose `migrate`, `osi db upgrade` | 배포 전 Job 으로 `osi db upgrade` ([database-migrations.md](database-migrations.md)) |
| 데이터 위치 | 호스트 디렉터리 `OSI_DATA_DIR` (기본 `~/.local/share/osi-platform`) — MySQL·Valkey(AOF)·RabbitMQ | RDS·ElastiCache·Amazon MQ (관리형 백업) |

## 로컬 + 실제 AWS

로컬 플랫폼의 Run 이 실제 AWS 계정을 다루는 모드. 상태 파일과 잠금도 실제 S3·DynamoDB 에 둔다 (moto 를 쓰지 않는다).

```bash
cp deploy/compose/osi.aws.env.example deploy/compose/osi.aws.env    # 역할 ARN 을 채운다
docker compose -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.aws.yml --profile app up -d
```

| 항목 | 값 |
|---|---|
| OIDC issuer | 공개 S3 `osi-platform-oidc-111122223333` (로컬 플랫폼은 인터넷에서 닿지 않아 STS 가 직접 못 읽는다) |
| JWKS | 플랫폼이 키를 처음 만들 때·관리자가 교체할 때 `curl http://127.0.0.1:8000/.well-known/jwks.json` 결과를 올린다 |
| 상태 파일·잠금 | `osi-platform-state-111122223333`, 플랫폼 잠금 `osi-platform-locks`. Run(OpenTofu 1.10+)은 S3 잠금 객체(`<key>.tflock`) — [state-lock-access.md](state-lock-access.md) |
| 권한 구조 | 플랫폼 OIDC 토큰 → root `OsiPlatformHub` → 계정마다 `OsiPlatformTarget`, ops `OsiPlatformService` |
| 플랫폼 서비스 권한 | state·lock 서비스가 서비스 토큰으로 Hub → `OsiPlatformService` (상태 버킷·잠금 테이블만, 자동 갱신) |
| Run 권한 | 워크스페이스·프로젝트 role ARN = Hub. 플랫폼은 Hub 만 맡고(실행 제한 + 여유), OpenTofu provider 가 `assume_role` 로 대상 계정 Target 을 맡는다 |
| 백엔드 설정 (관리 화면) | s3_bucket·dynamodb_table 은 위 값, s3_endpoint_url 은 비운다 |

Target 은 역할 체이닝이라 세션이 1시간이지만, provider 가 Hub 자격 증명으로 만료 전에 다시 맡으므로 긴 apply 도
끊기지 않는다. Hub 의 최대 세션은 실행 제한 + 여유(7800초)로 둔다. 관리 계정 테라폼은 root 의 Target 으로 돌린다.

AWS 리소스는 개인 인프라 저장소(tf-owen-ops)가 만든다. moto 모드(`docker-compose.yml` 만)는 오프라인 데모와 CI 용으로 그대로 둔다.

## 로컬 데이터

| 저장소 | 호스트 디렉터리 | 남기는 이유 |
|---|---|---|
| MySQL | `$OSI_DATA_DIR/mysql` | 플랫폼의 모든 데이터 |
| Valkey | `$OSI_DATA_DIR/redis` (AOF) | 폐기한 토큰 목록(`token_blacklist`)과 사용자 토큰 버전(`user_token_version` — 비밀번호 변경·비활성화·삭제·역할·팀 변경 때 올려 그 사용자의 세션을 끊는다) — 잃으면 로그아웃·폐기한 토큰·끊은 세션이 만료 전까지 다시 유효해진다. 생존 신호·잠금은 다시 만들어진다 |
| RabbitMQ | `$OSI_DATA_DIR/rabbitmq` (호스트 이름 `rabbitmq` 고정) | 대기 중인 Run (큐 durable, 메시지 persistent) |

- MySQL 은 `--lower-case-table-names=1` 로 초기화한다. 이 값은 초기화 때만 정할 수 있고, macOS 기본 파일 시스템은
  대소문자를 가리지 않아 MySQL 이 스스로 2 를 고른다(VM 의 ext4 에서 0 으로 만든 데이터는 그대로 옮기면 시작을 거부한다).
  MySQL 문서는 InnoDB 에 모든 플랫폼 1 을 권한다 ([Identifier Case Sensitivity](https://dev.mysql.com/doc/refman/8.0/en/identifier-case-sensitivity.html)).
  테이블 이름은 모두 소문자라 동작은 같다.
- Rancher Desktop(vz) 은 홈 디렉터리를 virtiofs 로 VM 에 공유한다. 세 저장소 모두 그 위에서 시작·재시작·컨테이너 삭제 뒤
  재생성을 확인했다. 파일 소유자는 호스트 사용자로 보인다.
- 종료 유예: MySQL 120초, RabbitMQ 60초, Valkey 30초 (기본 10초면 MySQL 이 SIGKILL 로 끊긴다).

named volume 에서 옮기기 (`deploy/compose/move-data-to-host.sh`, 서버는 그대로 둔다):

1. MySQL: 새 인스턴스를 지금 DB 의 복제본으로 따라오게 한 뒤 옛 MySQL 을 내리고, 옛 볼륨과 새 데이터의 테이블 체크섬이
   같을 때만 새 설정으로 띄운다. 그 전에 실패하면 옛 MySQL 을 다시 켠다.
2. Redis: 종료 스냅샷을 AOF 로 옮긴다 (`appendonly yes` 로 바로 띄우면 AOF 가 없어 스냅샷을 읽지 않는다).
3. RabbitMQ: 대기 메시지가 0 일 때 새 노드로 바꾼다. exchange·큐는 서버가 다시 선언한다.

다시 돌려도 된다(끝난 저장소는 건너뛴다). 옛 named volume 은 남기므로 확인한 뒤 직접 지운다.

### Redis 7.4 에서 Valkey 로 (이미 설치한 곳)

compose 의 `redis` 서비스가 Redis 7.4(`redis:7-alpine`)에서 Valkey 9.1 로 바뀌었다 (라이선스: Redis 7.4 는
RSALv2/SSPLv1, Valkey 는 BSD-3-Clause — [licenses.md](licenses.md)). 데이터 디렉터리는 그대로 쓴다.

1. 되돌릴 일에 대비해 `$OSI_DATA_DIR/redis` 를 복사해 둔다. Valkey 가 AOF 를 다시 쓰면(자동 또는 `BGREWRITEAOF`)
   기본 파일이 Valkey 형식(RDB 80)이 되어 Redis 7.4 가 읽지 못한다.
2. `docker compose -f deploy/compose/docker-compose.yml --profile app up -d --no-deps redis`
   — 컨테이너를 다시 만드는 몇 초 동안 Redis 가 없다. 서버는 그동안 토큰 폐기 확인을 건너뛰고(가용성 우선, 기존 동작)
   실시간 로그는 Run 이 끝날 때 다시 모은다. Valkey 는 `--rdb-version-check relaxed` 로 Redis 7.4 의 AOF(RDB 형식 12)를 읽는다.
3. `docker exec osi-platform-redis-1 valkey-cli dbsize` 가 바꾸기 전과 같은지 본다.

## 운영 필수 설정

점검이 운영(`production`)에서 시작을 막는 조건과 넣어야 할 값:

| 설정 | 운영 값 | 막는 조건 |
|---|---|---|
| `AWS_ENDPOINT_URL` | 비움 | 값이 있음 (moto 같은 가짜 AWS) |
| `OSI_MYSQL_SSL_MODE` | `verify_identity` (기본) | `disabled`/`required` |
| `OSI_MYSQL_SSL_CA` | RDS CA 묶음 파일 경로 (예: `/etc/osi/rds-global-bundle.pem`, ConfigMap 마운트) | 경로에 파일이 없음 (어느 환경이든) |
| `GATEWAY_/AUTH_/WS_/EXEC_/STATE_REDIS_URL` | `rediss://:<auth-token>@<endpoint>:6379/0` | `rediss://` 가 아님 |
| `WS_/EXEC_RABBITMQ_USE_SSL`, `RABBITMQ_USE_SSL`(migration) | `true` (포트 5671) | `false` |
| `EXEC_RUNTIME_MODE` | `k8s` | 그 밖의 값 |
| `AUTH_OIDC_ISSUER_URL` | `https://...` (JWKS 를 공개하는 주소) | https 가 아님 |
| `*_MYSQL_PASSWORD`, `*_RABBITMQ_PASSWORD` | 무작위 값 | `password`, `guest` |
| `OSI_DB_UPGRADE_ON_START` | 비움 | `true` (마이그레이션은 배포 Job 에서) |
| JWT·암호화 키 | `osi gen-secrets` 로 만든 값 | 기본값·자리표시값·형식 오류 (어느 환경이든) |
| `AUTH_OIDC_KEY_ENCRYPTION_VERSION` | `2` (HKDF). 1 에서 바꿀 때는 1·2 를 모두 읽는 버전을 먼저 다 배포한 뒤 | — (값이 1·2 가 아니면 시작 실패) |

경고만 하는 것 (운영): CORS 에 localhost·`*`, `OSI_FORWARDED_ALLOW_IPS=*`, 시크릿 `local` 백엔드.

DB 접속 URL 은 비밀번호를 이어 붙이지 않고 만든다 (`common.database.mysql_url`). RDS 가 만든 비밀번호에
`@ : / %` 가 있어도 된다.

## OIDC issuer 와 JWKS

운영 플랫폼은 인터넷에 공개한다. issuer(`AUTH_OIDC_ISSUER_URL`)를 플랫폼 공개 주소로 두면 auth 가
`/.well-known/openid-configuration`·`/.well-known/jwks.json` 을 직접 제공하고, AWS STS 가 거기서 키를 가져간다.
따로 게시할 것이 없다. AWS IAM 의 OIDC 공급자는 이 issuer 로 한 번 만든다.

JWKS 가 바뀌는 때는 처음 키를 만들 때(새 DB)와 관리자가 키 교체 API 를 부를 때뿐이다 (자동 교체 없음).
교체해도 이전 키를 유예 기간 동안 JWKS 에 함께 실으므로 이미 발급한 토큰은 그동안 검증된다.

로컬 플랫폼은 인터넷에서 닿지 않으므로 실제 AWS STS 가 토큰을 검증할 수 없다. 로컬 Run 이 실제 AWS 계정을
다뤄야 하면 issuer 를 공개 S3 에 두고 두 파일을 한 번 올려야 한다 (moto 만 쓰면 필요 없다).

## 운영 전에 남은 일 (운영은 설계·문서까지, 실제 배포는 하지 않는다)

- [x] EKS 매니페스트: 서비스 계정(IRSA)과 RBAC, ALB Ingress, readiness `/health`, `terminationGracePeriodSeconds`,
      PodDisruptionBudget, `osi db upgrade` Job. 로컬 kind 는 같은 base 에 overlay 만 다르게 → [deployment-k8s.md](deployment-k8s.md)
      (kind 에서 롤링·드레인·서버 Pod 강제 종료·실제 Run 확인).
- 실제 AWS 계정에서 끝까지 확인 (RDS·ElastiCache·Amazon MQ·S3·DynamoDB·STS) — 지금 목적(포트폴리오·로컬)에서는 하지 않는다.
