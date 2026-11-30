# Redact every URL credential in the access log

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/19-access-log-redaction.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

The access log redacts some query parameters (e.g. `key=`), but Pursae puts other credentials in URLs.

## Where (v0.6.3 / main)

- `internal/server/server.go` / access log middleware (`accessLog`) and its redaction list
- URL credentials: order key `k=` in `goo_gateway_pay.go` `gooPayURL`, `gooPayStart`; forum verification key in `forum_mail.go` `forumVerifyLink` / `forum_account.go` `forumVerifyGet` (path segment); maintenance direct-access key; Pixel feed token; bare keys without `=`

## Current behavior

- Log lines contain order keys passed as `k=`, path-embedded tokens and bare query keys in clear text, which give guest order data and forum sign-in to whoever reads the log.

## Expected behavior

- Every credential Pursae places in a URL is replaced by `redacted` in the logged line, whatever the parameter name (`key`, `k`, token names), position (query or path) or shape (bare key).

## Suggested approach

- Keep one list of credential parameter names and path patterns next to the URL builders; redact query values case-insensitively and known path segments (e.g. `/forums/verify/<token>`); redact a whole bare query when it matches a key pattern; add a test that builds each URL with its real builder and checks the log line.

## Tests to add (fail on main, pass with the change)

- For each builder (pay URL, forum verify link, maintenance link, feed token): request it through the router with the access log captured; the secret does not appear, `redacted` does.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
