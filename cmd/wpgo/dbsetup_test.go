package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wpgo/internal/config"
	"wpgo/internal/db/dbopen"
	"wpgo/internal/i18n"
	"wpgo/internal/server"
)

func dbSetupForTest(t *testing.T) (*dbSetup, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{UploadsDir: filepath.Join(dir, "data", "uploads"), SiteURL: "http://localhost:8080"}
	return newDBSetup(cfg, "tok-123"), dir
}

// dbSetupDo makes a request as a browser would: a redirect within the setup screen is followed with
// the cookies it set (the token moves from the URL into a cookie).
func dbSetupDo(s *dbSetup, method, target string, form url.Values) *httptest.ResponseRecorder {
	var r *http.Request
	if form != nil {
		r = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if loc := w.Header().Get("Location"); w.Code == http.StatusSeeOther && len(w.Result().Cookies()) > 0 {
		next := httptest.NewRequest(http.MethodGet, loc, nil)
		for _, c := range w.Result().Cookies() {
			next.AddCookie(c)
		}
		w = httptest.NewRecorder()
		s.ServeHTTP(w, next)
	}
	return w
}

// Without the setup token the screen asks for it, and nothing can be posted.
func TestDBSetupNeedsToken(t *testing.T) {
	s, _ := dbSetupForTest(t)
	if w := dbSetupDo(s, "GET", "/", nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/wp-admin/install" {
		t.Errorf("other paths: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := dbSetupDo(s, "GET", "/wp-admin/install", nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "setup token") {
		t.Errorf("no token: %d", w.Code)
	}
	if w := dbSetupDo(s, "GET", "/wp-admin/install?token=wrong", nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "not valid") {
		t.Errorf("wrong token: %d", w.Code)
	}
	w := dbSetupDo(s, "POST", "/wp-admin/install", url.Values{"setup_token": {"wrong"}, "db": {"sqlite"}, "sqlite_path": {"/tmp/x.db"}})
	if w.Code != http.StatusForbidden {
		t.Errorf("post with a wrong token: %d", w.Code)
	}
	select {
	case u := <-s.done:
		t.Fatalf("a database was chosen without the token: %s", u)
	default:
	}
	if w := dbSetupDo(s, "GET", "/healthz", nil); w.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz while setting up: %d", w.Code)
	}
}

// Choosing SQLite creates the file, stores the URL in database.url (read by config.Load from then on)
// and hands the URL over; the page sends the browser on to the installer with the same token.
func TestDBSetupSQLite(t *testing.T) {
	s, dir := dbSetupForTest(t)
	w := dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="language"`) || !strings.Contains(w.Body.String(), "Türkçe") {
		t.Fatalf("language step first: %d %s", w.Code, w.Body.String())
	}
	w = dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123&language=en_US", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Choose the database") || !strings.Contains(w.Body.String(), filepath.Join(dir, "data", "site.db")) {
		t.Fatalf("form: %d %s", w.Code, w.Body.String())
	}
	file := filepath.Join(dir, "my sites", "site.db")
	w = dbSetupDo(s, "POST", "/wp-admin/install", url.Values{"setup_token": {"tok-123"}, "language": {"en_US"}, "db": {"sqlite"}, "sqlite_path": {file}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Database ready") || !strings.Contains(w.Body.String(), "/wp-admin/install?token=tok-123&amp;language=en_US") {
		t.Fatalf("post: %d %s", w.Code, w.Body.String())
	}
	var got string
	select {
	case got = <-s.done:
	default:
		t.Fatal("no database handed over")
	}
	if p, err := dbopen.SQLitePath(got); err != nil || p != file {
		t.Errorf("URL %q → %q, %v; want %q", got, p, err, file)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the SQLite file was not created: %v", err)
	}
	if stored := config.ReadDatabaseURLFile(s.cfg.UploadsDir); stored != got {
		t.Errorf("database.url = %q, want %q", stored, got)
	}
}

// A PostgreSQL address that does not open is reported without its password, and nothing is stored.
func TestDBSetupPostgresFailureRedacted(t *testing.T) {
	s, _ := dbSetupForTest(t)
	s.open = func(_ context.Context, rawURL string) error {
		return errors.New("failed to connect to " + rawURL + ": connection refused")
	}
	w := dbSetupDo(s, "POST", "/wp-admin/install", url.Values{"setup_token": {"tok-123"}, "language": {"en_US"}, "db": {"postgres"}, "postgres_url": {"postgres://u:S3cret-pw@db.example:5432/site"}})
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "could not open") {
		t.Fatalf("post: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "S3cret-pw") {
		t.Error("the password is shown on the page")
	}
	if config.ReadDatabaseURLFile(s.cfg.UploadsDir) != "" {
		t.Error("a failed database was stored")
	}
	w = dbSetupDo(s, "POST", "/wp-admin/install", url.Values{"setup_token": {"tok-123"}, "language": {"en_US"}, "db": {"postgres"}, "postgres_url": {"mysql://x"}})
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "postgres://") {
		t.Errorf("not a PostgreSQL address: %d", w.Code)
	}
}

func TestSQLiteURLRoundTrip(t *testing.T) {
	for _, p := range []string{filepath.Join(t.TempDir(), "a b", "site.db"), filepath.Join(t.TempDir(), "ş", "site.db")} {
		got, err := dbopen.SQLitePath(sqliteURL(p))
		if err != nil || got != p {
			t.Errorf("%q → %q → %q, %v", p, sqliteURL(p), got, err)
		}
	}
}

// The database step speaks the chosen language: Pursae's own translations (wpgo-<locale>.json), the
// lang attribute and right-to-left direction; what the driver says stays as it is.
func TestDBSetupTranslated(t *testing.T) {
	s, _ := dbSetupForTest(t)
	w := dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123&language=tr_TR", nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `lang="tr-TR"`) || strings.Contains(body, "Choose the database") || !strings.Contains(body, `value="tr_TR"`) {
		t.Fatalf("Turkish: %d %s", w.Code, body)
	}
	if w := dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123&language=ar", nil); !strings.Contains(w.Body.String(), `dir="rtl"`) {
		t.Error("Arabic is not right to left")
	}
	if w := dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123&language=xx_YY", nil); !strings.Contains(w.Body.String(), `name="language"`) {
		t.Error("an unknown language does not go back to the language step")
	}
}

// Every language of the installer has the strings of the database screen in its wpgo file.
func TestDBSetupStringsInEveryLanguage(t *testing.T) {
	strs := dbSetupStrings()
	for _, l := range i18n.Languages() {
		raw, err := os.ReadFile(filepath.Join("..", "..", "web", "languages", "wpgo-"+l.Locale+".json"))
		if err != nil {
			t.Errorf("%s: %v", l.Locale, err)
			continue
		}
		var m map[string]json.RawMessage // plural entries are arrays
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v", l.Locale, err)
		}
		for _, msg := range strs {
			var v string
			if err := json.Unmarshal(m[msg], &v); err != nil || strings.TrimSpace(v) == "" {
				t.Errorf("%s: no translation of %q", l.Locale, msg)
			}
		}
	}
}

// The token the setup screen printed becomes the site's stored setup token (so `pursae setup-token`
// can still replace it); an installed site keeps none.
func TestUseSetupTokenStoresTheScreensToken(t *testing.T) {
	ctx := context.Background()
	d, err := dbopen.Open(ctx, sqliteURL(filepath.Join(t.TempDir(), "site.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer dbopen.Close(d)
	if _, err := dbopen.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := server.UseSetupToken(ctx, d, "tok-123"); err != nil {
		t.Fatal(err)
	}
	var h []byte
	if err := d.QueryRow(ctx, `SELECT token_hash FROM setup_token WHERE id = 1`).Scan(&h); err != nil {
		t.Fatal(err)
	}
	if want := sha256.Sum256([]byte("tok-123")); string(h) != string(want[:]) {
		t.Errorf("stored hash %x, want the screen's token", h)
	}
}

// The token in the link moves into an HttpOnly cookie and leaves the URL (O-34).
func TestDBSetupTokenLeavesURL(t *testing.T) {
	s, _ := dbSetupForTest(t)
	r := httptest.NewRequest(http.MethodGet, "/wp-admin/install?token=tok-123&language=en_US", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/wp-admin/install?language=en_US" {
		t.Fatalf("token in the URL: %d %q", w.Code, w.Header().Get("Location"))
	}
	cks := w.Result().Cookies()
	if len(cks) != 1 || !cks[0].HttpOnly || strings.Contains(cks[0].Value, "tok-123") {
		t.Fatalf("cookie: %+v", cks)
	}
	w = dbSetupDo(s, "GET", "/wp-admin/install?token=tok-123", nil)
	if strings.Contains(w.Body.String(), "tok-123") {
		t.Error("the language step carries the token in the page")
	}
}
