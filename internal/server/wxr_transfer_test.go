package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"wpgo/internal/caps"
	"wpgo/internal/config"
	"wpgo/internal/store"
)

// A WXR file names each date twice, on the clock of its own site and in GMT: the post keeps its moment.
func TestWXRTime(t *testing.T) {
	ist, ny := time.FixedZone("IST", 3*3600), time.FixedZone("NY", -5*3600)
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		name, local, gmt string
		loc              *time.Location
		want             time.Time
		ok               bool
	}{
		{"east of here", "2025-03-10 04:30:00", "2025-03-10 01:30:00", time.UTC, at("2025-03-10T01:30:00Z"), true},
		{"west of here", "2025-03-10 20:00:00", "2025-03-11 01:00:00", ist, at("2025-03-11T01:00:00Z"), true},
		{"undated draft", "2017-01-02 10:00:00", "0000-00-00 00:00:00", ny, at("2017-01-02T15:00:00Z"), true},
		{"no GMT", "2017-01-02 10:00:00", "", time.UTC, at("2017-01-02T10:00:00Z"), true},
		{"GMT of another day", "2025-03-10 04:30:00", "1970-01-01 00:00:00", time.UTC, at("2025-03-10T04:30:00Z"), true},
		{"GMT only", "", "2025-03-10 01:30:00", ist, at("2025-03-10T01:30:00Z"), true},
		{"none", "0000-00-00 00:00:00", "0000-00-00 00:00:00", time.UTC, time.Time{}, false},
	} {
		got, ok := wxrTime(tc.local, tc.gmt, tc.loc)
		if ok != tc.ok || (ok && !got.Equal(tc.want)) {
			t.Errorf("%s: %v %v, want %v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	for d, want := range map[time.Duration]string{0: "UTC", 3 * time.Hour: "UTC+3", -3*time.Hour - 30*time.Minute: "UTC-3:30", 5*time.Hour + 45*time.Minute: "UTC+5:45"} {
		if got := wxrZoneName(d); got != want {
			t.Errorf("zone %v: %q, want %q", d, got, want)
		}
	}
}

// Lists and maps in custom fields go through the file in PHP's format and come back as they were; an
// object, which cannot be told from a map afterwards, stays text.
func TestWXRMetaValues(t *testing.T) {
	for _, v := range []any{
		[]any{"red", "green"}, map[string]any{"a": "x", "b": []any{"1", "2"}}, []any{}, "plain", "ağaç", "1", "",
	} {
		s := phpMaybeSerialize(v)
		if got := wxrMetaValue(s); !reflect.DeepEqual(got, v) {
			t.Errorf("%#v → %q → %#v", v, s, got)
		}
	}
	if got := phpMaybeSerialize([]any{"ağ", float64(3), true}); got != `a:3:{i:0;s:3:"ağ";i:1;i:3;i:2;b:1;}` {
		t.Errorf("serialized: %s", got)
	}
	// A serialized value an earlier import kept as text goes back to WordPress as it came.
	if s := `a:1:{i:0;s:1:"x";}`; phpMaybeSerialize(s) != s {
		t.Errorf("a serialized text: %q", phpMaybeSerialize(s))
	}
	obj := `O:8:"stdClass":1:{s:1:"a";s:1:"b";}`
	if got := wxrMetaValue(obj); got != any(obj) {
		t.Errorf("object: %#v", got)
	}
}

// Export on a site in Istanbul, import on the emptied site in New York: the same moments, and everything the
// export screen names is there.
func TestWXRTransferRoundTrip(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	pool := srv.store.Pool
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	zone := func(name string) {
		t.Helper()
		if err := srv.settings.Set(ctx, map[string]any{"timezone_string": name}); err != nil {
			t.Fatal(err)
		}
	}
	zone("Europe/Istanbul")
	exec(`DELETE FROM posts`)
	if err := srv.gontactEnsureType(ctx); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().UTC().Truncate(time.Second).Add(2 * time.Hour)
	past := time.Date(2025, 3, 10, 1, 30, 0, 0, time.UTC)
	mk := func(p *store.Post) *store.Post {
		t.Helper()
		p.AuthorID = admin.ID
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	meta := map[string]any{"color": []any{"red", "green"}, "nested": map[string]any{"a": map[string]any{"b": "c"}}, "plain": "x"}
	old := mk(&store.Post{Type: "post", Status: "publish", Title: "Eski yazı", Content: "<p>a</p>", PublishedAt: &past, Meta: meta})
	mk(&store.Post{Type: "post", Status: "future", Title: "Gelecek yazı", Content: "<p>b</p>", PublishedAt: &soon})
	form := `<label>Ad [text* ad]</label> [submit "Gönder"]`
	mail := map[string]any{"subject": "Yeni", "recipient": "a@example.test", "active": true}
	mk(&store.Post{Type: gontactPostType, Status: "publish", Title: "İletişim", PublishedAt: &past, Meta: map[string]any{"_form": form, "_mail": mail}})
	exec(`INSERT INTO terms (taxonomy, name, slug, meta) VALUES ('category', 'Haber', 'haber', '{"renk":["a","b"]}')`)
	when := past.Add(26 * time.Hour)
	exec(`INSERT INTO comments (post_id, author_name, content, status, meta, created_at) VALUES ($1, 'Ann', 'onayli', 'approved', '{"rating":"5"}', $2)`, old.ID, when)
	exec(`INSERT INTO comments (post_id, author_name, content, status, created_at) VALUES ($1, 'Bin', 'bekleyen', 'pending', $2)`, old.ID, when)
	exec(`INSERT INTO comments (post_id, author_name, content, status, created_at) VALUES ($1, 'Can', 'istenmeyen', 'spam', $2)`, old.ID, when)

	file, err := srv.exportWXR(ctx, admin, wxrExport{What: "all", Comments: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<wp:post_date><![CDATA[2025-03-10 04:30:00]]></wp:post_date>", "<wp:post_date_gmt><![CDATA[2025-03-10 01:30:00]]></wp:post_date_gmt>",
		`a:2:{i:0;s:3:"red";i:1;s:5:"green";}`, "bekleyen", "<wp:comment_approved><![CDATA[0]]></wp:comment_approved>", gontactPostType} {
		if !strings.Contains(file, want) {
			t.Errorf("the file lacks %s", want)
		}
	}
	if strings.Contains(file, "istenmeyen") {
		t.Error("spam in the file")
	}

	exec(`DELETE FROM comments`)
	exec(`DELETE FROM posts`)
	exec(`DELETE FROM terms WHERE slug = 'haber'`)
	exec(`DELETE FROM content_types WHERE slug = $1`, gontactPostType) // a site that never had the plugin on
	zone("America/New_York")
	for round := range 2 { // the second import finds everything of the first
		rep, err := srv.importWXRWith(ctx, admin, []byte(file), wxrImportOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if round == 0 && (rep.Posts != 2 || rep.Forms != 1 || rep.Comments != 2) {
			t.Errorf("import: %s", importSummary(rep))
		}
		if round == 1 && rep.Posts+rep.Forms+rep.Comments != 0 {
			t.Errorf("second import: %s", importSummary(rep))
		}
		if log := strings.Join(rep.Log, "\n"); !strings.Contains(log, "The file's site runs on UTC+3, this one on UTC-") {
			t.Errorf("no line about the other time zone: %q", log)
		}
	}
	post := func(typ, title string) *store.Post {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `SELECT id FROM posts WHERE type = $1 AND title = $2`, typ, title).Scan(&id); err != nil {
			t.Fatalf("%s: %v", title, err)
		}
		p, err := srv.store.GetPost(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	got := post("post", "Eski yazı")
	if got.PublishedAt == nil || !got.PublishedAt.Equal(past) {
		t.Errorf("published at %v, want %v", got.PublishedAt, past)
	}
	for k, want := range meta {
		if !reflect.DeepEqual(got.Meta[k], want) {
			t.Errorf("field %s: %#v, want %#v", k, got.Meta[k], want)
		}
	}
	if p := post("post", "Gelecek yazı"); p.Status != "future" || p.PublishedAt == nil || !p.PublishedAt.Equal(soon) {
		t.Errorf("scheduled post: %s %v, want future %v", p.Status, p.PublishedAt, soon)
	}
	if p := post(gontactPostType, "İletişim"); p.Meta["_form"] != any(form) || fmt.Sprint(p.Meta["_mail"].(map[string]any)["recipient"]) != "a@example.test" {
		t.Errorf("form: %#v", p.Meta)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT meta FROM terms WHERE slug = 'haber'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var tm map[string]any
	if json.Unmarshal(raw, &tm); !reflect.DeepEqual(tm["renk"], []any{"a", "b"}) {
		t.Errorf("term meta: %s", raw)
	}
	var status, rating string
	var created time.Time
	if err := pool.QueryRow(ctx, `SELECT status, created_at FROM comments WHERE content = 'bekleyen'`).Scan(&status, &created); err != nil || status != "pending" || !created.Equal(when) {
		t.Errorf("pending comment: %s %v %v", status, created, err)
	}
	if err := pool.QueryRow(ctx, `SELECT meta->>'rating' FROM comments WHERE content = 'onayli'`).Scan(&rating); err != nil || rating != "5" {
		t.Errorf("comment meta: %q %v", rating, err)
	}
}

// A file imported by a release that stored the local date as it is does not come in twice.
func TestWXRReimportAfterDateRule(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err := srv.settings.Set(ctx, map[string]any{"timezone_string": "Europe/Istanbul"}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.importWXRWith(ctx, admin, []byte(wxrScanFixture), wxrImportOptions{}); err != nil {
		t.Fatal(err)
	}
	// What the earlier rule stored: 10:00 on this site's clock.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET published_at = $1 WHERE title = 'Привет'`, time.Date(2020, 1, 2, 7, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.importWXRWith(ctx, admin, []byte(wxrScanFixture), wxrImportOptions{}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE title = 'Привет'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d copies after importing the file again (%v)", n, err)
	}
}

// Without unfiltered_html the markup of an imported form is filtered like post content.
func TestWXRImportFormFiltered(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	past := time.Date(2025, 3, 10, 1, 30, 0, 0, time.UTC)
	if err := srv.gontactEnsureType(ctx); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.InsertPost(ctx, &store.Post{Type: gontactPostType, Status: "publish", Title: "Form", AuthorID: admin.ID, PublishedAt: &past,
		Meta: map[string]any{"_form": `<p>[text ad]</p><script>alert(1)</script>`}}); err != nil {
		t.Fatal(err)
	}
	file, err := srv.exportWXR(ctx, admin, wxrExport{What: gontactPostType})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM posts WHERE type = $1`, gontactPostType); err != nil {
		t.Fatal(err)
	}
	other := *admin
	other.Caps = caps.Grants{}
	for k, v := range admin.Caps {
		other.Caps[k] = v && k != "unfiltered_html"
	}
	if other.Can("unfiltered_html", nil) {
		t.Fatal("the capability cannot be taken from a copy of the user")
	}
	if _, err := srv.importWXRWith(ctx, &other, []byte(file), wxrImportOptions{}); err != nil {
		t.Fatal(err)
	}
	var form string
	if err := srv.store.Pool.QueryRow(ctx, `SELECT meta->>'_form' FROM posts WHERE type = $1`, gontactPostType).Scan(&form); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(form, "<script") || !strings.Contains(form, "[text ad]") {
		t.Errorf("form: %q", form)
	}
}

// `export` writes the file of Tools › Export; it asks before it replaces one and refuses what a WXR file cannot hold.
func TestExportCLI(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	out := filepath.Join(t.TempDir(), "site.xml")
	if code, _, errs := runOpsCLI(t, cfg, "export", "--output="+out); code != 0 {
		t.Fatalf("export: %d %s", code, errs)
	}
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), "<wp:wxr_version>") || !strings.Contains(string(b), "</rss>") {
		t.Fatalf("file: %v, %d bytes", err, len(b))
	}
	if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if code, _, errs := runOpsCLI(t, cfg, "export", "--output="+out); code == 0 || !strings.Contains(errs, "--force") {
		t.Errorf("replaced a file without --force: %d %s", code, errs)
	}
	if code, _, _ := runOpsCLI(t, cfg, "export", "--output="+out, "--force"); code != 0 {
		t.Errorf("--force: %d", code)
	}
	if code, xml, _ := runOpsCLI(t, cfg, "export", "--stdout", "--post_type=page"); code != 0 || !strings.HasPrefix(xml, "<?xml") || strings.Contains(xml, "<wp:post_type><![CDATA[post]]>") {
		t.Errorf("--stdout --post_type=page: %d", code)
	}
	if code, xml, _ := runOpsCLI(t, cfg, "export", "--stdout", "--post_type=post", "--start_date=2001-01-01", "--end_date=2001-02-03"); code != 0 || strings.Contains(xml, "<item>") {
		t.Errorf("items outside the dates: %d", code)
	}
	for _, bad := range [][]string{{"--post_type=product"}, {"--start_date=gestern"}, {"--category=no-such"}, {"--author=nobody"}, {"--stdout", "--output=x"}} {
		if code, _, errs := runOpsCLI(t, cfg, append([]string{"export"}, bad...)...); code == 0 || errs == "" {
			t.Errorf("export %v: %d %q", bad, code, errs)
		}
	}
}

// PHP's serialize() format names the length of each string: a replacement corrects it, at every depth.
func TestPHPReplace(t *testing.T) {
	const old, repl = "http://old.test", "https://brand-new.example.test"
	for in, want := range map[string]string{
		`a:1:{s:3:"url";s:16:"http://old.test/";}`:                          `a:1:{s:3:"url";s:31:"https://brand-new.example.test/";}`,
		`a:2:{i:0;s:2:"ağ";i:1;s:15:"http://old.test";}`:                    "",
		`a:2:{i:0;s:3:"ağ";i:1;s:15:"http://old.test";}`:                    `a:2:{i:0;s:3:"ağ";i:1;s:30:"https://brand-new.example.test";}`,
		`O:3:"Foo":2:{s:1:"a";N;s:1:"b";a:1:{i:0;s:15:"http://old.test";}}`: `O:3:"Foo":2:{s:1:"a";N;s:1:"b";a:1:{i:0;s:30:"https://brand-new.example.test";}}`,
		`s:30:"a:1:{i:0;s:15:"http://old.test";}";`:                         "",
		`s:33:"a:1:{i:0;s:15:"http://old.test";}";`:                         `s:48:"a:1:{i:0;s:30:"https://brand-new.example.test";}";`,
		`text s:15:"http://old.test";`:                                      "",
		`a:1:{s:15:"http://old.test";d:1.5;}x`:                              "",
	} {
		got, ok := phpReplace(in, old, repl, 0)
		if (want == "") == ok || (want != "" && got != want) {
			t.Errorf("%s\n got %v %s\nwant %s", in, ok, got, want)
		}
		if ok {
			if _, err := phpUnserialize(got); err != nil {
				t.Errorf("%s: not readable any more: %v", got, err)
			}
		}
	}
}

func TestSearchReplaceSerialized(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	pool := srv.store.Pool
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	php := `a:1:{s:3:"url";s:17:"http://shop.test/";}`
	p := &store.Post{Type: "post", Status: "publish", Title: "T", AuthorID: admin.ID, Content: "see http://shop.test/a",
		Meta: map[string]any{"_x": php, "_y": "http://shop.test/", "http://shop.test": "key"}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"siteurl": "http://shop.test"}); err != nil {
		t.Fatal(err)
	}
	code, _, errs := runOpsCLI(t, cfg, "search-replace", "shop.test", "my-shop.test", "--yes")
	if code != 0 {
		t.Fatalf("search-replace: %d %s", code, errs)
	}
	if !strings.Contains(errs, "option update siteurl 'http://my-shop.test'") {
		t.Errorf("no word about siteurl, which was left out: %q", errs)
	}
	var x, y, k, content string
	if err := pool.QueryRow(ctx, `SELECT meta->>'_x', meta->>'_y', coalesce(meta->>'http://my-shop.test', ''), content FROM posts WHERE id = $1`, p.ID).Scan(&x, &y, &k, &content); err != nil {
		t.Fatal(err)
	}
	if x != `a:1:{s:3:"url";s:20:"http://my-shop.test/";}` || y != "http://my-shop.test/" || k != "key" || content != "see http://my-shop.test/a" {
		t.Errorf("after the replacement: %q %q %q %q", x, y, k, content)
	}
}

// The address the site uses against PURSAE_SITE_URL.
func TestSiteAddressMismatch(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	set := func(siteurl, home string) {
		t.Helper()
		for k, v := range map[string]string{"siteurl": siteurl, "home": home} {
			if err := srv.settings.Set(ctx, map[string]any{k: v}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		env     string
		fromReq bool
		siteurl string
		want    string
	}{
		{"https://blog.example.test", false, "http://localhost:8233", "http://localhost:8233"},
		{"https://blog.example.test", false, "https://Blog.example.test:443/", ""},
		{"http://localhost:8088", false, "https://blog.example.test", ""},
		{"http://localhost:8088", true, "https://blog.example.test", ""},
	} {
		set(tc.siteurl, tc.siteurl)
		srv.cfg.SiteURL, srv.cfg.SiteURLFromRequest = tc.env, tc.fromReq
		if got := srv.SiteAddressMismatch(); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
	set(ts.URL, ts.URL)
	srv.cfg.SiteURL, srv.cfg.SiteURLFromRequest = "https://blog.example.test", false
	for _, page := range []string{"/wp-admin/options-general", "/wp-admin/site-health"} {
		if _, body, _ := get(t, c, ts.URL+page); !strings.Contains(body, "PURSAE_SITE_URL on the server says https://blog.example.test") {
			t.Errorf("%s does not say that the addresses differ", page)
		}
	}
	srv.cfg.SiteURL = ts.URL
	if _, body, _ := get(t, c, ts.URL+"/wp-admin/options-general"); strings.Contains(body, "PURSAE_SITE_URL on the server says") {
		t.Error("a notice without a difference")
	}
}

// Times of db query carry their zone in every format.
func TestDBQueryTimes(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	for _, format := range []string{"table", "csv", "json"} {
		code, out, errs := runOpsCLI(t, cfg, "db", "query", "SELECT created_at FROM users LIMIT 1", "--format="+format)
		if code != 0 || !strings.Contains(out, "T") || !strings.Contains(out, "Z") && !strings.Contains(out, "+") && strings.Count(out, "-") < 3 {
			t.Errorf("%s: %d %q %q", format, code, out, errs)
		}
	}
}

// A command run beside a site whose active theme is an installed package does not call the theme missing.
func TestCLIKnowsPackageTheme(t *testing.T) {
	t.Setenv("PURSAE_THEMES_DIR", t.TempDir())
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	t.Cleanup(func() { unregisterTheme("starter") })
	if _, err := srv.installThemePackage(context.Background(), zipDir(t, starterDir)); err != nil {
		t.Fatal(err)
	}
	if err := srv.switchTheme(context.Background(), "starter"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	run := func() (active string, warned bool) {
		t.Helper()
		unregisterTheme("starter") // a new process knows the bundled themes only
		e := &cliEnv{cfg: cfg, stderr: io.Discard}
		defer e.close()
		s, err := e.Server(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		active = s.activeTheme().Slug
		_, warned = s.themeRestore.warned.Load("starter")
		return active, warned
	}
	if active, warned := run(); active != "starter" || warned {
		t.Errorf("active theme %s, called missing: %v", active, warned)
	}
	// A theme that is really gone is still reported.
	if err := os.RemoveAll(filepath.Join(srv.themesDir(), "starter")); err != nil {
		t.Fatal(err)
	}
	if active, warned := run(); active != defaultTheme || !warned {
		t.Errorf("without its folder: active theme %s, called missing: %v", active, warned)
	}
}
