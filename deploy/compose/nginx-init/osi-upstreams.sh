#!/bin/sh
# lb 의 upstream 목록(/etc/nginx/osi-upstreams/upstreams.conf, tmpfs)을 만든다.
#   nginx 이미지 entrypoint 가 시작할 때 인자 없이 부른다: 모두 켠다.
#   교체 절차(rolling-deploy.sh)가 docker exec 로 부른다:
#     /docker-entrypoint.d/osi/osi-upstreams.sh drain web-1     # web-1 로 새 요청을 보내지 않는다 (nginx -s reload)
#     /docker-entrypoint.d/osi/osi-upstreams.sh undrain web-1
# 교체 전에 빼 두는 이유: 재시도가 DNS 재조회(서버 목록 변경)를 가로지르면 nginx 는 남은 서버가 있어도
# "no live upstreams"(502)를 낸다 (ngx_http_upstream_round_robin.c: rrp->config != *peers->config 이면 busy).
# 빼 둔 인스턴스로는 요청이 가지 않으므로 그 인스턴스 때문에 재시도가 생기지 않는다.
# 여러 번 불러도 같다 (drain 두 번 = 한 번). lb 를 다시 만들면 tmpfs 라 모두 켠 상태로 돌아간다.
set -eu
dir=/etc/nginx/osi-upstreams
state=$dir/drained
mkdir -p "$dir"
touch "$state"
case "${1:-}" in
  drain) grep -qx "$2" "$state" || echo "$2" >>"$state" ;;
  undrain) { grep -vx "$2" "$state" || true; } >"$state.new" && mv "$state.new" "$state" ;;
  "") : >"$state" ;;
  *) echo "usage: $0 [drain|undrain <service>]" >&2; exit 2 ;;
esac

server() {
  flags="resolve max_fails=0"
  if grep -qx "$1" "$state"; then flags="$flags down"; fi
  echo "    server $1:$2 $flags;"
}
{
  echo "upstream osi_servers {"
  echo "    zone osi_servers 64k;"
  server server-1 8000
  server server-2 8000
  echo "}"
  echo "upstream osi_web {"
  echo "    zone osi_web 64k;"
  server web-1 3000
  server web-2 3000
  echo "}"
} >"$dir/upstreams.conf.new"
mv "$dir/upstreams.conf.new" "$dir/upstreams.conf"

# 시작할 때는 nginx 가 아직 돌지 않는다. drain·undrain 때만 설정을 확인하고 다시 읽는다 (진행 중 요청은 옛 worker 가 끝낸다).
if [ -n "${1:-}" ]; then
  nginx -t -q
  nginx -s reload
fi
