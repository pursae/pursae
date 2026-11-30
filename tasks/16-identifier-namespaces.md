# Keep login names and e-mail addresses from resolving to another account

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/16-identifier-namespaces.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

`UserByLoginOrEmail` resolves an identifier by login first, then e-mail, so 'nobody can shadow another account's address with a username' (`internal/store/users.go`). The reverse case is not checked: an e-mail equal to another account's e-mail-shaped login.

## Where (v0.6.3 / main)

- `internal/server/login_reset.go` `register` (self-registration), `checkResetKey`; `internal/server/login.go` login
- `internal/server/rest_misc.go` `saveUser` (own profile e-mail change with a `users`-scoped Application Password)
- `internal/store/users.go` `UserByLoginOrEmail`; the store checkout already refuses a login equal to an existing e-mail

## Current behavior

- Registering, or changing one's own e-mail, to a value equal to another account's e-mail-shaped login changes which account that identifier resolves to for password reset, and breaks that account's username sign-in or self-service recovery.

## Expected behavior

- Creating or changing an e-mail fails when the value equals (case-insensitive) another account's login; creating or changing a login fails when it equals another account's e-mail. Same in admin, REST, registration, store and forum.

## Suggested approach

- Add a store-level check (e.g. `IdentifierTaken(ctx, value, exceptID)`) covering both columns case-insensitively, and call it in every create/update path; optionally a DB constraint via migration is not needed if all paths use the check.

## Tests to add (fail on main, pass with the change)

- Existing user with login `a@example.test`: registration with e-mail `a@example.test` → refused; REST own-profile e-mail change to it → 400; login and password reset for the original account still work.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
