# Contributing

Thanks for your interest. OSI Platform is in beta; bug reports with reproduction steps are the most useful
contribution right now.

## Before you start

- Bugs and feature ideas: open an issue (templates are provided). Security problems: see [SECURITY.md](SECURITY.md).
- For larger changes, open an issue first so we can agree on the approach.
- Contributions are accepted under the project license, [Apache-2.0](LICENSE) (section 5 of the license).

## Development setup

Requirements: Docker, Go 1.27 (`apps/server/go.mod`), Node 20 (`apps/web/.nvmrc`).

```bash
cd apps/server && gofmt -l . && go vet ./... && go test -race ./...   # server format, vet and unit tests
cd apps/web && npm ci && npm run lint && npm test   # web lint and tests
```

Run the whole platform locally (two server instances behind a load balancer) as described in the
[README](README.md#local-run).

## What CI checks

In this repository, GitHub Actions runs a single workflow, `.github/workflows/trivy.yml`: Trivy on dependencies
(lock files), secrets, misconfigurations and licenses. It runs on every pull request, on `main` and weekly.

The full test suite runs in the maintainer's own CI before each release, not in this repository. Please run the
commands above locally before opening a pull request. The release CI runs:

| Job | Checks |
|---|---|
| go | `gofmt`, `go vet`, `go test -race`, govulncheck, licenses of linked modules |
| parity | integration tests on MySQL 8.4, Valkey, RabbitMQ and moto (`apps/server/itest/run.sh`); migrations on an empty database, twice and concurrently |
| web | lint, tests, build |
| docs | the documentation site builds in Korean and English with no broken links |
| helm | `helm lint --strict`, rejects Kubernetes < 1.34, `kubeconform -strict` for 1.34 and 1.37 |
| scan | Trivy: vulnerabilities, secrets, misconfigurations, licenses |
| images | builds both images, policy sandbox check with the bundled OPA, Trivy on the images |

## Guidelines

- The platform is built to run as **several instances**. Changes must keep working during a rolling update:
  in-flight Runs, locks and data must stay consistent while one instance restarts.
- Make operations **idempotent**: API handlers, jobs, message consumers, migrations and scripts must be safe to
  run more than once.
- Schema changes go through numbered SQL migrations (`apps/server/internal/migrate/sql`) that do not break the previous version
  ([docs/database-migrations.md](docs/database-migrations.md)).
- Dependencies: use releases that are at least two weeks old; security patch releases of a version in use can be
  taken immediately. Pin container images and downloaded binaries by digest or checksum.
- Never commit secrets (`osi.env`, keys, tokens). CI scans for them.

---

## 기여 (한국어)

베타라 재현 절차가 있는 버그 제보가 가장 도움이 됩니다. 큰 변경은 이슈로 먼저 방향을 맞춥니다. 기여물은 Apache-2.0 으로 받습니다.
여러 인스턴스·롤링 교체 중에도 동작해야 하고, API·작업·소비자·마이그레이션·스크립트는 여러 번 실행돼도 결과가 한 번만
일어나게(멱등) 만듭니다. 위 CI 표가 모든 PR 에서 돈다.
