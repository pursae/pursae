package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// The site stylesheet (wb.css) starts with a reset for the whole document: no margins, no heading
// sizes, no list marks, bare inputs and buttons. On a page made of builder parts only that is the
// look the editor shows. On any other page (a post, an archive, a form, the 404 page between a
// Theme Builder header and footer; a popup on another theme or on an imported design) it would
// strip the page's own content, so those pages link a copy whose rules reach only the builder's
// own markup (webbuilder.ScopeCSS). The copy is made from the embedded file on first use and
// served beside it under its own content-hashed name.

// wbPartsScope is the builder's markup on a page: the parts, the popups and the photo viewer that
// the site runtime opens (a dialog at the end of <body> without class or id).
var wbPartsScope = webbuilder.CSSScope{Within: []string{".wb-page", ".wb-popup", "body>[role=dialog][aria-modal]:not([class],[id])"}}

// wbPartsFile is the scoped copy: an fs.FS with one file, for serveGzipped.
type wbPartsFile struct {
	name string
	css  []byte
}

func (f *wbPartsFile) ReadFile(name string) ([]byte, error) {
	if name != f.name {
		return nil, fs.ErrNotExist
	}
	return f.css, nil
}

func (f *wbPartsFile) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

var wbPartsFiles sync.Map // site stylesheet name (content-hashed) → *wbPartsFile

// wbPartsFile is the scoped copy of the current site stylesheet, nil without one.
func (s *Server) wbPartsFile() *wbPartsFile {
	site, err := s.wbSiteAssets()
	if err != nil || site.CSS == "" {
		return nil
	}
	if f, ok := wbPartsFiles.Load(site.CSS); ok {
		return f.(*wbPartsFile)
	}
	raw, err := fs.ReadFile(s.web, webbuilder.EmbedDir+"/"+webbuilder.BundleSite+"/"+site.CSS)
	if err != nil {
		return nil
	}
	css := []byte(webbuilder.ScopeCSS(string(raw), wbPartsScope))
	sum := sha256.Sum256(css)
	f, _ := wbPartsFiles.LoadOrStore(site.CSS, &wbPartsFile{name: "wb-parts." + hex.EncodeToString(sum[:4]) + ".css", css: css})
	return f.(*wbPartsFile)
}

// wbPartsCSS names the stylesheet of a page that mixes builder parts with other content (under
// webbuilder.SiteAssetsPath): the scoped copy, or siteCSS itself when it cannot be read.
func (s *Server) wbPartsCSS(siteCSS string) string {
	if f := s.wbPartsFile(); siteCSS != "" && f != nil {
		return f.name
	}
	return siteCSS
}

// wbPartsAsset serves the scoped copy; every other name goes on to the embedded files.
func (s *Server) wbPartsAsset(c *gin.Context) {
	f := s.wbPartsFile()
	if f == nil || c.Param("filepath") != "/"+f.name {
		return
	}
	c.Abort()
	if s.serveGzipped(c, f, webbuilder.EmbedDir+"/"+webbuilder.BundleSite, f.name) {
		return
	}
	http.ServeContent(c.Writer, c.Request, path.Base(f.name), time.Time{}, bytes.NewReader(f.css))
}

// wbOnlyParts reports whether everything between the page's admin bar and its scripts is builder
// markup: a main part, and a header and a footer that are parts or absent by choice. A part made
// of code sections is a design with its own CSS.
func (v *wbThemePartsView) wbOnlyParts() bool {
	return v.Main != "" && !v.MainCode &&
		(v.Canvas || ((v.NoHeader || v.Header != "" && !v.HeaderCode) && (v.NoFooter || v.Footer != "" && !v.FooterCode)))
}
