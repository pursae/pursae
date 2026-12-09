package server

import (
	"archive/zip"
	"bytes"
	"image"
	_ "image/jpeg"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
)

// Tests of the classic library themes as Web Builder sites (webbuilder_themesite.go). The unit tests
// read the packages in library/themes; the integration test needs PURSAE_TEST_ADMIN_DB / PURSAE_TEST_DB.

// wbThemeSitePages lists the pages of a site theme (paths in the site folder, sorted).
func wbThemeSitePages(fsys fs.FS, root string) ([]string, error) {
	var out []string
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".html") {
			out = append(out, strings.TrimPrefix(p, root+"/"))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func TestWBThemeSitesOfTheLibrary(t *testing.T) {
	srv := &Server{themeLibrary: os.DirFS(themeLibraryDir)}
	n := 0
	for _, lt := range dirLibraryThemes(srv.themeLibrary) {
		m := lt.Manifest
		if m.WebBuilderSite == "" {
			continue
		}
		n++
		if m.WebBuilder != "" {
			t.Errorf("%s has both builder parts and a site", m.Slug)
		}
		pages, err := wbThemeSitePages(lt.fsys, path.Join(lt.Dir, m.WebBuilderSite))
		if err != nil {
			t.Errorf("%s: %v", m.Slug, err)
			continue
		}
		have := map[string]bool{}
		for _, p := range pages {
			have[p] = true
		}
		if !have["index.html"] || !have["404.html"] || len(pages) < 3 {
			t.Errorf("%s: pages %v", m.Slug, pages)
		}
		// Every /_theme/ file a page names is in the package, or is a size of one that is.
		for _, p := range pages {
			b, _ := os.ReadFile(path.Join(themeLibraryDir, lt.Dir, m.WebBuilderSite, p))
			for _, ref := range wbThemeSiteThemeRE.FindAllStringSubmatch(string(b), -1) {
				if _, err := os.Stat(path.Join(themeLibraryDir, lt.Dir, ref[1])); err != nil {
					// An image size the import makes from its original (wbThemeSiteSize).
					if m := wbThemeSiteSizeRE.FindStringSubmatch(ref[1]); m != nil {
						if _, err := os.Stat(path.Join(themeLibraryDir, lt.Dir, m[1]+m[4])); err == nil {
							continue
						}
					}
					t.Errorf("%s/%s: %s is not in the package", m.Slug, p, ref[1])
				}
			}
			if strings.Contains(string(b), "127.0.0.1") {
				t.Errorf("%s/%s keeps the address of the site it was made on", m.Slug, p)
			}
		}
	}
	if n == 0 {
		t.Skip("no library theme has a site yet")
	}
}

func TestWBThemeSiteZip(t *testing.T) {
	srv := &Server{web: os.DirFS("../../web"), themeLibrary: os.DirFS(themeLibraryDir), staticRoots: []staticRoot{{"/wp-includes", "wp-includes"}, {gooAssets, "goocommerce/assets"}}}
	var lt *libraryTheme
	for _, x := range dirLibraryThemes(srv.themeLibrary) {
		if x.Manifest.Slug == "bean-there" && x.Manifest.WebBuilderSite != "" {
			lt = &x
		}
	}
	if lt == nil {
		t.Skip("bean-there has no site")
	}
	var buf bytes.Buffer
	if err := srv.wbThemeSiteZip(&buf, lt.fsys, lt.Dir, lt.Manifest.WebBuilderSite); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
		if f.Name == "_core/wp-includes/css/dist/block-library/style.min.css" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			if len(b) < 1000 {
				t.Errorf("block library stylesheet: %d bytes", len(b))
			}
		}
	}
	for _, want := range []string{"index.html", "404.html", "menu/index.html", "_theme/assets/style.css", "_theme/demo/images/bt-hero.jpg", "_theme/demo/images/bt-beans-768x512.jpg", "_core/wp-includes/css/dist/block-library/style.min.css"} {
		if !names[want] {
			t.Errorf("zip has no %s", want)
		}
	}
	// The sizes are made from the originals: the 768 px copy of the beans photo is 768 × 512.
	for _, f := range zr.File {
		if f.Name == "_theme/demo/images/bt-beans-768x512.jpg" {
			r, _ := f.Open()
			cfg, _, err := image.DecodeConfig(r)
			r.Close()
			if err != nil || cfg.Width != 768 || cfg.Height != 512 {
				t.Errorf("size: %v %dx%d", err, cfg.Width, cfg.Height)
			}
		}
	}
	for n := range names {
		if strings.HasPrefix(n, "_theme/templates/") || n == "_theme/theme.json" || strings.HasPrefix(n, "_theme/web-builder/") {
			t.Errorf("zip holds %s", n)
		}
	}
}

func TestWBThemeSiteImport(t *testing.T) {
	srv, _, admin, w := wizStart(t)
	srv.themeLibrary = os.DirFS(themeLibraryDir)
	code, v, _ := admin.do(http.MethodGet, "/web-builder/v2/themes", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, v)
	}
	var card map[string]any
	for _, x := range wbrObj(v)["themes"].([]any) {
		if wbrObj(x)["slug"] == "bean-there" {
			card = wbrObj(x)
		}
	}
	if card == nil || card["site"] != true || len(card["templates"].([]any)) != 2 {
		t.Fatalf("card %v", card)
	}
	if code, _, _ := admin.do(http.MethodPost, "/web-builder/v2/themes/kite-and-crayon/site", nil, nil); code != http.StatusUnprocessableEntity {
		t.Errorf("a parts theme staged as a site: %d", code)
	}
	code, v, _ = admin.do(http.MethodPost, "/web-builder/v2/themes/bean-there/site", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("site: %d %v", code, v)
	}
	u, _ := wbrObj(v)["url"].(string)
	i := strings.Index(u, wbWizURL+"?import=")
	if i < 0 {
		t.Fatalf("url %q", u)
	}
	code, body, _ := w.get(u[i:])
	if code != http.StatusOK || !strings.Contains(body, "menu/index.html") || !strings.Contains(body, "bean-there") {
		t.Fatalf("analysis: %d %s", code, body)
	}
}
