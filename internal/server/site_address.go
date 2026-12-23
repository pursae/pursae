package server

import (
	"context"
	"html/template"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// PURSAE_SITE_URL is written to the siteurl and home options once, by the installer. A site that gets its domain
// later (install.sh --domain, a new environment) keeps the old address in them: pages follow the request, but
// e-mails, feeds and scheduled work use the stored one. The start log, the admin and Site Health say so.

const (
	siteAddressNoticeFmt = "The address of this site is %1$s, but PURSAE_SITE_URL on the server says %2$s. E-mails, feeds and sitemaps use the first one. Correct the address under Settings › General, or PURSAE_SITE_URL on the server."
	siteAddressLabel     = "The site's address differs from PURSAE_SITE_URL"
)

// SiteAddress is the address the site uses: the stored one, before the installation the configured one.
func (s *Server) SiteAddress() string { return bmgrSiteURL(s) }

// SiteAddressMismatch is the stored address (siteurl or home) that differs from PURSAE_SITE_URL, or "". A
// local PURSAE_SITE_URL beside a public address is the default of a compose file, not a wish.
func (s *Server) SiteAddressMismatch() string {
	if s.cfg.SiteURLFromRequest || !s.settings.Installed() {
		return ""
	}
	want := normalAddress(s.cfg.SiteURL)
	for _, key := range []string{"siteurl", "home"} {
		have := normalAddress(s.settings.String(key))
		if have == "" || have == want {
			continue
		}
		if localAddress(want) && !localAddress(have) {
			continue
		}
		return strings.TrimRight(s.settings.String(key), "/")
	}
	return ""
}

func normalAddress(raw string) string {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil {
		return raw
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return u.String()
}

func localAddress(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost")
}

func (s *Server) siteAddressText(have string) string {
	return strings.NewReplacer("%1$s", have, "%2$s", s.cfg.SiteURL).Replace(siteAddressNoticeFmt)
}

func (s *Server) siteAddressNotices(c *gin.Context) []notice {
	have := s.SiteAddressMismatch()
	if u := currentUser(c); have == "" || u == nil || !u.Can("manage_options", nil) {
		return nil
	}
	return []notice{{Type: "warning", Message: template.HTML(template.HTMLEscapeString(s.siteAddressText(have)))}} //nolint:gosec // escaped
}

func (s *Server) siteAddressHealthTests(context.Context) []healthTest {
	have := s.SiteAddressMismatch()
	if have == "" {
		return nil
	}
	return []healthTest{{Label: siteAddressLabel, Status: "recommended", Badge: "Performance", Description: s.siteAddressText(have),
		Action: `<a href="/wp-admin/options-general">General Settings</a>`}}
}
