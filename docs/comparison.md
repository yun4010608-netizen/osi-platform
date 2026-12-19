# 공개된 OpenTofu 플랫폼과 비교

조사일 2026-10-22. 숫자(라이선스·GitHub 별·최근 릴리스)는 GitHub API(`gh api repos/<저장소>`, `…/releases/latest`)
값이고, 기능은 각 프로젝트의 README·공식 문서에 적힌 것만 옮겼다(링크). **「확인 못 함」은 기능이 없다는 뜻이 아니라
찾은 공식 자료에 없다는 뜻이다.** 상용 서비스(Terraform Cloud/HCP Terraform, Spacelift, env0, Scalr)는 소스가 공개되지 않아 뺐다.

## 한눈에

| 프로젝트 | 실행 방식 | 라이선스 | 언어 | GitHub 별 | 최근 릴리스 |
|---|---|---|---|---|---|
| [OTF](https://github.com/leg100/otf) | Terraform Enterprise 같은 원격 실행 서버 | MPL-2.0 | Go | 706 | v0.6.3 (2026-06-11) |
| [Terrakube](https://github.com/terrakube-io/terrakube) | 원격 실행 서버 (API·Executor·Registry·UI) | Apache-2.0 | Java | 975 | 2.33.3 (2026-10-21) |
| [Atlantis](https://github.com/runatlantis/atlantis) | PR 웹훅을 받아 plan/apply 하고 PR 에 댓글 | Apache-2.0 | Go | 9,331 | v0.48.2 (2026-10-21) |
| [Digger (OpenTaco)](https://github.com/diggerhq/digger) | 이미 쓰는 CI 안에서 실행 + 작은 오케스트레이터 | MIT | Go | 5,055 | v0.6.154 (2026-10-07) |
| [Stategraph](https://github.com/stategraph/stategraph) | PR 오케스트레이션 + 상태를 그래프 DB 로 (상용) | MPL-2.0 (저장소 코드) | OCaml | 1,313 | 20261021-1302-9f48b63 (2026-10-21) |
| [Burrito](https://github.com/padok-team/burrito) | 쿠버네티스 오퍼레이터 ("Argo CD for Terraform") | Apache-2.0 | Go | 759 | v0.14.1 (2026-09-29) |
| Tofu Controller (Flux 생태계, 예전 Weave TF-Controller) | Flux 컨트롤러 (GitOps) | Apache-2.0 | Go | 1,718 | v0.16.5 (2026-08-06) |
| [Terramate](https://github.com/terramate-io/terramate) | CI 위에서 스택을 나눠 돌리는 CLI (+ SaaS) | MPL-2.0 | Go | 3,639 | v0.17.3 (2026-09-08) |
| **OSI Platform** | 원격 실행 서버 | Apache-2.0 | Go·TypeScript | — | 첫 공개 전 |

- Stategraph: `terrateamio/terrateam` 저장소 주소가 `stategraph/stategraph` 로 넘어간다 (GitHub API 리다이렉트).
  README: "The open-source build runs Orchestration only, for up to 3 active users a month per GitHub or GitLab installation",
  "Stategraph Infrastructure as a Database is commercial software".
- Burrito README: "This project is still in a pre-release state, minor versions will introduce breaking changes until 1.0".

## 기능

OSI 와 같은 형태(원격 실행 서버)인 OTF·Terrakube 와, 가장 널리 쓰이는 Atlantis 를 자세히 본다.

| | OSI Platform | OTF | Terrakube | Atlantis |
|---|---|---|---|---|
| OpenTofu | OpenTofu 만 (Run 이미지 `ghcr.io/opentofu/opentofu`) | "full support for OpenTofu" [¹](https://docs.otf.ninja/) | "Terraform / OpenTofu workflow" [²](https://github.com/terrakube-io/terrakube) | `--default-tf-distribution` = `terraform`·`opentofu` [³](https://www.runatlantis.io/docs/server-configuration) |
| CLI 에서 원격 실행 (`cloud` 블록·TFE API) | TFE API 일부: `cloud` 블록·`remote` 백엔드로 init·state pull/push(잠금)·output, 조직·워크스페이스 조회 (`apps/server/internal/gateway/tfc.go`). CLI 원격 실행(plan·apply)은 아직 없다 — Run 은 웹 화면·VCS 로 | "Compatible with much of the Terraform Enterprise/Cloud API" [¹](https://docs.otf.ninja/) | "supports both `remote backend` and `cloud` block" [²](https://github.com/terrakube-io/terrakube) | PR 중심 — "listens for Terraform pull request events via webhooks" [⁴](https://github.com/runatlantis/atlantis) |
| 상태 저장 | S3 (Run 은 자기 상태 객체만 — 아래) | PostgreSQL [¹](https://docs.otf.ninja/) | 클라우드 스토리지 [⁵](https://docs.terrakube.io/getting-started/design-and-architecture) | 사용자 backend. "Atlantis has no external database" [⁶](https://www.runatlantis.io/docs/deployment) |
| 정책 코드 | OPA(Rego), mandatory·advisory, 네트워크·환경변수에 닿는 함수를 뺀 샌드박스 | 확인 못 함 (문서 목록·저장소 트리에 없음. `internal/workspace/policy.go` 는 팀 권한) | OPA 등을 확장으로 ("Custom Workflows") [²](https://github.com/terrakube-io/terrakube) | conftest(OPA) 정책 검사 [⁷](https://www.runatlantis.io/docs/policy-checking) |
| 클라우드 임시 자격 증명 | AWS 만: 플랫폼 OIDC → STS → Hub → 계정 역할. Run 마다 세션 태그로 상태 객체를 좁힌다 | AWS·GCP·Azure ("Only GCP support has been fully tested") [⁸](https://docs.otf.ninja/dynamic_credentials/) | AWS·Azure 문서 있음 [⁹](https://docs.terrakube.io/user-guide/workspaces/dynamic-provider-credentials) | 확인 못 함 |
| 서버 여러 대 | 전제: 생존 신호·남은 Run 정리·종료 전 드레인, compose 2대·k8s 2대 이상 | "Stateless: horizontally scale servers" [¹](https://docs.otf.ninja/) | 확인 못 함 (Redis 는 외부를 권장 [¹⁰](https://docs.terrakube.io/getting-started/deployment/external-redis)) | 공식 배포 예시는 `replicas: 1`, "Volume should not be shared by multiple nodes" [⁶](https://www.runatlantis.io/docs/deployment). 잠금 DB 는 boltdb(기본, 한 프로세스만) 또는 redis [³](https://www.runatlantis.io/docs/server-configuration) |
| 로그인 | 로컬(비밀번호+TOTP), Google OAuth, SAML | OIDC·GitHub·GitLab·IAP [¹](https://docs.otf.ninja/) | Dex (Azure AD·Cognito·GitHub·SAML 등) [²](https://github.com/terrakube-io/terrakube) | 확인 못 함 |
| VCS | GitHub (GitHub App) | GitHub App, Forgejo 등 [¹](https://docs.otf.ninja/) | GitHub·GitLab·Bitbucket·Azure DevOps [²](https://github.com/terrakube-io/terrakube) | GitHub·GitLab·Gitea·Bitbucket·Azure DevOps [¹¹](https://www.runatlantis.io/docs/access-credentials) |
| 모듈 레지스트리 | 없음 | 있음 [¹](https://docs.otf.ninja/) | 있음 (모듈·provider) [²](https://github.com/terrakube-io/terrakube) | 확인 못 함 |
| 드리프트 감지 | Plan 마다 보여 준다 (plan JSON `resource_drift`). 예약 감지는 없음 | 확인 못 함 | 확인 못 함 | 확인 못 함 |
| 배포 | Docker Compose, Helm 차트, kustomize | Docker 이미지·Compose, Helm [¹³](https://github.com/leg100/otf/blob/master/docs/docs/install.md) | Helm, Docker Compose [²](https://github.com/terrakube-io/terrakube) | Kubernetes 매니페스트 등 [⁶](https://www.runatlantis.io/docs/deployment) |

다른 형태의 프로젝트 (README 에 적힌 것):

- **Digger (OpenTaco)**: "Terraform plan and apply in pull request comments", "Open Policy Agent (OPA) support for RBAC",
  "Drift detection", 잠금·plan 캐시는 사용자 클라우드(DynamoDB+S3). 실행은 사용자의 CI 가 한다.
- **Stategraph**: PR 마다 plan, "Policy checks with OPA/Rego, Conftest, and Checkov", "Drift detection on a schedule".
- **Burrito**: 계속 plan 하고 필요하면 apply, PR/MR 연동, 상태 변경을 보여 주는 Web UI. 문서 목록에 OpenTofu 버전 설정·드리프트 감지 [¹²](https://docs.burrito.tf/latest/).
- **Tofu Controller**: Flux 로 OpenTofu·Terraform 리소스를 GitOps 로 맞춘다. "Drift Detection Model" 이 있다.
- **Terramate**: "Terramate isn't a CI/CD platform. Instead, use your existing CI/CD", 상태·클라우드 계정에 접근하지 않는다.

## OSI Platform 이 다른 점 (근거가 있는 것만)

- **Run 하나가 자기 상태 파일만 만진다.** Run 자격 증명에 AWS 세션 태그(`osi-kind=run`, `osi-state-key=<자기 상태 키>`)를
  넣고, backend 역할 정책이 그 태그의 키만 허용한다. 실제 STS 로 확인: 자기 상태 읽기 성공, 다른 워크스페이스 상태 403,
  잠금 테이블 AccessDenied, 태그 바꿔 치기 `InvalidParameterValue` ([state-lock-access.md](state-lock-access.md)).
- **정책이 서버 안을 건드리지 못한다.** `opa check`·`eval` 을 `http.send`·`net.lookup_ip_addr`·`opa.runtime`·
  `crypto.x509.parse_and_verify_*` 를 뺀 capabilities 로 돌리고 환경변수는 PATH 만 넘긴다. CI 가 이미지 안 opa 로
  금지 함수가 저장·평가에서 막히는지 확인한다.
- **서버를 여러 대 두는 것이 기본이다.** 인스턴스가 죽거나 멈추면(노트북 잠자기 포함) 생존 신호가 끊긴 뒤 확인 시간을 두고
  다른 인스턴스가 Run 을 정리하고 잠금을 푼다. 종료 신호에는 새 Run 을 받지 않고 진행 중 Run 을 기다린다 ([README.ko.md](../README.ko.md) 「로컬 실행」).
- **다중 승인**: 설정은 관리자만, 승인 흐름에 붙어 있다.

## OSI Platform 에 없는 것

- 모듈·provider 레지스트리, 예약 드리프트 감지 (드리프트는 Plan 을 돌릴 때만 보인다).
- GitHub 밖의 VCS, AWS 밖의 임시 자격 증명.
- 운영 검증: 운영(EKS) 매니페스트는 설계다. 실제로 돌려 본 것은 로컬 Docker Compose(서버 2대)와 kind 다
  ([environments.md](environments.md), [deployment-k8s.md](deployment-k8s.md)).
- 공개 이미지: 서버·웹 이미지를 공개 레지스트리에 올리지 않는다. 쓰려면 직접 빌드한다 ([Helm 차트](../deploy/helm/osi-platform/README.md)).
