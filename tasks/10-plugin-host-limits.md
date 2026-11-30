# Wasm plugins: keep REST routes in their namespace, apply storage quotas to transients/options, scope core jobs

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/10-plugin-host-limits.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Three host functions do not apply the per-plugin boundaries the plugin documentation describes.

## Where (v0.6.3 / main)

- REST namespace: `internal/plugins/abi_ext.go` `compileRestRoute` / `hostRegisterRestRoute` (comment at lines 63-66 says the wrapper exists so a pattern cannot capture other plugins' routes); `internal/plugins/manifest.go` `reservedSlugs`
- Quotas: `abi_ext.go` `hostTransientSet`, `abi.go` `hostUpdateOption`; `internal/server/plugins_host.go` `TransientSet`, `internal/server/plugins.go` `UpdateOption`; `internal/settings/settings.go` `Store.Set` (options are autoloaded)
- Jobs: `abi.go` `hostAddHook`; `internal/server/scheduler.go` `runJob`; `internal/server/backup_schedule.go` `bmgrRegisterSchedule` (ownerless core job); `plugins_host.go` `authorizePostWrite`

## Current behavior

- A route pattern can match paths outside `/<own-namespace>/...` (prefix-sharing namespaces such as `shop` vs `shop-extra`, and reserved/core namespaces).
- Transients and options are not counted by the per-plugin storage quota, and option values have no size check, although the README says options have size checks; options are loaded into every instance's settings cache.
- An ownerless core job dispatches every plugin subscribed to that hook in the elevated scheduled-event scope, so a plugin without the `cron` permission gets the write rights that scope grants.

## Expected behavior

- Route patterns match only `/<namespace>/` + rest (exact segment boundary); reserved namespaces are refused at registration.
- One per-plugin quota covers storage, transients and options; option values have the documented size limit.
- A job runs callbacks of its owner only: plugin-scheduled events go to the scheduling plugin, ownerless core jobs run core callbacks only.

## Suggested approach

- Anchor the compiled regexp as `^/` + QuoteMeta(namespace) + `/(?:` + pattern + `)$` and refuse namespaces in `reservedSlugs`.
- Route `TransientSet` and `UpdateOption` through the same quota accounting as plugin storage; add the value size check.
- In `runJob`, when the job has no owner, skip plugin hook subscribers (or require the `cron` permission and the plugin's own events).

## Tests to add (fail on main, pass with the change)

- Plugin tests: a pattern that would match `/<other-ns>/x` does not; a reserved namespace is refused.
- Many transients/options from one plugin hit the quota error; an oversized option value is refused.
- Ownerless core job does not call a plugin's hook callback; the plugin's own scheduled event still runs.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
