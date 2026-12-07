# Contributing to tgBot

## Project architecture

tgBot is a Go/Python monorepo. The Go backend owns orchestration, persistence, the durable Laravel database queue, Telegram bot identities, and handoff coordination. The existing Python downloader under src/ is retained as the media acquisition engine.

The requester bot never sends media. Only the dedicated delivery bot delivers files after redeeming a short-lived, single-use deep link. Telegram file_id values are cached per bot identity.

## Development checks

Python regression tests:

    uv venv --python 3.13 .venv
    uv pip install --python .venv/bin/python -r requirements-dev.txt
    .venv/bin/python -m pytest -q

Go checks (Go 1.27 or newer):

    cd backend
    gofmt -w .
    go test ./...
    go vet ./...

## Processing boundary

The Go Worker invokes processing.python_media using Laravel Go's Process API. Requests are passed over stdin, never as command-line URL arguments. The process must use WithoutInheritingEnv() and pass an explicit allowlist. Do not pass APP_KEY, bot tokens, database credentials, cookie jars, or .env to Python.

## Resource envelope

The initial deployment profile is limited to 640 MiB and 0.40 vCPU across API, MariaDB, Worker, and Local Bot API Server. Only one media job runs at a time; the global pending queue is capped at four jobs and staging at 3 GB. Browser automation and custom extractor plugins stay disabled.

## Source control and deployment rules

Keep .env, bot tokens, database credentials, cookie jars, private configuration, and runtime data out of source control and build contexts.

Production deployment and database migrations require review of the exact commands, resource impact, backup state, and rollback path before execution.
