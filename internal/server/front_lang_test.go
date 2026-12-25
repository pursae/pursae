package server

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"wpgo/internal/config"
	"wpgo/internal/store"
)

// frontLangPack writes a small Turkish language pack: what WordPress' own pack has of the strings the
// tests look at (the rest is in web/languages).
func frontLangPack(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	core := i18nMO(map[string]string{
		"":                                 "Plural-Forms: nplurals=2; plural=(n > 1);\n",
		"December":                         "Aralık",
		"Hello world!":                     "Merhaba dünya!",
		"Sample Page":                      "Örnek sayfa",
		"Uncategorized":                    "Genel",
		"F j, Y":                           "j F Y",
		"g:i a":                            "H:i",
		"Page not found":                   "Sayfa bulunamadı",
		"Reply":                            "Yanıtla",
		"Leave a Reply":                    "Bir yanıt yazın",
		"Search":                           "Ara",
		"Howdy, %s":                        "Merhaba, %s",
		"Edit Post":                        "Yazıyı düzenle",
		"Skip to toolbar":                  "Araç çubuğuna atla",
		"About":                            "Hakkında",
		"%1$s %2$s Feed":                   "%1$s %2$s akışı",
		"%1$s %2$s":                        "%1$s %2$s",
		"One response to &#8220;%s&#8221;": "&#8220;%s&#8221; için bir yanıt",
		"default date format\x04F j, Y":    "j F Y",
		"default time format\x04g:i a":     "H:i",
		"default GMT offset or timezone string\x040": "3",
		"date archive title prefix\x04Year:":         "Yıl:",
		"date archive title prefix\x04Month:":        "Ay:",
		"category archive title prefix\x04Category:": "Kategori:",
		"author archive title prefix\x04Author:":     "Yazar:",
		"Search Results for &#8220;%s&#8221;":        "&#8220;%s&#8221; için arama sonuçları",
		"Search results for: &#8220;%s&#8221;":       "&#8220;%s&#8221; için arama sonuçları",
		"Search results for: \"%s\"":                 "\"%s\" için arama sonuçları",
	})
	for name, data := range map[string][]byte{"tr_TR.mo": core, "admin-tr_TR.mo": i18nMO(map[string]string{"Dashboard": "Başlangıç"})} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var frontLangTagRe = regexp.MustCompile(`(?s)<(script|style)\b.*?</(?:script|style)>`)

func frontLangLacks(t *testing.T, where, body string, english ...string) {
	t.Helper()
	body = frontLangTagRe.ReplaceAllString(body, "")
	for _, e := range english {
		if strings.Contains(body, e) {
			t.Errorf("%s still says %q", where, e)
		}
	}
}

// A site installed in Turkish from the browser: sample content, date format and clock are Turkish, and so
// is every text the core and the default theme print for visitors.
func TestTurkishSiteFront(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	frontLangPack(t, srv.lang.Dir)
	srv.lang.Reset()

	// The install screen's scripts are translated: their dictionary is there before anybody can log in.
	_, form, _ := get(t, c, base+"/wp-admin/install?language=tr_TR")
	m := regexp.MustCompile(`src="(/wp-admin/wpgo-l10n\.js[^"]+)"`).FindStringSubmatch(form)
	if m == nil {
		t.Fatal("the install screen does not load wpgo-l10n.js")
	}
	l10n := strings.ReplaceAll(m[1], "&amp;", "&")
	if code, js, loc := get(t, c, base+l10n); code != http.StatusOK || !strings.Contains(js, "WPGOL10n") {
		t.Fatalf("wpgo-l10n.js before the install: %d %s", code, loc)
	}
	if !strings.Contains(form, `name="pursae_timezone"`) {
		t.Error("the install form does not send the browser's time zone")
	}

	if code, body, _ := post(t, c, base+"/wp-admin/install?step=2", url.Values{"weblog_title": {"Deneme"}, "user_name": {"admin"}, "admin_password": {"correct horse"},
		"admin_email": {"admin@example.test"}, "language": {"tr_TR"}, "pursae_timezone": {"America/New_York"}}); code != http.StatusOK || strings.Contains(body, `id="setup"`) {
		t.Fatalf("install: %d", code)
	}
	for key, want := range map[string]string{"WPLANG": "tr_TR", "date_format": "j F Y", "time_format": "H:i", "timezone_string": "Europe/Istanbul"} {
		if got := srv.settings.String(key); got != want {
			t.Errorf("%s = %q after a Turkish install, want %q", key, got, want)
		}
	}
	if code, js, _ := get(t, c, base+l10n); code != http.StatusOK || !strings.Contains(js, "WPGOL10n") {
		t.Errorf("wpgo-l10n.js on the login screen: %d", code)
	}

	ctx := context.Background()
	p, err := srv.store.GetPost(ctx, 1)
	if err != nil || p.Title != "Merhaba dünya!" {
		t.Fatalf("first post: %+v %v", p, err)
	}
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET published_at = $1 WHERE id = 1`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE comments SET created_at = $1`, at); err != nil {
		t.Fatal(err)
	}
	p, _ = srv.store.GetPost(ctx, 1)
	english := []string{"December", "Category:", "Author:", "Year:", "Month:", "Search results for", "Search Results for", "Page not found", "One response", ">Reply<", "Leave a Reply",
		"The page you are looking for", "Type here", "FAQs", "Designed with", "Written by", ">in<", "in </p>", "Post navigation", "More posts", "&raquo; Feed"}
	for _, pg := range []struct {
		path string
		want []string
	}{
		{"/", []string{"22 Aralık 2026", "Altyapı:", "SSS", "Etkinlikler", "akışı"}},
		{srv.links(ctx).Permalink(p)[len(srv.links(ctx).Home):], []string{"22 Aralık 2026", "Yanıtla", "kategori:", "için bir yanıt"}},
		{"/2026/", []string{"Yıl:", "22 Aralık 2026"}},
		{"/2026/12/", []string{"Ay:", "Aralık 2026"}},
		{"/category/uncategorized/", []string{"Kategori:", "Genel"}},
		{"/author/admin/", []string{"Yazar:"}},
		{"/?s=merhaba", []string{"için arama sonuçları"}},
		{"/no-such-page/", []string{"Sayfa bulunamadı", "Aradığınız sayfa yok", "Buraya yazın"}},
	} {
		_, body, _ := get(t, c, base+pg.path)
		frontLangLacks(t, pg.path, body, english...)
		for _, w := range pg.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q", pg.path, w)
			}
		}
	}

	// The toolbar speaks the language the user has in the admin; names stay as they are.
	if code, _, _ := post(t, c, base+"/wp-login", url.Values{"log": {"admin"}, "pwd": {"correct horse"}}); code != http.StatusFound {
		t.Fatalf("login: %d", code)
	}
	_, body, _ := get(t, c, srv.links(ctx).Permalink(p))
	frontLangLacks(t, "the toolbar", body, "Howdy", "Edit Post", "Skip to toolbar")
	if !strings.Contains(body, `Merhaba, <span class="display-name" translate="no">admin</span>`) {
		t.Error("the toolbar does not greet in Turkish")
	}

	// Settings › General shows the formats as the site prints them.
	_, body, _ = get(t, c, base+"/wp-admin/options-general")
	if !strings.Contains(body, `value="j F Y" checked="checked"`) || strings.Contains(body, `value="F j, Y"`) {
		t.Error("the first date format on Settings › General is not the Turkish one")
	}
}

// The time zone of a new site: the language's, else the browser's, else the language pack's.
func TestInstallTimezone(t *testing.T) {
	ts, _, srv := testServerBuilderOff(t)
	defer ts.Close()
	frontLangPack(t, srv.lang.Dir)
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "es_AR.mo"), i18nMO(map[string]string{"default GMT offset or timezone string\x040": "-3"}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "admin-es_AR.mo"), i18nMO(map[string]string{"Dashboard": "Escritorio"}), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.lang.Reset()
	for _, tc := range []struct {
		lang, browser, zone string
		offset              float64
	}{
		{"tr_TR", "", "Europe/Istanbul", 0},
		{"tr_TR", "Europe/Berlin", "Europe/Istanbul", 0},
		{"", "Europe/Berlin", "Europe/Berlin", 0},
		{"en_US", "", "", 0},
		{"en_US", "UTC", "", 0},
		{"en_US", "../../etc/passwd", "", 0},
		{"es_AR", "", "", -3},
		{"es_AR", "America/Argentina/Cordoba", "America/Argentina/Cordoba", 0},
	} {
		zone, offset := srv.installTimezone(installView{Language: tc.lang, Timezone: tc.browser})
		if zone != tc.zone || offset != tc.offset {
			t.Errorf("installTimezone(%q, %q) = %q %v, want %q %v", tc.lang, tc.browser, zone, offset, tc.zone, tc.offset)
		}
	}
}

// `pursae core install --locale=tr_TR` gives the same site as the browser.
func TestCoreInstallCLITurkish(t *testing.T) {
	_, _, srv := newTestServer(t, false)
	langs := t.TempDir()
	frontLangPack(t, langs)
	// Nothing is downloaded: the core pack is there, and the address for plugin packs answers nothing.
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, LangDir: langs, HubURL: "off", SiteURL: "http://default.test", TranslationsAPI: "http://127.0.0.1:1/"}
	code, out, errs := runOpsCLI(t, cfg, "core", "install", "--url=http://cli.example.test", "--admin_user=owner", "--admin_email=owner@example.com", "--locale=tr_TR")
	if code != 0 {
		t.Fatalf("core install: %d %q %q", code, out, errs)
	}
	ctx := context.Background()
	for key, want := range map[string]string{"WPLANG": "tr_TR", "date_format": "j F Y", "time_format": "H:i", "timezone_string": "Europe/Istanbul"} {
		var got string
		if err := srv.store.Pool.QueryRow(ctx, `SELECT value#>>'{}' FROM settings WHERE key = $1`, key).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q %v, want %q", key, got, err, want)
		}
	}
	if p, err := srv.store.GetPost(ctx, 1); err != nil || p.Title != "Merhaba dünya!" {
		t.Errorf("first post: %v %v", p, err)
	}
}

// frontLangTwo is a site with English (default) and Turkish.
func frontLangTwo(t *testing.T) (string, *http.Client, *Server, func(typ, title, status, lang string, of int64) int64) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	frontLangPack(t, srv.lang.Dir)
	srv.lang.Reset()
	installAndLogin(t, ts, c)
	golylangToggle(t, c, base, "activate")
	pllAddLanguage(t, c, base, "English", "en_US", "en", "us")
	pllAddLanguage(t, c, base, "Türkçe", "tr_TR", "tr", "tr")
	create := func(typ, title, status, lang string, of int64) int64 {
		t.Helper()
		body := map[string]any{"title": title, "status": status, "content": "<!-- wp:paragraph --><p>" + title + " text</p><!-- /wp:paragraph -->", "lang": lang}
		if of > 0 {
			body["translations"] = map[string]any{"en": of}
		}
		code, obj, _ := pllREST(t, c, base, http.MethodPost, "/wp-json/wp/v2/"+typ, body)
		if code != http.StatusCreated {
			t.Fatalf("create %s: %d %v", title, code, obj)
		}
		return int64(obj["id"].(float64))
	}
	return base, c, srv, create
}

// The site title and the links of a Navigation block lead to the page's own language.
func TestNavigationFollowsLanguage(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	about := create("pages", "About our shop", "publish", "en", 0)
	create("pages", "Dükkânımız", "publish", "tr", about)
	news := create("pages", "News desk", "publish", "en", 0)
	create("pages", "Haber masası", "draft", "tr", news)
	link := func(label string, id int64) string {
		return `<!-- wp:navigation-link {"label":"` + label + `","type":"page","id":` + itoa64(id) + `,"url":"` + base + `/?page_id=` + itoa64(id) + `","kind":"post-type"} /-->`
	}
	nav := `<!-- wp:site-title /--><!-- wp:navigation -->` + link("About our shop", about) + link("Who we are", about) + link("News desk", news) +
		`<!-- wp:navigation-link {"label":"Start","url":"/","kind":"custom"} /--><!-- /wp:navigation -->`
	content := func(id int64) {
		t.Helper()
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET content = $1 WHERE id = $2`, nav, id); err != nil {
			t.Fatal(err)
		}
	}
	en := create("posts", "Menu page", "publish", "en", 0)
	tr := create("posts", "Menü sayfası", "publish", "tr", en)
	content(en)
	content(tr)
	page := func(id int64) string {
		t.Helper()
		p, err := srv.store.GetPost(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		_, _, loc := get(t, c, base+"/?p="+itoa64(p.ID))
		_, body, _ := get(t, c, loc)
		i, j := strings.Index(body, `<main`), strings.Index(body, `</main>`)
		if i < 0 || j < i {
			t.Fatalf("no main in the page of %d (%s)", id, loc)
		}
		return body[i:j]
	}
	href := func(body, label string) string {
		m := regexp.MustCompile(`href="([^"]+)"[^>]*>(?:<span[^>]*>)?` + regexp.QuoteMeta(label) + `<`).FindStringSubmatch(body)
		if m == nil {
			return ""
		}
		return m[1]
	}
	body := page(en)
	for label, want := range map[string]string{"About our shop": base + "/about-our-shop/", "Who we are": base + "/about-our-shop/", "News desk": base + "/news-desk/", "Start": base, "Toggle Site": base} {
		if got := strings.TrimSuffix(href(body, label), "/"); got != strings.TrimSuffix(want, "/") {
			t.Errorf("English page: %q leads to %q, want %q", label, got, want)
		}
	}
	body = page(tr)
	for label, want := range map[string]string{"Dükkânımız": base + "/tr/dukkanimiz/", "Who we are": base + "/tr/dukkanimiz/",
		"News desk": base + "/news-desk/", // the Turkish page is a draft
		"Start":     base + "/tr/", "Toggle Site": base + "/tr/"} {
		if got := href(body, label); got != want {
			t.Errorf("Turkish page: %q leads to %q, want %q", label, got, want)
		}
	}
	if strings.Contains(body, "About our shop") {
		t.Error("the Turkish page shows the English title of a translated page")
	}
}

// An address typed by hand leads to the translation too, whatever it points to; other sites, unknown
// addresses and pages without a published translation stay as they were typed.
func TestNavigationTypedAddressFollowsLanguage(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	about := create("pages", "About our shop", "publish", "en", 0)
	create("pages", "Dükkânımız", "publish", "tr", about)
	news := create("pages", "News desk", "publish", "en", 0)
	create("pages", "Haber masası", "draft", "tr", news)
	hello := create("posts", "Hello reader", "publish", "en", 0)
	merhaba := create("posts", "Merhaba okur", "publish", "tr", hello)
	term := func(name, lang string, of int64) int64 {
		t.Helper()
		body := map[string]any{"name": name, "lang": lang}
		if of > 0 {
			body["translations"] = map[string]any{"en": of}
		}
		code, obj, _ := pllREST(t, c, base, http.MethodPost, "/wp-json/wp/v2/categories", body)
		if code != http.StatusCreated {
			t.Fatalf("category %s: %d %v", name, code, obj)
		}
		return int64(obj["id"].(float64))
	}
	term("Recipes", "tr", term("Cooking", "en", 0))
	en := create("posts", "Menu page", "publish", "en", 0)
	tr := create("posts", "Menü sayfası", "publish", "tr", en)
	item := func(label, u string) string {
		return `<!-- wp:navigation-link {"label":"` + label + `","url":"` + u + `","kind":"custom"} /-->`
	}
	path := func(id int64) string { // posts have the date in their address
		t.Helper()
		_, _, loc := get(t, c, base+"/?p="+itoa64(id))
		return strings.TrimPrefix(loc, base)
	}
	nav := `<!-- wp:navigation -->` + item("About our shop", "/about-our-shop/") + item("Who we are", base+"/about-our-shop") + item("Find us", "/about-our-shop/?from=menu#map") +
		item("Greeting", path(hello)) + item("News desk", "/news-desk/") + item("Food", "/category/cooking/") + item("Nowhere", "/no-such-page/") +
		item("Elsewhere", "https://example.test/about-our-shop/") + item("Part", "#about-our-shop") + item("Turkish one", "/tr/dukkanimiz/") + `<!-- /wp:navigation -->`
	for _, id := range []int64{en, tr} {
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET content = $1 WHERE id = $2`, nav, id); err != nil {
			t.Fatal(err)
		}
	}
	links := func(id int64) map[string]string {
		t.Helper()
		_, _, loc := get(t, c, base+"/?p="+itoa64(id))
		_, body, _ := get(t, c, loc)
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`href="([^"]+)"[^>]*><span class="wp-block-navigation-item__label">([^<]+)<`).FindAllStringSubmatch(body, -1) {
			out[html.UnescapeString(m[2])] = strings.TrimPrefix(html.UnescapeString(m[1]), base)
		}
		return out
	}
	for id, want := range map[int64]map[string]string{
		en: {"About our shop": "/about-our-shop/", "Who we are": "/about-our-shop", "Find us": "/about-our-shop/?from=menu#map", "Greeting": path(hello), "News desk": "/news-desk/",
			"Food": "/category/cooking/", "Nowhere": "/no-such-page/", "Elsewhere": "https://example.test/about-our-shop/", "Part": "#about-our-shop", "Turkish one": "/about-our-shop/"},
		tr: {"Dükkânımız": "/tr/dukkanimiz/", "Who we are": "/tr/dukkanimiz/", "Find us": "/tr/dukkanimiz/?from=menu#map", "Greeting": path(merhaba), "News desk": "/news-desk/",
			"Food": "/tr/category/recipes/", "Nowhere": "/no-such-page/", "Elsewhere": "https://example.test/about-our-shop/", "Part": "#about-our-shop", "Turkish one": "/tr/dukkanimiz/"},
	} {
		got := links(id)
		for label, u := range want {
			if got[label] != u {
				t.Errorf("page %d: %q leads to %q, want %q", id, label, got[label], u)
			}
		}
	}
}

// A language whose home page has no published translation: no hreflang, and a redirect browsers forget.
func TestLanguageHomeWithoutTranslation(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	front := create("pages", "Welcome", "publish", "en", 0)
	if err := srv.settings.Set(ctx, map[string]any{"show_on_front": "page", "page_on_front": front}); err != nil {
		t.Fatal(err)
	}
	check := func(state string) {
		t.Helper()
		srv.purgeAll(ctx)
		if code, _, loc := get(t, c, base+"/tr/"); code != http.StatusFound || strings.TrimPrefix(loc, base) != "/" {
			t.Errorf("%s: /tr/ answers %d %s, want 302 to /", state, code, loc)
		}
		if _, body, _ := get(t, c, base+"/"); strings.Contains(body, `hreflang="tr"`) {
			t.Errorf("%s: the home page announces a Turkish version", state)
		}
	}
	check("no translation")
	tr := create("pages", "Hoş geldiniz", "draft", "tr", front)
	check("a draft")
	if code, obj, _ := pllREST(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+itoa64(tr), map[string]any{"status": "publish"}); code != http.StatusOK {
		t.Fatalf("publish: %d %v", code, obj)
	}
	srv.purgeAll(ctx)
	if code, body, _ := get(t, c, base+"/tr/"); code != http.StatusOK || !strings.Contains(body, "Hoş geldiniz text") {
		t.Errorf("/tr/ after publishing: %d", code)
	}
	if _, body, _ := get(t, c, base+"/"); !strings.Contains(body, `hreflang="tr"`) {
		t.Error("the home page does not announce the published Turkish version")
	}
}

// The home page opens for a visitor whose browser (or language cookie) prefers a language the static front page
// is not published in; it used to send them to that language and back without end.
func TestBrowserLanguageHomeWithoutTranslation(t *testing.T) {
	base, c, srv, create := frontLangTwo(t)
	ctx := context.Background()
	front := create("pages", "Welcome", "publish", "en", 0)
	set := func(hide bool) {
		t.Helper()
		o := srv.pllOpts()
		o.Browser, o.HideDefault = true, hide
		if err := srv.settings.Set(ctx, map[string]any{"show_on_front": "page", "page_on_front": front, golylangOption: o}); err != nil {
			t.Fatal(err)
		}
		srv.purgeAll(ctx)
	}
	// open follows the redirects of a Turkish visitor to / and returns where they end.
	open := func(cookie string) (string, int) {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		visitor := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			req.Header.Del("Referer") // Go names the page before; a browser does not, and a visit from this site is a choice of language
			if len(via) > 5 {
				return errors.New("redirected without end")
			}
			return nil
		}}
		req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
		req.Header.Set("Accept-Language", "tr-TR,tr;q=0.9,en;q=0.5")
		if cookie != "" {
			jar.SetCookies(req.URL, []*http.Cookie{{Name: pllCookie, Value: cookie, Path: "/"}})
		}
		resp, err := visitor.Do(req)
		if err != nil {
			t.Errorf("cookie %q: %v", cookie, err)
			return "", 0
		}
		resp.Body.Close()
		return strings.TrimPrefix(resp.Request.URL.String(), base), resp.StatusCode
	}
	check := func(state, hidden, shown string) {
		t.Helper()
		for hide, want := range map[bool]string{true: hidden, false: shown} {
			set(hide)
			for _, cookie := range []string{"", "tr"} {
				if at, code := open(cookie); at != want || code != http.StatusOK {
					t.Errorf("%s, default language hidden %v, cookie %q: %s %d, want %s 200", state, hide, cookie, at, code, want)
				}
			}
		}
	}
	check("no translation", "/", "/en/")
	tr := create("pages", "Hoş geldiniz", "draft", "tr", front)
	check("a draft", "/", "/en/")
	if code, obj, _ := pllREST(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+itoa64(tr), map[string]any{"status": "publish"}); code != http.StatusOK {
		t.Fatalf("publish: %d %v", code, obj)
	}
	check("published", "/tr/", "/tr/")
}

// Words with another meaning elsewhere and attributes in a theme's markup.
func TestTranslateThemeMarkup(t *testing.T) {
	_, _, srv := testServerBuilderOff(t)
	frontLangPack(t, srv.lang.Dir)
	if err := os.MkdirAll(filepath.Join(srv.lang.Dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "plugins", "woocommerce-tr_TR.mo"), i18nMO(map[string]string{"in": "in"}), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	srv.lang.Reset()
	rctx := withRender(ctx, &renderCtx{s: srv, theme: srv.activeTheme(), user: &store.User{}})
	for in, want := range map[string]string{
		`<p>in </p>`: `<p>kategori: </p>`,
		"<ul>\n<!-- wp:navigation-link {\"label\":\"FAQs\",\"url\":\"#\"} /-->\n<!-- wp:navigation-link {\"label\":\"About\",\"url\":\"#\"} /--></ul>": "<ul>\n<!-- wp:navigation-link {\"label\":\"SSS\",\"url\":\"#\"} /-->\n<!-- wp:navigation-link {\"label\":\"Hakkında\",\"url\":\"#\"} /--></ul>",
		`<!-- wp:search {"label":"Search","placeholder":"Type here...","buttonText":"Search"} /-->`:                                                    `<!-- wp:search {"label":"Ara","placeholder":"Buraya yazın...","buttonText":"Ara"} /-->`,
		`<input placeholder="Search" value="Search" />`:                                                                                                `<input placeholder="Ara" value="Search" />`,
		`<!-- wp:heading {"className":"Search"} --><h2 class="Search">Unknown &amp; new</h2>`:                                                          `<!-- wp:heading {"className":"Search"} --><h2 class="Search">Unknown &amp; new</h2>`,
		`<script>var a = "<b>Search</b>";</script>`:                                                                                                    `<script>var a = "<b>Search</b>";</script>`,
	} {
		if got := srv.translateThemeMarkup(rctx, in); got != want {
			t.Errorf("translateThemeMarkup(%s)\n got %s\nwant %s", in, got, want)
		}
	}
}
