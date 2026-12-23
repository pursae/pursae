package server

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/settings"
	"wpgo/internal/store"
)

// Old addresses that no rule matches any more: the permalink structure or a category base was changed,
// a parent page was renamed, or the visitor left out part of the address. WordPress guesses too
// (redirect_guess_404_permalink()), but by the beginning of the slug; here the last part must be the
// whole slug and belong to one published item only, so a mistyped address never lands on something else.
// Settings › Permalinks switches it off (option redirect_guess_404).

// guessTailRe is what may follow a post's address: feeds, page numbers and comment pages.
var guessTailRe = regexp.MustCompile(`/(feed(?:/(?:rss2?|atom|rdf))?|(?:page|comment-page-)/?[0-9]+)$`)

// guessMaxDepth bounds the page tree walk of an address with many parts.
const guessMaxDepth = 8

// movedRedirect answers a 404 with the address its content has now, or "": the page tree first, then a
// slug a post had before (wp_old_slug_redirect(), always on), then the guesses.
func (s *Server) movedRedirect(c *gin.Context, requestPath string) string {
	ctx := c.Request.Context()
	lb := s.links(ctx)
	oldSlug := func() string {
		target := s.oldSlugRedirect(c, requestPath)
		if target == "" {
			return ""
		}
		return withRequestQuery(target, c.Request.URL.Query(), "name", "pagename", "page")
	}
	if !lb.Pretty() || !s.settings.Bool("redirect_guess_404") {
		return oldSlug()
	}
	clean := strings.Trim(requestPath, "/")
	feed := ""
	if m := guessTailRe.FindStringSubmatch("/" + clean); m != nil {
		clean = strings.Trim(strings.TrimSuffix("/"+clean, m[0]), "/")
		if strings.HasPrefix(m[1], "feed") {
			feed = m[1]
		}
	}
	if clean == "" || len(clean) > 1000 {
		return oldSlug()
	}
	parts := strings.Split(clean, "/")
	for i, seg := range parts {
		if u, err := url.PathUnescape(seg); err == nil {
			parts[i] = u
		}
	}
	target := ""
	if p := s.movedPage(ctx, parts); p != nil {
		target = lb.Permalink(p)
	} else if old := oldSlug(); old != "" {
		return old
	} else if p := s.movedPost(ctx, parts); p != nil {
		target = lb.Permalink(p)
	} else if t := s.movedTerm(ctx, parts); t != nil {
		target = lb.TermLink(t)
	}
	if target == "" {
		return ""
	}
	if feed != "" {
		target = strings.TrimSuffix(target, "/") + lb.Trailing("/"+feed)
	}
	// Never a redirect to the address that was just not found.
	if u, err := url.Parse(target); err != nil || u.Path == "" || strings.Trim(u.Path, "/") == strings.Trim(c.Request.URL.Path, "/") {
		return ""
	}
	return withRequestQuery(target, c.Request.URL.Query(), "page", "paged", "cpage", "feed")
}

// movedPage follows a page address through the page tree, where every part may be the slug a page has or
// one it had: /services/seo/ finds /our-services/seo/ after the parent was renamed.
func (s *Server) movedPage(ctx context.Context, parts []string) *store.Post {
	if len(parts) < 2 || len(parts) > guessMaxDepth {
		return nil
	}
	parents := []int64{0}
	for i, slug := range parts {
		ids, err := s.store.PagesBySlugOrOld(ctx, parents, slug, i == len(parts)-1)
		if err != nil || len(ids) == 0 {
			return nil
		}
		parents = ids
	}
	return s.movedOne(ctx, parents)
}

// movedPost finds the one published post, page or custom type item the last part of an address names. A
// date before it must be the item's own.
func (s *Server) movedPost(ctx context.Context, parts []string) *store.Post {
	slug := parts[len(parts)-1]
	if len(parts) == 2 && parts[0] == "archives" { // the "Numeric" permalink structure
		if id, err := strconv.ParseInt(slug, 10, 64); err == nil {
			if p, err := s.store.GetPost(ctx, id); err == nil && p.Type == "post" && p.Status == "publish" {
				return s.movedOne(ctx, []int64{p.ID})
			}
			return nil
		}
	}
	if strings.ContainsAny(slug, ".") {
		return nil // a file
	}
	types := []string{"post", "page"}
	for _, t := range s.sitemapPostTypes(ctx) {
		if siteCPT(t) != nil {
			types = append(types, t)
		}
	}
	date := datePrefix(parts[:len(parts)-1])
	ids, err := s.store.PublishedBySlug(ctx, types, slug, date, s.loc())
	if err != nil {
		return nil
	}
	return s.movedOne(ctx, ids)
}

// movedOne loads the item when exactly one remains (in the visitor's language, when translations share a
// slug) and a visitor may know about it.
func (s *Server) movedOne(ctx context.Context, ids []int64) *store.Post {
	if len(ids) > 1 {
		ids = s.store.OwnLanguage(ctx, ids)
	}
	if len(ids) != 1 {
		return nil
	}
	p, err := s.store.GetPost(ctx, ids[0])
	if err != nil || p.Status != "publish" {
		return nil
	}
	for _, id := range s.gooPublicExclude(ctx, []string{p.Type}) { // Memberships: hidden completely
		if id == p.ID {
			return nil
		}
	}
	return p
}

// movedTerm finds the category or tag of an address below a base the site used before
// (Settings › Permalinks keeps them in old_term_bases), or below WordPress's own bases.
func (s *Server) movedTerm(ctx context.Context, parts []string) *store.Term {
	if len(parts) < 2 {
		return nil
	}
	path := strings.Join(parts, "/")
	old, _ := s.settings.Get("old_term_bases").(map[string]any)
	for _, tax := range []string{"category", "post_tag"} {
		bases := []any{map[string]string{"category": "category", "post_tag": "tag"}[tax]}
		if more, ok := old[tax].([]any); ok {
			bases = append(bases, more...)
		}
		for _, b := range bases {
			base, _ := b.(string)
			if base == "" || !strings.HasPrefix(path, base+"/") {
				continue
			}
			if t, err := s.store.TermBySlug(ctx, tax, parts[len(parts)-1]); err == nil {
				return t
			}
		}
	}
	return nil
}

// rememberTermBases adds the category and tag base in use to old_term_bases before next replaces them.
func rememberTermBases(set *settings.Store, next map[string]any) {
	old, _ := set.Get("old_term_bases").(map[string]any)
	out := map[string]any{}
	changed := false
	for opt, tax := range map[string]string{"category_base": "category", "tag_base": "post_tag"} {
		list, _ := old[tax].([]any)
		cur := strings.Trim(set.String(opt), "/")
		if to, ok := next[opt].(string); ok && cur != "" && cur != to {
			known := false
			for _, b := range list {
				known = known || b == cur
			}
			if !known {
				list = append(list, cur)
				if len(list) > 10 {
					list = list[len(list)-10:]
				}
				changed = true
			}
		}
		if len(list) > 0 {
			out[tax] = list
		}
	}
	if changed {
		next["old_term_bases"] = out
	}
}

// withRequestQuery adds the request's query parameters to a redirect target, so campaign parameters such
// as utm_source reach the page that measures them. A parameter the target has already keeps its value;
// those in drop belong to the old address.
func withRequestQuery(target string, q url.Values, drop ...string) string {
	if len(q) == 0 {
		return target
	}
	u, err := url.Parse(target)
	if err != nil {
		return target
	}
	have := u.Query()
	add := url.Values{}
	for k, v := range q {
		if have.Has(k) {
			continue
		}
		skip := false
		for _, d := range drop {
			skip = skip || d == k
		}
		if !skip {
			add[k] = v
		}
	}
	if len(add) == 0 {
		return target
	}
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += add.Encode()
	return u.String()
}
