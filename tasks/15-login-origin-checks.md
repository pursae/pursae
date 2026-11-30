# Refuse cross-site POSTs on every login form (second-factor step, store account, forum)

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/15-login-origin-checks.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

`/wp-login` refuses a POST the browser marks as cross-site ('another site's page must not sign the visitor in to an account of its choosing', `login.go`; `TestLoginRefusesCrossSitePost`). Other forms that create a session do not.

## Where (v0.6.3 / main)

- `internal/server/adminsec_login.go` `adminsecChallengePost` → `asFinishLogin` (second-factor step)
- `internal/server/goo_front_account.go` `gooLoginPost` (and the register form), reached from `goo_front_cart.go` `gooHandlePost`; nonce built in `gooLoginFormHTML`
- `internal/server/forum_account.go` `forumLoginPost`, `forumRegisterPost`; the logged-out nonce of `session.go` `Manager.nonceAt` is the same for every visitor
- Existing check to reuse: the cross-site test in `login.go` (Sec-Fetch-Site / Origin)

## Current behavior

- A page on another site can submit these forms and sign the visitor in to an account chosen by that page; the forms' tokens are shared by all logged-out visitors, so they do not prevent it.

## Expected behavior

- Every session-creating POST (password step, second-factor step, store My Account login/register, forum login/register) is refused when `Sec-Fetch-Site: cross-site` or the `Origin` is foreign, exactly like `/wp-login`.

## Suggested approach

- Extract the check from `login.go` into a helper (e.g. `refuseCrossSiteLogin(c) bool`) and call it at the top of each handler; keep it lenient for requests without these headers as `/wp-login` does.

## Tests to add (fail on main, pass with the change)

- For each form: POST with `Sec-Fetch-Site: cross-site` (and with a foreign `Origin`) → refused, no session cookie; same-origin POST → works.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
