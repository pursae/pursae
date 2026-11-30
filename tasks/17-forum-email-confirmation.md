# Bind forum e-mail confirmation keys to the address they were sent to

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/17-forum-email-confirmation.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

A forum confirmation key proves the address only if it is tied to that address. Registration and e-mail change store a key hash; the verify step does not check that the account's address is still the mailed one.

## Where (v0.6.3 / main)

- `internal/server/forum_account.go` `forumRegisterPost`, `forumVerifyGet`; `internal/server/forum_account_more.go` `forumChangeEmailPost`; `internal/server/forum_mail.go` `forumSendVerify`

## Current behavior

- If the address changes between mailing and verification, the old key still marks the account verified (`forum_email_verified`) and clears `forum_unverified` for an address nobody proved.

## Expected behavior

- The key covers the address: verification succeeds only when the account's current address equals the mailed one and the stored key hash is unchanged, in one atomic update; changing the address invalidates the old key.

## Suggested approach

- Store `hash(key + "\n" + lower(email))` (or the address next to the hash) and verify with `UPDATE ... WHERE id=$1 AND email=$2 AND meta->>'forum_verify'=$3`; rotate/clear the key in `forumChangeEmailPost`.

## Tests to add (fail on main, pass with the change)

- Register (key A mailed to x), change e-mail to y, open key A → not verified, `forum_unverified` stays; key for y works.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
