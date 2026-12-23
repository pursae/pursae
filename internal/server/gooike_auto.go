package server

import (
	"html/template"
	"slices"
	"strconv"
	"strings"
)

// Cookies other built-in plugins set are declared without the owner doing anything: they are in the
// preferences, in [gooike_cookie_table] and in the list Pursae Cookie deletes when consent is withdrawn
// for as long as the plugin that sets them is on. They are not saved; a row the owner declares under
// the same name replaces them.

const (
	gooAttrPurpose    = "Remembers the campaign or website that brought you here, so an order can be credited to it."
	pixelAttrPurpose  = "Remembers the campaign and ad click that brought you here, to measure advertising."
	gooikeSitePurpose = "Set by this site." // what the scanner writes for a cookie it does not know
)

// gooikeAutoCookie is a cookie declared by a plugin.
type gooikeAutoCookie struct {
	gooikeCookieRow
	Plugin string
}

// gooikeAutoCookies lists the cookies of the active plugins that st does not declare.
func (s *Server) gooikeAutoCookies(st *gooikeSettings) []gooikeAutoCookie {
	var out []gooikeAutoCookie
	seen := map[string]bool{}
	add := func(plugin, cat string, ck gooikeCookieRow) {
		if seen[ck.Name] || gooikeDeclared(st, ck.Name) {
			return
		}
		seen[ck.Name], ck.Category = true, cat
		out = append(out, gooikeAutoCookie{ck, plugin})
	}
	if s.gooAttributionOn() {
		add("Pursae Commerce", gooAttrCategory, gooikeCookieRow{Name: gooAttrCookie, Provider: "This site", Purpose: gooAttrPurpose, Duration: "6 months"})
	}
	if !s.pixelOn() {
		return out
	}
	px := s.pixelLoad()
	attr := ""
	for _, def := range px.active() {
		cat := pixelCategory(st, def)
		if attr == "" || cat == "marketing" {
			attr = cat
		}
		for _, ck := range def.Cookies {
			add("Pursae Pixel", cat, ck)
		}
	}
	if attr != "" && px.Attribution {
		add("Pursae Pixel", attr, gooikeCookieRow{Name: "pixelgo_attr", Provider: "This site", Purpose: pixelAttrPurpose, Duration: strconv.Itoa(px.CookieDays) + " days"})
	}
	return out
}

// gooikeDeclare is st with the cookies of the active plugins added, for everything that reads the
// declaration (never save it: the rows would stay after the plugin is gone).
func (s *Server) gooikeDeclare(st gooikeSettings) gooikeSettings {
	st.Cookies = slices.Clone(st.Cookies)
	for _, ck := range s.gooikeAutoCookies(&st) {
		st.Cookies = append(st.Cookies, ck.gooikeCookieRow)
	}
	return st
}

// tagDuplicates names the tracking IDs that both Pursae Pixel and an enabled Pursae Cookie script load:
// every visit would be counted twice. A Tag Manager container is not one, it is printed once
// (pixelGTMShared).
func (s *Server) tagDuplicates() []string {
	if !s.pixelOn() || !s.gooikeOn() {
		return nil
	}
	px, g := s.pixelLoad(), s.gooikeLoad()
	var out []string
	for _, def := range px.active() {
		service := def.Key
		switch service {
		case "gtm":
			continue
		case "bing":
			service = "uet"
		}
		for _, sc := range g.Scripts {
			if !sc.Enabled {
				continue
			}
			for _, id := range px.Platforms[def.Key].IDs {
				if sc.Service == service && strings.EqualFold(sc.ServiceID, id) || sc.Service == "" && strings.Contains(sc.Code, id) {
					if v := def.Name + " (" + id + ")"; !slices.Contains(out, v) {
						out = append(out, v)
					}
				}
			}
		}
	}
	return out
}

// tagDuplicateNotice warns about tagDuplicates on a screen where one of the two can be removed; the
// other one is in plugin, at link.
func tagDuplicateNotice(ids []string, link, plugin string) []notice {
	if len(ids) == 0 {
		return nil
	}
	esc := template.HTMLEscapeString
	return []notice{{Type: "warning", Message: template.HTML(`<strong>Counted twice:</strong> <span translate="no">` + esc(strings.Join(ids, ", ")) +
		`</span><br>The same ID is also active in <a href="` + esc(link) + `" translate="no">` + esc(plugin) + `</a>, so every page view is measured twice. Remove it from one of the two.`)}}
}
