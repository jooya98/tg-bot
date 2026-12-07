# tgBot backend

Laravel Go API and durable queue orchestration for the tgBot monorepo.

## Local development

The repository-root .env file is shared with this application through backend/.env. Configure DATABASE_URL as a local SQLite database for development, or as a MariaDB URL for deployment.

    cd backend
    go test ./...
    go run . serve

The Go application requires Go 1.27 or newer.

## Queue worker

The deployment worker uses the same application binary with Laravel's queue worker command and APP_MODE=worker. Its queue connection is the Laravel database driver.

## Processing boundary

The worker calls processing.python_media through Laravel Go's Process API. It sends a JSON request over stdin, not command-line arguments. The runner must use WithoutInheritingEnv(), set an explicit PATH, and set PYTHON_DOTENV_DISABLED=1 and TG_BOT_WORKER_MODE=true. It must not pass bot tokens, APP_KEY, or database credentials to Python.

## Database

The deployed driver is MariaDB 11. The MySQL/MariaDB driver is registered in the Laravel application. SQLite is also registered to support local tests without a MariaDB container.
