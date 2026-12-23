package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Global classes of the Pursae Web Builder (contract §8.1 "Global classes", webbuilder/classes.go):
// the site's named style sets, kept in one option. Builder sections name them per element (cls),
// renderStatic prints data-wb-cls, and a page whose markup uses one gets <style id="wb-classes">
// with every class, so a class edit shows on every page at once. The editor reads them from
// Boot.site.classes and saves them with PUT web-builder/v2/classes (edit_theme_options).

const wbClassesOption = "web_builder_classes"

// wbSiteClasses is the stored classes (validated on write); nil when there are none.
func (s *Server) wbSiteClasses() webbuilder.LocalStyles {
	return webbuilder.ParseClasses(s.settings.String(wbClassesOption))
}

// wbClassesCache: the last option value and its sanitized stylesheet.
var wbClassesCache struct {
	sync.Mutex
	raw, css string
}

// wbClassesCSS is the sanitized stylesheet of the stored classes ("" when none).
func (s *Server) wbClassesCSS() string {
	raw := s.settings.String(wbClassesOption)
	wbClassesCache.Lock()
	defer wbClassesCache.Unlock()
	if raw == wbClassesCache.raw {
		return wbClassesCache.css
	}
	css := webbuilder.ClassesCSS(webbuilder.ParseClasses(raw))
	if out, _, err := webbuilder.SanitizeCSS(css, webbuilder.CSSOptions{}); err == nil {
		css = out
	} else {
		css = ""
	}
	wbClassesCache.raw, wbClassesCache.css = raw, strings.TrimSpace(css)
	return wbClassesCache.css
}

// wbClassesStyle is <style id="wb-classes"> when one of the markups uses a class, else "".
func (s *Server) wbClassesStyle(markups ...string) string {
	used := false
	for _, m := range markups {
		if strings.Contains(m, webbuilder.ClassesAttr+`="`) {
			used = true
			break
		}
	}
	if !used {
		return ""
	}
	css := wbBreakpointCSS(s.wbClassesCSS(), s.wbSiteTokens().Breakpoints)
	if css == "" || strings.Contains(strings.ToLower(css), "</style") {
		return ""
	}
	return "<style id=\"wb-classes\">\n" + css + "\n</style>\n"
}

type wbClassesBody struct {
	Classes webbuilder.LocalStyles `json:"classes"`
	// Base (PUT) is the classes the client started from. With it only the client's own changes are
	// applied to the stored classes, so two open editors do not undo each other's; without it
	// Classes replaces them all.
	Base webbuilder.LocalStyles `json:"base,omitempty"`
}

// wbClassesMu makes a save's read and write of the stored classes one step.
var wbClassesMu sync.Mutex

// wbMergeClasses applies what changed from base to next onto stored.
func wbMergeClasses(stored, base, next webbuilder.LocalStyles) webbuilder.LocalStyles {
	out := maps.Clone(stored)
	if out == nil {
		out = webbuilder.LocalStyles{}
	}
	for id, e := range next {
		if old, ok := base[id]; !ok || !reflect.DeepEqual(old, e) {
			out[id] = e
		}
	}
	for id := range base {
		if _, ok := next[id]; !ok {
			delete(out, id)
		}
	}
	return out
}

// wbRESTClasses is GET classes: every editor user may read them (they only style public pages).
func (s *Server) wbRESTClasses(c *gin.Context, _ *restRequest) {
	if wbUser(c, "edit_posts") == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	out := s.wbSiteClasses()
	if out == nil {
		out = webbuilder.LocalStyles{}
	}
	c.JSON(http.StatusOK, wbClassesBody{Classes: out})
}

// wbRESTClassesSave is PUT classes {classes, base}: stores the changes from base to classes, or
// without base replaces every class (edit_theme_options). It answers the stored classes. The classes must pass CheckClasses and their stylesheet the CSS sanitizer unchanged.
func (s *Server) wbRESTClassesSave(c *gin.Context, r *restRequest) {
	u := wbUser(c, "edit_theme_options")
	if u == nil {
		return
	}
	raw, ok := wbBody(c, r, webbuilder.MaxClassesBytes+(64<<10))
	if !ok {
		return
	}
	var in wbClassesBody
	if err := json.Unmarshal(raw, &in); err != nil {
		restErr(c, http.StatusBadRequest, "rest_invalid_json", "classes must be an object of class id → {label, v}.")
		return
	}
	if in.Classes == nil {
		in.Classes = webbuilder.LocalStyles{}
	}
	wbClassesMu.Lock()
	defer wbClassesMu.Unlock()
	if in.Base != nil {
		in.Classes = wbMergeClasses(s.wbSiteClasses(), in.Base, in.Classes)
	}
	if probs := webbuilder.CheckClasses(in.Classes); len(probs) > 0 {
		restErr(c, http.StatusUnprocessableEntity, "wb_bad_classes", "The classes are not valid.", map[string]any{"problems": probs})
		return
	}
	if _, changed, err := webbuilder.SanitizeCSS(webbuilder.ClassesCSS(in.Classes), webbuilder.CSSOptions{}); err != nil || changed {
		restErr(c, http.StatusUnprocessableEntity, "wb_bad_classes", "The classes hold CSS the site does not allow.")
		return
	}
	// Labels as stored: trimmed.
	for id, e := range in.Classes {
		e.Label = strings.TrimSpace(e.Label)
		in.Classes[id] = e
	}
	val := ""
	if len(in.Classes) > 0 {
		b, err := json.Marshal(in.Classes)
		if err != nil {
			restErr(c, http.StatusInternalServerError, "rest_error", "The classes could not be saved.")
			return
		}
		val = string(b)
	}
	if err := s.settings.Set(c, map[string]any{wbClassesOption: val}); err != nil {
		restErr(c, http.StatusInternalServerError, "rest_error", "The classes could not be saved.")
		return
	}
	s.purgeAll(c) // pages printed with the old classes leave the page cache
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, wbClassesBody{Classes: in.Classes})
}

// wbBootClasses fills Boot.site's classes for an editor user.
func (s *Server) wbBootClasses(out *webbuilder.SiteBoot, u *store.User) {
	out.Classes = s.wbSiteClasses()
	out.Tokens = wbTokensView(s.wbLiveTokens())
	out.ClassesEditable = u != nil && u.Can("edit_theme_options", nil)
}
