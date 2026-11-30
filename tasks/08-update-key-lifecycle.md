# Core updates: install the approved version; support signing-key expiry and revocation

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/08-update-key-lifecycle.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Two parts of the core update trust chain do not hold the guarantees the documentation describes.

## Where (v0.6.3 / main)

- `internal/server/core_update.go` `coreUpdate` (fetches the index again and installs `idx.Core.Latest`), `upgradeCore` (ignores the posted `version` of the confirm form `web/admin/templates/pages/misc.html`)
- `internal/server/core_update_auto.go` `coreAutoUpdate` (decides on `coreUpdateAvailable`, installs what the next fetch says); `rest_pursae_ops.go` update route
- `internal/server/hub_trust.go` `hubKeyEndorsement`, `hubKey.endorsed`, `coreReleaseKeys`, `pluginHubKeys`; `hub.go` `hubKey`
- Docs: `docs/developer/getting-started/upgrading.md` (auto updates: patch releases of the running minor, never a release rolled back from), `docs/developer/hub/index.md` (key rotation)

## Current behavior

- Every update path decides on one index answer and installs from another fetch; if the announced release changes in between (e.g. during the pre-update backup), the site installs a release the policy or the administrator did not approve (new minor unattended, a skipped release, a version other than the confirmed one). All installed binaries are still validly signed.
- An endorsement (`pursae-hub-key-v1\n<id>\n<pub>`) has no expiry and there is no revocation list; a key rotated out by the vendor verifies again whenever an index answer lists it with its old endorsement.

## Expected behavior

- `coreUpdate` takes the expected version and aborts when the fresh index announces another one; manual update uses the posted `version`, automatic update the version its policy checked.
- A pinned revocation list (compiled in, extendable at link time like `rootKeysLinked`) refuses listed keys for core and plugin verification.
- Optional `expires` on a key with a v2 endorsement over id, key and expiry; an expired key does not verify. v1 endorsements keep working until the vendor re-endorses.

## Suggested approach

- Change the signature to `coreUpdate(ctx, target, want string)`; compare `idx.Core.Latest` with `want` before downloading; pass `c.PostForm("version")` (validated against the index in `upgradeCore`) and `latest` from `coreAutoUpdate`; the REST route can pass a `version` parameter or "".
- Add `revokedKeysBuiltin` / `revokedKeysLinked` (base64 public keys) and check them in `endorsed`.
- Add `Expires` to `hubKey`, message `pursae-hub-key-v2\n<id>\n<pub>\n<expires>`; verify v2 when `Expires` is set, refuse after it.
- Not in this task (vendor decision): per-release signature by an offline key or several keys (threshold); note it in the PR for discussion.

## Tests to add (fail on main, pass with the change)

- Fake Manager answering a different `Latest` on the second fetch: manual update with confirmed X does not install Y; automatic update does not install a new minor or the skipped release.
- Endorsed key in the revocation list → `coreReleaseKeys` refuses it; expired v2 key → refused; valid v2 and v1 keys → accepted.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
