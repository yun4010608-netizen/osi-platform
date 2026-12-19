# Security Policy

## Supported versions

OSI Platform is in **beta** (`v0.x`). Only the latest release receives security fixes.

| Version | Supported |
|---|---|
| latest `v0.x` release | yes |
| older releases | no |

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Use GitHub's private vulnerability reporting: **Security → Report a vulnerability** on this repository
(<https://github.com/yun4010608-netizen/osi-platform/security/advisories/new>). Include:

- affected version or commit, and how you deployed it (Docker Compose, Helm)
- steps to reproduce, and what an attacker could do
- any logs or proof of concept (remove real secrets)

You will get an acknowledgement within 7 days. Fixes are released as a new `v0.x` version and the advisory is
published after the fix is available.

## Scope notes

- Run Pods and Run containers execute user-supplied OpenTofu code (providers, modules, `local-exec`). Isolation
  between a Run and the platform (credentials scoped per Run, NetworkPolicy, policy sandbox) is in scope.
- The default Docker Compose setup is for local use: it binds only to `127.0.0.1` and uses development passwords.
  Production requirements are listed in [docs/environments.md](docs/environments.md).

---

## 보안 정책 (한국어)

베타(`v0.x`)라 최신 릴리스만 보안 수정을 받습니다. 취약점은 **공개 이슈로 올리지 말고** 이 저장소의
**Security → Report a vulnerability**(GitHub 비공개 신고)로 알려 주세요. 7일 안에 답하고, 수정 릴리스 뒤 공지합니다.
