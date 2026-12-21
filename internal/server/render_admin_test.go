package server

import (
	"os"
	"testing"

	"wpgo/web"
)

// The admin templates are parsed on first use, so a broken one no longer stops the start: this test does.
func TestAdminTemplatesParse(t *testing.T) {
	tp := &templates{s: &Server{}}
	set, err := parseTree(os.DirFS("../../web"), "admin/templates", tp.adminFuncs())
	if err != nil {
		t.Fatal(err)
	}
	if set.Lookup("admin/dashboard") == nil {
		t.Error("admin/dashboard is missing")
	}
	if _, err := parseTree(web.FS(""), "admin/templates", tp.adminFuncs()); err != nil {
		t.Errorf("embedded: %v", err)
	}
}

func BenchmarkAdminTemplatesParse(b *testing.B) {
	tp := &templates{s: &Server{}}
	for b.Loop() {
		if _, err := parseTree(web.FS(""), "admin/templates", tp.adminFuncs()); err != nil {
			b.Fatal(err)
		}
	}
}
