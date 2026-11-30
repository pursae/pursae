# Require the current password for second-factor changes; honor required passkeys on remembered devices

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/14-second-factor-changes.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Pursae Security treats re-pointing a factor as strong as turning it off (comment in `adminsec_account.go`), and several actions already ask for the current password; some do not. A role's passkey requirement is also satisfied by a remembered device.

## Where (v0.6.3 / main)

- `internal/server/adminsec_account.go` `adminsecAccount`, `asAccountAction` `totp_start` / `totp_verify` (adding/replacing TOTP) and the e-mail factor setup paths; siblings that already require the password: `totp_disable`, `backup_regen`, `mfa_send` re-point, passkey add/delete (`adminsec_passkey.go`)
- `internal/server/adminsec_login.go` `adminsecPasswordOK`, `asFinishLogin` (remembered device check); `login.go` login POST
- Docs: `docs/adminsecgo-features.md` (passkey flow asks for the current password)

## Current behavior

- A session holder can add or replace the TOTP factor without the current password, giving a lasting second factor.
- With 'passkey required' for a role, a remembered device completes a password login without a passkey.

## Expected behavior

- Adding, replacing or verifying a new TOTP secret requires the current password (same check as `totp_disable`).
- While a passkey is required, a remembered device counts only if it was earned with a passkey; adding the requirement invalidates existing remembered devices of affected users.

## Suggested approach

- Reuse the password check helper of `totp_disable` in `totp_start`/`totp_verify` and any other factor-adding action.
- Store the factor used when remembering a device; in `asFinishLogin` ignore remembered devices not earned with a passkey while the requirement applies.

## Tests to add (fail on main, pass with the change)

- Security screen: `totp_start` without/with wrong password → refused; with password → works.
- Role with required passkey + remembered device earned by TOTP → login still asks for the passkey.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
