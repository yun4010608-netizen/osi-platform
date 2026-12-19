#!/usr/bin/env bash
# 로컬 compose 의 서버·웹을 새 버전으로 한 대씩 바꾼다 (무중단). 저장소의 어느 checkout 에서든 돌릴 수 있다.
#
#   deploy/compose/rolling-deploy.sh
#
# 환경 변수
#   OSI_ENV_DIR        osi.env(·osi.aws.env) 가 있는 디렉터리. 이 checkout 에 없으면 거기서 링크한다 (git 에 두지 않는 비밀값)
#   OSI_COMPOSE_EXTRA  더 얹을 compose 파일 (예: docker-compose.aws.yml)
#   OSI_VERSION        이미지에 함께 붙일 태그 (기본 dev)
#   OSI_DATA_DIR       MySQL 등의 데이터 디렉터리 (기본 ~/.local/share/osi-platform)
#   OSI_PROJECT        compose 프로젝트 이름 (기본 osi-platform), OSI_LB_API·OSI_LB_WEB  lb 주소 (시험용 프로젝트에 돌릴 때)
#   OSI_LB_SETTLE_SECONDS  새 인스턴스가 healthy 가 된 뒤 다음 인스턴스를 내리기 전에 기다리는 시간 (기본 5초)
#
# 순서: 빌드 → 마이그레이션(옛 서버는 계속 동작) → server-1 → server-2 → web-1 → web-2.
# 바꿀 인스턴스를 lb upstream 에서 먼저 빼고(drain), 새 인스턴스가 healthy 가 되면 다시 넣은 뒤(undrain)
# lb 가 새 IP 를 찾을 시간(nginx resolver valid=2s)보다 길게 기다리고 다음으로 넘어간다.
# 빼지 않으면 교체 중인 인스턴스의 옛 IP 로 간 요청의 재시도가 DNS 재조회를 가로질러 502(no live upstreams)가 났다.
# 앞 인스턴스가 healthy 가 아니면 다음을 건드리지 않고 멈춘다. 진행 중 Run 은 서버의 드레인이 기다린다.
# 교체하는 동안 lb 의 API·웹을 계속 불러 실패가 하나라도 있으면 실패로 끝낸다.
# lb 는 바꾸지 않는다 (nginx 설정을 상대 경로로 마운트하므로 다른 checkout 에서 다시 만들면 경로가 바뀐다).
set -euo pipefail
cd "$(dirname "$0")"

PROJECT=${OSI_PROJECT:-osi-platform}
LB_API=${OSI_LB_API:-http://127.0.0.1:8000}
LB_WEB=${OSI_LB_WEB:-http://127.0.0.1:3000}
SETTLE=${OSI_LB_SETTLE_SECONDS:-5}
files=(-f docker-compose.yml)
for f in ${OSI_COMPOSE_EXTRA:-}; do files+=(-f "$f"); done
dc() { docker compose -p "$PROJECT" "${files[@]}" --profile app "$@"; }

if [ -n "${OSI_ENV_DIR:-}" ]; then
  for f in osi.env osi.aws.env; do
    if [ ! -e "$f" ] && [ -f "$OSI_ENV_DIR/$f" ]; then ln -s "$OSI_ENV_DIR/$f" "$f"; fi
  done
fi
[ -f osi.env ] || { echo "osi.env 가 없다 (OSI_ENV_DIR 를 준다)" >&2; exit 1; }

# MySQL 이 설정한 데이터 디렉터리를 쓰는지 본다. named volume 을 쓰던 설치본이면 먼저 옮긴다 (move-data-to-host.sh).
data=${OSI_DATA_DIR:-$HOME/.local/share/osi-platform}
have=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/mysql"}}{{.Source}}{{end}}{{end}}' "$PROJECT-mysql-1" 2>/dev/null || true)
[ "$have" = "$data/mysql" ] || {
  echo "MySQL 데이터가 $data/mysql 이 아니다 (지금: ${have:-MySQL 없음}). deploy/compose/move-data-to-host.sh 로 옮긴 뒤 배포한다" >&2
  exit 1
}

# lb 가 인스턴스를 빼고 넣을 수 있는지 (이 기능 전의 lb 면 한 번 다시 만든다 — 그때 잠깐 끊긴다)
docker exec "$PROJECT-lb-1" test -x /docker-entrypoint.d/osi/osi-upstreams.sh 2>/dev/null || {
  echo "lb 에 upstream 조정 스크립트가 없다. 먼저 lb 를 새 설정으로 다시 만든다: docker compose ... up -d --no-deps lb" >&2
  exit 1
}

version=${OSI_VERSION:-dev}
# 보안 패치 단계는 날마다 다시 돈다 (빌드 캐시의 옛 패키지를 배포하지 않게), 태그로 받는 기본 이미지는 새로 받는다
export OSI_SECURITY_UPDATES=${OSI_SECURITY_UPDATES:-$(date -u +%F)}
dc build --pull server-1 web-1
# 빌드한 이미지에 버전 태그를 함께 붙인다 (되돌릴 때 쓴다). 이미지 이름은 compose 설정에서 읽는다.
for svc in server-1 web-1; do
  img=$(dc config --format json | python3 -c "import json,sys; print(json.load(sys.stdin)['services']['$svc']['image'])")
  docker tag "$img" "${img%:*}:$version"
done
# --no-deps: 의존 서비스(MySQL 등)를 이 checkout 의 설정으로 다시 만들지 않는다
dc run --rm --no-deps migrate

# 표식 파일을 먼저 만들고 측정을 시작한다 (파일이 없으면 루프가 바로 끝난다)
probe_flag=$(mktemp)
probe_log=$(mktemp)
(
  ok=0
  fail=0
  while [ -f "$probe_flag" ]; do
    for url in "$LB_API/health" "$LB_WEB/"; do
      if curl -fs -o /dev/null -m 3 "$url"; then ok=$((ok + 1)); else fail=$((fail + 1)); echo "$(date +%T) 실패 $url" >&2; fi
    done
    sleep 0.3
  done
  echo "$ok $fail" >"$probe_log"
) &
probe_pid=$!

# lb upstream 에서 인스턴스를 빼고 넣는다 (nginx -s reload, 진행 중 요청은 옛 worker 가 끝낸다)
lbctl() { docker exec "$PROJECT-lb-1" /docker-entrypoint.d/osi/osi-upstreams.sh "$@"; }

roll() {
  local svc=$1 s=""
  echo "$svc 교체 $(date +%T): lb 에서 뺀다"
  lbctl drain "$svc"
  sleep 1
  dc up -d --no-deps --force-recreate "$svc"
  for _ in $(seq 1 90); do
    s=$(docker inspect -f '{{.State.Health.Status}}' "$PROJECT-$svc-1" 2>/dev/null || true)
    if [ "$s" = healthy ]; then
      lbctl undrain "$svc"
      echo "$svc healthy $(date +%T), lb 에 넣고 새 IP 를 찾을 때까지 ${SETTLE}초"
      sleep "$SETTLE"
      return 0
    fi
    sleep 2
  done
  # 빼 둔 채로 둔다: healthy 가 아닌 인스턴스로 요청을 보내지 않는다 (고친 뒤 lbctl undrain 또는 lb 재시작)
  echo "$svc 가 healthy 가 아니다 ($s) — lb 에서 뺀 채로 두고, 다음 인스턴스를 건드리지 않고 멈춘다" >&2
  return 1
}

status=0
{ roll server-1 && roll server-2 && roll web-1 && roll web-2; } || status=$?
rm -f "$probe_flag"
wait "$probe_pid" || true
read -r ok fail <"$probe_log"
rm -f "$probe_log"
echo "교체하는 동안 lb (API /health, 웹 /): 성공 $ok, 실패 $fail"
[ "$status" -eq 0 ] || exit "$status"
[ "$ok" -gt 0 ] || { echo "가용성을 측정하지 못했다" >&2; exit 1; }
[ "$fail" -eq 0 ] || { echo "교체하는 동안 실패한 요청이 있다" >&2; exit 1; }
