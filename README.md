# tgBot

tgBot is a Telegram media acquisition and delivery system. Its first product milestone is deliberately narrow: accept a user-supplied media URL, acquire the file, and deliver it through a dedicated Telegram delivery bot.

The project is a Go/Python monorepo. Laravel Go owns orchestration, persistence, Telegram bot identities, durable queueing, and one-time handoff. The existing Python downloader remains the acquisition engine; it is not being rewritten as part of the initial migration.

## Product boundary

- **Requester bot:** accepts the URL, creates a durable download job, and returns a deep link to the delivery bot. It never sends media.
- **Delivery bot:** handles /start token, redeems a one-time handoff, and is the only bot that sends the file.
- **Go backend:** owns the database, queue, job lifecycle, handoffs, and Telegram updates.
- **Python processing:** retained yt-dlp/FFmpeg machinery, called as a child process through Laravel Go's Process API.
- **Telegram delivery cache:** stores file_id per bot identity. A file ID from one bot is never reused as another bot's cache entry.

The initial flow is:

    Requester Bot
        |
        | URL
        v
    Go Backend ---- MariaDB / Database Queue
        |
        v
    Go Queue Worker ---- Process API ---- Python Downloader ---- yt-dlp / FFmpeg
        |
        v
    Shared staging volume
        |
        v
    Local Telegram Bot API Server
        |
        v
    Delivery Bot ---- Telegram file_id cache

The handoff is a short-lived bearer capability so a user can redeem it from another Telegram account or share it with a friend. The token is cryptographically random, stored only as a hash, and atomically consumed once. The database records both requester and redeemer IDs for audit.

## Scope

**Initial scope:** URL-based media download, audio/video processing, temporary staging, two Telegram bot identities, one-time handoff, durable queue, and file delivery.

**Later scope:** search, media discovery, source resolution, recommendations, crawler strategies, and a richer media catalog. The initial schema separates canonical media identity, source URLs, file representations, and Telegram delivery references so those features can be added without redesigning the downloader or handoff.

## Repository layout

- backend/ — Laravel Go backend.
- src/ — preserved Python downloader and legacy aiogram runtime.
- processing/ — Python CLI boundary called by the Go worker.
- docker/ — dedicated API and worker images.
- docs/ — migration notes and operational decisions.

The migration is incremental. Existing Python download behavior and its tests are preserved while the Go backend is introduced.

## Prototype safety envelope

The initial deployment profile is hard-limited to 640 MiB and 0.40 vCPU across its four containers. Validate the target host's available headroom before deployment:

| Container | RAM | CPU |
|---|---:|---:|
| Backend API | 96 MiB | 0.05 |
| MariaDB 11 | 192 MiB | 0.10 |
| Queue worker | 256 MiB | 0.20 |
| Local Bot API Server | 96 MiB | 0.05 |

Only one media job runs at a time. The global pending queue is capped at four jobs, per-user limits default to two active jobs and ten requests per hour, and staging is capped at 3 GB. Playwright/Chromium and custom extractor plugins are disabled. These limits apply to this application's containers; other host workloads are managed independently.


## Container images

The production Compose file references two GHCR images built by GitHub Actions:

- ghcr.io/jooya98/tg-bot-api
- ghcr.io/jooya98/tg-bot-worker

The API image contains only the Go application. The Worker image contains the same Go application plus the retained Python downloader, yt-dlp, and FFmpeg. The target host pulls these images; it does not build them locally.

Legacy aiogram handlers remain under src/ for compatibility and regression coverage; the new Compose deployment does not start the old bot runtime.

The new docker-compose.yml starts four services: MariaDB, Local Telegram Bot API Server, Go API/pollers, and the Go queue worker. Database and Bot API ports are not published to the host. The Worker and Local Bot API Server share a named staging volume; the API server mounts it read-only.

## Development

Python regression tests:

    uv venv --python 3.13 .venv
    uv pip install --python .venv/bin/python -r requirements-dev.txt
    .venv/bin/python -m pytest -q

The Go backend requires Go 1.27 or newer. See backend/README.md after the Laravel Go application is generated.

## Configuration and security

Runtime configuration comes from the repository-root .env file. Start with .env.example; never commit .env, Telegram bot tokens, Telegram API credentials, cookie jars, database passwords, or database dumps.

The Python child process is launched with a restricted environment (WithoutInheritingEnv() in Go and PYTHON_DOTENV_DISABLED=1), receives no Telegram Bot Token, and does not execute user-supplied extractor plugins in the prototype. URL validation rejects local and private destinations; network egress controls remain part of the deployment hardening checklist.

The bot remains open for friends and alternate test accounts during the prototype. Per-user and global rate limits, file-size limits, queue concurrency, and staging cleanup still apply.

## Deployment readiness

Production deployment is a separate approved step. No production database, container, migration, or host service should be changed until the exact commands are presented and approved.

Encrypted daily off-host database backups, plus a verified restore test, are required before real-user rollout.
