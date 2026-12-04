package server

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"wpgo/internal/config"
	"wpgo/internal/db"
	"wpgo/internal/store"
)

// queryCounter is a pgx tracer that counts the statements sent to the database.
type queryCounter struct {
	n   atomic.Int64
	log atomic.Bool // record statement texts in sql
	mu  sync.Mutex
	sql map[string]int // statement texts while logging (PURSAE_PERF_SQL=1)
}

func (q *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.n.Add(1)
	if q.log.Load() || config.Env("PERF_SQL") != "" {
		q.mu.Lock()
		if q.sql == nil {
			q.sql = map[string]int{}
		}
		k := strings.Join(strings.Fields(d.SQL), " ")
		if len(k) > 600 {
			k = k[:600]
		}
		q.sql[k]++
		if sub := config.Env("PERF_STACK"); sub != "" && strings.Contains(k, sub) {
			pcs := make([]uintptr, 30)
			frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
			var fn []string
			for {
				f, more := frames.Next()
				if strings.Contains(f.Function, "internal/server") {
					fn = append(fn, strings.TrimPrefix(f.Function, "wpgo/internal/server.")+":"+strconv.Itoa(f.Line))
				}
				if !more || len(fn) > 4 {
					break
				}
			}
			q.sql["STACK "+strings.Join(fn, " < ")]++
		}
		q.mu.Unlock()
	}
	return ctx
}

// dump logs the statements seen since the last dump, most frequent first.
func (q *queryCounter) dump(t *testing.T) {
	q.mu.Lock()
	defer q.mu.Unlock()
	type kv struct {
		k string
		n int
	}
	var list []kv
	for k, n := range q.sql {
		list = append(list, kv{k, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	for _, e := range list {
		k := e.k
		if len(k) > 160 {
			k = k[:160]
		}
		t.Logf("%4d %s", e.n, k)
	}
	q.sql = nil
}
func (q *queryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// newCountingTestServer is newTestServer (Web Builder off) on a pool whose statements are counted.
func newCountingTestServer(t *testing.T) (*httptest.Server, *http.Client, *Server, *queryCounter) {
	t.Helper()
	adminURL, testURL := config.Env("TEST_ADMIN_DB"), config.Env("TEST_DB")
	if adminURL == "" || testURL == "" {
		t.Skip("PURSAE_TEST_ADMIN_DB / PURSAE_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(testURL)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/")
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	admin.Close(ctx)
	cfg, err := pgxpool.ParseConfig(testURL)
	if err != nil {
		t.Fatal(err)
	}
	qc := &queryCounter{}
	cfg.ConnConfig.Tracer = qc
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	srv, err := New(ctx, config.Config{SiteURL: "http://" + ts.Listener.Addr().String(), UploadsDir: t.TempDir(), WebDir: "../../web",
		ThemeLibraryDir: "../../library/themes", SetupToken: testSetupToken}, db.NewPostgres(pool))
	if err != nil {
		t.Fatal(err)
	}
	closeTestServer(t, srv)
	ts.Config.Handler = srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	openSetupLink(t, c, ts.URL)
	return ts, c, srv, qc
}

// seedPerfPosts adds n posts with two categories, two tags and a featured image each, by an
// author with a media-library avatar.
func seedPerfPosts(t *testing.T, srv *Server, n int) {
	t.Helper()
	ctx := context.Background()
	var admin int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin)
	att := func(name string) *store.Attachment {
		a := &store.Attachment{UploaderID: admin, Slug: name, FilePath: "2026/11/" + name + ".jpg", Mime: "image/jpeg", Width: 1600, Height: 1067, Alt: name,
			Variants: []store.AttachmentVariant{
				{Name: "medium", FilePath: "2026/11/" + name + "-300x200.jpg", Width: 300, Height: 200, Mime: "image/jpeg"},
				{Name: "large", FilePath: "2026/11/" + name + "-1024x683.jpg", Width: 1024, Height: 683, Mime: "image/jpeg"},
				{Name: "post-thumbnail", FilePath: "2026/11/" + name + "-1200x800.jpg", Width: 1200, Height: 800, Mime: "image/jpeg"},
			}}
		if err := srv.store.InsertAttachment(ctx, a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	avatar := att("avatar")
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET meta = meta || jsonb_build_object('avatar_id', $2::bigint),
		profile = profile || '{"description":"Writes about meadows."}' WHERE id = $1`, admin, avatar.ID); err != nil {
		t.Fatal(err)
	}
	var terms []int64
	for _, tm := range []*store.Term{{Taxonomy: "category", Slug: "meadows", Name: "Meadows"}, {Taxonomy: "category", Slug: "rivers", Name: "Rivers"},
		{Taxonomy: "post_tag", Slug: "spring", Name: "Spring"}, {Taxonomy: "post_tag", Slug: "summer", Name: "Summer"}} {
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
		terms = append(terms, tm.ID)
	}
	for i := 0; i < n; i++ {
		img := att("photo-" + itoa(i+1))
		p := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: admin, Title: "Perf note " + itoa(i+1), FeaturedMediaID: img.ID,
			Content:       "<!-- wp:paragraph -->\n<p>Clover " + itoa(i+1) + ".</p>\n<!-- /wp:paragraph -->",
			CommentStatus: "open"})
		if err := srv.store.SetPostTerms(ctx, p.ID, "category", terms[:2]); err != nil {
			t.Fatal(err)
		}
		if err := srv.store.SetPostTerms(ctx, p.ID, "post_tag", terms[2:]); err != nil {
			t.Fatal(err)
		}
	}
	_ = srv.store.RecountTerms(ctx, terms)
}

var perfVolatile = regexp.MustCompile(`(_wpnonce|nonce|ver)=[0-9a-zA-Z]+|"nonce":"[^"]*"`)

// TestFrontQueryCount measures the statements a 10-post blog home costs on a Pursae Cache miss and
// keeps the loop free of per-post queries (posts × terms, author, avatar, featured image).
func TestFrontQueryCount(t *testing.T) {
	ts, c, srv, qc := newCountingTestServer(t)
	installAndLogin(t, ts, c)
	seedPerfPosts(t, srv, 10)
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	measure := func(path string) (int64, string) {
		t.Helper()
		before := qc.n.Load()
		qc.mu.Lock()
		qc.sql = nil
		qc.mu.Unlock()
		code, body, _ := get(t, anon, ts.URL+path)
		if code != http.StatusOK {
			t.Fatalf("%s: %d", path, code)
		}
		n := qc.n.Load() - before
		if config.Env("PERF_SQL") != "" && strings.Contains(path, "count") {
			qc.dump(t)
		}
		return n, body
	}
	measure("/?warm=1") // lazy settings and theme state
	n, body := measure("/?count=1")
	t.Logf("twentytwentyfive home, 10 posts: %d queries", n)
	if strings.Count(body, `class="wp-block-post `) < 10 {
		t.Fatalf("home lists %d posts", strings.Count(body, `class="wp-block-post `))
	}
	if out := config.Env("PERF_DUMP"); out != "" {
		_ = os.WriteFile(out+"/tt5-home.html", []byte(perfVolatile.ReplaceAllString(body, "$1=X")), 0o644)
	}
	if n > 20 {
		t.Errorf("twentytwentyfive home costs %d queries", n)
	}

	installLibraryTheme(t, c, ts.URL, "byte-notes", true)
	measure("/?warm=2")
	n, body = measure("/?count=2")
	t.Logf("byte-notes home, 10 posts: %d queries", n)
	// Post thumbnails: the first is the likely largest paint, the others load lazily.
	if hi, lazy := strings.Count(body, `decoding="async" fetchpriority="high" srcset`), strings.Count(body, `decoding="async" loading="lazy" srcset`); hi != 1 || lazy != 9 {
		t.Errorf("thumbnails: %d high priority, %d lazy; want 1 and 9", hi, lazy)
	}
	if out := config.Env("PERF_DUMP"); out != "" {
		_ = os.WriteFile(out+"/byte-notes-home.html", []byte(perfVolatile.ReplaceAllString(body, "$1=X")), 0o644)
	}
	if n > 26 {
		t.Errorf("byte-notes home costs %d queries", n)
	}
	// A %category%/%author% structure looks the category and author up through the same memo.
	if err := srv.settings.Set(context.Background(), map[string]any{"permalink_structure": "/%category%/%author%/%postname%/"}); err != nil {
		t.Fatal(err)
	}
	measure("/?warm=4")
	n, body = measure("/?count=4")
	t.Logf("byte-notes home, /%%category%%/%%author%%/ links: %d queries", n)
	if !strings.Contains(body, "/meadows/admin/perf-note-10/") {
		t.Error("home misses the category/author permalink")
	}
	if n > 25 {
		t.Errorf("byte-notes home with /%%category%%/ links costs %d queries", n)
	}
	if err := srv.settings.Set(context.Background(), map[string]any{"permalink_structure": "/%year%/%monthnum%/%day%/%postname%/"}); err != nil {
		t.Fatal(err)
	}

	posts, _, _ := srv.store.QueryPosts(context.Background(), store.PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, PerPage: 1})
	single := pathOf(t, ts.URL, srv.links(context.Background()).Permalink(posts[0]))
	measure(single + "?warm=3")
	n, body = measure(single + "?count=3")
	t.Logf("byte-notes single post: %d queries", n)
	if out := config.Env("PERF_DUMP"); out != "" {
		_ = os.WriteFile(out+"/byte-notes-single.html", []byte(perfVolatile.ReplaceAllString(body, "$1=X")), 0o644)
	}
	if n > 24 {
		t.Errorf("byte-notes single post costs %d queries", n)
	}
}

// TestCacheTagsWidgets: only pages that show a widget area, a list block or a shortcode carry the
// "widgets" tag (which every public post change purges); Twenty Twenty-Five's pages carry what they
// list instead, and a classic theme's sidebar pages keep "widgets".
func TestCacheTagsWidgets(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	seedPerfPosts(t, srv, 3)
	ctx := context.Background()
	tagsOf := func(path string) map[string]bool {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.appHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ts.URL+path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		out := map[string]bool{}
		for _, tag := range strings.Split(rec.Header().Get("X-WPGo-Cache-Tags"), ",") {
			out[strings.TrimSpace(tag)] = true
		}
		return out
	}
	posts, _, _ := srv.store.QueryPosts(ctx, store.PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, PerPage: 1})
	single := pathOf(t, ts.URL, srv.links(ctx).Permalink(posts[0]))
	var meadows int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM terms WHERE slug = 'meadows'`).Scan(&meadows)

	home := tagsOf("/")
	if home["widgets"] || !home["home"] || !home["archive:page"] || !home["term:"+itoa64(meadows)] {
		t.Errorf("twentytwentyfive home tags %v", home)
	}
	st := tagsOf(single)
	if st["widgets"] || !st["post:"+itoa64(posts[0].ID)] || !st["archive:post"] {
		t.Errorf("twentytwentyfive single tags %v", st)
	}

	// A post with a list block depends on every post, like a sidebar.
	lp := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: posts[0].AuthorID, Title: "Latest", Content: "<!-- wp:latest-posts /-->"})
	if tg := tagsOf(pathOf(t, ts.URL, srv.links(ctx).Permalink(lp))); !tg["widgets"] {
		t.Errorf("a post with core/latest-posts lacks widgets: %v", tg)
	}

	// A classic theme with a filled sidebar keeps "widgets" on every page.
	installLibraryTheme(t, c, ts.URL, "byte-notes", true)
	theme := srv.activeTheme()
	if len(theme.WidgetAreas) == 0 {
		t.Skip("byte-notes has no widget area")
	}
	var area int64
	if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO widget_areas (slug, name, theme) VALUES ($1, 'Sidebar', $2)
		ON CONFLICT (theme, slug) DO UPDATE SET name = EXCLUDED.name RETURNING id`, theme.WidgetAreas[0].ID, theme.Slug).Scan(&area); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO widgets (area_id, type, settings) VALUES ($1, 'block', '{"content":"<!-- wp:latest-posts /-->"}')`, area); err != nil {
		t.Fatal(err)
	}
	if tg := tagsOf("/"); !tg["widgets"] {
		t.Errorf("byte-notes home with a sidebar lacks widgets: %v", tg)
	}
	if tg := tagsOf(single); !tg["widgets"] {
		t.Errorf("byte-notes single with a sidebar lacks widgets: %v", tg)
	}
}

// TestGzipThroughCache: the admin (never cached) is compressed by gzipResponses; a page Pursae Cache
// stores and serves compressed itself is encoded once, not twice.
func TestGzipThroughCache(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	fetch := func(cl *http.Client, path string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := cl.Do(req) // an explicit Accept-Encoding: the transport leaves the body encoded
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var r io.Reader = resp.Body
		if resp.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			r = zr
		}
		b, _ := io.ReadAll(r)
		return resp, string(b)
	}
	resp, body := fetch(c, "/wp-admin/")
	if resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(body, "</html>") || !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
		t.Errorf("admin: encoding %q vary %q, html %v", resp.Header.Get("Content-Encoding"), resp.Header.Get("Vary"), strings.Contains(body, "</html>"))
	}
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	for i := 0; i < 2; i++ {
		resp, body = fetch(anon, "/")
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(strings.TrimSpace(body), "<!DOCTYPE html>") {
			t.Errorf("home #%d (%s): %d, %.40q", i+1, resp.Header.Get("X-WPGo-Cache"), resp.StatusCode, body)
		}
	}
}

// TestMenuAndContentImagesBatched: a menu's posts and terms and the media-library images of the content
// are loaded with one query each, however many there are.
func TestMenuAndContentImagesBatched(t *testing.T) {
	ts, c, srv, qc := newCountingTestServer(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	var admin int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin)
	var menu int64
	if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO menus (slug, name) VALUES ('main', 'Main') RETURNING id`).Scan(&menu); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO menu_locations (location, menu_id) VALUES ('primary', $1)`, menu); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		p := mustInsertPost(t, srv, &store.Post{Type: "page", AuthorID: admin, Title: "Menu page " + itoa(i+1), Status: "publish"})
		if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO menu_items (menu_id, sort_order, kind, object, target_id) VALUES ($1, $2, 'post_type', 'page', $3)`, menu, i, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	var cat int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM terms WHERE taxonomy = 'category' LIMIT 1`).Scan(&cat)
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO menu_items (menu_id, sort_order, kind, object, target_id) VALUES ($1, 9, 'taxonomy', 'category', $2)`, menu, cat); err != nil {
		t.Fatal(err)
	}
	addItem := func(order int, kind, object string, id int64) {
		t.Helper()
		if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO menu_items (menu_id, sort_order, kind, object, target_id) VALUES ($1, $2, $3, $4, $5)`, menu, order, kind, object, id); err != nil {
			t.Fatal(err)
		}
	}
	// Child pages share their parents' walk (links.Builder.Ancestors through the request memo): one
	// lookup per ancestor, not one per ancestor and page.
	section := mustInsertPost(t, srv, &store.Post{Type: "page", AuthorID: admin, Title: "Section", Slug: "section", Status: "publish"})
	var firstChild *store.Post
	for i := 0; i < 3; i++ {
		ch := mustInsertPost(t, srv, &store.Post{Type: "page", AuthorID: admin, Title: "Child " + itoa(i+1), Slug: "child-" + itoa(i+1), ParentID: section.ID, Status: "publish"})
		if firstChild == nil {
			firstChild = ch
		}
		addItem(10+i, "post_type", "page", ch.ID)
	}
	grand := mustInsertPost(t, srv, &store.Post{Type: "page", AuthorID: admin, Title: "Grandchild", Slug: "grandchild", ParentID: firstChild.ID, Status: "publish"})
	addItem(20, "post_type", "page", grand.ID)
	// Child categories: the parent's slug path is resolved once (links.Builder.CategoryPath).
	habitats := &store.Term{Taxonomy: "category", Slug: "habitats", Name: "Habitats"}
	if err := srv.store.InsertTerm(ctx, habitats); err != nil {
		t.Fatal(err)
	}
	for i, slug := range []string{"wetlands", "forests", "dunes"} {
		tm := &store.Term{Taxonomy: "category", Slug: slug, Name: slug, ParentID: habitats.ID}
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
		addItem(30+i, "taxonomy", "category", tm.ID)
	}
	// Latest posts (with authors) and latest comments of registered commenters: posts, users and
	// avatars in one query each, not one per row.
	for i := 0; i < 5; i++ {
		lp := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: admin, Title: "Listed " + itoa(i+1), Status: "publish", CommentStatus: "open"})
		if err := srv.store.InsertComment(ctx, &store.Comment{PostID: lp.ID, UserID: admin, AuthorName: "admin", AuthorEmail: "admin@example.com",
			Content: "Comment " + itoa(i+1), Status: "approved"}); err != nil {
			t.Fatal(err)
		}
	}
	var content strings.Builder
	for i := 0; i < 4; i++ {
		a := &store.Attachment{UploaderID: admin, Slug: "img" + itoa(i), FilePath: "2026/11/img" + itoa(i) + ".jpg", Mime: "image/jpeg", Width: 800, Height: 600,
			Variants: []store.AttachmentVariant{{Name: "medium", FilePath: "2026/11/img" + itoa(i) + "-300x225.jpg", Width: 300, Height: 225, Mime: "image/jpeg"}}}
		if err := srv.store.InsertAttachment(ctx, a); err != nil {
			t.Fatal(err)
		}
		content.WriteString(`<!-- wp:image {"id":` + itoa64(a.ID) + `} --><figure class="wp-block-image"><img src="/wp-content/uploads/2026/11/img` + itoa(i) + `.jpg" alt="" class="wp-image-` + itoa64(a.ID) + `"/></figure><!-- /wp:image -->` + "\n")
	}
	content.WriteString(`<!-- wp:latest-posts {"postsToShow":5,"displayAuthor":true} /-->` + "\n" + `<!-- wp:latest-comments {"commentsToShow":5} /-->` + "\n")
	p := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: admin, Title: "Gallery", Content: content.String(), Status: "publish"})
	anon := &http.Client{CheckRedirect: c.CheckRedirect}
	path := pathOf(t, ts.URL, srv.links(ctx).Permalink(p))
	get(t, anon, ts.URL+path+"?warm=1")
	qc.mu.Lock()
	qc.sql = nil
	qc.mu.Unlock()
	qc.log.Store(true)
	before := qc.n.Load()
	code, body, _ := get(t, anon, ts.URL+path+"?count=1")
	n := qc.n.Load() - before
	qc.log.Store(false)
	if code != http.StatusOK {
		t.Fatalf("single: %d", code)
	}
	t.Logf("single post with a 12-item menu (child pages, child categories), latest posts and comments: %d queries", n)
	for _, want := range []string{"Menu page 1", "Menu page 4", "img3-300x225.jpg 300w", `width="800" height="600"`,
		"/section/child-2/", "/section/child-1/grandchild/", "/category/habitats/dunes/", "Listed 5", "by admin",
		"wp-block-latest-comments__comment-author"} {
		if !strings.Contains(body, want) {
			t.Errorf("page misses %q", want)
		}
	}
	qc.mu.Lock()
	defer qc.mu.Unlock()
	for stmt, n := range qc.sql {
		if config.Env("PERF_SQL") != "" {
			t.Logf("%4d %.160s", n, stmt)
		}
		perItem := strings.Contains(stmt, "FROM posts WHERE id = $1") || strings.Contains(stmt, "FROM terms WHERE id = $1") ||
			strings.Contains(stmt, "FROM media WHERE id = $1") || strings.Contains(stmt, "FROM users WHERE id = $1")
		if perItem && n > 1 {
			t.Errorf("%d× %s", n, stmt)
		}
	}
	if n > 30 {
		t.Errorf("single post with menu and list blocks costs %d queries", n)
	}
}

// TestBlockLibraryHead: package themes load the block library with ?ver=; Hello Pursae loads only its
// common rules plus the styles of the core blocks the page prints.
func TestBlockLibraryHead(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	var admin int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&admin)
	p := mustInsertPost(t, srv, &store.Post{Type: "post", AuthorID: admin, Title: "Quoted", Status: "publish",
		Content: "<!-- wp:quote -->\n<blockquote class=\"wp-block-quote\"><!-- wp:paragraph -->\n<p>Hay.</p>\n<!-- /wp:paragraph --></blockquote>\n<!-- /wp:quote -->"})
	path := pathOf(t, ts.URL, srv.links(ctx).Permalink(p))
	anon := &http.Client{CheckRedirect: c.CheckRedirect}

	installLibraryTheme(t, c, ts.URL, "byte-notes", true)
	_, body, _ := get(t, anon, ts.URL+path)
	if !strings.Contains(body, "href='/wp-includes/css/dist/block-library/style.min.css?ver="+Version+"'") {
		t.Error("package theme: the block library has no ?ver=")
	}

	helloWithBuilderOff(t, srv)
	_, body, _ = get(t, anon, ts.URL+path+"?hello=1")
	if strings.Contains(body, "block-library/style.min.css") || strings.Contains(body, "wpgo:block-styles") {
		t.Error("Hello Pursae loads the whole block library")
	}
	for _, want := range []string{"href='/wp-includes/css/dist/block-library/common.min.css?ver=" + Version + "'", "<style id='wp-block-styles-inline-css'>", ".wp-block-quote", "hello-pursae-css"} {
		if !strings.Contains(body, want) {
			t.Errorf("Hello Pursae page misses %q", want)
		}
	}
}
