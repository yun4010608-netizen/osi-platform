# Run 의 상태·잠금 접근 범위

"잠금 테이블을 OpenTofu 상태 잠금과 같이 쓴다" 는 백로그 항목을 따져 보고 권장안(B+C)으로
바꿨다 (2026-10-18, 아래 「진행」). 바뀐 뒤:

| 누가 | 자격 증명 (Hub 세션 태그) | 닿는 곳 |
|---|---|---|
| 플랫폼 state·lock 서비스 | Hub(`osi-kind=service`) → `OsiPlatformService` | 상태 버킷 전체, 잠금 테이블 |
| Run 의 S3 backend (OpenTofu) | Hub(`osi-kind=run`, `osi-state-key`) → `OsiPlatformRunState` | 자기 상태 파일과 `.tflock`, 버킷 키 목록 |
| Run 의 provider (사용자 코드) | Hub(같은 태그) → 계정별 `OsiPlatformTarget` | 대상 계정 |

Run 세션은 Service 를 맡지 못하고, 다른 워크스페이스 상태를 읽거나 쓰지 못하며, 잠금 테이블에 닿지 않는다.
OpenTofu 상태 잠금은 S3 객체(`<key>.tflock`)이고, 워크스페이스 OpenTofu 버전은 1.10 이상만 받는다.

## 바꾸기 전 (2026-10-18)

| 누가 | 자격 증명 | 닿는 곳 |
|---|---|---|
| 플랫폼 state·lock 서비스 | Hub → `OsiPlatformService`(ops) | 상태 버킷 전체, 잠금 테이블 `osi-platform-locks` 전체 |
| Run 의 S3 backend (OpenTofu) | Run 자격 증명(Hub) → backend `assume_role` 로 `OsiPlatformService` | 위와 같다 |
| Run 의 provider (사용자 코드) | Hub → 계정별 `OsiPlatformTarget` | 대상 계정 |

같은 테이블에 두 종류가 있다:

- 플랫폼 워크스페이스 잠금: `LockID = <workspace_id>` (또는 `org-rename:…`, `cli:…`)
- OpenTofu 상태 잠금·digest: `LockID = <bucket>/<key>`, `<bucket>/<key>-md5`

문제는 테이블을 같이 쓰는 것보다 **Run 이 쓰는 역할의 범위**다. Run 은 사용자 코드(provider·모듈·`local-exec`)를 돌리고
그 프로세스는 Hub 자격 증명을 가진다. Hub 는 `OsiPlatformService` 를 맡을 수 있으므로, 한 워크스페이스의 Run 이

- 다른 워크스페이스의 상태 파일을 읽고 바꿀 수 있고,
- 플랫폼 잠금 항목(다른 워크스페이스의 Run 잠금)을 지우거나 만들 수 있다.

1인용(포트폴리오·로컬)에서는 모든 워크스페이스가 같은 사람 것이라 감수할 수 있다. 여러 팀이 쓰면 막아야 한다.

## 선택지

**A. 테이블만 나눈다** (`osi-platform-locks` 는 플랫폼만, OpenTofu 는 `osi-platform-tf-locks`)
- 관리자 backend 설정의 `dynamodb_table` 만 바꾸면 된다. 옛 digest 항목은 옮기지 않아도 된다 (없으면 OpenTofu 가 다시 만든다).
- 하지만 Run 이 여전히 `OsiPlatformService` 를 맡으면 두 테이블 모두에 닿는다. 범위 문제는 그대로다.

**B. OpenTofu 의 S3 자체 잠금으로 바꾼다** (`use_lockfile = true`, OpenTofu 1.10+)
- 잠금이 상태 키 옆의 `<key>.tflock` 객체(조건부 쓰기)가 된다. Run 은 DynamoDB 가 필요 없다.
- 지금 워크스페이스는 모두 1.11 이상이다 (1.13.1 11개, 1.11.5 5개). 1.10 미만은 DynamoDB 를 그대로 쓰게 둔다.
- 옮기는 동안은 `use_lockfile` 과 `dynamodb_table` 을 함께 켤 수 있다 (둘 다 잡는다). 진행 중인 Run 이 없을 때 끈다.

**C. Run 전용 backend 역할을 워크스페이스 키로 좁힌다** (B 와 함께)
- 새 역할 `OsiPlatformRunState`: 상태 버킷의 `organizations/<org>/workspaces/<ws>/*` 만, DynamoDB 없음.
- 워크스페이스는 세션 태그로 넘긴다: 플랫폼이 Run 자격 증명을 만들 때 `osi-workspace=<이름>` 태그,
  정책은 `${aws:PrincipalTag/osi-workspace}` 로 키 접두어를 제한 (`sts:TagSession` 은 이미 신뢰 정책에 있다).
- `terraform_remote_state` 로 다른 워크스페이스 상태를 읽는 코드는 읽기 전용 예외가 필요하다 (지금 executor 가 remote 를
  s3 로 바꿔 준다).
- `OsiPlatformService` 는 플랫폼 서비스만 맡게 Hub 쪽 정책에서 Run 경로를 뺀다 (Run 자격 증명과 서비스 자격 증명을
  같은 Hub 세션이 아니라 다른 세션 이름·태그로 구분).

## 권장

B + C. B 만으로 플랫폼 잠금은 Run 에게서 떼어지고(테이블을 나눌 필요가 없다), C 로 워크스페이스끼리도 나뉜다.
A 는 범위 문제를 풀지 못해 하지 않는다.

순서 (각 단계에서 옛 서버·진행 중 Run 이 깨지지 않게):

1. executor: OpenTofu 버전이 1.10 이상이면 backend 에 `use_lockfile = true` 를 더한다 (`dynamodb_table` 은 둔다).
2. 모든 Run 이 새 버전으로 돈 뒤 `dynamodb_table` 을 뺀다. 남은 `<bucket>/<key>` 항목은 지운다.
3. tf-owen-ops: `OsiPlatformRunState` 역할과 정책 → plan·검토·apply.
4. 관리자 backend 설정의 `assume_role_arn` 을 새 역할로. Run 자격 증명에 세션 태그.
5. Hub 정책에서 Run 이 `OsiPlatformService` 를 맡지 못하게 (서비스 세션 이름 조건).

결정할 것: C 를 할지(다중 사용자 전제), `terraform_remote_state` 를 어디까지 허용할지.

## 진행 (2026-10-18 결정: B + C)

`terraform_remote_state` 는 다른 워크스페이스 상태를 읽지 못하게 한다 (tf-owen-ops 는 쓰지 않는다. 필요해지면
읽기 전용 예외를 따로 둔다).

| 단계 | 내용 | 상태 |
|---|---|---|
| 1 | executor: OpenTofu 1.10+ 는 `use_lockfile` 을 DynamoDB 와 함께 | 완료 (#34). 11개 plan, plan 중 `.tflock` 생성·해제 확인 |
| 2 | tf-owen-ops: Hub 신뢰 정책이 세션 태그를 받게, `OsiPlatformRunState` 역할 | 완료 (tf-owen-ops #6, 적용 뒤 plan 변경 없음) |
| 3 | 플랫폼 토큰에 세션 태그 (`osi-kind`, `osi-state-key`, transitive), 1.10+ 는 S3 잠금만 | 완료 (#35) |
| 4 | backend 설정의 `assume_role_arn` → `OsiPlatformRunState` | 완료. 11개 plan, backend 연결 테스트 성공 |
| 5 | tf-owen-ops: `OsiPlatformService` 가 `osi-kind=service` 를 요구 | 완료 (tf-owen-ops #7) |
| 정리 | 잠금 테이블의 OpenTofu digest 4개 삭제, 긴급 로컬 실행은 `use_lockfile` 만 (tf-owen-ops #8) | 완료 |

실제 STS 로 시험 (서버 안에서, 읽기만, 5단계 뒤):

| 시험 | 결과 |
|---|---|
| Run 세션 → RunState | 성공 |
| 그 세션으로 자기 상태 파일 / 다른 워크스페이스 상태 / 잠금 테이블 | 읽힘 / 403 / 거부 |
| `osi-state-key` 를 다른 키로 넣어 RunState 맡기 | `InvalidParameterValue` (transitive 태그는 못 바꾼다) |
| Run 세션 → Service | `AccessDenied` |
| 서비스 세션 → Service / → RunState | 성공 / `AccessDenied` |
| 플랫폼 state·lock API, 11개 plan | 그대로 |

되돌리기: backend 설정의 `assume_role_arn` 을 Service 로 돌리고 tf-owen-ops #7 을 되돌리면 예전 경로가 된다
(그때는 Run 이 다시 모든 상태에 닿는다).

세션 태그 (3단계):

- Run 토큰: `osi-kind=run`, `osi-state-key=organizations/<조직>/workspaces/<워크스페이스>/state.tfstate`. 실행 엔진이 backend
  override 와 같은 키를 넘긴다 (`run_state_key`). apply 직전 재발급도 같은 키.
- 서비스 토큰(state·lock 서비스): `osi-kind=service`. 관리 화면의 backend 연결 테스트는 Run 처럼 시험용 키로 태그한다.
- 태그 값은 AWS 태그 문자(문자·숫자·공백과 `_ . : / = + - @`, 256자)만. 그래서 조직 이름도 그 문자만, 120자까지 받는다.
- 토큰은 서버 안(127.0.0.1)에서만 발급되고, Run 컨테이너·Pod 는 그 주소에 닿지 않는다.
