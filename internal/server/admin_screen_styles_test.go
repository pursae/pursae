package server

import (
	"io/fs"
	"strings"
	"testing"

	"wpgo/web"
)

// Every absolute stylesheet a screen links (screenStyles, classicScreenStyles) must ship in web/:
// a missing file is a silent 404 and the screen falls back to unstyled markup (the Classic About
// page linked about-classic.css for a release before the file was ever committed).
func TestScreenStylesExist(t *testing.T) {
	roots := map[string]string{"/wp-admin/assets/": "admin/assets/", "/wp-admin/css/": "wp-admin/css/"}
	check := func(table, tmpl, f string) {
		if !strings.HasPrefix(f, "/") {
			return // relative to the admin theme's own CSS base
		}
		for prefix, dir := range roots {
			if strings.HasPrefix(f, prefix) {
				if _, err := fs.Stat(web.FS(""), dir+strings.TrimPrefix(f, prefix)); err != nil {
					t.Errorf("%s[%q]: %s is not in web/%s: %v", table, tmpl, f, dir, err)
				}
				return
			}
		}
		t.Errorf("%s[%q]: %s is outside the known static roots", table, tmpl, f)
	}
	for tmpl, files := range screenStyles {
		for _, f := range files {
			check("screenStyles", tmpl, f)
		}
	}
	for tmpl, files := range classicScreenStyles {
		for _, f := range files {
			check("classicScreenStyles", tmpl, f)
		}
	}
}
