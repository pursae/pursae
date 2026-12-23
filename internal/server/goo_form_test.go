package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// Forms of the store admin as a browser sends them: the page is fetched, its own form is filled in and
// posted to the form's own action with the values the page printed. A test that posts a hand-made
// request to the page's address misses a form whose action drops an id (Settings › Shipping did).

type gooFormField struct {
	name, value string
	button      bool // a submit button: sent only when pressed
}

type gooPostForm struct {
	t         *testing.T
	c         *http.Client
	page, url string
	multipart bool
	fields    []gooFormField
}

func gooNodeAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func gooNodeText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		b.WriteString(gooNodeText(ch))
	}
	return b.String()
}

// gooPageForm fetches an admin page and returns its form that has the named field.
func gooPageForm(t *testing.T, c *http.Client, page, field string) *gooPostForm {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(gooStoreGet(t, c, page)))
	if err != nil {
		t.Fatal(err)
	}
	var found *gooPostForm
	var walk func(n *html.Node, f *gooPostForm)
	walk = func(n *html.Node, f *gooPostForm) {
		if n.Type == html.ElementNode {
			_, disabled := gooNodeAttr(n, "disabled")
			name, _ := gooNodeAttr(n, "name")
			value, hasValue := gooNodeAttr(n, "value")
			typ, _ := gooNodeAttr(n, "type")
			switch n.Data {
			case "template":
				return
			case "form":
				f = &gooPostForm{t: t, c: c, page: page}
				f.url, _ = gooNodeAttr(n, "action")
				enc, _ := gooNodeAttr(n, "enctype")
				f.multipart = enc == "multipart/form-data"
				defer func() {
					if found == nil && slices.ContainsFunc(f.fields, func(x gooFormField) bool { return x.name == field }) {
						found = f
					}
				}()
			case "input", "button":
				if f == nil || disabled || name == "" && typ != "submit" && n.Data != "button" {
					break
				}
				_, checked := gooNodeAttr(n, "checked")
				switch {
				case typ == "submit" || n.Data == "button" && typ == "":
					f.fields = append(f.fields, gooFormField{name, value, true})
				case typ == "button" || typ == "reset" || typ == "file" || typ == "image":
				case typ == "checkbox" || typ == "radio":
					if checked {
						if !hasValue {
							value = "on"
						}
						f.fields = append(f.fields, gooFormField{name, value, false})
					}
				default:
					f.fields = append(f.fields, gooFormField{name, value, false})
				}
			case "textarea":
				if f != nil && !disabled && name != "" {
					f.fields = append(f.fields, gooFormField{name, strings.TrimPrefix(gooNodeText(n), "\n"), false})
				}
				return
			case "select":
				if f == nil || disabled || name == "" {
					return
				}
				_, multiple := gooNodeAttr(n, "multiple")
				first, chosen := "", false
				var options func(o *html.Node)
				seen := false
				options = func(o *html.Node) {
					for ch := o.FirstChild; ch != nil; ch = ch.NextSibling {
						if ch.Type == html.ElementNode && ch.Data == "option" {
							v, ok := gooNodeAttr(ch, "value")
							if !ok {
								v = strings.TrimSpace(gooNodeText(ch))
							}
							if !seen {
								first, seen = v, true
							}
							if _, sel := gooNodeAttr(ch, "selected"); sel {
								f.fields = append(f.fields, gooFormField{name, v, false})
								chosen = true
							}
						}
						options(ch)
					}
				}
				options(n)
				if !chosen && !multiple && seen {
					f.fields = append(f.fields, gooFormField{name, first, false})
				}
				return
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch, f)
		}
	}
	walk(doc, nil)
	if found == nil {
		t.Fatalf("%s has no form with the field %q", page, field)
	}
	return found
}

// values are the values of a field as the form holds them now.
func (f *gooPostForm) values(name string) []string {
	var out []string
	for _, x := range f.fields {
		if x.name == name && !x.button {
			out = append(out, x.value)
		}
	}
	return out
}

func (f *gooPostForm) value(name string) string {
	f.t.Helper()
	v := f.values(name)
	if len(v) == 0 {
		f.t.Fatalf("%s: no field %q", f.page, name)
	}
	return v[0]
}

// set types a value into the field (the first of a repeated name); the page must have it.
func (f *gooPostForm) set(name, value string) *gooPostForm {
	f.t.Helper()
	return f.setAt(name, 0, value)
}

func (f *gooPostForm) setAt(name string, i int, value string) *gooPostForm {
	f.t.Helper()
	for k := range f.fields {
		if f.fields[k].name == name && !f.fields[k].button {
			if i == 0 {
				f.fields[k].value = value
				return f
			}
			i--
		}
	}
	f.t.Fatalf("%s: no field %q", f.page, name)
	return f
}

// tick checks a box that the page printed unchecked.
func (f *gooPostForm) tick(name, value string) *gooPostForm {
	f.fields = append(f.fields, gooFormField{name, value, false})
	return f
}

// submit presses a button ("name=value"; "" is the Return key, which presses the first submit button)
// and returns the page the browser lands on.
func (f *gooPostForm) submit(button string) string {
	f.t.Helper()
	pressed := -1
	for i, x := range f.fields {
		if x.button && (button == "" || x.name+"="+x.value == button) {
			pressed = i
			break
		}
	}
	if pressed < 0 && button != "" {
		f.t.Fatalf("%s: no button %q", f.page, button)
	}
	base, err := url.Parse(f.page)
	if err != nil {
		f.t.Fatal(err)
	}
	to, err := base.Parse(f.url)
	if err != nil {
		f.t.Fatal(err)
	}
	var body bytes.Buffer
	ct := "application/x-www-form-urlencoded"
	send := func(add func(k, v string)) {
		for i, x := range f.fields {
			if (!x.button || i == pressed) && x.name != "" {
				add(x.name, x.value)
			}
		}
	}
	if f.multipart {
		w := multipart.NewWriter(&body)
		send(func(k, v string) { _ = w.WriteField(k, v) })
		_ = w.Close()
		ct = w.FormDataContentType()
	} else {
		v := url.Values{}
		send(v.Add)
		body.WriteString(v.Encode())
	}
	req, _ := http.NewRequest(http.MethodPost, to.String(), &body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Origin", base.Scheme+"://"+base.Host)
	res, err := f.c.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusFound && res.StatusCode != http.StatusSeeOther {
		if res.StatusCode == http.StatusOK { // the form again, with a notice
			return to.String()
		}
		f.t.Fatalf("submit %s to %s: %d", f.page, to, res.StatusCode)
	}
	loc, err := to.Parse(res.Header.Get("Location"))
	if err != nil {
		f.t.Fatal(err)
	}
	return loc.String()
}

// saved submits the form and fails when the page answers with an error.
func (f *gooPostForm) saved(button string) string {
	f.t.Helper()
	loc := f.submit(button)
	if msg := gooFormError(loc); msg != "" {
		f.t.Fatalf("%s: %s", f.page, msg)
	}
	return loc
}

// gooFormError is the error message a redirect carries.
func gooFormError(loc string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return err.Error()
	}
	return u.Query().Get("goo-error")
}

// gooTurkishStore switches the store to the Turkish number format (1.250,50).
func gooTurkishStore(t *testing.T, srv *Server) {
	t.Helper()
	if err := srv.gooSetOpts(t.Context(), map[string]any{"currency": "TRY", "price_decimal_sep": ",", "price_thousand_sep": "."}); err != nil {
		t.Fatal(err)
	}
}

// gooScriptStep is one action on a page: typing value into the field sel, or a click when value is nil.
type gooScriptStep struct {
	Sel     string  `json:"sel"`
	Value   *string `json:"value,omitempty"`
	Visible bool    `json:"visible,omitempty"` // report whether sel is displayed
}

func gooType(sel, value string) gooScriptStep { return gooScriptStep{Sel: sel, Value: &value} }
func gooClick(sel string) gooScriptStep       { return gooScriptStep{Sel: sel} }
func gooSeen(sel string) gooScriptStep        { return gooScriptStep{Sel: sel, Visible: true} }

type gooScriptResult struct {
	Fields   [][2]string       `json:"fields"`
	Pressed  string            `json:"pressed"`
	Confirms []string          `json:"confirms"`
	Text     map[string]string `json:"text"`
	Visible  map[string]bool   `json:"visible"`
}

// gooRunScripts loads a page with its scripts in jsdom (the builder's development dependency) and does
// the steps; the test is skipped where Node or jsdom is not installed.
func gooRunScripts(t *testing.T, c *http.Client, page, form string, scripts []string, steps []gooScriptStep, read ...string) gooScriptResult {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	jsdom, _ := filepath.Abs("../../builder/node_modules/jsdom")
	if _, err := os.Stat(jsdom); err != nil {
		t.Skip("jsdom is not installed (npm ci in builder)")
	}
	in, _ := json.Marshal(map[string]any{"html": gooStoreGet(t, c, page), "url": page, "form": form, "steps": steps, "read": read})
	cmd := exec.Command(node, append([]string{"testdata/goo_admin_harness.cjs", jsdom}, scripts...)...)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", page, err, stderr.String())
	}
	var out gooScriptResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// scripted does steps on the page with its scripts running, takes over what the form then holds and
// returns what the page showed.
func (f *gooPostForm) scripted(field string, scripts []string, steps []gooScriptStep, read ...string) gooScriptResult {
	f.t.Helper()
	out := gooRunScripts(f.t, f.c, f.page, `[name="`+field+`"]`, scripts, steps, read...)
	buttons := slices.DeleteFunc(f.fields, func(x gooFormField) bool { return !x.button })
	f.fields = nil
	for _, kv := range out.Fields {
		f.fields = append(f.fields, gooFormField{kv[0], kv[1], false})
	}
	f.fields = append(f.fields, buttons...)
	return out
}

// gooStoreScripts are the scripts of the store admin's own screens (goo-store-assets) and csp-actions.js.
var gooStoreScripts = []string{"../../web/admin/assets/js/csp-actions.js", "../../web/goocommerce/assets/js/admin/amount.js", "../../web/goocommerce/assets/js/admin/store.js"}
