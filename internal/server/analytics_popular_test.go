package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestAnalyticsPopular: the most read posts are closed to visitors until the setting is on, come in
// the order of their views without the numbers, leave out pages, unknown addresses and posts that
// are no longer published, and an administrator sees the views.
func TestAnalyticsPopular(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL
	ctx := context.Background()
	visitor := &http.Client{}
	nonce := restNonce(t, srv, c, base)

	call := func(cl *http.Client, method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+"/wp-json"+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cl == c {
			req.Header.Set("X-WP-Nonce", nonce)
		}
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}
	list := func(cl *http.Client, query string) []map[string]any {
		t.Helper()
		code, body := call(cl, http.MethodGet, "/pursae/v1/analytics/popular"+query, "")
		var out []map[string]any
		if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("popular%s: %d %s", query, code, body)
		}
		return out
	}

	if code, _ := call(visitor, http.MethodGet, "/pursae/v1/analytics/popular", ""); code != http.StatusNotFound {
		t.Errorf("while the plugin is off: %d", code)
	}
	if err := srv.analyticsActivate(ctx); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(visitor, http.MethodGet, "/pursae/v1/analytics/popular", ""); code != http.StatusUnauthorized {
		t.Errorf("a visitor without the setting: %d", code)
	}

	ids := map[string]int64{}
	path := map[string]string{}
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		code, body := call(c, http.MethodPost, "/wp/v2/posts", `{"title":"`+title+`","status":"publish","content":"x"}`)
		var p struct {
			ID   int64  `json:"id"`
			Link string `json:"link"`
		}
		if code != http.StatusCreated || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("create %s: %d %s", title, code, body)
		}
		u, _ := url.Parse(p.Link)
		ids[title], path[title] = p.ID, u.Path
	}
	views := func(p string, n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO analytics_events (visitor, name, path) VALUES ($1, 'pageview', $2)`, i+1, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	views("/", 9)
	views("/no-such-page/", 8)
	views("/sample-page/", 7)
	views(path["Alpha"], 2)
	views(path["Beta"], 3)
	views(strings.TrimSuffix(path["Alpha"], "/"), 2) // the same post at another address: 4 in all
	views(path["Gamma"], 1)

	// The administrator can read it before it is public, with the numbers.
	got := list(c, "?range=7d")
	if len(got) != 3 || int64(got[0]["id"].(float64)) != ids["Alpha"] || got[0]["views"] != float64(4) || int64(got[1]["id"].(float64)) != ids["Beta"] {
		t.Fatalf("administrator: %v", got)
	}

	st := srv.analyticsLoad()
	st.PublicPopular = true
	if err := srv.analyticsSave(ctx, st); err != nil {
		t.Fatal(err)
	}
	got = list(visitor, "?range=7d&limit=2")
	if len(got) != 2 || int64(got[0]["id"].(float64)) != ids["Alpha"] || int64(got[1]["id"].(float64)) != ids["Beta"] {
		t.Fatalf("visitor: %v", got)
	}
	if _, ok := got[0]["views"]; ok {
		t.Error("a visitor sees the number of views")
	}
	if pages := list(visitor, "?type=page"); len(pages) != 1 || !strings.Contains(pages[0]["link"].(string), "/sample-page/") {
		t.Errorf("pages: %v", pages)
	}
	for _, q := range []string{"?limit=0", "?limit=21", "?limit=x", "?type=attachment", "?type=nope"} {
		if code, _ := call(visitor, http.MethodGet, "/pursae/v1/analytics/popular"+q, ""); code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, code)
		}
	}

	// A post taken back is gone at once, although the ranking is kept for some minutes.
	if code, body := call(c, http.MethodPost, "/wp/v2/posts/"+itoa64(ids["Alpha"]), `{"status":"draft"}`); code != http.StatusOK {
		t.Fatalf("draft: %d %s", code, body)
	}
	if got = list(visitor, "?range=7d"); len(got) != 2 || int64(got[0]["id"].(float64)) != ids["Beta"] {
		t.Errorf("after unpublishing: %v", got)
	}
}
