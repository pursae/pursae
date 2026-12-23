package server

import (
	"encoding/json"
	"html"
	"log"
	"maps"
	"net/http/httptest"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// wbDraftDoc is u's autosave d of post p as the doc a publish by u would store now, drawn on the server for
// u's own preview; nothing is stored. row is the published doc (nil for none). nil when the draft is not
// valid or this build cannot draw it.
func (s *Server) wbDraftDoc(c *gin.Context, p *store.Post, u *store.User, d *store.WebBuilderDraft, row *store.WebBuilderDoc) *store.WebBuilderDoc {
	// The steps of a publish answer the request themselves when they refuse a page: here that answer is
	// thrown away and the preview falls back.
	rc, _ := gin.CreateTestContext(httptest.NewRecorder())
	rc.Request, rc.Keys = c.Request, maps.Clone(c.Keys)
	res, ok := wbParseDoc(rc, wbDropDraftKeys(d.Doc), u, s.wbStoredDocs(rc, p.ID, u, row)...)
	if !ok {
		return nil
	}
	rr, err := s.wbServerRender(rc, p, res)
	if err != nil {
		log.Printf("web builder: draft preview %d: %v", p.ID, err) //nolint:gosec // G706: a post id and a renderer error
		return nil
	}
	snap, ok := s.wbSanitizeRender(rc, p, &wbPublishBody{Render: *rr}, true, nil) // drawn from the parsed doc
	if !ok {
		return nil
	}
	unfiltered := wbUnfiltered(rc, u)
	if (unfiltered || res.Kept) && webbuilder.HasCode(res.JSON) {
		list, only := webbuilder.CodeSections(res.JSON)
		s.wbLocalBreakpoints(list)
		snap.html = webbuilder.FillCodeWith(snap.html, list, only, webbuilder.CodeFillOptions{
			FormActionPrefix: s.links(c).HomeURL("/wp-json/" + webbuilder.RESTNamespace + "/forms/" + itoa64(p.ID) + "/")})
	}
	fonts, _ := json.Marshal(webbuilder.DocFonts(&res.Doc))
	_, page := wbPage(d.Page)
	return &store.WebBuilderDoc{PostID: p.ID, Doc: res.JSON, Page: page, HTML: snap.html, CSS: snap.css, Fonts: fonts, Features: snap.features,
		Renderer: rr.Renderer, Rev: -int(u.ID), // no published revision: the caches keyed by it and UpdatedAt keep the two apart
		SnapshotUser: u.ID, SnapshotUnfiltered: unfiltered, CreatedAt: d.UpdatedAt, UpdatedAt: d.UpdatedAt, Draft: true}
}

// wbDraftHint is the content of a preview of a page that was made in the builder, was never published and
// cannot be shown: instead of an empty page, a line with the way to the editor. false for every other page.
func (s *Server) wbDraftHint(c *gin.Context, q *siteQuery, p *store.Post) (string, bool) {
	u := currentUser(c)
	if q == nil || !q.Preview || u == nil || !s.wbFrontOn() || !u.Can("edit_post", p) || p.Content != "" || s.passwordRequired(c, p) {
		return "", false
	}
	if drafts, err := s.store.WebBuilder().HasDraft(c, p.ID); err != nil || !drafts {
		return "", false
	}
	return `<p class="wb-preview-hint">` + html.EscapeString(s.__(c, "This page is a draft in Pursae Web Builder and has not been published yet, so there is nothing to show here.")) +
		` <a href="` + html.EscapeString(wbEditURL(p.ID)) + `">` + html.EscapeString(s.__(c, "Open it in the editor")) + `</a></p>`, true
}
