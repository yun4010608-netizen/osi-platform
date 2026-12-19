# syntax=docker/dockerfile:1
# OSI Platform 서버 — gateway, auth, workspace, execution, state, lock, secret, migration 을 Go 바이너리 하나(osi)로.
# 빌드: docker build -f deploy/docker/server.Dockerfile -t osi-platform/server .
#
# 최종 이미지는 distroless static (CA 인증서·tzdata·passwd 만, 셸·패키지 관리자 없음)에 osi 와 opa 정적 바이너리 둘이다.

# 서버 (apps/server). 빌드 기계에서 대상 아키텍처로 교차 빌드한다 (cgo 없음).
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:523e75d7317f946a01ec5c2be132f9b54a7440a23c82cc1c05410652921e8001 AS gobuild
ARG TARGETARCH
WORKDIR /src
# 모듈은 go.mod·go.sum 이 바뀔 때만 다시 받는다 (go.sum 으로 체크섬 확인)
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/osi ./cmd/osi

# 정책 평가는 엔진 프로세스에서 `opa eval` 로 한다. 대상 아키텍처의 정적 바이너리를 받아 체크섬을 확인한다.
# 버전을 올리면 아래 체크섬과 CI parity 작업(.gitea/workflows/ci.yml)의 판·체크섬도 바꾼다
# (openpolicyagent.org 의 .sha256 과 GitHub 릴리스 자산 digest 가 같은지 확인한 값).
# 새 릴리스는 2주 지난 것을 쓰되, 쓰던 버전의 보안 패치 릴리스는 바로 올린다.
# 1.23.3 (2026-12-16, 보안 패치라 바로): Go 1.27.5·golang.org/x/net v0.64.0 빌드(1.22.4 의 Go 1.27.4·x/net v0.60.0 에 걸린
# HIGH 8건, 2026-12-17 Trivy), OPA 자체 수정 GHSA-3286-9922-cjp3(공유 빈 집합 변경으로 다른 판정이 바뀜)·GHSA-5g9p-48c5-fv9h
# (값의 역슬래시로 규칙 색인이 glob.match 규칙을 건너뜀). 1.23.0 의 깨지는 변경(번들 루트·MySQL 대상 compile)은 쓰지 않는다.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:523e75d7317f946a01ec5c2be132f9b54a7440a23c82cc1c05410652921e8001 AS opa
ARG TARGETARCH
ARG OPA_VERSION=1.23.3
ARG OPA_SHA256_AMD64=eb9f15fa31dcef64b0becae753dbd3e27ec6fe7641748614d4ea7903af50bd1c
ARG OPA_SHA256_ARM64=74ebcc877967025eefbf609436ae620470ddb6a504547d577b717c5610fc85c5
RUN arch="${TARGETARCH:-amd64}" \
    && case "$arch" in \
         amd64) sum="$OPA_SHA256_AMD64" ;; \
         arm64) sum="$OPA_SHA256_ARM64" ;; \
         *) echo "지원하지 않는 아키텍처: $arch" >&2; exit 1 ;; \
       esac \
    && mkdir /out \
    && curl -fsSL -o /out/opa "https://openpolicyagent.org/downloads/v${OPA_VERSION}/opa_linux_${arch}_static" \
    && echo "${sum}  /out/opa" | sha256sum -c - \
    && chmod 755 /out/opa

# git 은 넣지 않는다: 저장소는 Run 마다 따로 띄우는 clone 컨테이너가 받는다. OpenTofu 도 Run 이미지가 돌린다.
# 보안 패치는 기본 이미지 digest 를 올려 받는다 (패키지 관리자가 없다).
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=gobuild /out/osi /usr/local/bin/osi
COPY --from=opa /out/opa /usr/local/bin/opa
ENV OSI_HOST=0.0.0.0 \
    TMPDIR=/tmp
# Helm·k8s 매니페스트가 runAsUser 10001 로 돌린다 (compose 는 docker 소켓 때문에 root). 쓰는 곳은 /tmp 뿐이다.
USER 10001:10001
EXPOSE 8000
# 루트 파일시스템을 읽기 전용으로 둘 때는 /tmp 만 쓰기 가능하게 마운트한다.
# 관리 명령: osi db upgrade|current|redact-plans, gen-secrets, admin create, healthcheck
CMD ["/usr/local/bin/osi", "serve"]
