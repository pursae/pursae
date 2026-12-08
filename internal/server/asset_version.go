package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"regexp"
	"strings"
)

// Admin asset cache busting by content.
//
// The embedded asset directories are served with "Cache-Control: public, max-age=604800" (server.go static)
// and no Last-Modified (embedded files carry no time), so a browser or a CDN in front of the site (Cloudflare,
// a reverse proxy) keeps a stylesheet for a week without asking again. A URL without a version, or with only
// the release number, then keeps serving the old file after an upgrade changed it: About Pursae and the
// Dashboard welcome panel came up half old (pre-0.7.0 light pursae-brand.css) and half new (0.7.5 markup and
// modern/about.css), with white text on a white band. Every admin page therefore rewrites the URLs of its own
// stylesheets and scripts to ?ver=<hash of the file's content>: a changed file is a new URL everywhere at
// once, an unchanged one stays cached.

// assetRefRe matches a stylesheet or script reference to a local .css/.js file, with no query or only ?ver=.
// Groups: 1 the tag up to the opening quote, 2 the path, 3 the old ?ver=…, 4 the closing quote.
var assetRefRe = regexp.MustCompile(`(<(?:link|script)\b[^>]*?\b(?:href|src)=["'])(/[^"'?#\s]+\.(?:css|js))(\?ver=[^"'&#\s]*)?(["'])`)

// versionAssets gives every local stylesheet and script on an admin page a content-hash version.
func (s *Server) versionAssets(out []byte) []byte {
	if s.web == nil {
		return out
	}
	return assetRefRe.ReplaceAllFunc(out, func(m []byte) []byte {
		sm := assetRefRe.FindSubmatch(m)
		h := s.assetHash(string(sm[2]))
		if h == "" {
			return m
		}
		b := make([]byte, 0, len(m)+16)
		b = append(b, sm[1]...)
		b = append(b, sm[2]...)
		b = append(b, "?ver="...)
		b = append(b, h...)
		return append(b, sm[4]...)
	})
}

// assetHash is a short hash of the content of the file a URL path serves from the embedded asset directories
// (s.staticRoots), "" when no directory serves it. Hashes are kept for the process's life: the embedded files
// do not change. Files read from disk (PURSAE_WEB_DIR, development) or replaced in the Theme File Editor
// (overlay) can, so they are hashed on every page.
func (s *Server) assetHash(urlPath string) string {
	if v, ok := s.assetHashes.Load(urlPath); ok {
		return v.(string)
	}
	var root staticRoot
	for _, r := range s.staticRoots {
		if strings.HasPrefix(urlPath, r.prefix+"/") && len(r.prefix) > len(root.prefix) {
			root = r
		}
	}
	if root.prefix == "" {
		return ""
	}
	name := root.dir + strings.TrimPrefix(urlPath, root.prefix)
	b, err := fs.ReadFile(s.web, name)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	h := hex.EncodeToString(sum[:5])
	if o, ok := s.overlay(); s.cfg.WebDir == "" && !(ok && o.overridden(name)) {
		s.assetHashes.Store(urlPath, h)
	}
	return h
}
