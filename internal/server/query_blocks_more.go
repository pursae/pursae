package server

import (
	"context"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The rest of the block theme set, rendered server-side: core/navigation (+ navigation-link,
// navigation-submenu, home-link), site-logo, post-author (+ name, biography), post-terms,
// post-navigation-link, post-comments-count/-link/-form and the comments family (comments,
// comments-title, comment-template, comment-author-name, comment-content, comment-date,
// comment-reply-link, comment-edit-link, comments-pagination + previous/next/numbers).
// Sources: wp-includes/blocks/navigation*.php, site-logo.php, post-author*.php, post-terms.php,
// post-navigation-link.php, comments*.php, comment-*.php.

type commentState struct {
	post          *store.Post
	tree          []*store.Comment
	count         int
	page, maxPage int
	depth         int
	cm            *store.Comment // the comment a comment-* block renders
}

type commentStateKey struct{}

func commentsFrom(ctx context.Context) *commentState {
	cs, _ := ctx.Value(commentStateKey{}).(*commentState)
	return cs
}

func registerMoreQueryBlocks(s *Server) {
	registerNavigationBlocks() // fse_navigation.go

	blocks.RegisterDynamic("core/site-logo", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc := renderFrom(ctx)
		if rc == nil {
			return ""
		}
		// The site logo is the active theme's custom_logo mod, else the site_logo setting (REST /settings).
		id := int64(0)
		if t := rc.s.activeTheme(); t != nil {
			id = int64(modInt(rc.s.themeMods(t.Slug), "custom_logo", 0))
		}
		if id == 0 {
			id = int64(rc.s.settings.Int("site_logo"))
		}
		if id == 0 {
			return ""
		}
		a, err := rc.s.store.GetAttachment(ctx, id)
		if err != nil {
			return ""
		}
		img := *a
		if img.Alt == "" {
			img.Alt = rc.s.settings.String("blogname")
		}
		tag := string(rc.s.attachmentImage(ctx, &img, "full", "custom-logo"))
		if w := attrInt(b, "width", 0); w > 0 && a.Width > 0 {
			h := a.Height * w / a.Width
			tag = strings.Replace(tag, fmt.Sprintf(`width="%d" height="%d"`, a.Width, a.Height), fmt.Sprintf(`width="%d" height="%d"`, w, h), 1)
		}
		if attrBool(b, "isLink", true) {
			target := ""
			if attrStr(b, "linkTarget", "_self") == "_blank" {
				target = ` target="_blank"`
			}
			tag = `<a href="` + html.EscapeString(rc.lb.Front()) + `" class="custom-logo-link" rel="home"` + target + `>` + tag + `</a>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + tag + `</div>`
	})

	blocks.RegisterDynamic("core/post-author", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, u := loopAuthor(ctx)
		if u == nil {
			return ""
		}
		var sb strings.Builder
		sb.WriteString(`<div ` + wrapperAttrs(ctx, b, "") + `>`)
		if attrBool(b, "showAvatar", true) {
			size := attrInt(b, "avatarSize", 48)
			fmt.Fprintf(&sb, `<div class="wp-block-post-author__avatar"><img alt='' src='%s' class='avatar avatar-%d photo' height='%d' width='%d' loading='lazy' decoding='async'/></div>`,
				html.EscapeString(rc.s.avatarFor(ctx, u.Email, size)), size, size, size)
		}
		sb.WriteString(`<div class="wp-block-post-author__content">`)
		if by := attrStr(b, "byline", ""); by != "" {
			sb.WriteString(`<p class="wp-block-post-author__byline">` + wp.KsesPost(by) + `</p>`)
		}
		name := html.EscapeString(u.DisplayName)
		if attrBool(b, "isLink", false) {
			name = `<a href="` + html.EscapeString(rc.lb.AuthorLink(u.ID, u.Nicename)) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `">` + name + `</a>`
		}
		sb.WriteString(`<p class="wp-block-post-author__name">` + name + `</p>`)
		if attrBool(b, "showBio", false) && u.Profile["description"] != "" {
			sb.WriteString(`<p class="wp-block-post-author__bio">` + wp.KsesData(u.Profile["description"]) + `</p>`)
		}
		sb.WriteString(`</div></div>`)
		return sb.String()
	})
	blocks.RegisterDynamic("core/post-author-name", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, u := loopAuthor(ctx)
		if u == nil {
			return ""
		}
		name := html.EscapeString(u.DisplayName)
		if attrBool(b, "isLink", false) {
			name = `<a href="` + html.EscapeString(rc.lb.AuthorLink(u.ID, u.Nicename)) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `" class="wp-block-post-author-name__link">` + name + `</a>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + name + `</div>`
	})
	blocks.RegisterDynamic("core/post-author-biography", func(ctx context.Context, b *blocks.Block, _ string) string {
		_, u := loopAuthor(ctx)
		if u == nil || u.Profile["description"] == "" {
			return ""
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + wp.KsesData(u.Profile["description"]) + `</div>`
	})

	blocks.RegisterDynamic("core/post-terms", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		tax := attrStr(b, "term", "")
		if p == nil || tax == "" {
			return ""
		}
		byPost, err := rc.s.store.TermsForPosts(ctx, []int64{p.ID}, tax)
		if err != nil || len(byPost[p.ID]) == 0 {
			return ""
		}
		sep := attrStr(b, "separator", ", ")
		var links []string
		for _, t := range byPost[p.ID] {
			links = append(links, `<a href="`+html.EscapeString(rc.lb.TermLink(t))+`" rel="tag">`+html.EscapeString(t.Name)+`</a>`)
		}
		out := strings.Join(links, `<span class="wp-block-post-terms__separator">`+html.EscapeString(sep)+`</span>`)
		if pre := attrStr(b, "prefix", ""); pre != "" {
			out = `<span class="wp-block-post-terms__prefix">` + wp.KsesPost(pre) + `</span>` + out
		}
		if suf := attrStr(b, "suffix", ""); suf != "" {
			out += `<span class="wp-block-post-terms__suffix">` + wp.KsesPost(suf) + `</span>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "taxonomy-"+tax) + `>` + out + `</div>`
	})

	blocks.RegisterDynamic("core/post-navigation-link", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil {
			return ""
		}
		prev := attrStr(b, "type", "next") == "previous"
		adj, err := rc.s.gooAdjacent(ctx, p, prev) // Memberships "hide completely": hidden posts are skipped
		if err != nil || adj == nil {
			return ""
		}
		label := attrStr(b, "label", "")
		if label == "" {
			label = "Next"
			if prev {
				label = "Previous"
			}
		}
		text := wp.KsesPost(label)
		if attrBool(b, "showTitle", false) {
			if attrBool(b, "linkLabel", false) {
				text += `: ` + html.EscapeString(adj.Title)
			} else {
				text = html.EscapeString(adj.Title)
				if attrStr(b, "label", "") != "" {
					text = wp.KsesPost(label) + `: ` + text
				}
			}
		}
		rel, kind := "next", "next"
		if prev {
			rel, kind = "prev", "previous"
		}
		return `<div ` + wrapperAttrs(ctx, b, "post-navigation-link-"+kind) + `><a href="` + html.EscapeString(rc.lb.Permalink(adj)) + `" rel="` + rel + `">` + text + `</a></div>`
	})

	// Comments -------------------------------------------------------------------------------------
	blocks.RegisterContainer("core/comments", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil || rc.c == nil || rc.s.passwordRequired(rc.c, p) || rc.s.gmemHidesComments(ctx, rc.user, p.ID) {
			return ""
		}
		// Legacy mode (and a block without inner blocks) prints the theme's comments template.
		if attrBool(b, "legacy", false) || len(b.InnerBlocks) == 0 {
			cv := rc.s.commentsView(rc.c, p, rc.lb, rc.user)
			if cv == nil || cv.Count == 0 && !cv.Open {
				return ""
			}
			var sb strings.Builder
			sb.WriteString(`<div ` + wrapperAttrs(ctx, b, "") + ` id="comments">`)
			if cv.Count > 0 {
				sb.WriteString(`<h2 class="comments-title">` + string(cv.Title) + `</h2><ol class="comment-list">` + string(cv.List) + `</ol>` + string(cv.Nav))
			}
			if cv.ClosedNotice {
				sb.WriteString(`<p class="no-comments">Comments are closed.</p>`)
			}
			sb.WriteString(string(cv.Form) + `</div>`)
			return sb.String()
		}
		cs := rc.s.commentBlockState(rc, p)
		if cs.count == 0 && !rc.s.commentsOpen(p) {
			return ""
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + ` id="comments">` + blocks.RenderInner(context.WithValue(ctx, commentStateKey{}, cs), b) + `</div>`
	})
	blocks.RegisterDynamic("core/comments-title", func(ctx context.Context, b *blocks.Block, _ string) string {
		cs := commentsFrom(ctx)
		if cs == nil || cs.count == 0 {
			return ""
		}
		level := attrInt(b, "level", 2)
		if level < 1 || level > 6 {
			level = 2
		}
		showCount, showTitle := attrBool(b, "showCommentsCount", true), attrBool(b, "showPostTitle", true)
		title := `&#8220;` + wp.Texturize(wp.EscText(theTitle(cs.post))) + `&#8221;`
		var text string
		switch {
		case showCount && showTitle && cs.count == 1:
			text = "One response to " + title
		case showCount && showTitle:
			text = formatNumber(cs.count) + " responses to " + title
		case showCount && cs.count == 1:
			text = "One response"
		case showCount:
			text = formatNumber(cs.count) + " responses"
		case showTitle && cs.count == 1:
			text = "Response to " + title
		case showTitle:
			text = "Responses to " + title
		case cs.count == 1:
			text = "Response"
		default:
			text = "Responses"
		}
		return fmt.Sprintf(`<h%d id="comments" %s>%s</h%d>`, level, wrapperAttrs(ctx, b, ""), text, level)
	})
	blocks.RegisterContainer("core/comment-template", func(ctx context.Context, b *blocks.Block, _ string) string {
		cs := commentsFrom(ctx)
		if cs == nil || len(cs.tree) == 0 {
			return ""
		}
		var walk func(list []*store.Comment) string
		walk = func(list []*store.Comment) string {
			var sb strings.Builder
			for _, cm := range list {
				item := *cs
				item.cm = cm
				classes := "comment depth-" + strconv.Itoa(cm.Depth)
				if cm.UserID != 0 && cm.UserID == cs.post.AuthorID {
					classes += " byuser bypostauthor"
				} else if cm.UserID != 0 {
					classes += " byuser"
				}
				sb.WriteString(`<li id="comment-` + itoa64(cm.ID) + `" class="` + classes + `">` + blocks.RenderInner(context.WithValue(ctx, commentStateKey{}, &item), b))
				if len(cm.Children) > 0 {
					sb.WriteString(`<ol>` + walk(cm.Children) + `</ol>`)
				}
				sb.WriteString(`</li>`)
			}
			return sb.String()
		}
		return `<ol ` + wrapperAttrs(ctx, b, "") + `>` + walk(cs.tree) + `</ol>`
	})
	blocks.RegisterDynamic("core/comment-author-name", func(ctx context.Context, b *blocks.Block, _ string) string {
		cs := commentsFrom(ctx)
		if cs == nil || cs.cm == nil {
			return ""
		}
		name := html.EscapeString(defaultStr(cs.cm.AuthorName, "Anonymous"))
		if link := commentAuthorURL(cs.cm.AuthorURL); link != "" && attrBool(b, "isLink", true) {
			name = `<a rel="external nofollow ugc" href="` + html.EscapeString(link) + `" target="` + html.EscapeString(attrStr(b, "linkTarget", "_self")) + `">` + name + `</a>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + name + `</div>`
	})
	blocks.RegisterDynamic("core/comment-content", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.cm == nil {
			return ""
		}
		out := rc.s.convertSmilies(rc.lb, commentText(cs.cm.Content))
		if cs.cm.Status == "pending" {
			out = `<p><em class="comment-awaiting-moderation">Your comment is awaiting moderation.</em></p>` + out
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + out + `</div>`
	})
	blocks.RegisterDynamic("core/comment-date", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.cm == nil {
			return ""
		}
		t := cs.cm.CreatedAt.In(rc.s.loc())
		format := attrStr(b, "format", "")
		if format == "" {
			format = rc.s.settings.String("date_format")
		}
		out := `<time datetime="` + t.Format(time.RFC3339) + `">` + html.EscapeString(rc.s.siteDate(t, format)) + `</time>`
		if attrBool(b, "isLink", true) {
			out = `<a href="` + html.EscapeString(rc.s.commentLink(cs.post, rc.lb, cs.page, 0, cs.cm.ID)) + `">` + out + `</a>`
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + out + `</div>`
	})
	blocks.RegisterDynamic("core/comment-reply-link", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.cm == nil || !rc.s.commentsOpen(cs.post) || cs.cm.Status != "approved" || cs.depth <= 1 || cs.cm.Depth >= cs.depth {
			return ""
		}
		link := rc.lb.Permalink(cs.post)
		link += previewSep(link) + "replytocom=" + itoa64(cs.cm.ID) + "#respond"
		name := html.EscapeString(defaultStr(cs.cm.AuthorName, "Anonymous"))
		return fmt.Sprintf(`<div %s><a rel="nofollow" class="comment-reply-link" href="%s" data-commentid="%d" data-postid="%d" data-belowelement="comment-%d" data-respondelement="respond" data-replyto="Reply to %s" aria-label="Reply to %s">Reply</a></div>`,
			wrapperAttrs(ctx, b, ""), html.EscapeString(link), cs.cm.ID, cs.post.ID, cs.cm.ID, name, name)
	})
	blocks.RegisterDynamic("core/comment-edit-link", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.cm == nil || !rc.user.Can("moderate_comments", nil) {
			return ""
		}
		return fmt.Sprintf(`<div %s><a href="/wp-admin/comment?action=editcomment&amp;c=%d" target="%s">Edit</a></div>`,
			wrapperAttrs(ctx, b, ""), cs.cm.ID, html.EscapeString(attrStr(b, "linkTarget", "_self")))
	})
	blocks.RegisterDynamic("core/comments-pagination", func(ctx context.Context, b *blocks.Block, content string) string {
		if cs := commentsFrom(ctx); cs == nil || cs.maxPage < 2 || strings.TrimSpace(content) == "" {
			return ""
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + content + `</div>`
	})
	blocks.RegisterDynamic("core/comments-pagination-previous", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.page <= 1 {
			return ""
		}
		return `<a href="` + html.EscapeString(rc.s.commentPageURL(rc, cs, cs.page-1)) + `" ` + wrapperAttrs(ctx, b, "") + `>` + html.EscapeString(attrStr(b, "label", "Older Comments")) + `</a>`
	})
	blocks.RegisterDynamic("core/comments-pagination-next", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.page >= cs.maxPage {
			return ""
		}
		return `<a href="` + html.EscapeString(rc.s.commentPageURL(rc, cs, cs.page+1)) + `" ` + wrapperAttrs(ctx, b, "") + `>` + html.EscapeString(attrStr(b, "label", "Newer Comments")) + `</a>`
	})
	blocks.RegisterDynamic("core/comments-pagination-numbers", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, cs := renderFrom(ctx), commentsFrom(ctx)
		if rc == nil || cs == nil || cs.maxPage < 2 {
			return ""
		}
		var sb strings.Builder
		for i := 1; i <= cs.maxPage; i++ {
			if i == cs.page {
				fmt.Fprintf(&sb, `<span aria-current="page" class="page-numbers current">%d</span>`, i)
			} else {
				fmt.Fprintf(&sb, `<a class="page-numbers" href="%s">%d</a>`, html.EscapeString(rc.s.commentPageURL(rc, cs, i)), i)
			}
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + sb.String() + `</div>`
	})
	blocks.RegisterDynamic("core/post-comments-form", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil || rc.c == nil || !rc.s.commentsOpen(p) || rc.s.passwordRequired(rc.c, p) {
			return ""
		}
		form := strings.Replace(string(rc.s.commentForm(rc.c, p, rc.lb, rc.user)), `class="submit"`, `class="submit wp-block-button__link wp-element-button"`, 1)
		return `<div ` + wrapperAttrs(ctx, b, "comment-respond") + `>` + form + `</div>`
	})
	blocks.RegisterDynamic("core/post-comments-count", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil {
			return ""
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `>` + strconv.Itoa(rc.s.approvedCommentCount(ctx, p.ID)) + `</div>`
	})
	blocks.RegisterDynamic("core/post-comments-link", func(ctx context.Context, b *blocks.Block, _ string) string {
		rc, p := loopPost(ctx)
		if p == nil || !rc.s.commentsOpen(p) {
			return ""
		}
		n := rc.s.approvedCommentCount(ctx, p.ID)
		text := "No comments"
		if n == 1 {
			text = "1 comment"
		} else if n > 1 {
			text = formatNumber(n) + " comments"
		}
		return `<div ` + wrapperAttrs(ctx, b, "") + `><a href="` + html.EscapeString(rc.lb.Permalink(p)) + `#comments">` + text + `</a></div>`
	})
}

func (s *Server) approvedCommentCount(ctx context.Context, postID int64) int {
	list, _ := s.store.ApprovedComments(ctx, postID, "asc", "")
	return len(list)
}

// commentBlockState loads the comments of a post the way comments.php does (commentsView): threaded
// to thread_comments_depth, paged by comments_per_page, top level reversed for comment_order desc.
func (s *Server) commentBlockState(rc *renderCtx, p *store.Post) *commentState {
	cs := &commentState{post: p, depth: 1}
	pendingEmail := ""
	cpage := 0
	if rc.c != nil {
		if e, err := rc.c.Cookie("comment_author_email"); err == nil {
			pendingEmail = e
		}
		if rc.q != nil {
			cpage = rc.q.CPage
		} else {
			cpage, _ = strconv.Atoi(rc.c.Query("cpage"))
		}
	}
	if rc.user != nil {
		pendingEmail = rc.user.Email
	}
	ctx := context.Background()
	if rc.c != nil {
		ctx = rc.c.Request.Context()
	}
	comments, _ := s.store.ApprovedComments(ctx, p.ID, "asc", pendingEmail)
	// The e-mail cookie only selects candidates: a pending comment is shown to its proven author
	// (logged in, or the signed pending-comments cookie), as in commentsView.
	if rc.c != nil {
		comments = s.visiblePendingComments(rc.c, comments, rc.user)
	} else {
		kept := comments[:0]
		for _, cm := range comments {
			if cm.Status != "pending" || (rc.user != nil && cm.UserID == rc.user.ID) {
				kept = append(kept, cm)
			}
		}
		comments = kept
	}
	cs.count = len(comments)
	if s.settings.Bool("thread_comments") {
		cs.depth = s.settings.Int("thread_comments_depth")
	}
	tree := store.CommentTree(comments, cs.depth)
	perPage, maxPage, page := s.commentPaging(len(tree), cpage)
	cs.page, cs.maxPage = page, maxPage
	if perPage > 0 {
		start, end := min((page-1)*perPage, len(tree)), min(page*perPage, len(tree))
		tree = tree[start:end]
	}
	if s.settings.String("comment_order") == "desc" {
		for i, j := 0, len(tree)-1; i < j; i, j = i+1, j-1 {
			tree[i], tree[j] = tree[j], tree[i]
		}
	}
	cs.tree = tree
	return cs
}

func (s *Server) commentPageURL(rc *renderCtx, cs *commentState, n int) string {
	return rc.lb.CommentPageLink(cs.post, n, cs.maxPage, s.settings.String("default_comments_page") == "newest") + "#comments"
}

// loopAuthor is the author a post-author* block renders: the loop post's author, else the queried author.
func loopAuthor(ctx context.Context) (*renderCtx, *store.User) {
	rc, p := loopPost(ctx)
	if rc == nil {
		return nil, nil
	}
	if p == nil {
		if rc.q != nil && rc.q.Author != nil {
			return rc, rc.q.Author
		}
		return rc, nil
	}
	u, err := rc.s.store.UserByID(ctx, p.AuthorID)
	if err != nil {
		return rc, nil
	}
	return rc, u
}
