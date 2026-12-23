package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/config"
	"wpgo/internal/store"
)

// bmgrPostJob submits one of the Backup Manager's forms and waits for the job it starts.
func bmgrPostJob(t *testing.T, c *http.Client, base string, srv *Server, form url.Values) *bmgrJob {
	t.Helper()
	tab := "create"
	if form.Get("file") != "" {
		tab = "restore&file=" + url.QueryEscape(form.Get("file"))
	}
	code, body, _ := get(t, c, base+"/wp-admin/admin?page=backup-manager&tab="+tab)
	if code != http.StatusOK {
		t.Fatalf("tab %s: %d", tab, code)
	}
	form.Set("_wpnonce", formNonce(t, body))
	code, _, loc := post(t, c, base+"/wp-admin/admin?page=backup-manager", form)
	m := regexp.MustCompile(`[?&]job=([0-9a-f]+)`).FindStringSubmatch(loc)
	if code != http.StatusFound || m == nil {
		t.Fatalf("%s: %d %s", form.Get("do"), code, loc)
	}
	return bmgrWaitJob(t, srv, m[1])
}

// "Pursae Commerce" and "Contact forms" are half posts. A backup of such a part alone carries
// its posts, terms, revisions and reviews, and a restore brings them back next to the site's other
// content; one that cannot (an archive of 0.8.9) says what is missing instead of plain success.
func TestBmgrPartBringsItsPosts(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	pool := srv.store.Pool
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.gontactActivate(ctx, 1); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	one := func(q string, a ...any) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, q, a...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return v
	}

	// Two products (one with a category, a review with a reply, a revision), a variation on an attribute, a form.
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: "Color"}); err != nil {
		t.Fatal(err)
	}
	red, mugs := termFor("pa_color", "Red"), termFor("product_cat", "Mugs")
	for _, x := range []*store.Term{red, mugs} {
		if err := srv.store.InsertTerm(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	mug := gooMakeSimple(t, srv, "Mug", 12, nil)
	cup := gooMakeSimple(t, srv, "Cup", 7, nil)
	exec(`INSERT INTO post_terms (post_id, term_id) VALUES ($1, $2)`, mug.ID, mugs.ID)
	exec(`INSERT INTO post_revisions (post_id, author_id, title, content) VALUES ($1, 1, 'Mug, first draft', 'old')`, mug.ID)
	exec(`INSERT INTO comments (id, post_id, author_name, content, type, status) VALUES (900, $1, 'Ann', 'Nice mug', 'review', 'approved')`, mug.ID)
	exec(`INSERT INTO comments (id, post_id, parent_id, author_name, content, status) VALUES (901, $1, 900, 'Shop', 'Thank you', 'approved')`, mug.ID)
	tee := gooNewProduct(gooTypeVariable)
	tee.Name, tee.Attributes = "Tee", []gooProductAttr{{Taxonomy: "pa_color", Options: []string{"red"}, Visible: true, Variation: true}}
	if err := srv.gooSaveProduct(ctx, tee, 1); err != nil {
		t.Fatal(err)
	}
	vr := gooNewProduct(gooTypeVariation)
	vr.ParentID, vr.Name, vr.RegularPrice, vr.VariationAttrs = tee.ID, "Tee - red", gooFloatPtr(9), map[string]string{"pa_color": "red"}
	if err := srv.gooSaveProduct(ctx, vr, 1); err != nil {
		t.Fatal(err)
	}
	form := srv.gontactDefaultForm()
	form.Title, form.AuthorID = "Ask us", 1
	if err := srv.gontactSave(ctx, form, 1); err != nil {
		t.Fatal(err)
	}
	page := &store.Post{Type: "page", Status: "publish", Title: "About", Slug: "about-us", AuthorID: 1, Meta: map[string]any{}}
	if err := srv.store.InsertPost(ctx, page); err != nil {
		t.Fatal(err)
	}

	shop := bmgrPostJob(t, c, base, srv, url.Values{"do": {"backup"}, "cat": {"commerce"}})
	forms := bmgrPostJob(t, c, base, srv, url.Values{"do": {"backup"}, "cat": {"forms"}})
	all := bmgrPostJob(t, c, base, srv, url.Values{"do": {"backup"}, "cat": allCats()})
	for _, j := range []*bmgrJob{shop, forms, all} {
		if j.State != "done" || j.Warnings != 0 {
			t.Fatalf("backup: %+v", j)
		}
	}
	m, err := bmgrReadManifest(filepath.Join(srv.bmgrDir(), shop.File))
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range m.Tables { // 0.8.9 would replace the whole table with it
		if tb.Name == "posts" || tb.Name == "terms" {
			t.Errorf("the part filed its rows under database/%s", tb.Name)
		}
	}
	if m, _ := bmgrReadManifest(filepath.Join(srv.bmgrDir(), all.File)); m == nil || len(m.Content) != 0 {
		t.Error("a full backup carries the products twice")
	}

	products := func() string {
		return one(`SELECT coalesce(string_agg(x, ', '), '') FROM (SELECT p.type || ':' || p.title AS x FROM posts p JOIN goo_products g ON g.post_id = p.id ORDER BY p.type, p.title) t`)
	}
	want := products()
	if want != "product:Cup, product:Mug, product:Tee, product_variation:Tee - red" {
		t.Fatalf("products before: %s", want)
	}
	wreck := func() {
		t.Helper()
		// Mug, Tee and the form are gone, Cup was renamed, Plate is newer than the backup, and a comment
		// of a page took a number the reviews had.
		exec(`DELETE FROM posts WHERE id = ANY($1)`, []int64{mug.ID, vr.ID, tee.ID, form.ID})
		exec(`DELETE FROM terms WHERE id = $1`, mugs.ID)
		exec(`UPDATE posts SET title = 'Cup, renamed' WHERE id = $1`, cup.ID)
		gooMakeSimple(t, srv, "Plate", 3, nil)
		exec(`DELETE FROM comments WHERE id = 900`)
		exec(`INSERT INTO comments (id, post_id, author_name, content, status) VALUES (900, $1, 'Bob', 'On the page', 'approved')`, page.ID)
	}
	check := func(what string) {
		t.Helper()
		if got := products(); got != want {
			t.Errorf("%s: products %q, want %q", what, got, want)
		}
		if got := one(`SELECT t.name FROM post_terms pt JOIN terms t ON t.id = pt.term_id WHERE pt.post_id = $1 AND t.taxonomy = 'product_cat'`, mug.ID); got != "Mugs" {
			t.Errorf("%s: category %q", what, got)
		}
		if got := one(`SELECT count(*)::text FROM terms WHERE taxonomy = 'pa_color' AND id = $1`, red.ID); got != "1" {
			t.Errorf("%s: %s attribute terms", what, got)
		}
		if got := one(`SELECT r.content || ' / ' || a.content FROM comments a JOIN comments r ON r.id = a.parent_id WHERE a.post_id = $1`, mug.ID); got != "Nice mug / Thank you" {
			t.Errorf("%s: review thread %q", what, got)
		}
		if got := one(`SELECT string_agg(title, ',') FROM post_revisions WHERE post_id = $1`, mug.ID); got != "Mug, first draft" {
			t.Errorf("%s: revisions %q", what, got)
		}
		if got := one(`SELECT content FROM comments WHERE post_id = $1`, page.ID); got != "On the page" {
			t.Errorf("%s: the page's comment became %q", what, got)
		}
		if got := one(`SELECT count(*)::text FROM posts WHERE type IN ('page', 'post') AND title IN ('About', 'Hello world!')`); got != "2" {
			t.Errorf("%s: %s of the site's own posts are left", what, got)
		}
		// The next ids clear the restored rows.
		for _, tb := range []string{"posts", "terms", "comments"} {
			var top, next int64
			if err := pool.QueryRow(ctx, `SELECT max(id) FROM `+tb).Scan(&top); err != nil {
				t.Fatal(err)
			}
			ins := map[string]string{"posts": `INSERT INTO posts (type, title) VALUES ('post', 'probe') RETURNING id`,
				"terms":    `INSERT INTO terms (taxonomy, slug, name) VALUES ('category', 'probe', 'probe') RETURNING id`,
				"comments": `INSERT INTO comments (post_id, content) VALUES (` + fmt.Sprint(page.ID) + `, 'probe') RETURNING id`}[tb]
			if err := pool.QueryRow(ctx, ins).Scan(&next); err != nil || next <= top {
				t.Errorf("%s: next id of %s = %d after %d: %v", what, tb, next, top, err)
			}
			exec(`DELETE FROM `+tb+` WHERE id = $1`, next)
		}
	}
	restore := func(file, cat string) *bmgrJob {
		t.Helper()
		return bmgrPostJob(t, c, base, srv, url.Values{"do": {"restore"}, "file": {file}, "cat": {cat}, "confirm": {"1"}})
	}

	// From the part's own backup, then the same part out of the full one.
	for what, file := range map[string]string{"part": shop.File, "full": all.File} {
		wreck()
		if j := restore(file, "commerce"); j.State != "done" || j.Warnings != 0 || j.Dropped != 0 {
			t.Fatalf("%s: %s %s, %d warnings\n%s", what, j.State, j.Error, j.Warnings, strings.Join(j.Log, "\n"))
		}
		check(what)
		if got := one(`SELECT count(*)::text FROM posts WHERE type = $1`, gontactPostType); got != "1" { // the installer's
			t.Errorf("%s: restoring Pursae Commerce touched the forms: %s", what, got)
		}
		if j := restore(forms.File, "forms"); j.State != "done" || j.Warnings != 0 {
			t.Fatalf("forms: %+v", j)
		}
		if got := one(`SELECT meta ->> '_form' FROM posts WHERE id = $1`, form.ID); !strings.Contains(got, "[submit") {
			t.Errorf("%s: the form came back as %q", what, got)
		}
	}
	_, body, _ := get(t, c, base+"/wp-admin/admin?page=backup-manager&tab=restore&file="+url.QueryEscape(shop.File))
	if !strings.Contains(body, "3 products") {
		t.Error("the restore screen does not say how many products the backup has")
	}

	// A post of the archive whose number this site gave to other content: refused, nothing changes.
	wreck()
	exec(`INSERT INTO posts (id, type, title, status) VALUES ($1, 'page', 'Price list', 'publish')`, mug.ID)
	before := products()
	if j := restore(shop.File, "commerce"); j.State != "error" || !strings.Contains(j.Error, "Price list") || products() != before {
		t.Errorf("a taken id: %s %q, products %s", j.State, j.Error, products())
	}
	// An "Add New" screen nobody saved does not stand in the way.
	exec(`UPDATE posts SET status = 'auto-draft' WHERE id = $1`, mug.ID)
	if j := restore(shop.File, "commerce"); j.State != "done" {
		t.Errorf("over an auto-draft: %s", j.Error)
	}
	check("over an auto-draft")

	// An archive of 0.8.9 has the goo_ rows only. It still restores, and says what it lacks.
	wreck()
	old := "backup-20250101-000000-0ld.zip"
	bmgrRewriteArchive(t, srv.bmgrDir(), shop.File, old, func(name string, data []byte) []byte {
		if name == "manifest.json" {
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			delete(m, "content")
			data, _ = json.Marshal(m)
		}
		return data
	})
	_, body, _ = get(t, c, base+"/wp-admin/admin?page=backup-manager&tab=restore&file="+url.QueryEscape(old))
	if !strings.Contains(body, "does not hold the products themselves") {
		t.Error("the restore screen does not say that the products are missing")
	}
	j := restore(old, "commerce")
	if j.State != "done" || j.Phase != "Done with warnings" || j.Dropped != 3 || one(`SELECT string_agg(title, ',') FROM posts WHERE type = 'product' AND id = $1`, cup.ID) != "Cup, renamed" {
		t.Errorf("an archive without the products: %s, %d dropped, %d warnings\n%s", j.Phase, j.Dropped, j.Warnings, strings.Join(j.Log, "\n"))
	}
	if w := strings.Join(j.warnings(), "\n"); !strings.Contains(w, "3 rows of goo_products were not restored") {
		t.Errorf("warnings: %s", w)
	}
}

// The restore must not trust what a part's entries say they are: rows of other types in them are ignored.
func TestBmgrPartContentIsFiltered(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.gontactActivate(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var archive string
	bmgrRun(t, srv, "backup", func(j *bmgrJob) (err error) {
		archive, err = srv.bmgrRunBackup(ctx, j, bmgrSelection{Categories: []string{"forms"}, UserMode: "all"})
		return err
	})
	crafted := "backup-20250101-000000-crafted.zip"
	bmgrRewriteArchive(t, srv.bmgrDir(), archive, crafted, func(name string, data []byte) []byte {
		if name == "content/forms/posts.jsonl" {
			const row = `, "slug": "", "excerpt": "", "content": "", "status": "publish", "password": "", "comment_status": "open", "ping_status": "open",
				"modified_at": "2026-12-01T00:00:00Z", "created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:00Z", "menu_order": 0,
				"comment_count": 0, "sticky": false, "format": "standard", "meta": {}}`
			for _, head := range []string{`{"id": 7001, "type": "page", "title": "Planted"`, `{"id": 7002, "type": "wpcf7_contact_form", "type": "page", "title": "Planted too"`,
				`{"id": 7003, "type": "wpcf7_contact_form", "title": "Real"`} {
				data = append(data, strings.ReplaceAll(head+row, "\n", " ")+"\n"...)
			}
		}
		return data
	})
	if _, err := os.Stat(filepath.Join(srv.bmgrDir(), crafted)); err != nil {
		t.Fatal(err)
	}
	j, err := srv.bmgrStart("restore")
	if err != nil {
		t.Fatal(err)
	}
	err = srv.bmgrRunRestore(ctx, j, bmgrRestoreReq{File: crafted, Categories: []string{"forms"}, Me: 1})
	srv.bmgrFinish(j, err)
	var got string
	if qerr := srv.store.Pool.QueryRow(ctx, `SELECT coalesce(string_agg(title, ','), '') FROM posts WHERE id BETWEEN 7001 AND 7003`).Scan(&got); qerr != nil {
		t.Fatal(qerr)
	}
	if err != nil || got != "Real" {
		t.Errorf("restored %q, %v", got, err)
	}
}

// The part of a backup made on the command line ends without "Success" when something was left out.
func TestBmgrCLIReportsDroppedRows(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("PURSAE_BACKUPS_DIR", dir)
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	mug := gooMakeSimple(t, srv, "Mug", 12, nil)
	code, out, _ := runOpsCLI(t, cfg, "backup", "create", "--parts=commerce", "--porcelain")
	name := strings.TrimSpace(out)
	if code != 0 || !bmgrNameRe.MatchString(name) {
		t.Fatalf("create: %d %q", code, out)
	}
	bmgrRewriteArchive(t, dir, name, "old.zip", func(n string, data []byte) []byte {
		if n == "manifest.json" {
			data = []byte(strings.Replace(string(data), `"content":`, `"not_content":`, 1))
		}
		return data
	})
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM posts WHERE id = $1`, mug.ID); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runOpsCLI(t, cfg, "backup", "restore", "old.zip", "--no-safety", "--yes")
	if code != 0 || strings.Contains(out, "Success") || !strings.Contains(errOut, "1 database row(s) were not restored") {
		t.Errorf("restore: %d\n%s\n%s", code, out, errOut)
	}
	code, out, errOut = runOpsCLI(t, cfg, "backup", "restore", name, "--no-safety", "--yes")
	if code != 0 || !strings.Contains(out, "Success: Restored commerce") {
		t.Errorf("restore: %d\n%s\n%s", code, out, errOut)
	}
}
