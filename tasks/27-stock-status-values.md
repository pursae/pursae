# Restrict product stock status to known values and escape it on output

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/27-stock-status-values.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Stock status is an enum in WooCommerce (`instock`, `outofstock`, `onbackorder`), but any string is stored and the admin Stock column prints it raw.

## Where (v0.6.3 / main)

- `internal/server/goo_rest_v3_products.go` `gooV3ApplyProduct`; `internal/server/goo_admin_catalog_edit.go` `gooProductSave`; `internal/server/goo_product.go` `gooNormalizeProduct`
- `internal/server/goo_admin_products.go` `gooStockHTML` (class attribute escaped, label printed raw)

## Current behavior

- A Commerce- or Content-scoped credential can store markup in `stock_status` that renders on the wp-admin All Products list.

## Expected behavior

- Writes with an unknown stock status are rejected (REST 400) or normalized; the Stock column prints only the label of a known value, escaped.

## Suggested approach

- Validate in `gooNormalizeProduct` (single place for REST, admin, import); map value → label in `gooStockHTML` and escape.

## Tests to add (fail on main, pass with the change)

- wc/v3 product update with `stock_status: "<b data-x=1>"` → 400, value unchanged; a value set directly in the DB renders escaped (or as the default label) in the list.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
