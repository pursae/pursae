# Stop wc/v3 webhook deliveries whose owner lost access

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/21-webhook-owner-check.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

A webhook keeps the user who created it, but deliveries are sent regardless of that user's current rights.

## Where (v0.6.3 / main)

- `internal/server/goo_rest_v3_webhooks.go` `gooV3WebhookCreate` (stores the owner)
- `internal/server/goo_rest_webhooks.go` `gooWebhookOrder`, `gooWebhookFireAny`, `gooWebhookAttempt`
- Checks to reuse: `appPasswordsAvailable`, the per-resource read capability `gooV3` checks

## Current behavior

- After the owner loses `manage_woocommerce` or is deleted, the webhook keeps sending order data (customer details) to its URL.

## Expected behavior

- A delivery is made only while the owner exists, may use API credentials, and holds the read capability of the subscribed resource; otherwise the webhook is set to `disabled` and an admin notice/log entry explains why.

## Suggested approach

- Check the owner in `gooWebhookFireAny` before queueing (and again in `gooWebhookAttempt`), disable with a reason when it fails; on user deletion, disable the user's webhooks.

## Tests to add (fail on main, pass with the change)

- Create webhook as a shop manager, demote/delete the user, create an order → no delivery queued, webhook status `disabled`; an administrator-owned webhook still delivers.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
