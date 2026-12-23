package server

import (
	"context"
	"log/slog"

	"wpgo/internal/store"
)

// What a post starts with, whichever way it comes in: its category and whether it takes comments.

// newPostDiscussion is get_default_comment_status() for comments and for pings: pages start closed (WordPress
// 4.3), everything else follows Settings › Discussion, and a custom post type without comment support is closed.
func (s *Server) newPostDiscussion(typ string) (comments, pings string) {
	if typ == "page" {
		return "closed", "closed"
	}
	comments, pings = s.settings.String("default_comment_status"), s.settings.String("default_ping_status")
	if supports, ok := acfgoTypeSupports(typ); ok {
		if !supports["comments"] {
			comments = "closed"
		}
		if !supports["trackbacks"] {
			pings = "closed"
		}
	}
	return comments, pings
}

// ensureDefaultCategory is wp_insert_post()'s rule that a post always has a category: one saved without any
// (the block editor does not send what the author did not choose) gets Settings › Writing › Default Post
// Category, in the post's own language.
func (s *Server) ensureDefaultCategory(ctx context.Context, p *store.Post) {
	if p == nil || p.Type != "post" || p.Status == "auto-draft" {
		return
	}
	cat := int64(s.settings.Int("default_category"))
	if s.golylangOn() {
		if id := s.pllGet(ctx, pllTerm, cat, s.pllObjLang(ctx, pllPost, p.ID)); id > 0 {
			cat = id
		}
	}
	if _, err := s.store.AddMissingCategory(ctx, cat, p.ID, ""); err != nil {
		slog.Warn("default category", "post", p.ID, "err", err)
	}
}

// postsCategorizedOption marks categorizeOldPosts as done.
const postsCategorizedOption = "posts_categorized"

// categorizeOldPosts gives the default category, once, to the posts that versions up to 0.8.9 saved without
// one from the block editor: they were missing from every category archive and feed.
func (s *Server) categorizeOldPosts(ctx context.Context) {
	if s.sandbox != nil || !s.settings.Installed() || s.settings.Bool(postsCategorizedOption) {
		return
	}
	cat := int64(s.settings.Int("default_category"))
	var n int64
	add := func(category int64, lang string) bool {
		added, err := s.store.AddMissingCategory(ctx, category, 0, lang)
		if err != nil {
			slog.Warn("default category of older posts", "err", err)
		}
		n += added
		return err == nil
	}
	if s.golylangOn() {
		for _, l := range s.pllLanguages(ctx) {
			if id := s.pllGet(ctx, pllTerm, cat, l.Slug); id > 0 && !add(id, l.Slug) {
				return // retried at the next start
			}
		}
	}
	if !add(cat, "") {
		return
	}
	if n > 0 {
		slog.Info("posts without a category got the default one", "posts", n)
		s.purgeAll(ctx)
	}
	if err := s.settings.Set(ctx, map[string]any{postsCategorizedOption: true}); err != nil {
		slog.Warn("default category of older posts", "err", err)
	}
}
