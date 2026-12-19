# OSI Platform

Self-hosted platform for running OpenTofu: **plan → policy check → approval → apply** in one place.
Use your existing OpenTofu / Terraform (HCL) code; runs are executed with OpenTofu. A Terraform Cloud–compatible API
lets the CLI log in with `tofu login`. Built to run as **several instances** with no downtime
during updates.

[한국어 README](README.ko.md)

> **Beta (`v0.x`).** Verified locally with Docker Compose (2 server + 2 web instances behind nginx, real AWS accounts)
> and on kind (Kubernetes 1.34). The production design for AWS (EKS, RDS, ElastiCache, Amazon MQ) is documented but
> **has not been run**. **No public container images** are published — build them yourself
> (`deploy/docker/build-images.sh`). Detailed design documents under `docs/` are in Korean.

- [Comparison with other OpenTofu platforms](docs/comparison.md) · [Why each tool](docs/tool-choices.md) · [Dependency licenses](docs/licenses.md)
- [Local vs. production (AWS)](docs/environments.md) · [Kubernetes](docs/deployment-k8s.md) · [Helm chart](deploy/helm/osi-platform/README.md)
- [Database migrations](docs/database-migrations.md) · [Run state/lock access scope](docs/state-lock-access.md)
- [Security policy](SECURITY.md) · [Contributing](CONTRIBUTING.md)

## What it does

| | |
|---|---|
| Runs | Plan and apply in isolated containers (Docker locally, Kubernetes Jobs in production). Remote state in S3, locking with S3 lock objects (OpenTofu ≥ 1.10) |
| Cloud credentials | The platform is an OIDC issuer: each Run gets short-lived AWS credentials (STS `AssumeRoleWithWebIdentity`), scoped by session tags to its own state object |
| Policy | OPA (Rego), mandatory or advisory, evaluated in a sandbox without network or environment access |
| Approval | Plan review (resource changes, and drift the plan's refresh found) and multi-approval before apply |
| CLI | Terraform Cloud–compatible API subset (state versions, locks, configuration versions, runs, plan logs, apply) |
| Login | Local accounts with TOTP, Google OAuth, SAML |
| VCS | GitHub (GitHub App) |

Not yet: module/provider registry, scheduled drift detection (drift shows only when a plan runs), VCS other than GitHub, dynamic credentials for clouds other than AWS.

## Layout

```
apps/
  server/        Go backend, one binary `osi` (gateway, auth, workspace, execution, state, lock, secret, migration)
  web/           React web UI
deploy/
  compose/       local run (MySQL, Valkey, RabbitMQ, moto + 2 servers, 2 web, nginx lb)
  docker/        server and web images
  helm/          Helm chart (Kubernetes 1.34+)
  k8s/           kustomize manifests (kind verification, EKS design)
docs/            design and operations documents (Korean)
policies/        sample OPA policies (Rego)
```

## Local run

Requirements: Docker. For development: Go 1.27 (server), Node 20 (web).

```bash
cp deploy/compose/osi.env.example deploy/compose/osi.env
mkdir -p ~/.local/share/osi-platform/{mysql,redis,rabbitmq}             # data directory (OSI_DATA_DIR to change)
docker compose -f deploy/compose/docker-compose.yml --profile app build
docker run --rm osi-platform/server:dev osi gen-secrets >> deploy/compose/osi.env   # random JWT and encryption keys (later values win)

docker compose -f deploy/compose/docker-compose.yml --profile app up -d
docker compose -f deploy/compose/docker-compose.yml exec server-1 \
  osi admin create --username <name> --email <email>                    # first admin (asks for a password)
```

Open <http://127.0.0.1:3000> (API on <http://127.0.0.1:8000>). The first login sets up TOTP. With `--generate` the admin
gets a temporary password that must be changed in the web UI before the API can be used.

- AWS is emulated with moto; `aws-init` creates the state bucket and lock table on every `up`. To use real AWS accounts,
  see `deploy/compose/docker-compose.aws.yml` and [docs/environments.md](docs/environments.md).
- MySQL, Valkey (Redis-compatible, AOF) and RabbitMQ keep their data in `OSI_DATA_DIR` on the host, so removing containers,
  `docker compose down -v` or resetting the Docker VM does not lose data. Compose refuses to start if the directory
  is missing, so it never comes up with an empty database by mistake.
- The server refuses to start with default or malformed secrets and prints what is wrong.

## Updating without downtime

```bash
deploy/compose/rolling-deploy.sh     # add OSI_COMPOSE_EXTRA=docker-compose.aws.yml for the real-AWS setup
```

Builds, migrates the schema (old servers keep running), then replaces server-1, server-2, web-1 and web-2 one at a
time. Each instance is first taken out of the nginx upstream (graceful reload; in-flight requests finish), replaced,
and put back once healthy; if it does not become healthy it stays out and the update stops. It probes the API and web
through the load balancer the whole time and fails if any request fails. The single nginx load balancer owns the host
ports; recreating it (only when its image or config changes) causes a short gap (measured 0.6–2 s depending on host load).

Servers drain on shutdown: they stop taking new Runs, return 503 on `/health`, and wait for in-flight Runs up to
`OSI_DRAIN_SECONDS` (default 300). If an instance dies, another instance fails its Runs and releases their locks after
it confirms the heartbeat is gone.

## Kubernetes

```bash
deploy/docker/build-images.sh <registry>/osi-platform <tag> --push
kubectl create namespace osi-platform
kubectl -n osi-platform create secret generic osi-server-secrets --from-env-file=osi.env
helm install osi-platform deploy/helm/osi-platform -n osi-platform -f my-values.yaml
```

MySQL, Redis, RabbitMQ and S3 are external services. See the [chart README](deploy/helm/osi-platform/README.md).

## Development

```bash
cd apps/server && go vet ./... && go test -race ./...   # server unit tests
# integration tests on real MySQL, Valkey, RabbitMQ and moto: see the header of apps/server/itest/run.sh
cd apps/web && npm ci && npm run lint && npm test && npm run dev
```

## License

[Apache-2.0](LICENSE). OpenTofu (MPL-2.0) runs from its official image per Run and is not bundled.
Dependency license review: [docs/licenses.md](docs/licenses.md).
