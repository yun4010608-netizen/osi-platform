---
steps: true
beta: true
---

# Run it locally

Runs 2 server and 2 web instances behind nginx. It is the same shape as production, so you can check that replacing
instances one at a time keeps the service up.

## Requirements

Docker. Go 1.27 only if you change the server, Node 20 only if you change the web UI.

## Secrets

```bash
cp deploy/compose/osi.env.example deploy/compose/osi.env
# build the server image, then generate random JWT and encryption keys with its osi CLI (later values win)
docker compose -f deploy/compose/docker-compose.yml --profile app build server-1
docker run --rm osi-platform/server:dev osi gen-secrets >> deploy/compose/osi.env
```

The server refuses to start with default or malformed secrets and prints what is wrong.

## Data directory

```bash
# OSI_DATA_DIR to change
mkdir -p ~/.local/share/osi-platform/{mysql,redis,rabbitmq}
```

MySQL, Valkey (Redis-compatible, AOF) and RabbitMQ keep their data here on the host, so removing containers, `docker compose down -v` or
resetting the Docker VM does not lose data. Compose refuses to start if the directory is missing, so it never comes up
with an empty database by mistake.

## Start

```bash
docker compose -f deploy/compose/docker-compose.yml --profile app up -d --build
```

The web UI is at <http://127.0.0.1:3000>. It calls the server through `/api` on the same address, so
`localhost:3000` works too. To call the API directly, use <http://127.0.0.1:8000>.

AWS is emulated with moto; `aws-init` creates the state bucket and lock table on every `up`. To use real AWS accounts,
see `deploy/compose/docker-compose.aws.yml` and [local vs. production (AWS)](/environments.md).

## First admin

There is no default account. Create the first admin yourself:

```bash
# asks for a password
docker compose -f deploy/compose/docker-compose.yml exec server-1 \
  osi admin create --username <name> --email <email>
```

The first login sets up TOTP. With `--generate` the admin gets a temporary password that must be changed in the web UI
before the API can be used.

Check the running platform: confirm the servers are ready, then sign in to the web UI as that admin.

```bash
curl -s http://127.0.0.1:8000/health
```

To move to a new version, see [updating without downtime](/guide/updates.md).
