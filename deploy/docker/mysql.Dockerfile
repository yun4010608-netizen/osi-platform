# syntax=docker/dockerfile:1
# 로컬 compose 의 MySQL — 공식 mysql 8.4 LTS 이미지에서 쓰지 않는 부속을 뺀다. 서버 바이너리는 공식 것 그대로다.
# 빌드: docker build -f deploy/docker/mysql.Dockerfile -t osi-platform/mysql:8.4.13 deploy/docker
#
# 공식 이미지(8.0.46 · 8.4.11 · 8.4.13 모두)에 CRITICAL 이 둘 있고 고친 이미지가 없다 (2026-11-26 Trivy):
#   - /usr/local/bin/gosu: Go 1.24.6 빌드 (CVE-2025-68121 crypto/tls). 시작 스크립트가 root 일 때 mysql 로 바꾸는 데만 쓴다
#   - mysql-shell 의 Python certifi (GHSA-6q48-6c7w-9gw2). 서버·시작 스크립트·헬스체크는 mysqlsh 를 쓰지 않는다
# 처음부터 mysql(999)로 실행하면 시작 스크립트가 gosu 를 부르지 않는다 (docker-entrypoint.sh: id -u 가 0 일 때만).

# 8.0 은 2026-04-30 에 지원이 끝났다. 8.4 LTS 는 2032-04-30 까지 (endoflife.date/mysql). 8.0 에서 9.x 로 바로 올리는 것은
# 지원하지 않아 8.4 를 거친다. 8.4.13 은 2026-09-30 릴리스, 이 digest 는 2026-11-24 OS 패키지를 다시 빌드한 것이다
# (8.4.11 이미지보다 HIGH 91 → 33).
FROM mysql:8.4.13@sha256:8c233bad33d520a7aae1c1e619c3a9775f4a1ba2d463d692fada04ec7f40be00
# sqlite-libs 3.34.1-11.el9_8 → 3.34.1-12.el9_9: HIGH 9개 (CVE-2026-119371 등, 2026-12-01 Trivy), libzstd·zstd 1.5.5-1.el9 →
# 1.5.5-1.el9_9.1: HIGH (CVE-2026-124851, 2026-12-11 Trivy), openssl·openssl-libs 3.5.9 → 3.5.10: HIGH 13개 (CVE-2026-107493 등,
# 2026-12-13 Trivy). 공식 이미지는 아직 다시 빌드되지 않았다. rpm 이 쓰는 패키지라 지우지 못하고 이것만 올린다 (전체 업그레이드는
# MySQL 패키지까지 바꿀 수 있다)
RUN microdnf remove -y mysql-shell \
    && microdnf update -y sqlite-libs libzstd zstd openssl openssl-libs \
    && microdnf clean all \
    && rm -f /usr/local/bin/gosu
USER mysql
