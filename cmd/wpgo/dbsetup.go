package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"html/template"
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
	"wpgo/internal/server"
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
	// open tries a database URL (dbopen.Open and Close; replaced in tests).
	open func(ctx context.Context, rawURL string) error
	done chan string // receives the chosen DATABASE_URL once
}

func newDBSetup(cfg config.Config, token string) *dbSetup {
	return &dbSetup{cfg: cfg, token: token, done: make(chan string, 1), open: func(ctx context.Context, rawURL string) error {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		d, err := dbopen.Open(ctx, rawURL)
		if err != nil {
			return err
		}
		dbopen.Close(d)
		return nil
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
	go func() {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("database setup: %v", err)
		}
	}()
	log.Printf("No database is configured (DATABASE_URL, %s) and no PostgreSQL answers at the default address.", config.DatabaseURLFile(cfg.UploadsDir))
	log.Printf("To choose the site's database (a SQLite file or a PostgreSQL server) and install Pursae, open:")
	log.Printf("    %s", server.SetupURL(cfg.SiteURL, token))
	select {
	case dbURL = <-s.done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = hs.Shutdown(sctx) // lets the confirmation page finish before the site takes the address
	return dbURL, token, err
}

type dbSetupView struct {
	NeedToken  bool
	Token      string
	Error      string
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
	given := r.URL.Query().Get("token")
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		given = r.PostFormValue("setup_token")
	} else if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(s.token)) != 1 {
		v.NeedToken = true
		if given != "" {
			v.Error = "That setup token is not valid. Use the link printed in the server log."
		}
		s.render(w, http.StatusForbidden, v)
		return
	}
	v.Token = s.token
	if r.Method == http.MethodGet {
		s.render(w, http.StatusOK, v)
		return
	}
	v.Choice = r.PostFormValue("db")
	dbURL, err := s.choice(r)
	if err == nil {
		err = s.open(r.Context(), dbURL)
		if err != nil {
			err = errors.New("Pursae could not open that database: " + redactURL(err.Error(), dbURL))
		}
	}
	if err == nil {
		err = config.WriteDatabaseURLFile(s.cfg.UploadsDir, dbURL)
	}
	if err != nil {
		v.Error = err.Error()
		if p := strings.TrimSpace(r.PostFormValue("sqlite_path")); p != "" {
			v.SQLitePath = p
		}
		s.render(w, http.StatusUnprocessableEntity, v) // the PostgreSQL address is not echoed back (it may hold a password)
		return
	}
	v.Next = "/wp-admin/install?token=" + url.QueryEscape(s.token)
	s.render(w, http.StatusOK, v)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	select {
	case s.done <- dbURL:
	default: // a second confirmation while the first one hands over: the first one wins
	}
}

// choice builds the DATABASE_URL of the posted form.
func (s *dbSetup) choice(r *http.Request) (string, error) {
	switch r.PostFormValue("db") {
	case "sqlite":
		p := strings.TrimSpace(r.PostFormValue("sqlite_path"))
		if p == "" {
			return "", errors.New("Enter where the SQLite file goes.")
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
			return "", errors.New("That path is a directory; name the database file in it, like site.db.")
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
			return "", errors.New("The directory for the SQLite file cannot be created: " + err.Error())
		}
		return sqliteURL(abs), nil
	case "postgres":
		u := strings.TrimSpace(r.PostFormValue("postgres_url"))
		if !strings.HasPrefix(u, "postgres://") && !strings.HasPrefix(u, "postgresql://") {
			return "", errors.New("Enter a PostgreSQL address that starts with postgres://.")
		}
		return u, nil
	}
	return "", errors.New("Choose SQLite or PostgreSQL.")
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

func (s *dbSetup) render(w http.ResponseWriter, status int, v dbSetupView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := dbSetupPage.Execute(w, v); err != nil {
		log.Printf("database setup page: %v", err)
	}
}

var dbSetupPage = template.Must(template.New("dbsetup").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
{{if .Next}}<meta http-equiv="refresh" content="3;url={{.Next}}">{{end}}
<title>Pursae › Database</title>
<style>
body{font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;background:#f0f0f1;color:#1d2327;margin:0}
main{max-width:560px;margin:60px auto;background:#fff;padding:28px 32px;border-radius:6px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 6px}p.lead{color:#50575e;margin:0 0 20px}
label.opt{display:block;border:1px solid #c3c4c7;border-radius:6px;padding:12px 14px;margin:0 0 12px;cursor:pointer}
label.opt b{display:block}label.opt small{color:#50575e}
input[type=text],input[type=password]{width:100%;box-sizing:border-box;padding:8px;margin-top:8px;border:1px solid #8c8f94;border-radius:4px;font:inherit}
button{background:#2271b1;color:#fff;border:0;border-radius:4px;padding:9px 18px;font:inherit;cursor:pointer}
.err{background:#fcf0f1;border-left:4px solid #d63638;padding:8px 12px;margin:0 0 16px}
.ok{background:#edfaef;border-left:4px solid #00a32a;padding:8px 12px}
</style></head><body><main>
{{if .Next}}
<h1>Database ready</h1>
<p class="ok">The site's database is set up. Continuing to the installer…</p>
<p><a href="{{.Next}}">Continue to the installer</a></p>
{{else if .NeedToken}}
<h1>Install Pursae</h1>
<p class="lead">Enter the setup token from the server log (the link printed when Pursae started).</p>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
<form method="get" action="/wp-admin/install"><input type="password" name="token" autocomplete="off" required aria-label="Setup token">
<p><button type="submit">Continue</button></p></form>
{{else}}
<h1>Choose the database</h1>
<p class="lead">Pursae keeps the site in a database. You can move it to the other kind later with <code>pursae db convert</code>.</p>
{{if .Error}}<p class="err">{{.Error}}</p>{{end}}
<form method="post" action="/wp-admin/install">
<input type="hidden" name="setup_token" value="{{.Token}}">
<label class="opt"><input type="radio" name="db" value="sqlite"{{if ne .Choice "postgres"}} checked{{end}}>
<b>SQLite (beta)</b><small>One file next to Pursae, nothing else to install. For blogs, company sites and small stores, one server.</small>
<input type="text" name="sqlite_path" value="{{.SQLitePath}}" aria-label="SQLite file"></label>
<label class="opt"><input type="radio" name="db" value="postgres"{{if eq .Choice "postgres"}} checked{{end}}>
<b>PostgreSQL 16 or 17</b><small>A database server you run. For busy stores and several servers.</small>
<input type="password" name="postgres_url" placeholder="postgres://user:password@host:5432/dbname?sslmode=disable" autocomplete="off" aria-label="PostgreSQL address"></label>
<p><button type="submit">Use this database</button></p>
</form>
{{end}}
</main></body></html>
`))
