package webbuilder

import (
	"slices"
	"strings"
	"testing"
)

const deadFormsPage = `<!doctype html><html><head><title>x</title></head><body>
<header><form role="search" action="/"><input name="s"></form></header>
<main>
<section><h2>Write to us</h2><form action="/send" method="post"><label>Name <input name="name" required></label><input type="email" name="email"><textarea name="message"></textarea><button>Send</button></form></section>
<section><form><input type="email" placeholder="no name"><button>Join</button></form></section>
<section><form action="https://forms.example.com/f/1" method="post"><input name="email"></form></section>
<section><form action="mailto:a@example.com"><input name="email"></form></section>
<section><form action="#"><button>Filter</button></form></section>
<section><form method="post" action="https://old.example/kaydol"><input name="email"></form></section>
</main></body></html>`

// The import names the forms whose address does not exist on this site; asked to, it binds them to Pursae
// and leaves the others (a search, another service, a mailto) as they are.
func TestConvertCodeDeadForms(t *testing.T) {
	o := CodeImportOptions{OldHosts: []string{"old.example"}}
	res, err := ConvertCode(deadFormsPage, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{NoFormAction, "/send"}; !slices.Equal(res.DeadForms, want) || res.OldForms != 1 || res.BoundForms != 0 {
		t.Fatalf("dead forms %q, old %d, bound %d; want %q", res.DeadForms, res.OldForms, res.BoundForms, want)
	}
	for _, s := range res.Sections {
		if s.Binds != "" {
			t.Errorf("a binding nobody asked for: %s", s.Binds)
		}
	}

	o.BindForms = true
	if res, err = ConvertCode(deadFormsPage, o); err != nil {
		t.Fatal(err)
	}
	if res.BoundForms != 2 { // /send and the original site's; the nameless field cannot hold a message
		t.Fatalf("bound %d forms", res.BoundForms)
	}
	var got []string
	for _, s := range res.Sections {
		out := CompileBinds(s.HTML, "sec", ParseCodeBinds(s.Binds), CodeFillOptions{FormActionPrefix: "/wp-json/web-builder/v2/forms/7/"})
		if strings.Contains(out, "/wp-json/web-builder/v2/forms/7/") {
			for _, f := range codeFormSchemas("sec", s.HTML, ParseCodeBinds(s.Binds)) {
				for _, x := range f.Fields {
					got = append(got, x.Name)
				}
			}
			if strings.Contains(out, `action="/send"`) {
				t.Error("the bound form keeps its dead address")
			}
		}
	}
	if want := []string{"name", "email", "message", "email"}; !slices.Equal(got, want) {
		t.Errorf("fields of the bound forms %q, want %q", got, want)
	}
}

// A site import adds the page's name and passes the option on.
func TestConvertSiteDeadForms(t *testing.T) {
	pages := []SitePage{{Path: "index.html", HTML: strings.ReplaceAll(deadFormsPage, "/send", "send.php")}, {Path: "about.html", HTML: "<html><body><main><p>x</p></main></body></html>"}}
	res, err := ConvertSite(pages, SiteImportOptions{URLs: map[string]string{"index.html": "/", "about.html": "/about/"}, BindForms: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"index.html: " + NoFormAction, "index.html: send.php"}; !slices.Equal(res.DeadForms, want) || res.BoundForms != 1 {
		t.Errorf("dead forms %q bound %d, want %q", res.DeadForms, res.BoundForms, want)
	}
}
