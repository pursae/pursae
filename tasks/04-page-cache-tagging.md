# Tag sitemaps and embed pages for the page cache; purge lists when a post is unpublished

> Task description for an implementation on this branch. The implementation commits replace this file (`tasks/04-page-cache-tagging.md`); keep the PR text neutral (no ids, no wording beyond behavior).

## Task

The page cache stores any public 200 response; a response without `X-WPGo-Cache-Tags` can only expire, never be purged. Some copies of a post therefore stay served after the post stops being public.

## Where (v0.6.3 / main)

- Core sitemaps: `internal/server/sitemap.go` `sitemapIndex`, `sitemapPart`
- Pursae SEO sitemaps: `internal/server/seogo_front.go` `seogoSitemapIndex`, `seogoSitemap`, `seogoNewsSitemap`, `seogoVideoSitemap`
- Embeds: `internal/server/rest_oembed.go` `embedRoute`
- Purge: `internal/server/wpgocache.go` `purgePost` (the `widgets` decision uses the saved status only), `purgeTerm`
- Storage: `internal/cache/writer.go` `storableTTL` (no tag requirement)

## Current behavior

- A post made private/password-protected/draft stays in cached core and SEO sitemaps and in its cached `/embed/` page until the TTL.
- A published post moved back to `draft`/`pending` does not purge `widgets`, so cached sidebars and list blocks (e.g. Latest Posts) keep it. The doc comment of `purgePost` says 'when it is (or was) public'.

## Expected behavior

- Every sitemap response carries a `sitemap` tag; `purgePost` and `purgeTerm` purge it.
- An embed page carries `post:<id>,author:<id>`; a 404 embed carries `404`.
- Changing a post that has a publish date purges `widgets` regardless of the new status.

## Suggested approach

- Add `sitemapCacheTag` and `tagSitemap(c)` in `wpgocache.go`; call before each sitemap `c.Data`.
- Set the tag header in `embedRoute` for both outcomes.
- In `purgePost`: `if publicStatus || p.PublishedAt != nil { tags = append(tags, "widgets") }` (a post with a publish date was public or is scheduled). Alternative: pass the previous status from the save paths (many callers of `afterPostSave`).
- Optional broader rule to discuss: refuse to store untagged responses in `storableTTL`.

## Tests to add (fail on main, pass with the change)

- With `wpgo_cache_enabled`, prime each copy twice (miss, hit) as an anonymous client, change the post through `wp/v2`, request again:
- core sitemap after `private`; SEO `post-sitemap.xml` after `private`; embed page after `draft`; a page with `<!-- wp:latest-posts /-->` after `draft` for a post by another author than the page's (so `author:` tags do not mask the case).

## Done when

- [ ] The expected behavior above holds on every listed path, with the controls unchanged
- [ ] New regression tests fail on `main` and pass on this branch
- [ ] `gofmt`, `go vet ./...`, `make lint` and `go test ./... -p 1 -count=1` (PostgreSQL) are clean
- [ ] This task file is removed in the final commit
