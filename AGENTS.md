# Contributor guidance

## Architecture

- The Go application owns orchestration, persistence, Telegram bot identities, job scheduling, and handoff state.
- The existing Python downloader under src/ is retained. Do not rewrite or move it while building the Go backend.
- Python is invoked as a child process through Laravel Go's Process API; it is not an independent queue service.
- The requester bot must never send media. The delivery bot is the only identity that sends files.
- Cache Telegram file_id values per bot identity.

## Security

- Never commit .env, bot tokens, database credentials, cookie jars, or deployment configuration.
- Never print or log tokens, passwords, full Telegram API URLs, or user-supplied URLs that may contain credentials.
- Process API calls that invoke Python must use WithoutInheritingEnv() and pass only required variables, including a controlled PATH and PYTHON_DOTENV_DISABLED=1.
- Pass external input through stdin or structured APIs. Never interpolate user input into shell commands or process arguments.
- Keep URL validation and private-address/metadata blocking in the acquisition path.
- Keep extractor plugins and browser automation disabled in the initial deployment profile.

## Development

- Use Go 1.27 or newer for Laravel Go.
- Run Go formatting and go test ./... from backend/.
- Run the existing Python suite with the project's test dependencies; Playwright is optional and is not required for the baseline suite.
- Keep infrastructure values and runtime directories configurable through .env.
- Do not deploy, migrate a production database, or change server services as part of local development.
