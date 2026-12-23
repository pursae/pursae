package server

import (
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/auth"
	"wpgo/internal/mail"
	"wpgo/internal/settings"
	"wpgo/internal/store"
)

//go:embed defaults/timezones.txt
var timezoneList string

// optionPages whitelists the settings each screen may write (register_setting()).
var optionPages = map[string][]string{
	"general": {"blogname", "blogdescription", "siteurl", "home", "new_admin_email", "users_can_register", "default_role",
		"timezone_string", "gmt_offset", "date_format", "time_format", "start_of_week", "WPLANG"},
	"writing": {"default_category", "default_post_format", "classic-editor-replace", "classic-editor-allow-users"},
	"reading": {"show_on_front", "page_on_front", "page_for_posts", "posts_per_page", "posts_per_rss", "rss_use_excerpt", "blog_public"},
	"discussion": {"default_pingback_flag", "default_ping_status", "default_comment_status", "require_name_email", "comment_registration",
		"pursae_disable_comments", "close_comments_for_old_posts", "close_comments_days_old", "show_comments_cookies_opt_in", "thread_comments", "thread_comments_depth",
		"page_comments", "comments_per_page", "default_comments_page", "comment_order", "comments_notify", "moderation_notify",
		"comment_moderation", "comment_previously_approved", "comment_max_links", "moderation_keys", "disallowed_keys",
		"show_avatars", "avatar_rating", "avatar_default"},
	"media": {"thumbnail_size_w", "thumbnail_size_h", "thumbnail_crop", "medium_size_w", "medium_size_h", "large_size_w", "large_size_h",
		"uploads_use_yearmonth_folders", "image_output_format", "pursae_strip_exif"},
	"permalink": {"permalink_structure", "category_base", "tag_base", "redirect_guess_404"},
}

var optionTitles = map[string]string{
	"general": "General Settings", "writing": "Writing Settings", "reading": "Reading Settings",
	"discussion": "Discussion Settings", "media": "Media Settings", "permalink": "Permalink Settings",
}

type choice struct {
	Value, Label, Example string
	Checked               bool
}

type optionsData struct {
	Page                     string
	Nonce                    string
	Timezones                []string
	TZ                       string // timezone_string, or "UTC+3" style for manual offsets
	DateFormats, TimeFormats []choice
	DateCustom, TimeCustom   bool
	DateNow, TimeNow         string // the previews, in the site's language like the choices
	Weekdays                 []string
	Categories               []*store.Term
	Pages                    []*store.Post
	Formats                  []string
	Permalinks               []choice
	PermCustom               bool
	Home                     string
	Now                      time.Time
	Roles                    []choice
	Depths                   []int
	// PendingAdminEmail is the new_admin_email option: a change of the admin address awaiting confirmation.
	PendingAdminEmail string
	DismissURL        string
	// PllLang is the non-default language the Multi Language admin filter shows (?lang=): Site Title
	// and Tagline are translated on Languages > Translations, not here.
	PllLang string
	// Site Language: installed and downloadable languages, and a failed download.
	LangInstalled, LangAvailable []langChoice
	LangError                    bool
}

func (s *Server) optionsScreen(page string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentUser(c).Can("manage_options", nil) {
			c.String(http.StatusForbidden, "Sorry, you are not allowed to manage options for this site.")
			return
		}
		if slug := c.Query("page"); page == "general" && slug != "" && s.pluginSettingsScreen(c, slug) {
			return // Settings › <plugin> (plugins_host.go)
		}
		ctx := c.Request.Context()
		d := optionsData{Page: page, Nonce: s.nonce(c, page+"-options"), Home: s.links(ctx).HomeURL("/"), Now: time.Now()}
		loc := s.loc()
		switch page {
		case "general":
			d.Timezones = strings.Fields(timezoneList)
			d.TZ = s.settings.String("timezone_string")
			if d.TZ == "" {
				off := s.settings.Float("gmt_offset")
				d.TZ = "UTC"
				if off > 0 {
					d.TZ = "UTC+" + strconv.FormatFloat(off, 'f', -1, 64)
				} else if off < 0 {
					d.TZ = "UTC" + strconv.FormatFloat(off, 'f', -1, 64)
				}
			}
			df, tf := s.settings.String("date_format"), s.settings.String("time_format")
			now := time.Now().In(loc)
			d.DateCustom, d.TimeCustom = true, true
			site := s.siteLocale()
			d.DateNow, d.TimeNow = s.localeDate(site, now, df), s.localeDate(site, now, tf)
			for _, f := range []string{s.usualFormat(site, "F j, Y"), "Y-m-d", "m/d/Y", "d/m/Y"} { // the first as the site's language writes dates
				if slices.ContainsFunc(d.DateFormats, func(o choice) bool { return o.Value == f }) {
					continue
				}
				d.DateFormats = append(d.DateFormats, choice{Value: f, Label: s.localeDate(site, now, f), Checked: f == df})
				if f == df {
					d.DateCustom = false
				}
			}
			for _, f := range []string{s.usualFormat(site, "g:i a"), "g:i A", "H:i"} {
				if slices.ContainsFunc(d.TimeFormats, func(o choice) bool { return o.Value == f }) {
					continue
				}
				d.TimeFormats = append(d.TimeFormats, choice{Value: f, Label: s.localeDate(site, now, f), Checked: f == tf})
				if f == tf {
					d.TimeCustom = false
				}
			}
			d.LangInstalled, d.LangAvailable = s.languageChoices(s.settings.String("WPLANG"), false)
			d.LangError = c.Query("lang-error") != ""
			d.Weekdays = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
			for _, r := range [][2]string{{"subscriber", "Subscriber"}, {"contributor", "Contributor"}, {"author", "Author"}, {"editor", "Editor"}, {"administrator", "Administrator"}} {
				d.Roles = append(d.Roles, choice{Value: r[0], Label: r[1], Checked: r[0] == s.settings.String("default_role")})
			}
			if ne := s.settings.String("new_admin_email"); ne != "" && ne != s.settings.String("admin_email") {
				d.PendingAdminEmail = ne
				d.DismissURL = "/wp-admin/options?dismiss=new_admin_email&_wpnonce=" + s.nonce(c, "dismiss-1-new_admin_email")
			}
			if l := s.pllCurrent(c); l != nil && !l.IsDefault {
				d.PllLang = l.Name
			}
		case "writing":
			d.Categories, _ = s.store.HierarchicalTerms(ctx, "category", false)
			d.Formats = []string{"0", "aside", "chat", "gallery", "link", "image", "quote", "status", "video", "audio"}
		case "reading":
			d.Pages, _, _ = s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"page"}, Statuses: []string{"publish"}, OrderBy: "title", Order: "asc", PerPage: -1})
		case "discussion":
			for i := 2; i <= 10; i++ {
				d.Depths = append(d.Depths, i)
			}
		case "permalink":
			cur := s.settings.String("permalink_structure")
			sample := &store.Post{ID: 123, Type: "post", Slug: "sample-post", Status: "publish", PublishedAt: &d.Now}
			lb := s.links(ctx)
			d.PermCustom = true
			for _, p := range [][2]string{
				{"", "Plain"},
				{"/%year%/%monthnum%/%day%/%postname%/", "Day and name"},
				{"/%year%/%monthnum%/%postname%/", "Month and name"},
				{"/archives/%post_id%", "Numeric"},
				{"/%postname%/", "Post name"},
			} {
				lb.Structure = p[0]
				d.Permalinks = append(d.Permalinks, choice{Value: p[0], Label: p[1], Example: lb.Permalink(sample), Checked: p[0] == cur})
				if p[0] == cur {
					d.PermCustom = false
				}
			}
		}
		title := optionTitles[page]
		s.adminPage(c, "options-"+page, title, "options-"+page+"-php", "admin/options", d)
	}
}

// optionsSave is options.php: validates the nonce, writes only whitelisted keys and redirects back.
func (s *Server) optionsSave(c *gin.Context) {
	if !currentUser(c).Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to manage options for this site.")
		return
	}
	page := c.PostForm("option_page")
	if strings.HasPrefix(page, pluginSettingsSlug) {
		s.pluginSettingsSave(c, page) // plugin settings page (plugins_host.go)
		return
	}
	keys, ok := optionPages[page]
	if !ok {
		c.String(http.StatusBadRequest, "Error: The options page was not found in the allowed options list.")
		return
	}
	if !s.checkNonce(c, page+"-options") {
		s.denyNonce(c)
		return
	}
	defer s.asAudit(c, asEvent{Event: "settings_updated", Severity: "notice", Object: page, Message: "Settings › " + strings.ToUpper(page[:1]) + page[1:] + " saved."})
	values := map[string]any{}
	for _, k := range keys {
		raw, present := c.GetPostForm(k)
		def := settings.Defaults[k]
		switch def.(type) {
		case bool:
			values[k] = present && raw != "" && raw != "0"
		case int:
			if !present {
				continue
			}
			n, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil {
				continue
			}
			if n < 0 {
				n = 0
			}
			values[k] = n
		case float64:
			if !present {
				continue
			}
			f, _ := strconv.ParseFloat(raw, 64)
			values[k] = f
		default:
			if !present {
				continue
			}
			values[k] = strings.TrimSpace(raw)
		}
	}

	langFailed := false
	switch page {
	case "general":
		// "Custom" radio buttons carry their value in a separate text field.
		if c.PostForm("date_format") == "\\c\\u\\s\\t\\o\\m" {
			values["date_format"] = strings.TrimSpace(c.PostForm("date_format_custom"))
		}
		if c.PostForm("time_format") == "\\c\\u\\s\\t\\o\\m" {
			values["time_format"] = strings.TrimSpace(c.PostForm("time_format_custom"))
		}
		// A manual UTC offset is stored as gmt_offset with an empty timezone_string.
		if tz := c.PostForm("timezone_string"); strings.HasPrefix(tz, "UTC") {
			off, _ := strconv.ParseFloat(strings.TrimPrefix(strings.TrimPrefix(tz, "UTC"), "+"), 64)
			values["timezone_string"] = ""
			values["gmt_offset"] = off
		} else if _, err := time.LoadLocation(tz); err != nil {
			delete(values, "timezone_string")
		}
		for _, k := range []string{"siteurl", "home"} {
			if v, ok := values[k].(string); ok {
				u, err := url.Parse(v)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					delete(values, k)
					continue
				}
				values[k] = strings.TrimRight(v, "/")
			}
		}
		// update_option_new_admin_email(): the address changes once the link in the e-mail is followed.
		if v, ok := values["new_admin_email"].(string); ok {
			delete(values, "new_admin_email")
			if validEmail(v) && v != s.settings.String("admin_email") {
				s.sendNewAdminEmail(c, v)
			}
		}
		// Site Language: an unknown locale is ignored, a new one downloads its language pack first.
		if v, ok := values["WPLANG"].(string); ok {
			if v == "en_US" {
				v = ""
			}
			values["WPLANG"] = v
			if !validLanguage(v) {
				delete(values, "WPLANG")
			} else if err := s.installLanguage(c.Request.Context(), v); err != nil {
				slog.Warn("site language", "locale", v, "err", err)
				delete(values, "WPLANG")
				langFailed = true
			}
		}
		if v, ok := values["default_role"].(string); ok && v == "administrator" {
			// WordPress allows it but warns; keep the choice. Open registration never hands it out
			// (publicSignupRole falls back to subscriber), so it only applies to accounts an admin adds.
			values["default_role"] = v
		}
	case "media":
		if v, ok := values["image_output_format"].(string); ok && v != "" && v != "webp" && v != "webp-all" {
			delete(values, "image_output_format")
		}
	case "discussion":
		for _, k := range []string{"default_ping_status", "default_comment_status"} {
			values[k] = map[bool]string{true: "open", false: "closed"}[c.PostForm(k) == "open"]
		}
	case "reading":
		if values["show_on_front"] != "page" {
			values["show_on_front"] = "posts"
		}
		if v, ok := values["posts_per_page"].(int); ok && v < 1 {
			values["posts_per_page"] = 1
		}
		// The checkbox means "discourage", so blog_public is its inverse.
		values["blog_public"] = c.PostForm("blog_public") != "0"
	case "writing":
		if v, ok := values["default_post_format"].(string); ok && v != "0" && store.CanonicalPostFormat(v) != v {
			values["default_post_format"] = "0"
		}
	case "permalink":
		sel := c.PostForm("selection")
		if sel == "custom" {
			sel = strings.TrimSpace(c.PostForm("permalink_structure"))
		}
		if sel != "" {
			if !strings.HasPrefix(sel, "/") {
				sel = "/" + sel
			}
			if !strings.Contains(sel, "%") {
				sel = ""
			}
		}
		values["permalink_structure"] = sel
		values["category_base"] = strings.Trim(c.PostForm("category_base"), "/ ")
		values["tag_base"] = strings.Trim(c.PostForm("tag_base"), "/ ")
		rememberTermBases(s.settings, values)
	}

	if err := s.settings.Set(c, values); err != nil {
		c.String(http.StatusInternalServerError, internalError(c, err))
		return
	}
	s.purgeAll(c)
	if _, ok := values["WPLANG"]; ok {
		s.syncSearchStemAsync() // the search stemmer follows the site language
		if s.acfgoOn() {
			s.acfgoRegisterTypes(c) // and so do the generated labels of custom types
		}
	}
	target := "/wp-admin/options-" + page + "?settings-updated=true"
	if langFailed {
		target += "&lang-error=1"
	}
	c.Redirect(http.StatusFound, target)
}

// sendNewAdminEmail is update_option_new_admin_email(): stores adminhash + new_admin_email and mails the
// confirmation link to the new address.
func (s *Server) sendNewAdminEmail(c *gin.Context, email string) {
	sum := sha256.Sum256([]byte(email + itoa64(time.Now().UnixNano()) + auth.RandomToken(8)))
	hash := hex.EncodeToString(sum[:16])
	_ = s.settings.Set(c, map[string]any{"adminhash": map[string]any{"hash": hash, "newemail": email}, "new_admin_email": email})
	site := s.settings.String("blogname")
	body := "Howdy ###USERNAME###,\n\nSomeone with administrator capabilities recently requested to have the\nadministration email address changed on this site:\n###SITEURL###\n\n" +
		"To confirm this change, please click on the following link:\n###ADMIN_URL###\n\n" +
		"You can safely ignore and delete this email if you do not want to\ntake this action.\n\n" +
		"This email has been sent to ###EMAIL###\n\nRegards,\nAll at ###SITENAME###\n###SITEURL###"
	t := s.mailTextFor(currentUser(c)) // the person who asked for the change reads it
	body = t.Fill(body, "###USERNAME###", currentUser(c).Login, "###ADMIN_URL###", s.configuredLinks(c).HomeURL("/wp-admin/options?adminhash="+hash),
		"###EMAIL###", email, "###SITENAME###", site, "###SITEURL###", s.links(c).HomeURL("/")) + "\n"
	s.sendMail(c, mail.Message{Kind: "admin_email_change", To: []string{email}, Subject: t.F("[%s] New Admin Email Address", site), Body: body})
}

// optionsConfirm is options.php's GET side: ?adminhash= confirms the pending admin e-mail, ?dismiss=new_admin_email cancels it.
func (s *Server) optionsConfirm(c *gin.Context) {
	if !currentUser(c).Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to manage options for this site.")
		return
	}
	if hash := c.Query("adminhash"); hash != "" {
		rec, _ := s.settings.Get("adminhash").(map[string]any)
		want, _ := rec["hash"].(string)
		ne, _ := rec["newemail"].(string)
		target := "/wp-admin/options-general?updated=false"
		if want != "" && ne != "" && subtle.ConstantTimeCompare([]byte(want), []byte(hash)) == 1 {
			_ = s.settings.Set(c, map[string]any{"admin_email": ne, "adminhash": nil, "new_admin_email": ""})
			target = "/wp-admin/options-general?updated=true"
		}
		c.Redirect(http.StatusFound, target)
		return
	}
	if c.Query("dismiss") == "new_admin_email" {
		if !s.checkNonce(c, "dismiss-1-new_admin_email") {
			s.denyNonce(c)
			return
		}
		_ = s.settings.Set(c, map[string]any{"adminhash": nil, "new_admin_email": ""})
		c.Redirect(http.StatusFound, "/wp-admin/options-general?updated=true")
		return
	}
	c.Redirect(http.StatusFound, "/wp-admin/options-general")
}
