# Development and deployment

## Current implementation boundary

tgBot is being developed as a Go/Python monorepo. The Go application owns Telegram update handling, persistence, the durable database queue, and handoff coordination. The existing Python downloader remains in src/ and is invoked through the Python CLI adapter under processing/.

The requester bot never sends media. It returns a one-time deep link to the delivery bot. The delivery bot is the only bot identity that sends the downloaded file.

## Local development environment

Required tools: Go 1.27 or newer, Python 3.13, uv or pip, FFmpeg, and Git.

The Python regression suite can run independently:

    uv venv --python 3.13 .venv
    uv pip install --python .venv/bin/python -r requirements-dev.txt
    .venv/bin/python -m pytest -q

The initial downloader concurrency is limited through CONCURRENT_FRAGMENTS=4. The optional Playwright package and Chromium are not required for the initial prototype tests or deployment runtime. Browser fallback and user-supplied plugins remain disabled in the initial deployment profile.

For the Go application, see backend/README.md and its go.mod after generation. Do not copy production .env files into development or Git.

## Environment configuration

Runtime configuration is held in the repository-root .env file. backend/.env points to the same file for local Laravel Go execution. Start from .env.example, then provide your own bot tokens, Telegram API credentials, and MariaDB credentials locally.

Never commit .env, cookie files, database dumps, or Telegram credentials. The delivery bot token is kept outside Git and is not passed to the Python downloader process.

All container paths, volume names, URLs, ports, resource envelopes, and database connection values are supplied through environment variables. Machine-specific paths and private-network endpoints are not hard-coded in application configuration.

For Compose deployment, set APP_KEY, both bot tokens, TELEGRAM_API_ID, TELEGRAM_API_HASH, INTERNAL_API_TOKEN, MARIADB_PASSWORD, and MARIADB_ROOT_PASSWORD in the private .env file. DATABASE_URL must use the same MariaDB user, password, and database as the MARIADB_* values. Use URL-safe passwords (hex strings are suitable) so the URL does not need escaping. Never put these values in image build arguments or GitHub Actions logs.


## Initial deployment profile

The initial deployment profile is intentionally limited to:

| Container | RAM limit | CPU limit |
|---|---:|---:|
| Backend API | 96 MiB | 0.05 |
| MariaDB 11 | 192 MiB | 0.10 |
| Queue worker | 256 MiB | 0.20 |
| Local Telegram Bot API Server | 96 MiB | 0.05 |

Only one media job runs at a time. Chromium, Playwright fallback, and custom extractor plugins stay disabled. These limits apply to this application's containers; other host workloads are managed independently.

The global pending queue is capped at four jobs, per-user limits default to two active jobs and ten requests per hour, and the staging volume is capped at 3 GB. The API and Worker images are pulled from GHCR. MariaDB and Local Bot API ports are not published to the host. The Worker mounts staging read/write; the Local Bot API Server mounts the same named volume read-only.


Telegram media sends use TELEGRAM_SEND_TIMEOUT_SECONDS (default 7200 seconds). Ambiguous delivery outcomes stay claimed to avoid duplicate sends; a definite Telegram API rejection can release the handoff for retry.

Before any production change, the exact Compose, database, volume, image-pull, Bot API migration, and schema-migration commands must be reviewed and approved. Do not use this document as authorization to deploy.

Before switching either Telegram bot from the cloud Bot API to the Local Bot API, inspect getWebhookInfo for that bot. If a webhook is configured, its removal and the Bot API logOut operation must be included in the approved migration commands; the application does not silently delete existing webhook configuration.

## Backups and real-user readiness

Before the service is shared beyond prototype testing, configure encrypted daily off-host MariaDB backups and perform a documented restore test. This is a release-readiness requirement, not a blocker for local development.
