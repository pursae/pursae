// Package links builds public URLs the way WordPress' link-template.php does,
// honouring the permalink structure, and parses permalink structures into matchers.
package links

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"wpgo/internal/store"
)

// Builder turns posts, terms and authors into URLs. Lookup functions supply data
// it does not hold itself (page ancestors, a post's first category, author nicename).
type Builder struct {
	Home      string // home URL without trailing slash
	Structure string // permalink_structure; "" means plain links
	CatBase   string
	TagBase   string
	Loc       *time.Location

	Ancestors     func(p *store.Post) []*store.Post
	FirstCategory func(p *store.Post) *store.Term
	CategoryPath  func(t *store.Term) string // parent/child slug path
	AuthorSlug    func(id int64) string

	// TypeBase, when set, gives the rewrite slug of a public custom post type and its archive slug
	// (register_post_type()'s rewrite.slug and has_archive). base "" means the type has no pretty
	// permalinks (its posts keep /?p=ID); archive "" means it has no archive.
	TypeBase func(typ string) (base, archive string)
	// TypeHierarchical reports whether a custom post type is hierarchical: only those entries carry
	// their ancestors' slugs in the permalink (get_post_permalink()). nil: none is.
	TypeHierarchical func(typ string) bool
	// TaxBase, when set, gives the rewrite slug of a public custom taxonomy; "" means its archives
	// have no pretty permalinks (/?taxonomy=…&term=…).
	TaxBase func(tax string) string

	// FrontPageID is page_on_front when show_on_front is "page" (0 otherwise): that page's
	// permalink is the home URL, like _get_page_link().
	FrontPageID int64

	// LinkFilter, when set, rewrites the public URLs below like WordPress' post_link, term_link and
	// home_url filters (Golylang adds the language). kind is "post", "term" or "home" (archives, feeds,
	// search); obj is the *store.Post or *store.Term, nil for "home". It must be idempotent.
	LinkFilter func(kind string, obj any, link string) string
}

func (b *Builder) filter(kind string, obj any, link string) string {
	if b.LinkFilter == nil {
		return link
	}
	return b.LinkFilter(kind, obj, link)
}

// Front is the URL of the front page: home_url('/') as the theme shows it (the language home with Golylang).
func (b *Builder) Front() string { return b.filter("home", nil, b.HomeURL("/")) }

func (b *Builder) Pretty() bool { return b.Structure != "" }

// HomeURL is home_url($path).
func (b *Builder) HomeURL(path string) string {
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return b.Home + path
}

func (b *Builder) trailing(path string) string {
	// user_trailingslashit(): follow the structure's trailing slash.
	if strings.HasSuffix(b.Structure, "/") {
		return strings.TrimSuffix(path, "/") + "/"
	}
	return strings.TrimSuffix(path, "/")
}

// Permalink is get_permalink().
func (b *Builder) Permalink(p *store.Post) string { return b.filter("post", p, b.permalink(p)) }

func (b *Builder) permalink(p *store.Post) string {
	switch p.Type {
	case "page":
		return b.pageLink(p)
	case "post":
		return b.postLink(p)
	}
	if base := b.typeBase(p.Type); base != "" {
		return b.typeLink(p, base)
	}
	return b.HomeURL("/?p=" + strconv.FormatInt(p.ID, 10))
}

func (b *Builder) typeBase(typ string) string {
	if b.TypeBase == nil || typ == "post" || typ == "page" {
		return ""
	}
	base, _ := b.TypeBase(typ)
	return strings.Trim(base, "/")
}

// typeLink is get_post_permalink(): /<rewrite slug>/<ancestors…>/<slug>/ for a custom post type.
// Plain permalinks and drafts keep /?p=ID.
func (b *Builder) typeLink(p *store.Post, base string) string {
	if !b.Pretty() || draftLike(p) {
		return b.HomeURL("/?p=" + strconv.FormatInt(p.ID, 10))
	}
	parts := []string{base}
	if b.Ancestors != nil && p.ParentID != 0 && b.TypeHierarchical != nil && b.TypeHierarchical(p.Type) {
		for _, a := range b.Ancestors(p) {
			parts = append(parts, escPath(a.Slug))
		}
	}
	parts = append(parts, escPath(p.Slug))
	return b.HomeURL(b.trailing("/" + strings.Join(parts, "/")))
}

// PostTypeArchiveLink is get_post_type_archive_link(): "" when the type has no archive.
func (b *Builder) PostTypeArchiveLink(typ string) string {
	if b.TypeBase == nil || typ == "post" || typ == "page" {
		return ""
	}
	_, archive := b.TypeBase(typ)
	archive = strings.Trim(archive, "/")
	if archive == "" {
		return ""
	}
	if !b.Pretty() {
		return b.filter("home", nil, b.HomeURL("/?post_type="+url.QueryEscape(typ)))
	}
	return b.filter("home", nil, b.HomeURL(b.trailing("/"+archive)))
}

func draftLike(p *store.Post) bool {
	return p.Status == "draft" || p.Status == "pending" || p.Status == "auto-draft" || p.Status == "future" || p.Slug == ""
}

func (b *Builder) pageLink(p *store.Post) string {
	if b.FrontPageID != 0 && p.ID == b.FrontPageID && p.Status == "publish" {
		return b.HomeURL("/")
	}
	if !b.Pretty() || draftLike(p) {
		return b.HomeURL("/?page_id=" + strconv.FormatInt(p.ID, 10))
	}
	var parts []string
	if b.Ancestors != nil {
		for _, a := range b.Ancestors(p) {
			parts = append(parts, escPath(a.Slug))
		}
	}
	parts = append(parts, escPath(p.Slug))
	return b.HomeURL(b.trailing("/" + strings.Join(parts, "/")))
}

func (b *Builder) postLink(p *store.Post) string {
	if !b.Pretty() || draftLike(p) {
		return b.HomeURL("/?p=" + strconv.FormatInt(p.ID, 10))
	}
	t := p.Date().In(b.loc())
	// %category% and %author% cost a lookup each: resolve them only when the structure uses them.
	category, author := "", ""
	if strings.Contains(b.Structure, "%category%") {
		category = escPath(b.postCategoryPath(p))
	}
	if strings.Contains(b.Structure, "%author%") {
		author = escPath(b.authorSlug(p.AuthorID))
	}
	r := strings.NewReplacer(
		"%year%", fmt.Sprintf("%04d", t.Year()),
		"%monthnum%", fmt.Sprintf("%02d", int(t.Month())),
		"%day%", fmt.Sprintf("%02d", t.Day()),
		"%hour%", fmt.Sprintf("%02d", t.Hour()),
		"%minute%", fmt.Sprintf("%02d", t.Minute()),
		"%second%", fmt.Sprintf("%02d", t.Second()),
		"%post_id%", strconv.FormatInt(p.ID, 10),
		"%postname%", escPath(p.Slug),
		"%category%", category,
		"%author%", author,
	)
	return b.HomeURL(r.Replace(b.Structure))
}

// PermalinkTemplate is the structure with %postname% left in place (REST permalink_template).
func (b *Builder) PermalinkTemplate(p *store.Post) string {
	if !b.Pretty() {
		return b.Permalink(p)
	}
	if p.Type == "page" {
		var parts []string
		if b.Ancestors != nil {
			for _, a := range b.Ancestors(p) {
				parts = append(parts, escPath(a.Slug))
			}
		}
		parts = append(parts, "%pagename%")
		return b.HomeURL(b.trailing("/" + strings.Join(parts, "/")))
	}
	if base := b.typeBase(p.Type); base != "" {
		q := *p
		q.Slug = "%postname%"
		if q.Status != "publish" && q.Status != "private" {
			q.Status = "publish"
		}
		return b.typeLink(&q, base)
	}
	if p.Type != "post" {
		return b.Permalink(p)
	}
	q := *p
	q.Slug = "%postname%"
	if q.Status != "publish" && q.Status != "private" {
		q.Status = "publish"
	}
	return b.postLink(&q)
}

func (b *Builder) loc() *time.Location {
	if b.Loc == nil {
		return time.UTC
	}
	return b.Loc
}

func (b *Builder) postCategoryPath(p *store.Post) string {
	if b.FirstCategory == nil {
		return "uncategorized"
	}
	t := b.FirstCategory(p)
	if t == nil {
		return "uncategorized"
	}
	if b.CategoryPath != nil {
		return b.CategoryPath(t)
	}
	return t.Slug
}

func (b *Builder) authorSlug(id int64) string {
	if b.AuthorSlug == nil {
		return ""
	}
	return b.AuthorSlug(id)
}

// escPath percent-encodes each segment of a slug path. Slugs keep non-Latin letters as UTF-8
// (wp.SanitizeTitle); WordPress emits them as %xx in links. ASCII slugs come out unchanged, and a
// segment that already holds a '%' (a %postname% placeholder, a pre-encoded slug) is left as is.
func escPath(p string) string {
	if p == "" {
		return p
	}
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		if !strings.ContainsRune(seg, '%') {
			parts[i] = url.PathEscape(seg)
		}
	}
	return strings.Join(parts, "/")
}

// TermLink is get_term_link().
func (b *Builder) TermLink(t *store.Term) string { return b.filter("term", t, b.termLink(t)) }

func (b *Builder) termLink(t *store.Term) string {
	switch t.Taxonomy {
	case "category":
		if !b.Pretty() {
			return b.HomeURL("/?cat=" + strconv.FormatInt(t.ID, 10))
		}
		base := b.CatBase
		if base == "" {
			base = "category"
		}
		path := t.Slug
		if b.CategoryPath != nil {
			path = b.CategoryPath(t)
		}
		return b.HomeURL(b.trailing("/" + strings.Trim(base, "/") + "/" + escPath(path)))
	case "post_tag":
		if !b.Pretty() {
			return b.HomeURL("/?tag=" + url.QueryEscape(t.Slug))
		}
		base := b.TagBase
		if base == "" {
			base = "tag"
		}
		return b.HomeURL(b.trailing("/" + strings.Trim(base, "/") + "/" + escPath(t.Slug)))
	case "post_format":
		if !b.Pretty() {
			return b.HomeURL("/?post_format=" + strings.TrimPrefix(t.Slug, "post-format-"))
		}
		return b.HomeURL(b.trailing("/type/" + strings.TrimPrefix(t.Slug, "post-format-")))
	}
	if b.Pretty() && b.TaxBase != nil {
		if base := b.TaxBase(t.Taxonomy); base != "" {
			return b.HomeURL(b.trailing("/" + escPath(base) + "/" + escPath(t.Slug)))
		}
	}
	return b.HomeURL("/?taxonomy=" + url.QueryEscape(t.Taxonomy) + "&term=" + url.QueryEscape(t.Slug))
}

// AuthorLink is get_author_posts_url().
func (b *Builder) AuthorLink(id int64, nicename string) string {
	return b.filter("home", nil, b.authorLink(id, nicename))
}

func (b *Builder) authorLink(id int64, nicename string) string {
	if !b.Pretty() {
		return b.HomeURL("/?author=" + strconv.FormatInt(id, 10))
	}
	return b.HomeURL(b.trailing("/author/" + escPath(nicename)))
}

func (b *Builder) YearLink(y int) string { return b.filter("home", nil, b.yearLink(y)) }

func (b *Builder) yearLink(y int) string {
	if !b.Pretty() {
		return b.HomeURL(fmt.Sprintf("/?m=%04d", y))
	}
	return b.HomeURL(b.trailing(fmt.Sprintf("/%04d", y)))
}

func (b *Builder) MonthLink(y, m int) string { return b.filter("home", nil, b.monthLink(y, m)) }

func (b *Builder) monthLink(y, m int) string {
	if !b.Pretty() {
		return b.HomeURL(fmt.Sprintf("/?m=%04d%02d", y, m))
	}
	return b.HomeURL(b.trailing(fmt.Sprintf("/%04d/%02d", y, m)))
}

func (b *Builder) DayLink(y, m, d int) string { return b.filter("home", nil, b.dayLink(y, m, d)) }

func (b *Builder) dayLink(y, m, d int) string {
	if !b.Pretty() {
		return b.HomeURL(fmt.Sprintf("/?m=%04d%02d%02d", y, m, d))
	}
	return b.HomeURL(b.trailing(fmt.Sprintf("/%04d/%02d/%02d", y, m, d)))
}

// FeedLink is get_feed_link(): "" for posts, "comments_" prefix handled by the caller.
func (b *Builder) FeedLink(feed string) string { return b.filter("home", nil, b.feedLink(feed)) }

func (b *Builder) feedLink(feed string) string {
	if !b.Pretty() {
		if feed == "" || feed == "rss2" {
			return b.HomeURL("/?feed=rss2")
		}
		if feed == "comments_rss2" {
			return b.HomeURL("/?feed=comments-rss2")
		}
		return b.HomeURL("/?feed=" + feed)
	}
	switch feed {
	case "", "rss2":
		return b.HomeURL(b.trailing("/feed"))
	case "comments_rss2":
		return b.HomeURL(b.trailing("/comments/feed"))
	}
	return b.HomeURL(b.trailing("/feed/" + feed))
}

// PostCommentsFeed is get_post_comments_feed_link().
func (b *Builder) PostCommentsFeed(p *store.Post) string {
	return b.PostCommentsFeedFormat(p, "rss2")
}

// Trailing is user_trailingslashit(): the path gets the trailing slash of the permalink structure.
func (b *Builder) Trailing(path string) string { return b.trailing(path) }

// PostCommentsFeedFormat is get_post_comments_feed_link( $id, $feed ) for a feed format such as "atom".
func (b *Builder) PostCommentsFeedFormat(p *store.Post, feed string) string {
	if feed == "" {
		feed = "rss2"
	}
	link := b.commentFeedPermalink(p)
	if b.isStaticFrontPage(p) || b.usesPlainPostLink(p, link) {
		return b.addQueryArg(link, "feed", feed)
	}
	path := "/feed"
	if feed != "rss2" {
		path += "/" + feed
	}
	return appendURLPath(link, b.trailing(path))
}

func (b *Builder) commentFeedPermalink(p *store.Post) string {
	if b.isStaticFrontPage(p) {
		return b.filter("post", p, b.HomeURL("/?page_id="+strconv.FormatInt(p.ID, 10)))
	}
	return b.Permalink(p)
}

func (b *Builder) isStaticFrontPage(p *store.Post) bool {
	return p.Type == "page" && p.ID != 0 && p.ID == b.FrontPageID && p.Status == "publish"
}

func appendURLPath(link, suffix string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	escapedSuffix := (&url.URL{Path: suffix}).EscapedPath()
	u.RawPath = strings.TrimSuffix(u.EscapedPath(), "/") + escapedSuffix
	u.Path, _ = url.PathUnescape(u.RawPath)
	return u.String()
}

// CommentsFeedLink is get_feed_link('comments_' . $feed): the site comments feed in a format.
func (b *Builder) CommentsFeedLink(feed string) string {
	return b.filter("home", nil, b.commentsFeedLink(feed))
}

func (b *Builder) commentsFeedLink(feed string) string {
	if feed == "" || feed == "rss2" {
		return b.feedLink("comments_rss2")
	}
	if !b.Pretty() {
		return b.HomeURL("/?feed=comments-" + feed)
	}
	return b.HomeURL(b.trailing("/comments/feed/" + feed))
}

// CommentPageLink is get_comments_pagenum_link() without the #comments fragment: the URL of a page of
// a post's comments. With newest-first ordering the last page is the permalink itself.
func (b *Builder) CommentPageLink(p *store.Post, page, maxPage int, newestFirst bool) string {
	result := b.Permalink(p)
	paged := false
	if newestFirst {
		paged = page != maxPage
	} else {
		paged = page > 1
	}
	if !paged {
		return result
	}
	if b.usesPlainPostLink(p, result) {
		return b.addQueryArg(result, "cpage", strconv.Itoa(page))
	}
	return appendURLPath(result, b.trailing("/comment-page-"+strconv.Itoa(page)))
}

// PostPageLink is _wp_link_page(): the URL of page n of a <!--nextpage--> split post.
func (b *Builder) PostPageLink(p *store.Post, n int) string {
	link := b.Permalink(p)
	if n <= 1 {
		return link
	}
	if b.usesPlainPostLink(p, link) {
		return b.addQueryArg(link, "page", strconv.Itoa(n))
	}
	if b.FrontPageID != 0 && p.ID == b.FrontPageID && p.Type == "page" && p.Status == "publish" {
		// The static front page's link is the home URL, where "/2/" is no route: WordPress uses the
		// pagination base there (_wp_link_page()).
		return appendURLPath(link, b.trailing("/page/"+strconv.Itoa(n)))
	}
	return appendURLPath(link, b.trailing("/"+strconv.Itoa(n)))
}

func (b *Builder) usesPlainPostLink(p *store.Post, link string) bool {
	if !b.Pretty() || draftLike(p) {
		return true
	}
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	q := u.Query()
	return q.Get("p") != "" || q.Get("page_id") != ""
}

func (b *Builder) addQueryArg(link, key, value string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// Paged appends a page number to an archive base URL (get_pagenum_link()).
func (b *Builder) Paged(base string, n int) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	if !b.Pretty() {
		q := u.Query()
		if n <= 1 {
			q.Del("paged")
		} else {
			q.Set("paged", strconv.Itoa(n))
		}
		u.RawQuery = q.Encode()
		if u.Path == "" && (u.RawQuery != "" || u.ForceQuery) {
			u.Path = "/"
		}
		return u.String()
	}
	q := u.Query()
	q.Del("paged")
	u.RawQuery = q.Encode()
	path := u.EscapedPath()
	previousPath := path
	path = pagedSuffixRe.ReplaceAllString(path, "/")
	if n <= 1 && path != previousPath {
		path = b.trailing(path)
	}
	if n > 1 {
		path = strings.TrimSuffix(path, "/") + b.trailing("/page/"+strconv.Itoa(n))
	}
	if path == "" {
		path = "/"
	}
	u.Path, _ = url.PathUnescape(path) // EscapedPath always returns valid escaping.
	u.RawPath = path
	return u.String()
}

// SearchLink is get_search_link().
func (b *Builder) SearchLink(q string) string { return b.filter("home", nil, b.searchLink(q)) }

func (b *Builder) searchLink(q string) string {
	if b.Pretty() {
		return b.HomeURL(b.trailing("/search/" + url.QueryEscape(q)))
	}
	return b.HomeURL("/?s=" + url.QueryEscape(q))
}

// EditLink is get_edit_post_link() for the admin.
func EditLink(id int64) string {
	return "/wp-admin/post?post=" + strconv.FormatInt(id, 10) + "&action=edit"
}

// Structure matching -----------------------------------------------------------

// Matcher matches request paths against a post permalink structure.
type Matcher struct {
	re     *regexp.Regexp
	fields []string
}

var tagPatterns = map[string]string{
	"%year%":     `(\d{4})`,
	"%monthnum%": `(\d{1,2})`,
	"%day%":      `(\d{1,2})`,
	"%hour%":     `(\d{1,2})`,
	"%minute%":   `(\d{1,2})`,
	"%second%":   `(\d{1,2})`,
	"%post_id%":  `(\d+)`,
	"%postname%": `([^/]+)`,
	"%category%": `(.+?)`,
	"%author%":   `([^/]+)`,
}

var tagRe = regexp.MustCompile(`%[a-z_]+%`)

// pagedSuffixRe is a trailing /page/N/ (Paged replaces it).
var pagedSuffixRe = regexp.MustCompile(`/page/\d+/?$`)

// matchers holds compiled Matchers by structure: routing compiles the site's structure on every
// uncached request otherwise. A site has one structure (a few while it changes), so the map stays
// tiny; it is cleared past matchersMax in case something feeds it many.
var (
	matchersMu sync.RWMutex
	matchers   = map[string]*Matcher{}
)

const matchersMax = 64

// NewMatcher compiles a permalink structure such as /%year%/%monthnum%/%postname%/. A Matcher is
// immutable, so the compiled one is shared by every caller with the same structure.
func NewMatcher(structure string) *Matcher {
	if structure == "" {
		return nil
	}
	matchersMu.RLock()
	m, ok := matchers[structure]
	matchersMu.RUnlock()
	if ok {
		return m
	}
	m = compileMatcher(structure)
	matchersMu.Lock()
	if len(matchers) >= matchersMax {
		clear(matchers)
	}
	matchers[structure] = m
	matchersMu.Unlock()
	return m
}

func compileMatcher(structure string) *Matcher {
	var fields []string
	pattern := regexp.QuoteMeta(strings.Trim(structure, "/"))
	pattern = tagRe.ReplaceAllStringFunc(pattern, func(tag string) string {
		p, ok := tagPatterns[tag]
		if !ok {
			return regexp.QuoteMeta(tag)
		}
		fields = append(fields, strings.Trim(tag, "%"))
		return p
	})
	return &Matcher{re: regexp.MustCompile(`^` + pattern + `$`), fields: fields}
}

// Match returns the structure tag values for a path without leading/trailing slashes.
func (m *Matcher) Match(path string) (map[string]string, bool) {
	if m == nil {
		return nil, false
	}
	sub := m.re.FindStringSubmatch(path)
	if sub == nil {
		return nil, false
	}
	out := map[string]string{}
	for i, f := range m.fields {
		out[f] = sub[i+1]
	}
	return out, true
}
