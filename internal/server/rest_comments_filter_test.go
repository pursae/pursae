package server

import (
	"net/http"
	"testing"
)

// The author filters of GET wp/v2/comments need edit_posts in every spelling the query reads
// (author, author[], author_exclude[]), not only the plain query key.
func TestRESTCommentsAuthorFilterSpellings(t *testing.T) {
	base, _, _ := gooSite(t)
	for _, q := range []string{"author=1", "author[]=1", "author_exclude[]=1", "author_email=a@example.com"} {
		resp, err := http.Get(base + "/wp-json/wp/v2/comments?" + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: anonymous request allowed (%d)", q, resp.StatusCode)
		}
	}
}
