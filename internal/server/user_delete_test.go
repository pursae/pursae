package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"wpgo/internal/store"
)

// mcpTestClient calls MCP tools with an Application Password of the signed-in administrator.
func mcpTestClient(t *testing.T, rest *restClient, body map[string]any) func(tool string, args map[string]any) (text string, isErr bool) {
	t.Helper()
	code, ap, _, _ := rest.do("POST", "/wp/v2/users/me/application-passwords", body)
	if code != http.StatusCreated {
		t.Fatalf("application password: %d %v", code, ap)
	}
	pass := strAny(ap["password"])
	return func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		req, _ := http.NewRequest("POST", rest.base+"/wp-json/pursae/v1/mcp", bytes.NewReader(b))
		req.SetBasicAuth("admin", pass)
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
			Error *mcpError `json:"error"`
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Error != nil || len(out.Result.Content) == 0 {
			t.Fatalf("%s: %s", tool, raw)
		}
		var texts []string
		for _, x := range out.Result.Content {
			texts = append(texts, x.Text)
		}
		return strings.Join(texts, "\n"), out.Result.IsError
	}
}

// Whichever way a user is deleted (wp/v2, wc/v3, MCP, the Users screen), the last administrator and
// one's own account stay, and nobody's posts are deleted unless the request says so.
func TestUserDeleteRulesEveryWay(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	rest := newRESTClient(t, c, base)
	call := mcpTestClient(t, rest, map[string]any{"name": "agent", "full_access": true})
	shop := gooAdminAPI(t, base, c)

	exists := func(id int64) bool {
		_, err := srv.store.UserByID(ctx, id)
		return err == nil
	}
	author := func(login string) (user, post int64) {
		t.Helper()
		user = asCreateUser(t, srv, login, "author", asStrongPass)
		p := &store.Post{Type: "post", Title: "By " + login, Content: "text", Status: "publish", AuthorID: user, Meta: map[string]any{}}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		return user, p.ID
	}
	refused := func(what string, code int, body map[string]any, wantCode int, want string) {
		t.Helper()
		if code != wantCode || body["code"] != want {
			t.Errorf("%s: %d %v, want %d %s", what, code, body, wantCode, want)
		}
	}

	// The signed-in administrator is also the last one.
	for _, p := range []string{"/wp/v2/users/1?force=true&reassign=false", "/wp/v2/users/me?force=true&reassign=false"} {
		code, e, _, _ := rest.do("DELETE", p, nil)
		refused("DELETE "+p, code, e, http.StatusForbidden, "rest_user_cannot_delete")
	}
	if text, isErr := call("delete_user", map[string]any{"id": 1, "force": true, "reassign": false}); !isErr || !strings.Contains(text, "rest_user_cannot_delete") {
		t.Errorf("MCP delete_user of the last administrator: %s", text)
	}
	if text, isErr := call("rest_request", map[string]any{"method": "DELETE", "path": "/wp/v2/users/1?force=true&reassign=false"}); !isErr {
		t.Errorf("MCP rest_request deleting the last administrator: %s", text)
	}
	if r := shop("DELETE", "/customers/1?force=true&reassign=false", nil); r.Code != http.StatusForbidden || gooJS(r.Body, "code") != "woocommerce_rest_cannot_delete" {
		t.Errorf("wc/v3 delete of the last administrator: %d %s", r.Code, r.Raw)
	}
	// A second administrator is no customer either, but wp/v2 may delete them.
	second := asCreateUser(t, srv, "second", "administrator", asStrongPass)
	if r := shop("DELETE", "/customers/"+itoa64(second)+"?force=true&reassign=1", nil); r.Code != http.StatusForbidden {
		t.Errorf("wc/v3 delete of an administrator: %d %s", r.Code, r.Raw)
	}
	if r := shop("POST", "/customers/batch", map[string]any{"delete": []any{second, 1}}); gooJS(r.Body, "delete", 0, "error", "code") != "woocommerce_rest_cannot_delete" {
		t.Errorf("wc/v3 batch delete of an administrator: %d %s", r.Code, r.Raw)
	}
	if !exists(1) || !exists(second) {
		t.Fatal("an administrator is gone")
	}
	if code, d, _, _ := rest.do("DELETE", "/wp/v2/users/"+itoa64(second)+"?force=true&reassign=1", nil); code != http.StatusOK || exists(second) {
		t.Errorf("deleting the second administrator: %d %v", code, d)
	}

	// Without a clear reassign nothing is deleted.
	writer, writerPost := author("writer")
	path := "/wp/v2/users/" + itoa64(writer) + "?force=true"
	for q, want := range map[string]string{"": "rest_missing_callback_param", "&reassign=": "rest_missing_callback_param", "&reassign=abc": "rest_user_invalid_reassign",
		"&reassign=true": "rest_user_invalid_reassign", "&reassign=99999": "rest_user_invalid_reassign", "&reassign=" + itoa64(writer): "rest_user_invalid_reassign"} {
		code, e, _, _ := rest.do("DELETE", path+q, nil)
		refused("DELETE "+path+q, code, e, http.StatusBadRequest, want)
	}
	if text, isErr := call("delete_user", map[string]any{"id": writer, "force": true}); !isErr || !strings.Contains(text, "reassign") {
		t.Errorf("MCP delete_user without reassign: %s", text)
	}
	for q, want := range map[string]string{"": "rest_missing_callback_param", "&reassign=abc": "woocommerce_rest_customer_invalid_reassign", "&reassign=99999": "woocommerce_rest_customer_invalid_reassign"} {
		if r := shop("DELETE", "/customers/"+itoa64(writer)+"?force=true"+q, nil); r.Code != http.StatusBadRequest || gooJS(r.Body, "code") != want {
			t.Errorf("wc/v3 delete of an author with %q: %d %s", q, r.Code, r.Raw)
		}
	}
	if _, err := srv.store.GetPost(ctx, writerPost); err != nil || !exists(writer) {
		t.Fatalf("the author or their post is gone: %v", err)
	}
	// false deletes the content, an ID moves it, and a customer (who has none) needs neither.
	if code, d, _, _ := rest.do("DELETE", path+"&reassign=false", nil); code != http.StatusOK || d["deleted"] != true {
		t.Errorf("reassign=false: %d %v", code, d)
	}
	if _, err := srv.store.GetPost(ctx, writerPost); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the post is still there after reassign=false: %v", err)
	}
	moved, movedPost := author("moved")
	if text, isErr := call("delete_user", map[string]any{"id": moved, "force": true, "reassign": 1}); isErr {
		t.Errorf("MCP delete_user with reassign: %s", text)
	}
	if p, err := srv.store.GetPost(ctx, movedPost); err != nil || p.AuthorID != 1 {
		t.Errorf("post after reassign: %+v %v", p, err)
	}
	if r := shop("DELETE", "/customers/"+itoa64(asCreateUser(t, srv, "buyer", "customer", asStrongPass))+"?force=true", nil); r.Code != http.StatusOK {
		t.Errorf("wc/v3 delete of a customer: %d %s", r.Code, r.Raw)
	}

	// The Users screen: "Attribute all content to" without a user is refused, the form as served works.
	third, thirdPost := author("third")
	_, list, _ := get(t, c, base+"/wp-admin/users")
	_, page, _ := get(t, c, base+"/wp-admin/users?action=delete&user="+itoa64(third)+"&_wpnonce="+formNonce(t, list))
	form := url.Values{"action": {"dodelete"}, "users[]": {itoa64(third)}, "_wpnonce": {formNonce(t, page)}}
	for _, opt := range []string{"", "reassign"} {
		form.Set("delete_option", opt)
		if code, body, _ := post(t, c, base+"/wp-admin/users", form); code != http.StatusBadRequest || !exists(third) {
			t.Errorf("delete_option=%q without a user: %d %s", opt, code, body)
		}
	}
	if !strings.Contains(page, `value="reassign" checked="checked"`) || !strings.Contains(page, `<option value="1" translate="no">`) {
		t.Fatalf("the delete screen does not offer to keep the content:\n%s", page)
	}
	form.Set("reassign_user", "1")
	if code, body, loc := post(t, c, base+"/wp-admin/users", form); code != http.StatusFound || !strings.Contains(loc, "update=del") {
		t.Errorf("deleting with reassign: %d %s", code, body)
	}
	if p, err := srv.store.GetPost(ctx, thirdPost); err != nil || p.AuthorID != 1 || exists(third) {
		t.Errorf("post after the screen's reassign: %+v %v", p, err)
	}
}

// The store itself keeps one administrator, also when two are removed or demoted at the same moment.
func TestStoreKeepsLastAdministrator(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	ctx := context.Background()
	installUsersSite(t, c, ts.URL)
	if err := srv.store.DeleteUser(ctx, 1, 0); !errors.Is(err, store.ErrLastAdministrator) {
		t.Errorf("deleting the only administrator: %v", err)
	}
	for _, roles := range [][]string{{""}, {"editor"}, {"editor", "author"}} {
		if err := srv.store.SetUserRoles(ctx, 1, roles[0], roles[1:]); !errors.Is(err, store.ErrLastAdministrator) {
			t.Errorf("roles %v for the only administrator: %v", roles, err)
		}
	}
	if err := srv.store.SetUserRoles(ctx, 1, "editor", []string{"administrator"}); err != nil {
		t.Errorf("administrator as an extra role: %v", err)
	}
	a, b := int64(1), int64(0)
	for i := range 5 {
		b = asCreateUser(t, srv, "admin"+itoa64(int64(i)+2), "administrator", asStrongPass)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); errs[0] = srv.store.DeleteUser(ctx, a, 0) }()
		go func() { defer wg.Done(); errs[1] = srv.store.SetUserRoles(ctx, b, "editor", nil) }()
		wg.Wait()
		switch {
		case errs[0] == nil && errors.Is(errs[1], store.ErrLastAdministrator):
			a = b
		case errs[1] == nil && errors.Is(errs[0], store.ErrLastAdministrator):
		default:
			t.Fatalf("round %d: %v", i, errs)
		}
	}
}
