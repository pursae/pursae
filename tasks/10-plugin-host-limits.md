# Wasm plugins: keep REST routes in their namespace, apply storage quotas to transients/options, scope core jobs

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/10-plugin-host-limits.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Three host functions do not apply the per-plugin boundaries the plugin documentation describes.

## Where (v0.6.3 / main)

- REST namespace: `internal/plugins/abi_ext.go` `compileRestRoute` / `hostRegisterRestRoute` (comment at lines 63-66 says the wrapper exists so a pattern cannot capture other plugins' routes); `internal/plugins/manifest.go` `reservedSlugs`
- Quotas: `abi_ext.go` `hostTransientSet`, `abi.go` `hostUpdateOption`; `internal/server/plugins_host.go` `TransientSet`, `internal/server/plugins.go` `UpdateOption`; `internal/settings/settings.go` `Store.Set` (options are autoloaded)
- Jobs: `abi.go` `hostAddHook`; `internal/server/scheduler.go` `runJob`; `internal/server/backup_schedule.go` `bmgrRegisterSchedule` (ownerless core job); `plugins_host.go` `authorizePostWrite`

## Current behavior

- `compileRestRoute` builds `^/` + QuoteMeta(ns) + `(?:` + route + `)$`; a top-level `|` inside the route lets a later alternative continue right after the namespace (e.g. route `/x|-extra/y` matches `/shop-extra/y`), so a pattern can match another plugin's namespace or a core one.
- Transients and options are not counted by the per-plugin storage quota, and option values have no size check (unlike `StorageSet`, `plugins.go`); options are loaded into every instance's settings cache.
- An ownerless core job dispatches every plugin subscribed to that hook in the elevated scheduled-event scope, so a plugin without the `cron` permission gets the write rights that scope grants.

## Expected behavior

- Route patterns match only `/<namespace>/...` (exact segment boundary), whatever alternatives the pattern holds.
- One per-plugin quota covers storage, transients and options; option values have the documented size limit.
- A job runs callbacks of its owner only: plugin-scheduled events go to the scheduling plugin, ownerless core jobs run core callbacks only.

## Suggested approach

- Compile as `^/` + QuoteMeta(ns) + `/(?:` + strings.TrimPrefix(route, "/") + `)$` (routes start with `/`, so no double slash), so every alternative stays under `/ns/`.
- Route `TransientSet` and `UpdateOption` through the same quota accounting as plugin storage; add a value size limit for options (e.g. the same limit as plugin storage values).
- In `runJob`, when the job has no owner, skip plugin hook subscribers (or require the `cron` permission and the plugin's own events).

## Tests to add (fail on main, pass with the change)

- Plugin tests: route `/x|-extra/y` under namespace `shop` does not match `/shop-extra/y`; `/shop/x` still matches.
- Many transients/options from one plugin hit the quota error; an oversized option value is refused.
- Ownerless core job does not call a plugin's hook callback; the plugin's own scheduled event still runs.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
