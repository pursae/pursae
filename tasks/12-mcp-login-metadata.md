# pursae mcp login: validate OAuth metadata endpoints and printed values

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/12-mcp-login-metadata.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

`pursae mcp login` takes the OAuth endpoints from the site's metadata and sends the authorization code, PKCE verifier and refresh token there, and prints metadata text and opens a URL without the checks the bridge path applies.

## Where (v0.6.3 / main)

- `cmd/wpgo/mcp_login.go` `runMCPLogin` (discovery, registration, authorize URL, token exchange, refresh)
- `cmd/wpgo/mcp.go` `mcpURLAllowed` (the CLI's rule for where credentials may travel; used on the bridge path, including redirects)
- `internal/cli/format.go` `Sanitize` (terminal output rule for untrusted text)

## Current behavior

- Token, registration and authorization endpoints from the metadata are used without `mcpURLAllowed`, so credentials can be sent to another origin or over plain http, and redirects are followed.
- Metadata strings are printed unescaped to the terminal, and a metadata URL is passed to the local browser opener without a scheme/origin check.

## Expected behavior

- Every endpoint that receives the code, verifier or tokens (and the discovery fetches) passes `mcpURLAllowed` and is on the same origin as the site (or an explicitly configured issuer); redirects are not followed for these requests.
- Printed metadata goes through `cli.Sanitize`; only an `https` (or allowed loopback http) URL on the site's origin is opened.

## Suggested approach

- Add a helper `mcpEndpointAllowed(site, u)` = `mcpURLAllowed(u)` and same scheme+host+port as the site; apply in discovery, registration, token and refresh; use an HTTP client with `CheckRedirect` returning an error.
- Wrap printed values with `cli.Sanitize`; validate the authorize URL before handing it to the opener.

## Tests to add (fail on main, pass with the change)

- `httptest` fake site whose metadata points the token endpoint to another origin / http → login fails before sending the code.
- Metadata with control characters → printed output contains none; authorize URL with a non-http scheme → not opened.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
