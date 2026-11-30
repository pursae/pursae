# Do not enable payment gateways as a side effect of demo content import

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/11-demo-import-gateways.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Importing a theme's demo store switches on the 'Test payments' gateway, which approves orders without a payment provider, and 'Remove demo content' does not switch it off.

## Where (v0.6.3 / main)

- `internal/server/theme_install.go` `themeInstallAction`; `internal/server/theme_demo.go` `importDemoRun`
- `internal/server/goo_demo.go` `gooImportDemo`, `gooRemoveDemo`
- `internal/server/goo_gateways.go` `gooTestGateway.Available`

## Current behavior

- After a demo import, anonymous visitors can complete checkout with the test gateway on a store that may go live; removing the demo leaves the setting changed.

## Expected behavior

- A demo import does not change payment gateway settings (or records the previous values and `gooRemoveDemo` restores them).
- The test gateway is offered only to administrators, or only while the store is explicitly in a test/coming-soon mode.

## Suggested approach

- Remove gateway enabling from `gooImportDemo` (show a notice suggesting it instead), or store the previous gateway settings in the demo marker and restore them in `gooRemoveDemo`.
- In `gooTestGateway.Available`, require `manage_woocommerce` for the current user unless an explicit store test mode is on.

## Tests to add (fail on main, pass with the change)

- Import demo → test gateway setting unchanged (or restored after Remove demo content).
- Anonymous checkout does not list the test gateway; an administrator still can use it.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
