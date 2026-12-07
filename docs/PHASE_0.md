# Project Phase Record

## Phase 0 — Bootstrap (complete)

Phase 0 established the original Python codebase as the foundation and retained its useful media-acquisition runtime.

The preserved runtime includes aiogram integration, yt-dlp, FFmpeg processing, the optional browser fallback, download progress, cancellation, retry handling, Docker packaging, and regression tests.

The legacy aiogram modules remain in the source tree for compatibility and regression coverage.

## Phase 1 — Go orchestration and Telegram delivery (in progress)

### Confirmed decisions

- Keep Go and Python together as a single monorepo.
- Use Laravel Go despite its Beta status.
- Preserve the downloader; do not rewrite it as a Go implementation.
- Use MariaDB 11 and Laravel Database Queue.
- Use Laravel Go Process API to call Python and other local tools. Do not introduce a second multilingual queue.
- Use WithoutInheritingEnv() and pass only the child process's explicit environment allowlist.
- Run one independent Local Telegram Bot API Server container for both bot identities.
- Keep the requester bot from sending files; only the dedicated delivery bot delivers media.
- Cache Telegram file_id separately for each bot identity.
- Use one-time bearer handoff tokens so friends and alternate test accounts can redeem downloads.
- Preserve an extensible media schema for later search and catalog functionality.

### Implementation milestones

1. **Backend foundation:** Laravel Go app, MariaDB driver configuration, migrations, durable job queue, and Telegram update routing.
2. **Processing integration:** Python CLI adapter, Process API invocation, existing downloader regression suite, shared staging volume, and one Local Bot API Server.
3. **Media/handoff persistence:** canonical media and representation schema, bot-scoped file_id cache, one-time handoff state, expiry cleanup, and operational backup plan.

### Prototype resource envelope

The initial deployment profile is limited to 640 MiB RAM and 0.40 vCPU across Backend API, MariaDB, Worker, and Local Bot API Server. Worker concurrency is one. Browser automation and custom extractor plugins are disabled.

### Deployment gate

All production-side changes are presented as exact commands and require approval before execution. Encrypted daily off-host backups and a successful restore test are mandatory before admitting real users.
