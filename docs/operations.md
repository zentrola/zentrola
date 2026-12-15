# Deployment and operations

[English](operations.md) | [简体中文](operations.zh-CN.md)

Review [`.env.example`](../.env.example) before deployment. Keep the Backend, Admin Web, database, Redis, and reverse proxy on networks appropriate to their trust boundaries.

## Process management

The Backend supports:

```text
zentrola start                         Start in the background
zentrola restart                       Restart the managed process
zentrola stop                          Stop the managed process
zentrola status                        Show status
zentrola serve                         Run in the foreground
zentrola migrate                       Apply database migrations
zentrola healthcheck                   Check /health/live
zentrola password --username <name>    Reset an administrator password
```

Use `.\zentrola.exe` instead of `zentrola` on Windows. Background state and startup diagnostics are stored under `run/` next to the executable.

Admin Web runs in the foreground. Place it under the operating system's service manager or a container supervisor for unattended operation.

## Health checks

```shell
curl -fsS http://127.0.0.1:9527/health/live
curl -i http://127.0.0.1:9527/health/ready
```

- `/health/live` confirms that the Backend can answer HTTP requests.
- `/health/ready` checks PostgreSQL, the master key, and administrator initialization.
- Readiness does not prove that a provider credential or upstream model is available.
- Redis is intentionally not part of readiness; gateway caches and cooldown state fail open. Session affinity uses the same Redis. When it is unavailable, a continuation with `previous_response_id` returns 503 rather than sending the ID to the wrong account. A request that has switched accounts also returns 503 if its existing binding cannot be updated. Subscription credential refreshes are serialized with a Redis lock shared by the gateway and the Admin API. While Redis is unavailable, OpenAI Codex subscription connection tests and reset-credit redemption return 503 instead of risking a concurrent refresh-token rotation; they return 409 if a gateway refresh still holds the lock after 10 seconds.

## Multi-instance Nginx reverse proxy example

See [`nginx-multi-instance.conf`](nginx-multi-instance.conf). It routes two Backend and two Admin Web instances behind one public hostname, splitting `/v1/`, `/anthropic/`, and `/api/` from the Web routes. Replace the example hostname, certificate paths, and private instance addresses, then run `nginx -t` before reloading Nginx.

The example uses `client_max_body_size 64m`, which matches the default `GATEWAY_MAX_BODY_BYTES=67108864` (64 MiB). Change both limits together if you choose another size, and make sure no Backend instance still sets the former `33554432` explicitly. Response buffering is disabled for model routes, and the 16-minute read timeout accommodates the default 15-minute Gateway request timeout and SSE streams.

All Backend instances must share PostgreSQL, Redis, `MASTER_KEY`, and `ADMIN_JWT_SECRET`. Set both `WEB_API_BASE_URL` and `WEB_GATEWAY_BASE_URL` for each Admin Web instance to the public HTTPS hostname in the example. Sticky sessions are unnecessary; each SSE connection remains on the instance that accepted it. This Nginx Open Source configuration only performs passive failure detection; use each instance's `/health/ready` on the private network in the deployment system before routing traffic to it. During rolling updates, stop assigning new requests to the old instance and let active streams finish.

## Database migrations and upgrades

`MIGRATIONS_AUTO_APPLY=true` applies forward migrations when the Backend starts. For controlled production changes, disable automatic migration and run `zentrola migrate` before starting the new version.

When upgrading from a version that used `data/secrets/master.key`, copy that file's exact content into `MASTER_KEY` in the selected common configuration file before the first new-version startup. Do not generate a replacement. Archive the old file through the approved secret-management process only after confirming that the new version can read existing provider credentials.

Before every upgrade:

1. Read the release notes.
2. Back up PostgreSQL and the active master key as one recovery set.
3. Stop or drain old Backend instances.
4. Apply forward migrations.
5. Replace Backend and Admin Web together when a release changes their shared API.
6. Verify live, ready, administrator login, provider status, and one authorized gateway call.

Do not run destructive or down migrations against production data unless the release explicitly requires and documents them.

### Required PostgreSQL extensions

The knowledge base needs the `vector` (pgvector 0.8 or later), `pg_bigm`, and `btree_gin` extensions. Before applying migrations, the Backend checks `pg_available_extensions` and stops with an error that lists any missing extension.

- Compose deployments: use `longjianghu/postgres:17.11-alpine3.24`. It is the official `postgres:17.11-alpine3.24` image plus pgvector and pg_bigm, so an existing `postgres:17.11-alpine` data volume can be reused. Back up with `pg_dump`, then run `docker compose pull` and `docker compose up -d`.
- External databases: install pgvector and pg_bigm on the server. If the Zentrola database user cannot create extensions, ask a database administrator to run `CREATE EXTENSION vector; CREATE EXTENSION pg_bigm; CREATE EXTENSION btree_gin;` in the Zentrola database before upgrading. `btree_gin` ships with PostgreSQL.

### Upgrading to the knowledge base release

The knowledge base release includes database migrations `00066` through `00075` and requires the database extensions listed in the previous section. In addition to the general steps above:

1. **Prepare the database extensions.** Switch the Compose database image or install pgvector and pg_bigm on the external database as described in the previous section. Without them, the new Backend stops before applying migrations and does not modify the database.
2. **Allow time for migration.** `00069` creates an index on `usage_record` for per-knowledge-base queries with `CREATE INDEX CONCURRENTLY`. It does not lock the table, but takes longer when there are many usage records. If the migration is interrupted, run it again.
3. **Replace Backend and Admin Web together.** The model management API removes the `outputModalities` field (breaking change); older clients or scripts that still send it get `400`. Models gain `modelType`, `embeddingDimensions`, `supportsCustomDimensions`, and `maxInputTokens`. Existing models become chat models automatically, so gateway behavior is unchanged. Embedding model dimensions are now limited to 2,000: `00074` lowers existing models that support custom dimensions and were registered above 2,000 to 2,000, while models without custom-dimension support keep their value and can still be edited as long as the dimensions stay unchanged.
4. **Check the original-file directory.** PDF originals are stored in `KNOWLEDGE_FILE_DIR=data/knowledge` by default. In Compose and container deployments this is already inside the `zentrola_data` volume, so nothing changes. Binary deployments resolve it against the Backend working directory; make sure it is writable and backed up. Multi-instance deployments must use a shared directory. See [Knowledge base file storage](#knowledge-base-file-storage).
5. **Update the reverse proxy.** Behind Nginx, add the separate `location` for the knowledge base upload path from [`nginx-multi-instance.conf`](nginx-multi-instance.conf) to raise the body size limit and timeouts.
6. **Update the backup scope.** From now on, the recovery set must include `KNOWLEDGE_FILE_DIR`, backed up at the same point in time as PostgreSQL.

All other `KNOWLEDGE_*` settings have defaults and can be left unset; see `.env.example` to tune them. After upgrading, in addition to the checks above, confirm that the Admin Web shows the knowledge base menu, then create a knowledge base with an embedding model, upload a file, and run a search test. See [Knowledge base](knowledge-base.md).

To roll back to an older version, restore from the pre-upgrade backup. To avoid data loss, the down migrations of these versions refuse to run once related data exists, for example embedding or rerank models, embedding or knowledge base usage records, knowledge bases, or knowledge base operation logs. The down migration of `00074` cannot restore the original embedding dimensions it lowered.

### Upgrading to 1.5.0

Release 1.5.0 includes database migration `00076`, which adds the group knowledge base access table `principal_group_knowledge_base_permission` and two operation log types. The migration only adds objects, leaves existing data unchanged, and runs quickly. In addition to the general steps above:

1. **Replace Backend and Admin Web together.** The new Admin Web grants knowledge bases on the User groups page and shows authorized groups on the Knowledge base page through new Backend APIs. Older clients that call `PUT /api/v1/groups/{id}` without `knowledgeBaseIds` keep the existing knowledge base grants.
2. **Grant search access after the upgrade.** Existing knowledge bases are not granted to any group, so members and applications cannot search them yet. To open access, select the knowledge bases for the relevant groups on the **User groups** page. See [Search by members and applications](knowledge-base.md#9-search-by-members-and-applications).
3. **Watch usage and quotas.** When members and applications search, the embedding and rerank tokens are recorded under the caller, count toward the groups that grant the knowledge base, and are subject to personal and group monthly quotas. The admin **Search test** and background processing are still recorded under **System (knowledge base)**.

To roll back, restore from the pre-upgrade backup. The down migration of `00076` refuses to run once group knowledge base access logs exist.

## Backup and recovery

The master key is stored only in the selected common configuration. A binary deployment defaults to:

```text
MASTER_KEY in .env
```

The repository's Compose deployment uses the value under `master-key-file` at the top of `compose.yaml` and mounts it as `/app/.env` inside the container.

Provider credentials in PostgreSQL cannot be decrypted without the original master key. A valid recovery set therefore includes:

- PostgreSQL data
- the exact master key used to encrypt provider credentials
- the original deployment configuration containing `MASTER_KEY`
- the knowledge base file directory `KNOWLEDGE_FILE_DIR` (see below), backed up at the same point in time as PostgreSQL

Test restoration in an isolated environment. Protect backups with access controls and encryption. If only PostgreSQL is restored without the key, affected provider credentials must be entered again.

The repository's Compose stack keeps its named data volumes when stopped:

```shell
docker compose stop
```

`docker compose down -v` permanently removes the named data volume and must not be used as a routine stop command.

## Knowledge base file storage

Uploaded knowledge base PDFs are stored in a local directory, and the extracted text is stored in PostgreSQL. Markdown and plain text uploads keep only their text in the database; the original file is not stored.

| Setting | Default | Constraint | Purpose |
| --- | --- | --- | --- |
| `KNOWLEDGE_STORAGE_DRIVER` | `local` | Only `local` is supported | How original files are stored. |
| `KNOWLEDGE_FILE_DIR` | `data/knowledge` | Non-empty path | Root directory for local storage; relative paths are resolved against the Backend working directory. |
| `KNOWLEDGE_UPLOAD_MAX_BYTES` | `10485760` | Integer from `1` to `104857600` | Maximum size of one uploaded file in bytes (10 MiB by default). |
| `KNOWLEDGE_UPLOAD_MAX_FILES` | `20` | Integer from `1` to `100` | Maximum number of files per upload; extra files are not processed. |
| `KNOWLEDGE_UPLOAD_READ_TIMEOUT` | `5m` | Positive duration | Time allowed to read one upload request body; replaces `HTTP_BODY_READ_TIMEOUT` for uploads. |
| `KNOWLEDGE_WORKER_INTERVAL` | `5s` | Positive duration | Polling interval of the processing worker. |
| `KNOWLEDGE_WORKER_BATCH` | `4` | Integer from `1` to `64` | Articles and files claimed per round, which is also the maximum concurrency per instance. |
| `KNOWLEDGE_WORKER_LOCK_TTL` | `10m` | Greater than `KNOWLEDGE_EMBED_TIMEOUT`, `KNOWLEDGE_PDF_PARSE_TIMEOUT` and `KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT` | Lifetime of a processing lock. It is renewed every third of its lifetime while an item is processed; items left by a stopped instance are picked up by others after it expires. |
| `KNOWLEDGE_EMBED_TIMEOUT` | `60s` | Positive duration | Timeout of one embedding call. |
| `KNOWLEDGE_PDF_MAX_PAGES` | `500` | Integer from `1` to `5000` | Maximum pages per PDF; larger files are marked failed. |
| `KNOWLEDGE_PDF_PARSE_TIMEOUT` | `2m` | Positive duration less than `KNOWLEDGE_WORKER_LOCK_TTL` | Time allowed to parse one PDF. |
| `KNOWLEDGE_PDF_VISION_MAX_PAGES` | `50` | Integer from `1` to `1000` | Maximum scanned or garbled pages per PDF sent to the knowledge base's vision model; larger files are marked failed. |
| `KNOWLEDGE_PDF_VISION_PAGE_TIMEOUT` | `2m` | Positive duration less than `KNOWLEDGE_WORKER_LOCK_TTL` | Time allowed to render and transcribe one page. |
| `KNOWLEDGE_PDF_VISION_MAX_EDGE` | `2000` | Integer from `512` to `4096` | Longest edge in pixels of a rendered page image. |

- The image working directory is `/app`, so the default is `/app/data/knowledge`, which is inside the `zentrola_data` volume. Compose deployments need no extra mount.
- At startup the Backend creates the directory and writes, reads back, and removes a probe file. If the directory is not writable, the Backend stops; check the mount and permissions. The container runs as the `zentrola` user (uid 10001), which must be able to write to a mounted host directory.
- In multi-instance or multi-replica Kubernetes deployments, every Backend instance must share this directory (for example NFS or a `ReadWriteMany` PVC). `hostPath` and `ReadWriteOnce` volumes are only suitable for a single replica; otherwise other instances cannot find the original files.
- Every Backend instance runs the processing worker: it claims pending articles and files, chunks them, and calls the knowledge base's embedding model, recording usage under the built-in knowledge base principal. Instances divide the work with database row locks and need no extra configuration; each instance processes up to `KNOWLEDGE_WORKER_BATCH` items at once and claims the next item as soon as one finishes. Failed embeddings back off for 1, 5, 15, and 60 minutes and are marked failed after 5 attempts; they can be retried from the admin console. A chunk that the provider rejects as a bad request, for example because it exceeds the input limit, is marked failed immediately. After a knowledge base is created, reconfigured, or deleted, its vector indexes are built or removed in the background; with a lot of data this takes a few minutes, during which search stays correct but slower. PDFs are parsed in the background by the bundled pdfium engine (WebAssembly, no system libraries required), which loads on first use and takes a few seconds; scanned PDFs without a text layer, encrypted, damaged, or over-limit PDFs are marked failed without retries.
- An upload request body may be up to `KNOWLEDGE_UPLOAD_MAX_BYTES × KNOWLEDGE_UPLOAD_MAX_FILES` plus 1 MiB. Behind Nginx, raise `client_max_body_size` and the timeouts for the upload path as shown in [`nginx-multi-instance.conf`](nginx-multi-instance.conf), and update Nginx whenever you change these two settings.
- Files are named by the SHA-256 of their content and stored as `kb/<knowledge base ID>/<file hash>.pdf`; the uploaded file name is never used in the path. Confirmed duplicate uploads in the same knowledge base share one original. Each write goes to a temporary file that is synced to disk and then renamed.
- When a file or knowledge base is deleted, the original is cleaned up only after the database transaction commits, and only when no other file record still uses it; a removal failure is logged as `KNOWLEDGE_FILE_DELETE_FAILED` and does not fail the operation.

## Cost settlement and usage rating

Zentrola starts two cost-processing workers with the Backend. Both run once during startup and then at their configured intervals:

- The settlement worker finalizes ended personal-subscription and API-key billing periods. Personal-subscription fees are allocated by Token usage; API-key ratings are aggregated into monthly settlement records.
- The API-key rating worker asynchronously calculates the input, cached-input, and output cost of individual calls from the price version effective at the call time.

Configure prices for each provider credential in the Admin Web before relying on cost figures. A personal subscription needs a recurring period fee, while an API key needs per-million-token prices for its mapped models. Missing or incomplete price information leaves the related call unrated rather than inventing a cost.

The workers use the following settings. Duration values use Go duration syntax such as `500ms`, `1m`, and `1h`.

| Setting | Default | Constraint | Purpose |
| --- | --- | --- | --- |
| `BILLING_SETTLEMENT_INTERVAL` | `1h` | Positive duration | Interval between scans for ended billing periods. |
| `BILLING_SETTLEMENT_GRACE` | `10m` | Non-negative duration | Delay after a period ends before it becomes eligible for settlement, allowing late usage records to arrive. Set `0s` only when delayed usage ingestion is not a concern. |
| `BILLING_SETTLEMENT_TIMEOUT` | `5m` | Positive duration | Maximum duration of one settlement scan. |
| `BILLING_API_KEY_RATING_INTERVAL` | `1m` | Positive duration | Interval between scans for API-key calls awaiting rating. |
| `BILLING_API_KEY_RATING_TIMEOUT` | `50s` | Positive duration | Maximum duration of one API-key rating scan. |
| `BILLING_API_KEY_RATING_PAGE_SIZE` | `500` | Integer from `1` to `5000` | Maximum number of pending usage records loaded per rating page. |

The defaults are suitable for ordinary deployments. A larger rating page can reduce a backlog faster but increases database work per scan. A shorter interval improves freshness but causes more frequent database queries. Increasing the settlement grace is safer when usage persistence or upstream reporting can be delayed.

In a multi-instance deployment, Redis locks allow only one Backend instance to run each worker at a time. These locks fail closed: if Redis is unavailable, cost rating and settlement pause and are retried by a later scan. Most Gateway traffic and persisted usage records remain available, but continuations with `previous_response_id` and requests that cannot update an existing session binding temporarily fail; cost views may also lag. Look for `BILLING_SETTLEMENT_LOCK_FAILED`, `SUBSCRIPTION_BILLING_FAILED`, `API_KEY_BILLING_FAILED`, `API_KEY_RATING_LOCK_FAILED`, or `API_KEY_RATING_FAILED` in Backend logs when processing does not advance.

Monthly Token quotas do not use environment variables. Administrators configure or remove quota limits per user, application, or Group in the Admin Web. Usage totals are updated in the same PostgreSQL transaction as usage records; Group attribution is recorded at call time.

Migration `00051` backfills the current UTC month's existing Group usage from membership and model permissions at upgrade time. Earlier membership changes cannot be reconstructed from pre-upgrade usage records.

## Logging

Important settings:

```dotenv
LOG_LEVEL=info
LOG_FILE_PATH=./runtime/logs
LOG_FILE_MAX_SIZE_MB=100
LOG_FILE_MAX_BACKUPS=10
LOG_FILE_RETENTION_DAYS=7
```

- Console logs always use the automatically colored `pretty` format, including ANSI-capable IDE run consoles such as GoLand. Set the standard `NO_COLOR` environment variable to disable colors.
- Containers and Kubernetes: let the container runtime or logging agent rotate and ship stdout.
- A single host without a logging agent: set `LOG_FILE_PATH` to enable application-managed log rotation. The release `.env.example` enables it with `./runtime/logs`; leave it empty to disable file logging. Files use uncolored `pretty` format and write one record per line.
- `LOG_FILE_PATH` is the log root directory. Logs use UTC date directories; for example, `./runtime/logs` writes `./runtime/logs/2026-09-17/app-1.log` and `error-1.log`.
- `app-*.log` contains the complete timeline at or above `LOG_LEVEL`; `error-*.log` is an additional copy of its `ERROR` and higher records. Each stream rotates independently at `LOG_FILE_MAX_SIZE_MB` and retains up to `LOG_FILE_MAX_BACKUPS` historical segments in addition to its active file.
- `LOG_FILE_RETENTION_DAYS` defaults to `7`, retaining the latest seven UTC calendar dates including today. Set it to `0` to disable age-based cleanup. Cleanup runs at startup and UTC date rollover, alongside the segment-count limit.
- Log cleanup is best effort: a missing directory needs no cleanup, and deletion failures are reported to stderr once without preventing service startup or subsequent log writes.
- Existing `log-date-index.log` files from older versions are not migrated or deleted automatically.
- With `--config`, a relative directory is resolved from the configuration file's directory; otherwise it is resolved from the process working directory.
- Do not let multiple processes write the same log directory.
- `APP_ENV=dev` and `APP_ENV=test` log complete request and response bodies without redaction or truncation. They can contain credentials, prompts, messages, and model output, so do not share those logs. `APP_ENV=prod` does not log request or response bodies.

Sensitive authentication headers are excluded from access-log summaries. Response `X-Trace-ID` and `X-Span-ID` values can be used to correlate requests.

## Security baseline

- Expose Admin Web and Gateway through HTTPS.
- Restrict CORS to actual Admin Web origins.
- Keep PostgreSQL and Redis off public networks.
- Store `.env`, the master key, provider credentials, administrator passwords, and Virtual Keys as secrets.
- Revoke Virtual Keys when members leave or access changes.
- Back up before credential, schema, or deployment changes.
- Follow [SECURITY.md](../SECURITY.md) when a vulnerability is suspected.
