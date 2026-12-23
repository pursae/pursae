// Package config reads runtime configuration from the environment.
package config

import (
	"math"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultHubURL is the Pursae Manager every Pursae install talks to.
const DefaultHubURL = "https://hub.pursae.com"

// DefaultDatabaseURL is the database a site uses when neither DATABASE_URL nor the database file of the
// data directory (DatabaseURLFile) names one: a local PostgreSQL, as in the development compose file.
const DefaultDatabaseURL = "postgres://wpgo:wpgo@localhost:5432/wpgo?sslmode=disable" //nolint:gosec // G101: the development compose file's local credentials, not a secret

type Config struct {
	Addr        string // listen address, e.g. ":8080"
	DatabaseURL string
	// DatabaseURLDefault reports that DatabaseURL is DefaultDatabaseURL because nothing named a
	// database: `pursae serve` then opens the database setup screen when no local PostgreSQL answers.
	DatabaseURLDefault bool
	SiteURL            string // public base URL without trailing slash, used on first install
	// SiteURLFromRequest reports that PURSAE_SITE_URL is not set and SiteURL is only the local default:
	// the installer then stores the address it is opened at (scheme and Host of the install request), so
	// a site deployed without the variable does not end up with http://localhost:8080 links.
	SiteURLFromRequest bool
	UploadsDir         string
	Secret             string // optional; generated and stored in settings when empty
	// SetupToken (PURSAE_SETUP_TOKEN) guards /wp-admin/install until the site is installed. Empty: the
	// server generates one on an uninstalled site and prints the install URL (`pursae setup-token` issues a new one).
	SetupToken string
	WebDir     string // when set, web assets and templates are read from this directory and reloaded per request
	// HubURL is Pursae Manager (marketplace, licenses, release checks, statistics): always DefaultHubURL.
	// Only a development build (-tags devhub) can point it elsewhere, with PURSAE_DEV_HUB_URL
	// (config_devhub.go); "off" there disables it.
	HubURL string
	// HubOff (PURSAE_HUB=off) switches Pursae Manager off in any build: the site sends nothing and gets
	// no updates, marketplace or licenses; every admin page then says how to turn it back on.
	HubOff bool
	// LoginLinksOff (PURSAE_LOGIN_LINKS=off) switches one-time sign-in links off: "pursae user login-link"
	// refuses to make one and links already made do not sign in (server/login_link.go).
	LoginLinksOff bool
	// ThemeLibraryDir (PURSAE_THEME_LIBRARY_DIR) serves the theme library from a directory of theme package
	// directories (development, offline sites, tests) instead of Pursae Manager.
	ThemeLibraryDir string
	// TrustedProxies lists the proxies (IPs or CIDRs, comma separated) whose X-Forwarded-For / X-Real-IP is believed
	// when deriving the visitor address. Empty: loopback and private ranges; "none": no proxy is trusted.
	TrustedProxies string
	// ExposeUsers (PURSAE_EXPOSE_USERS=1) lets visitors list accounts (REST users, /?author=N, the users sitemap). Off by
	// default: those routes disclose account names.
	ExposeUsers bool
	// AllowUnsignedPlugins (PURSAE_ALLOW_UNSIGNED_PLUGINS=1) is the server-side half of the plugin_allow_unsigned
	// setting: unsigned plugin packages are accepted only when both are on. A database or CLI write alone (an
	// administrator account, a SQL injection) cannot turn plugin signature checks off.
	AllowUnsignedPlugins bool
	// LangDir holds the downloaded language packs (WP_LANG_DIR); default: "languages" next to the uploads.
	LangDir         string
	TranslationsAPI string // the WordPress.org translation API; default https://api.wordpress.org/translations

	// GeoIPDB (PURSAE_GEOIP_DB) is the IP-to-country database file (MMDB); default geoip/country.mmdb next
	// to the uploads. GeoIPUpdateOff (PURSAE_GEOIP_UPDATE=off) stops the monthly download from DB-IP.
	GeoIPDB        string
	GeoIPUpdateOff bool

	// Metrics (docs/developer/operations/metrics.md). MetricsOn (PURSAE_METRICS=1) enables the Prometheus
	// endpoint; MetricsAddr (PURSAE_METRICS_ADDR) serves it on its own listener, MetricsToken
	// (PURSAE_METRICS_TOKEN) is a bearer token it requires; without MetricsAddr the endpoint is /metrics on
	// the site listener and needs the token. SlowQuery (PURSAE_SLOW_QUERY, "250ms" or whole
	// milliseconds) logs and counts database queries at least that slow; 0 is off.
	MetricsOn    bool
	MetricsAddr  string
	MetricsToken string
	SlowQuery    time.Duration

	// Outgoing mail. Without SMTPHost, messages are written as .eml files to MailDir (development).
	SMTPHost, SMTPUser, SMTPPass, MailFrom string
	SMTPPort                               string
	MailDir                                string
}

func Load() Config {
	c := Config{
		Addr:                 listenAddr(),
		DatabaseURL:          databaseURLFromEnv(),
		SiteURL:              localURL(listenAddr()),
		UploadsDir:           env("PURSAE_UPLOADS_DIR", "./data/uploads"),
		Secret:               Env("SECRET"),
		SetupToken:           strings.TrimSpace(Env("SETUP_TOKEN")),
		WebDir:               Env("WEB_DIR"),
		HubURL:               hubURL(),
		HubOff:               hubOff(Env("HUB")),
		LoginLinksOff:        hubOff(Env("LOGIN_LINKS")),
		ThemeLibraryDir:      Env("THEME_LIBRARY_DIR"),
		TrustedProxies:       Env("TRUSTED_PROXIES"),
		ExposeUsers:          Env("EXPOSE_USERS") == "1",
		AllowUnsignedPlugins: Env("ALLOW_UNSIGNED_PLUGINS") == "1",
		LangDir:              Env("LANG_DIR"),
		TranslationsAPI:      Env("TRANSLATIONS_API"),
		SMTPHost:             Env("SMTP_HOST"),
		SMTPPort:             env("PURSAE_SMTP_PORT", "587"),
		SMTPUser:             Env("SMTP_USER"),
		SMTPPass:             Env("SMTP_PASS"),
		MailFrom:             Env("MAIL_FROM"),
		MailDir:              Env("MAIL_DIR"),
		GeoIPDB:              Env("GEOIP_DB"),
		GeoIPUpdateOff:       hubOff(Env("GEOIP_UPDATE")),
		MetricsOn:            Env("METRICS") == "1",
		MetricsAddr:          strings.TrimSpace(Env("METRICS_ADDR")),
		MetricsToken:         strings.TrimSpace(Env("METRICS_TOKEN")),
		SlowQuery:            parseSlowQuery(Env("SLOW_QUERY")),
	}
	if c.HubOff {
		c.HubURL = "off" // hubBase() treats it as no Manager
	}
	// Blanks around PURSAE_SITE_URL are not part of the address, and a blank value is no value.
	if u := strings.TrimSpace(Env("SITE_URL")); u != "" {
		c.SiteURL = strings.TrimRight(u, "/")
	} else {
		c.SiteURLFromRequest = true
	}
	if c.DatabaseURL == "" {
		c.DatabaseURL = ReadDatabaseURLFile(c.UploadsDir)
	}
	if c.DatabaseURL == "" {
		c.DatabaseURL, c.DatabaseURLDefault = DefaultDatabaseURL, true
	}
	return c
}

// DatabaseURLFile is where the database setup screen keeps the chosen DATABASE_URL: database.url in
// the data directory (the parent of the uploads directory, ./data by default), readable by the
// site's user only. DATABASE_URL in the environment wins over it.
func DatabaseURLFile(uploadsDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(uploadsDir)), "database.url")
}

// AbsPath is path as an absolute one for a message: "./data" alone does not say which folder was looked in.
func AbsPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// ReadDatabaseURLFile returns the URL in DatabaseURLFile, "" when there is none.
func ReadDatabaseURLFile(uploadsDir string) string {
	b, err := os.ReadFile(DatabaseURLFile(uploadsDir))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// WriteDatabaseURLFile stores url in DatabaseURLFile (0600, the directory 0700 when it is created).
func WriteDatabaseURLFile(uploadsDir, url string) error {
	path := DatabaseURLFile(uploadsDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// A unique temporary file in the same directory (rename stays atomic): a fixed ".tmp" name could
	// be a symlink planted there, and two writers would clobber each other's file.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp") // created 0600
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.WriteString(strings.TrimSpace(url) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// env is the variable key (a PURSAE_ name through Env, so its WPGO_ name still works) or def when it
// is unset or empty.
// listenAddr is PURSAE_ADDR; without it ":$PORT" when the platform sets PORT (Render, Railway, Vercel,
// Heroku-style hosts route to the port they put there), else ":8080".
func listenAddr() string {
	if a := strings.TrimSpace(Env("ADDR")); a != "" {
		return a
	}
	if p := strings.TrimSpace(os.Getenv("PORT")); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			return ":" + p
		}
	}
	return ":8080"
}

// localURL is the address a browser on this machine reaches the listener at: the site address until the
// installer stores the one it is opened at. An address without a usable port gives the default port.
func localURL(addr string) string {
	if _, port, err := net.SplitHostPort(addr); err == nil {
		if n, err := strconv.Atoi(port); err == nil && n > 0 && n < 65536 {
			if n == 80 {
				return "http://localhost"
			}
			return "http://localhost:" + port
		}
	}
	return "http://localhost:8080"
}

// databaseURLFromEnv is DATABASE_URL, or DATABASE_URL_UNPOOLED when that is set. Neon (and its Vercel
// integration) puts its PgBouncer pool in DATABASE_URL and the direct connection in
// DATABASE_URL_UNPOOLED; Pursae needs a direct one, since a transaction pool drops LISTEN (settings
// changes reaching every instance), session advisory locks (migrations, the installer) and prepared
// statements.
func databaseURLFromEnv() string {
	if u := strings.TrimSpace(os.Getenv("DATABASE_URL_UNPOOLED")); u != "" {
		return u
	}
	return strings.TrimSpace(os.Getenv("DATABASE_URL"))
}

func env(key, def string) string {
	v := os.Getenv(key)
	if strings.HasPrefix(key, EnvPrefix) {
		v = Env(key)
	}
	if v != "" {
		return v
	}
	return def
}

// hubOff reports whether PURSAE_HUB asks to switch Pursae Manager off.
func hubOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "none", "0", "false", "no":
		return true
	}
	return false
}

// parseSlowQuery reads PURSAE_SLOW_QUERY: a Go duration ("250ms", "1s") or a plain number of
// milliseconds. Empty, invalid or not positive: 0 (off).
func parseSlowQuery(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n <= 0 || n > math.MaxInt64/int64(time.Millisecond) {
			return 0
		}
		return time.Duration(n) * time.Millisecond
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return 0
}
