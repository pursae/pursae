# Backup restore: decide table parts on the server and keep site options in SQL

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/06-backup-restore-plan.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Backup Manager's restore relies on two values from the archive that the site should decide itself.

## Where (v0.6.3 / main)

- `internal/server/backup_engine.go` `bmgrManifestOf` (reads `manifest.json`), `bmgrMakePlan` (`chosen[t.Category]`)
- `internal/server/backup_admin.go` `bmgrManifestCats`, `bmgrRestoreView` (screen uses the archive's labels); `cli_ops_site.go` uses `bmgrManifestCats` too
- `internal/server/backup.go` `bmgrCategoryOf` (the site's authoritative map; not used on restore), `bmgrKeepSettings`
- `internal/server/backup_db.go` `bmgrRestoreDB` (Go `json.Unmarshal` decides kept keys; raw lines joined into one JSON array for `jsonb_populate_recordset`)

## Current behavior

- Tables are selected by the `category` label stored in the archive; an archive listing a table under another part has it replaced when only that part is ticked (e.g. 'Media library' replacing `users`). `manifest.json` is outside the archive checksums.
- A settings line whose key also appears in another letter case, or a line holding two objects, makes PostgreSQL insert an option from `bmgrKeepSettings` that the site does not have (e.g. the remote storage setting).

## Expected behavior

- A table's part is always `bmgrCategoryOf(table)` for the plan, the restore screen and the CLI; the plan notes tables the archive labels differently.
- Kept options are never written by a restore, filtered on the rows PostgreSQL parsed.
- Each archive line is exactly one JSON object; anything else stops the restore with an error.

## Suggested approach

- In `bmgrManifestOf`, overwrite each table's category with `bmgrCategoryOf(name)` and record `Relabelled []string` (`json:"-"`); add plan notes in `bmgrMakePlan`.
- For `settings`, build the insert as `... FROM jsonb_populate_recordset(NULL::settings, $1::jsonb) AS r WHERE r.key <> ALL($2)` with `bmgrKeepSettings`.
- Add `bmgrOneObject(line)` = starts with `{` and `json.Valid`; return an error otherwise.

## Tests to add (fail on main, pass with the change)

- Use `bmgrRunBackup` / `bmgrRunRestore` and `bmgrRewriteArchive` (backup_r2_test.go).
- Relabel the users tables as `media` in the manifest; restore only `media`; a display name changed after the backup stays; `bmgrManifestCats` lists `users`.
- Remove the remote storage option from the site; restore a settings archive with an added line carrying the key twice in different case → option absent; a line with two objects → restore error, option absent.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
