package server

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/media"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// WordPress eXtended RSS 1.2: export.php (export_wp()) and the WordPress Importer.

func xmlEsc(v string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(v))
	return b.String()
}

// exportData fills the export.php filter controls.
type exportData struct {
	Categories                        []*store.Term
	Authors                           []*store.User
	PostMonths, PageMonths, AttMonths []monthOption
	Statuses                          []choice
	Nonce                             string
	Shop, Forum, Backup               bool // what the note about the file's limits names
}

// exportMonths is export_date_options(): the months that have items of the post type (or media), newest first.
func (s *Server) exportMonths(ctx context.Context, typ string) []monthOption {
	loc := s.loc()
	q := `SELECT DISTINCT to_char(coalesce(published_at, created_at) AT TIME ZONE $2, 'YYYY-MM') FROM posts WHERE type = $1 AND status <> 'auto-draft' ORDER BY 1 DESC`
	if typ == "attachment" {
		q = `SELECT DISTINCT to_char(created_at AT TIME ZONE $2, 'YYYY-MM') FROM media WHERE $1 = 'attachment' ORDER BY 1 DESC`
	}
	rows, err := s.store.Pool.Query(ctx, q, typ, store.PGZone(loc))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []monthOption
	for rows.Next() {
		var ym string
		if rows.Scan(&ym) != nil {
			continue
		}
		if t, err := time.Parse("2006-01", ym); err == nil {
			out = append(out, monthOption{Value: ym, Label: t.Format("January 2006")})
		}
	}
	return out
}

// exportFilters are export.php's optional filters for one content type.
type exportFilters struct {
	Category int64
	Author   int64
	Start    string // YYYY-MM, or a day (the command line)
	End      string
	Status   string
}

// keep reports whether a post date falls inside the range ('post_date >= start AND post_date < end + 1 month', or
// + 1 day when the end is a day).
func (f exportFilters) keep(t time.Time, loc *time.Location) bool {
	if f.Start != "" && f.Start != "0" {
		st, err := time.ParseInLocation("2006-01", f.Start, loc)
		if err != nil {
			st, err = time.ParseInLocation("2006-01-02", f.Start, loc)
		}
		if err == nil && t.In(loc).Before(st) {
			return false
		}
	}
	if f.End != "" && f.End != "0" {
		en, err := time.ParseInLocation("2006-01", f.End, loc)
		end := en.AddDate(0, 1, 0)
		if err != nil {
			en, err = time.ParseInLocation("2006-01-02", f.End, loc)
			end = en.AddDate(0, 0, 1)
		}
		if err == nil && !t.In(loc).Before(end) {
			return false
		}
	}
	return true
}

// exportScreen is export.php: the form, and the WXR download when "download" is set.
func (s *Server) exportScreen(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("export", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to export the content of this site.")
		return
	}
	ctx := c.Request.Context()
	if c.Query("download") == "" {
		d := exportData{PostMonths: s.exportMonths(ctx, "post"), PageMonths: s.exportMonths(ctx, "page"), AttMonths: s.exportMonths(ctx, "attachment"),
			Nonce: s.nonce(c, "export"), Shop: s.gooOn(), Forum: s.forumOn(), Backup: s.bmgrOn()}
		d.Categories, _ = s.store.HierarchicalTerms(ctx, "category", false)
		var authorIDs []int64
		rows, err := s.store.Pool.Query(ctx, `SELECT DISTINCT author_id FROM posts WHERE author_id IS NOT NULL AND type IN ('post','page') AND status <> 'auto-draft'`)
		if err == nil {
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					authorIDs = append(authorIDs, id)
				}
			}
			rows.Close()
		}
		if len(authorIDs) > 0 {
			d.Authors, _, _ = s.store.QueryUsers(ctx, store.UserQuery{IDs: authorIDs, PerPage: len(authorIDs)})
		}
		for _, st := range [][2]string{{"publish", "Published"}, {"future", "Scheduled"}, {"draft", "Draft"}, {"pending", "Pending"}, {"private", "Private"}, {"trash", "Trash"}} {
			d.Statuses = append(d.Statuses, choice{Value: st[0], Label: st[1]})
		}
		a := s.pageAssets(c)
		a.Script("jquery")
		a.AddInline("jquery", `jQuery( function($) {
	var form = $('#export-filters'),
		filters = form.find('.export-filters');
	filters.hide();
	form.find('input:radio').on( 'change', function() {
		filters.hide();
		$('#' + $(this).val() + '-filters').show();
	});
});`)
		s.adminPage(c, "export", "Export", "export-php", "admin/export", d)
		return
	}
	// export.php checks the export nonce before it writes the file. A bare
	// download link would hand the whole site to anyone who can load the URL.
	if !s.checkNonce(c, "export") {
		s.denyNonce(c)
		return
	}
	x := wxrExport{What: c.DefaultQuery("content", "all"), Comments: true}
	switch x.What {
	case "post", "posts":
		x.What = "post"
		x.Category, _ = strconv.ParseInt(c.Query("cat"), 10, 64)
		x.Author, _ = strconv.ParseInt(c.Query("post_author"), 10, 64)
		x.Start, x.End, x.Status = c.Query("post_start_date"), c.Query("post_end_date"), c.Query("post_status")
	case "page", "pages":
		x.What = "page"
		x.Author, _ = strconv.ParseInt(c.Query("page_author"), 10, 64)
		x.Start, x.End, x.Status = c.Query("page_start_date"), c.Query("page_end_date"), c.Query("page_status")
	case "attachment":
		x.Start, x.End = c.Query("attachment_start_date"), c.Query("attachment_end_date")
	default:
		x.What = "all"
	}
	if x.Status == "0" {
		x.Status = ""
	}
	out, err := s.exportWXR(ctx, u, x)
	if err != nil {
		slog.Error("export: reading the site failed", "err", err)
		c.String(http.StatusInternalServerError, "The export failed: the site's content could not be read completely. Please try again.")
		return
	}
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", "attachment; filename="+s.exportFileName())
	c.Data(http.StatusOK, "text/xml; charset=UTF-8", []byte(out))
}

// wxrExport says what an export file holds: "all" (everything the format has a place for), "post", "page",
// "attachment", or one registered post type.
type wxrExport struct {
	What     string
	Comments bool
	exportFilters
}

// types are the post types of the export: none for media only.
func (x wxrExport) types() []string {
	switch x.What {
	case "all":
		// Theme Builder templates, contact forms and the types of Pursae Custom Fields included.
		return append([]string{"post", "page", "wp_block", "wb_template", gontactPostType}, wxrCustomTypes()...)
	case "attachment":
		return nil
	}
	return []string{x.What}
}

// exportFileName is export_wp()'s file name, "<site>.WordPress.<date>.xml", ASCII only as sanitize_key()
// makes it (a raw UTF-8 header parameter reads as Latin-1).
func (s *Server) exportFileName() string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return -1
	}, wp.SanitizeTitle(s.settings.String("blogname")))
	if name = strings.Trim(name, "-"); name == "" {
		name = "pursae"
	}
	return name + ".WordPress." + time.Now().Format("2006-01-02") + ".xml"
}

// exportWXR is export_wp(): the export file. u owns the menu items, which have no author here.
func (s *Server) exportWXR(ctx context.Context, u *store.User, x wxrExport) (string, error) {
	what, types, f := x.What, x.types(), x.exportFilters
	lb := s.links(ctx)
	loc := s.loc()
	// A read that fails must fail the download: a well-formed file with items missing would pass for
	// a complete export (and be imported, or kept as the site's copy).
	var readErr error
	check := func(err error) {
		if err != nil && readErr == nil {
			readErr = err
		}
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" ?>
<!-- This is a WordPress eXtended RSS file generated by Pursae as an export of your site. -->
<!-- It contains information about your site's posts, pages, comments, categories, and other content. -->
<!-- You may use this file to transfer that content from one site to another. -->
<!-- To import this information into a WordPress site follow these steps: -->
<!-- 1. Log in to that site as an administrator. -->
<!-- 2. Go to Tools: Import in the WordPress admin panel. -->
<!-- 3. Install the "WordPress" importer from the list. -->
<!-- 4. Activate & Run Importer. -->
<!-- 5. Upload this file using the form provided on that page. -->
<!-- generator="Pursae/` + Version + `" created="` + time.Now().UTC().Format("2006-01-02 15:04") + `" -->
<rss version="2.0"
	xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/"
	xmlns:content="http://purl.org/rss/1.0/modules/content/"
	xmlns:wfw="http://wellformedweb.org/CommentAPI/"
	xmlns:dc="http://purl.org/dc/elements/1.1/"
	xmlns:wp="http://wordpress.org/export/1.2/"
>
<channel>
`)
	fmt.Fprintf(&b, "\t<title>%s</title>\n\t<link>%s</link>\n\t<description>%s</description>\n\t<pubDate>%s</pubDate>\n\t<language>%s</language>\n\t<wp:wxr_version>1.2</wp:wxr_version>\n\t<wp:base_site_url>%s</wp:base_site_url>\n\t<wp:base_blog_url>%s</wp:base_blog_url>\n\n",
		xmlEsc(s.settings.String("blogname")), xmlEsc(lb.Home), xmlEsc(s.settings.String("blogdescription")), time.Now().UTC().Format(time.RFC1123Z), xmlEsc(strings.ReplaceAll(s.siteLocale(), "_", "-")), xmlEsc(lb.Home), xmlEsc(lb.Home))

	// wxr_authors_list(): only the users who wrote something in the file. The list is written here
	// once the items are known (authorsAt), so subscribers and customers never end up in an export.
	// The writers are loaded as they are met (a store's thousands of customer accounts are never read).
	users := map[int64]*store.User{}
	var exported []int64
	creator := func(id int64) string {
		if id <= 0 {
			return ""
		}
		x, seen := users[id]
		if !seen {
			x, _ = s.store.UserByID(ctx, id)
			users[id] = x
			if x != nil {
				exported = append(exported, id)
			}
		}
		if x == nil {
			return ""
		}
		return x.Login
	}
	authorsAt := b.Len()
	termSlugs := map[int64]string{}
	if what == "all" {
		// export.php lists every term; a filtered export lists only the terms of the exported posts (below).
		for _, tax := range []string{"category", "post_tag"} {
			terms, _, err := s.store.QueryTerms(ctx, store.TermQuery{Taxonomy: tax, PerPage: 100000})
			check(err)
			for _, t := range terms {
				termSlugs[t.ID] = t.Slug
			}
			if tax == "category" {
				terms = wxrTermsParentsFirst(terms) // the importer resolves a parent by slug
			}
			for _, t := range terms {
				if tax == "category" {
					fmt.Fprintf(&b, "\t<wp:category><wp:term_id>%d</wp:term_id><wp:category_nicename>%s</wp:category_nicename><wp:category_parent>%s</wp:category_parent><wp:cat_name>%s</wp:cat_name>%s%s</wp:category>\n",
						t.ID, cdata(wxrSlug(t.Slug)), cdata(wxrSlug(termSlugs[t.ParentID])), cdata(t.Name), optDesc("wp:category_description", t.Description), wxrTermMeta(t))
				} else {
					fmt.Fprintf(&b, "\t<wp:tag><wp:term_id>%d</wp:term_id><wp:tag_slug>%s</wp:tag_slug><wp:tag_name>%s</wp:tag_name>%s%s</wp:tag>\n",
						t.ID, cdata(wxrSlug(t.Slug)), cdata(t.Name), optDesc("wp:tag_description", t.Description), wxrTermMeta(t))
				}
			}
		}
	}
	var menus []*store.Menu
	if what == "all" {
		// wxr_nav_menu_terms(): navigation menus are nav_menu terms.
		var err error
		menus, err = s.store.Menus(ctx)
		check(err)
		for _, m := range menus {
			fmt.Fprintf(&b, "\t<wp:term><wp:term_id>%d</wp:term_id><wp:term_taxonomy>%s</wp:term_taxonomy><wp:term_slug>%s</wp:term_slug><wp:term_parent>%s</wp:term_parent><wp:term_name>%s</wp:term_name></wp:term>\n",
				m.ID, cdata("nav_menu"), cdata(m.Slug), cdata(""), cdata(m.Name))
		}
	}
	customTaxes := wxrCustomTaxonomies()
	if what == "all" {
		// wxr_term(): the terms of Pursae Custom Fields taxonomies, parents before children.
		for _, tax := range customTaxes {
			terms, _, err := s.store.QueryTerms(ctx, store.TermQuery{Taxonomy: tax, PerPage: 100000})
			check(err)
			slugs := map[int64]string{}
			for _, t := range terms {
				slugs[t.ID] = t.Slug
			}
			for _, t := range wxrTermsParentsFirst(terms) {
				fmt.Fprintf(&b, "\t<wp:term><wp:term_id>%d</wp:term_id><wp:term_taxonomy>%s</wp:term_taxonomy><wp:term_slug>%s</wp:term_slug><wp:term_parent>%s</wp:term_parent><wp:term_name>%s</wp:term_name>%s%s</wp:term>\n",
					t.ID, cdata(tax), cdata(t.Slug), cdata(slugs[t.ParentID]), cdata(t.Name), optDesc("wp:term_description", t.Description), wxrTermMeta(t))
			}
		}
	}
	b.WriteString("\n\t<generator>https://wordpress.org/?v=" + Version + "</generator>\n\n")

	wpDate := func(t time.Time) string { return t.In(loc).Format("2006-01-02 15:04:05") }
	postmeta := func(key, value string) string {
		return "\t\t<wp:postmeta>\n\t\t\t<wp:meta_key>" + cdata(key) + "</wp:meta_key>\n\t\t\t<wp:meta_value>" + cdata(value) + "</wp:meta_value>\n\t\t</wp:postmeta>\n"
	}
	if len(types) > 0 {
		q := store.PostQuery{Types: types, Statuses: []string{"publish", "draft", "pending", "private", "future", "trash"}, PerPage: -1, Page: 1, OrderBy: "id", Order: "ASC"}
		if f.Status != "" {
			q.Statuses = []string{f.Status}
		}
		if f.Author > 0 {
			q.AuthorID = f.Author
		}
		if f.Category > 0 {
			q.TermIDs = []int64{f.Category}
		}
		posts, _, err := s.store.QueryPosts(ctx, q)
		check(err)
		var kept []*store.Post
		var ids []int64
		for _, p := range posts {
			if !f.keep(p.Date(), loc) {
				continue
			}
			kept = append(kept, p)
			ids = append(ids, p.ID)
		}
		posts = kept
		cats, err := s.store.TermsForPosts(ctx, ids, "category")
		check(err)
		tags, err := s.store.TermsForPosts(ctx, ids, "post_tag")
		check(err)
		customTerms := map[string]map[int64][]*store.Term{}
		for _, tax := range customTaxes {
			customTerms[tax], err = s.store.TermsForPosts(ctx, ids, tax)
			check(err)
		}
		if what != "all" {
			// wxr_cat_name() etc. for the terms of a filtered export only.
			seen := map[int64]bool{}
			for _, p := range posts {
				for _, t := range cats[p.ID] {
					if seen[t.ID] {
						continue
					}
					seen[t.ID] = true
					parent := ""
					if t.ParentID != 0 {
						if pt, err := s.store.GetTerm(ctx, t.ParentID); err == nil {
							parent = pt.Slug
						}
					}
					fmt.Fprintf(&b, "\t<wp:category><wp:term_id>%d</wp:term_id><wp:category_nicename>%s</wp:category_nicename><wp:category_parent>%s</wp:category_parent><wp:cat_name>%s</wp:cat_name>%s%s</wp:category>\n",
						t.ID, cdata(wxrSlug(t.Slug)), cdata(wxrSlug(parent)), cdata(t.Name), optDesc("wp:category_description", t.Description), wxrTermMeta(t))
				}
				for _, t := range tags[p.ID] {
					if seen[t.ID] {
						continue
					}
					seen[t.ID] = true
					fmt.Fprintf(&b, "\t<wp:tag><wp:term_id>%d</wp:term_id><wp:tag_slug>%s</wp:tag_slug><wp:tag_name>%s</wp:tag_name>%s%s</wp:tag>\n",
						t.ID, cdata(wxrSlug(t.Slug)), cdata(t.Name), optDesc("wp:tag_description", t.Description), wxrTermMeta(t))
				}
			}
		}
		// Comments and builder docs load per chunk of posts (wxr_export() pages through posts too).
		const chunk = 500
		var chunkComments map[int64][]*store.Comment
		chunkDocs := map[int64]bool{}
		for i, p := range posts {
			if i%chunk == 0 {
				ids := make([]int64, 0, chunk)
				for _, q := range posts[i:min(i+chunk, len(posts))] {
					ids = append(ids, q.ID)
				}
				var err error
				if x.Comments {
					chunkComments, err = s.store.ExportCommentsByPost(ctx, ids)
					check(err)
				}
				clear(chunkDocs)
				rows, err := s.store.Pool.Query(ctx, `SELECT post_id FROM web_builder_docs WHERE post_id = ANY($1)`, ids)
				check(err)
				if err == nil {
					for rows.Next() {
						var id int64
						if rows.Scan(&id) == nil {
							chunkDocs[id] = true
						}
					}
					check(rows.Err())
					rows.Close()
				}
			}
			b.WriteString("\t<item>\n")
			fmt.Fprintf(&b, "\t\t<title>%s</title>\n\t\t<link>%s</link>\n\t\t<pubDate>%s</pubDate>\n\t\t<dc:creator>%s</dc:creator>\n\t\t<guid isPermaLink=\"false\">%s</guid>\n\t\t<description></description>\n",
				cdata(p.Title), xmlEsc(lb.Permalink(p)), p.Date().UTC().Format(time.RFC1123Z), cdata(creator(p.AuthorID)), xmlEsc(lb.Home+"/?p="+itoa64(p.ID)))
			fmt.Fprintf(&b, "\t\t<content:encoded>%s</content:encoded>\n\t\t<excerpt:encoded>%s</excerpt:encoded>\n", cdata(p.Content), cdata(p.Excerpt))
			gmt := "0000-00-00 00:00:00"
			if p.PublishedAt != nil {
				gmt = p.PublishedAt.UTC().Format("2006-01-02 15:04:05")
			}
			fmt.Fprintf(&b, "\t\t<wp:post_id>%d</wp:post_id>\n\t\t<wp:post_date>%s</wp:post_date>\n\t\t<wp:post_date_gmt>%s</wp:post_date_gmt>\n\t\t<wp:post_modified>%s</wp:post_modified>\n\t\t<wp:post_modified_gmt>%s</wp:post_modified_gmt>\n",
				p.ID, cdata(wpDate(p.Date())), cdata(gmt), cdata(wpDate(p.ModifiedAt)), cdata(p.ModifiedAt.UTC().Format("2006-01-02 15:04:05")))
			fmt.Fprintf(&b, "\t\t<wp:comment_status>%s</wp:comment_status>\n\t\t<wp:ping_status>%s</wp:ping_status>\n\t\t<wp:post_name>%s</wp:post_name>\n\t\t<wp:status>%s</wp:status>\n\t\t<wp:post_parent>%d</wp:post_parent>\n\t\t<wp:menu_order>%d</wp:menu_order>\n\t\t<wp:post_type>%s</wp:post_type>\n\t\t<wp:post_password>%s</wp:post_password>\n\t\t<wp:is_sticky>%d</wp:is_sticky>\n",
				cdata(p.CommentStatus), cdata(p.PingStatus), cdata(wxrSlug(p.Slug)), cdata(p.Status), p.ParentID, p.MenuOrder, cdata(p.Type), cdata(p.Password), map[bool]int{true: 1}[p.Sticky])
			for _, t := range cats[p.ID] {
				fmt.Fprintf(&b, "\t\t<category domain=\"category\" nicename=\"%s\">%s</category>\n", xmlEsc(wxrSlug(t.Slug)), cdata(t.Name))
			}
			for _, t := range tags[p.ID] {
				fmt.Fprintf(&b, "\t\t<category domain=\"post_tag\" nicename=\"%s\">%s</category>\n", xmlEsc(wxrSlug(t.Slug)), cdata(t.Name))
			}
			for _, tax := range customTaxes {
				for _, t := range customTerms[tax][p.ID] {
					fmt.Fprintf(&b, "\t\t<category domain=\"%s\" nicename=\"%s\">%s</category>\n", xmlEsc(tax), xmlEsc(t.Slug), cdata(t.Name))
				}
			}
			if f := store.CanonicalPostFormat(p.Format); f != "standard" {
				fmt.Fprintf(&b, "\t\t<category domain=\"post_format\" nicename=\"post-format-%s\">%s</category>\n", xmlEsc(f), cdata(postFormatLabels[f]))
			}
			if p.FeaturedMediaID > 0 {
				b.WriteString(postmeta("_thumbnail_id", itoa64(p.FeaturedMediaID)))
			}
			// wxr_post_meta(): every meta row except _edit_lock.
			keys := make([]string, 0, len(p.Meta))
			for k := range p.Meta {
				if k != "_edit_lock" && k != "_edit_last" && k != demoMetaKey && k != demoMetaRef { // demo marks belong to this site's demo import
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				if k == store.OldSlugMeta { // one _wp_old_slug row per old slug, as WordPress stores them
					for _, old := range p.OldSlugs() {
						b.WriteString(postmeta(k, wxrSlug(old)))
					}
					continue
				}
				b.WriteString(postmeta(k, phpMaybeSerialize(p.Meta[k])))
			}
			if chunkDocs[p.ID] {
				b.WriteString(s.wbExportMeta(ctx, p.ID, postmeta)) // Pursae Web Builder doc (webbuilder_hooks.go)
			}
			for _, cm := range chunkComments[p.ID] {
				fmt.Fprintf(&b, "\t\t<wp:comment>\n\t\t\t<wp:comment_id>%d</wp:comment_id>\n\t\t\t<wp:comment_author>%s</wp:comment_author>\n\t\t\t<wp:comment_author_email>%s</wp:comment_author_email>\n\t\t\t<wp:comment_author_url>%s</wp:comment_author_url>\n\t\t\t<wp:comment_author_IP>%s</wp:comment_author_IP>\n\t\t\t<wp:comment_date>%s</wp:comment_date>\n\t\t\t<wp:comment_date_gmt>%s</wp:comment_date_gmt>\n\t\t\t<wp:comment_content>%s</wp:comment_content>\n\t\t\t<wp:comment_approved>%s</wp:comment_approved>\n\t\t\t<wp:comment_type>%s</wp:comment_type>\n\t\t\t<wp:comment_parent>%d</wp:comment_parent>\n\t\t\t<wp:comment_user_id>%d</wp:comment_user_id>%s\n\t\t</wp:comment>\n",
					cm.ID, cdata(cm.AuthorName), cdata(cm.AuthorEmail), cdata(cm.AuthorURL), cdata(cm.AuthorIP), cdata(wpDate(cm.CreatedAt)), cdata(cm.CreatedAt.UTC().Format("2006-01-02 15:04:05")),
					cdata(cm.Content), cdata(map[string]string{"approved": "1", "trash": "trash"}[cm.Status]+map[bool]string{true: "0"}[cm.Status == "pending"]), cdata(cm.Type), cm.ParentID, cm.UserID, wxrMetaRows("wp:commentmeta", cm.Meta))
			}
			b.WriteString("\t</item>\n")
		}
	}
	if what == "all" || what == "attachment" {
		atts, _, err := s.store.QueryAttachments(ctx, store.AttachmentQuery{Page: 1, PerPage: 100000})
		check(err)
		pllMedia := s.pllMediaExport(ctx) // Pursae Multi Language: per-language texts as _pll_media_i18n
		for _, a := range atts {
			if !f.keep(a.CreatedAt, loc) {
				continue
			}
			fileURL := s.uploadURLPlain(ctx, a.FilePath) // the file name, without a replaced file's ?v=
			fmt.Fprintf(&b, "\t<item>\n\t\t<title>%s</title>\n\t\t<link>%s</link>\n\t\t<pubDate>%s</pubDate>\n\t\t<dc:creator>%s</dc:creator>\n\t\t<guid isPermaLink=\"false\">%s</guid>\n\t\t<description></description>\n\t\t<content:encoded>%s</content:encoded>\n\t\t<excerpt:encoded>%s</excerpt:encoded>\n\t\t<wp:post_id>%d</wp:post_id>\n\t\t<wp:post_date>%s</wp:post_date>\n\t\t<wp:post_date_gmt>%s</wp:post_date_gmt>\n\t\t<wp:post_modified>%s</wp:post_modified>\n\t\t<wp:post_modified_gmt>%s</wp:post_modified_gmt>\n\t\t<wp:comment_status>open</wp:comment_status>\n\t\t<wp:ping_status>closed</wp:ping_status>\n\t\t<wp:post_name>%s</wp:post_name>\n\t\t<wp:status>%s</wp:status>\n\t\t<wp:post_parent>%d</wp:post_parent>\n\t\t<wp:menu_order>%d</wp:menu_order>\n\t\t<wp:post_type>%s</wp:post_type>\n\t\t<wp:post_password></wp:post_password>\n\t\t<wp:is_sticky>0</wp:is_sticky>\n\t\t<wp:attachment_url>%s</wp:attachment_url>\n%s\t</item>\n",
				cdata(a.Title), xmlEsc(fileURL), a.CreatedAt.UTC().Format(time.RFC1123Z), cdata(creator(a.UploaderID)), xmlEsc(fileURL), cdata(a.Description), cdata(a.Caption),
				a.ID, cdata(wpDate(a.CreatedAt)), cdata(a.CreatedAt.UTC().Format("2006-01-02 15:04:05")), cdata(wpDate(a.UpdatedAt)), cdata(a.UpdatedAt.UTC().Format("2006-01-02 15:04:05")),
				cdata(wp.SanitizeTitle(a.Title)), cdata("inherit"), a.PostID, a.MenuOrder, cdata("attachment"), cdata(fileURL), postmeta("_wp_attachment_image_alt", a.Alt)+pllMediaWXRMeta(pllMedia, a.ID, postmeta))
		}
	}
	if what == "all" {
		// Menu items are nav_menu_item posts in WordPress; their ids are offset so they never collide with post ids.
		for _, m := range menus {
			items, err := s.store.MenuItems(ctx, m.ID)
			check(err)
			for _, it := range items {
				id := wxrMenuItemBase + it.ID
				parent := int64(0)
				if it.ParentID != 0 {
					parent = wxrMenuItemBase + it.ParentID
				}
				now := time.Now()
				fmt.Fprintf(&b, "\t<item>\n\t\t<title>%s</title>\n\t\t<link>%s</link>\n\t\t<pubDate>%s</pubDate>\n\t\t<dc:creator>%s</dc:creator>\n\t\t<guid isPermaLink=\"false\">%s</guid>\n\t\t<description></description>\n\t\t<content:encoded>%s</content:encoded>\n\t\t<excerpt:encoded>%s</excerpt:encoded>\n\t\t<wp:post_id>%d</wp:post_id>\n\t\t<wp:post_date>%s</wp:post_date>\n\t\t<wp:post_date_gmt>%s</wp:post_date_gmt>\n\t\t<wp:post_modified>%s</wp:post_modified>\n\t\t<wp:post_modified_gmt>%s</wp:post_modified_gmt>\n\t\t<wp:comment_status>closed</wp:comment_status>\n\t\t<wp:ping_status>closed</wp:ping_status>\n\t\t<wp:post_name>%d</wp:post_name>\n\t\t<wp:status>publish</wp:status>\n\t\t<wp:post_parent>0</wp:post_parent>\n\t\t<wp:menu_order>%d</wp:menu_order>\n\t\t<wp:post_type>nav_menu_item</wp:post_type>\n\t\t<wp:post_password></wp:post_password>\n\t\t<wp:is_sticky>0</wp:is_sticky>\n\t\t<category domain=\"nav_menu\" nicename=\"%s\">%s</category>\n",
					cdata(it.Label), xmlEsc(lb.Home+"/?p="+itoa64(id)), now.UTC().Format(time.RFC1123Z), cdata(creator(u.ID)), xmlEsc(lb.Home+"/?p="+itoa64(id)), cdata(it.Description), cdata(it.AttrTitle),
					id, cdata(wpDate(now)), cdata(now.UTC().Format("2006-01-02 15:04:05")), cdata(wpDate(now)), cdata(now.UTC().Format("2006-01-02 15:04:05")), id, it.Order, xmlEsc(m.Slug), cdata(m.Name))
				b.WriteString(postmeta("_menu_item_type", it.Kind))
				b.WriteString(postmeta("_menu_item_menu_item_parent", itoa64(parent)))
				b.WriteString(postmeta("_menu_item_object_id", itoa64(it.TargetID)))
				b.WriteString(postmeta("_menu_item_object", it.Object))
				b.WriteString(postmeta("_menu_item_target", it.Target))
				b.WriteString(postmeta("_menu_item_classes", phpSerializeStrings(strings.Fields(it.Classes))))
				b.WriteString(postmeta("_menu_item_xfn", it.XFN))
				b.WriteString(postmeta("_menu_item_url", it.URL))
				b.WriteString("\t</item>\n")
			}
		}
	}
	b.WriteString("</channel>\n</rss>\n")
	if readErr != nil {
		return "", readErr
	}
	var authors strings.Builder
	slices.Sort(exported)
	for _, id := range exported {
		if x := users[id]; x != nil {
			fmt.Fprintf(&authors, "\t<wp:author><wp:author_id>%d</wp:author_id><wp:author_login>%s</wp:author_login><wp:author_email>%s</wp:author_email><wp:author_display_name>%s</wp:author_display_name><wp:author_first_name>%s</wp:author_first_name><wp:author_last_name>%s</wp:author_last_name></wp:author>\n",
				x.ID, cdata(x.Login), cdata(x.Email), cdata(x.DisplayName), cdata(x.Profile["first_name"]), cdata(x.Profile["last_name"]))
		}
	}
	authors.WriteString("\n")
	out := b.String()
	return out[:authorsAt] + authors.String() + out[authorsAt:], nil
}

// wxrMenuItemBase offsets menu item ids in exports: in WordPress menu items are posts with their own ids;
// here they live in their own table, so the export keeps them apart from post ids.
const wxrMenuItemBase int64 = 1_000_000_000

// wxrTermMeta is wxr_term_meta(): the rows of a term.
func wxrTermMeta(t *store.Term) string {
	return wxrMetaRows("wp:termmeta", t.Meta)
}

// wxrMetaRows writes the meta of a term or a comment, sorted by key.
func wxrMetaRows(tag string, meta map[string]any) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(meta)) {
		if k == demoMetaKey || k == demoMetaRef {
			continue
		}
		b.WriteString("<" + tag + "><wp:meta_key>" + cdata(k) + "</wp:meta_key><wp:meta_value>" + cdata(phpMaybeSerialize(meta[k])) + "</wp:meta_value></" + tag + ">")
	}
	return b.String()
}

// wxrCustomTypes are the post types registered by Pursae Custom Fields (empty while it is off),
// exported with "All content" like WordPress exports every post type with can_export.
func wxrCustomTypes() []string {
	acfgoRegistry.RLock()
	defer acfgoRegistry.RUnlock()
	out := make([]string, 0, len(acfgoRegistry.types))
	for name := range acfgoRegistry.types {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// wxrCustomTaxonomies are the taxonomies registered by Pursae Custom Fields (none while it is off)
// and wp_pattern_category.
func wxrCustomTaxonomies() []string {
	acfgoRegistry.RLock()
	defer acfgoRegistry.RUnlock()
	out := make([]string, 0, len(acfgoRegistry.taxes)+1)
	for name := range acfgoRegistry.taxes {
		out = append(out, name)
	}
	out = append(out, wxrPatternCategoryTax) // a reserved name, never a Custom Fields taxonomy
	sort.Strings(out)
	return out
}

// wxrPatternCategoryTax is the core taxonomy of pattern (wp_block) categories, exported and imported
// like the Pursae Custom Fields taxonomies (export_wp() writes every taxonomy's terms).
const wxrPatternCategoryTax = "wp_pattern_category"

// wxrIsCustomTaxonomy reports whether tax is registered by Pursae Custom Fields, or is the core
// pattern categories taxonomy.
func wxrIsCustomTaxonomy(tax string) bool {
	if tax == wxrPatternCategoryTax {
		return true
	}
	acfgoRegistry.RLock()
	defer acfgoRegistry.RUnlock()
	return acfgoRegistry.taxes[tax] != nil
}

// wxrTermsParentsFirst orders terms so every parent comes before its children (the importer
// resolves a parent by slug when it reads the child).
func wxrTermsParentsFirst(terms []*store.Term) []*store.Term {
	byID := map[int64]bool{}
	for _, t := range terms {
		byID[t.ID] = true
	}
	done := map[int64]bool{}
	out := make([]*store.Term, 0, len(terms))
	for len(out) < len(terms) {
		progress := false
		for _, t := range terms {
			if done[t.ID] || (t.ParentID != 0 && byID[t.ParentID] && !done[t.ParentID]) {
				continue
			}
			done[t.ID] = true
			out = append(out, t)
			progress = true
		}
		if !progress { // a parent loop: emit the rest as they are
			for _, t := range terms {
				if !done[t.ID] {
					done[t.ID] = true
					out = append(out, t)
				}
			}
		}
	}
	return out
}

func optDesc(tag, v string) string {
	if v == "" {
		return ""
	}
	return "<" + tag + ">" + cdata(v) + "</" + tag + ">"
}

// phpSerializeStrings is serialize() of a PHP list of strings, the way _menu_item_classes is stored.
func phpSerializeStrings(list []string) string {
	if len(list) == 0 {
		list = []string{""}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "a:%d:{", len(list))
	for i, v := range list {
		fmt.Fprintf(&b, "i:%d;s:%d:\"%s\";", i, len(v), v)
	}
	b.WriteString("}")
	return b.String()
}

// phpUnserializeStrings reads the string values of a serialized PHP array (a:N:{i:0;s:L:"v";...}).
// A plain (unserialized) value is returned as is.
func phpUnserializeStrings(v string) []string {
	if !strings.HasPrefix(v, "a:") {
		if v == "" {
			return nil
		}
		return strings.Fields(v)
	}
	var out []string
	for {
		i := strings.Index(v, "s:")
		if i < 0 {
			break
		}
		rest := v[i+2:]
		j := strings.Index(rest, ":\"")
		if j < 0 {
			break
		}
		n, err := strconv.Atoi(rest[:j])
		if err != nil || n < 0 || j+2+n > len(rest) {
			break
		}
		s := rest[j+2 : j+2+n]
		if s != "" {
			out = append(out, s)
		}
		v = rest[j+2+n:]
	}
	return out
}

// WXR import ------------------------------------------------------------------------

type wxrDoc struct {
	Channel struct {
		Authors    []wxrAuthor   `xml:"author"`
		Categories []wxrCategory `xml:"category"`
		Tags       []wxrTag      `xml:"tag"`
		Terms      []wxrTerm     `xml:"term"`
		Items      []wxrItem     `xml:"item"`
	} `xml:"channel"`
}

type wxrAuthor struct {
	ID          int64  `xml:"author_id"`
	Login       string `xml:"author_login"`
	Email       string `xml:"author_email"`
	DisplayName string `xml:"author_display_name"`
}

type wxrCategory struct {
	TermID int64     `xml:"term_id"`
	Slug   string    `xml:"category_nicename"`
	Parent string    `xml:"category_parent"`
	Name   string    `xml:"cat_name"`
	Desc   string    `xml:"category_description"`
	Meta   []wxrMeta `xml:"termmeta"`
}

type wxrTag struct {
	TermID int64     `xml:"term_id"`
	Slug   string    `xml:"tag_slug"`
	Name   string    `xml:"tag_name"`
	Desc   string    `xml:"tag_description"`
	Meta   []wxrMeta `xml:"termmeta"`
}

type wxrTerm struct {
	TermID   int64     `xml:"term_id"`
	Taxonomy string    `xml:"term_taxonomy"`
	Slug     string    `xml:"term_slug"`
	Parent   string    `xml:"term_parent"`
	Name     string    `xml:"term_name"`
	Desc     string    `xml:"term_description"`
	Meta     []wxrMeta `xml:"termmeta"`
}

// wxrHeader is what a WXR file says about its site outside the items: the authors and the terms.
type wxrHeader struct {
	Authors    []wxrAuthor
	Categories []wxrCategory
	Tags       []wxrTag
	Terms      []wxrTerm
}

// wxrMaxItemBytes bounds one element of a WXR file (an item, with its content, meta and comments). The
// XML decoder holds a whole text node in memory, so one giant node, or a CDATA section that is never
// closed, would otherwise read the rest of the file into memory. A variable for tests.
var wxrMaxItemBytes int64 = 256 << 20

var errWXRItemTooBig = errors.New("wxr element too large")

// wxrReader feeds the XML decoder: it stops with the context, and when more than max bytes were read since
// n was last reset (wxrScan resets it after every element it has finished).
type wxrReader struct {
	ctx context.Context
	r   io.Reader
	n   int64
	max int64
}

func (w *wxrReader) Read(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.n > w.max {
		return 0, errWXRItemTooBig
	}
	n, err := w.r.Read(p)
	w.n += int64(n)
	return n, err
}

// ctxReader makes a long copy observe ctx.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// wxrScan reads a WXR file token by token, so that only one <item> is in memory at a time (a large
// site's export is gigabytes: decoding it into a wxrDoc holds all of it, several times over). It
// calls header for each author, category, tag and term of the channel and item for each <item>, in
// file order; either may be nil. It stops at the first error of a callback. Parsing is as lenient as
// decoding a wxrDoc was (Strict off, any root element, elements matched by local name).
func wxrScan(ctx context.Context, r io.Reader, header func(v any), item func(*wxrItem) error) error {
	lr := &wxrReader{ctx: ctx, r: r, max: wxrMaxItemBytes}
	dec := xml.NewDecoder(lr)
	dec.Strict = false
	notWXR := func(err error) error {
		switch {
		case errors.Is(err, errWXRItemTooBig):
			return fmt.Errorf("an element of this WXR file is larger than %d MB (a tag or CDATA section that is never closed?)", lr.max>>20)
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, io.EOF):
			err = io.ErrUnexpectedEOF
		}
		return fmt.Errorf("this does not appear to be a WXR file: %w", err)
	}
	depth := 0 // 0 outside the root, 1 inside the root, 2 inside a channel
	for {
		tok, err := dec.Token()
		if err != nil {
			if depth == 0 && errors.Is(err, io.EOF) {
				return notWXR(io.EOF) // no root element at all
			}
			return notWXR(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				depth = 1
				continue
			}
			if depth == 1 && t.Name.Local == "channel" {
				depth = 2
				lr.n = 0
				continue
			}
			if depth == 1 {
				if err := dec.Skip(); err != nil {
					return notWXR(err)
				}
				lr.n = 0
				continue
			}
			var v any
			switch t.Name.Local {
			case "author":
				v = new(wxrAuthor)
			case "category":
				v = new(wxrCategory)
			case "tag":
				v = new(wxrTag)
			case "term":
				v = new(wxrTerm)
			case "item":
				v = new(wxrItem)
			}
			if v == nil {
				if err := dec.Skip(); err != nil {
					return notWXR(err)
				}
				lr.n = 0
				continue
			}
			if err := dec.DecodeElement(v, &t); err != nil {
				return notWXR(err)
			}
			lr.n = 0 // the bound is per element: the next one starts counting again
			wxrPlainText(v)
			if it, ok := v.(*wxrItem); ok {
				if item != nil {
					if err := item(it); err != nil {
						return err
					}
				}
			} else if header != nil {
				header(v)
			}
		case xml.EndElement:
			depth--
			if depth == 0 {
				return nil // the root element is closed: what follows is not read
			}
		}
	}
}

// wxrPlainText decodes the HTML entities of the fields WordPress keeps as HTML but Pursae keeps as
// plain text (escaped once on output): post titles (wp_filter_kses, or pasted as &#8217;), term
// names and comment/user names (_wp_specialchars on pre_term_name etc.: "&" is stored as "&amp;").
// WXR copies them as stored, so without this a page shows "History &amp; Religion" (issue #309).
// Content, excerpts and term descriptions stay HTML.
func wxrPlainText(v any) {
	switch v := v.(type) {
	case *wxrAuthor:
		v.DisplayName = wxrUnescape(v.DisplayName)
	case *wxrCategory:
		v.Name = wxrUnescape(v.Name)
	case *wxrTag:
		v.Name = wxrUnescape(v.Name)
	case *wxrTerm:
		v.Name = wxrUnescape(v.Name)
	case *wxrItem:
		v.Title = wxrUnescape(v.Title)
		for i := range v.Categories {
			v.Categories[i].Name = wxrUnescape(v.Categories[i].Name)
		}
		for i := range v.Comments {
			v.Comments[i].Author = wxrUnescape(v.Comments[i].Author)
		}
	}
}

// wxrUnescape is html.UnescapeString for a WordPress text field (a no-op without "&").
func wxrUnescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return html.UnescapeString(s)
}

// wxrReadHeader is the first pass over a WXR file: it reads the whole file once (so a file that is
// cut off or malformed fails here, before anything is imported), keeps the header and counts the
// items. Items are not kept.
func wxrReadHeader(ctx context.Context, r io.Reader) (*wxrHeader, int, error) {
	var h wxrHeader
	n := 0
	err := wxrScan(ctx, r, func(v any) {
		switch v := v.(type) {
		case *wxrAuthor:
			h.Authors = append(h.Authors, *v)
		case *wxrCategory:
			h.Categories = append(h.Categories, *v)
		case *wxrTag:
			h.Tags = append(h.Tags, *v)
		case *wxrTerm:
			h.Terms = append(h.Terms, *v)
		}
	}, func(*wxrItem) error { n++; return nil })
	if err != nil {
		return nil, 0, err
	}
	return &h, n, nil
}

// wxrMeta is a meta row of a post, a comment or a term.
type wxrMeta struct {
	Key   string `xml:"meta_key"`
	Value string `xml:"meta_value"`
}

type wxrItem struct {
	Title         string `xml:"title"`
	Creator       string `xml:"creator"`
	Content       string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Excerpt       string `xml:"http://wordpress.org/export/1.2/excerpt/ encoded"`
	PostID        int64  `xml:"post_id"`
	PostDate      string `xml:"post_date"`
	PostDateGMT   string `xml:"post_date_gmt"`
	CommentStatus string `xml:"comment_status"`
	PingStatus    string `xml:"ping_status"`
	Name          string `xml:"post_name"`
	Status        string `xml:"status"`
	Parent        int64  `xml:"post_parent"`
	MenuOrder     int    `xml:"menu_order"`
	Type          string `xml:"post_type"`
	Password      string `xml:"post_password"`
	Sticky        int    `xml:"is_sticky"`
	AttachmentURL string `xml:"attachment_url"`
	Categories    []struct {
		Domain   string `xml:"domain,attr"`
		Nicename string `xml:"nicename,attr"`
		Name     string `xml:",chardata"`
	} `xml:"category"`
	Meta     []wxrMeta `xml:"postmeta"`
	Comments []struct {
		ID       int64     `xml:"comment_id"`
		Author   string    `xml:"comment_author"`
		Email    string    `xml:"comment_author_email"`
		URL      string    `xml:"comment_author_url"`
		IP       string    `xml:"comment_author_IP"`
		Date     string    `xml:"comment_date"`
		DateGMT  string    `xml:"comment_date_gmt"`
		Content  string    `xml:"comment_content"`
		Approved string    `xml:"comment_approved"`
		Type     string    `xml:"comment_type"`
		Parent   int64     `xml:"comment_parent"`
		Meta     []wxrMeta `xml:"commentmeta"`
	} `xml:"comment"`
}

func (it *wxrItem) meta(key string) string {
	for _, m := range it.Meta {
		if m.Key == key {
			return m.Value
		}
	}
	return ""
}

type importReport struct {
	Posts, Pages, Blocks, Templates, Skipped, Terms, Comments, Attachments, MenuItems int // Templates: Theme Builder (wb_template)
	Products, Variations                                                              int // WooCommerce products into Pursae Commerce (wxr_products.go)
	SkippedOrders, SkippedCoupons                                                     int // WooCommerce records that are counted, not imported
	Forms                                                                             int // contact forms (Contact Form 7's or our own)
	Navigations, SkippedSiteEditor                                                    int // block theme menus made into menus; Site Editor items not imported (fonts)
	SiteEditor                                                                        int // templates, template parts, global styles and navigation menus imported (wxr_site_editor.go)
	Log                                                                               []string
}

// importCount is a row of the report's table.
type importCount struct {
	Label string
	N     int
}

// Counts lists what the import made, without the kinds it had nothing of.
func (r *importReport) Counts() []importCount {
	var out []importCount
	for _, c := range []importCount{{"Posts", r.Posts}, {"Pages", r.Pages}, {"Patterns", r.Blocks}, {"Theme Builder templates", r.Templates},
		{"Contact forms", r.Forms}, {"Menu items", r.MenuItems}, {"Media files", r.Attachments}, {"Comments", r.Comments},
		{"New categories and tags", r.Terms}, {"Products", r.Products}, {"Product variations", r.Variations}, {"Skipped items", r.Skipped},
		{"Skipped orders", r.SkippedOrders}, {"Skipped coupons", r.SkippedCoupons}} {
		if c.N > 0 {
			out = append(out, c)
		}
	}
	return out
}

// importWXR runs an import with the defaults of the old one-step importer: unknown authors go to
// the importer and attachments are downloaded.
func (s *Server) importWXR(c *gin.Context, u *store.User, data []byte) (*importReport, error) {
	return s.importWXRWith(c.Request.Context(), u, data, wxrImportOptions{FetchAttachments: true})
}

// wxrAuthorChoice is the "Assign Authors" answer for one author of the file: an existing user
// (UserID), a new user (NewLogin), or neither, which assigns the author's content to the importer.
type wxrAuthorChoice struct {
	UserID   int64  `json:"user_id,omitempty"`
	NewLogin string `json:"new_login,omitempty"`
}

// wxrImportOptions are the choices of the second importer step. A login that is not in Authors
// keeps the default: the user with that login when it exists here, the importer otherwise.
type wxrImportOptions struct {
	Authors          map[string]wxrAuthorChoice
	FetchAttachments bool // "Download and import file attachments"
	// LocalFile, when set, gives the file of an attachment that came with the import (a WP to Pursae
	// package, wp2p_import.go) by its id in the file: the path on disk and the original file name.
	// Attachments it does not know are downloaded when FetchAttachments is set.
	LocalFile func(postID int64) (path, name string, ok bool)
	// IDMap and TermMap, when set, receive the ids of the file mapped to ours: posts, attachments,
	// products and variations; terms.
	IDMap, TermMap map[int64]int64
	// MenuItemsOnce skips a menu item its menu already has (same label, kind, object, link and
	// parent), so importing the same site again does not add every menu item a second time.
	MenuItemsOnce bool
	// WooElsewhere: the import brings WooCommerce orders, refunds and coupons in another form (WP to
	// Pursae), so their WXR posts are skipped without being reported as left behind.
	WooElsewhere bool
	// Known, when set, gives our id of an item of the file that an earlier import of the same site
	// created (WP to Pursae keeps that map): the item is skipped as already there, even when it has no
	// slug to be found by (drafts). Its posts get the featured image and parent of the file when they
	// have none (a run that stopped before its backfills).
	Known map[int64]int64
	// OnMap, when set, is told every id of the file mapped to ours as soon as it is known ("post" for
	// posts, attachments, products and variations; "term" for terms), so an importer that keeps the map
	// (WP to Pursae) has it even when the run stops halfway. An error stops the import.
	OnMap func(kind string, old, id int64) error
}

func (s *Server) importWXRWith(ctx context.Context, u *store.User, data []byte, opts wxrImportOptions) (*importReport, error) {
	return s.importWXRStream(ctx, u, func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }, opts)
}

// errWXRStop ends a wxrScan from inside an iterator whose loop was left.
var errWXRStop = errors.New("wxr scan stopped")

// importWXRStream imports a WXR file without holding it in memory: open is called twice and must give
// the whole file each time. The first pass reads the authors and terms (the part of the file the
// items depend on, wherever it is in the file) and checks that the file is well formed, so a damaged
// file fails before anything is imported; the second pass imports the items one at a time. Only the
// items that are imported last (products, menu items, block theme navigation) are kept in memory until
// then.
func (s *Server) importWXRStream(ctx context.Context, u *store.User, open func() (io.ReadCloser, error), opts wxrImportOptions) (*importReport, error) {
	first, err := open()
	if err != nil {
		return nil, err
	}
	hdr, _, err := wxrReadHeader(ctx, first)
	first.Close()
	if err != nil {
		return nil, err
	}
	var scanErr error
	items := func(yield func(*wxrItem) bool) {
		rc, err := open()
		if err != nil {
			scanErr = err
			return
		}
		defer rc.Close()
		err = wxrScan(ctx, rc, nil, func(it *wxrItem) error {
			if !yield(it) {
				return errWXRStop
			}
			return nil
		})
		if err != nil && !errors.Is(err, errWXRStop) {
			scanErr = err
		}
	}
	rep := &importReport{}
	authors := map[string]int64{}
	matched := map[string]bool{} // logins that exist on this site (not mapped to the importer)
	for _, a := range hdr.Authors {
		choice, chosen := opts.Authors[a.Login]
		switch {
		case chosen && choice.UserID != 0:
			if ex, err := s.store.UserByID(ctx, choice.UserID); err == nil {
				authors[a.Login], matched[a.Login] = ex.ID, true
				continue
			}
		case chosen && choice.NewLogin != "":
			if id := s.wxrCreateAuthor(ctx, choice.NewLogin, a.Email, a.DisplayName); id != 0 {
				authors[a.Login], matched[a.Login] = id, true
				continue
			}
		case chosen: // assigned to the importer
			authors[a.Login] = u.ID
			continue
		}
		if ex, err := s.store.UserByLoginOrEmail(ctx, a.Login); err == nil {
			authors[a.Login], matched[a.Login] = ex.ID, true
		} else {
			authors[a.Login] = u.ID
		}
	}
	termID := map[string]int64{}
	oldTerms := map[int64]int64{} // processed_terms: term ids in the file -> ours
	// heads are the terms the file's header describes (name, description, parent slug), keyed by
	// taxonomy:slug. A term is created from its header entry, after its parent, wherever it is first
	// needed, so a child listed before its parent (or an item naming only the slug) gets the real
	// name, description and place in the tree.
	type wxrHeadTerm struct {
		slug, name, desc, parent string
		meta                     []wxrMeta
	}
	heads := map[string]*wxrHeadTerm{}
	resolving := map[string]bool{}
	var ensureTermDesc func(tax, slug, name, desc string, parent int64) int64
	var headTerm func(tax, slug string) int64
	ensureTerm := func(tax, slug, name string, parent int64) int64 {
		return ensureTermDesc(tax, slug, name, "", parent)
	}
	ensureTermDesc = func(tax, slug, name, desc string, parent int64) int64 {
		slug = wxrTermSlug(slug)
		key := tax + ":" + slug
		if id, ok := termID[key]; ok {
			return id
		}
		if t, err := s.store.TermBySlug(ctx, tax, slug); err == nil {
			termID[key] = t.ID
			return t.ID
		}
		if h := heads[key]; h != nil && !resolving[key] {
			return headTerm(tax, slug)
		}
		t := &store.Term{Taxonomy: tax, Slug: slug, Name: defaultStr(name, slug), Description: desc, ParentID: parent}
		if h := heads[key]; h != nil && len(h.meta) > 0 {
			t.Meta = map[string]any{}
			for _, m := range h.meta {
				t.Meta[m.Key] = wxrMetaValue(m.Value)
			}
		}
		if err := s.store.InsertTerm(ctx, t); err != nil {
			return 0
		}
		rep.Terms++
		termID[key] = t.ID
		return t.ID
	}
	// headTerm creates (or finds) a header term, its parent first; a parent the file does not
	// describe and this site does not have leaves the term at the top level, as process_categories().
	headTerm = func(tax, slug string) int64 {
		slug = wxrTermSlug(slug)
		key := tax + ":" + slug
		h := heads[key]
		if h == nil || resolving[key] {
			return 0
		}
		resolving[key] = true
		defer delete(resolving, key)
		var parent int64
		if h.parent != "" {
			pkey := tax + ":" + wxrTermSlug(h.parent)
			if id, ok := termID[pkey]; ok {
				parent = id
			} else if heads[pkey] != nil {
				parent = headTerm(tax, h.parent)
			} else if t, err := s.store.TermBySlug(ctx, tax, wxrTermSlug(h.parent)); err == nil {
				parent = t.ID
			}
		}
		return ensureTermDesc(tax, slug, h.name, h.desc, parent)
	}
	addHead := func(tax, slug, name, desc, parent string, meta []wxrMeta) {
		if slug = wxrTermSlug(slug); slug != "" {
			heads[tax+":"+slug] = &wxrHeadTerm{slug: slug, name: name, desc: desc, parent: parent, meta: meta}
		}
	}
	for _, cat := range hdr.Categories {
		addHead("category", cat.Slug, cat.Name, cat.Desc, cat.Parent, cat.Meta)
	}
	for _, t := range hdr.Tags {
		addHead("post_tag", t.Slug, t.Name, t.Desc, "", t.Meta)
	}
	for _, cat := range hdr.Categories {
		if id := headTerm("category", cat.Slug); cat.TermID != 0 {
			oldTerms[cat.TermID] = id
		}
	}
	for _, t := range hdr.Tags {
		if id := headTerm("post_tag", t.Slug); t.TermID != 0 {
			oldTerms[t.TermID] = id
		}
	}
	prodAttrs := map[string]*gooAttribute{} // pa_ taxonomies -> global attributes (wxr_products.go)
	// Navigation menus (nav_menu terms): found by slug, created when missing.
	menuBySlug := map[string]int64{}
	ensureMenu := func(slug, name string) int64 {
		if id, ok := menuBySlug[slug]; ok {
			return id
		}
		if all, err := s.store.Menus(ctx); err == nil {
			for _, m := range all {
				menuBySlug[m.Slug] = m.ID
			}
		}
		if id, ok := menuBySlug[slug]; ok {
			return id
		}
		id, err := s.store.CreateMenu(ctx, defaultStr(name, slug))
		if err != nil {
			return 0
		}
		menuBySlug[slug] = id
		return id
	}
	type customHead struct {
		tax string
		t   wxrTerm
	}
	var customHeads []customHead
	for _, t := range hdr.Terms {
		if t.Taxonomy == "nav_menu" && t.Slug != "" {
			ensureMenu(t.Slug, t.Name)
		}
		// WooCommerce's product taxonomies (attribute taxonomies get their global attribute first, whose
		// taxonomy here can differ from the file's: a non-ASCII slug gets an ASCII one).
		tax := t.Taxonomy
		if t.Slug != "" && strings.HasPrefix(t.Taxonomy, "pa_") {
			ga, err := s.wxrEnsureAttribute(ctx, prodAttrs, t.Taxonomy)
			if err != nil {
				rep.Log = append(rep.Log, fmt.Sprintf("Failed to import the product attribute %s: %v", t.Taxonomy, err))
				continue
			}
			tax = ga.Taxonomy()
		}
		// Terms of taxonomies registered here (Pursae Custom Fields, the store's product taxonomies);
		// others are skipped like posts of unknown types.
		if t.Slug != "" && (wxrIsCustomTaxonomy(tax) || wxrIsProductTaxonomy(tax)) {
			addHead(tax, t.Slug, t.Name, t.Desc, t.Parent, t.Meta)
			customHeads = append(customHeads, customHead{tax, t})
		}
	}
	for _, h := range customHeads {
		if id := headTerm(h.tax, h.t.Slug); h.t.TermID != 0 {
			oldTerms[h.t.TermID] = id
		}
	}
	if opts.OnMap != nil {
		for old, id := range oldTerms {
			if err := opts.OnMap("term", old, id); err != nil {
				return nil, err
			}
		}
	}
	idMap := map[int64]int64{}
	var mapErr error // the first error of opts.OnMap
	// remember maps an id of the file to ours. An item without wp:post_id (hand-written or third-party
	// files) has id 0, which every parentless item and unattached file points at: it is not mapped.
	remember := func(old, id int64) {
		if old != 0 {
			idMap[old] = id
			if opts.OnMap != nil && mapErr == nil {
				mapErr = opts.OnMap("post", old, id)
			}
		}
	}
	// stop is why the run must end now: the context ended (a shutdown) or the map could not be kept.
	stop := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return mapErr
	}
	knownFeatured := map[int64]int64{} // Known posts: our id -> _thumbnail_id in the file
	knownParents := map[int64]int64{}  // Known posts: our id -> parent id in the file
	loc := s.loc()
	urlMap := map[string]string{}       // attachment URLs in the file -> ours (backfill_attachment_urls)
	attSizes := map[string][]wxrSized{} // our attachment URLs -> their generated sizes
	featured := map[int64]int64{}       // our post id -> _thumbnail_id in the file
	postParents := map[int64]int64{}    // our post id -> parent id in the file (backfill_parents)
	attParents := map[int64]int64{}     // our attachment id -> parent post id in the file
	var imported []int64                // our post ids, for the URL backfill
	var existing []int64                // posts of the file that were already here: URL backfill too
	type menuItemRef struct {           // menu items are processed after posts and terms (process_menu_item)
		item *wxrItem
		menu int64
	}
	var menuItems []menuItemRef
	var products []*wxrItem        // imported once the media and posts are in (wxr_products.go)
	var navs []*wxrItem            // block theme navigation menus, made into menus at the end (wxr_site_editor.go)
	var siteTemplates []int64      // imported templates and parts: their navigation refs are remapped at the end
	wooSkipped := map[string]int{} // WooCommerce orders, coupons, ... counted by kind
	var zoneAt time.Time           // the newest dated item, and what it says about the clock of the file's site
	var zone time.Duration
	for it := range items {
		if err := stop(); err != nil {
			return nil, err
		}
		if d, at, ok := wxrZoneOffset(it); ok && it.Type != "nav_menu_item" && at.After(zoneAt) {
			zoneAt, zone = at, d
		}
		kind := it.Type
		if acfgoIsPostType(kind) { // a post type registered here by Pursae Custom Fields
			kind = "custom"
		}
		if id := opts.Known[it.PostID]; id != 0 && it.PostID != 0 && kind != "nav_menu_item" && s.wxrStillThere(ctx, it.Type, id, it, urlMap) {
			remember(it.PostID, id)
			if it.Type != "attachment" {
				existing = append(existing, id) // its URLs and builder doc, if the earlier run stopped before them
				if thumb, _ := strconv.ParseInt(it.meta("_thumbnail_id"), 10, 64); thumb != 0 {
					knownFeatured[id] = thumb
				}
				if it.Parent != 0 {
					knownParents[id] = it.Parent
				}
			}
			rep.Skipped++
			continue
		}
		if wxrSiteEditorTypes[kind] {
			rep.SkippedSiteEditor++
			continue
		}
		if kind == "wp_navigation" && it.Status == "publish" {
			navs = append(navs, it) // also made into a menu for classic themes and the Web Builder
		}
		if kind == wpGlobalStylesType {
			s.wxrImportGlobalStyles(ctx, u, it, rep)
			continue
		}
		if what, ok := wxrWooSkippedTypes[kind]; ok {
			if !opts.WooElsewhere {
				wooSkipped[what]++
				rep.Skipped++
			}
			continue
		}
		switch kind {
		case "post", "page", "wp_block", "wb_template", "custom", wpTemplateType, wpTemplatePartType, "wp_navigation", gontactPostType:
		case "product", "product_variation":
			if it.Status == "auto-draft" || it.Status == "trash" {
				rep.Skipped++
				continue
			}
			products = append(products, it)
			continue
		case "attachment":
			if it.Status == "trash" {
				rep.Skipped++
				continue
			}
			var localPath, localName string
			haveLocal := false
			if opts.LocalFile != nil {
				localPath, localName, haveLocal = opts.LocalFile(it.PostID)
			}
			if !haveLocal && !opts.FetchAttachments {
				rep.Skipped++
				continue
			}
			// post_exists(): the same title and date is the same media, so importing a file again (after
			// a partial run, say) does not download and add every file a second time.
			if t, ok := wxrTime(it.PostDate, it.PostDateGMT, loc); ok && it.Title != "" {
				var exID int64
				var exPath string
				if s.store.Pool.QueryRow(ctx, `SELECT id, file_path FROM media WHERE title = $1 AND date_trunc('second', created_at) = ANY($2) ORDER BY id LIMIT 1`,
					it.Title, wxrTimes(it, t, loc)).Scan(&exID, &exPath) == nil {
					rep.Log = append(rep.Log, fmt.Sprintf("Media “%s” already exists.", it.Title))
					remember(it.PostID, exID)
					if it.AttachmentURL != "" {
						urlMap[it.AttachmentURL] = s.uploadURL(ctx, exPath)
						s.wxrNoteSizes(ctx, exID, urlMap[it.AttachmentURL], attSizes)
					}
					rep.Skipped++
					continue
				}
			}
			var a *store.Attachment
			var err error
			if haveLocal {
				a, err = s.sideloadLocal(ctx, localPath, localName, authors[it.Creator])
			} else {
				a, err = s.sideloadURL(ctx, it.AttachmentURL, authors[it.Creator], 0)
			}
			if err != nil {
				rep.Log = append(rep.Log, fmt.Sprintf("Failed to import Media “%s”: %v", it.Title, err))
				rep.Skipped++
				continue
			}
			if it.Title != "" {
				a.Title = it.Title
				a.Slug = wp.SanitizeTitle(defaultStr(it.Name, it.Title))
			}
			a.Description, a.Caption, a.Alt = it.Content, it.Excerpt, it.meta("_wp_attachment_image_alt")
			if !u.Can("unfiltered_html", nil) { // the attachment's post_content / post_excerpt, as for posts
				a.Description, a.Caption = wp.KsesPost(a.Description), wp.KsesPost(a.Caption)
			}
			if a.UploaderID == 0 {
				a.UploaderID = u.ID
			}
			_ = s.store.UpdateAttachment(ctx, a)
			s.pllMediaImport(ctx, a.ID, it.meta(pllMediaWXRKey))
			if t, ok := wxrTime(it.PostDate, it.PostDateGMT, loc); ok {
				_, _ = s.store.Pool.Exec(ctx, `UPDATE media SET created_at = $2, uploader_id = $3 WHERE id = $1`, a.ID, t, nullable64(a.UploaderID))
			}
			remember(it.PostID, a.ID)
			urlMap[it.AttachmentURL] = s.uploadURL(ctx, a.FilePath)
			s.wxrNoteSizes(ctx, a.ID, urlMap[it.AttachmentURL], attSizes)
			if it.Parent != 0 {
				attParents[a.ID] = it.Parent
			}
			rep.Attachments++
			continue
		case "nav_menu_item":
			slug := ""
			for _, cat := range it.Categories {
				if cat.Domain == "nav_menu" {
					slug = cat.Nicename
				}
			}
			if slug == "" {
				rep.Log = append(rep.Log, "Menu item skipped due to missing menu slug")
				rep.Skipped++
				continue
			}
			menuID := ensureMenu(slug, slug)
			if menuID == 0 {
				rep.Log = append(rep.Log, fmt.Sprintf("Menu item skipped due to invalid menu slug: %s", slug))
				rep.Skipped++
				continue
			}
			menuItems = append(menuItems, menuItemRef{item: it, menu: menuID})
			continue
		default:
			rep.Log = append(rep.Log, fmt.Sprintf("Failed to import “%s”: Invalid post type %s", it.Title, it.Type))
			rep.Skipped++
			continue
		}
		if it.Status == "auto-draft" || it.Status == "trash" || it.Status == "inherit" {
			rep.Skipped++
			continue
		}
		undated := wxrUndated(it)
		if exID := s.wxrExistingPost(ctx, it, loc, undated); exID != 0 {
			rep.Log = append(rep.Log, fmt.Sprintf("%s “%s” already exists.", wxrTypeLabel(it.Type), it.Title))
			remember(it.PostID, exID)
			// A run that fetches the files this time (or resumes an interrupted one) still points
			// the post at them and gives it its featured image when it has none.
			existing = append(existing, exID)
			if thumb, _ := strconv.ParseInt(it.meta("_thumbnail_id"), 10, 64); thumb != 0 {
				knownFeatured[exID] = thumb
			}
			rep.Skipped++
			continue
		}
		// Theme Builder templates often have no slug (drafts, duplicates, ones enabled from the
		// list): the same title and content mean the same template, so a re-import does not add a
		// competing copy.
		if it.Type == "wb_template" && it.Name == "" {
			var exID int64
			if err := s.store.Pool.QueryRow(ctx, `SELECT id FROM posts WHERE type = 'wb_template' AND status <> 'trash'
				AND title = $1 AND content = $2 ORDER BY id LIMIT 1`, it.Title, it.Content).Scan(&exID); err == nil {
				rep.Log = append(rep.Log, fmt.Sprintf("%s “%s” already exists.", wxrTypeLabel(it.Type), it.Title))
				remember(it.PostID, exID)
				rep.Skipped++
				continue
			}
		}
		p := &store.Post{Type: it.Type, AuthorID: authors[it.Creator], Title: it.Title, Content: it.Content, Excerpt: it.Excerpt,
			Status: defaultStr(it.Status, "draft"), Slug: it.Name, MenuOrder: it.MenuOrder, Password: it.Password,
			CommentStatus: defaultStr(it.CommentStatus, "open"), PingStatus: defaultStr(it.PingStatus, "open"), Sticky: it.Sticky == 1, Format: "standard",
			Meta: map[string]any{}}
		if p.AuthorID == 0 {
			p.AuthorID = u.ID
		}
		if !u.Can("unfiltered_html", nil) { // wp_insert_post's content_save_pre, as every other save path
			p.Content, p.Excerpt = wp.KsesPost(p.Content), wp.KsesPost(p.Excerpt)
		}
		// A draft whose date was never fixed (post_date_gmt 0000-00-00) gets its date when published,
		// as in WordPress, instead of the day it was first written.
		if t, ok := wxrTime(it.PostDate, it.PostDateGMT, loc); ok && !undated {
			p.PublishedAt = &t
		}
		if parent, ok := idMap[it.Parent]; ok {
			p.ParentID = parent
		}
		var catIDs, tagIDs []int64
		customIDs := map[string][]int64{} // terms of Pursae Custom Fields taxonomies
		for _, cat := range it.Categories {
			switch cat.Domain {
			case "category":
				catIDs = append(catIDs, ensureTerm("category", cat.Nicename, cat.Name, 0))
			case "post_tag":
				tagIDs = append(tagIDs, ensureTerm("post_tag", cat.Nicename, cat.Name, 0))
			case "post_format":
				p.Format = store.CanonicalPostFormat(strings.TrimPrefix(cat.Nicename, "post-format-"))
			case "wp_theme": // the theme a template or part belongs to (rest_templates.go keeps it in meta)
				p.Meta["theme"] = sanitizeKey(defaultStr(cat.Nicename, cat.Name))
			case "wp_template_part_area":
				p.Meta["area"] = filterTemplatePartArea(defaultStr(cat.Nicename, cat.Name))
			default:
				if wxrIsCustomTaxonomy(cat.Domain) {
					if id := ensureTerm(cat.Domain, cat.Nicename, cat.Name, 0); id != 0 {
						customIDs[cat.Domain] = append(customIDs[cat.Domain], id)
					}
				}
			}
		}
		// Post meta: everything but the editor locks; _thumbnail_id is remapped once the media is in.
		var thumb int64
		var oldSlugs []any
		for _, m := range it.Meta {
			switch m.Key {
			case store.OldSlugMeta: // one row per old slug in the file; Pursae keeps them as a list
				if v := wxrTermSlug(m.Value); v != "" && !slices.Contains(oldSlugs, any(v)) {
					oldSlugs = append(oldSlugs, v)
				}
			case "_edit_lock", "_edit_last":
			case demoMetaKey, demoMetaRef: // another site's demo marks: Remove Demo Content here must not delete the import
			case "_thumbnail_id":
				thumb, _ = strconv.ParseInt(m.Value, 10, 64)
			default:
				p.Meta[m.Key] = m.Value
			}
		}
		if len(oldSlugs) > 0 {
			p.Meta[store.OldSlugMeta] = oldSlugs
		}
		seogoImportMeta(p.Meta) // Yoast SEO / Rank Math meta into Pursae SEO's keys (seogo_meta.go)
		wxrMetaLists(p.Meta)
		if kind == gontactPostType {
			if form, ok := p.Meta["_form"].(string); ok && !u.Can("unfiltered_html", nil) {
				p.Meta["_form"] = wp.KsesPost(form)
			}
			if rep.Forms == 0 {
				if err := s.gontactEnsureType(ctx); err != nil {
					return nil, err
				}
			}
		}
		if err := s.store.InsertPost(ctx, p); err != nil {
			rep.Log = append(rep.Log, fmt.Sprintf("Failed to import “%s”: %v", it.Title, err))
			continue
		}
		remember(it.PostID, p.ID)
		imported = append(imported, p.ID)
		if thumb != 0 {
			featured[p.ID] = thumb
		}
		if it.Parent != 0 && p.ParentID == 0 {
			postParents[p.ID] = it.Parent
		}
		for tax, ids := range customIDs {
			_ = s.store.SetPostTerms(ctx, p.ID, tax, ids)
		}
		switch kind {
		case "post":
			if len(catIDs) == 0 {
				catIDs = []int64{int64(s.settings.Int("default_category"))}
			}
			_ = s.store.SetPostTerms(ctx, p.ID, "category", catIDs)
			_ = s.store.SetPostTerms(ctx, p.ID, "post_tag", tagIDs)
			rep.Posts++
		case "page":
			rep.Pages++
		case "wb_template":
			rep.Templates++
		case wpTemplateType, wpTemplatePartType, "wp_navigation":
			rep.SiteEditor++
			if kind != "wp_navigation" {
				siteTemplates = append(siteTemplates, p.ID)
			}
		case "custom":
			rep.Posts++
		case gontactPostType:
			rep.Forms++
		default:
			rep.Blocks++
		}
		rep.Comments += s.wxrImportComments(ctx, u, it, p.ID, loc)
	}
	if scanErr != nil {
		return nil, scanErr
	}
	// WooCommerce products and variations, with their images (attachments are mapped by now).
	var urlRep *wxrURLRewriter
	if len(urlMap) > 0 {
		urlRep = wxrURLRewriterSized(urlMap, attSizes)
	}
	imported = append(imported, s.wxrImportProducts(ctx, u, products, &wxrProductEnv{ensureTerm: ensureTerm, idMap: idMap, remember: remember,
		authors: authors, loc: loc, urls: urlRep, attrs: prodAttrs}, rep)...)
	if err := stop(); err != nil {
		return nil, err
	}
	rep.SkippedOrders, rep.SkippedCoupons = wooSkipped["orders"], wooSkipped["coupons"]
	if line := wxrWooSkippedLog(wooSkipped); line != "" {
		rep.Log = append(rep.Log, line)
	}
	// backfill_parents(): parents that were imported after their children.
	for id, oldParent := range postParents {
		if parent, ok := idMap[oldParent]; ok {
			_ = s.store.SetPostParent(ctx, id, parent, false) // a file whose parents loop is kept loop-free
		}
	}
	for id, oldParent := range attParents {
		if parent, ok := idMap[oldParent]; ok {
			_, _ = s.store.Pool.Exec(ctx, `UPDATE media SET post_id = $2 WHERE id = $1`, id, parent)
		}
	}
	// remap_featured_images()
	for id, oldThumb := range featured {
		if att, ok := idMap[oldThumb]; ok {
			_, _ = s.store.Pool.Exec(ctx, `UPDATE posts SET featured_media_id = $2 WHERE id = $1`, id, att)
		}
	}
	// Posts an earlier, interrupted run created: what its backfills did not get to, where still empty.
	for id, oldThumb := range knownFeatured {
		if att, ok := idMap[oldThumb]; ok {
			_, _ = s.store.Pool.Exec(ctx, `UPDATE posts SET featured_media_id = $2 WHERE id = $1 AND featured_media_id IS NULL`, id, att)
		}
	}
	for id, oldParent := range knownParents {
		if parent, ok := idMap[oldParent]; ok && parent != id {
			_ = s.store.SetPostParent(ctx, id, parent, true)
		}
	}
	// backfill_attachment_urls(): links to the old site's uploads point at the imported files, longest URLs first.
	// Posts that were already here (an earlier run without the files, an interrupted run) are
	// rewritten too, as WordPress rewrites every post.
	var builderExisting []int64
	seenExisting := map[int64]bool{}
	for _, id := range imported {
		seenExisting[id] = true
	}
	backfill := slices.Clone(imported)
	for _, id := range existing {
		if seenExisting[id] {
			continue
		}
		seenExisting[id] = true
		backfill = append(backfill, id)
		if s.wxrBuilderPending(ctx, id) {
			builderExisting = append(builderExisting, id)
		}
	}
	if len(urlMap) > 0 {
		rep := wxrURLRewriterSized(urlMap, attSizes)
		for _, id := range backfill {
			p, err := s.store.GetPost(ctx, id)
			if err != nil {
				continue
			}
			if content := rep.Replace(p.Content); content != p.Content {
				p.Content = content
				_ = s.store.UpdatePost(ctx, p, u.ID)
			}
		}
	}
	// Author ids in the file -> ours (Theme Builder conditions). Only authors that exist here: a
	// rule about an author who was mapped to the importer is dropped, not moved to the importer.
	oldUsers := map[int64]int64{}
	for _, a := range hdr.Authors {
		if a.ID != 0 && matched[a.Login] {
			oldUsers[a.ID] = authors[a.Login]
		}
	}
	// Builder docs of new posts, and of posts an interrupted run created but did not finish.
	rep.Log = append(rep.Log, s.wbImportDocs(ctx, u, append(slices.Clone(imported), builderExisting...), urlMap, wbImportIDs{Posts: idMap, Terms: oldTerms, Users: oldUsers, Sizes: attSizes})...) // Pursae Web Builder docs (webbuilder_hooks.go)
	// process_menu_item(): items whose object was not imported are skipped (custom links always import).
	menuItemIDs := map[int64]int64{}
	menuOrphans := map[int64]int64{}
	for _, ref := range menuItems {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		it := ref.item
		kind := defaultStr(it.meta("_menu_item_type"), "custom")
		objectID, _ := strconv.ParseInt(it.meta("_menu_item_object_id"), 10, 64)
		switch kind {
		case "taxonomy":
			if id, ok := oldTerms[objectID]; ok {
				objectID = id
			} else {
				rep.Log = append(rep.Log, fmt.Sprintf("Menu item “%s” skipped due to missing taxonomy term.", it.Title))
				rep.Skipped++
				continue
			}
		case "post_type":
			if id, ok := idMap[objectID]; ok {
				objectID = id
			} else {
				rep.Log = append(rep.Log, fmt.Sprintf("Menu item “%s” skipped due to missing post.", it.Title))
				rep.Skipped++
				continue
			}
		case "custom":
			objectID = 0
		default:
			rep.Log = append(rep.Log, fmt.Sprintf("Menu item “%s” skipped due to invalid menu item type.", it.Title))
			rep.Skipped++
			continue
		}
		parentOld, _ := strconv.ParseInt(it.meta("_menu_item_menu_item_parent"), 10, 64)
		mi := &store.EditItem{MenuID: ref.menu, Kind: kind, Object: it.meta("_menu_item_object"), TargetID: objectID,
			URL: wxrNavSafeURL(it.meta("_menu_item_url")), Label: it.Title, Target: it.meta("_menu_item_target"),
			Classes: strings.Join(phpUnserializeStrings(it.meta("_menu_item_classes")), " "), XFN: it.meta("_menu_item_xfn"),
			AttrTitle: it.Excerpt, Description: it.Content, Order: it.MenuOrder, Status: "publish"}
		if parentOld != 0 {
			if pid, ok := menuItemIDs[parentOld]; ok {
				mi.ParentID = pid
			}
		}
		if opts.MenuItemsOnce {
			if exID := s.wxrSameMenuItem(ctx, mi); exID != 0 {
				menuItemIDs[it.PostID] = exID
				rep.Skipped++
				continue
			}
		}
		if err := s.store.AddMenuItem(ctx, mi); err != nil {
			rep.Log = append(rep.Log, fmt.Sprintf("Failed to import menu item “%s”: %v", it.Title, err))
			continue
		}
		menuItemIDs[it.PostID] = mi.ID
		if parentOld != 0 && mi.ParentID == 0 {
			menuOrphans[mi.ID] = parentOld
		}
		rep.MenuItems++
	}
	for id, parentOld := range menuOrphans {
		if pid, ok := menuItemIDs[parentOld]; ok {
			_, _ = s.store.Pool.Exec(ctx, `UPDATE menu_items SET parent_id = $2 WHERE id = $1`, id, pid)
		}
	}
	rep.Navigations = s.wxrImportNavigations(ctx, navs, idMap, oldTerms, rep)
	s.wxrRemapNavigationRefs(ctx, siteTemplates, idMap)
	if line := wxrSiteEditorLog(rep.SkippedSiteEditor); line != "" {
		rep.Log = append(rep.Log, line)
	}
	if rep.Forms > 0 && !s.gontactOn() {
		rep.Log = append(rep.Log, "The contact forms appear once Pursae Contact Form is active (Plugins).")
	}
	if !zoneAt.IsZero() {
		if _, here := zoneAt.In(loc).Zone(); time.Duration(here)*time.Second != zone {
			rep.Log = append(rep.Log, fmt.Sprintf("The file's site runs on %s, this one on %s. Dates keep their moment, so posts show another time here until the time zone under Settings › General is the same.",
				wxrZoneName(zone), wxrZoneName(time.Duration(here)*time.Second)))
		}
	}
	if opts.IDMap != nil {
		for k, v := range idMap {
			opts.IDMap[k] = v
		}
	}
	if opts.TermMap != nil {
		for k, v := range oldTerms {
			opts.TermMap[k] = v
		}
	}
	if !opts.FetchAttachments && opts.LocalFile == nil {
		rep.Log = append(rep.Log, "File attachments were not downloaded; links keep pointing at the old site. Import the file again with “Download and import file attachments” checked to fetch them.")
	}
	var all []int64
	for _, id := range termID {
		all = append(all, id)
	}
	_ = s.store.RecountTerms(ctx, all)
	if err := stop(); err != nil {
		return nil, err
	}
	return rep, nil
}

// wxrUndated reports whether a draft or pending item has no fixed date (post_date_gmt 0000-00-00,
// WordPress' "publish immediately"): it gets its date when it is published.
func wxrUndated(it *wxrItem) bool {
	switch it.Status {
	case "draft", "pending", "auto-draft", "":
	default:
		return false
	}
	g := strings.TrimSpace(it.PostDateGMT)
	return g == "" || strings.HasPrefix(g, "0000-00-00")
}

// wxrExistingPost is the importer's post_exists(): the post of the file that is already here, 0 when
// none. The slug is compared decoded (a non-Latin slug is %xx in the file), with the title; without
// a match by slug, the same type, title and date (or, for an undated draft, the same content) count
// as the same post, so importing a file again does not duplicate drafts and non-Latin posts.
func (s *Server) wxrExistingPost(ctx context.Context, it *wxrItem, loc *time.Location, undated bool) int64 {
	if it.Name != "" {
		if ex, err := s.store.PostBySlug(ctx, it.Type, wxrTermSlug(it.Name)); err == nil && ex.Title == it.Title {
			return ex.ID
		}
	}
	if it.Title == "" || it.Type == "wb_template" {
		return 0
	}
	var id int64
	if undated {
		if s.store.Pool.QueryRow(ctx, `SELECT id FROM posts WHERE type = $1 AND title = $2 AND content = $3 AND published_at IS NULL
			AND status NOT IN ('trash', 'auto-draft') ORDER BY id LIMIT 1`, it.Type, it.Title, it.Content).Scan(&id) == nil {
			return id
		}
		return 0
	}
	t, ok := wxrTime(it.PostDate, it.PostDateGMT, loc)
	if !ok {
		return 0
	}
	if s.store.Pool.QueryRow(ctx, `SELECT id FROM posts WHERE type = $1 AND title = $2 AND date_trunc('second', published_at) = ANY($3)
		AND status NOT IN ('trash', 'auto-draft') ORDER BY id LIMIT 1`, it.Type, it.Title, wxrTimes(it, t, loc)).Scan(&id) == nil {
		return id
	}
	return 0
}

// wxrNoteSizes records the generated sizes of an imported attachment under its URL here.
func (s *Server) wxrNoteSizes(ctx context.Context, id int64, fileURL string, sizes map[string][]wxrSized) {
	a, err := s.store.GetAttachment(ctx, id)
	if err != nil {
		return
	}
	list := []wxrSized{}
	ext := strings.ToLower(path.Ext(a.FilePath))
	for _, v := range a.Variants {
		if v.Width <= 0 || v.FilePath == "" || strings.ToLower(path.Ext(v.FilePath)) != ext {
			continue // another format (a WebP copy) is not a size of this file
		}
		list = append(list, wxrSized{W: v.Width, H: v.Height, URL: s.uploadURL(ctx, v.FilePath)})
	}
	sizes[fileURL] = list
}

// wxrBuilderPending reports whether a post still carries the Web Builder transport meta of an
// import (a run that stopped before turning it into a doc).
func (s *Server) wxrBuilderPending(ctx context.Context, id int64) bool {
	p, err := s.store.GetPostNoContent(ctx, id)
	if err != nil {
		return false
	}
	for _, k := range []string{wbWXRDocMeta, wbWXRPageMeta, wbWXRDetachedMeta} {
		if _, ok := p.Meta[k]; ok {
			return true
		}
	}
	return false
}

// wxrImportComments imports an item's comments (with their comment meta, such as a review's
// rating) under our post, keeping the thread; it returns how many were imported.
// The author URL and content pass the same filters as a comment saved in the admin (commentAuthorURL,
// and wp.KsesData unless u has unfiltered_html): the file's comments come from other people.
func (s *Server) wxrImportComments(ctx context.Context, u *store.User, it *wxrItem, postID int64, loc *time.Location) int {
	trusted := u != nil && u.Can("unfiltered_html", nil)
	n := 0
	commentIDs := map[int64]int64{}
	for _, cm := range it.Comments {
		nc := &store.Comment{PostID: postID, AuthorName: cm.Author, AuthorEmail: cm.Email, AuthorURL: commentAuthorURL(cm.URL), AuthorIP: cm.IP,
			Content: cm.Content, Type: defaultStr(cm.Type, "comment"), Status: "approved"}
		if !trusted {
			nc.Content = wp.KsesData(nc.Content)
		}
		if cm.Parent != 0 { // a comment without comment_id must not become every top-level comment's parent
			nc.ParentID = commentIDs[cm.Parent]
		}
		switch cm.Approved {
		case "1":
		case "spam":
			nc.Status = "spam"
		case "trash", "post-trashed": // trashed comments stay in the trash, out of the moderation queue
			nc.Status = "trash"
		default:
			nc.Status = "pending"
		}
		if len(cm.Meta) > 0 {
			nc.Meta = map[string]any{}
			for _, m := range cm.Meta {
				nc.Meta[m.Key] = wxrMetaValue(m.Value)
			}
		}
		if err := s.store.InsertComment(ctx, nc); err == nil {
			commentIDs[cm.ID] = nc.ID
			n++
			if t, ok := wxrTime(cm.Date, cm.DateGMT, loc); ok {
				_, _ = s.store.Pool.Exec(ctx, `UPDATE comments SET created_at = $2 WHERE id = $1`, nc.ID, t)
			}
		}
	}
	return n
}

func wxrTypeLabel(typ string) string {
	switch typ {
	case "wp_block":
		return "Pattern"
	case gontactPostType:
		return "Contact form"
	}
	return ucfirstStr(typ)
}

func ucfirstStr(v string) string {
	if v == "" {
		return v
	}
	return strings.ToUpper(v[:1]) + v[1:]
}

// Remote files -------------------------------------------------------------------------

// wxrFetchTransport, when set, carries attachment downloads (tests point it at an httptest server).
// nil = a transport that only connects to public addresses.
var wxrFetchTransport http.RoundTripper

// wxrSharedTransport carries every production download, so connections are pooled instead of a new
// Transport (and its idle connections) per file. Its dialer (wxrDial) keeps the public-hosts-only check.
var wxrSharedTransport = &http.Transport{DialContext: wxrDial, Proxy: nil, TLSHandshakeTimeout: 10 * time.Second,
	ResponseHeaderTimeout: wxrFetchTimeout, MaxIdleConns: 16, IdleConnTimeout: 90 * time.Second}

const wxrFetchTimeout = 30 * time.Second

// wxrPublicIP refuses loopback, private, link-local, multicast and unspecified addresses.
func wxrPublicIP(ip net.IP) bool { return publicIP(ip) }

// wxrCheckURL allows only http(s) URLs without credentials.
func wxrCheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("Invalid URL.")
	}
	return u, nil
}

// wxrDial resolves the host and connects only to a public address (the dialed address is the checked one).
func wxrDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	for _, ip := range ips {
		if !wxrPublicIP(ip.IP) {
			return nil, fmt.Errorf("Remote file %q resolves to a private address.", host)
		}
	}
	var last error
	for _, ip := range ips {
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	if last == nil {
		last = errors.New("could not resolve host")
	}
	return nil, last
}

// wxrFetch downloads one remote file (http(s) only, public hosts only, at most 5 redirects, 30 s).
func wxrFetch(ctx context.Context, raw string) (*http.Response, error) {
	u, err := wxrCheckURL(raw)
	if err != nil {
		return nil, err
	}
	rt := wxrFetchTransport
	if rt == nil {
		rt = wxrSharedTransport
	}
	client := &http.Client{Transport: rt, Timeout: wxrFetchTimeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("Too many redirects.")
		}
		_, err := wxrCheckURL(req.URL.String())
		return err
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Pursae/"+Version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("Remote server returned the following unexpected result: %s", resp.Status)
	}
	return resp, nil
}

// sideloadURL is media_sideload_image() / the importer's fetch_remote_file(): the file is downloaded
// into the uploads directory, image sizes are generated and the attachment is inserted.
func (s *Server) sideloadURL(ctx context.Context, rawURL string, uploaderID, postID int64) (*store.Attachment, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, errors.New("Invalid file URL.")
	}
	resp, err := wxrFetch(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	u, _ := url.Parse(rawURL)
	name := path.Base(u.Path)
	if name == "" || name == "/" || name == "." {
		return nil, errors.New("Invalid file name.")
	}
	a, err := s.insertAttachmentFile(ctx, name, resp.Body, uploaderID, postID)
	switch {
	case errors.Is(err, errUploadTooLarge):
		return nil, errors.New("Remote file is too large, limit is " + media.HumanSize(maxUploadBytes) + ".")
	case errors.Is(err, errUploadEmpty):
		return nil, errors.New("Zero size file downloaded.")
	}
	return a, err
}

// sideloadLocal is sideloadURL for a file on disk (a media file that came with a WP to Pursae package).
func (s *Server) sideloadLocal(ctx context.Context, file, name string, uploaderID int64) (*store.Attachment, error) {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "/" || name == "." || name == ".." {
		return nil, errors.New("Invalid file name.")
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// A file of a package is not an upload: it is kept whatever the upload limit is, up to wp2pMaxMedia.
	limit := wp2pMaxMedia()
	if st, err := f.Stat(); err == nil && st.Size() > limit {
		// Refused before a byte is written.
		return nil, errors.New("The file is too large, limit is " + media.HumanSize(limit) + " (PURSAE_WP2P_MAX_MEDIA_MB).")
	}
	a, err := s.insertAttachmentFileLimit(ctx, name, ctxReader{ctx, f}, uploaderID, 0, nil, limit)
	switch {
	case errors.Is(err, errUploadTooLarge):
		return nil, errors.New("The file is too large, limit is " + media.HumanSize(limit) + " (PURSAE_WP2P_MAX_MEDIA_MB).")
	case errors.Is(err, errUploadEmpty):
		return nil, errors.New("The file is empty.")
	}
	return a, err
}

// wxrStillThere reports whether our item id (from an earlier import) still exists; for an attachment
// it also maps the file's URL to ours, so content imported now links to it.
func (s *Server) wxrStillThere(ctx context.Context, typ string, id int64, it *wxrItem, urlMap map[string]string) bool {
	if typ == "attachment" {
		var file string
		if s.store.Pool.QueryRow(ctx, `SELECT file_path FROM media WHERE id = $1`, id).Scan(&file) != nil {
			return false
		}
		if it.AttachmentURL != "" {
			urlMap[it.AttachmentURL] = s.uploadURL(ctx, file)
		}
		return true
	}
	var one int
	return s.store.Pool.QueryRow(ctx, `SELECT 1 FROM posts WHERE id = $1 AND status <> 'trash'`, id).Scan(&one) == nil
}

// wxrSameMenuItem finds the item of mi's menu that mi repeats (same label, kind, object, target,
// link and parent): 0 when there is none.
func (s *Server) wxrSameMenuItem(ctx context.Context, mi *store.EditItem) int64 {
	items, err := s.store.MenuItems(ctx, mi.MenuID)
	if err != nil {
		return 0
	}
	for _, ex := range items {
		if ex.Label == mi.Label && ex.Kind == mi.Kind && ex.Object == mi.Object && ex.TargetID == mi.TargetID &&
			ex.URL == mi.URL && ex.ParentID == mi.ParentID {
			return ex.ID
		}
	}
	return 0
}

// wxrSized is one generated size of an imported image: its dimensions and URL here.
type wxrSized struct {
	W, H int
	URL  string
}

// wxrURLRewriter is backfill_attachment_urls(): links to the old site's uploads point at the
// imported files. A URL of the map is replaced as a whole; an image size of an imported file
// (photo-300x200.jpg next to photo.jpg, or next to photo-scaled.jpg, the big-image copy WordPress
// 5.3+ attaches while its sizes keep the original name) points at the imported file's size of the
// same dimensions, else the next larger one, else the file itself. A URL that only starts like an
// imported one (photography.jpg next to photo.jpg) is left alone.
type wxrURLRewriter struct {
	exact map[string]string     // old URL -> ours
	stems map[string]string     // old URL without extension (and without -scaled / -rotated) -> our file's URL
	sizes map[string][]wxrSized // our file's URL -> its sizes; nil: sizes named after the file
}

var (
	wxrURLToken = regexp.MustCompile(`https?://[^\s"'<>()\\,]+`)
	wxrSizedURL = regexp.MustCompile(`^(.+)-(\d{1,5})x(\d{1,5})(\.[A-Za-z0-9]{1,5})$`)
)

// wxrURLReplacer is the rewriter of urlMap with sizes named after the imported file
// (photo-300x200.jpg becomes <ours>-300x200.jpg).
func wxrURLReplacer(urlMap map[string]string) *wxrURLRewriter {
	return wxrURLRewriterSized(urlMap, nil)
}

// wxrURLRewriterSized is the rewriter of urlMap; sizes lists the generated sizes of our files.
func wxrURLRewriterSized(urlMap map[string]string, sizes map[string][]wxrSized) *wxrURLRewriter {
	r := &wxrURLRewriter{exact: map[string]string{}, stems: map[string]string{}, sizes: sizes}
	keys := make([]string, 0, len(urlMap))
	for k := range urlMap {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		r.exact[k] = urlMap[k]
	}
	for _, k := range keys {
		to := urlMap[k]
		ext := path.Ext(k)
		if ext == "" || path.Ext(to) == "" || strings.ContainsAny(k, "?#") {
			continue
		}
		stem := strings.TrimSuffix(k, ext)
		for _, st := range []string{stem, strings.TrimSuffix(stem, "-scaled"), strings.TrimSuffix(stem, "-rotated")} {
			if _, ok := r.stems[st]; !ok && st != "" {
				r.stems[st] = to
			}
		}
	}
	return r
}

// Replace rewrites every old upload URL in s.
func (r *wxrURLRewriter) Replace(s string) string {
	if r == nil || len(r.exact) == 0 || !strings.Contains(s, "://") {
		return s
	}
	return wxrURLToken.ReplaceAllStringFunc(s, func(tok string) string {
		// Sentence punctuation after a URL is not part of it.
		trail := ""
		for len(tok) > 0 && strings.ContainsRune(".;:!", rune(tok[len(tok)-1])) {
			trail = tok[len(tok)-1:] + trail
			tok = tok[:len(tok)-1]
		}
		if v, ok := r.rewrite(tok); ok {
			return v + trail
		}
		return tok + trail
	})
}

func (r *wxrURLRewriter) rewrite(tok string) (string, bool) {
	if v, ok := r.exact[tok]; ok {
		return v, true
	}
	base, rest := tok, ""
	if i := strings.IndexAny(tok, "?#"); i >= 0 {
		base, rest = tok[:i], tok[i:]
	}
	if v, ok := r.exact[base]; ok {
		return v + rest, true
	}
	m := wxrSizedURL.FindStringSubmatch(base)
	if m == nil {
		return "", false
	}
	to, ok := r.stems[m[1]]
	if !ok {
		return "", false
	}
	w, _ := strconv.Atoi(m[2])
	h, _ := strconv.Atoi(m[3])
	return r.sizeURL(to, w, h, m[4]) + rest, true
}

// sizeURL is our URL for the w×h size of file to.
func (r *wxrURLRewriter) sizeURL(to string, w, h int, ext string) string {
	list, known := r.sizes[to]
	if r.sizes == nil || !known {
		return strings.TrimSuffix(to, path.Ext(to)) + fmt.Sprintf("-%dx%d", w, h) + ext
	}
	var best *wxrSized
	for i := range list {
		sz := &list[i]
		if sz.W == w && sz.H == h {
			return sz.URL
		}
		if sz.W >= w && (best == nil || sz.W < best.W) {
			best = sz
		}
	}
	if best != nil {
		return best.URL
	}
	return to
}

// wxrTermSlug is a slug of the file as Pursae stores it: WXR writes non-ASCII slugs as %xx octets
// (WordPress' stored form), Pursae keeps the decoded UTF-8.
func wxrTermSlug(slug string) string {
	if strings.Contains(slug, "%") {
		return wp.SanitizeTitle(slug)
	}
	return slug
}

// wxrSlug writes a slug the way WordPress stores post_name and term slugs: non-ASCII letters as
// lowercase %xx octets (sanitize_title_with_dashes()), so the file imports into WordPress unchanged.
// Pursae keeps the decoded UTF-8 and wp.SanitizeTitle decodes it again on import.
func wxrSlug(slug string) string {
	var b strings.Builder
	for i := 0; i < len(slug); i++ {
		if c := slug[i]; c >= 0x80 {
			fmt.Fprintf(&b, "%%%02x", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
