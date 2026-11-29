# Getting Started

[English](getting-started.md) | [简体中文](getting-started.zh-CN.md)

This guide installs a Zentrola release bundle and completes the first administrative setup. It does not cover building from source.

## 1. Prepare dependencies

Zentrola deployments require PostgreSQL 17 with the pgvector and pg_bigm extensions, and Redis. Redis stores authentication and route caches and temporary provider cooldown state. A temporary Redis outage does not prevent readiness, and gateway routing falls back to PostgreSQL.

The repository's Compose file can start isolated PostgreSQL and Redis dependencies. With Docker Compose 2.23.1 or later, edit the PostgreSQL and Redis passwords under `x-required-settings` at the top of `compose.yaml`:

```shell
docker compose up -d postgres redis
```

The example publishes PostgreSQL on `127.0.0.1:15432` and stores PostgreSQL and Redis data in named volumes. It does not start the Backend or Admin Web. The Compose PostgreSQL service uses `longjianghu/postgres:17.11-alpine3.24`, which is the official `postgres:17.11-alpine3.24` image plus pgvector and pg_bigm (see `docker/postgres/README.md`); deployments that used `postgres:17.11-alpine` can keep their existing data volume. To run the complete containerized stack, also set independent `ADMIN_JWT_SECRET` and `MASTER_KEY` values, then run `docker compose up -d`. Compose mounts the master key into the Backend as an inline `/app/.env` config, so no host `.env` file is required.

## 2. Prepare the release directory

A release bundle has this layout:

```text
zentrola              # Backend on macOS/Linux
zentrola.exe          # Backend on Windows
zentrola-web          # Admin Web server on macOS/Linux
zentrola-web.exe      # Admin Web server on Windows
.env.example
VERSION
LICENSE
NOTICE
THIRD_PARTY_NOTICES.md
third_party_licenses/
dist/
  index.html
  config.js
  assets/
```

Only the executables for the selected operating system are included. Keep the license and notice files with redistributed bundles. When running a release bundle directly, rename `.env.example` to `.env` in the same directory. The repository's Compose stack does not require this file.

## 3. Configure the Backend

Set a PostgreSQL connection, an independent Admin JWT signing secret, and a master key:

```dotenv
APP_ENV=prod
HTTP_ADDR=:9527

POSTGRES_HOST=127.0.0.1
POSTGRES_PORT=5432
POSTGRES_DB=zentrola
POSTGRES_USER=zentrola
POSTGRES_PASSWORD=replace-with-a-strong-password
POSTGRES_SSLMODE=disable

REDIS_HOST=127.0.0.1
REDIS_PORT=6379
REDIS_DB=2
REDIS_PASSWORD=replace-with-a-redis-password

ADMIN_JWT_SECRET=replace-with-at-least-32-random-bytes-in-base64
MASTER_KEY=replace-with-another-32-random-bytes-in-base64
```

Use `POSTGRES_PORT=15432` with the repository's Compose example. Use TLS and `POSTGRES_SSLMODE` appropriate to the production database.

`MASTER_KEY` encrypts provider credentials. It must contain 32 random bytes encoded as Base64 and is read only from the selected common configuration file (`.env` by default); neither system environment variables nor `.env.{APP_ENV}` can override it. Compose mounts the inline value from `compose.yaml` as `/app/.env` inside the container. The Backend refuses to start when the value is missing or cannot decrypt existing credentials. Back it up together with the database.

Set `CODEX_CLIENT_VERSION=0.171.0` in `.env` to select the upstream compatibility version for subscription model synchronization; no Codex CLI installation is required. Only `x.y.z` is accepted. An empty or unset value uses the built-in default `0.171.0`. Restart Backend after changing it. This value is independent of the application `VERSION` and can affect the returned model catalog, so verify a new version before adopting it. For Compose deployments, run `docker compose up -d backend` after changing the value to apply the environment configuration.

## 4. Configure Admin Web

```dotenv
WEB_ADDR=:9528
WEB_API_BASE_URL=http://127.0.0.1:9527
WEB_GATEWAY_BASE_URL=http://127.0.0.1:9527

CORS_ENABLED=true
CORS_ALLOWED_ORIGINS=http://127.0.0.1:9528
```

`WEB_API_BASE_URL` and `WEB_GATEWAY_BASE_URL` must be URLs that users' browsers and clients can reach. For remote deployment, use the public HTTPS URLs rather than an internal container hostname. Add the actual Admin Web origin to `CORS_ALLOWED_ORIGINS`.

## 5. Start the services

macOS/Linux:

```bash
chmod +x zentrola zentrola-web
./zentrola start
./zentrola-web
```

Windows PowerShell:

```powershell
.\zentrola.exe start
.\zentrola-web.exe
```

The Backend runs in the background when started with `start`. Run `./zentrola` or `.\zentrola.exe` with no command to keep it in the foreground.

Open `http://127.0.0.1:9528` and create the first administrator. There is no default account. Creating the first administrator closes the setup endpoint.

## 6. Configure the first governance path

1. Open **Providers** and initialize the built-in provider metadata or create a provider manually.
2. Add an API-key credential, a supported ChatGPT/Codex personal-subscription credential, or a Claude Code subscription credential for Anthropic.
3. Test the credential, synchronize supported model catalogs, or add provider-model mappings manually.
   Configure an optional provider proxy and select the endpoint network scope (`PUBLIC` or `PRIVATE`) when the upstream is not directly reachable from the Backend.
4. Enable the logical model and its provider mapping.
5. Create a member and a Group.
6. Add the member to the Group and grant the logical model to the Group.
7. Issue a Virtual Key for the member and store it immediately; complete secret values are not shown again.

Continue with [Client configuration](client-configuration.md).

## Next steps

- Review every setting in [`.env.example`](../.env.example) before production deployment.
- Configure HTTPS before exposing Admin Web or Gateway outside a trusted network.
- Read [Deployment and operations](operations.md) before storing real provider credentials.
