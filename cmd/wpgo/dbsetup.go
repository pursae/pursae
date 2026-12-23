package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wpgo/internal/auth"
	"wpgo/internal/config"
	"wpgo/internal/db/dbopen"
	"wpgo/internal/i18n"
	"wpgo/internal/server"
	"wpgo/web"
)

// The database setup screen (#285). `pursae serve` with nothing naming a database (no DATABASE_URL, no
// database.url in the data directory) and no PostgreSQL answering at the default local address does
// not stop with a connection error: it serves one page at /wp-admin/install that asks which database
// the site uses, a SQLite file or a PostgreSQL server. The choice is tried, stored in database.url
// (config.WriteDatabaseURLFile) and the server goes on with it, straight into the regular installer.
//
// The page is guarded like the installer: by PURSAE_SETUP_TOKEN, or a token generated here and
// printed in the log. The same token then opens the installer (it becomes the process's setup
// token), so the one link in the log carries the owner through both steps.
//
// Like WordPress, the language comes first: the screen lists every language of the installer, shows
// the database step in the chosen one (Pursae's own strings, web/languages/wpgo-<locale>.json, through
// the same i18n.Catalog the admin uses) and hands the choice to the installer (?language=), which
// then skips its own language step.

// postgresAnswers reports whether a PostgreSQL server accepts connections at rawURL within wait.
func postgresAnswers(ctx context.Context, rawURL string, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	d, err := dbopen.Open(ctx, rawURL)
	if err != nil {
		return false
	}
	dbopen.Close(d)
	return true
}

// dbSetup serves the database setup screen until a database is chosen.
type dbSetup struct {
	cfg   config.Config
	token string
	lang  *i18n.Manager // Pursae's own translations (no language pack is installed yet)
	// open tries a database URL (dbopen.Open and Close; replaced in tests).
	open func(ctx context.Context, rawURL string) error
	done chan string // receives the chosen DATABASE_URL once
}

func newDBSetup(cfg config.Config, token string) *dbSetup {
	var extra fs.FS
	if sub, err := fs.Sub(web.FS(cfg.WebDir), "languages"); err == nil {
		extra = sub
	}
	langDir := cfg.LangDir
	if langDir == "" {
		langDir = filepath.Join(filepath.Dir(filepath.Clean(cfg.UploadsDir)), "languages")
	}
	return &dbSetup{cfg: cfg, token: token, lang: i18n.NewManager(langDir, extra), done: make(chan string, 1), open: func(ctx context.Context, rawURL string) error {
		// Opened and migrated here, while the page waits: the site starts at once after the handover,
		// before the confirmation page sends the browser on.
		octx, cancel := context.WithTimeout(ctx, 15*time.Second)
		d, err := dbopen.Open(octx, rawURL)
		cancel()
		if err != nil {
			return err
		}
		defer dbopen.Close(d)
		mctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		_, err = dbopen.Migrate(mctx, d)
		return err
	}}
}

// runDatabaseSetup serves the setup screen on cfg.Addr and returns the chosen DATABASE_URL and the
// setup token the installer must accept next.
func runDatabaseSetup(ctx context.Context, cfg config.Config) (dbURL, token string, err error) {
	token = cfg.SetupToken
	if token == "" {
		token = auth.RandomToken(32)
	}
	s := newDBSetup(cfg, token)
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return "", "", err
	}
	hs := newHTTPServer(cfg.Addr, s)
	serveErr := make(chan error, 1)
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	log.Printf("No database is configured (DATABASE_URL, %s) and no PostgreSQL answers at the default address.", config.AbsPath(config.DatabaseURLFile(cfg.UploadsDir)))
	log.Printf("If this machine already has a site, stop here and start Pursae in that site's folder or with its PURSAE_UPLOADS_DIR.")
	if cfg.SetupToken != "" { // the operator's own secret: never in the log (as announceSetupToken)
		log.Printf("To choose the site's database and install Pursae, open %s/wp-admin/install and enter PURSAE_SETUP_TOKEN.", cfg.SiteURL)
	} else {
		log.Printf("To choose the site's database (a SQLite file or a PostgreSQL server) and install Pursae, open:")
		log.Printf("    %s", server.SetupURL(cfg.SiteURL, token))
	}
	logSiteURLHint(cfg)
	select {
	case dbURL = <-s.done:
	case err = <-serveErr: // the page can no longer be reached: waiting on would hang the start for good
		err = fmt.Errorf("database setup: %w", err)
	case <-ctx.Done():
		err = ctx.Err()
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(sctx) // lets the confirmation page finish before the site takes the address
	return dbURL, token, err
}

// setupError is a message of the screen: Text is one of the screen's strings (translated), Detail
// what the driver or the file system said (left as it is).
type setupError struct{ Text, Detail string }

func (e *setupError) Error() string {
	if e.Detail == "" {
		return e.Text
	}
	return e.Text + " " + e.Detail
}

type dbSetupView struct {
	NeedToken  bool
	ChooseLang bool
	Languages  []i18n.Language
	Language   string // the chosen locale ("en_US" for English)
	Token      string
	Error      *setupError
	Choice     string // "sqlite" or "postgres"
	SQLitePath string
	Next       string // the installer URL, once a database is chosen
}

func (s *dbSetup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	switch {
	case r.URL.Path == "/healthz":
		http.Error(w, "waiting for the database setup", http.StatusServiceUnavailable)
		return
	case r.URL.Path != "/wp-admin/install":
		http.Redirect(w, r, "/wp-admin/install", http.StatusSeeOther)
		return
	}
	v := dbSetupView{Choice: "sqlite", SQLitePath: s.defaultSQLitePath()}
	given, lang := r.URL.Query().Get("token"), r.URL.Query().Get("language")
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		given, lang = r.PostFormValue("setup_token"), r.PostFormValue("language")
	} else if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A token in the URL (the logged link, the token form) moves into an HttpOnly cookie and the URL
	// is dropped, as the installer's setupGate does: the token does not stay in the address bar, the
	// history or a Referer. The steps after it carry the cookie.
	if r.Method == http.MethodGet && given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(s.token)) == 1 {
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: HttpOnly and SameSite set; Secure on https requests
			Name: dbSetupCookie, Value: s.cookieValue(), Path: "/wp-admin/install",
			HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
		q := r.URL.Query()
		q.Del("token")
		dest := "/wp-admin/install"
		if enc := q.Encode(); enc != "" {
			dest += "?" + enc
		}
		http.Redirect(w, r, dest, http.StatusSeeOther) //nolint:gosec // G710: a fixed local path plus the query's own values
		return
	}
	if given == "" {
		if ck, err := r.Cookie(dbSetupCookie); err == nil && subtle.ConstantTimeCompare([]byte(ck.Value), []byte(s.cookieValue())) == 1 {
			given = s.token
		}
	}
	if lang != "" && !knownLanguage(lang) {
		lang = ""
	}
	v.Language = lang
	if subtle.ConstantTimeCompare([]byte(given), []byte(s.token)) != 1 {
		v.NeedToken = true
		if given != "" {
			v.Error = &setupError{Text: "That setup token is not valid. Use the link printed in the server log."}
		}
		s.render(w, http.StatusForbidden, v)
		return
	}
	v.Token = s.token
	if lang == "" { // first the language, like the installer
		v.ChooseLang, v.Languages = true, i18n.Languages()
		s.render(w, http.StatusOK, v)
		return
	}
	if r.Method == http.MethodGet {
		s.render(w, http.StatusOK, v)
		return
	}
	v.Choice = r.PostFormValue("db")
	dbURL, err := s.choice(r)
	if err == nil {
		if oerr := s.open(r.Context(), dbURL); oerr != nil {
			err = &setupError{Text: "Pursae could not open that database:", Detail: redactURL(oerr.Error(), dbURL)}
		}
	}
	if err == nil {
		if werr := config.WriteDatabaseURLFile(s.cfg.UploadsDir, dbURL); werr != nil {
			err = &setupError{Text: "The database could not be saved:", Detail: werr.Error()}
		}
	}
	if err != nil {
		var se *setupError
		if !errors.As(err, &se) {
			se = &setupError{Text: err.Error()}
		}
		v.Error = se
		if p := strings.TrimSpace(r.PostFormValue("sqlite_path")); p != "" {
			v.SQLitePath = p
		}
		s.render(w, http.StatusUnprocessableEntity, v) // the PostgreSQL address is not echoed back (it may hold a password)
		return
	}
	v.Next = "/wp-admin/install?token=" + url.QueryEscape(s.token) + "&language=" + url.QueryEscape(lang)
	s.render(w, http.StatusOK, v)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	select {
	case s.done <- dbURL:
	default: // a second confirmation while the first one hands over: the first one wins
	}
}

// dbSetupCookie remembers the setup token between the screen's steps.
const dbSetupCookie = "pursae_dbsetup"

// cookieValue is the cookie's value: a hash of the token, not the token.
func (s *dbSetup) cookieValue() string {
	sum := sha256.Sum256([]byte("pursae-dbsetup|" + s.token))
	return hex.EncodeToString(sum[:])
}

// knownLanguage reports whether locale is English or a language of the installer's list.
func knownLanguage(locale string) bool {
	if locale == "en_US" {
		return true
	}
	_, ok := i18n.LanguageByLocale(locale)
	return ok
}

// choice builds the DATABASE_URL of the posted form.
func (s *dbSetup) choice(r *http.Request) (string, error) {
	switch r.PostFormValue("db") {
	case "sqlite":
		p := strings.TrimSpace(r.PostFormValue("sqlite_path"))
		if p == "" {
			return "", &setupError{Text: "Enter where the SQLite file goes."}
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", &setupError{Text: "The directory for the SQLite file cannot be created:", Detail: err.Error()}
		}
		if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
			return "", &setupError{Text: "That path is a directory. Name the database file in it, like site.db."}
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
			return "", &setupError{Text: "The directory for the SQLite file cannot be created:", Detail: err.Error()}
		}
		return sqliteURL(abs), nil
	case "postgres":
		u := strings.TrimSpace(r.PostFormValue("postgres_url"))
		if !strings.HasPrefix(u, "postgres://") && !strings.HasPrefix(u, "postgresql://") {
			return "", &setupError{Text: "Enter a PostgreSQL address that starts with postgres://."}
		}
		return u, nil
	}
	return "", &setupError{Text: "Choose SQLite or PostgreSQL."}
}

// defaultSQLitePath is site.db in the data directory (the parent of the uploads directory).
func (s *dbSetup) defaultSQLitePath() string {
	p := filepath.Join(filepath.Dir(filepath.Clean(s.cfg.UploadsDir)), "site.db")
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// sqliteURL is the sqlite: URL of an absolute file path (sqlite:///C:/… on Windows), percent-encoded.
func sqliteURL(abs string) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "sqlite://" + (&url.URL{Path: p}).EscapedPath()
}

// redactURL drops the password of dbURL from msg.
func redactURL(msg, dbURL string) string {
	if u, err := url.Parse(dbURL); err == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			msg = strings.ReplaceAll(msg, pw, "xxxxx")
		}
	}
	return msg
}

// render writes the page in English and translates it into the chosen language the way admin pages
// are (text nodes, title/aria-label/placeholder attributes; code is left alone), with lang and dir.
func (s *dbSetup) render(w http.ResponseWriter, status int, v dbSetupView) {
	var buf bytes.Buffer
	if err := dbSetupPage.Execute(&buf, v); err != nil {
		log.Printf("database setup page: %v", err)
		http.Error(w, "the setup page could not be shown", http.StatusInternalServerError)
		return
	}
	out := buf.Bytes()
	if loc := v.Language; loc != "" && loc != "en_US" && s.lang != nil {
		if cat := s.lang.Catalog(loc); !cat.Empty() {
			out = cat.TranslateHTML(out)
		}
		attr := `lang="` + strings.ReplaceAll(loc, "_", "-") + `"`
		if i18n.IsRTL(loc) {
			attr += ` dir="rtl"`
		}
		out = bytes.Replace(out, []byte(`lang="en-US"`), []byte(attr), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

var dbSetupPage = template.Must(template.New("dbsetup").Parse(`<!doctype html>
<html lang="en-US"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Next}}<meta http-equiv="refresh" content="3;url={{.Next}}">{{end}}
<title>Database setup</title>
<style>
body{font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#f0f0f1;color:#1d2327;margin:0}
main{max-width:560px;margin:60px auto;background:#fff;padding:28px 32px;border-radius:6px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 6px}p.lead{color:#50575e;margin:0 0 20px}
label.opt{display:block;border:1px solid #c3c4c7;border-radius:6px;padding:12px 14px;margin:0 0 12px;cursor:pointer}
label.opt b{display:block}label.opt small{color:#50575e}
input[type=text],input[type=password],select{width:100%;box-sizing:border-box;padding:8px;margin-top:8px;border:1px solid #8c8f94;border-radius:4px;font:inherit}
select{height:auto}
button{background:#2271b1;color:#fff;border:0;border-radius:4px;padding:9px 18px;font:inherit;cursor:pointer}
.err{background:#fcf0f1;border-left:4px solid #d63638;padding:8px 12px;margin:0 0 16px}
.err code{display:block;margin-top:4px;white-space:pre-wrap;word-break:break-word}
.ok{background:#edfaef;border-left:4px solid #00a32a;padding:8px 12px}
</style></head><body><main>
{{if .Next}}
<h1>Database ready</h1>
<p class="ok">The site's database is set up. Continuing to the installer…</p>
<p><a href="{{.Next}}">Continue to the installer</a></p>
{{else if .NeedToken}}
<h1>Install Pursae</h1>
<p class="lead">Enter the setup token from the server log (the link printed when Pursae started).</p>
{{with .Error}}<p class="err">{{.Text}}</p>{{end}}
<form method="get" action="/wp-admin/install">
{{if .Language}}<input type="hidden" name="language" value="{{.Language}}">{{end}}
<input type="password" name="token" autocomplete="off" required aria-label="Setup token">
<p><button type="submit">Continue</button></p></form>
{{else if .ChooseLang}}
<form method="get" action="/wp-admin/install">
<label for="language"><b>Select a default language</b></label>
<select name="language" id="language" size="12" required>
<option value="en_US" lang="en" selected>English (United States)</option>
{{range .Languages}}<option value="{{.Locale}}" translate="no">{{.Native}}</option>
{{end}}</select>
<p><button type="submit">Continue</button></p></form>
{{else}}
<h1>Choose the database</h1>
<p class="lead">Pursae keeps the site in a database. You can move it to the other kind of database later.</p>
{{with .Error}}<p class="err">{{.Text}}{{if .Detail}}<code>{{.Detail}}</code>{{end}}</p>{{end}}
<form method="post" action="/wp-admin/install">
<input type="hidden" name="setup_token" value="{{.Token}}">
<input type="hidden" name="language" value="{{.Language}}">
<label class="opt"><input type="radio" name="db" value="sqlite"{{if ne .Choice "postgres"}} checked{{end}}>
<b>SQLite (beta)</b>
<small>One file next to Pursae, nothing else to install. For blogs, company sites and small stores on one server.</small>
<input type="text" name="sqlite_path" value="{{.SQLitePath}}" aria-label="SQLite file"></label>
<label class="opt"><input type="radio" name="db" value="postgres"{{if eq .Choice "postgres"}} checked{{end}}>
<b>PostgreSQL 16 or 17</b>
<small>A database server you run. For busy stores and several servers.</small>
<input type="password" name="postgres_url" placeholder="postgres://user:password@host:5432/dbname?sslmode=disable" autocomplete="off" aria-label="PostgreSQL address"></label>
<p><button type="submit">Use this database</button></p>
</form>
{{end}}
</main></body></html>
`))

// dbSetupStrings are the screen's strings that every web/languages/wpgo-<locale>.json translates
// (TestDBSetupStringsInEveryLanguage): the page after the language step and the setupError texts.
// Keep them in step with dbSetupPage. The language step itself shows before a language is chosen.
func dbSetupStrings() []string {
	return []string{
		"Database setup",
		"Database ready",
		"The site's database is set up. Continuing to the installer…",
		"Continue to the installer",
		"Install Pursae",
		"Enter the setup token from the server log (the link printed when Pursae started).",
		"That setup token is not valid. Use the link printed in the server log.",
		"Setup token",
		"Continue",
		"Choose the database",
		"Pursae keeps the site in a database. You can move it to the other kind of database later.",
		"SQLite (beta)",
		"One file next to Pursae, nothing else to install. For blogs, company sites and small stores on one server.",
		"SQLite file",
		"PostgreSQL 16 or 17",
		"A database server you run. For busy stores and several servers.",
		"PostgreSQL address",
		"Use this database",
		"Pursae could not open that database:",
		"The database could not be saved:",
		"Enter where the SQLite file goes.",
		"The directory for the SQLite file cannot be created:",
		"That path is a directory. Name the database file in it, like site.db.",
		"Enter a PostgreSQL address that starts with postgres://.",
		"Choose SQLite or PostgreSQL.",
	}
}
