package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

var wbfCustom = wbfFixtureID("custom")

const wbfCustomFields = `[{"id":"email","type":"email","label":"Mail","required":true},{"id":"cv","type":"file","label":"Your CV","accept":"txt, pdf","required":true,"error":"Please add your CV."},` +
	`{"id":"topics","type":"checkbox","label":"Topics","options":["A","B"]},{"id":"news","type":"optin","label":"News"}]`

// upload posts a multipart form.
func (w *wbformSite) upload(t *testing.T, section string, v url.Values, field, name string, data []byte) (int, map[string]any) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	v.Set("wb_t", "4200")
	v.Set(webbuilder.FormNonce, w.formToken(nil, w.page.ID, section))
	for k, list := range v {
		for _, x := range list {
			_ = mw.WriteField(k, x)
		}
	}
	if name != "" {
		fw, _ := mw.CreateFormFile(field, name)
		_, _ = fw.Write(data)
	}
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, w.base+"/wp-json/web-builder/v2/forms/"+strconv.FormatInt(w.page.ID, 10)+"/"+section, &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", w.base)
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestWebBuilderCustomForm(t *testing.T) {
	w := wbformStart(t)
	ctx := context.Background()
	wbfSetContent(t, w.srv, w.page.ID, wbfCustom, map[string]string{webbuilder.FormKeyFields: wbfCustomFields, webbuilder.FormKeyList: "mailchimp"})
	fields := func() url.Values { return url.Values{"email": {"ada@example.test"}, "field_topics": {"A", "B"}} }

	code, out := w.upload(t, wbfCustom, fields(), "", "", nil)
	if code != http.StatusUnprocessableEntity || out["message"] != "Please add your CV." {
		t.Fatalf("missing file: %d %v", code, out)
	}
	for name, data := range map[string][]byte{"cv.exe": []byte("MZ"), "cv.svg": []byte("<svg/>"), "cv.pdf": []byte("<html><script>1</script>"), "noext": []byte("x")} {
		if code, _ := w.upload(t, wbfCustom, fields(), "field_cv", name, data); code != http.StatusUnprocessableEntity {
			t.Errorf("%s accepted: %d", name, code)
		}
	}
	if code, _ := w.upload(t, wbfCustom, fields(), "field_cv", "big.txt", bytes.Repeat([]byte("a"), webbuilder.FormFilesMax+10)); code != http.StatusUnprocessableEntity {
		t.Errorf("large file: %d", code)
	}
	if n := len(mailJobs(t, w.srv)); n != 0 {
		t.Fatalf("%d mails for refused messages", n)
	}
	code, out = w.upload(t, wbfCustom, fields(), "field_cv", "../../my cv.txt", []byte("Hello"))
	if code != http.StatusOK {
		t.Fatalf("sent: %d %v", code, out)
	}
	m := mailJobs(t, w.srv)[0]
	files, _ := m["Attachments"].([]any)
	body, _ := m["Body"].(string)
	if len(files) != 1 || files[0].(map[string]any)["Name"] != "my-cv.txt" || !strings.Contains(body, "Topics: A, B") || !strings.Contains(body, "Your CV: my-cv.txt") {
		t.Fatalf("mail: %v", m)
	}
	rows, err := w.srv.store.WebBuilder().Submissions(ctx, false, 10, 0)
	if err != nil || len(rows) != 1 || rows[0].Fields["field_cv"] != "my-cv.txt" {
		t.Fatalf("stored: %+v %v", rows, err)
	}
	if l := w.srv.wbFormLabels(ctx, w.page.ID); l[wbfCustom+"/field_cv"] != "Your CV" {
		t.Errorf("labels: %v", l)
	}
	// A form without a file field still takes no uploads and keeps the small body limit.
	if code, _ := w.upload(t, wbfNewsletter, url.Values{"email": {"a@example.test"}}, "f", "x.txt", bytes.Repeat([]byte("a"), webbuilder.MaxFormBodyBytes)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("upload to a plain form: %d", code)
	}
}

type listRT struct {
	reqs   []*http.Request
	bodies []string
	status int
}

func (r *listRT) Do(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	r.reqs, r.bodies = append(r.reqs, req), append(r.bodies, string(raw))
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

func TestWebBuilderFormLists(t *testing.T) {
	w := wbformStart(t)
	ctx := context.Background()
	rt := &listRT{status: 200}
	old := wbFormListClient
	wbFormListClient = rt
	t.Cleanup(func() { wbFormListClient = old })
	keys := map[string]any{"web_builder_form_mailchimp_api_key": "abcdef0123456789-us21", "web_builder_form_mailchimp_list": "a1b2c3",
		"web_builder_form_brevo_api_key": "xkeysib-0123456789", "web_builder_form_brevo_list": "7",
		"web_builder_form_mailerlite_api_key": "token.0123456789", "web_builder_form_mailerlite_list": "42", "web_builder_form_hubspot_api_key": "pat-eu1-0123456789"}
	if err := w.srv.settings.Set(ctx, keys); err != nil {
		t.Fatal(err)
	}
	jobs := func() (out []gontactWebhookJobPayload) {
		rows, err := w.srv.store.Pool.Query(ctx, `SELECT payload FROM jobs WHERE name = $1 ORDER BY id`, gontactWebhookJob)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var p gontactWebhookJobPayload
			if rows.Scan(&raw) == nil && json.Unmarshal(raw, &p) == nil {
				out = append(out, p)
			}
		}
		return out
	}
	const fields = `[{"id":"name","type":"text","label":"Name"},{"id":"email","type":"email","label":"Mail"},{"id":"news","type":"optin","label":"News"}]`
	v := func(tick string) url.Values {
		return url.Values{"name": {"Ada Lovelace"}, "email": {"Ada@example.test"}, "field_news": {tick}}
	}
	for i, l := range wbFormLists {
		wbfSetContent(t, w.srv, w.page.ID, wbfCustom, map[string]string{webbuilder.FormKeyFields: fields, webbuilder.FormKeyList: l.ID})
		if i == 0 { // the sign-up box was left empty
			if code, _, _ := w.submit(t, nil, w.page.ID, wbfCustom, v(""), true); code != 200 || len(jobs()) != 0 {
				t.Fatalf("added without agreement: %d %v", code, jobs())
			}
		}
		if code, out, _ := w.submit(t, nil, w.page.ID, wbfCustom, v("yes"), true); code != 200 {
			t.Fatalf("%s: %d %v", l.ID, code, out)
		}
		got := jobs()
		if len(got) != i+1 || got[i].Provider != l.ID || strings.Contains(got[i].Body, "0123456789") {
			t.Fatalf("%s: jobs %+v", l.ID, got)
		}
		raw, _ := json.Marshal(got[i])
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if err := w.srv.gontactWebhookRun(ctx, p); err != nil {
			t.Fatal(err)
		}
		if len(rt.reqs) != i+1 || rt.reqs[i].URL.Scheme != "https" || !strings.Contains(rt.bodies[i], "Ada@example.test") || !strings.Contains(rt.bodies[i], "Lovelace") {
			t.Fatalf("%s: %v", l.ID, rt.bodies)
		}
		rt.status = 503
		if w.srv.gontactWebhookRun(ctx, p) == nil {
			t.Errorf("%s: a server error is not retried", l.ID)
		}
		rt.status = 400
		if err := w.srv.gontactWebhookRun(ctx, p); err != nil {
			t.Errorf("%s: a refusal is retried: %v", l.ID, err)
		}
		rt.status, rt.reqs, rt.bodies = 200, rt.reqs[:i+1], rt.bodies[:i+1]
	}
	if u := rt.reqs[0].URL; u.Host != "us21.api.mailchimp.com" || !strings.HasPrefix(u.Path, "/3.0/lists/a1b2c3/members/") {
		t.Errorf("mailchimp: %s", u)
	}
	// A key that would change the host is not used.
	l, _ := wbFormListByID("mailchimp")
	if l.ready("abcdef0123456789-us1.evil.test/", "a1b2c3") || l.ready("abcdef0123456789-us1", "../x") {
		t.Error("a bad key or list is accepted")
	}
}

func TestWebBuilderFormListSettings(t *testing.T) {
	w := wbformStart(t)
	save := func(kv url.Values) {
		t.Helper()
		_, body, _ := get(t, w.user, w.base+wbSettingsURL)
		nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(body)
		if nonce == nil {
			t.Fatal("no nonce")
		}
		kv.Set("option_page", "plugin:web-builder")
		kv.Set("action", "update")
		kv.Set("_wpnonce", nonce[1])
		kv.Set("web_builder_post_types[]", "page")
		if code, _, _ := post(t, w.user, w.base+"/wp-admin/options", kv); code != http.StatusFound {
			t.Fatalf("save: %d", code)
		}
	}
	const key, opt = "xkeysib-never-printed", "web_builder_form_brevo_api_key"
	save(url.Values{opt: {" " + key + " "}, "web_builder_form_brevo_list": {"7"}})
	if got := w.srv.settings.String(opt); got != key {
		t.Fatalf("saved %q", got)
	}
	if _, body, _ := get(t, w.user, w.base+wbSettingsURL); strings.Contains(body, key) || !strings.Contains(body, "A key is saved") || !strings.Contains(body, `value="7"`) {
		t.Error("the screen prints the key or hides that one is saved")
	}
	save(url.Values{"web_builder_form_brevo_list": {"8"}}) // an empty box keeps the key
	if w.srv.settings.String(opt) != key || w.srv.settings.String("web_builder_form_brevo_list") != "8" {
		t.Error("the key was lost by saving the screen")
	}
	save(url.Values{opt + "_remove": {"1"}})
	if got := w.srv.settings.String(opt); got != "" {
		t.Errorf("not removed: %q", got)
	}
}
