# DB 스키마 마이그레이션

모든 서비스가 MySQL DB 하나를 같이 쓴다. 스키마는 버전을 매긴 마이그레이션이 관리하고, `osi db upgrade` 가 올린다.

## 누가 언제 바꾸나

| 단계 | 하는 일 |
|---|---|
| 배포 전 한 번 | `osi db upgrade` — DB 를 이 버전의 head 로 올린다. 여러 곳에서 동시에 돌려도 MySQL `GET_LOCK` 으로 하나씩 |
| 서버 시작 | 스키마를 바꾸지 않는다. 리비전만 확인한다 |

서버 시작 시 확인 결과:

| DB 리비전 | 결과 |
|---|---|
| head 와 같음 | 시작 |
| 없음 / 뒤처짐 | 시작하지 않음 — "`osi db upgrade` 를 먼저 실행하세요" |
| 이 버전이 모르는 더 새 리비전 | 시작 (롤링 배포 중 새 버전이 먼저 마이그레이션한 경우, 또는 앱만 롤백한 경우) |

한 대만 띄우는 로컬 실험에서는 `OSI_DB_UPGRADE_ON_START=true` 로 시작할 때 upgrade 를 돌릴 수 있다.
여러 인스턴스 배포에서는 쓰지 않는다.

배포 순서:

1. 새 이미지를 빌드한다.
2. `osi db upgrade` 를 실행한다 (compose: `docker compose ... run --rm migrate`, k8s: Job).
   이때 옛 버전 인스턴스는 계속 요청을 처리한다.
3. 인스턴스를 한 대씩 교체한다 (드레인 → 종료 → 새 버전 시작).

## 규칙: 옛 코드가 계속 동작하는 변경만 한 번에

2·3 단계 사이와 롤링 교체 동안 옛 코드와 새 코드가 같은 스키마를 함께 쓴다. 앱만 롤백할 때도 마찬가지다.
그래서 한 마이그레이션에는 옛 코드를 깨지 않는 변경(확장)만 넣는다.

괜찮은 것:

- 새 테이블, 새 인덱스
- nullable 컬럼 추가
- NOT NULL 컬럼 추가는 **`server_default` 를 함께** (옛 코드의 INSERT 는 그 컬럼을 모른다)
- 타입 넓히기 (VARCHAR(36) → VARCHAR(64) 등)

한 번에 하면 안 되는 것 (단계로 나눈다):

- 컬럼·테이블 삭제, 이름 바꾸기
- 타입 좁히기, nullable → NOT NULL
- 기존 데이터의 의미 바꾸기

단계 나누기 (예: 컬럼 이름 `a` → `b`):

1. 릴리스 N: `b` 추가 (nullable 또는 server_default), 코드는 `a`·`b` 둘 다 쓰고 `a` 를 읽는다.
2. 릴리스 N (같은 마이그레이션 또는 다음): 기존 행을 `b` 로 채운다.
3. 릴리스 N+1: 코드가 `b` 만 읽고 쓴다.
4. 릴리스 N+2: N+1 이 모든 인스턴스에 배포된 뒤 `a` 를 지운다.

추가하는 마이그레이션은 **이미 있으면 건너뛴다** (테이블·컬럼·인덱스가 있는지 먼저 본다). 버전 기록 이전 DB 넘겨받기가
현재 모델 기준으로 빠진 컬럼·인덱스를 먼저 더한 뒤 head 까지 올리고, MySQL DDL 은 트랜잭션이 아니라 중간에 끊긴
upgrade 를 다시 돌릴 수도 있기 때문이다 (예: `0002_org_pending_name`).

큰 테이블(runs, run_logs)의 인덱스·컬럼 추가는 MySQL 온라인 DDL(`ALGORITHM=INPLACE, LOCK=NONE`)이
되는지 확인한다. 테이블을 다시 쓰는 변경은 잠금 시간이 길다.

`downgrade()` 도 쓰되, 운영에서 되돌릴 때는 앱만 이전 버전으로 돌리고 스키마는 그대로 둔다 (위 규칙 덕분에 동작한다).
고칠 것은 새 마이그레이션으로 앞으로 고친다.

## 데이터 정리

스키마는 그대로 두고 저장된 값을 고치는 마이그레이션도 같은 규칙을 따른다: 여러 번 돌려도 결과가 같고, 옛 코드가
고친 값을 읽어도 동작해야 한다. 마이그레이션은 배포 전에 돌므로, 롤링 교체 중인 옛 인스턴스가 그 뒤에 쓴 행은 고쳐지지
않는다. 그래서 같은 정리를 명령으로도 둔다.

| 마이그레이션 | 하는 일 | 교체가 끝난 뒤 |
|---|---|---|
| `0007` | runs 의 output·plan_output·apply_output 에 저장된 plan JSON 에서 민감 값을 가린다. 가린 값은 되돌릴 수 없다 | `osi db redact-plans` (compose: `docker compose ... run --rm migrate osi db redact-plans`) |

## MySQL 8.0 → 8.4

MySQL 8.0 은 2026-04-30 에 지원이 끝났다. 8.4 LTS 는 2032-04-30 까지다 ([endoflife.date/mysql](https://endoflife.date/mysql)).
LTS 계열은 건너뛸 수 없어 8.0 에서 9.x 로 바로 가지 않는다 ([Upgrade Paths](https://dev.mysql.com/doc/refman/8.4/en/upgrade-paths.html)).
로컬 compose 는 공식 8.4 이미지에서 gosu·MySQL Shell 을 뺀 이미지(`deploy/docker/mysql.Dockerfile`)를 mysql 사용자로 돌린다.
공식 이미지(8.0.46·8.4.11·8.4.13 모두)에는 이 둘에 CRITICAL 취약점이 있고 고친 이미지가 없다.

8.0 데이터 디렉터리는 8.4 가 처음 뜰 때 바뀌어 8.0 으로 다시 열 수 없다. 그래서 멈춘 상태에서 통째로 복사해 두고 올린다.
MySQL 이 한 대라 그동안 DB 가 끊긴다. 모든 계정이 `caching_sha2_password` 라 8.4 에서 기본으로 꺼진 `mysql_native_password` 와는 상관없다.

```bash
# 1. 논리 백업 (저장소 밖, 본인만 읽게)
(umask 077; docker exec osi-platform-mysql-1 sh -c 'mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction \
  --routines --events --triggers --all-databases' | gzip > ~/.local/share/osi-platform/backups/mysql-8.0-$(date +%Y%m%d-%H%M%S).sql.gz)
# 2. 진행 중 Run 확인 → 이미지 빌드 → 정상 종료 → 데이터 디렉터리 복사 → 8.4 (실서비스는 OSI_COMPOSE_EXTRA 를 같이 준다)
OSI_COMPOSE_EXTRA=docker-compose.aws.yml deploy/compose/upgrade-mysql-84.sh
# 되돌리기: 8.4 디렉터리를 옆으로 옮기고 복사본을 8.0.46 으로 띄운다 (8.4 로 뜬 뒤 쓴 데이터는 잃는다)
OSI_COMPOSE_EXTRA=docker-compose.aws.yml deploy/compose/upgrade-mysql-84.sh rollback ~/.local/share/osi-platform/mysql-8.0-<시각>
```

2026-11-26 시험 (실서비스 덤프로 만든 8.0.46 데이터, 스키마 0007, 서버 2대·웹 2대, 실서비스와 같은 서버 이미지):

| 시험 | 결과 |
|---|---|
| DB 끊김 | 10.6초·11초 (정상 종료 4초, 복사 0.4초, 8.4 기동·업그레이드 7초, 데이터 247MB) |
| DB 를 읽는 요청 (workspace 목록) | 7.7초 동안 500, 그 뒤 서버 재시작 없이 200. 모든 서비스가 다시 붙는다 |
| lb `/health`·웹 | 실패 0 (`/health` 는 DB 를 보지 않는다) |
| 데이터 | 31개 테이블 행 수가 모두 같다. `osi db check` 결과가 8.0 실서비스와 같다 |
| 되돌리기 | 11초, 8.0.46 으로 돌아와 DB 읽기 200 |
| 진행 중 Run(queued·running·applying)이 있을 때 | 아무것도 바꾸지 않고 멈춘다 |
| 빈 디렉터리에서 새로 설치 | mysql 사용자로 초기화된다 (`lower_case_table_names=1`) |

## 마이그레이션 만들기

판은 `alembic_version` 표 한 줄에 적힌다 (`0007` 이 기준선). 빈 DB 에는 기준선 스키마
(`apps/server/internal/migrate/sql/0007_baseline.sql`)를 만들고, 그 뒤 판은 같은 디렉터리의 `NNNN_이름.sql` 을
번호 순서로 적용한다. 판은 파일의 마지막 문장까지 성공해야 적힌다.

```bash
# 1. 다음 번호로 SQL 파일을 더한다 (예: 0008_workspace_xxx.sql). 위 규칙을 지킨다 (기본값, 단계 나누기).
#    문장마다 줄 끝에 ; 를 둔다. MySQL DDL 은 되돌려지지 않으니 한 판을 작게 나눈다.
# 2. 빈 DB 에 올려 본다 (로컬 compose MySQL)
export WS_MYSQL_HOST=127.0.0.1 WS_MYSQL_DATABASE=osi_migration_dev
osi db upgrade && osi db current
```

CI 가 빈 MySQL 에 upgrade 를 동시에 여러 번 돌리고(한 번만 적용되는지), 기준선이 만든 스키마가 기록해 둔 0007 스키마
(`internal/migrate/testdata/schema_0007.txt`)와 같은지 본다.

## 넘겨받지 않는 DB

판 기록 없이 표만 있는 DB, 판이 기준선(`0007`)보다 낮은 DB 는 바꾸지 않고 멈춘다 ("먼저 넘겨받으세요"). 이 버전보다
새 판이 적힌 DB(롤백한 이미지로 다시 돈 경우)는 그대로 둔다.
