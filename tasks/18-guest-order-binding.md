# Guest orders: require a bound secret on the thank-you page, re-key guest sessions, bind Stripe returns to the order key

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/18-guest-order-binding.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Guest order pages and the guest session rely on values a client can set or copy; sibling paths already use stronger bindings.

## Where (v0.6.3 / main)

- Thank-you page: `internal/server/goo_front_checkout.go` `gooCheckoutPageView`, `gooThankYouHTML` (order id + key in URL); siblings requiring the session (`gooSessionOwnsOrder`) or billing e-mail: Store API order route, cancel path, downloads
- Guest session: `internal/server/goo_session.go` `gooSessionFor` (accepts a client-chosen session key), `gooSaveSession`; `goo_checkout.go` `gooProcessCheckout` (no re-key)
- Stripe: `internal/server/goo_gateway_stripe.go` `gooStripeReturn` (Checkout Session branch checks `client_reference_id` only), `gooStripeIntentIsFor` (used by the PaymentIntent branch and the webhook; compares `order_id` and `order_key` metadata). The Checkout Session is already created with that metadata (`gooStripeOrderMeta` for `metadata` and `payment_intent_data[metadata]`); only the return path does not compare it.

## Current behavior

- Anyone holding a guest order's received-page URL sees address, phone, e-mail and items.
- A session cookie value chosen by one client is adopted as the guest session and kept through checkout, so another client holding that value reads the checkout data.
- A Checkout Session whose `client_reference_id` equals the order id is accepted even when made for another order key/site.

## Expected behavior

- For `customer_id = 0`, the thank-you page shows personal data only to the session that placed the order or after the visitor confirms the billing e-mail; otherwise a minimal confirmation.
- Unknown client session keys are replaced with server-generated ones; checkout issues a new session key.
- Stripe return requires `metadata.order_id` and `metadata.order_key` equal to the order's on both branches (as the webhook does).

## Suggested approach

- Reuse `gooSessionOwnsOrder` and the billing-e-mail form of the order-tracking page in `gooThankYouHTML`.
- In `gooSessionFor` only accept keys that exist server-side; rotate the key in `gooProcessCheckout` after the order is created.
- In the Checkout Session branch of `gooStripeReturn`, compare the session's `metadata` (`order_id`, `order_key`) with the order, as `gooStripeIntentIsFor` does for intents.
- Session rotation must keep the cart contents and the guest's order list (`gooRememberGuestOrder`); an emailed or other-browser thank-you link falls back to the billing e-mail form, not to an error.

## Tests to add (fail on main, pass with the change)

- Thank-you URL opened from a fresh client → no address/e-mail; same browser → full page; with billing e-mail confirmation → full page.
- Cookie with a made-up session key → new key issued; key changes after checkout.
- Fake Stripe session with matching `client_reference_id` but other `order_key` → order stays unpaid.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
