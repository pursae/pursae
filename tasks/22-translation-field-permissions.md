# Check edit permission on translation sync, string deletion and custom-field saves

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/22-translation-field-permissions.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Several Multi Language and Custom Fields write paths change posts or strings the acting user may not edit.

## Where (v0.6.3 / main)

- ACF save sync: `internal/server/acfgo_screens.go` `acfgoSaveScreen` / `save`, `acfgo.go` `acfgoMiddleware`; rule stated in `golylang_sync.go` (copy fields only onto translations the user may edit)
- Security gate: `server.go` `requireLogin` → `adminsecGate`; `acfgoMiddleware` handles the POST before the gate (docs/adminsecgo-features.md: blocked sessions only reach Users > Security)
- wp/v2 `translations[lang]`: `internal/server/rest_posts.go` `savePost`, `golylang_rest.go` `pllRESTTranslations`, `golylang_sync.go` `golylangSaved` (admin-ajax unlink already answers 403, `TestGolylangUnlinkRequiresEditPost`)
- Strings: `internal/server/golylang_strings.go` `pllStringsSave`, `golylang_strtable.go` `pllDeleteStrings`, `pllCleanStrings` (docs/golylang-features.md: `translate_{lang}` is one language only)

## Current behavior

- An author's custom-field save overwrites synchronized fields on a linked translation the author cannot edit; a request without a resolvable actor is treated as trusted.
- Custom-field values are stored for a session the security gate still blocks.
- Setting `translations[lang]` on a post drops another author's post out of its translation group.
- A one-language translator deletes other languages' strings through Delete and Clean.

## Expected behavior

- Sync writes only to translations the user may edit; no actor → no sync.
- The custom-field POST handler runs after the security gate (or applies it).
- Linking/unlinking through REST requires `edit_post` on every affected partner (403 otherwise).
- Delete/Clean of strings requires `manage_translations`/`manage_options`, or is limited to the translator's language.

## Suggested approach

- Apply `u.Can("edit_post", partner)` in the ACF sync loop and fail closed when the actor is nil; call `adminsecGate` in `acfgoMiddleware` before saving; reuse the admin-ajax unlink check in `pllRESTTranslations`; gate delete/clean actions by capability.

## Tests to add (fail on main, pass with the change)

- One test per path with author A / author B posts or a one-language translator; each forbidden write leaves data unchanged and the allowed variant still works.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
