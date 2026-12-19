# 도구 선택과 근거

각 도구를 왜 쓰는지, 다른 후보가 무엇이었는지를 **기록이 있는 것만** 적는다. 근거 칸은 이 저장소의 PR·문서·코드나
공식 자료다. 고를 때의 비교가 남아 있지 않은 도구는 「결정 기록 없음」으로 두고, 지금 확인할 수 있는 사실만 적는다
(이유를 나중에 지어 붙이지 않는다). PR 번호는 비공개 개발 저장소의 것이다.

## 실행·상태·권한

| 영역 | 쓰는 것 | 다른 후보 | 고른 이유 | 근거 |
|---|---|---|---|---|
| 인프라 코드 실행 | OpenTofu 1.10 이상 | Terraform 바이너리 | Terraform(1.6+)의 BSL Additional Use Grant 는 "hosted or embedded basis in order to compete with IBM Corp.'s paid version(s)" 를 막는다. OpenTofu 는 MPL-2.0. 1.10 이상만 받는 것은 S3 자체 잠금(`use_lockfile`)을 쓰기 위해서 | [licenses.md](licenses.md), [hashicorp/terraform LICENSE](https://github.com/hashicorp/terraform/blob/main/LICENSE), [OpenTofu v1.10.0 릴리스 노트](https://github.com/opentofu/opentofu/releases/tag/v1.10.0) "Native S3 Locking", #36 |
| Run 의 상태 잠금 | S3 잠금 객체 (`<key>.tflock`) | A. DynamoDB 테이블을 나눈다 / DynamoDB 그대로 | 문제는 테이블이 아니라 Run 이 쓰는 역할의 범위였다. A 는 Run 이 여전히 두 테이블에 닿아 범위 문제를 못 푼다. S3 잠금이면 Run 에 DynamoDB 권한이 필요 없다 | [state-lock-access.md](state-lock-access.md) 「선택지」「권장」, #34 #35 |
| Run 의 클라우드 권한 | 플랫폼이 서명한 OIDC 토큰 → STS `AssumeRoleWithWebIdentity` → Hub → 계정 역할. Run 마다 세션 태그(`osi-state-key`) | 노드 역할(인스턴스 메타데이터) | Run Pod 는 사용자 코드를 돌리므로 노드 메타데이터(169.254.169.254)를 NetworkPolicy 로 막는다. 세션 태그는 transitive 라 체이닝 중 바꿀 수 없고(실제 STS 에서 `InvalidParameterValue`), 정책이 자기 상태 키만 허용한다 | `deploy/k8s/base/network-policies.yaml`, [state-lock-access.md](state-lock-access.md), #35 |
| 실행 런타임 | Kubernetes Job (운영), Docker (로컬) | — | 운영 점검이 `EXEC_RUNTIME_MODE≠k8s` 면 시작을 막는다. 로컬 Docker 런타임은 docker 소켓이 필요해 호스트 root 와 같은 권한이라 운영에서 쓰지 않는다 | [environments.md](environments.md), `deploy/compose/docker-compose.yml` 주석, #4 #27 |
| 정책 엔진 | OPA(Rego) 1.23.3, 제한 capabilities | — | OPA 를 고른 비교는 결정 기록 없음. 버전: OPA 0.68.0(Go 1.22 빌드) 바이너리에서 취약점 45건 → 1.21. 샌드박스: 정책이 `http.send` 로 서버 안 토큰 발급기를, `opa.runtime()` 으로 환경변수를 읽을 수 있었다(실제 서버 컨테이너에서 확인) | #2 #39 |

## 서버

| 영역 | 쓰는 것 | 다른 후보 | 고른 이유 | 근거 |
|---|---|---|---|---|
| 언어·웹 프레임워크 | Go 1.27 (보안 패치 1.27.5), 표준 `net/http` | 라우터 chi·gorilla/mux·echo·gin | 언어는 사용자 결정(2026-10-28). 버전: Go 는 두 메이저 뒤까지 지원해 1.27 이 가장 길다. `net/http` 는 Go 1.22 부터 메서드·경로 와일드카드 라우팅을 표준으로 해서 라우터 모듈을 넣지 않았다. echo·gin 은 비교한 프로젝트(Atlantis·OTF·Gitea·OpenTofu·Argo CD·Grafana) 중 쓰는 곳이 없다 | [Go 라우팅](https://go.dev/blog/routing-enhancements), [Go 릴리스](https://go.dev/doc/devel/release) |
| DB | MySQL 8.4 LTS (로컬은 공식 이미지에서 gosu·MySQL Shell 을 뺀 이미지) | MySQL 8.0 (2026-11 까지 쓰던 것) | DB 종류는 결정 기록 없음. 8.0 은 2026-04-30 지원 종료, LTS 는 건너뛸 수 없어 8.4. 공식 이미지의 CRITICAL 2건(gosu 의 Go, MySQL Shell 의 certifi)은 고친 이미지가 없고 둘 다 쓰지 않아 뺀다. 운영 설계는 RDS/Aurora MySQL, TLS `verify_identity` 기본 | [environments.md](environments.md), #4, [database-migrations.md](database-migrations.md) 「MySQL 8.0 → 8.4」, [endoflife.date/mysql](https://endoflife.date/mysql) |
| 스키마 변경 | 버전 마이그레이션 `osi db upgrade` (MySQL `GET_LOCK` 으로 한 번에 하나) | 서비스가 시작할 때 `create_all`·`ALTER TABLE` | 롤링 배포 중 옛 인스턴스와 스키마 변경이 부딪혔고, 같은 테이블을 서비스끼리 다르게 고쳤다 | [database-migrations.md](database-migrations.md), #3 |
| 인스턴스 사이 공유 상태 | Redis 프로토콜 (생존 신호·잠금·진행 표시). 로컬·kind 는 Valkey 9.1 | Redis 7.4 | 서버 여러 대가 끊긴 Run·남은 잠금을 서로 정리하려면 공유 생존 신호가 필요하다. 다른 저장소와 비교한 기록은 없다. 로컬은 Redis 7.4 를 쓰다가 Valkey 로 바꿨다: Redis 7.4 는 "RSALv2 or SSPLv1" ([redis.io/legal/licenses](https://redis.io/legal/licenses/)), Valkey 는 BSD-3-Clause ([COPYING](https://github.com/valkey-io/valkey/blob/9.1.2/COPYING)). 운영은 ElastiCache, `rediss://` 필수 | #1 #38, [environments.md](environments.md) |
| Run 큐 | RabbitMQ | — | 결정 기록 없음. 운영 설계는 Amazon MQ, TLS 필수 | #20, [environments.md](environments.md) |
| 이전 도구 작업 저장 | MySQL `migration_jobs` | DynamoDB (예전 방식, `JOB_STORE=dynamodb` 로 남김) | 이 서비스만 AWS 설정을 받지 못해 시작할 때마다 실패했고, 다른 공유 상태와 같은 곳에 두면 된다 | #20 |
| 비밀번호 해시 | bcrypt (`golang.org/x/crypto/bcrypt`) | — | `$2a$`·`$2b$` 해시를 그대로 검증해 다시 해시할 필요가 없다. 72바이트를 넘는 비밀번호는 거부되므로 앞 72바이트로 잘라서 해시한다 | [bcrypt.go](https://github.com/golang/crypto/blob/v0.58.0/bcrypt/bcrypt.go), #22 |
| JWT | golang-jwt/jwt v5 (HS256 접근 토큰, RS256 Run OIDC 토큰) | lestrrat-go/jwx v3, go-jose v4 | Argo CD·Gitea·Atlantis 가 쓴다. JWKS 는 표준 라이브러리로 직접 만든다 | [golang-jwt/jwt](https://github.com/golang-jwt/jwt) |
| 2단계 인증 QR | 브라우저 안에서 그린다 | 외부 QR 서비스(api.qrserver.com) | 외부 서비스로 그리면 TOTP 시크릿이 밖으로 나간다 | #6 |
| 서명 URL | HMAC-SHA256 (128비트, 용도 구분) | — | plan 로그가 Run id 만 알면 읽혔다 | #23 |
| Go 모듈 검사 | govulncheck(취약점), go-licenses(라이선스) | Trivy (go.mod 기준) | 바이너리에 실제로 링크된 모듈만 본다. Trivy 는 go.mod 에 적힌 것을 본다 | CI `go` 작업, [trivy Go](https://trivy.dev/latest/docs/coverage/language/golang/) |

## 웹

| 영역 | 쓰는 것 | 다른 후보 | 고른 이유 | 근거 |
|---|---|---|---|---|
| UI | React, TypeScript, Vite | — | 결정 기록 없음 | — |
| Node 버전 | 20 (`.nvmrc`) | 26 | Node 26 의 실험 기능 `localStorage` 가 jsdom 을 가려 테스트 2개가 실패했다 | `apps/web/.nvmrc`, 비공개 개발 기록 |
| 정적 파일 서버 | nginx-unprivileged 1.30.6-alpine3.24 (digest 고정) + 빌드 때 nginx.org 서명 저장소에서 nginx 1.30 보안 패치 (2026-11-26: 1.30.8) | nginx-unprivileged 1.27 / alpine 3.21 | 1.27·alpine 3.21 은 지원이 끝나 취약점 41건. 비root 로 돌아 Pod Security restricted 를 지킨다 | #2 |
| 공개 문서 사이트 | Docusaurus 3.10.2 (`apps/docs`), 로컬 검색 `@easyops-cn/docusaurus-search-local` 0.55.3 | VitePress 1.6.4, Astro Starlight 0.42.7 | 사용자가 골랐다(2026-10-24). 화면 구성은 상단 탭 넷(시작하기·가이드·참조·설계 근거)에 탭마다 왼쪽 목록이다. 언어는 한국어가 원본이고, 번역 없는 영어 페이지는 한국어 원본을 보이며 그렇다고 알린다. Docusaurus 는 번역 없는 문서를 원본으로 채우는 것을 이 저장소 빌드로 확인했다(공식 문서에서는 찾지 못함). VitePress 는 이 처리가 없어 Atlantis 가 직접 만들었다(PR #6767). Starlight 는 이 처리가 공식 기능이지만 상단 탭은 컴포넌트 교체나 제3자 플러그인이 필요하다. 셋 다 MIT. 취약한 하위 의존성(serialize-javascript 6.0.2, tinypool 1.1.1)은 `overrides` 로 고친 판을 쓴다 | [Docusaurus i18n](https://docusaurus.io/docs/i18n/introduction), [VitePress 사이드바](https://vitepress.dev/reference/default-theme-sidebar), [Starlight i18n](https://starlight.astro.build/guides/i18n/), [Atlantis #6767](https://github.com/runatlantis/atlantis/pull/6767), `apps/docs/package.json` |

## 배포·검사

| 영역 | 쓰는 것 | 다른 후보 | 고른 이유 | 근거 |
|---|---|---|---|---|
| 로컬 실행 | Docker Compose: 서버 2대·웹 2대 + nginx lb | 서버·웹 1대 | 운영처럼 여러 인스턴스로 확인한다. 한 대씩 교체해도 서비스가 이어진다 (교체할 인스턴스를 lb 에서 먼저 뺀다) | [README.ko.md](../README.ko.md) 「로컬 실행」, #47 #49 |
| 쿠버네티스 배포 | Helm 차트 (최소 1.34) + kustomize 오버레이 | — | 가져다 쓰는 사람이 자기 클러스터에 `helm install` 한다. kustomize 오버레이는 EKS 설계와 kind 검증용으로 남긴다 (Deployment·Job·PDB·Role·NetworkPolicy 는 두 출력이 필드 단위로 같다) | [deploy/helm/osi-platform](../deploy/helm/osi-platform/README.md), [deployment-k8s.md](deployment-k8s.md) |
| 매니페스트 검사 | kubeconform `-strict` + `helm lint --strict` | helm lint 만 | strict 검사가 라벨 키 중복(`app.kubernetes.io/instance` 두 번)을 잡았다 | CI `helm` 작업 |
| 취약점·비밀값·설정·라이선스 검사 | Trivy 0.75.0 (digest 고정) | — | lock 파일·비밀값·Dockerfile·Helm·이미지·라이선스를 한 도구로. 다른 스캐너와 비교한 기록은 없다 | #2, CI `scan`·`images` |
| 로컬 AWS | moto 5.0 | — | 결정 기록 없음. 한계: moto STS 는 토큰을 검증하지 않아 OIDC 문제가 로컬에서 드러나지 않았다 → 실제 AWS 모드를 따로 둠 | [environments.md](environments.md) |
| 문서 사이트 배포 | GitHub Pages, 브랜치 배포(공개 저장소 `gh-pages`). 릴리스 때 공개본의 docs 로 빌드·금지 패턴 검사 뒤 커밋 하나로 올린다 | 공개 저장소의 Pages 워크플로(Actions), 다른 정적 호스팅 | 사용자가 골랐다(2026-10-25). 공개 저장소의 Actions 는 Trivy 만 돈다는 결정을 지키고, 문서가 공개된 릴리스 버전과 같게 하려고. GitHub 는 브랜치를 푸시하면 사이트를 배포하고("You can publish your site when changes are pushed to a specific branch"), 그 배포도 GitHub 의 Actions 실행으로 돈다("Your GitHub Pages site will always be deployed with a GitHub Actions workflow run") — 저장소에 워크플로를 두지는 않는다. 다른 정적 호스팅은 비교하지 않았다(결정 기록 없음) | [GitHub: Configuring a publishing source](https://docs.github.com/en/pages/getting-started-with-github-pages/configuring-a-publishing-source-for-your-github-pages-site), `.gitea/workflows/release.yml` (비공개) |
| CI (개발) | Gitea Actions 1.27.3 + 러너 4.1.0 (컨테이너 잡은 compose 의 러너, 배포 잡은 이 Mac 의 러너), 외부 액션은 커밋 SHA 고정 | GitHub Actions(처음 쓰던 것), IDP 의 GitLab CI | 2026-10-24 GitHub Actions 잡이 "The job was not started because recent account payments have failed or your spending limit needs to be increased." 로 시작되지 않았고, 사용자가 Gitea 로 옮기기로 했다. Gitea 는 `.github/workflows` 형식을 거의 그대로 돌린다(기본 `WORKFLOW_DIRS = .gitea/workflows,.github/workflows`). GitLab CI 는 워크플로를 다시 써야 하고 IDP 와 섞인다 | `.gitea/workflows/ci.yml` (비공개), [Gitea app.example.ini](https://raw.githubusercontent.com/go-gitea/gitea/main/custom/conf/app.example.ini), [Gitea Actions 비교](https://docs.gitea.com/usage/actions/comparison) |
| CI (공개 저장소) | GitHub Actions 로 Trivy 만 | 전체 CI | 사용자가 정했다(2026-10-24). 공개 저장소의 GitHub 호스티드 runner 는 무료다("GitHub Actions usage is free for self-hosted runners and for public repositories that use standard GitHub-hosted runners") | `.github/workflows/trivy.yml`, [GitHub Actions billing](https://docs.github.com/en/billing/concepts/product-billing/github-actions) |
| 공개 릴리스 | 개발 저장소(비공개)의 `release-v*` 태그 → 공개 저장소에 그 시점 트리를 커밋 하나로 | 개발 기록 전체를 공개 | 개발 기록에는 개인 인프라의 계정 번호·운영 메모가 있다. 공개본은 빼는 파일 목록·금지 패턴·비밀값 검사를 통과해야 올라간다 | `.gitea/workflows/release.yml` (비공개) |
| 자기 인프라 배포 | 개발 CI 러너의 호스트 실행(label `osi-deploy`, 2026-10-24 까지는 GitHub self-hosted runner) | GitHub 호스티드 runner | 호스티드 runner 는 로컬 compose 에 닿지 않는다. GitHub 는 self-hosted runner 를 비공개 저장소에만 쓰라고 권한다(공개 저장소 포크 PR 이 runner 에서 코드를 돌릴 수 있다) → 공개 저장소에는 배포 워크플로가 없다 | [GitHub: Adding self-hosted runners](https://docs.github.com/en/actions/how-tos/manage-runners/self-hosted-runners/add-runners), [Secure use reference](https://docs.github.com/en/actions/reference/security/secure-use) |
| 프로젝트 라이선스 | Apache-2.0 | MPL-2.0, MIT, AGPL-3.0 | 의존성과 충돌이 없고(라이브러리·이미지 안 OS 패키지·그대로 쓰는 서비스 이미지까지 확인, [licenses.md](licenses.md)), 특허 허락 조항(3조 Grant of Patent License)이 있다. 비슷한 프로젝트: Apache-2.0 4개, MPL-2.0 4개(OpenTofu 포함), MIT 1개 | [LICENSE](../LICENSE), [comparison.md](comparison.md) |

## 버전 규칙

새 릴리스는 나온 지 2주 지난 것을 쓰고, 쓰던 버전의 보안 패치 릴리스는 바로 올린다. 바이너리·이미지는 두 출처의
SHA-256(또는 digest)이 같은지 확인한 값으로 고정한다 (`deploy/docker/server.Dockerfile`, CI `helm` 작업).
