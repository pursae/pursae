package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"wpgo/internal/wp"
)

// An import filters only the feed texts it changes: an rss_before/rss_after key left out (or sent
// as null) keeps its stored value byte for byte, and the texts the file does change are filtered by
// KSES for a user without unfiltered_html.
func TestSEOGoImportKeepsOmittedRSS(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	ctx := context.Background()

	const storedBefore = `<b data-x="1">Start</b>`
	const storedAfter = `<script>feedOnly()</script><b>End</b>`
	o := srv.seogoOpts().clone()
	o.RSSBefore, o.RSSAfter = storedBefore, storedAfter
	if err := srv.seogoSave(ctx, o); err != nil {
		t.Fatal(err)
	}

	// A second administrator who is refused unfiltered_html (Users › Capability Overrides).
	limID := asCreateUser(t, srv, "seolimited", "administrator", asStrongPass)
	if err := srv.store.SetUserCapExceptions(ctx, limID, map[string]string{"unfiltered_html": "deny"}); err != nil {
		t.Fatal(err)
	}
	u, err := srv.store.UserByID(ctx, limID)
	if err != nil || u == nil || !u.Can("manage_options", nil) || u.Can("unfiltered_html", nil) {
		t.Fatalf("the acting user's capabilities: %+v %v", u, err)
	}
	lim := asNewClient()
	if code, _, _ := asLogin(t, lim, base, "/wp-login", "seolimited", asStrongPass); code != http.StatusFound {
		t.Fatalf("login: %d", code)
	}

	importRaw := func(step, raw string) {
		t.Helper()
		code, loc := seogoForm(t, lim, base, "tools", url.Values{"action": {"import_settings"}, "settings_json": {raw}})
		if code != http.StatusFound || !strings.Contains(loc, "seogo-updated=Settings+imported.") {
			t.Fatalf("%s: import %s answered %d %s", step, raw, code, loc)
		}
	}
	importFile := func(step string, body map[string]any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		importRaw(step, string(raw))
	}
	check := func(step, wantBefore, wantAfter string) {
		t.Helper()
		got := srv.seogoOpts()
		if got.RSSBefore != wantBefore || got.RSSAfter != wantAfter {
			t.Errorf("%s: rss_before %q (want %q), rss_after %q (want %q)", step, got.RSSBefore, wantBefore, got.RSSAfter, wantAfter)
		}
	}

	// A file that carries neither key keeps both stored texts and changes only the key it sends.
	importFile("no RSS key", map[string]any{"separator": "|"})
	check("no RSS key", storedBefore, storedAfter)
	if got := srv.seogoOpts(); got.Separator != "|" || got.Types["post"].Title == "" || !got.Modules["sitemap"] {
		t.Errorf("a partial import lost other settings: separator %q, %d types, modules %v", got.Separator, len(got.Types), got.Modules)
	}

	// Only the text the file sends is filtered; the omitted one keeps its stored value.
	importFile("only rss_before sent", map[string]any{"rss_before": `<b data-x="1">Go</b>`})
	check("only rss_before sent", `<b>Go</b>`, storedAfter)

	// A null value means "not sent" as well: the stored texts stay as they are, unfiltered.
	importFile("null RSS keys", map[string]any{"rss_before": nil, "rss_after": nil})
	check("null RSS keys", `<b>Go</b>`, storedAfter)

	// Key matching is the merge's: case does not matter, so the text is one the file sent.
	importFile("upper-case key", map[string]any{"RSS_BEFORE": `<b data-x="2">Hi</b>`})
	check("upper-case key", `<b>Hi</b>`, storedAfter)

	// The merge keeps the first value of a duplicated key when the later one is null, so the file
	// does send this text: it is filtered, not taken from the stored options.
	importRaw("duplicate key, null last", `{"rss_before":"<b data-x=\"3\">Dup</b>","RSS_BEFORE":null}`)
	check("duplicate key, null last", `<b>Dup</b>`, storedAfter)

	// A file that sends the stored text unchanged leaves the import with the value it already had,
	// so the text is kept as stored (the stored text itself is not filtered again).
	importRaw("stored rss_after sent back", `{"rss_after":`+strconv.Quote(storedAfter)+`}`)
	check("stored rss_after sent back", `<b>Dup</b>`, storedAfter)

	// A changed rss_after is the other text the import must filter, and rss_before stays as it is.
	const newAfter = `<script>otherFeed()</script><b data-x="4">New</b>`
	importRaw("changed rss_after", `{"rss_after":`+strconv.Quote(newAfter)+`}`)
	check("changed rss_after", `<b>Dup</b>`, wp.KsesPost(newAfter))
	if got := srv.seogoOpts().RSSAfter; strings.Contains(got, "<script") || strings.Contains(got, "data-x") {
		t.Errorf("changed rss_after kept markup it should lose: %q", got)
	}
}

// The control: an administrator holding unfiltered_html imports both feed texts exactly as sent.
func TestSEOGoImportRSSWithUnfiltered(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")

	const before = `<b data-x="1">Start</b>`
	const after = `<script>feedOnly()</script><b>End</b>`
	raw, err := json.Marshal(map[string]string{"rss_before": before, "rss_after": after})
	if err != nil {
		t.Fatal(err)
	}
	code, loc := seogoForm(t, c, base, "tools", url.Values{"action": {"import_settings"}, "settings_json": {string(raw)}})
	if code != http.StatusFound || !strings.Contains(loc, "seogo-updated=Settings+imported.") {
		t.Fatalf("import answered %d %s", code, loc)
	}
	if got := srv.seogoOpts(); got.RSSBefore != before || got.RSSAfter != after {
		t.Errorf("unfiltered_html administrator: rss_before %q (want %q), rss_after %q (want %q)", got.RSSBefore, before, got.RSSAfter, after)
	}
}
