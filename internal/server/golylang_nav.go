package server

import (
	"context"
	"html"
	"net/url"
	"strconv"
	"strings"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The links of the Navigation block in the page's language. A navigation menu is saved once, in the
// language it was built in: on a page of another language an item leads to the translation of its
// post or term when a published one exists, and keeps the original otherwise (a link that leads
// somewhere is worth more than a hole in the menu). The label follows only when it was the title of
// the original; a label the owner typed is translated under Languages › Translations.

// pllNavPost is p in the page's language.
func (s *Server) pllNavPost(ctx context.Context, rc *renderCtx, p *store.Post) *store.Post {
	l := s.pllCurrent(ctx)
	if l == nil || p == nil || !s.pllTranslatedType(p.Type) || s.pllObjLang(ctx, pllPost, p.ID) == l.Slug {
		return p
	}
	id := s.pllGet(ctx, pllPost, p.ID, l.Slug)
	if id <= 0 || id == p.ID {
		return p
	}
	cacheDep(ctx, "post:"+itoa64(id)) // Pursae Cache: publishing the translation changes the menu
	t, err := s.store.GetPostNoContent(ctx, id)
	if err != nil || t.Status != "publish" || s.gmemHidesPost(ctx, rc.user, id) {
		return p
	}
	return t
}

// pllNavTerm is t in the page's language.
func (s *Server) pllNavTerm(ctx context.Context, t *store.Term) *store.Term {
	l := s.pllCurrent(ctx)
	if l == nil || t == nil || !s.pllTranslatedTaxonomy(t.Taxonomy) || s.pllObjLang(ctx, pllTerm, t.ID) == l.Slug {
		return t
	}
	id := s.pllGet(ctx, pllTerm, t.ID, l.Slug)
	if id <= 0 || id == t.ID {
		return t
	}
	cacheDep(ctx, "term:"+itoa64(id))
	if tr, err := s.store.GetTerm(ctx, id); err == nil {
		return tr
	}
	return t
}

// pllNavURL is a typed address in the page's language for what every language has under the same path:
// the home page and the forum. (The address of a post or term: pllNavTyped.)
func (s *Server) pllNavURL(ctx context.Context, rc *renderCtx, link string) string {
	l := s.pllCurrent(ctx)
	if l == nil {
		return link
	}
	root := rc.lb.Home
	abs := link
	if strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") {
		abs = root + link
	}
	o := s.pllOpts()
	rel, ok := s.pllRelative(ctx, root, abs, o)
	if !ok {
		return link
	}
	path, _, _ := strings.Cut(rel, "#")
	path, _, _ = strings.Cut(path, "?")
	forum := false
	if s.forumOn() {
		base := "/" + s.forumBase()
		forum = path == base || strings.HasPrefix(path, base+"/")
	}
	if path != "/" && !forum {
		return link
	}
	return s.pllConvert(ctx, root, abs, l, "home", o)
}

// navTarget is what a navigation item shows on this page: the block's post or term, translated.
type navTarget struct {
	post       *store.Post
	term       *store.Term
	origin     string // the title of the item's own post or term
	title      string // the title of the one shown
	translated bool
	url        string // the address of a typed link's translation
}

func navItemTarget(ctx context.Context, rc *renderCtx, b *blocks.Block, p *store.Post) navTarget {
	id, _ := b.Attrs["id"].(float64)
	kind := attrStr(b, "kind", "")
	if id <= 0 || kind == "custom" {
		link, _ := b.Attrs["url"].(string)
		return rc.s.pllNavTyped(ctx, rc, link)
	}
	switch kind {
	case "post-type":
		if p == nil {
			return navTarget{}
		}
		t := rc.s.pllNavPost(ctx, rc, p)
		return navTarget{post: t, origin: p.Title, title: t.Title, translated: t != p}
	case "taxonomy":
		own, err := rc.s.store.GetTerm(ctx, int64(id))
		if err != nil {
			return navTarget{}
		}
		t := rc.s.pllNavTerm(ctx, own)
		return navTarget{term: t, origin: own.Name, title: t.Name, translated: t != own}
	}
	return navTarget{}
}

// pllNavTyped is the translation of the post or term a typed address leads to; empty when the address is
// not one of this site, or there is nothing to change. What follows the path (?query, #part) stays.
func (s *Server) pllNavTyped(ctx context.Context, rc *renderCtx, link string) navTarget {
	l := s.pllCurrent(ctx)
	if l == nil || link == "" || link[0] == '#' {
		return navTarget{}
	}
	abs := link
	if strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") {
		abs = rc.lb.Home + link
	}
	path, rest := abs, ""
	if i := strings.IndexAny(abs, "?#"); i >= 0 {
		path, rest = abs[:i], abs[i:]
	}
	if !strings.HasPrefix(path, rc.lb.Home+"/") {
		return navTarget{}
	}
	same := func(u string) bool { return navPathKey(u) == navPathKey(path) }
	slug := navPathKey(path)
	slug = slug[strings.LastIndexByte(slug, '/')+1:]
	if slug == "" || navPathKey(rc.lb.Home) == navPathKey(path) {
		return navTarget{}
	}
	// The candidates have the slug, or the number, at the end of the address; the one whose own address it
	// is, is meant. That holds for every permalink structure and for parent pages and categories.
	num, _ := strconv.ParseInt(slug, 10, 64)
	ids := func(q string, args ...any) []int64 {
		rows, err := s.store.Pool.Query(ctx, q, args...)
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				out = append(out, id)
			}
		}
		return out
	}
	slugs := []string{slug, strings.ToLower(url.PathEscape(slug))}
	for _, id := range ids(`SELECT id FROM posts WHERE status = 'publish' AND type = ANY($1) AND (slug = ANY($2) OR id = $3) ORDER BY id LIMIT 20`, s.pllPostTypes(), slugs, num) {
		p, err := s.store.GetPostNoContent(ctx, id)
		if err != nil || !same(rc.lb.Permalink(p)) {
			continue
		}
		t := s.pllNavPost(ctx, rc, p)
		if t == p {
			return navTarget{}
		}
		return navTarget{origin: p.Title, title: t.Title, translated: true, url: rc.lb.Permalink(t) + rest}
	}
	for _, id := range ids(`SELECT id FROM terms WHERE taxonomy = ANY($1) AND slug = ANY($2) ORDER BY id LIMIT 20`, s.pllTaxonomies(), slugs) {
		own, err := s.store.GetTerm(ctx, id)
		if err != nil || !same(rc.lb.TermLink(own)) {
			continue
		}
		t := s.pllNavTerm(ctx, own)
		if t == own {
			return navTarget{}
		}
		return navTarget{origin: own.Name, title: t.Name, translated: true, url: rc.lb.TermLink(t) + rest}
	}
	return navTarget{}
}

// navPathKey compares addresses: decoded, without the slash at the end.
func navPathKey(u string) string {
	if v, err := url.PathUnescape(u); err == nil {
		u = v
	}
	return strings.TrimRight(u, "/")
}

// followsTitle reports whether the label is replaced by the translation's title.
func (n navTarget) followsTitle(label string) bool {
	return n.translated && strings.TrimSpace(n.title) != "" && navPlainLabel(label) == navPlainLabel(html.EscapeString(n.origin))
}

// label is the item's label: the translation's title in place of the original's.
func (n navTarget) label(ctx context.Context, rc *renderCtx, label string) string {
	if n.followsTitle(label) {
		return rc.s.pllUC(ctx, wp.EscText(n.title), 0)
	}
	return wp.KsesPost(label)
}

// submenuLabel names the button that opens the item's submenu.
func (n navTarget) submenuLabel(ctx context.Context, rc *renderCtx, label string) string {
	text := wp.StripTags(label)
	if n.followsTitle(label) {
		text = html.EscapeString(n.title)
	}
	return rc.s.frontEf(ctx, "%s submenu", html.EscapeString(html.UnescapeString(text)))
}

func navPlainLabel(label string) string {
	return strings.Join(strings.Fields(html.UnescapeString(wp.StripTags(label))), " ")
}
