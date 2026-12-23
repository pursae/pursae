package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
)

// Links of an imported theme that lead to a page the site does not have: a theme imported without all of its
// pages keeps the buttons that go to the missing ones. The result of the import names them with a way to
// the editor (wbRESTThemeFinish).

// wbDeadLinks are the dead links of one page or template.
type wbDeadLinks struct {
	Title string   `json:"title"`
	Edit  string   `json:"edit"`
	Links []string `json:"links"`
}

// wbDeadLinksMax bounds how many addresses one import checks.
const wbDeadLinksMax = 80

type wbLinkProbeKey struct{}

// wbLinkProbe reports whether r is the site asking itself whether an address exists (wbPathMissing): no
// visitor, so nothing is counted and the "redirect all 404s" fallback does not hide the answer.
func wbLinkProbe(r *http.Request) bool {
	return r.Context().Value(wbLinkProbeKey{}) != nil
}

// wbPathMissing asks the site for uri as a visitor and reports whether the answer is "page not found".
func (s *Server) wbPathMissing(c *gin.Context, uri string) bool {
	if s.engine == nil {
		return false
	}
	req := httptest.NewRequest(http.MethodGet, uri, nil)
	req = req.WithContext(context.WithValue(context.WithoutCancel(c.Request.Context()), wbLinkProbeKey{}, true))
	req.Host, req.TLS, req.RemoteAddr = c.Request.Host, c.Request.TLS, c.Request.RemoteAddr
	req.Header.Set("User-Agent", "Pursae link check")
	rec := httptest.NewRecorder()
	s.engine.ServeHTTP(rec, req)
	return rec.Code == http.StatusNotFound
}

// wbDeadLinks checks the links of the published docs ids that stay on this site.
func (s *Server) wbDeadLinks(c *gin.Context, ids []int64) []wbDeadLinks {
	home, err := url.Parse(s.links(c).HomeURL("/"))
	if err != nil {
		return nil
	}
	missing := map[string]bool{} // address → page not found
	out := []wbDeadLinks{}
	for _, id := range ids {
		d, err := s.store.WebBuilder().Doc(c, id)
		if err != nil {
			continue
		}
		var dead []string
		seen := map[string]bool{}
		for _, uri := range wbOwnLinks(d.HTML, home) {
			if seen[uri] {
				continue
			}
			seen[uri] = true
			gone, known := missing[uri]
			if !known {
				if len(missing) >= wbDeadLinksMax {
					continue
				}
				gone = s.wbPathMissing(c, uri)
				missing[uri] = gone
			}
			if gone {
				dead = append(dead, uri)
			}
		}
		if len(dead) == 0 {
			continue
		}
		p, err := s.store.GetPost(c, id)
		if err != nil {
			continue
		}
		out = append(out, wbDeadLinks{Title: p.Title, Edit: wbEditURL(id), Links: dead})
	}
	return out
}

// wbOwnLinks are the paths (with their query) the links of a snapshot name on the site at home, as
// written and in order; not its admin screens, files and anchors.
func wbOwnLinks(src string, home *url.URL) []string {
	var out []string
	z := html.NewTokenizer(strings.NewReader(src))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data != "a" && t.Data != "area" {
				continue
			}
			for _, a := range t.Attr {
				if a.Key != "href" {
					continue
				}
				u, err := url.Parse(strings.TrimSpace(a.Val))
				if err != nil || u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" || u.Host != "" && !strings.EqualFold(u.Host, home.Host) ||
					!strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "/wp-admin") || strings.HasPrefix(u.Path, "/wp-content/") {
					continue
				}
				out = append(out, u.RequestURI())
			}
		}
	}
}
