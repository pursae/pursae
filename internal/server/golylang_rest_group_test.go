package server

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"testing"
)

// pllAuthor logs in as a new author: a user that may edit its own posts only.
func pllAuthor(t *testing.T, srv *Server, base, login string) *http.Client {
	t.Helper()
	asCreateUser(t, srv, login, "author", asStrongPass)
	ac := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ac.Jar, _ = cookiejar.New(nil)
	if code, _, _ := asLogin(t, ac, base, "/wp-login", login, asStrongPass); code != http.StatusFound {
		t.Fatalf("login %s: %d", login, code)
	}
	return ac
}

// pllGroup is the translation group of an object, keyed by language.
func pllGroup(t *testing.T, srv *Server, id int64) map[string]int64 {
	t.Helper()
	return srv.pllTranslations(context.Background(), pllPost, id)
}

// A translations entry that replaces a partner the caller may not edit is refused with 403 and
// changes nothing: the entry is not written, the partner keeps its group and the rest of the update
// is not stored either.
func TestGolylangRESTTranslationsRefusedKeepsPartner(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	adminEN, _ := pllCreatePost(t, c, base, "?lang=en", "Admin English")
	pllR2Link(t, c, base, adminEN, map[string]int64{"fr": fr})
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")

	// Control: the same update without translations keeps the group.
	if code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr), map[string]any{"title": "Writer French edited"}); code != http.StatusOK {
		t.Fatalf("author update without translations: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, fr); got["en"] != adminEN || got["fr"] != fr {
		t.Fatalf("group after an update without translations: %v", got)
	}

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"title": "Title that must not be stored", "translations": map[string]int64{"en": ownEN}})
	if code != http.StatusForbidden || obj["code"] != "rest_forbidden" {
		t.Fatalf("translations replacing the administrator's partner: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, adminEN); got["fr"] != fr || got["en"] != adminEN {
		t.Errorf("the administrator's post left its group: %v", got)
	}
	if got := pllGroup(t, srv, fr); got["en"] != adminEN || got["fr"] != fr {
		t.Errorf("the refused map changed the caller's group: %v", got)
	}
	if got := pllGroup(t, srv, ownEN); len(got) != 1 || got["en"] != ownEN {
		t.Errorf("the named post joined the group anyway: %v", got)
	}
	if p, err := srv.store.GetPost(context.Background(), fr); err != nil || p.Title != "Writer French edited" {
		t.Errorf("the refused request stored the update: %v %v", p.Title, err)
	}
}

// A translations entry whose post is the caller's but whose group holds a post the caller may not
// edit is refused with 403: the named post's unlisted group members keep their group.
func TestGolylangRESTTranslationsRefusedForNamedGroup(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")
	adminFR, _ := pllCreatePost(t, c, base, "?lang=fr", "Admin French")
	pllR2Link(t, c, base, ownEN, map[string]int64{"fr": adminFR})

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"translations": map[string]int64{"en": ownEN}})
	if code != http.StatusForbidden || obj["code"] != "rest_forbidden" {
		t.Fatalf("translations naming a post of a group the caller cannot edit: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, ownEN); got["fr"] != adminFR || got["en"] != ownEN {
		t.Errorf("the administrator's post left the named post's group: %v", got)
	}
	if got := pllGroup(t, srv, fr); len(got) != 1 || got["fr"] != fr {
		t.Errorf("the refused map was applied: %v", got)
	}
}

// A create that names translations is checked before the insert: a refused map creates no post and
// leaves the named post's group as it was.
func TestGolylangRESTTranslationsRefusedOnCreate(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	adminEN, _ := pllCreatePost(t, c, base, "?lang=en", "Admin English")
	adminFR, _ := pllCreatePost(t, c, base, "?lang=fr", "Admin French")
	pllR2Link(t, c, base, adminEN, map[string]int64{"fr": adminFR})

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts?lang=fr",
		map[string]any{"title": "Writer new French", "translations": map[string]int64{"en": adminEN}})
	if code != http.StatusForbidden || obj["code"] != "rest_forbidden" {
		t.Fatalf("create naming the administrator's post: %d %v", code, obj)
	}
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM posts WHERE title = $1`, "Writer new French").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("the refused create stored %d posts", n)
	}
	if got := pllGroup(t, srv, adminEN); got["fr"] != adminFR || got["en"] != adminEN {
		t.Errorf("the administrator's group after the refused create: %v", got)
	}
}

// A create whose map names a post the caller may edit but whose group holds a post the caller may not
// edit is refused before the insert, so the unlisted group member keeps its group and no post is
// stored.
func TestGolylangRESTTranslationsRefusedOnCreateNamedGroup(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")
	adminFR, _ := pllCreatePost(t, c, base, "?lang=fr", "Admin French")
	pllR2Link(t, c, base, ownEN, map[string]int64{"fr": adminFR})

	code, obj, _ := pllREST(t, ac, base, http.MethodPost,
		"/wp-json/wp/v2/posts?lang=fr&translations[en]="+itoa64(ownEN),
		map[string]any{"title": "Writer new French"})
	if code != http.StatusForbidden || obj["code"] != "rest_forbidden" {
		t.Fatalf("create naming the caller's post of a group it cannot edit: %d %v", code, obj)
	}
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM posts WHERE title = $1`, "Writer new French").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("the refused create stored %d posts", n)
	}
	if got := pllGroup(t, srv, ownEN); got["en"] != ownEN || got["fr"] != adminFR || len(got) != 2 {
		t.Errorf("the administrator's post left the named post's group: %v", got)
	}
	if got := pllGroup(t, srv, adminFR); got["en"] != ownEN || got["fr"] != adminFR || len(got) != 2 {
		t.Errorf("the administrator's group after the refused create: %v", got)
	}
}

// A create whose map names a post of the new post's own language is not checked there: the save leaves
// that entry out, so it moves nothing and the create answers 201 with the group unchanged.
func TestGolylangRESTTranslationsCreateOwnLanguageEntrySkipped(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	adminFR, _ := pllCreatePost(t, c, base, "?lang=fr", "Admin French")

	code, obj, _ := pllREST(t, ac, base, http.MethodPost,
		"/wp-json/wp/v2/posts?lang=fr&translations[fr]="+itoa64(adminFR),
		map[string]any{"title": "Writer new French"})
	if code != http.StatusCreated {
		t.Fatalf("create with an entry of the new post's own language: %d %v", code, obj)
	}
	nid, _ := obj["id"].(float64)
	if nid == 0 {
		t.Fatalf("the create stored no post: %v", obj)
	}
	if got := pllGroup(t, srv, int64(nid)); len(got) != 1 || got["fr"] != int64(nid) {
		t.Errorf("the own-language entry changed the new post's group: %v", got)
	}
	if got := pllGroup(t, srv, adminFR); len(got) != 1 || got["fr"] != adminFR {
		t.Errorf("the own-language entry changed the administrator's group: %v", got)
	}
}

// A refused map applies none of its entries: the editable entry of a map whose other entry names a
// post the caller may not edit stays unwritten.
func TestGolylangRESTTranslationsRefusedAppliesNothing(t *testing.T) {
	base, c, srv := pllR2Site(t)
	pllAddLanguage(t, c, base, "Deutsch", "de_DE", "de", "de")
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")
	adminDE, _ := pllCreatePost(t, c, base, "?lang=de", "Admin German")

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"translations": map[string]int64{"en": ownEN, "de": adminDE}})
	if code != http.StatusForbidden || obj["code"] != "rest_forbidden" {
		t.Fatalf("translations naming the administrator's German post: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, fr); got["en"] != 0 || got["de"] != 0 || got["fr"] != fr {
		t.Errorf("part of the refused map was applied: %v", got)
	}
	if got := pllGroup(t, srv, ownEN); len(got) != 1 || got["en"] != ownEN {
		t.Errorf("the editable entry was applied anyway: %v", got)
	}
}

// Control: the same maps are accepted for a user that may edit every post they name.
func TestGolylangRESTTranslationsAllowedForEditor(t *testing.T) {
	base, c, srv := pllR2Site(t)
	pllAddLanguage(t, c, base, "Deutsch", "de_DE", "de", "de")
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")
	adminDE, _ := pllCreatePost(t, c, base, "?lang=de", "Admin German")

	code, obj, _ := pllREST(t, c, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"translations": map[string]int64{"en": ownEN, "de": adminDE}})
	if code != http.StatusOK {
		t.Fatalf("administrator linking three languages: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, fr); got["en"] != ownEN || got["de"] != adminDE || got["fr"] != fr {
		t.Errorf("group after the administrator's link: %v", got)
	}
}

// Entries that do not name a post of that language keep today's behaviour: they are skipped and the
// write answers 200.
func TestGolylangRESTTranslationsSkipsUnknownEntries(t *testing.T) {
	base, _, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	otherFR, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer other French")

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"translations": map[string]int64{"en": 999999, "de": otherFR}})
	if code != http.StatusOK {
		t.Fatalf("update with entries that name no post of that language: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, fr); len(got) != 1 || got["fr"] != fr {
		t.Errorf("an invalid entry changed the group: %v", got)
	}
	if got := pllGroup(t, srv, otherFR); len(got) != 1 || got["fr"] != otherFR {
		t.Errorf("a post of another language joined the group: %v", got)
	}
}

// Other REST writes reach golylangSaved without savePost's check (here the trash of a post, whose
// request may carry the same translations parameter): a map the caller may not use is applied there
// by none of its entries, so the named post's unlisted partner keeps its group.
func TestGolylangRESTTranslationsRefusedOnOtherWrite(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	ownEN, _ := pllCreatePost(t, ac, base, "?lang=en", "Writer English")
	adminFR, _ := pllCreatePost(t, c, base, "?lang=fr", "Admin French")
	pllR2Link(t, c, base, ownEN, map[string]int64{"fr": adminFR})

	code, obj, _ := pllREST(t, ac, base, http.MethodDelete, "/wp-json/wp/v2/posts/"+itoa64(fr)+"?translations[en]="+itoa64(ownEN), nil)
	if code != http.StatusOK {
		t.Fatalf("author trash: %d %v", code, obj)
	}
	if got := pllGroup(t, srv, ownEN); got["fr"] != adminFR || got["en"] != ownEN {
		t.Errorf("the administrator's post left the named post's group: %v", got)
	}
	if got := pllGroup(t, srv, fr); len(got) != 1 || got["fr"] != fr {
		t.Errorf("the map was applied on a write that does not check it: %v", got)
	}
}

// A write that sends the post's current translations map back unchanged keeps the group: an entry
// that names the post already in that language's place moves nothing, so it needs no edit_post.
func TestGolylangRESTTranslationsUnchangedMapAllowed(t *testing.T) {
	base, c, srv := pllR2Site(t)
	ac := pllAuthor(t, srv, base, "writer")
	adminEN, _ := pllCreatePost(t, c, base, "?lang=en", "Admin English")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	pllR2Link(t, c, base, adminEN, map[string]int64{"fr": fr})

	// Read, change the title, write the object back with the map the read returned.
	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"title": "Writer French body", "translations": map[string]int64{"fr": fr, "en": adminEN}})
	if code != http.StatusOK {
		t.Fatalf("author write with the unchanged map in the body: %d %v", code, obj)
	}
	if p, err := srv.store.GetPost(context.Background(), fr); err != nil || p.Title != "Writer French body" {
		t.Fatalf("the body write stored the title: %q %v", p.Title, err)
	}
	if got := pllGroup(t, srv, fr); len(got) != 2 || got["fr"] != fr || got["en"] != adminEN {
		t.Fatalf("group after the body write: %v", got)
	}

	// The same map as the query string.
	code, obj, _ = pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr)+"?translations[en]="+itoa64(adminEN),
		map[string]any{"title": "Writer French query"})
	if code != http.StatusOK {
		t.Fatalf("author write with the unchanged map in the query: %d %v", code, obj)
	}
	if p, err := srv.store.GetPost(context.Background(), fr); err != nil || p.Title != "Writer French query" {
		t.Fatalf("the query write stored the title: %q %v", p.Title, err)
	}
	if got := pllGroup(t, srv, fr); len(got) != 2 || got["fr"] != fr || got["en"] != adminEN {
		t.Fatalf("group after the query write: %v", got)
	}
}

// A partial map that repeats one unchanged entry keeps the whole group, including the member it does
// not name.
func TestGolylangRESTTranslationsUnchangedPartialMapAllowed(t *testing.T) {
	base, c, srv := pllR2Site(t)
	pllAddLanguage(t, c, base, "Deutsch", "de_DE", "de", "de")
	ac := pllAuthor(t, srv, base, "writer")
	fr, _ := pllCreatePost(t, ac, base, "?lang=fr", "Writer French")
	adminEN, _ := pllCreatePost(t, c, base, "?lang=en", "Admin English")
	adminDE, _ := pllCreatePost(t, c, base, "?lang=de", "Admin German")
	pllR2Link(t, c, base, fr, map[string]int64{"en": adminEN, "de": adminDE})

	code, obj, _ := pllREST(t, ac, base, http.MethodPost, "/wp-json/wp/v2/posts/"+itoa64(fr),
		map[string]any{"title": "Writer French three", "translations": map[string]int64{"en": adminEN}})
	if code != http.StatusOK {
		t.Fatalf("author write with a partial unchanged map: %d %v", code, obj)
	}
	if p, err := srv.store.GetPost(context.Background(), fr); err != nil || p.Title != "Writer French three" {
		t.Fatalf("the write stored the title: %q %v", p.Title, err)
	}
	if got := pllGroup(t, srv, fr); len(got) != 3 || got["fr"] != fr || got["en"] != adminEN || got["de"] != adminDE {
		t.Fatalf("group after the partial unchanged map: %v", got)
	}
}

// A former-partner query that cannot run is reported rather than answered with an empty list, so
// pllRESTTranslationsCheck refuses the map instead of letting the save move rows it could not check.
func TestGolylangFormerPartnersReportsError(t *testing.T) {
	_, _, srv := pllR2Site(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := srv.pllFormerPartners(ctx, pllPost, map[string]int64{"fr": 1}); err == nil {
		t.Fatal("a query that cannot run returned no error")
	}
}
