# Pursae Headless: enforce publish permission on every save path; re-check WebSocket credentials

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/20-headless-publish-rules.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

0.6.3 made a REST create that publishes require the `update` permission; other paths that store published entries, and the WebSocket transport, do not follow the same rules.

## Where (v0.6.3 / main)

- GraphQL: `internal/server/headlessgo_gqlschema.go` `hgGQLExec.mutation` (`create<Type>(status: PUBLISHED)`), `headlessgo_graphql.go` `hgGQLExec.run`
- Admin Content Manager: `internal/server/headlessgo_admin.go` `hgAdminCaps` save_entry; `headlessgo_entries.go` `hgSaveEntryOnce` (types without draft & publish; `publish` field omitted); docs/headlessgo-features.md: publishing needs `publish_posts`
- Preview secret: `headlessgo_admin.go` `hgAdminEntry`, `headlessgo_tokens.go` `hgPreviewURL` (site-wide secret printed in the entry form for every `edit_posts` user)
- WebSocket: `internal/server/headlessgo_ws.go` `hgWSConn.serve`, `init`, `subscribe` (credential resolved once at init)

## Current behavior

- Create-only callers publish through GraphQL; a contributor's save of a type without draft & publish stores a live entry; the site-wide preview secret is shown to contributors; an open WebSocket keeps running queries/mutations after its token is deleted/regenerated or a user JWT is invalidated.

## Expected behavior

- A create that publishes needs `update` on every transport; create-only callers store drafts or get 'Forbidden access'.
- Saving an entry of a type without draft & publish needs `publish_posts` (otherwise refused).
- The entry form shows a preview link built server-side per request (or a short-lived per-entry token), not the site-wide secret, to users without `publish_posts`/`manage_options`.
- The WebSocket re-resolves the credential per operation (and periodically for running subscriptions) and closes with 4403 when it is no longer valid.

## Suggested approach

- Move the publish rule into the shared entry-save function so REST, GraphQL and admin use it; for preview use `hgPreviewURL` with a signed, expiring per-entry value; in `hgWSConn` keep the raw credential and call the same resolver REST uses before each `subscribe`/operation.

## Tests to add (fail on main, pass with the change)

- GraphQL create with `status: PUBLISHED` by a create-only token → error, no published entry.
- Contributor saves a no-draft type → refused; editor → stored.
- Entry form HTML for a contributor does not contain the site preview secret.
- WebSocket: delete the token, send another operation → error/close 4403.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
