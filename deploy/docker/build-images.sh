#!/usr/bin/env bash
# 서버·웹 이미지를 빌드해 자기 레지스트리 이름으로 태그한다 (이 프로젝트는 공개 이미지를 배포하지 않는다).
# Builds the server and web images and tags them for your own registry (no public images are published).
#
#   deploy/docker/build-images.sh <registry>/<prefix> <tag> [--push] [--platform linux/amd64]
#   예: deploy/docker/build-images.sh 111122223333.dkr.ecr.ap-northeast-2.amazonaws.com/osi-platform v0.0.0-beta --push
#
# 웹 이미지는 API 를 같은 호스트의 /api 로 부른다 (Helm Ingress 가 /api 를 서버로 보낸다).
# --push 는 docker login 이 된 레지스트리에만 올린다. Helm values: image.server.repository=<registry>/<prefix>/server
set -euo pipefail
cd "$(dirname "$0")/../.."

[ $# -ge 2 ] || { sed -n '2,9p' "$0" >&2; exit 2; }
repo=$1
tag=$2
shift 2
push=false
platform=()
while [ $# -gt 0 ]; do
  case "$1" in
    --push) push=true ;;
    --platform) platform=(--platform "$2"); shift ;;
    *) echo "모르는 인자: $1" >&2; exit 2 ;;
  esac
  shift
done

server="$repo/server:$tag"
web="$repo/web:$tag"
# 웹 이미지의 보안 패치 단계는 날마다 다시 돈다 (web.Dockerfile 의 SECURITY_UPDATES). 서버는 distroless digest 로 받는다
updates=(--pull --build-arg "SECURITY_UPDATES=$(date -u +%F)")
docker build "${platform[@]}" --pull -f deploy/docker/server.Dockerfile -t "$server" .
docker build "${platform[@]}" "${updates[@]}" -f deploy/docker/web.Dockerfile --build-arg VITE_API_BASE_URL=/api -t "$web" apps/web
echo "빌드: $server, $web"
if $push; then
  docker push "$server"
  docker push "$web"
fi
