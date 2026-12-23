package server

import (
	"context"
	"html"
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

// pllNavURL is a typed address in the page's language. Only pages that exist in every language under
// the same path are converted: the home page and the forum.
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
}

func navItemTarget(ctx context.Context, rc *renderCtx, b *blocks.Block, p *store.Post) navTarget {
	id, _ := b.Attrs["id"].(float64)
	if id <= 0 {
		return navTarget{}
	}
	switch attrStr(b, "kind", "") {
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
