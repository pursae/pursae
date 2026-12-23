package server

import (
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/coreupdate"

	"wpgo/internal/db"
	"wpgo/internal/i18n"
	"wpgo/internal/media"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// updateTranslations is Dashboard › Updates › Install Translations (update-core.php?action=do-translation-upgrade).
func (s *Server) updateTranslations(c *gin.Context) {
	if !s.checkNonce(c, "upgrade-core") {
		s.denyNonce(c)
		return
	}
	for _, l := range s.missingLanguages(c) {
		if err := s.installLanguage(c, l); err != nil {
			c.Redirect(http.StatusFound, "/wp-admin/update-core?error="+url.QueryEscape("The language pack could not be downloaded: "+err.Error()))
			return
		}
	}
	s.purgeAll(c)
	c.Redirect(http.StatusFound, "/wp-admin/update-core?translations-updated=1")
}

// updateCore is update-core.php. WordPress Go ships as one binary, so updates mean replacing it.
func (s *Server) updateCore(c *gin.Context) {
	if !currentUser(c).Can("update_core", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to update this site.")
		return
	}
	if c.Request.Method == http.MethodPost {
		switch c.Query("action") {
		case "do-plugin-upgrade": // hub_updates.go
			s.updatePlugins(c)
		case "do-theme-upgrade": // hub_updates.go
			s.updateThemes(c)
		case "do-core-upgrade": // core_update.go
			s.upgradeCore(c)
		case "do-core-reinstall": // core_update.go
			s.reinstallCore(c)
		case "do-translation-upgrade":
			s.updateTranslations(c)
		case "core-auto-update": // core_update_auto.go
			s.coreAutoUpdateToggle(c)
		default:
			c.Redirect(http.StatusFound, "/wp-admin/update-core")
		}
		return
	}
	if c.Query("force-check") != "" {
		s.hubRefresh(c)
	}
	d := map[string]any{
		"Version": Version, "Checked": time.Now().In(s.loc()).Format("January 2, 2006 at 3:04 pm"), "Themes": s.installedThemes(),
		"Hub": s.hubBase(), "HubDisconnected": s.hubDisconnected() && s.hubConfigured(), "Nonce": s.nonce(c, "upgrade-core"), "CanUpdatePlugins": currentUser(c).Can("update_plugins", nil)}
	var pluginUpdates []pluginRow
	for _, r := range s.pluginsWithUpdates(c, s.installedPlugins(c)) {
		if r.Update != nil {
			pluginUpdates = append(pluginUpdates, r)
		}
	}
	d["PluginUpdates"] = pluginUpdates
	d["CanUpdateThemes"] = currentUser(c).Can("update_themes", nil)
	if ups := s.hubThemeUpdates(c); len(ups) > 0 {
		type themeUpdateRow struct {
			*Theme
			Screenshot string
			Update     themeUpdate
		}
		var rows []themeUpdateRow
		for _, t := range s.installedThemes() {
			if it, ok := ups[t.Slug]; ok {
				rows = append(rows, themeUpdateRow{Theme: t, Screenshot: t.ScreenshotSrc() + "?ver=" + url.QueryEscape(t.Version),
					Update: themeUpdate{Version: it.Version, Channel: it.Channel}})
			}
		}
		d["ThemeUpdates"] = rows
	}
	if up := s.hubUpdate(c); up != nil {
		d["Update"] = up
		d["Released"] = up.Released // shown in the site's date format when it parses
		if t, err := time.Parse(time.RFC3339, up.Released); err == nil {
			d["Released"] = wp.FormatDate(t.In(s.loc()), s.settings.String("date_format"))
		}
		if art := up.artifactFor(runtime.GOOS, runtime.GOARCH); art != nil {
			d["Artifact"] = art
			if _, err := coreUpdateTarget(); err != nil {
				d["CoreBlocked"] = err.Error()
			}
		}
	}
	// The full release notes of the latest release, from the cached index (release_notes.go).
	if idx, err := s.hubIndexCached(c); err == nil && idx.Core != nil && idx.Core.Latest != "" && strings.TrimSpace(idx.Core.Notes) != "" {
		d["Notes"] = renderReleaseNotes(idx.Core.Notes)
		d["NotesVersion"] = idx.Core.Latest
		d["NotesURL"] = notesSafeURL(idx.Core.NotesURL)
	}
	d["AutoUpdate"] = s.coreAutoUpdateView(c)
	var missing []string // chosen languages without their pack, by name
	for _, l := range s.missingLanguages(c) {
		if lang, ok := i18n.LanguageByLocale(l); ok {
			missing = append(missing, lang.Native)
		}
	}
	d["MissingLanguages"] = strings.Join(missing, ", ")
	var notices []notice
	if c.Query("translations-updated") != "" {
		notices = append(notices, notice{Type: "success", Message: "Translations installed.", Dismissible: true})
	}
	switch c.Query("auto-update") {
	case "enabled":
		notices = append(notices, notice{Type: "success", Message: "Automatic updates are on. New Pursae versions are installed during the daily update check.", Dismissible: true})
	case "disabled":
		notices = append(notices, notice{Type: "success", Message: "Automatic updates are off.", Dismissible: true})
	}
	if v := c.Query("plugins-updated"); v != "" {
		notices = append(notices, notice{Type: "success", Message: template.HTML("Plugins updated: <strong>" + template.HTMLEscapeString(v) + "</strong>."), Dismissible: true})
	}
	if v := c.Query("themes-updated"); v != "" {
		notices = append(notices, notice{Type: "success", Message: template.HTML("Themes updated: <strong>" + template.HTMLEscapeString(v) + "</strong>."), Dismissible: true})
	}
	if v := c.Query("error"); v != "" {
		notices = append(notices, notice{Type: "error", Message: template.HTML(template.HTMLEscapeString(v))})
	}
	if exe, err := coreExecutable(); err == nil && coreReplaceable(exe) == nil { // back to the version before the update (core_update.go)
		if prev, kept := s.corePrevious(exe); prev != "" {
			d["Previous"] = prev
			if !kept.IsZero() {
				d["PreviousKept"] = kept.In(s.loc()).Format("January 2, 2006 at 3:04 pm")
			}
		}
	}
	if exe, err := coreExecutable(); err == nil { // a core update that did not start was rolled back (core_update.go)
		if st := coreupdate.Read(exe); st != nil && st.Status == "rolled_back" {
			s.noteCoreRollback(c, st) // the automatic update does not try this release again
			d["AutoUpdate"] = s.coreAutoUpdateView(c)
			notices = append(notices, notice{Type: "error", Message: template.HTML(template.HTMLEscapeString(st.Message) +
				" Nothing was lost; the update can be tried again once a fixed release is out.")})
			coreupdate.Clear(exe)
		}
	}
	tpl := "admin/update-core"
	if adminThemeFor(currentUser(c)).Modern() {
		tpl = "admin/update-core-modern" // pages/update-core-modern.html: the same forms in trays and columns
	}
	s.adminPage(c, "update-core", "Pursae Updates", "update-core-php", tpl, d, notices...)
}

// about is about.php: what is new in WordPress Go.
func (s *Server) about(c *gin.Context) {
	tpl := "admin/about"
	if adminThemeFor(currentUser(c)).Modern() {
		tpl = "admin/about-modern" // pages/about-modern.html: the same copy in the dashboard's trays
	}
	s.adminPage(c, "about", "About Pursae", "about-php", tpl, map[string]any{"Version": Version, "Go": runtime.Version(), "SQLite": db.IsSQLite(s.store.Pool), "WebBuilder": s.wbOn()})
}

// tools is tools.php.
func (s *Server) tools(c *gin.Context) {
	u := currentUser(c)
	limit := store.RevisionsLimit()
	if c.Request.Method == http.MethodPost {
		if !s.checkNonce(c, "tools-prune-revisions") {
			s.denyNonce(c)
			return
		}
		if !u.Can("manage_options", nil) {
			c.String(http.StatusForbidden, "Sorry, you are not allowed to clean up revisions.")
			return
		}
		keep, err := strconv.Atoi(c.PostForm("keep"))
		if err != nil || keep < 1 {
			keep = max(limit, 1)
		}
		n, err := s.store.PruneRevisions(c, keep)
		if err != nil {
			c.Redirect(http.StatusFound, "/wp-admin/tools?revisions-error=1")
			return
		}
		c.Redirect(http.StatusFound, "/wp-admin/tools?revisions-deleted="+strconv.FormatInt(n, 10))
		return
	}
	keep := max(limit, 1)
	total, excess, _ := s.store.RevisionStats(c, keep)
	d := map[string]any{"CanPrune": u.Can("manage_options", nil), "Nonce": s.nonce(c, "tools-prune-revisions"), "Keep": keep,
		"Unlimited": limit < 0, "Total": total, "Excess": excess}
	var notices []notice
	if v := c.Query("revisions-deleted"); v != "" {
		n, _ := strconv.Atoi(v)
		notices = append(notices, notice{Type: "success", Message: template.HTML(strconv.Itoa(n) + " old revision(s) deleted."), Dismissible: true})
	} else if c.Query("revisions-error") != "" {
		notices = append(notices, notice{Type: "error", Message: "Could not delete the old revisions.", Dismissible: true})
	}
	s.adminPage(c, "tools", "Tools", "tools-php", "admin/tools", d, notices...)
}

// optionsPrivacy is options-privacy.php: the privacy policy page setting.
func (s *Server) optionsPrivacy(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to manage privacy options on this site.")
		return
	}
	if c.Query("tab") == "policyguide" { // the Policy Guide tab (privacy-policy-guide.php, admin_tools2.go)
		s.privacyPolicyGuide(c)
		return
	}
	if c.Request.Method == http.MethodPost {
		if !s.checkNonce(c, "set-privacy-page") {
			s.denyNonce(c)
			return
		}
		id, _ := strconv.Atoi(c.PostForm("page_for_privacy_policy"))
		if c.PostForm("action") == "create-privacy-page" {
			p := &store.Post{Type: "page", Status: "draft", AuthorID: u.ID, Title: "Privacy Policy", Content: privacyPolicyContent}
			if err := s.store.InsertPost(c, p); err == nil {
				id = int(p.ID)
			}
		}
		_ = s.settings.Set(c, map[string]any{"wp_page_for_privacy_policy": id})
		s.purgeAll(c)
		c.Redirect(http.StatusFound, "/wp-admin/options-privacy?settings-updated=true")
		return
	}
	pages, _, _ := s.store.QueryPosts(c, store.PostQuery{Types: []string{"page"}, Statuses: []string{"publish", "draft"}, PerPage: 200, Page: 1, OrderBy: "title", Order: "ASC"})
	current := int64(s.settings.Int("wp_page_for_privacy_policy"))
	var cur *store.Post
	for _, p := range pages {
		if p.ID == current {
			cur = p
		}
	}
	d := map[string]any{"Pages": pages, "Current": current, "CurrentPost": cur, "Nonce": s.nonce(c, "set-privacy-page")}
	if cur != nil {
		d["EditURL"] = "/wp-admin/post?post=" + itoa64(cur.ID) + "&action=edit"
		d["ViewURL"] = s.links(c).Permalink(cur)
	}
	s.adminPage(c, "options-privacy", "Privacy", "options-privacy-php privacy-settings", "admin/options-privacy", d)
}

// Site Health --------------------------------------------------------------------

type healthTest struct {
	Label, Status, Badge, Description string // status: good, recommended, critical
	Action                            template.HTML
	Slug                              string // accordion id suffix (health-check-accordion-block-<slug>)
}

type healthSection struct {
	Title  string
	Fields [][2]string
}

// healthSlug turns a label into the id WordPress gives a test or Info section.
func healthSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Server) siteHealth(c *gin.Context) {
	if !currentUser(c).Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to access the debug data.")
		return
	}
	ctx := c.Request.Context()
	tests := s.healthTests(c)

	if t, ok := s.msHealthTest(ctx); ok {
		tests = append(tests, t)
	}

	var byStatus = map[string][]healthTest{}
	for i, t := range tests {
		t.Slug = healthSlug(t.Label)
		if t.Slug == "" {
			t.Slug = "test-" + strconv.Itoa(i)
		}
		st := t.Status
		if st != "good" && st != "recommended" {
			st = "critical"
		}
		byStatus[st] = append(byStatus[st], t)
	}
	good, rec, crit := len(byStatus["good"]), len(byStatus["recommended"]), len(byStatus["critical"])
	// site-health.js recalculateProgression().
	total := float64(good) + float64(rec) + 1.5*float64(crit)
	failed := 0.5*float64(rec) + 1.5*float64(crit)
	val := 100
	if total > 0 {
		val = 100 - int(math.Ceil(failed/total*100))
	}
	val = max(0, min(100, val))
	progressClass, progressLabel := "orange", "Should be improved"
	if val >= 80 && crit == 0 {
		progressClass, progressLabel = "green", "Good"
	}
	type infoSection struct {
		healthSection
		Slug string
	}
	var info []infoSection
	var copyText strings.Builder
	copyText.WriteString("`\n")
	for _, sec := range s.healthInfo(ctx) {
		info = append(info, infoSection{sec, healthSlug(sec.Title)})
		copyText.WriteString("### " + healthSlug(sec.Title) + " ###\n\n")
		for _, f := range sec.Fields {
			copyText.WriteString(f[0] + ": " + f[1] + "\n")
		}
		copyText.WriteString("\n")
	}
	copyText.WriteString("`")
	d := map[string]any{"Critical": byStatus["critical"], "Recommended": byStatus["recommended"], "Good": byStatus["good"],
		"GoodCount": good, "RecommendedCount": rec, "CriticalCount": crit,
		"ProgressClass": progressClass, "ProgressLabel": progressLabel, "DashOffset": fmt.Sprintf("%.3f", float64(100-val)/100*math.Pi*2*90),
		"Tab": c.DefaultQuery("tab", "status"), "Info": info, "CopyText": copyText.String()}
	s.adminPage(c, "site-health", "Site Health", "site-health-php", "admin/site-health", d)
}

func (s *Server) healthInfo(ctx context.Context) []healthSection {
	var dbSize, pgVersion string
	if info, err := db.Server(ctx, s.store.Pool); err == nil {
		dbSize, pgVersion = db.PrettySize(info.Bytes), info.VersionFull
	}
	var posts, users, comments, attachments int
	_ = s.store.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts), (SELECT count(*) FROM users), (SELECT count(*) FROM comments), (SELECT count(*) FROM media)`).Scan(&posts, &users, &comments, &attachments)
	var uploadBytes int64
	_ = filepath.WalkDir(s.cfg.UploadsDir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				uploadBytes += fi.Size()
			}
		}
		return nil
	})
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t := s.activeTheme()
	var pluginList []string
	if s.plugins != nil && s.plugins.rt != nil {
		for _, p := range s.plugins.rt.Plugins() {
			pluginList = append(pluginList, p.Manifest().Name+" "+p.Manifest().Version)
		}
	}
	host, _ := os.Hostname()
	return []healthSection{
		{"Pursae", [][2]string{{"Version", Version}, {"Site URL", s.settings.String("siteurl")}, {"Home URL", s.settings.String("home")},
			{"Permalink structure", defaultStr(s.settings.String("permalink_structure"), "No permalink structure set")},
			{"Is this site discouraging search engines?", map[bool]string{true: "No", false: "Yes"}[s.settings.Bool("blog_public")]},
			{"Default comment status", s.settings.String("default_comment_status")}, {"Environment type", s.environmentType()},
			{"User count", strconv.Itoa(users)}, {"Content items", strconv.Itoa(posts)}, {"Comments", strconv.Itoa(comments)}}},
		{"Active Theme", [][2]string{{"Name", t.Name + " (" + t.Slug + ")"}, {"Version", t.Version}, {"Author", t.Author}, {"Widget areas", strconv.Itoa(len(t.WidgetAreas))}}},
		{"Plugins", [][2]string{{"Built-in", s.builtinPluginSummary()}, {"Active Wasm plugins", defaultStr(strings.Join(pluginList, ", "), "None")}}},
		{"Media Handling", [][2]string{{"Image library", "Go image (golang.org/x/image) – JPEG, PNG, GIF, WebP decode"}, {"Max upload size", media.HumanSize(maxUploadBytes)},
			{"Attachments", strconv.Itoa(attachments)}, {"Uploads size", media.HumanSize(uploadBytes)}}},
		{"Server", [][2]string{{"Server architecture", runtime.GOOS + " " + runtime.GOARCH}, {"Host name", host}, {"Go version", runtime.Version()},
			{"CPUs", strconv.Itoa(runtime.NumCPU())}, {"Goroutines", strconv.Itoa(runtime.NumGoroutine())},
			{"Memory in use", media.HumanSize(int64(ms.Alloc))}, {"Web server", "net/http (built in)"}}},
		{"Database", [][2]string{{"Extension", "pgx/v5"}, {"Server version", pgVersion}, {"Database size", dbSize}}},
		{"Scheduled Events", s.healthEvents(ctx)},
		{"Mail", [][2]string{{"Transport", map[bool]string{true: "SMTP " + s.cfg.SMTPHost + ":" + s.cfg.SMTPPort, false: "Development: messages are saved as .eml files"}[s.cfg.SMTPHost != ""]}, {"From", s.mailer().From}}},
		{"Filesystem", [][2]string{{"Uploads directory", s.cfg.UploadsDir}, {"Web assets", map[bool]string{true: "embedded in the binary", false: s.cfg.WebDir}[s.cfg.WebDir == ""]}}},
	}
}

// healthEvents lists the job runner's recurring events (like WP Crontrol) and the queue.
func (s *Server) healthEvents(ctx context.Context) [][2]string {
	var out [][2]string
	rows, err := s.store.Pool.Query(ctx, `SELECT name, recurrence, run_at, status, last_error FROM jobs WHERE recurrence <> '' ORDER BY name`)
	if err == nil {
		for rows.Next() {
			var name, rec, status, lastErr string
			var at time.Time
			if rows.Scan(&name, &rec, &at, &status, &lastErr) == nil {
				v := rec + ", next run " + at.In(s.loc()).Format("2006-01-02 15:04")
				if lastErr != "" {
					v += " (last error: " + lastErr + ")"
				}
				out = append(out, [2]string{name, v})
			}
		}
		rows.Close()
	}
	var queued, failed int
	_ = s.store.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'queued' AND recurrence = ''), count(*) FILTER (WHERE status = 'failed') FROM jobs`).Scan(&queued, &failed)
	out = append(out, [2]string{"Queued one-off jobs", strconv.Itoa(queued)}, [2]string{"Failed jobs", strconv.Itoa(failed)})
	return out
}
