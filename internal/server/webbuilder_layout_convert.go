package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"reflect"
	"slices"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Site layout migration (Theme Builder › "Make a site layout"): the site-wide header and footer
// templates become one site layout (webbuilder.TemplateLayout): the header's sections, the page's
// slot, the footer's sections, with the header's display conditions and priority. The new layout
// is published, then the header and footer are disabled (draft): nothing is deleted, and enabling
// them again (and disabling the layout) brings the old pair back.

// wbLayoutConvertNonce guards the action link.
const wbLayoutConvertNonce = "wb-make-layout"

var (
	errWBLayoutNoPair     = errors.New("no site-wide header and footer")
	errWBLayoutHasLayout  = errors.New("a site layout is already published")
	errWBLayoutTranslated = errors.New("the header or footer has translations")
	errWBLayoutStripped   = errors.New("part of the design would be lost")
	// errWBLayoutMismatch: one layout has one set of display conditions, one priority and one site
	// look; a footer shown elsewhere than the header, or drawn with its own colours and fonts, would
	// silently change.
	errWBLayoutMismatch = errors.New("the header and footer differ in where they show or in their site look")
)

// wbLayoutPairMatches reports whether the header and footer can become one layout without a
// visible change: the same display conditions and priority, and the same site settings.
func wbLayoutPairMatches(hdr, ftr *store.WBTemplate, hdoc, fdoc json.RawMessage) bool {
	if hdr.Priority != ftr.Priority {
		return false
	}
	a, b := slices.Clone(hdr.Conditions), slices.Clone(ftr.Conditions)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		return false
	}
	var h, f struct {
		Site map[string]any `json:"site"`
	}
	if json.Unmarshal(hdoc, &h) != nil || json.Unmarshal(fdoc, &f) != nil {
		return false
	}
	return len(f.Site) == 0 || reflect.DeepEqual(h.Site, f.Site)
}

// wbLayoutPair is the published site-wide header and footer a layout would replace: the
// header and the footer with include/general and the highest priority (the newest on a tie). nil
// when either is missing, or when a site layout is already published.
func (s *Server) wbLayoutPair(ctx context.Context) (hdr, ftr *store.WBTemplate, err error) {
	wb := s.store.WebBuilder()
	pub := []string{webbuilder.StatusPublish}
	if ls, err := wb.Templates(ctx, store.WBTemplateFilter{Type: webbuilder.TemplateLayout, Statuses: pub, Limit: 1}); err != nil {
		return nil, nil, err
	} else if len(ls) > 0 {
		return nil, nil, errWBLayoutHasLayout
	}
	pick := func(typ webbuilder.TemplateType) (*store.WBTemplate, error) {
		ts, err := wb.Templates(ctx, store.WBTemplateFilter{Type: typ, Statuses: pub})
		if err != nil {
			return nil, err
		}
		var best *store.WBTemplate
		for _, t := range ts { // newest first: a later one wins only with a higher priority
			if slices.Contains(t.Conditions, "include/general") && (best == nil || t.Priority > best.Priority) {
				best = t
			}
		}
		return best, nil
	}
	if hdr, err = pick(webbuilder.TemplateHeader); err != nil {
		return nil, nil, err
	}
	if ftr, err = pick(webbuilder.TemplateFooter); err != nil {
		return nil, nil, err
	}
	if hdr == nil || ftr == nil {
		return nil, nil, errWBLayoutNoPair
	}
	return hdr, ftr, nil
}

// wbLayoutDoc joins the header's and the footer's published docs around a slot section. Site
// settings come from the header's doc. A footer section with the id of a header section (one was made as
// a copy of the other) gets a new id: ids are unique in a doc.
func wbLayoutDoc(hdr, ftr json.RawMessage) (json.RawMessage, error) {
	var h, f map[string]any
	if err := json.Unmarshal(hdr, &h); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(ftr, &f); err != nil {
		return nil, err
	}
	hs, _ := h["sections"].([]any)
	fs, _ := f["sections"].([]any)
	secs := make([]any, 0, len(hs)+len(fs)+1)
	secs = append(secs, hs...)
	taken := func(id string) bool { return bytes.Contains(hdr, []byte(id)) || bytes.Contains(ftr, []byte(id)) }
	secs = append(secs, map[string]any{"id": wbNewID("s_", taken), "kind": webbuilder.KindSlot, "name": "Page content", "hidden": false,
		"content": map[string]any{}, "items": []any{}, "style": map[string]any{"palette": "light", "align": "left", "padding": 0, "titleSize": 40, "hideOn": []any{}}})
	secs = append(secs, wbFreshSectionIDs(hs, fs, taken)...)
	h["sections"] = secs
	return json.Marshal(h)
}

// wbFreshSectionIDs returns secs with a new id for every section, nested ones included, whose id used
// also has. Only ids change: the ids of a code section's own markup are the design's.
func wbFreshSectionIDs(used, secs []any, taken func(string) bool) []any {
	ids := map[string]bool{}
	var walk func(v any, f func(sec map[string]any))
	walk = func(v any, f func(sec map[string]any)) {
		switch t := v.(type) {
		case []any:
			for _, x := range t {
				walk(x, f)
			}
		case map[string]any:
			if _, ok := t["kind"].(string); ok {
				f(t)
			}
			if items, ok := t["items"].([]any); ok {
				walk(items, f)
			}
			if sub, ok := t["sub"].(map[string]any); ok {
				walk(sub, f)
			}
		}
	}
	walk(used, func(sec map[string]any) {
		if id, _ := sec["id"].(string); id != "" {
			ids[id] = true
		}
	})
	walk(secs, func(sec map[string]any) {
		if id, _ := sec["id"].(string); ids[id] {
			id = wbNewID("s_", func(n string) bool { return ids[n] || taken(n) })
			sec["id"], ids[id] = id, true
		}
	})
	return secs
}

// wbMakeLayout converts the pair (wbLayoutPair) into a published site layout and disables the
// pair. It returns the layout's id.
func (s *Server) wbMakeLayout(c *gin.Context, u *store.User) (int64, error) {
	ctx := c.Request.Context()
	hdr, ftr, err := s.wbLayoutPair(ctx)
	if err != nil {
		return 0, err
	}
	idx := s.wbTemplateIndex(ctx)
	if idx.group[hdr.ID] != 0 || idx.group[ftr.ID] != 0 {
		return 0, errWBLayoutTranslated
	}
	wb := s.store.WebBuilder()
	hd, err := wb.Doc(ctx, hdr.ID)
	if err != nil {
		return 0, err
	}
	fd, err := wb.Doc(ctx, ftr.ID)
	if err != nil {
		return 0, err
	}
	if !wbLayoutPairMatches(hdr, ftr, hd.Doc, fd.Doc) {
		return 0, errWBLayoutMismatch
	}
	doc, err := wbLayoutDoc(hd.Doc, fd.Doc)
	if err != nil {
		return 0, err
	}
	title := s.__(c, "Site layout")
	t, err := wb.CreateTemplate(ctx, store.NewWBTemplate{Type: webbuilder.TemplateLayout, Title: title, Conditions: hdr.Conditions,
		Priority: hdr.Priority, Starter: webbuilder.StarterLayout, AuthorID: u.ID})
	if err != nil {
		return 0, err
	}
	body := map[string]any{"baseRev": 0, "status": "publish", "doc": doc, "serverRender": true,
		"page": map[string]any{"title": title, "slug": "", "description": "", "indexable": true}}
	var res webbuilder.PublishResponse
	err = s.wbInternalREST(c, http.MethodPost, "/web-builder/v2/documents/"+itoa64(t.ID)+"/publish", body, &res)
	if err == nil && len(res.Stripped) > 0 {
		err = errWBLayoutStripped // a code or html section the user may not write: keep the pair
	}
	if err == nil {
		if d, derr := wb.Doc(ctx, t.ID); derr != nil {
			err = derr
		} else if _, _, ok := webbuilder.SplitLayout(d.HTML); !ok {
			err = errors.New("the layout's regions could not be told apart") // the footer would print above the page
		}
	}
	if err != nil {
		if p, gerr := s.store.GetPost(ctx, t.ID); gerr == nil {
			if _, _, derr := s.wbApplyTemplateAction(c, u, p, "delete"); derr != nil {
				if _, _, derr = s.wbApplyTemplateAction(c, u, p, "trash"); derr != nil {
					log.Printf("web builder: make layout: remove %d: %v", t.ID, derr)
				}
			}
		}
		return 0, err
	}
	for _, old := range []*store.WBTemplate{hdr, ftr} {
		p, err := s.store.GetPost(ctx, old.ID)
		if err != nil {
			return t.ID, err
		}
		if _, _, err := s.wbApplyTemplateAction(c, u, p, "disable"); err != nil {
			return t.ID, err
		}
	}
	s.wbTemplatesChanged(ctx)
	return t.ID, nil
}

// wbMakeLayoutAdmin is Theme Builder's …&action=make-layout&_wpnonce=… link.
func (s *Server) wbMakeLayoutAdmin(c *gin.Context) {
	if !s.checkNonce(c, wbLayoutConvertNonce) {
		s.denyNonce(c)
		return
	}
	id, err := s.wbMakeLayout(c, currentUser(c))
	if err != nil {
		key := "layout"
		switch {
		case errors.Is(err, errWBLayoutTranslated):
			key = "layout-translated"
		case errors.Is(err, errWBLayoutStripped):
			key = "layout-stripped"
		case errors.Is(err, errWBLayoutMismatch):
			key = "layout-mismatch"
		case errors.Is(err, errWBLayoutNoPair), errors.Is(err, errWBLayoutHasLayout):
		default:
			log.Printf("web builder: make layout: %v", err)
		}
		s.wbTBRedirect(c, false, url.Values{"wb_error": {key}})
		return
	}
	s.wbTBRedirect(c, false, url.Values{"layout_made": {itoa64(id)}})
}
