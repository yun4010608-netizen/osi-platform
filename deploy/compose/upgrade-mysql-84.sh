#!/usr/bin/env bash
# 로컬 compose 의 MySQL 을 8.0 에서 8.4 로 올린다 (docs/database-migrations.md 「MySQL 8.0 → 8.4」).
# MySQL 이 한 대라 그동안 DB 가 끊긴다 (2026-11-26 실서비스 데이터 사본으로 10.6초). 서버는 재시작 없이 다시 붙는다.
#
#   deploy/compose/upgrade-mysql-84.sh                    # 정상 종료 → 데이터 디렉터리 복사(8.0 되돌리기 지점) → 8.4
#   deploy/compose/upgrade-mysql-84.sh rollback <복사본>   # 8.4 디렉터리를 옆으로 옮기고 복사본을 8.0.46 으로 띄운다
#
# 환경 변수: OSI_PROJECT(기본 osi-platform), OSI_DATA_DIR(기본 ~/.local/share/osi-platform), OSI_COMPOSE_EXTRA(예: docker-compose.aws.yml)
# 진행 중인 Run(queued·running·applying)이 있으면 멈춘다. 되돌리면 8.4 로 뜬 뒤에 쓴 데이터는 잃는다.
set -euo pipefail
cd "$(dirname "$0")"

PROJECT=${OSI_PROJECT:-osi-platform}
DATA=${OSI_DATA_DIR:-$HOME/.local/share/osi-platform}
MYSQL80=mysql:8.0.46@sha256:7dcddc01f13bab2f15cde676d44d01f61fc9f99fe7785e86196dfc07d358ae2b
files=(-f docker-compose.yml)
for f in ${OSI_COMPOSE_EXTRA:-}; do files+=(-f "$f"); done
c="$PROJECT-mysql-1"
dc() { OSI_DATA_DIR="$DATA" docker compose -p "$PROJECT" "${files[@]}" "$@"; }
healthy() {
  for _ in $(seq 150); do
    [ "$(docker inspect -f '{{.State.Health.Status}}' "$c" 2>/dev/null)" = healthy ] && return 0
    sleep 2
  done
  return 1
}

if [ "${1:-}" = rollback ]; then
  backup=${2:?8.0 데이터 디렉터리 복사본}
  [ -d "$backup" ] || { echo "$backup 이 없다" >&2; exit 1; }
  override="$(mktemp -d)/mysql80.yml"
  printf 'services:\n  mysql: {image: "%s", build: !reset null}\n' "$MYSQL80" > "$override"
  dc --profile app stop mysql
  mv "$DATA/mysql" "$DATA/mysql-8.4-$(date +%Y%m%d-%H%M%S)"
  mv "$backup" "$DATA/mysql"
  dc -f "$override" --profile app up -d --no-deps mysql
  healthy || { echo "8.0 이 healthy 가 아니다" >&2; exit 1; }
  docker exec "$c" mysqld --version
  echo "되돌렸다. compose 파일은 8.4 를 가리키니, 원인을 고치기 전에는 mysql 을 compose 로 다시 만들지 않는다"
  exit 0
fi

docker exec "$c" mysqld --version | grep -q 'Ver 8\.0\.' || { echo "지금 MySQL 이 8.0 이 아니다" >&2; exit 1; }
[ -d "$DATA/mysql" ] || { echo "$DATA/mysql 이 없다" >&2; exit 1; }
active=$(docker exec "$c" sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -N osi_platform -e "select count(*) from runs where status in (\"queued\", \"running\", \"applying\")"' 2>/dev/null)
[ "$active" = 0 ] || { echo "진행 중인 Run 이 ${active:-?} 개다. 끝난 뒤 다시 돌린다" >&2; exit 1; }

dc --profile app build mysql  # 끊기기 전에 이미지를 만든다
backup="$DATA/mysql-8.0-$(date +%Y%m%d-%H%M%S)"
SECONDS=0
dc --profile app stop mysql
stopped=$SECONDS
cp -a "$DATA/mysql" "$backup"
copied=$SECONDS
dc --profile app up -d --no-deps mysql
healthy || { echo "8.4 가 healthy 가 아니다. 되돌리기: $0 rollback $backup" >&2; exit 1; }
docker exec "$c" mysqld --version
echo "정상 종료 ${stopped}초, 복사 $((copied - stopped))초, 8.4 기동·업그레이드 $((SECONDS - copied))초, DB 끊김 ${SECONDS}초"
echo "8.0 되돌리기 지점: $backup (확인이 끝나면 지운다)"
