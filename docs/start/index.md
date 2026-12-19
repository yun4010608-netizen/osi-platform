---
slug: /
beta: true
---

# OSI Platform 소개

OpenTofu 를 자체 호스팅으로 돌리는 플랫폼이다. OpenTofu / Terraform 코드(HCL)를 그대로 쓰고(실행은 OpenTofu),
Plan → 정책 검사 → 승인 → Apply 흐름을 한 곳에서 다룬다. Terraform Cloud 호환 API 를 제공해 `tofu login` 으로 CLI 에서도
쓸 수 있다. 서버를 여러 대 두는 것을 전제로 만들었다 (한 대씩 교체해도 서비스가 이어진다).

검증한 범위: 로컬 Docker Compose(서버 2대·웹 2대·nginx, 실제 AWS 계정)와 kind(쿠버네티스 1.34). 운영(AWS EKS·RDS·
ElastiCache·Amazon MQ)은 설계와 문서까지이고 EKS 에서는 돌려 보지 않았다. 공개 이미지가 없으므로 이미지는 직접 빌드한다.

## 하는 일

| 영역 | 하는 일 |
|---|---|
| 서버 | Go 로 쓴 바이너리 하나(`osi`)가 서비스 8개(gateway·auth·workspace·execution·state·lock·secret·migration)를 돌린다. 인스턴스를 늘려 확장하고 한 대씩 바꿔 갱신한다 |
| Run | 격리된 컨테이너에서 plan·apply 를 돌린다 (로컬은 Docker, 운영은 쿠버네티스 Job). 원격 상태는 S3, 잠금은 S3 잠금 객체 (OpenTofu 1.10 이상) |
| 클라우드 자격 증명 | 플랫폼이 OIDC 발급자다. Run 마다 짧은 AWS 자격 증명(STS `AssumeRoleWithWebIdentity`)을 받고, 세션 태그로 자기 상태 객체만 만진다 |
| 정책 | OPA(Rego), 필수 또는 권고. 네트워크·환경 변수에 닿지 못하는 샌드박스에서 평가한다 |
| 승인 | Plan 검토(리소스 변경, Plan 의 refresh 가 찾은 드리프트)와 다중 승인을 거쳐 apply 한다 |
| CLI | Terraform Cloud 호환 API 일부: `cloud`·`remote` 백엔드로 init, state pull/push(잠금), output. CLI 원격 실행(plan·apply)은 아직 없다 — Run 은 웹 화면·VCS 로 |
| 로그인 | 로컬 계정 + TOTP, Google OAuth, SAML |
| VCS | GitHub (GitHub App) |

아직 없는 것: 모듈·provider 레지스트리, 예약 드리프트 감지(드리프트는 Plan 을 돌릴 때만 보인다), GitHub 밖의 VCS, AWS 밖의 클라우드 임시 자격 증명.

## 어디서부터 읽을까

- **도입을 검토한다면**: [다른 OpenTofu 플랫폼과 비교](../comparison.md)를 보고 [로컬에서 띄우기](local.md)로 직접 돌려 본다.
- **쓰고 운영한다면**: [로컬과 운영(AWS)](../environments.md), [무중단으로 갱신하기](../guide/updates.md),
  [쿠버네티스에 배포](../deployment-k8s.md).
- **워크스페이스·Run·정책·승인을 쓰는 법, `tofu login`, API**: 아직 쓰지 않았다 ([준비 중인 문서](../guide/planned.md)).
- **설계를 살펴본다면**: [도구를 고른 근거](../tool-choices.md)와 [Run 의 상태·잠금 접근 범위](../state-lock-access.md).

라이선스는 Apache-2.0 이다. OpenTofu(MPL-2.0)는 Run 마다 공식 이미지를 받아 실행하고 저장소·이미지에 넣지 않는다
([의존성 라이선스](../licenses.md)).
