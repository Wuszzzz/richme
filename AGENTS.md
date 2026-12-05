# Development

- Runtime is Go + SQLite and static H5 served by Go. Node.js is used only by tests. Android is a WebView shell.
- Keep real databases, attachments, exports, API keys, passwords and private host configuration out of Git. Use synthetic data in tests.
- Preserve existing work. Before committing and pushing, fetch/pull the target branch, merge existing local changes without losing them, run the appropriate checks, then push. Synchronize again if the remote changes; do not force-push over other work.
- Keep API idempotency, revision checks, book isolation, permissions and migration compatibility when changing financial workflows.
- Run frontend tests with `npm ci && npm test`; run Go tests and vet from `server-go`. CI performs Docker verification on Linux.
- Public SVG account symbols are original monograms, not official institution logos. Do not add extracted third-party application artwork or private migration keys.
