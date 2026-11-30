# Filter contact form templates, validate cookie policy URLs, escape feed footer variables, scope the consent config element

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/29-form-and-banner-output.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Four front-end outputs print values that users without `unfiltered_html` (or scoped credentials) can set, in ways the trust model in docs/developer/operations/security.md does not allow.

## Where (v0.6.3 / main)

- Contact form template: `internal/server/gontact_admin.go` `gontactSaveScreen`, `gontact_plugin.go` `gontactSave` (stored unfiltered), `gontact_render.go` `formHTML` (rendered inline); `csp_trusted.go` `cspTrustTypes`
- Cookie policy URL: `internal/server/rest_pursae_options.go` `pursaeOptionsHandler` → `gooike.go` `gooikeSave` (no URL check on this path; the settings screen uses `gooikeURL`); printed by `gooike_front.go` `gooikeMarkup`
- SEO RSS footer: `internal/server/seogo_front.go` `seogoFeedContent.fill` (substituted values such as the post title are expanded again and not escaped)
- Consent config element: `internal/server/gooike_front.go` (config element in `wp_footer`), `web/gooike/gooike.js` reads it by id/selector that post content can also provide

## Current behavior

- Users without `unfiltered_html` can make the form template, a cookie-policy link, a feed item footer or the consent configuration carry active markup or change consent behavior for visitors.

## Expected behavior

- Form templates are KSES-filtered on save unless the user has `unfiltered_html`.
- Every save path stores only `http(s)` or site-relative policy URLs (`gooikeURL`).
- RSS before/after templates are expanded once and every substituted value is HTML-escaped.
- The consent script reads only the configuration element the server printed (unique nonce'd id or a JSON script read from a fixed position), not one from post content; banner and gating stay on until the visitor chooses.

## Suggested approach

- Apply `wp.KsesPost` in `gontactSave` without `unfiltered_html`; call `gooikeURL` in `gooikeSave`; escape values in `seogoFeedContent.fill` and do the replacement in one pass; give the config element a per-response nonce attribute checked by `gooike.js`, and strip that id from KSES-allowed attributes.

## Tests to add (fail on main, pass with the change)

- Author saves a form template with `<b data-x="1">` → stored filtered; administrator keeps it.
- Settings-scoped REST save of a non-http(s) policy URL → 400.
- Post titled `<b data-x=1>` with a footer template using `%%title%%` → escaped in `content:encoded`.
- Post content containing an element with the config id → banner still shown, categories unchanged.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
