# Escape taxonomy labels derived from the request on wp-admin term screens

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/28-taxonomy-labels.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

For `pa_*` product attribute taxonomies the term screens build labels from the `taxonomy` query parameter and print them in notices and the Screen Options form without escaping.

## Where (v0.6.3 / main)

- `internal/server/admin_terms.go` `termsList` → `renderTerms` → `termNotices`, `taxLabelsFor`; `internal/server/goocommerce.go` `gooTaxLabels`

## Current behavior

- Text from `?taxonomy=pa_...` appears as markup in the term notice and as an unescaped attribute in the Screen Options form.

## Expected behavior

- Labels come from the registered attribute taxonomy; an unknown `pa_*` taxonomy is refused like any unknown taxonomy; every label and notice is HTML-escaped.

## Suggested approach

- In `gooTaxLabels`, look up the stored attribute and return an error for unknown ones; escape labels where `termNotices` and the Screen Options template insert them.

## Tests to add (fail on main, pass with the change)

- GET `/wp-admin/edit-tags?taxonomy=pa_<b data-x=1>` as an administrator → 'invalid taxonomy' page, markup not present unescaped; a real attribute taxonomy still shows its label.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
