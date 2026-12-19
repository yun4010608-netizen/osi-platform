# k8s 배포 (EKS 설계 · kind 검증)

운영(AWS)은 설계·문서까지다. 실제 EKS 배포는 하지 않고, 같은 매니페스트를 로컬 kind 에서 돌려 k8s 동작을 확인한다
([environments.md](environments.md)).

```
deploy/k8s/
  base/                 서버·웹·마이그레이션 Job·Run 네임스페이스 권한·NetworkPolicy (환경에 상관없는 것)
  overlays/kind/        검증용: 클러스터 안 MySQL·Redis·RabbitMQ·moto, deploy.sh
  overlays/eks/         운영 설계: IRSA, ALB Ingress, External Secrets, RDS CA, VPC 엔드포인트, ResourceQuota
```

## 구성

| 네임스페이스 | 무엇 | 비고 |
|---|---|---|
| `osi-platform` | 서버 Deployment(`osi serve`, 2대 이상), 웹 Deployment, 마이그레이션 Job | Pod Security `restricted` |
| `osi-runs` | Run Job (Run 마다 하나, 사용자 코드가 돈다) | Pod Security `restricted`, 서버만 만들고 지운다 |
| `osi-deps` | kind 전용 개발 의존 서비스 | 운영은 RDS·ElastiCache·Amazon MQ·S3·DynamoDB |

서버의 상태는 모두 바깥(MySQL·Redis·RabbitMQ·S3·DynamoDB)에 있다. 어느 Pod 로 요청이 가도 같고,
Run 은 큐에서 한 인스턴스만 꺼낸다(Redis 로 소유자 기록).

## 배포 순서와 무중단

1. **마이그레이션 Job** (`osi-db-upgrade`, `osi db upgrade`): Argo CD 는 PreSync 훅이라 끝나야 롤아웃을 시작한다.
   kubectl 로 할 때는 Job 만 먼저 적용하고 끝나기를 기다린다 (`overlays/kind/deploy.sh`).
   여러 곳에서 동시에 돌아도 MySQL `GET_LOCK` 으로 하나씩이고, 마이그레이션은 옛 서버를 깨지 않는 것만 넣는다
   ([database-migrations.md](database-migrations.md)). 실패하면 롤아웃이 시작되지 않는다 (kubectl 로 순서를 어겨도
   새 Pod 는 리비전이 뒤처져 시작하지 않아 startupProbe 에서 멈추고, `maxUnavailable: 0` 이라 옛 Pod 가 계속 받는다).
2. **롤링 교체**: `maxUnavailable: 0`, `maxSurge: 1`. 새 Pod 가 ready 가 된 뒤 옛 Pod 하나를 내린다.
3. **옛 Pod 종료** (`terminationGracePeriodSeconds: 360`):
   - `preStop` 20초: 종료가 시작되면 Endpoint·ALB 대상에서 빠지는 데 시간이 걸린다. 그동안 온 요청도 받는다.
   - SIGTERM → 드레인: 새 Run 을 꺼내지 않고 `/health` 503, 진행 중 Run 을 `OSI_DRAIN_SECONDS`(300초)까지 기다린다.
   - 서비스 종료 여유 40초.
4. **readiness** 는 `/health` (드레인 중 503). **liveness** 는 TCP 만 본다: `/health` 로 하면 드레인 중에 kubelet 이 죽인다.
5. EKS: 네임스페이스에 ALB Pod readiness gate 를 켠다. ALB 대상이 healthy 가 되어야 다음 Pod 로 넘어간다.

노드 드레인·업그레이드: PodDisruptionBudget `minAvailable: 1` (서버·웹). topology spread 로 노드·가용 영역에 흩어 놓는다
(`ScheduleAnyway`: 노드가 모자라면 한쪽에 몰려도 뜬다).

## 재시작·장애 때 진행 중인 작업

| 상황 | Run | 잠금 | Run Job·Secret |
|---|---|---|---|
| 롤링 교체·노드 드레인 (SIGTERM) | 드레인 동안 끝까지 돈다 (300초 안). 대기 Run 은 다른 Pod 가 꺼낸다 | 그대로 | Run 이 끝나면 정리 |
| 드레인 시간 초과 | 다른 인스턴스가 failed 처리 (1~2분) | 같은 run_id 잠금만 푼다 | 다른 인스턴스가 지운다 |
| 서버 Pod 비정상 종료 (OOM·노드 장애) | 생존 신호가 끊기면 다른 인스턴스가 failed 처리. 시작 전이었으면 다시 큐에 | 같은 run_id 잠금만 푼다 | 다른 인스턴스가 지운다 (`cleanup_run`) |
| Job 을 만들기 전에 서버가 죽음 | 위와 같다 | 위와 같다 | 남은 환경 Secret 은 sweeper 가 run-id 라벨로 찾아 지운다 |
| 승인 대기 (plan 보존 Pod) | 서버와 상관없이 기다린다. 승인하면 아무 인스턴스가 exec 로 apply | 유지 | 보존 TTL·거부 때 정리 |
| 마이그레이션 실패 | 롤아웃 안 함, 옛 Pod 가 계속 처리 | — | — |

알려진 한계: Run Job 은 서버 Pod 와 따로 돌지만, 그 Run 을 맡은 서버가 비정상 종료하면 다른 인스턴스가 Job 을 이어 받지 않고
실패 처리한다 (apply 도중이면 OpenTofu 상태 잠금과 일부만 적용된 상태가 남을 수 있다 → 상태를 확인하고 force-unlock).
계획된 교체는 드레인이 막는다. 실행 중인 Job 을 다른 인스턴스가 이어 받는 것은 다음 과제다.

## 권한

**플랫폼 자신의 AWS 권한**: EKS 는 IRSA(서비스 계정 `osi-server` 의 `eks.amazonaws.com/role-arn`). 상태 S3·잠금 DynamoDB·
Secrets Manager·STS 만. 노드 역할은 쓰지 않는다 (노드 IMDSv2 hop limit 1).

**서버의 k8s 권한** (`base/runs-rbac.yaml`): `osi-runs` 네임스페이스 안에서만.

| 리소스 | 동사 | 쓰는 곳 |
|---|---|---|
| jobs | create get list watch delete | Run Job 만들기·상태·정리, sweeper |
| jobs/status | get | 완료 대기 |
| pods, pods/log | get list watch / get | Pod 찾기, 로그 |
| pods/exec | create get | 보존 Pod 에서 apply |
| secrets | create list patch delete | Run 환경 Secret (owner 지정은 patch). `get` 은 없다 |

kind 에서 `kubectl auth can-i` 로 확인: 위 권한은 `osi-runs` 에서만 yes, `osi-platform`·`default` 는 모두 no.

**Run Pod** (사용자 코드: provider·모듈·local-exec):

- 비root(65532), 권한 상승 없음, capability 없음, seccomp RuntimeDefault, 읽기 전용 루트. 쓰는 곳은 `/workspace`·`/tmp` emptyDir.
- 서비스 계정 토큰을 마운트하지 않는다 (`automountServiceAccountToken: false`), service link 환경 변수도 없다.
- **자격 증명·시크릿·민감 변수는 Pod spec 에 넣지 않는다.** Run 마다 Secret `osi-run-<id>-env` 를 만들어 `envFrom` 으로 넘기고,
  저장소 토큰은 init 컨테이너가 같은 Secret 에서 `secretKeyRef` 로 받는다. 예전에는 env 값과 `.netrc` 명령에 토큰이 그대로 있어
  Job·Pod 를 읽을 수 있으면 보였다.
  - 순서: Secret → Job → Secret 의 owner 를 Job 으로 (Job 이 TTL·삭제로 사라지면 같이 지워진다).
  - 같은 Run 의 Secret 이 남아 있으면(apply 재생성) 지우고 새로 만든다: 덮어쓰면 옛 Job 을 owner 로 가리킨 채라
    옛 Job 을 지울 때 새 값까지 지워진다.
  - Job 생성이 실패하면 Secret 을 지운다. 서버가 그 사이 죽으면 sweeper 가 run-id 라벨로 찾아 지운다.
- `/workspace` 주인은 root(emptyDir)라 git 이 "dubious ownership" 으로 거부한다. clone·Run 컨테이너에 `safe.directory=/workspace`
  를 명령줄 범위 설정(`GIT_CONFIG_*`)으로 준다.
- Karpenter/EKS Auto Mode 가 실행 중·승인 대기 Pod 를 정리하지 않게 `karpenter.sh/do-not-disrupt`.

**NetworkPolicy** (`base/network-policies.yaml`, VPC CNI 의 network policy 기능 같은 집행하는 CNI 필요):

| 정책 | 허용 |
|---|---|
| `osi-runs` 들어오는 것 | 없음 (로그·exec 는 API 서버 → kubelet 경로) |
| `osi-runs` 나가는 것 | DNS(kube-dns), 공인 주소 443 (git·레지스트리·AWS API). 사설 대역·`169.254.0.0/16`(노드 메타데이터) 차단 |
| `osi-platform` 들어오는 것 | 8000·3000 포트. EKS 는 ALB 서브넷에서만 |

사설 대역에 있어야 하는 곳은 overlay 에서 연다: EKS 는 VPC 인터페이스 엔드포인트 서브넷(STS 등), kind 는 moto.

CI 의 Trivy 설정 검사 예외는 `.trivyignore.yaml` 에 경로와 이유를 적는다: `pods/exec`(위 apply), ConfigMap 키 이름
`SECRET_MYSQL_HOST`(secret 서비스의 DB 호스트, 오탐), kind 전용 개발 의존 서비스.

## 비밀값

git 에 두지 않는다. 서버는 Secret `osi-server-secrets` 를 `envFrom` 으로 읽는다:
`osi gen-secrets` 출력(JWT·암호화 키), DB·MQ 비밀번호, Redis 토큰이 든 `rediss://` URL.

- EKS: AWS Secrets Manager `osi-platform/server` → External Secrets Operator → Secret (`overlays/eks/external-secret.yaml`).
  EKS 의 Secret 은 KMS 로 봉투 암호화한다. 값을 바꾸면 다음 롤링 때 읽는다.
- kind: `deploy.sh` 가 클러스터 안에서 만든다 (화면·파일에 남기지 않는다).

## 운영 설정 (EKS overlay 에서 채울 것)

`overlays/eks` 의 `111122223333`·`osi.example.com`·`REPLACE` 는 자리표시 값이다.

- 이미지: ECR. Run 이미지(OpenTofu)도 ECR 풀스루 캐시로 받는다 (`EXEC_OPENTOFU_IMAGE`).
- RDS: `OSI_MYSQL_SSL_MODE=verify_identity`, CA 묶음은 ConfigMap `osi-rds-ca` 를 `/etc/osi/rds` 에 마운트한다:
  `curl -fsSLo global-bundle.pem https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem && kubectl -n osi-platform create configmap osi-rds-ca --from-file=global-bundle.pem`
- Amazon MQ: TLS 5671 (`*_RABBITMQ_USE_SSL=true`). ElastiCache: `rediss://` (Secret 안).
- Run 의 S3 backend(상태 버킷·잠금 테이블·assume role)는 환경 변수가 아니라 관리자 backend 설정(DB)에서 온다.
- `OSI_FORWARDED_ALLOW_IPS="*"`: ALB(target-type ip) 주소는 바뀐다. `*` 이면 gateway 는 바로 앞 프록시(ALB)가 덧붙인
  `X-Forwarded-For` 의 맨 오른쪽 값만 클라이언트 IP 로 믿는다. ALB 는 클라이언트가 보낸 값 뒤에 실제 IP 를 덧붙이므로,
  보낸 값을 꾸며도 IP 기준 요청 제한(로그인 실패 차단 등)을 피하지 못한다. IP·CIDR 목록을 주면 오른쪽부터 그 밖의 첫 주소를 쓴다.
  서버 Pod 로 들어오는 것은 ALB 서브넷으로만 좁힌다 (`platform-ingress-alb.yaml`). 로컬 compose 의 lb 는 값을 덮어쓴다.
- 서버 3대 (가용 영역마다 하나), `osi-runs` ResourceQuota.

## Helm 차트 확인 (kind 1.34.11)

`deploy/helm/osi-platform` 을 최소 지원 버전(쿠버네티스 1.34.11, 노드 3대)에서 설치·업그레이드했다. 의존 서비스는
`overlays/kind/deps.yaml`, 값은 `examples/values-kind.yaml`. 2026-10-22 결과:

| 확인 | 결과 |
|---|---|
| 설치 (`helm install --wait`) | 마이그레이션 훅 Job 6초에 완료 → 서버 2대(서로 다른 워커)·웹 2대 Running, `osi db current` 0006. Pod Security `restricted` 통과 |
| 서버 권한 (`auth can-i`) | `osi-runs`: jobs·secrets create, pods exec·log yes. `default`·`osi-platform` 의 jobs, `osi-platform` 의 secrets·exec, nodes 는 no |
| Run 네임스페이스 | `pod-security.kubernetes.io/enforce=restricted`, `helm.sh/resource-policy: keep`, NetworkPolicy 2개(플랫폼 ingress, Run Pod) |
| 업그레이드 (`helm upgrade`, 서버·웹 이미지 태그 변경) | 마이그레이션 훅이 다시 돌고(Job 재생성) revision 2. 클러스터 안에서 0.2초마다 Service 로 요청: 서버 1,146/1,146, 웹 1,146/1,146 (실패 0) |
| 지우기 (`helm uninstall`) | `osi-runs` 는 남는다(의도). 마이그레이션 훅 Job·훅 ConfigMap 도 남는다 — Helm 은 훅 리소스를 릴리스로 관리하지 않는다 ([차트 README](../deploy/helm/osi-platform/README.md) 「지우기」) |

같은 매니페스트를 kustomize 로 낸 것과 필드 단위로 비교했다 (Deployment·Job·PDB·Role·NetworkPolicy 같음, Service selector 에
`instance` 라벨만 더함). CI `helm` 작업은 lint --strict, 필수값·1.33 거부, kubeconform strict(1.34·1.37)를 본다.

## kind 에서 확인

```bash
kind create cluster --name osi-verify --config deploy/k8s/overlays/kind/kind-config.yaml
deploy/k8s/overlays/kind/deploy.sh
kubectl --context kind-osi-verify -n osi-platform port-forward svc/osi-server 18000:8000
kind delete cluster --name osi-verify
```

kind 노드를 여러 개 띄우면 VM 의 inotify 인스턴스 한도(기본 128)가 모자라 containerd 가 CRI 를 띄우지 못한다
("too many open files"). Rancher Desktop: `rdctl shell sudo sysctl -w fs.inotify.max_user_instances=1024 fs.inotify.max_user_watches=524288`
(VM 을 다시 시작하면 원래대로).

OSI_ENV=local 이라 TLS·실제 AWS 는 요구하지 않는다. 운영 설정 점검은 `security_check` 테스트가 본다.
여기서 보는 것은 k8s 동작이다. 2026-10-18 결과:

| 확인 | 결과 |
|---|---|
| 배포 순서 | 마이그레이션 Job 완료 → 서버 2대·웹 2대 롤아웃. Pod Security `restricted` 로 서버·웹·Job·Run Pod 모두 admission 통과 |
| 서버 권한 | `auth can-i`: jobs·secrets(get 제외)·pods/log·pods/exec 는 `osi-runs` 에서만 yes |
| Run Pod (서버 Pod 안에서 `K8sRuntimeClient` 로) | Job spec 에 시크릿 값 없음, Secret owner = Job, uid 65532 로 공개 저장소 clone, `/workspace` 쓰기·루트 읽기 전용, SA 토큰 없음, exec 때 stdin 환경 변수 전달, 정리 뒤 Job·Secret 0개 |
| NetworkPolicy | `osi-runs` 에서 서버·MySQL·API 서버(10.96.0.1)·169.254.169.254 차단, moto·github.com:443 허용. 정책 없는 네임스페이스에서는 모두 열림 (차단이 정책 때문임을 확인) |
| 스모크 (port-forward) | 모두 통과, 역할 없는 Run 400 |
| 실제 Run (k8s 런타임) | 공개 저장소 clone → S3 backend(moto) → plan "No changes" → `completed`, 로그 수집, Job·Secret 정리 |
| 롤링 교체 (`rollout restart`, 요청마다 새 연결로 0.2초 간격) | 730건 중 1건 5초 타임아웃: 같은 노드에서 새 Pod 가 시작하며 CPU 를 쓰는 동안 옛 Pod 가 3초 넘게 응답하지 못했다 (같은 시각 readiness 실패). 이 VM 은 다른 kind 클러스터가 6코어 중 3코어를 쓰고 있었다. 롤링 없을 때 1037/1037 |
| 노드 드레인 (PDB) | 한 워커: 서버·웹이 다른 노드로 옮겨지는 동안 실패 0 (441/441). 두 번째 워커까지: 갈 곳이 없어 각 서비스의 마지막 한 대는 PDB 가 퇴거를 막았다 |
| Run 을 맡은 서버 Pod 강제 종료 | 49초 뒤 다른 인스턴스가 Run 을 failed("Run 을 실행하던 서버 인스턴스가 중단되어…")로, Job·Secret 정리, 잠금 해제 |

검증에서 고친 것:

- readiness·startup 타임아웃 1초(기본값) → 3초, readiness 실패 허용 2 → 3회: 노드가 바쁠 때 `/health` 가 1초를 넘어 ready 에서 빠졌다.
- `enableServiceLinks: false`: Service `moto` 가 넣는 `MOTO_PORT=tcp://…` 를 moto 가 포트로 읽고 죽었다. 서버도 `OSI_SERVER_*` 가 `OSI_` 설정과 섞일 수 있다.
- moto `S3_IGNORE_SUBDOMAIN_BUCKETNAME`: 주소 `moto.osi-deps.svc` 의 첫 칸을 버킷 이름으로 읽었다 (compose 는 `aws:5000` 이라 몰랐다).
- Run 컨테이너에도 `safe.directory`: local-exec 등에서 저장소 루트의 git 이 "dubious ownership" 으로 실패했다.
- `kind load` 는 직접 빌드한 이미지만: 멀티 플랫폼 공개 이미지는 다른 플랫폼 레이어를 찾다 실패한다.
