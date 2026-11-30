# Serve non-JSON Wasm plugin REST responses with a restrictive document policy

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/09-plugin-rest-content-types.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

A Wasm plugin with only the `rest:routes` permission can answer its REST routes with any content type. `text/html` gets the CSP `sandbox`, but XML document types (`text/xml`, `application/xml`, `application/xhtml+xml`, `image/svg+xml`) render as active documents in the site's origin.

## Where (v0.6.3 / main)

- `internal/plugins/abi_ext.go` `hostRegisterRestRoute`; `internal/plugins/registrations.go` `Plugin.ServeRest`
- `internal/server/plugins_host.go` `servePluginRest`; `internal/server/server.go` `securityHeaders` (non-admin branch)
- Permission model: `content:html` is the permission for page markup (docs/developer/plugins)

## Current behavior

- XML-family documents from a plugin route are rendered by the browser as active documents in the site origin.

## Expected behavior

- Every non-JSON response of a plugin REST route gets `Content-Security-Policy: sandbox; default-src 'none'` and `X-Content-Type-Options: nosniff`, unless the plugin holds `content:html` (then the current rules apply).
- Alternatively: allow-list plain types (`application/json`, `text/plain`, `text/csv`, images except SVG, `application/octet-stream`) and send everything else as `application/octet-stream` with `Content-Disposition: attachment`.

## Suggested approach

- Decide the header in `servePluginRest` after the plugin answers, based on the media type parsed with `mime.ParseMediaType` (case and parameters normalized).

## Tests to add (fail on main, pass with the change)

- Test plugin (examples or a fixture `.wasm` used by the plugin tests) returning `text/xml`, `application/xhtml+xml`, `image/svg+xml`, `text/html`, `application/json`: non-JSON responses carry the sandbox header; JSON is unchanged; with `content:html` the current behavior stays.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
