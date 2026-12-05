## What and why

<!-- What this changes, and the problem it solves. Link the issue: Fixes #123. -->

## How it was tested

<!-- Commands you ran (make test, make lint, make e2e, …) and what you checked by hand. -->

## Checklist

- [ ] `gofmt`, `go vet` and `make lint` are clean
- [ ] Tests added or updated for the change
- [ ] Schema changes follow [the migration rules](../docs/developer/getting-started/upgrading.md#schema-changes)
- [ ] Database changes work on PostgreSQL and SQLite (`make test-pg` and `make test-sqlite`; a migration has its `migrations_sqlite/` twin)
- [ ] Docs updated (`docs/`) where behavior or configuration changed
- [ ] A line under `## [Unreleased]` in `CHANGELOG.md` if users will notice the change
