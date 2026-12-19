---
slug: /
beta: true
---

# About OSI Platform

Self-hosted platform for running OpenTofu: **plan → policy check → approval → apply** in one place. Use your existing
OpenTofu / Terraform (HCL) code; runs are executed with OpenTofu. A Terraform Cloud–compatible API lets the CLI log in
with `tofu login`. Built to run as **several instances** with no downtime during updates.

Verified with local Docker Compose (2 server + 2 web instances behind nginx, real AWS accounts) and kind (Kubernetes
1.34). The production design for AWS (EKS, RDS, ElastiCache, Amazon MQ) is documented but has not been run. No public
container images are published, so build them yourself.

## What it does

| Area | What it does |
|---|---|
| Server | A single Go binary (`osi`) runs all eight services (gateway, auth, workspace, execution, state, lock, secret, migration). Scale out by adding instances; update one instance at a time |
| Runs | Plan and apply in isolated containers (Docker locally, Kubernetes Jobs in production). Remote state in S3, locking with S3 lock objects (OpenTofu ≥ 1.10) |
| Cloud credentials | The platform is an OIDC issuer: each Run gets short-lived AWS credentials (STS `AssumeRoleWithWebIdentity`), scoped by session tags to its own state object |
| Policy | OPA (Rego), mandatory or advisory, evaluated in a sandbox without network or environment access |
| Approval | Plan review (resource changes, and drift the plan's refresh found) and multi-approval before apply |
| CLI | Terraform Cloud–compatible API subset: `cloud` and `remote` backends for init, state pull/push (with locking) and output. CLI-driven remote runs (plan/apply) are not supported yet — start runs from the web UI or VCS |
| Login | Local accounts with TOTP, Google OAuth, SAML |
| VCS | GitHub (GitHub App) |

Not yet: module/provider registry, scheduled drift detection (drift shows only when a plan runs), VCS other than GitHub, dynamic credentials for clouds other than AWS.

## Where to start

- **Evaluating it**: read the [comparison with other OpenTofu platforms](/comparison.md), then
  [run it locally](/start/local.md).
- **Using and operating it**: [local vs. production (AWS)](/environments.md),
  [updating without downtime](/guide/updates.md), [deploying to Kubernetes](/deployment-k8s.md).
- **Using workspaces, Runs, policies and approvals, `tofu login`, the API**: not written yet
  ([planned pages](/guide/planned.md)).
- **Reviewing the design**: [why each tool](/tool-choices.md) and [Run state/lock access scope](/state-lock-access.md).

Pages other than these two are in Korean for now; each says so at the top.

Licensed under Apache-2.0. OpenTofu (MPL-2.0) runs from the official image per Run and is not bundled
([dependency licenses](/licenses.md)).
