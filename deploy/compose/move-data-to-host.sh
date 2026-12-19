#!/usr/bin/env bash
# named volume(mysql-data)과 컨테이너 안에만 있던 Redis·RabbitMQ 데이터를 호스트 디렉터리(OSI_DATA_DIR)로 옮긴다.
# 예전 compose(named volume)로 띄운 설치본에서 돌린다. 이 저장소의 지금 compose 파일로 옮겨 띄운다.
#
#   deploy/compose/move-data-to-host.sh
#
# 환경 변수: OSI_DATA_DIR (기본 ~/.local/share/osi-platform), OSI_COMPOSE_EXTRA (예: docker-compose.aws.yml),
#            OSI_PROJECT (기본 osi-platform, 시험용 프로젝트에 돌릴 때)
#
# 서버는 내리지 않는다. 저장소를 하나씩 짧게 멈춘다:
#   MySQL    새 인스턴스(lower_case_table_names=1)를 지금 DB 의 복제본으로 따라오게 해 둔다 → 옛 MySQL 을 내린다 →
#            복제가 끝까지 따라왔는지, 옛 볼륨과 새 데이터의 테이블 체크섬이 같은지 확인 → 새 설정으로 띄운다.
#            그 전에 실패하면 새 것을 버리고 옛 MySQL 을 다시 켠다 (옛 컨테이너·볼륨을 그대로 두었으므로).
#   Redis    옛 Redis 가 내려가며 남긴 스냅샷을 AOF 로 옮겨 띄운다 (폐기한 토큰 목록을 잃지 않는다).
#   RabbitMQ 대기 메시지가 0 일 때만 새 노드(고정 호스트 이름)로 바꾼다. exchange·큐는 서버가 다시 선언한다.
#
# 다시 돌려도 된다: 이미 호스트 디렉터리를 쓰는 저장소는 건너뛰고, 셋 다 끝났으면 아무것도 하지 않는다.
# 중간에 실패했으면 이 스크립트가 만들다 만 디렉터리(진행 표시 .<이름>-move-in-progress 가 있는 것)만 비우고 다시 한다.
# 진행 중인 Run(pending·queued·running·applying)이 있으면 MySQL 을 옮기지 않는다.
# 옛 named volume 은 지우지 않는다. 확인이 끝나면 직접 지운다: docker volume rm <프로젝트>_mysql-data
set -euo pipefail
cd "$(dirname "$0")"

PROJECT=${OSI_PROJECT:-osi-platform}
DATA=${OSI_DATA_DIR:-$HOME/.local/share/osi-platform}
files=(-f docker-compose.yml)
for f in ${OSI_COMPOSE_EXTRA:-}; do files+=(-f "$f"); done
dc() { docker compose -p "$PROJECT" "${files[@]}" --profile app "$@"; }

MYSQL=$PROJECT-mysql-1
REDIS=$PROJECT-redis-1
RABBIT=$PROJECT-rabbitmq-1
NET=${PROJECT}_default
OLD_VOLUME=${PROJECT}_mysql-data
NEXT=$PROJECT-mysql-next
OLD_CHECK=$PROJECT-mysql-old-check
REDIS_NEXT=$PROJECT-redis-next
work=$(mktemp -d)

log() { echo "[$(date +%T)] $*"; }
die() { echo "[$(date +%T)] 멈춤: $*" >&2; exit 1; }
# 컨테이너 안의 MYSQL_ROOT_PASSWORD 로 접속한다 (비밀번호를 명령줄·출력에 두지 않는다)
sql() { local c=$1; shift; docker exec "$c" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -N -uroot "$@"' sh "$@"; }
sql_import() { docker exec -i "$1" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot'; }
running() { [ "$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null)" = true ]; }
healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "$1" 2>/dev/null)" = healthy ]; }
wait_healthy() {
  for _ in $(seq 1 90); do healthy "$1" && return 0; sleep 2; done
  return 1
}
# 초기화용 임시 서버는 네트워크를 열지 않는다: TCP 로 붙으면 최종 서버가 뜬 것이다
wait_mysql_tcp() {
  for _ in $(seq 1 90); do
    docker exec "$1" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqladmin -h127.0.0.1 -uroot ping' >/dev/null 2>&1 && return 0
    sleep 2
  done
  return 1
}
# "volume <이름>" 또는 "bind <경로>"
mount_of() {
  docker inspect -f '{{range .Mounts}}{{if eq .Destination "'"$2"'"}}{{.Type}} {{if .Name}}{{.Name}}{{else}}{{.Source}}{{end}}{{end}}{{end}}' "$1" 2>/dev/null || true
}
moved() { [ "$(mount_of "$1" "$2")" = "bind $DATA/$3" ]; }
checksums() {
  local c=$1 tables
  tables=$(sql "$c" -e "SET SESSION group_concat_max_len = 1048576; SELECT GROUP_CONCAT(CONCAT('osi_platform.', table_name) ORDER BY table_name)
    FROM information_schema.tables WHERE table_schema='osi_platform' AND table_type='BASE TABLE'")
  sql "$c" -e "CHECKSUM TABLE $tables" | sort
}
queued_messages() { docker exec "$RABBIT" rabbitmqctl -q list_queues messages | awk '{s+=$1} END {print s+0}'; }
# 옮길 디렉터리를 준비한다. 비어 있지 않으면, 이 스크립트가 만들다 만 것(진행 표시)일 때만 비운다.
prepare_dir() {
  local name=$1 dir=$DATA/$1 marker=$DATA/.$1-move-in-progress
  mkdir -p "$dir"
  if [ -n "$(ls -A "$dir")" ]; then
    [ -f "$marker" ] || die "$dir 가 비어 있지 않다 (이 스크립트가 만든 것이 아니다). 확인한 뒤 비우고 다시 돌린다"
    log "$name: 지난번에 만들다 만 $dir 를 비우고 다시 한다"
    find "$dir" -mindepth 1 -delete
  fi
  touch "$marker"
}
done_dir() { rm -f "$DATA/.$1-move-in-progress"; }

mysql_done=false
redis_done=false
rabbit_done=false
if moved "$MYSQL" /var/lib/mysql mysql; then mysql_done=true; fi
if moved "$REDIS" /data redis; then redis_done=true; fi
if moved "$RABBIT" /var/lib/rabbitmq rabbitmq; then rabbit_done=true; fi
state() { if $1; then echo 끝남; else echo 할 일; fi; }
if $mysql_done && $redis_done && $rabbit_done; then
  log "이미 옮겼다 ($DATA). 할 일이 없다"
  exit 0
fi
log "옮길 곳: $DATA (MySQL $(state $mysql_done), Redis $(state $redis_done), RabbitMQ $(state $rabbit_done))"

# ---- MySQL ------------------------------------------------------------------------------------------
if ! $mysql_done; then
  [ "$(mount_of "$MYSQL" /var/lib/mysql)" = "volume $OLD_VOLUME" ] ||
    die "$MYSQL 이 named volume $OLD_VOLUME 도 $DATA/mysql 도 쓰지 않는다: '$(mount_of "$MYSQL" /var/lib/mysql)'"
  running "$MYSQL" || die "$MYSQL 이 돌고 있지 않다 (옮기기 전에 옛 MySQL 을 켠다: docker start $MYSQL)"
  active=$(sql "$MYSQL" -e "SELECT COUNT(*) FROM osi_platform.runs WHERE status IN ('pending','queued','running','applying')")
  [ "$active" = 0 ] || die "진행 중인 Run 이 $active 개 있다. 끝난 뒤 다시 돌린다"
  prepare_dir mysql

  # 복제본 준비 (서비스 영향 없음)
  PW_ENV=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$MYSQL" | grep '^MYSQL_ROOT_PASSWORD=')
  docker rm -f "$NEXT" "$OLD_CHECK" >/dev/null 2>&1 || true
  docker run -d --name "$NEXT" --network "$NET" -e "$PW_ENV" -v "$DATA/mysql:/var/lib/mysql" mysql:8.0 \
    --lower-case-table-names=1 --server-id=2 --skip-replica-start >/dev/null
  wait_mysql_tcp "$NEXT" || die "새 MySQL 이 뜨지 않는다 (docker logs $NEXT)"
  log "MySQL: 새 인스턴스 초기화 (lower_case_table_names=$(sql "$NEXT" -e 'SELECT @@lower_case_table_names'))"

  docker exec "$MYSQL" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysqldump -uroot --single-transaction --source-data=2 \
    --hex-blob --routines --triggers --events --set-gtid-purged=OFF --databases osi_platform' >"$work/dump.sql"
  read -r binfile binpos < <(sed -n -E "s/^-- CHANGE (MASTER|REPLICATION SOURCE) TO (MASTER|SOURCE)_LOG_FILE='([^']+)', (MASTER|SOURCE)_LOG_POS=([0-9]+);.*/\3 \5/p" "$work/dump.sql" | head -1)
  [ -n "${binpos:-}" ] || die "덤프에서 binlog 위치를 찾지 못했다 (binlog 가 꺼져 있나?)"
  sql_import "$NEXT" <"$work/dump.sql"
  log "MySQL: 덤프 $(wc -c <"$work/dump.sql" | tr -d ' ')바이트를 넣었다, 복제 시작 $binfile:$binpos"
  # 필터를 쓰지 않는다: replicate-do-db 는 문장 기반 DDL 을 기본 DB(USE)로 걸러, 다른 DB 를 지정한 문장을 놓친다
  sql "$NEXT" -e "CHANGE REPLICATION SOURCE TO SOURCE_HOST='mysql', SOURCE_PORT=3306, SOURCE_USER='root',
    SOURCE_PASSWORD='${PW_ENV#MYSQL_ROOT_PASSWORD=}', SOURCE_LOG_FILE='$binfile', SOURCE_LOG_POS=$binpos,
    GET_SOURCE_PUBLIC_KEY=1; START REPLICA;"
  replica() {
    docker exec "$NEXT" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot -e "SHOW REPLICA STATUS\\G"' |
      awk -F': ' -v k="$1" '$1 ~ "^ *"k"$" {print $2}'
  }
  for _ in $(seq 1 60); do
    [ "$(replica Replica_SQL_Running)" = Yes ] && [ "$(replica Seconds_Behind_Source)" = 0 ] && break
    sleep 1
  done
  [ "$(replica Replica_SQL_Running)" = Yes ] || die "복제가 돌지 않는다: $(replica Last_SQL_Error) $(replica Last_IO_Error)"
  log "MySQL: 복제가 따라왔다"

  # 전환 (DB 가 멈추는 구간). 여기서 실패하면 새 것을 버리고 옛 MySQL 을 다시 켠다.
  rollback_mysql() {
    echo "[$(date +%T)] 되돌린다: 옛 MySQL 을 다시 켠다" >&2
    # 옛 볼륨을 쓰는 대조용 서버는 깨끗이 내린 뒤 옛 MySQL 을 켠다 (한 볼륨에 mysqld 둘이 뜨지 않게)
    docker stop -t 120 "$OLD_CHECK" >/dev/null 2>&1 || true
    docker rm -f "$NEXT" "$OLD_CHECK" >/dev/null 2>&1 || true
    docker start "$MYSQL" >/dev/null 2>&1 || echo "옛 MySQL 을 켜지 못했다: docker start $MYSQL" >&2
  }
  trap rollback_mysql EXIT
  t0=$(date +%s)
  log "MySQL: 옛 MySQL 을 내린다"
  docker stop -t 120 "$MYSQL" >/dev/null
  # 소스가 내려가면 IO 스레드는 재접속을 시도한다. 받은 relay log 를 SQL 스레드가 다 적용했는지 본다.
  for _ in $(seq 1 60); do
    [ "$(replica Read_Source_Log_Pos)" = "$(replica Exec_Source_Log_Pos)" ] &&
      [ "$(replica Relay_Source_Log_File)" = "$(replica Source_Log_File)" ] && break
    sleep 1
  done
  sql "$NEXT" -e "STOP REPLICA; RESET REPLICA ALL;"
  checksums "$NEXT" >"$work/next.sum"
  # 옛 볼륨을 네트워크 없이 따로 띄워 마지막 상태와 대조한다
  docker run -d --name "$OLD_CHECK" --network none -e "$PW_ENV" -v "$OLD_VOLUME:/var/lib/mysql" mysql:8.0 >/dev/null
  wait_mysql_tcp "$OLD_CHECK" || die "대조용으로 옛 볼륨을 띄우지 못했다"
  checksums "$OLD_CHECK" >"$work/old.sum"
  docker stop -t 120 "$OLD_CHECK" >/dev/null && docker rm "$OLD_CHECK" >/dev/null
  if ! diff -q "$work/old.sum" "$work/next.sum" >/dev/null; then
    diff "$work/old.sum" "$work/next.sum" >&2 || true
    die "체크섬이 다르다 (다시 돌리면 $DATA/mysql 을 비우고 처음부터 한다)"
  fi
  log "MySQL: 체크섬 같음 ($(wc -l <"$work/old.sum" | tr -d ' ')개 테이블)"
  docker stop -t 120 "$NEXT" >/dev/null && docker rm "$NEXT" >/dev/null
  # 여기부터는 compose 가 옛 컨테이너를 지우고 새 설정으로 만든다 (옛 볼륨은 남는다)
  trap - EXIT
  dc up -d --no-deps mysql
  wait_healthy "$MYSQL" || die "새 설정의 MySQL 이 healthy 가 아니다 (docker logs $MYSQL). 옛 볼륨 $OLD_VOLUME 은 그대로다"
  done_dir mysql
  log "MySQL: 끝 — DB 가 멈춘 시간 $(($(date +%s) - t0))초"
fi

# ---- Redis ------------------------------------------------------------------------------------------
if ! $redis_done; then
  docker inspect "$REDIS" >/dev/null 2>&1 || die "$REDIS 컨테이너가 없어 스냅샷을 가져올 수 없다"
  prepare_dir redis
  before=-
  if running "$REDIS"; then before=$(docker exec "$REDIS" redis-cli dbsize); fi
  t0=$(date +%s)
  docker stop -t 30 "$REDIS" >/dev/null   # 종료할 때 스냅샷(dump.rdb)을 남긴다
  docker cp "$REDIS:/data/dump.rdb" "$DATA/redis/dump.rdb"
  # appendonly yes 로 바로 띄우면 AOF 가 없어 스냅샷을 읽지 않는다: 스냅샷으로 띄운 뒤 AOF 를 켜서 지금 데이터로 만든다
  docker rm -f "$REDIS_NEXT" >/dev/null 2>&1 || true
  # compose 의 redis 이미지(Valkey)로 띄운다. 옛 Redis 7.4 스냅샷(RDB 형식 12)을 읽으려면 relaxed 가 필요하다
  image=$(dc config --format json | python3 -c "import json,sys; print(json.load(sys.stdin)['services']['redis']['image'])")
  docker run -d --name "$REDIS_NEXT" -v "$DATA/redis:/data" "$image" valkey-server --appendonly no --rdb-version-check relaxed >/dev/null
  for _ in $(seq 1 30); do docker exec "$REDIS_NEXT" redis-cli ping >/dev/null 2>&1 && break; sleep 1; done
  loaded=$(docker exec "$REDIS_NEXT" redis-cli dbsize)
  docker exec "$REDIS_NEXT" redis-cli CONFIG SET appendonly yes >/dev/null
  for _ in $(seq 1 30); do
    [ -f "$DATA/redis/appendonlydir/appendonly.aof.manifest" ] &&
      docker exec "$REDIS_NEXT" redis-cli info persistence | tr -d '\r' | grep -q '^aof_rewrite_in_progress:0' && break
    sleep 1
  done
  [ -f "$DATA/redis/appendonlydir/appendonly.aof.manifest" ] || die "Redis AOF 를 만들지 못했다 (옛 Redis: docker start $REDIS)"
  docker stop -t 30 "$REDIS_NEXT" >/dev/null && docker rm "$REDIS_NEXT" >/dev/null
  dc up -d --no-deps redis
  wait_healthy "$REDIS" || die "새 설정의 Redis 가 healthy 가 아니다"
  done_dir redis
  log "Redis: 끝 — 키 $before → 스냅샷 $loaded → $(docker exec "$REDIS" redis-cli dbsize), 멈춘 시간 $(($(date +%s) - t0))초"
fi

# ---- RabbitMQ ---------------------------------------------------------------------------------------
if ! $rabbit_done; then
  if running "$RABBIT"; then
    queued=$(queued_messages)
    [ "$queued" = 0 ] || die "RabbitMQ 에 대기 메시지가 $queued 개 있다. 처리된 뒤 다시 돌린다"
  fi
  prepare_dir rabbitmq
  t0=$(date +%s)
  dc up -d --no-deps rabbitmq
  wait_healthy "$RABBIT" || die "새 설정의 RabbitMQ 가 healthy 가 아니다"
  done_dir rabbitmq
  log "RabbitMQ: 끝 — 멈춘 시간 $(($(date +%s) - t0))초"
  consumers=0
  for _ in $(seq 1 60); do
    consumers=$(docker exec "$RABBIT" rabbitmqctl -q list_queues name consumers 2>/dev/null | awk '{s+=$2} END {print s+0}')
    [ "${consumers:-0}" -gt 0 ] && break
    sleep 2
  done
  log "RabbitMQ: 큐 $(docker exec "$RABBIT" rabbitmqctl -q list_queues name messages consumers 2>/dev/null | tr '\n' ' ')"
  [ "${consumers:-0}" -gt 0 ] || echo "경고: 아직 consumer 가 없다. 서버 로그의 RabbitMQ 재연결을 확인한다" >&2
fi

log "끝. 옛 볼륨 $OLD_VOLUME 은 남겨 두었다 (확인 뒤 docker volume rm $OLD_VOLUME)"
