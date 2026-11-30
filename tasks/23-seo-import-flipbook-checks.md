# Validate SEO settings import fields; check flipbook ownership on publish through the QR route

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/23-seo-import-flipbook-checks.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Two features accept data that their own screens would refuse.

## Where (v0.6.3 / main)

- SEO: `internal/server/seogo_admin.go` `seogoToolsPost` case `import_settings`, `seogoImportOptions`; Role Manager page gated on `seogo_role_manager`; RSS tab filters markup with `seogoCheckRaw` unless `unfiltered_html`
- Flipbook: `internal/server/flipbook.go` `flipbookRoute` (QR route), `flipbookVisible`, `flipbookInPublishedPost`; render path rule `flipbookContent` and `TestFlipbookEmbedNeedsOwner`

## Current behavior

- A `seogo_general` user's settings import changes Role Manager grants and stores unfiltered RSS before/after markup.
- An author who embeds another user's draft flipbook id in a published post makes that book public through the QR route.

## Expected behavior

- Import applies each field only with the authority its own screen needs: roles only with `seogo_role_manager` (or `manage_options`), RSS texts KSES-filtered without `unfiltered_html`.
- An unpublished flipbook becomes public only through a published post whose author may edit the book, on every route.

## Suggested approach

- In `seogoImportOptions` drop/ignore protected keys for actors without the capability and run RSS texts through the same filter as the RSS tab.
- In `flipbookInPublishedPost`/`flipbookVisible` require that the embedding post's author can edit the book (same check as `flipbookContent`).

## Tests to add (fail on main, pass with the change)

- Import JSON with changed roles and markup as a `seogo_general` user → roles unchanged, markup filtered; administrator import keeps them.
- Author B embeds author A's draft book → QR route answers 404; A's own post → book visible.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
