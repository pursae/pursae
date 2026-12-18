package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"time"

	"wpgo/internal/store"
)

// postMultipart sends form as multipart/form-data, the way the block editor posts its meta boxes and
// the menu screen its form.
func postMultipart(t *testing.T, c *http.Client, u string, form url.Values) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, vs := range form {
		for _, v := range vs {
			_ = mw.WriteField(k, v)
		}
	}
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, u, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func acfgoMetaBoxNonce(t *testing.T, c *http.Client, base string, id int64) string {
	t.Helper()
	_, body, _ := get(t, c, base+"/wp-admin/post?post="+itoa64(id)+"&action=edit")
	m := regexp.MustCompile(`data-nonce="([^"]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no acfgo-save nonce on the edit screen")
	}
	return m[1]
}

// The block editor's field box save: sub fields a save does not send keep their values (ACF's
// group and repeater update), invalid input fails with an error status, and a repeater of many
// rows (more parts than ParseMultipartForm reads) is saved.
func TestACFGoMetaBoxSaveSubFieldsValidationAndManyRows(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	ctx := context.Background()
	installAndLogin(t, ts, c)
	acfgoActivate(t, c, base)
	acfgoSaveGroupForm(t, c, base, 0, map[string]any{"title": "Product",
		"location": []any{[]any{map[string]any{"param": "post_type", "operator": "==", "value": "post"}}},
		"fields": []any{
			map[string]any{"key": "field_seller", "label": "Seller", "name": "seller", "type": "group", "sub_fields": []any{
				map[string]any{"key": "field_seller_name", "label": "Name", "name": "name", "type": "text"},
				map[string]any{"key": "field_seller_email", "label": "Email", "name": "email", "type": "text"}}},
			map[string]any{"key": "field_rows", "label": "Rows", "name": "rows", "type": "repeater", "sub_fields": []any{
				map[string]any{"key": "field_row_a", "label": "A", "name": "a", "type": "text"},
				map[string]any{"key": "field_row_b", "label": "B", "name": "b", "type": "text"}}},
			map[string]any{"key": "field_price", "label": "Price", "name": "price", "type": "number", "required": 1}}})
	p := &store.Post{Type: "post", Title: "Item", Slug: "item", Status: "draft", AuthorID: 1, Meta: map[string]any{}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	nonce := acfgoMetaBoxNonce(t, c, base, p.ID)
	save := func(form url.Values) (int, string) {
		form.Set("_acfnonce", nonce)
		form.Set("post_ID", itoa64(p.ID))
		return postMultipart(t, c, base+"/wp-admin/admin-ajax?action=acfgo/meta_box_save", form) // window._wpMetaBoxUrl

	}
	if code, out := save(url.Values{"acf[field_seller][field_seller_name]": {"Ann"}, "acf[field_seller][field_seller_email]": {"a@b.test"},
		"acf[field_rows][row-0][field_row_a]": {"a0"}, "acf[field_rows][row-0][field_row_b]": {"b0"}, "acf[field_price]": {"5"}}); code != http.StatusOK {
		t.Fatalf("first save: %d %s", code, out)
	}
	// Only the name, and a row without b (hidden by conditional logic): email and b stay.
	if code, out := save(url.Values{"acf[field_seller][field_seller_name]": {"Bob"}, "acf[field_rows][row-0][field_row_a]": {"a1"}, "acf[field_price]": {"6"}}); code != http.StatusOK {
		t.Fatalf("second save: %d %s", code, out)
	}
	got, _ := srv.store.GetPost(ctx, p.ID)
	if got.Meta["seller_name"] != "Bob" || got.Meta["seller_email"] != "a@b.test" || got.Meta["rows_0_a"] != "a1" || got.Meta["rows_0_b"] != "b0" {
		t.Fatalf("sub fields not sent were changed: %v", got.Meta)
	}
	// A required field left empty: nothing saved, and the editor gets an error status.
	if code, _ := save(url.Values{"acf[field_price]": {""}, "acf[field_seller][field_seller_name]": {"Eve"}}); code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid input: status %d", code)
	}
	if got, _ := srv.store.GetPost(ctx, p.ID); got.Meta["seller_name"] != "Bob" {
		t.Fatalf("invalid input was saved: %v", got.Meta["seller_name"])
	}
	// 400 rows × 3 fields: more than 1000 parts.
	form := url.Values{"acf[field_price]": {"7"}}
	for i := 0; i < 400; i++ {
		form.Set(fmt.Sprintf("acf[field_rows][row-%d][field_row_a]", i), fmt.Sprintf("a%d", i))
		form.Set(fmt.Sprintf("acf[field_rows][row-%d][field_row_b]", i), fmt.Sprintf("b%d", i))
		form.Set(fmt.Sprintf("acf[field_rows][row-%d][_order]", i), strconv.Itoa(i))
	}
	if code, out := save(form); code != http.StatusOK {
		t.Fatalf("many rows: %d %s", code, out)
	}
	if got, _ := srv.store.GetPost(ctx, p.ID); acfgoInt(got.Meta["rows"]) != 400 || got.Meta["rows_399_b"] != "b399" {
		t.Fatalf("many rows not saved: rows=%v", got.Meta["rows"])
	}
}

// A repeater count set by hand in the Custom Fields box does not make loading build rows that are
// not stored.
func TestACFGoRepeaterForgedCountBounded(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	ctx := context.Background()
	installAndLogin(t, ts, c)
	acfgoActivate(t, c, base)
	acfgoSaveGroupForm(t, c, base, 0, map[string]any{"title": "Rows",
		"location": []any{[]any{map[string]any{"param": "post_type", "operator": "==", "value": "post"}}},
		"fields": []any{map[string]any{"key": "field_rows", "label": "Rows", "name": "rows", "type": "repeater", "sub_fields": []any{
			map[string]any{"key": "field_row_a", "label": "A", "name": "a", "type": "text"}}}}})
	p := &store.Post{Type: "post", Title: "Forged", Slug: "forged", Status: "draft", AuthorID: 1,
		Meta: map[string]any{"rows": "3000000", "_rows": "field_rows", "rows_0_a": "x", "_rows_0_a": "field_row_a"}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	f := srv.acfgoFieldByKey(ctx, "field_rows")
	rows, _ := srv.acfgoLoad(ctx, srv.acfgoPostObject(p), f, "", false).([]any)
	if len(rows) != 1 || time.Since(start) > 5*time.Second {
		t.Fatalf("forged count loaded %d rows in %s", len(rows), time.Since(start))
	}
	code, _, _ := get(t, c, base+"/wp-admin/post?post="+itoa64(p.ID)+"&action=edit")
	if code != http.StatusOK {
		t.Fatalf("edit screen: %d", code)
	}
}

// A taxonomy field with save_terms decides the post's terms on the classic screen, even though the
// (hidden) category box posts the old category after it.
func TestACFGoSaveTermsWinsOverCategoryBox(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	ctx := context.Background()
	installAndLogin(t, ts, c)
	acfgoActivate(t, c, base)
	if err := srv.settings.Set(ctx, map[string]any{"classic-editor-replace": "classic"}); err != nil {
		t.Fatal(err)
	}
	a := &store.Term{Taxonomy: "category", Name: "Cat A", Slug: "cat-a"}
	b := &store.Term{Taxonomy: "category", Name: "Cat B", Slug: "cat-b"}
	for _, tm := range []*store.Term{a, b} {
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	acfgoSaveGroupForm(t, c, base, 0, map[string]any{"title": "Topic",
		"location": []any{[]any{map[string]any{"param": "post_type", "operator": "==", "value": "post"}}},
		"fields": []any{map[string]any{"key": "field_t", "label": "Topic", "name": "topic", "type": "taxonomy", "taxonomy": "category",
			"field_type": "select", "save_terms": 1, "load_terms": 1}}})
	p := &store.Post{Type: "post", Title: "Topic post", Slug: "topic-post", Status: "publish", AuthorID: 1, Format: "standard", Meta: map[string]any{}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	_ = srv.store.SetPostTerms(ctx, p.ID, "category", []int64{a.ID})
	_, edit, _ := get(t, c, base+"/wp-admin/post?post="+itoa64(p.ID)+"&action=edit")
	code, _, _ := post(t, c, base+"/wp-admin/post", url.Values{"_wpnonce": {formNonce(t, edit)}, "action": {"editpost"}, "post_ID": {itoa64(p.ID)},
		"post_type": {"post"}, "post_title": {"Topic post"}, "content": {"x"}, "visibility": {"public"},
		"post_category[]": {itoa64(a.ID)}, "acf[field_t]": {itoa64(b.ID)}})
	if code != http.StatusFound {
		t.Fatalf("save: %d", code)
	}
	tm, _ := srv.store.TermsForPosts(ctx, []int64{p.ID}, "category")
	terms := tm[p.ID]
	if len(terms) != 1 || terms[0].ID != b.ID {
		t.Fatalf("categories after save: %v (want only %d)", terms, b.ID)
	}
}
