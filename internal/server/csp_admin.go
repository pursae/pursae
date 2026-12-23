package server

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Settings › Script Security (options-security): the script Content-Security-Policy. The site owner picks
// the mode (csp_mode), whether scripts that administrators stored get the nonce
// (csp_admin_scripts, csp_trusted.go), and reads the violations browsers reported (csp_report.go).

type cspSettingsView struct {
	Nonce        string
	Mode         string
	AdminScripts bool
	SecurityOn   bool // Pursae Security is on: the screen points to it for sign-in protection
	AdsAnalytics bool // csp_ads_analytics (stored value; it applies under Enforce only)
	Reports      []cspViolation
	Dropped      int
	ReportPath   string
	Extra        []cspExtraRow
}

// cspExtraRow is one directive of the "Allowed external sources" table.
type cspExtraRow struct {
	Directive, Help, Text string
	Errors                []string
}

var cspExtraRowHelp = map[string]string{
	"connect-src": "Hosts that scripts on your pages may request data from (fetch, XMLHttpRequest, WebSocket), e.g. https://api.github.com.",
	"font-src":    "Hosts your pages may load web fonts from, e.g. https://fonts.gstatic.com.",
	"style-src":   "Hosts your pages may load stylesheets from, e.g. https://fonts.googleapis.com.",
}

// cspExtraRows builds the table from the stored sources, or from the submitted text and its errors.
func cspExtraRows(src map[string][]string, text map[string]string, issues []cspExtraIssue) []cspExtraRow {
	rows := make([]cspExtraRow, 0, len(cspExtraDirectives))
	for _, d := range cspExtraDirectives {
		r := cspExtraRow{Directive: d, Help: cspExtraRowHelp[d], Text: strings.Join(src[d], "\n")}
		if t, ok := text[d]; ok {
			r.Text = t
		}
		for _, is := range issues {
			if is.Directive == d {
				if is.Source != "" {
					r.Errors = append(r.Errors, is.Source+": "+is.Reason)
				} else {
					r.Errors = append(r.Errors, is.Reason)
				}
			}
		}
		rows = append(rows, r)
	}
	return rows
}

func (s *Server) optionsSecurity(c *gin.Context) {
	if !currentUser(c).Can("manage_options", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to manage options for this site.")
		return
	}
	if c.Request.Method == http.MethodPost {
		if !s.checkNonce(c, "pursae-security") {
			s.denyNonce(c)
			return
		}
		if c.PostForm("clear_reports") != "" {
			cspReportLog.clear()
			c.Redirect(http.StatusFound, "/wp-admin/options-security?cleared=true")
			return
		}
		mode := c.PostForm("csp_mode")
		switch mode {
		case cspModeReport, cspModeEnforce, cspModeOff:
		default:
			c.Redirect(http.StatusFound, "/wp-admin/options-security?error=invalid")
			return
		}
		admin := false
		if vals := c.Request.PostForm["csp_admin_scripts"]; len(vals) > 0 { // hidden 0, then the checkbox's 1
			admin = vals[len(vals)-1] == "1"
		}
		// Allowed external sources: one origin per line and directive. An invalid line saves nothing
		// and shows the form again with the error beside its field.
		text, update := map[string]string{}, map[string][]string{}
		for _, d := range cspExtraDirectives {
			if v, ok := c.GetPostForm("csp_extra_" + d); ok {
				text[d] = v
				update[d] = strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '\r' })
				if update[d] == nil {
					update[d] = []string{}
				}
			}
		}
		if _, issues := cspNormalizeExtra(update); len(issues) > 0 {
			v := s.cspSecurityView(c)
			v.Mode, v.AdminScripts = mode, admin
			if vals := c.Request.PostForm[cspAdsOption]; len(vals) > 0 {
				v.AdsAnalytics = vals[len(vals)-1] == "1"
			}
			v.Extra = cspExtraRows(nil, text, issues)
			s.adminPage(c, "options-security", "Script Security (Advanced)", "options-security-php", "admin/options-security", v,
				notice{Type: "error", Message: "The settings were not saved: check the allowed external sources below.", Dismissible: true})
			return
		}
		// The ad and analytics allowance is chosen with Enforce only: under the other modes the old
		// policy applies, which blocks those scripts anyway, and the box is saved off.
		ads := false
		if vals := c.Request.PostForm[cspAdsOption]; len(vals) > 0 && mode == cspModeEnforce {
			ads = vals[len(vals)-1] == "1"
		}
		before := s.cspPolicyState()
		if err := s.settings.Set(c.Request.Context(), map[string]any{"csp_mode": mode, "csp_admin_scripts": admin, cspAdsOption: ads}); err != nil {
			c.Redirect(http.StatusFound, "/wp-admin/options-security?error=save")
			return
		}
		s.cspLogPolicyChange(c, currentUser(c), "Settings › Script Security", before)
		if len(update) > 0 {
			if _, _, err := s.cspSaveExtra(c, currentUser(c), "Settings › Script Security", update); err != nil {
				c.Redirect(http.StatusFound, "/wp-admin/options-security?error=save")
				return
			}
		}
		// Page-cache entries remember the policy they were stored under (cspCacheState): no purge.
		c.Redirect(http.StatusFound, "/wp-admin/options-security?settings-updated=true")
		return
	}
	v := s.cspSecurityView(c)
	var notices []notice
	switch {
	case c.Query("settings-updated") == "true":
		notices = append(notices, notice{Type: "success", Message: "Settings saved.", Dismissible: true})
	case c.Query("cleared") == "true":
		notices = append(notices, notice{Type: "success", Message: "The reports were cleared.", Dismissible: true})
	case c.Query("error") != "":
		notices = append(notices, notice{Type: "error", Message: "The settings could not be saved.", Dismissible: true})
	}
	s.adminPage(c, "options-security", "Script Security (Advanced)", "options-security-php", "admin/options-security", v, notices...)
}

// cspPolicyState is the policy settings in effect, for the change log (cspLogPolicyChange).
func (s *Server) cspPolicyState() map[string]string {
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	return map[string]string{"mode": s.cspMode(), "admin-scripts": onOff(s.cspTrustOn()), "ads-analytics": onOff(s.cspAdsOn())}
}

// cspLogPolicyChange writes a change of the policy settings (mode, administrator scripts, the ad and
// analytics allowance) to the server log and, with Pursae Security on, to the activity log, like a
// change of the allowed external sources (cspSaveExtra).
func (s *Server) cspLogPolicyChange(c *gin.Context, u *store.User, via string, before map[string]string) {
	after := s.cspPolicyState()
	var parts []string
	for _, k := range []string{"mode", "admin-scripts", "ads-analytics"} {
		if before[k] != after[k] {
			parts = append(parts, k+": "+before[k]+" → "+after[k])
		}
	}
	if len(parts) == 0 {
		return
	}
	diff := strings.Join(parts, "; ")
	login := ""
	if u != nil {
		login = u.Login
	}
	slog.Info("csp: policy settings changed", "user", login, "via", via, "change", diff)
	s.asAudit(c, asEvent{Event: "csp_policy_changed", Severity: "notice", User: u, Object: via, Message: diff})
}

func (s *Server) cspSecurityView(c *gin.Context) cspSettingsView {
	v := cspSettingsView{SecurityOn: s.adminsecOn(), Nonce: s.nonce(c, "pursae-security"), Mode: s.cspMode(), AdminScripts: s.cspTrustOn(), ReportPath: cspReportPath,
		AdsAnalytics: s.settings.Bool(cspAdsOption),
		Extra:        cspExtraRows(s.cspExtraSources(), nil, nil)}
	v.Reports, v.Dropped = cspReportLog.list()
	return v
}
