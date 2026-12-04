package server

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/store"
)

var (
	acfgoAddTagNonceRe    = regexp.MustCompile(`id="addtag"[\s\S]*?name="_wpnonce" value="([^"]+)"`)
	acfgoScreenOptNonceRe = regexp.MustCompile(`id="screenoptionnonce" name="screenoptionnonce" value="([^"]+)"`)
)

// acfgoCategoryFlagGroup registers a category field group with one text field named "flag".
func acfgoCategoryFlagGroup(t *testing.T, c *http.Client, base string) {
	t.Helper()
	acfgoSaveGroupForm(t, c, base, 0, map[string]any{"title": "Category note", "location": []any{
		[]any{map[string]any{"param": "taxonomy", "operator": "==", "value": "category"}},
		[]any{map[string]any{"param": "user_form", "operator": "==", "value": "all"}}},
		"fields": []any{map[string]any{"key": "field_flag", "label": "Flag", "name": "flag", "type": "text"}}})
}

func acfgoInsertCategory(t *testing.T, srv *Server, name string, parent int64) *store.Term {
	t.Helper()
	term := &store.Term{Taxonomy: "category", Name: name, ParentID: parent}
	if err := srv.store.InsertTerm(context.Background(), term); err != nil {
		t.Fatal(err)
	}
	return term
}

func acfgoCategoryCount(t *testing.T, srv *Server) int {
	t.Helper()
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM terms WHERE taxonomy = 'category'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func acfgoFlaggedCategoryCount(t *testing.T, srv *Server) int {
	t.Helper()
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM terms WHERE taxonomy = 'category' AND meta ? 'flag'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func acfgoTermFlag(srv *Server, id int64) any {
	return srv.acfGetField(context.Background(), "flag", "term_"+itoa64(id), true)
}

// The Screen Options form of edit-tags also answers with a redirect: a request that only saves the
// screen options, even with a valid add-tag nonce and a name of an existing term, must not write
// the posted acf[...] values onto that term.
func TestACFGoScreenOptionsSaveLeavesExistingTermFields(t *testing.T) {
	base, c, srv := asStart(t)
	acfgoActivate(t, c, base)
	acfgoCategoryFlagGroup(t, c, base)
	asCreateUser(t, srv, "editor", "editor", asStrongPass)
	ec := asNewClient()
	if code, _, _ := asLogin(t, ec, base, "/wp-login", "editor", asStrongPass); code != http.StatusFound {
		t.Fatalf("editor login: %d", code)
	}
	existing := acfgoInsertCategory(t, srv, "Existing", 0)
	before := acfgoCategoryCount(t, srv)

	_, body, _ := get(t, ec, base+"/wp-admin/edit-tags?taxonomy=category")
	add := acfgoAddTagNonceRe.FindStringSubmatch(body)
	sop := acfgoScreenOptNonceRe.FindStringSubmatch(body)
	if add == nil || sop == nil {
		t.Fatalf("add-tag or screen-options nonce missing: %v %v", add, sop)
	}
	code, _, loc := post(t, ec, base+"/wp-admin/edit-tags", url.Values{"taxonomy": {"category"}, "action": {"add-tag"},
		"tag-name": {"Existing"}, "_wpnonce": {add[1]}, "screenoptionnonce": {sop[1]}, "mode": {"list"},
		"acf[field_flag]": {"X"}})
	if code != http.StatusFound {
		t.Fatalf("screen options POST: %d %s", code, loc)
	}
	if v := acfgoTermFlag(srv, existing.ID); v != nil && v != "" {
		t.Errorf("a screen-options save wrote the existing term's field: %v", v)
	}
	if after := acfgoCategoryCount(t, srv); after != before {
		t.Errorf("term count changed: %d -> %d", before, after)
	}
}

// A session held at the forced password change writes nothing from the Add New Term form, even
// with an add-tag nonce taken before the gate went up.
func TestACFGoAddTermBehindSecurityGate(t *testing.T) {
	base, c, srv := asStart(t)
	ctx := context.Background()
	acfgoActivate(t, c, base)
	acfgoCategoryFlagGroup(t, c, base)
	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=category")
	add := acfgoAddTagNonceRe.FindStringSubmatch(body)
	if add == nil {
		t.Fatal("no add-tag nonce")
	}
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET meta = meta || '{"adminsec_force_password": true}' WHERE login = 'admin'`); err != nil {
		t.Fatal(err)
	}
	code, _, loc := post(t, c, base+"/wp-admin/edit-tags", url.Values{"_wpnonce": {add[1]}, "taxonomy": {"category"},
		"action": {"add-tag"}, "tag-name": {"New Term"}, "acf[field_flag]": {"Y"}})
	if code != http.StatusFound || loc != asProfileGateURL {
		t.Fatalf("not gated: %d %s", code, loc)
	}
	if _, err := srv.store.TermByName(ctx, "category", "New Term"); err == nil {
		t.Error("a blocked session created a term")
	}
	if n := acfgoFlaggedCategoryCount(t, srv); n != 0 {
		t.Errorf("a blocked session wrote the field on %d term(s)", n)
	}
}

// A normal Add New Term (no screen options in the form) and Add User still save their fields.
func TestACFGoAddScreensSaveCreatedObjectFields(t *testing.T) {
	base, c, srv := asStart(t)
	ctx := context.Background()
	acfgoActivate(t, c, base)
	acfgoCategoryFlagGroup(t, c, base)

	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=category")
	add := acfgoAddTagNonceRe.FindStringSubmatch(body)
	if add == nil {
		t.Fatal("no add-tag nonce")
	}
	code, _, loc := post(t, c, base+"/wp-admin/edit-tags", url.Values{"_wpnonce": {add[1]}, "taxonomy": {"category"},
		"action": {"add-tag"}, "tag-name": {"Brand New"}, "acf[field_flag]": {"Z"}})
	if code != http.StatusFound || !strings.Contains(loc, "message=1") {
		t.Fatalf("Add New Term: %d %s", code, loc)
	}
	fresh, err := srv.store.TermByName(ctx, "category", "Brand New")
	if err != nil {
		t.Fatalf("new term: %v", err)
	}
	if v := acfgoTermFlag(srv, fresh.ID); v != "Z" {
		t.Errorf("new term field = %v", v)
	}

	_, body, _ = get(t, c, base+"/wp-admin/user-new")
	nn := formNonce(t, body)
	addUser := func(login, mail, note string) (int, string) {
		code, b, _ := post(t, c, base+"/wp-admin/user-new", url.Values{"_wpnonce": {nn}, "action": {"createuser"}, "user_login": {login},
			"email": {mail}, "pass1": {asStrongPass}, "pass2": {asStrongPass}, "role": {"author"}, "acf[field_flag]": {note}})
		return code, b
	}
	if code, b := addUser("newuser", "newuser@example.test", "N"); code != http.StatusFound {
		t.Fatalf("Add User: %d %s", code, b)
	}
	var id int64
	if err := srv.store.Pool.QueryRow(ctx, `SELECT id FROM users WHERE login = 'newuser'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if v := srv.acfGetField(ctx, "flag", "user_"+itoa64(id), true); v != "N" {
		t.Errorf("new user field = %v", v)
	}
	// A second submission for the same login is refused (the error page) and leaves the user alone.
	if code, _ := addUser("newuser", "other@example.test", "M"); code == http.StatusFound {
		t.Error("a duplicate login was accepted")
	}
	if v := srv.acfGetField(ctx, "flag", "user_"+itoa64(id), true); v != "N" {
		t.Errorf("a refused Add User overwrote the existing user's field: %v", v)
	}
}

// In a hierarchical taxonomy the same name may exist under another parent: the fields go to the
// term this request created, not to the older term of that name.
func TestACFGoAddTermUnderParentSavesCreatedTerm(t *testing.T) {
	base, c, srv := asStart(t)
	ctx := context.Background()
	acfgoActivate(t, c, base)
	acfgoCategoryFlagGroup(t, c, base)
	alpha := acfgoInsertCategory(t, srv, "Alpha", 0)
	beta := acfgoInsertCategory(t, srv, "Beta", 0)
	old := acfgoInsertCategory(t, srv, "Shared", alpha.ID)

	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=category")
	add := acfgoAddTagNonceRe.FindStringSubmatch(body)
	if add == nil {
		t.Fatal("no add-tag nonce")
	}
	code, _, loc := post(t, c, base+"/wp-admin/edit-tags", url.Values{"_wpnonce": {add[1]}, "taxonomy": {"category"},
		"action": {"add-tag"}, "tag-name": {"Shared"}, "parent": {itoa64(beta.ID)}, "acf[field_flag]": {"H"}})
	if code != http.StatusFound || !strings.Contains(loc, "message=1") {
		t.Fatalf("Add New Term under a parent: %d %s", code, loc)
	}
	rows, err := srv.store.Pool.Query(ctx, `SELECT id FROM terms WHERE taxonomy = 'category' AND lower(name) = lower('Shared') ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 2 {
		t.Fatalf("terms named Shared = %v, want 2", ids)
	}
	if v := acfgoTermFlag(srv, old.ID); v != nil && v != "" {
		t.Errorf("the older term of that name got the field: %v", v)
	}
	var fresh int64
	for _, id := range ids {
		if id != old.ID {
			fresh = id
		}
	}
	if fresh == 0 {
		t.Fatalf("no new term of that name: %v", ids)
	}
	if v := acfgoTermFlag(srv, fresh); v != "H" {
		t.Errorf("the new term's field = %v", v)
	}
}
