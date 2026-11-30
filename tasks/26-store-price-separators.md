# Validate store price separator settings and escape them on output

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/26-store-price-separators.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

The thousand/decimal separator settings are stored as given and inserted into price HTML without escaping.

## Where (v0.6.3 / main)

- `internal/server/goo_rest_v3_misc.go` `gooV3SettingPut` → `gooSaveSetting` (wc/v3 settings, reachable with a Commerce-scoped Application Password)
- `internal/server/goo_money.go` `gooNumberFormat` (builds the price string used in storefront and wp-admin HTML)
- Scope rule: `internal/server/app_password_scopes.go` and docs/developer/rest-api/authentication.md (raw HTML needs the themes scope or full access)

## Current behavior

- A separator value containing markup is printed as markup on storefront and admin pages.

## Expected behavior

- Separators are validated on every save path (short plain text, e.g. max 3 runes, no `<`, `>`, `&`, quotes or control characters; a non-breaking or thin space is entered as the character itself) and the formatted price escapes them when printed.

## Suggested approach

- Add a validator used by `gooSaveSetting` for the fields `price_thousand_sep` and `price_decimal_sep` (`goo_options.go`; the REST URL form adds a `woocommerce_` prefix that `gooFieldIn` strips), in one place every save path uses (`gooSetOpts` callers: `goo_admin_settings.go`, `goo_rest_v3_misc.go`, `goo_demo.go`); in `gooNumberFormat` (or the HTML wrapper) HTML-escape the separators.

## Tests to add (fail on main, pass with the change)

- PUT `/wp-json/wc/v3/settings/general/woocommerce_price_decimal_sep` with `<b data-x="1">` → 400; a value stored directly in the DB still renders escaped on the shop page and the admin product list.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
