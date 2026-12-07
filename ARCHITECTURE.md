# tgBot Architecture

## Product boundary

tgBot is a Telegram media acquisition and delivery system. The first release is intentionally focused on downloading a user-supplied media URL and delivering the result. Search, catalog discovery, and recommendations are future capabilities; the data model must not make them difficult to add.

The requester bot never sends media files. It accepts a request, creates a durable job, and returns a one-time handoff link. All file delivery happens through the dedicated delivery bot.

## Monorepo layout

- backend/ — Laravel Go application: Telegram integration, HTTP endpoints, database models and migrations, handoffs, and durable queue jobs.
- src/ — existing Python downloader implementation. Keep it intact while the Go backend is introduced.
- processing/ — the Python CLI adapter that will expose the downloader to the Go worker through Laravel's Process API.
- docker/ — runtime Dockerfiles for the Go API and the Go/Python worker.
- src/bot/ and src/commands/ — legacy aiogram modules retained for compatibility and regression coverage; the new deployment does not start them.

The first migration does not rewrite the downloader. Go owns orchestration, state, Telegram identities, queueing, and delivery; Python remains the acquisition engine until it is independently proven replaceable.

## Runtime components

1. Backend receives updates from the requester and delivery bots, persists requests and handoffs, and dispatches jobs.
2. MariaDB 11 is dedicated to this project and stores application state and Laravel's database queue.
3. Queue worker runs one media job at a time. It invokes the existing downloader through the Python CLI adapter. Python and its child tools receive only an explicit environment allowlist.
4. Local Telegram Bot API Server is an independent container shared by both bot identities.
5. Staging volume holds completed files temporarily. The worker writes to it; the Local Bot API Server mounts the same path read-only to deliver files.

No application container depends on a machine-specific filesystem path or private-network endpoint. Deployment-specific ports, volume names, URLs, resource limits, credentials, and runtime directories are supplied through .env.

## Download and handoff flow

1. A user sends a media URL to the requester bot.
2. The backend stores a download job and queues it using Laravel's database queue.
3. The worker invokes the existing downloader through the Python CLI adapter and writes the completed artifact to the shared staging volume.
4. The backend creates a cryptographically random, single-use token (32 random bytes, URL-safe encoding). Only its SHA-256 hash is stored in MariaDB.
5. The requester bot returns a t.me deep link containing the token. It sends no media.
6. The recipient opens the delivery bot and presses Start. The delivery bot validates and atomically consumes the token.
7. The delivery bot asks the Local Bot API Server to send the local file path. The API server can access the file through the shared read-only volume.
8. The returned Telegram file_id is cached against the delivery bot identity. Future deliveries must look up a cache entry for the same bot; a file_id from another bot is never reused.
9. The staged file is removed after successful delivery or by TTL cleanup after expiry.

Handoff tokens are bearer capabilities by default so the requester can test with alternate accounts or share a link with a friend. The token is single-use, short-lived, and unguessable. The database records the requester and redeemer IDs for audit, but does not bind redemption to the original user unless a future policy explicitly enables that option.

Suggested initial TTLs are 30 minutes for the handoff and 60 minutes for the staged artifact. A failed delivery can be retried while the artifact remains available; a successful delivery marks the handoff complete.

## Telegram Bot API topology

Use one Local Bot API Server instance for both bots. Each bot authenticates with its own token and has its own identity in the application and telegram_file_cache table. Sharing the Bot API Server avoids duplicate TDLib processes and duplicate disk state. The API server is not the application database.

Both the worker and Local Bot API Server mount the staging volume at the same configurable container path. The Go application sends a local-file reference to the API server; it does not read or proxy the full file through its own HTTP process.

## Initial resource envelope

The initial deployment profile is deliberately resource-constrained:

| Container | RAM limit | CPU limit |
|---|---:|---:|
| Backend API | 96 MiB | 0.05 |
| MariaDB 11 | 192 MiB | 0.10 |
| Queue worker | 256 MiB | 0.20 |
| Local Bot API Server | 96 MiB | 0.05 |
| Total | 640 MiB | 0.40 vCPU |

The initial worker concurrency is one. Chromium/Playwright and custom extractor plugins stay disabled. These are hard limits for this application’s containers; host-level settings and other services are managed separately.

## Security and operations

- Bot tokens and database credentials are supplied only through .env; they never enter Git, images, CI logs, or application logs.
- The Python child process is started with WithoutInheritingEnv() and receives only the explicitly required variables. PYTHON_DOTENV_DISABLED=1 prevents it from reading the application's dotenv file.
- Never interpolate user input into a shell command. Pass URLs and file paths as arguments to the Process API.
- Validate URLs and resolved addresses before acquisition; do not allow private, loopback, link-local, or metadata-service destinations.
- Rate-limit per user and globally, even while the bot remains open to friends and alternate accounts.
- Apply file-size and staging-space limits. Reject files above the Local Bot API Server's supported upload limit.
- Create a dedicated MariaDB database and user. Do not share production credentials with development.
- Before real users are admitted, implement encrypted daily off-host backups and perform a restore test.

## Database model direction

The first implementation should keep these concepts separate:

- download_jobs — request and processing lifecycle.
- media_items — canonical media identity, independent of source URL.
- media_sources — one or more source URLs and acquisition metadata.
- media_representations — actual acquired file variants, format, size, checksum, and staging key.
- telegram_bots — the bot identities used for delivery.
- telegram_file_cache — (bot_id, representation_id) -> file_id.
- handoffs — hashed one-time tokens, expiry, redemption, and delivery status.

Search indexes and recommendation metadata can be added later without changing acquisition or Telegram delivery semantics.
