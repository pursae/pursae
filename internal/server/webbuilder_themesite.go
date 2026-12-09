package server

// Library themes as Web Builder sites. A theme package with "web_builder_site" ships its pages
// rendered with its demo content (web-builder/site/**.html, made by tools/themesite); importing it
// into Pursae Web Builder stages those pages and the package's own files as an upload of the HTML
// site import (webbuilder_siteimport_admin.go) and opens its analysis step. The import keeps the
// theme's markup, CSS, fonts and scripts as code sections, so the result looks exactly like the
// classic theme with its demo content, and stays editable in place; the classic theme itself is
// untouched.
//
// The pages refer to the package's files as /_theme/<path in the package> and to the files core and
// the built-in plugins serve as /_core/<URL path> (/_core/wp-includes/css/…, /_core/wp-content/
// plugins/goocommerce/assets/…); the stage zip holds them at those paths, read from this server's
// own copy, and the site import keeps only the files the pages use.

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/media"
	"wpgo/internal/store"
)

var (
	wbThemeSiteCoreRE  = regexp.MustCompile(`/_core/([A-Za-z0-9._/-]+)`)
	wbThemeSiteThemeRE = regexp.MustCompile(`/_theme/([A-Za-z0-9._/-]+)`)
	wbThemeSiteSizeRE  = regexp.MustCompile(`^(.+)-(\d{1,4})x(\d{1,4})(\.[A-Za-z0-9]+)$`)
)

// wbThemeSiteSize makes a size of a package image that the pages name but the package does not
// hold ("demo/images/hero-1024x683.jpg" from "demo/images/hero.jpg"), the way the media pipeline
// made it when the classic theme's demo was imported: the pages' srcset then picks the same files
// and the import draws exactly what the classic theme draws.
func wbThemeSiteSize(fsys fs.FS, dir, rel string) ([]byte, bool) {
	m := wbThemeSiteSizeRE.FindStringSubmatch(rel)
	if m == nil {
		return nil, false
	}
	orig := m[1] + m[4]
	b, err := fs.ReadFile(fsys, path.Join(dir, orig))
	if err != nil {
		return nil, false
	}
	w, _ := strconv.Atoi(m[2])
	h, _ := strconv.Atoi(m[3])
	tmp, err := os.MkdirTemp("", "wb-themesite-")
	if err != nil {
		return nil, false
	}
	defer os.RemoveAll(tmp)
	name := path.Base(orig)
	if os.WriteFile(filepath.Join(tmp, name), b, 0o600) != nil {
		return nil, false
	}
	// A proportional size (medium, large), else a cropped one (thumbnail, a theme's own crop).
	for _, crop := range []bool{false, true} {
		info, err := media.ProcessImage(tmp, name, []media.Size{{Name: "size", Width: w, Height: h, Crop: crop}})
		if err != nil {
			return nil, false
		}
		for _, v := range info.Variants {
			if v.File == path.Base(rel) {
				out, err := os.ReadFile(filepath.Join(tmp, v.File))
				return out, err == nil
			}
		}
	}
	return nil, false
}

// wbThemeSiteCoreFile reads a file that this server serves at /<p> from its embedded assets.
func (s *Server) wbThemeSiteCoreFile(p string) ([]byte, bool) {
	if !fs.ValidPath(p) {
		return nil, false
	}
	for _, r := range s.staticRoots {
		prefix := strings.TrimPrefix(r.prefix, "/") + "/"
		if !strings.HasPrefix(p, prefix) || strings.HasPrefix(r.dir, "themes/") {
			continue
		}
		if b, err := fs.ReadFile(s.web, r.dir+"/"+strings.TrimPrefix(p, prefix)); err == nil {
			return b, true
		}
	}
	return nil, false
}

// wbThemeSiteZip writes the stage zip of a site theme to w.
func (s *Server) wbThemeSiteZip(w io.Writer, fsys fs.FS, dir, site string) error {
	zw := zip.NewWriter(w)
	add := func(name string, b []byte) error {
		f, err := zw.Create(name)
		if err == nil {
			_, err = f.Write(b)
		}
		return err
	}
	root := path.Join(dir, site)
	core, sizes := map[string]bool{}, map[string]bool{}
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".html") {
			for _, m := range wbThemeSiteCoreRE.FindAllStringSubmatch(string(b), -1) {
				core[m[1]] = true
			}
			for _, m := range wbThemeSiteThemeRE.FindAllStringSubmatch(string(b), -1) {
				if wbThemeSiteSizeRE.MatchString(m[1]) && fs.ValidPath(m[1]) {
					sizes[m[1]] = true
				}
			}
		}
		return add(strings.TrimPrefix(p, root+"/"), b)
	})
	if err != nil {
		return err
	}
	// The package's own files (the site import keeps the ones the pages use).
	err = fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if d.IsDir() {
			if rel == "web-builder" || rel == "templates" {
				return fs.SkipDir
			}
			return nil
		}
		if p == dir || rel == "theme.json" {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		return add("_theme/"+rel, b)
	})
	if err != nil {
		return err
	}
	// The image sizes the pages name (srcset), made from the package's originals.
	for p := range sizes {
		if _, err := fs.Stat(fsys, path.Join(dir, p)); err == nil {
			continue
		}
		if b, ok := wbThemeSiteSize(fsys, dir, p); ok {
			if err := add("_theme/"+p, b); err != nil {
				return err
			}
		}
	}
	// Core's and the built-in plugins' files the pages link (the block library's stylesheet, Pursae
	// Commerce's styles and scripts).
	for p := range core {
		b, ok := s.wbThemeSiteCoreFile(p)
		if !ok {
			continue // the import lists it as missing
		}
		if err := add("_core/"+p, b); err != nil {
			return err
		}
	}
	return zw.Close()
}

// wbThemeSiteStage stages a site theme as an upload of the HTML site import for u and returns its id.
func (s *Server) wbThemeSiteStage(c *gin.Context, u *store.User, lt *libraryTheme) (string, error) {
	fsys, dir, err := s.libraryFiles(c, lt)
	if err != nil {
		return "", err
	}
	s.wbWizSweep()
	id := wbWizNewID()
	wdir := s.wbWizDir(id)
	if err := os.MkdirAll(wdir, 0o700); err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(wdir)
		}
	}()
	zp := filepath.Join(wdir, "upload.zip")
	f, err := os.OpenFile(zp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	err = s.wbThemeSiteZip(f, fsys, dir, lt.Manifest.WebBuilderSite)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	site := filepath.Join(wdir, "site")
	if err := os.MkdirAll(site, 0o700); err != nil {
		return "", err
	}
	ex, err := wbZipExtract(zp, site, wbZipDefaultLimits)
	_ = os.Remove(zp)
	if err != nil {
		var ze *wbZipError
		if errors.As(err, &ze) {
			return "", errors.New(ze.msg)
		}
		return "", err
	}
	if len(ex.HTML) == 0 {
		return "", errors.New("the theme's site folder holds no pages")
	}
	m := &wbWizMeta{ID: id, Owner: u.ID, Slug: lt.Manifest.Slug, Created: wbTime(time.Now()), Files: len(ex.Assets) + len(ex.HTML), Bytes: ex.Bytes,
		Media: ex.Media, Skipped: ex.Skipped, SkippedBytes: ex.SkippedBytes, TooLarge: ex.TooLarge, Unkeepable: ex.Unkeepable}
	for p := range ex.HTML {
		m.HTML = append(m.HTML, p)
	}
	sort.Strings(m.HTML)
	if err := s.wbWizSave(m); err != nil {
		return "", err
	}
	ok = true
	return id, nil
}

// wbRESTThemeSite is POST themes/{slug}/site: stages the theme's site for the HTML site import and
// returns the import's analysis step ({url}); nothing is written to the site until it is confirmed
// there.
func (s *Server) wbRESTThemeSite(c *gin.Context, r *restRequest) {
	u := wbThemeUser(c, true)
	if u == nil {
		return
	}
	if !s.wbOn() || !u.Can("unfiltered_html", nil) {
		wbForbidden(c, u)
		return
	}
	slug := r.Params["slug"]
	themes, err := s.wbThemeLibrary(c)
	if err != nil {
		restErr(c, http.StatusServiceUnavailable, "wb_theme_library", "The theme library is not available: "+err.Error())
		return
	}
	for i := range themes {
		lt := &themes[i]
		if lt.Manifest.Slug != slug {
			continue
		}
		if lt.Manifest.WebBuilderSite == "" {
			restErr(c, http.StatusUnprocessableEntity, "wb_theme_invalid", "This theme has no site to import.")
			return
		}
		s.wbWizMutationMu.Lock()
		id, err := s.wbThemeSiteStage(c, u, lt)
		s.wbWizMutationMu.Unlock()
		if err != nil {
			restErr(c, http.StatusUnprocessableEntity, "wb_theme_invalid", "The theme cannot be imported: "+err.Error())
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"url": s.links(c).HomeURL(wbWizURL + "?import=" + id)})
		return
	}
	restErr(c, http.StatusNotFound, "wb_theme_not_found", "That theme is not in the library.")
}
