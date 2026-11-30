# Apply the role hierarchy to every action on another user's account

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/13-user-edit-hierarchy.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Users with `edit_users`/`delete_users` but without `manage_options` (delegated user managers) can change role assignments only within the hierarchy (`actorMayGiveRole`, `actorMayEditUserRoles`), but other actions on a higher-ranked account skip that rule.

## Where (v0.6.3 / main)

- `internal/server/admin_profile.go` `userEdit`, `saveUser` (e-mail, password, Application Passwords, delete)
- Hierarchy helpers: `actorMayGiveRole`, `actorMayEditUserRoles`; REST equivalents in `rest_misc.go` `saveUser` / delete user

## Current behavior

- A delegated manager can change an administrator's e-mail or password, create an Application Password for them, or delete them.

## Expected behavior

- An actor without `manage_options` cannot change e-mail/password, create or revoke credentials, or delete a user whose current role is above the actor's; equal or lower users stay editable. Same rule on the admin screens and REST.

## Suggested approach

- Add one helper `actorMayManageUser(actor, target)` built on the existing hierarchy check and call it at the top of each action (profile save fields, application-password create/revoke, delete, REST user update/delete).

## Tests to add (fail on main, pass with the change)

- Delegated manager vs administrator: e-mail/password change, app-password creation and delete are refused (403 / notice) and nothing changes; vs subscriber: allowed. Administrator unaffected.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
