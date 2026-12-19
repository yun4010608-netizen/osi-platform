# syntax=docker/dockerfile:1
# OSI Platform 웹 — Vite 빌드 결과를 비특권 nginx 로 서빙한다.
# 빌드: docker build -f deploy/docker/web.Dockerfile --build-arg VITE_API_BASE_URL=/api -t osi-platform/web apps/web

FROM node:20-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# API 주소는 빌드 시점에 정해진다. 같은 도메인 아래 /api 로 두는 것을 권장한다.
ARG VITE_API_BASE_URL=/api
ENV VITE_API_BASE_URL=${VITE_API_BASE_URL}
RUN npm run build

# 기본 이미지는 버전과 digest 로 고정한다 (예전 1.27 은 지원이 끝나 보안 패치가 멈춘 이미지였다).
FROM nginxinc/nginx-unprivileged:1.30.6-alpine3.24@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03
# 기본 이미지 이후 나온 Alpine 보안 패치를 반영한다 (서명된 Alpine 저장소).
# SECURITY_UPDATES 값이 바뀌면 이 단계를 다시 돈다. 값이 같으면 빌드 캐시가 예전에 받은 패키지를 그대로 쓴다
# (2026-10-26 고친 curl 이 저장소에 있는데도 캐시의 옛 curl 로 Trivy 가 실패했다). CI·배포는 날짜를 넘긴다.
USER root
ARG SECURITY_UPDATES=
# nginx 는 nginx.org 저장소 패키지라 apk upgrade 로는 오르지 않는다. 기준 이미지에 든 nginx 서명 키로 검증해 받는다
# (nginx-unprivileged 이미지가 2026-10-19 이후 나오지 않아 1.30.7·1.30.8 보안 수정을 여기서 받는다).
# 고친 설정(pid·임시 파일 /tmp)은 apk 가 덮어쓰지 않고 .apk-new 로 남긴다.
# 저장소에 닿지 못하면 add 는 경고만 내고 성공하지만 upgrade 는 실패한다 (2026-12-04 CI 에서 nginx.org DNS 실패로
# 1.30.6 이 남아 Trivy 가 CRITICAL 4개로 막았다). 그래서 add 는 기준 이미지의 판 고정(world 의 nginx=1.30.6-r1)만 풀고,
# nginx 저장소를 붙인 upgrade 가 nginx 까지 올리거나 빌드를 실패시킨다.
RUN NGINX_REPO="https://nginx.org/packages/alpine/v$(cut -d. -f1,2 /etc/alpine-release)/main" \
    && apk add --no-cache --upgrade -X "$NGINX_REPO" \
       nginx nginx-module-geoip nginx-module-image-filter nginx-module-njs nginx-module-xslt \
    && apk upgrade --no-cache -X "$NGINX_REPO" \
    && rm -f /etc/nginx/*.apk-new /etc/nginx/conf.d/*.apk-new
COPY --from=build /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
# 비특권 사용자 nginx(101)로 실행한다.
USER 101
EXPOSE 3000
