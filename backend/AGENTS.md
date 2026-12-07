# Backend contributor guidance

- This is a Laravel Go API/worker service, not an Inertia or session-authenticated web application.
- MariaDB 11 is the deployment database. SQLite is registered only for local development and automated tests.
- Laravel Database Queue is the only durable queue.
- The requester and delivery bots are separate identities. The requester never sends media.
- The Python downloader in the repository root remains the acquisition engine. Do not rewrite it during this migration.
- Invoke Python through Laravel Go Process API with WithoutInheritingEnv(), an explicit PATH, and PYTHON_DOTENV_DISABLED=1.
- Never pass bot tokens, database credentials, cookie jars, or APP_KEY into the Python child environment.
- Do not put user-supplied URLs in logs, process arguments, queue payloads, or plaintext database columns.
- Keep all runtime paths, URLs, hostnames, volume names, ports, and resource limits configurable through environment variables.
- Run gofmt, go test ./..., and go vet ./... before completing a code change.
- Do not run deployment migrations, create production databases, or change server containers from this repository without explicit approval.
