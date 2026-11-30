# Apply the main view's visibility rules in Quick View, Store API, Query Loop, Comments block, SEO tools and Headless relations

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/03-listing-visibility-checks.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

Several listing and side paths print entries that the corresponding main view keeps from the viewer. Each should reuse the main view's rule.

## Where (v0.6.3 / main)

- Quick View: `internal/server/goo_ext_quick_view.go` `gooQVRoute` / `gooQVSummary` (only `gooXCVisible`); main rule in `goo_front.go` (`gooGuardProduct`, `passwordRequired`)
- Store API: `internal/server/goo_rest_store.go` `gooStoreProduct` (variation status only), `goo_catalog.go` `gooQueryProducts` (variation rows not tied to the parent's status)
- Query Loop: `internal/server/query_blocks.go` `renderPostTemplateBlock` (any `postType`); main rule `siteViewableType` (`site.go`), used by the Web Builder loop (`webbuilder_slots.go`)
- Comments block: `internal/server/query_blocks_more.go` `commentBlockState` (pending comments by the `comment_author_email` cookie); main rule `visiblePendingComments` (`comments_pending.go`) used by `commentsView`
- Pursae SEO: `seogo_editor.go` `seogoAnalysisInputFor` (titles of all non-public posts with the same keyphrase) and `seogo_analysis.go` 'previously used keyphrase'; `seogo_admin.go` `seogoBulkRows` (all statuses, all authors)
- Pursae Headless: `headlessgo_query.go` `hgQuery.relation` (`wp:user` branch) and `headlessgo_relations.go` `sortExpr` (users table); main rule `hgHidesUsers` / `hgUserPublished` (`headlessgo_gqlwp.go`)

## Current behavior

- Quick View returns description, price, SKU and images of password-protected products and of products a Memberships plan hides.
- Store API serves and lists variations whose parent product is a draft.
- A Query Loop lists entries of a Custom Fields type registered with `public=false`.
- The Comments block shows a held comment to a visitor that only carries the author's e-mail cookie.
- A contributor's SEO analysis names other users' draft/private titles; the Bulk Editor lists other users' non-public posts with SEO data.
- `filters[<rel>][name|slug|id]` and `sort=<rel>.name` on a `wp:user` relation match accounts that `populate` hides.

## Expected behavior

- Quick View: Memberships-hidden/redirected product → 'not available'; password-protected product → title + link to the product page only.
- Store API: a variation is served/listed only while its parent is published and not hidden from the visitor (visitor listings only; admin queries unchanged).
- Query Loop renders nothing for a type `siteViewableType` refuses (products stay allowed while Commerce is on).
- Comments block uses `visiblePendingComments` (logged-in author or signed pending cookie).
- SEO analysis names only posts the caller may read (others still count); Bulk Editor uses the posts list's rule (`ReadableBy`/`ReadablePrivate` without `edit_others_<type>s`).
- Headless: when `hgHidesUsers` is true, `wp:user` filters and sorts only consider authors of published content.

## Suggested approach

- Quick View: call `gooSingleAccess(c, p.ID, "product")` and `passwordRequired(c, p.Post)` in `gooQVRoute`.
- `gooStoreProduct`: load the parent of a variation and require `publish` and not `gooHiddenProduct`; `gooQueryProducts`: for visitor listings (`Visibility != "" || ForVisitor`) add `po.type <> 'product_variation' OR EXISTS(parent published and not excluded)`.
- Query Loop: early return when `!siteViewableType(pt) && !(pt == "product" && gooOn())`.
- Comments block: filter with `visiblePendingComments(rc.c, comments, rc.user)`; without a request context keep only the user's own pending comments.
- SEO: select ids with the titles (`UsedByIDs`), blank titles the REST caller cannot read (`read_post`); n==1 with a blank title prints the message without the title. `seogoBulkRows` gets the user and sets `ReadableBy`.
- Headless: add `hideUsers` to `hgQuery` (set from `hgHidesUsers(p.Auth)` in `hgFind`) and an `EXISTS (published post by the user)` condition in both places.

## Tests to add (fail on main, pass with the change)

- One test per path with a control: open product / published parent / public type / approved comment / administrator / published author.
- Quick View: password-protected → no description, SKU or price; plan-hidden (hide mode) → 404.
- Store API: variation of a draft parent → 404 and missing from `?type=variation`.
- Query Loop page with `postType` of a `public=false` type → no entries.
- Comments block with only `comment_author_email` cookie → held comment absent.
- Contributor: analysis omits another user's draft title; `seogoBulkRows` omits it; administrator sees it.
- Headless: hidden account filtered by name/slug/id → 0 entries; sort by name does not place it by its name.

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
