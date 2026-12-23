package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// A link to "#wb-popup-<id>" opens a published popup: the page that has the link prints the popup even
// when its display conditions name other pages, without its own trigger there.
func TestWBPopupLink(t *testing.T) {
	for _, theme := range []string{"", "twentytwentyfive"} {
		t.Run("theme "+theme, func(t *testing.T) {
			srv, base, _ := wbtfStart(t)
			if theme != "" {
				if err := srv.switchTheme(context.Background(), theme); err != nil {
					t.Fatal(err)
				}
			}
			offer := wbtfTemplate(t, srv, webbuilder.TemplatePopup, "Offer", []string{"include/singular/post"}, `<h2>OFFER-MARK</h2>`, "", "", nil)
			draft := wbtfTemplate(t, srv, webbuilder.TemplatePopup, "Draft", []string{"include/singular/post"}, `<h2>DRAFT-MARK</h2>`, "", "", nil)
			if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE posts SET status = 'draft' WHERE id = $1`, draft.ID); err != nil {
				t.Fatal(err)
			}
			header := wbtfTemplate(t, srv, webbuilder.TemplateHeader, "Head", []string{"include/singular/post"}, `<p>HEAD-MARK</p>`, "", "", nil)
			srv.wbTemplatesChanged(t.Context())
			id := itoa64(offer.ID)

			plain := wbtfPost(t, srv, "page", "Plain", "No link here.", 0)
			_, body := wbtfGet(t, base+"/"+plain.Slug+"/")
			wbtfBad(t, "page without the link", body, "OFFER-MARK", "wb-popup-js")

			linked := wbtfPost(t, srv, "page", "Linked", `<p><a href="#wb-popup-`+id+`">Open</a> <a href="#wb-popup-`+id+`">Again</a> <a href="#wb-popup-`+itoa64(draft.ID)+`">Draft</a> <a href="#wb-popup-`+itoa64(header.ID)+`">Head</a> <a href="#wb-popup-999999">Gone</a></p>`, 0)
			code, body := wbtfGet(t, base+"/"+linked.Slug+"/")
			if code != http.StatusOK {
				t.Fatalf("page: %d", code)
			}
			wbtfWant(t, "linked page", body, `data-wb-popup="`+id+`"`, `data-trigger="link"`, "OFFER-MARK", `a[href^="#wb-popup-"]`)
			wbtfBad(t, "linked page", body, "DRAFT-MARK", "HEAD-MARK")
			if n := strings.Count(body, `data-wb-popup="`); n != 1 {
				t.Errorf("popups printed: %d", n)
			}

			// Where its conditions pick the page too, it keeps its own trigger.
			post := wbtfPost(t, srv, "post", "Post", `<a href="#wb-popup-`+id+`">Open</a>`, 0)
			_, body = wbtfGet(t, base+"/"+post.Slug+"/")
			wbtfWant(t, "post", body, `data-wb-popup="`+id+`"`)
			wbtfBad(t, "post", body, `data-trigger="link"`)
			if n := strings.Count(body, `data-wb-popup="`); n != 1 {
				t.Errorf("popups printed on the post: %d", n)
			}

			// The editor's link field lists the published popups only.
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, base+"/", nil)
			got := srv.wbPopupChoices(c)
			if len(got) != 1 || got[0].ID != offer.ID || got[0].Title != "Offer" {
				t.Errorf("choices: %+v", got)
			}
		})
	}
}
