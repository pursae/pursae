# WP to Pursae: tie migration tokens to the issuer's current rights; refuse sparse package entries

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/07-migration-token-scope.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

The import's token and package handling trust values that should be re-checked.

## Where (v0.6.3 / main)

- `internal/server/wp2p_rest.go` `wp2pAuthorize` (token branch checks hash and expiry only), `wp2pNewToken` (stores `created_by`)
- `internal/server/wp2p_import.go` `wp2pLoadRun` (imports as `created_by`, falls back to `wp2pFirstAdmin` when that user is gone)
- `internal/server/wp2p_package.go` `wp2pExtract` (writes `h.Size` bytes per entry; `archive/tar` reports the logical size of PAX sparse entries and returns zeros for holes)
- `docs/developer/operations/migrate-from-wordpress.md` (routes are for 'an administrator with manage_options and import')

## Current behavior

- A token keeps working after its issuer loses the administrator role (sessions and Application Passwords of that user are already refused), and a run whose creator was deleted imports as the first administrator.
- A package of a few kilobytes with a PAX sparse entry writes its declared size (tested: 33,554,497 bytes from a 4,173-byte package).

## Expected behavior

- The token is accepted only while its issuer exists and has `manage_options` and `import` (403 `pursae_migration_token_revoked` otherwise).
- A run loads only while its creator may import; no fallback to another account.
- Sparse entries (GNU type or `GNU.sparse.*` PAX records) are refused; an entry larger than the free disk space minus a margin is refused before writing.

## Suggested approach

- Add `wp2pMayImport(ctx, id)` and call it in the token branch of `wp2pAuthorize`; in `wp2pLoadRun` replace the fallback with an error and drop the then-unused `wp2pFirstAdmin`.
- Add `wp2pSparse(h)` and a check with `bmgrFreeBytes(dir)` before creating each file. Note: `tar.Writer` drops `GNU.sparse` records, so the test builds the tar blocks by hand.

## Tests to add (fail on main, pass with the change)

- Token of a second administrator, then `store.SetUserRoles(..., "subscriber")`: `migrate/start` → 403, another administrator's token → 200, `wp2pLoadRun` of the issuer's run → error.
- Hand-built ustar stream with an `x` header holding `GNU.sparse.*` (size 32 MiB, one stored byte), sealed with `newWP2PWriter`: `wp2pExtract` returns an error and writes at most a few KB.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
