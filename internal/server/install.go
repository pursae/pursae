package server

import (
	"context"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"wpgo/internal/auth"
	"wpgo/internal/db"
	"wpgo/internal/settings"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

//go:embed defaults/privacy-policy.html
var privacyPolicyContent string

type installView struct {
	Done                          bool
	NeedToken                     bool // the setup token form (setup_token.go)
	Error                         string
	SiteTitle, UserName, Password string
	Email                         string
	Discourage                    bool
	UpdateEmails                  bool // the owner ticked "Email me about these updates" (off by default, hub_contacts.go)
	// HubConnect: "Connect to Pursae Hub" is ticked (on by default: security, plugin and theme updates);
	// HubAvailable: this server has a Manager at all (PURSAE_HUB is not off), so the choice is shown.
	HubConnect, HubAvailable bool
	Submitted                bool // re-rendered after a POST: keep the password masked, like WordPress
	// The language step (wp-admin/install.php?step=0): the languages to choose from, the choice,
	// and a failed pack download.
	ChooseLanguage bool
	Languages      []langChoice
	Language       string
	Timezone       string // the browser's time zone (installTimezone)
	// ErrorHTML is an error that carries WordPress's own markup (the invalid-email message's
	// <code>). Only constant strings go here: anything holding user input or an error's text
	// stays in Error, which the template escapes.
	ErrorHTML template.HTML
	// ErrorField is the id of the input the error is about, so the template marks it
	// aria-invalid and focuses it (WCAG 3.3.1); empty when no single field is at fault.
	ErrorField string
	// SiteURL is the address install stores as siteurl and home; empty means cfg.SiteURL (see
	// installSiteURL). Not shown on the form.
	SiteURL string
}

var validUsername = regexp.MustCompile(`^[A-Za-z0-9 _.\-@]+$`)

// installLockID is the advisory lock the installer holds (db.Migrate uses 7_356_001).
const installLockID = 7_356_002

// errAlreadyInstalled: the site was installed while this submission waited.
var errAlreadyInstalled = errors.New("the site is already installed")

func (s *Server) installForm(c *gin.Context) {
	if s.settings.Installed() {
		c.Redirect(http.StatusFound, "/wp-login")
		return
	}
	if !s.setupGate(c) {
		return
	}
	lang := c.Query("language")
	if lang == "" { // first the language, like WordPress
		s.renderAdminTemplate(c, http.StatusOK, "admin/install", s.installLanguageStep(""))
		return
	}
	if lang == "en_US" {
		s.rememberLocale(c, "en_US")
	} else if !validLanguage(lang) {
		s.renderAdminTemplate(c, http.StatusOK, "admin/install", s.installLanguageStep(""))
		return
	} else if err := s.installLanguageBounded(c.Request.Context(), lang); err != nil {
		slog.Warn("install language", "locale", lang, "err", err)
		v := s.installLanguageStep("The language pack could not be downloaded. Check that the server can reach translate.wordpress.org, or continue in English.")
		s.renderAdminTemplate(c, http.StatusOK, "admin/install", v)
		return
	} else {
		s.rememberLocale(c, lang)
	}
	c.Set("wpgo.pickedLocale", lang) // render the form in the chosen language
	s.renderAdminTemplate(c, http.StatusOK, "admin/install", installView{Password: auth.RandomToken(14), Language: lang,
		HubConnect: true, HubAvailable: s.hubConfigured()})
}

// hubOff reports whether the install screen showed the Pursae Hub choice and the owner left it unticked.
// Installs without the screen (pursae core install, theme previews) stay connected.
func (v installView) hubOff() bool { return v.HubAvailable && !v.HubConnect }

// installLangTimeout bounds the core pack download of the install screen's language step (the API
// lookup and the zip, with its fallback request): the person installing waits on it with no other
// feedback, and the download client alone allows 90 seconds. Like WordPress, a failed download
// leaves the choice of continuing in English. A variable so tests can shorten it.
var installLangTimeout = 30 * time.Second

// installLanguageBounded is installLanguage under installLangTimeout. The deadline is only the
// install screen's: Settings › General and the REST API share installLanguage without it.
func (s *Server) installLanguageBounded(ctx context.Context, locale string) error {
	ctx, cancel := context.WithTimeout(ctx, installLangTimeout)
	defer cancel()
	return s.installLanguage(ctx, locale)
}

// installLanguageStep is the first install screen: every WordPress.org language.
func (s *Server) installLanguageStep(errMsg string) installView {
	installed, available := s.languageChoices("", false)
	return installView{ChooseLanguage: true, Error: errMsg, Languages: append(installed, available...)}
}

func (s *Server) installSubmit(c *gin.Context) {
	if s.settings.Installed() {
		c.Redirect(http.StatusFound, "/wp-login")
		return
	}
	if !s.setupGate(c) {
		return
	}
	v := installView{
		SiteTitle:    strings.TrimSpace(c.PostForm("weblog_title")),
		UserName:     strings.TrimSpace(c.PostForm("user_name")),
		Password:     c.PostForm("admin_password"),
		Email:        strings.TrimSpace(c.PostForm("admin_email")),
		Discourage:   c.PostForm("blog_public") == "0",
		UpdateEmails: c.PostForm("pursae_update_emails") == "1",
		// Unticked only counts when the form showed the choice: a client that posts no pursae_hub_shown
		// (older forms, scripts) leaves the site connected.
		HubConnect:   c.PostForm("pursae_hub") == "1" || c.PostForm("pursae_hub_shown") == "",
		HubAvailable: s.hubConfigured(),
		Submitted:    true,
		Language:     c.PostForm("language"),
		Timezone:     strings.TrimSpace(c.PostForm("pursae_timezone")),
	}
	switch {
	case v.UserName == "":
		v.Error, v.ErrorField = "Please provide a valid username.", "user_login"
	case !validUsername.MatchString(v.UserName):
		v.Error, v.ErrorField = "The username you provided has invalid characters.", "user_login"
	case v.Password == "":
		v.Error, v.ErrorField = "You must provide a password.", "pass1"
	case c.PostForm("admin_password2") != "" && c.PostForm("admin_password2") != v.Password:
		v.Error, v.ErrorField = "Your passwords do not match. Please try again.", "pass1"
	case v.Email == "":
		v.Error, v.ErrorField = "You must provide an email address.", "admin_email"
	}
	if v.Error == "" {
		if _, err := mail.ParseAddress(v.Email); err != nil || !strings.Contains(v.Email, ".") {
			// WordPress's exact msgid, markup included, so its translation still matches. It is
			// a constant, so it is safe as HTML; escaped, the <code> tags showed up literally.
			v.ErrorHTML = "Sorry, that is not a valid email address. Email addresses look like <code>username@example.com</code>."
			v.ErrorField = "admin_email"
		}
	}
	if v.Error != "" || v.ErrorHTML != "" {
		s.renderAdminTemplate(c, http.StatusOK, "admin/install", v)
		return
	}
	if v.SiteTitle == "" {
		v.SiteTitle = "My Pursae Site"
	}
	v.SiteURL = s.installSiteURL(c.Request)
	if err := s.install(c, v); err != nil {
		if errors.Is(err, errAlreadyInstalled) { // another request (or instance) installed the site first
			c.Redirect(http.StatusFound, "/wp-login")
			return
		}
		v.Error = "Installation failed: " + err.Error()
		s.renderAdminTemplate(c, http.StatusOK, "admin/install", v)
		return
	}
	if v.Language != "" && v.Language != "en_US" && validLanguage(v.Language) && s.lang.IsInstalled(v.Language) {
		_ = s.settings.Set(c, map[string]any{"WPLANG": v.Language}) // the site's language
		s.syncSearchStemAsync()
	}
	s.preinstallThemesAsync() // the Manager's recommended themes, in the background (theme_library.go)
	s.queueHubCheck(c)        // the site's address is known now: tell the Manager right away (hub.go)
	v.Done = true
	s.renderAdminTemplate(c, http.StatusOK, "admin/install", v)
}

// installSiteURL is the site address the installer stores. PURSAE_SITE_URL wins when it is set. Without
// it (cfg.SiteURLFromRequest) the site takes the address the owner opened the installer at, as
// WordPress does: scheme and Host of the install request, https when the request came over TLS or from
// a trusted proxy saying X-Forwarded-Proto: https (requestHTTPS). A site started on a hosting platform
// without the variable then gets its own address instead of http://localhost:8080. The request already
// passed the setup-token gate, so only the owner picks the Host. A Host that is not a plain host[:port]
// falls back to cfg.SiteURL.
func (s *Server) installSiteURL(r *http.Request) string {
	if !s.cfg.SiteURLFromRequest || r == nil {
		return s.cfg.SiteURL
	}
	host := strings.ToLower(r.Host)
	if !validSiteHost(host) {
		return s.cfg.SiteURL
	}
	scheme := "http"
	if s.requestHTTPS(r) {
		scheme = "https"
	}
	u, err := url.Parse(scheme + "://" + host)
	if err != nil || u.Host != host || u.Hostname() == "" || u.User != nil || u.Path != "" {
		return s.cfg.SiteURL
	}
	if p := u.Port(); (scheme == "http" && p == "80") || (scheme == "https" && p == "443") {
		host = u.Hostname()
		if strings.Contains(host, ":") { // IPv6 literal
			host = "[" + host + "]"
		}
	}
	return scheme + "://" + host
}

// validSiteHost reports whether host is only a host name or IP literal with an optional port: letters,
// digits, dots, hyphens, underscores, and the colons and brackets of a port or an IPv6 address.
func validSiteHost(host string) bool {
	if host == "" || len(host) > 255 {
		return false
	}
	for _, c := range host {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '-', c == '_', c == ':', c == '[', c == ']':
		default:
			return false
		}
	}
	return true
}

// install is wp_install() + wp_install_defaults(): settings, the admin user,
// "Hello world!", its first comment, the Sample Page, the Privacy Policy draft and
// the default sidebar widgets.
func (s *Server) install(ctx context.Context, v installView) (err error) {
	hash, err := auth.HashPassword(v.Password)
	if err != nil {
		return err
	}
	// Two submissions racing (two tabs, or a stranger next to the owner, on one instance or several)
	// would both pass the Installed() check and each create an administrator: the install runs under a
	// database-wide lock and checks the database itself, not this process's settings cache.
	conn, err := db.Lock(ctx, s.store.Pool, db.KeyID(installLockID))
	if err != nil {
		return err
	}
	defer conn.Unlock()
	var installed bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM settings WHERE key = 'siteurl')`).Scan(&installed); err != nil {
		return err
	}
	if installed {
		_ = s.settings.Load(ctx)
		return errAlreadyInstalled
	}
	userID, err := s.store.CreateUser(ctx, store.NewUser{
		Login: v.UserName, Email: v.Email, PasswordHash: hash, Role: "administrator",
	})
	if err != nil {
		return err
	}
	// The site counts as installed only once siteurl is stored (the last step). A step that fails before
	// that takes the administrator and the default content made so far with it, so the install screen
	// can simply be submitted again instead of failing on the username that now exists.
	defer func() {
		if err != nil {
			cctx := context.WithoutCancel(ctx)
			if derr := s.store.DiscardUser(cctx, userID); derr != nil {
				slog.Error("install: could not undo the half-finished install", "err", derr)
			}
		}
	}()
	// The owner's own choice on the install screen (an unticked box by default): on records the time of
	// consent, off counts as asked so no opt-in notice follows (hub_contacts.go). The e-mails come through
	// Pursae Hub, so without it the box counts as unticked.
	if err := s.setUpdateEmails(ctx, &store.User{ID: userID}, v.UpdateEmails && !v.hubOff()); err != nil {
		return err
	}

	site := v.SiteURL
	if site == "" {
		site = s.cfg.SiteURL
	}
	now := time.Now()
	pool := s.store.Pool
	var privacyID int64
	// wp_install_defaults() writes the default content in the language picked on the install screen.
	tr := func(msgid string) string { return msgid }
	if s.lang != nil && v.Language != "" && v.Language != "en_US" && validLanguage(v.Language) && s.lang.IsInstalled(v.Language) {
		tr = s.lang.Catalog(v.Language).T
	}
	p := func(text string) string { return "<!-- wp:paragraph -->\n<p>" + text + "</p>\n<!-- /wp:paragraph -->" }
	quote := func(text string) string {
		return "<!-- wp:quote -->\n<blockquote class=\"wp-block-quote\">\n" + p(text) + "\n</blockquote>\n<!-- /wp:quote -->"
	}
	helloTitle, sampleTitle := tr("Hello world!"), tr("Sample Page")
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var postID, pageID int64
		if err := tx.QueryRow(ctx, `INSERT INTO posts(type, author_id, slug, title, content, status, published_at, comment_count)
			VALUES ('post', $1, $2, $3, $4, 'publish', $5, 1) RETURNING id`,
			userID, installSlug(helloTitle, "hello-world"), helloTitle,
			p(tr("Welcome to Pursae. This is your first post. Edit or delete it, then start writing!")), now).Scan(&postID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE terms SET name = $1 WHERE taxonomy = 'category' AND slug = 'uncategorized'`, tr("Uncategorized")); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO post_terms(post_id, term_id) SELECT $1, id FROM terms WHERE taxonomy='category' AND slug='uncategorized'`, postID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE terms SET post_count = 1 WHERE taxonomy='category' AND slug='uncategorized'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO comments(post_id, author_name, author_email, author_url, content, status, created_at)
			VALUES ($1, $2, $3, 'https://pursae.com/', $4, 'approved', $5)`,
			postID, tr("A Pursae Commenter"), defaultCommenterEmail, tr("Hi, this is a comment.")+"\n"+
				tr("To get started with moderating, editing, and deleting comments, please visit the Comments screen in the dashboard.")+"\n"+
				tr("Commenters who have an account can pick their avatar from the Media Library on their profile."), now); err != nil {
			return err
		}

		samplePage := p(tr("This is an example page. It's different from a blog post because it will stay in one place and will show up in your site navigation (in most themes). Most people start with an About page that introduces them to potential site visitors. It might say something like this:")) + "\n\n" +
			quote(tr("Hi there! I'm a bike messenger by day, aspiring actor by night, and this is my website. I live in Los Angeles, have a great dog named Jack, and I like pi&#241;a coladas. (And gettin' caught in the rain.)")) + "\n\n" +
			p(tr("...or something like this:")) + "\n\n" +
			quote(tr("The XYZ Doohickey Company was founded in 1971, and has been providing quality doohickeys to the public ever since. Located in Gotham City, XYZ employs over 2,000 people and does all kinds of awesome things for the Gotham community.")) + "\n\n" +
			p(strings.Replace(tr("As a new Pursae user, you should go to <a href=\"%s\">your dashboard</a> to delete this page and create new pages for your content. Have fun!"), "%s", site+"/wp-admin/", 1))
		if err := tx.QueryRow(ctx, `INSERT INTO posts(type, author_id, slug, title, content, status, published_at, comment_status, ping_status)
			VALUES ('page', $1, $2, $3, $4, 'publish', $5, 'closed', 'open') RETURNING id`,
			userID, installSlug(sampleTitle, "sample-page"), sampleTitle, samplePage, now).Scan(&pageID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO posts(type, author_id, slug, title, content, status, comment_status, ping_status)
			VALUES ('page', $1, 'privacy-policy', $2, $3, 'draft', 'closed', 'closed') RETURNING id`,
			userID, tr("Privacy Policy"), strings.ReplaceAll(privacyPolicyContent, "SITE_URL", site)).Scan(&privacyID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO themes(slug, version, status) VALUES ($1, $2, 'active') ON CONFLICT DO NOTHING`, defaultTheme, tt5Version); err != nil {
			return err
		}
		_ = pageID
		return nil
	})
	if err != nil {
		return err
	}

	// Default widgets of a fresh install: block widgets in sidebar-1, as wp_install_defaults() stores
	// them whatever the theme. The default theme shows no widgets; a theme with a sidebar-1 area
	// gets them when it is activated (ensureThemeWidgets).
	if err := s.seedWidgets(ctx); err != nil {
		return err
	}

	values := map[string]any{}
	for k, val := range settings.Defaults {
		values[k] = val
	}
	values["blogname"] = v.SiteTitle
	values["admin_email"] = v.Email
	values["siteurl"] = site
	values["home"] = site
	values["blog_public"] = !v.Discourage
	if v.hubOff() {
		values[hubConnectOption] = "off" // the owner chose not to connect to Pursae Hub (hub.go)
	}
	values["wp_page_for_privacy_policy"] = privacyID
	values["fresh_site"] = true
	// populate_options(): the date and time formats follow the language (Turkish: "j F Y", "H:i").
	if f := tr("F j, Y"); f != "F j, Y" {
		values["date_format"] = f
	}
	if f := tr("g:i a"); f != "g:i a" {
		values["time_format"] = f
	}
	// Its clock, too: with UTC every order, comment and scheduled post of a Turkish site is three hours off.
	if zone, offset := s.installTimezone(v); zone != "" {
		values["timezone_string"] = zone
	} else if offset != 0 {
		values["gmt_offset"] = offset
	}
	// A fresh site never had the old builder: without this, the first restart after the owner turns
	// Pursae Web Builder on would read that as old-builder use and show the upgrade notice (wbUpgrade).
	values[wbUpgradedOption] = true
	if err := s.settings.Set(ctx, values); err != nil {
		return err
	}
	// The site is installed: the setup token, and every cookie that remembers it, stops working.
	_, err = conn.Exec(ctx, `DELETE FROM setup_token`)
	return err
}

// localeZones are the languages spoken in one country with one time zone. Other languages take what
// their language pack says, if anything: English, Spanish or Portuguese do not name a place.
var localeZones = map[string]string{
	"tr_TR": "Europe/Istanbul", "de_DE": "Europe/Berlin", "it_IT": "Europe/Rome", "pl_PL": "Europe/Warsaw", "el": "Europe/Athens",
	"hu_HU": "Europe/Budapest", "cs_CZ": "Europe/Prague", "sk_SK": "Europe/Bratislava", "bg_BG": "Europe/Sofia", "ro_RO": "Europe/Bucharest",
	"fi": "Europe/Helsinki", "da_DK": "Europe/Copenhagen", "sv_SE": "Europe/Stockholm", "nb_NO": "Europe/Oslo", "az": "Asia/Baku",
	"he_IL": "Asia/Jerusalem", "ja": "Asia/Tokyo", "ko_KR": "Asia/Seoul", "vi": "Asia/Ho_Chi_Minh", "th": "Asia/Bangkok",
}

// installTimezone is the time zone a new site starts with: the one of its language, else the one of the
// browser it was installed from. "" and 0 leave it at UTC. Settings › General changes it.
func (s *Server) installTimezone(v installView) (zone string, offset float64) {
	valid := func(z string) bool {
		if z == "" || z == "UTC" || z == "Local" {
			return false
		}
		_, err := time.LoadLocation(z)
		return err == nil && slices.Contains(strings.Fields(timezoneList), z)
	}
	if z := localeZones[v.Language]; valid(z) {
		return z, 0
	}
	if valid(v.Timezone) {
		return v.Timezone, 0
	}
	if s.lang != nil && v.Language != "" && v.Language != "en_US" && s.lang.IsInstalled(v.Language) {
		// populate_options(): a zone name or the hours from UTC, as the translators set it.
		tz := strings.TrimSpace(s.lang.Catalog(v.Language).X("0", "default GMT offset or timezone string"))
		if valid(tz) {
			return tz, 0
		}
		if off, err := strconv.ParseFloat(tz, 64); err == nil && off >= -12 && off <= 14 {
			return "", off
		}
	}
	return "", 0
}

// installSlug is the slug of a default post or page: the translated title's, or the English one when
// the title gives none (a script sanitize_title drops).
func installSlug(title, english string) string {
	if slug := wp.SanitizeTitle(title); slug != "" {
		return slug
	}
	return english
}

func (s *Server) seedWidgets(ctx context.Context) error {
	area, err := s.store.EnsureWidgetArea(ctx, defaultTheme, "sidebar-1", "Sidebar")
	if err != nil {
		return err
	}
	// A repeated install (an earlier attempt failed after this step) does not add the defaults twice.
	if have, err := s.store.WidgetsByArea(ctx, defaultTheme); err == nil && len(have["sidebar-1"]) > 0 {
		return nil
	}
	defaults := []string{
		`<!-- wp:search /-->`,
		`<!-- wp:group --><div class="wp-block-group"><!-- wp:heading --><h2>Recent Posts</h2><!-- /wp:heading --><!-- wp:latest-posts /--></div><!-- /wp:group -->`,
		`<!-- wp:group --><div class="wp-block-group"><!-- wp:heading --><h2>Recent Comments</h2><!-- /wp:heading --><!-- wp:latest-comments {"displayAvatar":false,"displayDate":false,"displayExcerpt":false} /--></div><!-- /wp:group -->`,
		`<!-- wp:group --><div class="wp-block-group"><!-- wp:heading --><h2>Archives</h2><!-- /wp:heading --><!-- wp:archives /--></div><!-- /wp:group -->`,
		`<!-- wp:group --><div class="wp-block-group"><!-- wp:heading --><h2>Categories</h2><!-- /wp:heading --><!-- wp:categories /--></div><!-- /wp:group -->`,
	}
	for i, content := range defaults {
		if err := s.store.AddWidget(ctx, area, "block", i, map[string]any{"content": content}); err != nil {
			return err
		}
	}
	return nil
}
