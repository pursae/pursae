# Apply Memberships plans to Web Builder forms, raw content slots and excerpts

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/02-builder-content-access.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

A Web Builder page restricted by a Memberships plan already falls back to the theme's restriction message (`gmemRestrictsPost`, `webbuilder_front.go`). Three builder paths print or accept the page's content outside `the_content` and do not follow the plan.

## Where (v0.6.3 / main)

- `internal/server/webbuilder_forms.go` `wbFormTarget` (checks status and password only)
- `internal/server/webbuilder_slots.go` `wbSlotResolver.HTML`: `SlotPostContent` with `a.Raw` (`data-wb-raw`) returns `p.Content` as stored; `SlotPostExcerpt` / `wbExcerpt` build excerpts without the Memberships listing rule
- `internal/server/webbuilder_dynamic_ctx.go` `wbDynPost` (excerpt in the editor's preview context)
- Rules to reuse: `gmemHidesPost`, `gmemNestedShortcodes`, `gmemListingExcerpt`, `gmemStripShortcodes` (`goo_ext_memberships.go`)

## Current behavior

- The form endpoint `POST /wp-json/web-builder/v2/forms/<id>/<section>` accepts submissions for a restricted page from visitors without the plan (a password-protected page answers 404).
- A raw `post.content` slot prints `[goocommerce_members_only]` bodies to every visitor; other nested content paths resolve them with `gmemNestedShortcodes`.
- The `post.excerpt` slot and `wbDynPost` print excerpts of restricted posts while 'Show excerpts' is off; feeds, theme listings, Latest Posts and REST use `gmemListingExcerpt`.

## Expected behavior

- Form of a restricted page answers 404 to a visitor without the plan; site managers and members can still submit.
- Raw content slot prints content with members shortcodes resolved for the visitor.
- Excerpt slot and preview context follow `gmemListingExcerpt` for a viewer the plan keeps the post from; excerpts never contain members-only shortcode bodies.

## Suggested approach

- `wbFormTarget`: after the status/password check add `gmemHidesPost(ctx, currentUser(c), p.ID)` → not found (skip Theme Builder templates). Use the session user, as the handler does.
- Raw branch: pass `p.Content` through `gmemNestedShortcodes(e.ctx, e.u, ...)` (guard `e.s != nil`).
- Add `(e *wbSlotEnv) memberExcerptHidden(p)` = `memberHidden(p)` and `gmemListingExcerpt(...)` hidden; use it in `SlotPostExcerpt` and in `wbDynPost` (viewer from `gxaUser(ctx)`); strip members shortcodes in `wbExcerpt` and `wbDynPost` before trimming.

## Tests to add (fail on main, pass with the change)

- Fixture: Commerce + Memberships + Web Builder on, plan listing one page/post, `show_excerpts` false.
- Form: listed page → 404 for a visitor, 200 for a logged-in site manager; another page's form → 200.
- Slots (via `wbSlotResolver.HTML`): raw content of a public post drops the members-only part; excerpt of a listed post is empty; public post excerpt present.
- Preview context through `wbDynContext`: no excerpt for a user without the plan, excerpt for a site manager.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
